// Package rules implements the DNS-level filtering rule engine used by
// abp-dns.
//
// Supported input:
//   - hosts lines ("0.0.0.0 domain", "127.0.0.1 domain ...")
//   - plain domains ("example.com", matches the domain and its subdomains)
//   - AdBlock domain anchors ("||example.com^", "||ads*.example.com^")
//   - exceptions ("@@||example.com^")
//   - "$important" and "$dnstype=A|AAAA|~HTTPS" modifiers
//   - simple "*" wildcards
//
// Comments ("!", "#"), cosmetic rules ("##"), regex rules ("/.../") and
// URL/path rules are ignored safely.
//
// Precedence (highest first):
//
//	personal $important > personal allow > personal block >
//	subscription $important > subscription allow > subscription block
package rules

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"

	"github.com/miekg/dns"
)

// Verdict is the outcome of matching a query against the rule engine.
type Verdict int

const (
	// VerdictNone means that no rule matched.
	VerdictNone Verdict = iota
	// VerdictBlock means that the query should be blocked.
	VerdictBlock
	// VerdictAllow means that the query is explicitly allowed.
	VerdictAllow
)

// String implements fmt.Stringer.
func (v Verdict) String() string {
	switch v {
	case VerdictBlock:
		return "block"
	case VerdictAllow:
		return "allow"
	default:
		return "none"
	}
}

// Result is returned by Engine.Match.
type Result struct {
	Verdict Verdict
	// Rule is the original rule text that won the match.
	Rule string
	// ListID identifies the list the winning rule was loaded from.
	ListID string
	// Matched is the normalized pattern that the query matched.
	Matched string
}

// LoadStats summarizes one LoadList call.
type LoadStats struct {
	Lines   int
	Added   int
	Skipped int
}

type priority int

const (
	prioSubBlock priority = iota + 1
	prioSubAllow
	prioSubImportant
	prioPersonalBlock
	prioPersonalAllow
	prioPersonalImportant
	numPriorities = int(prioPersonalImportant)
)

type matchKind uint8

const (
	matchExact matchKind = iota
	matchSuffix
	matchWildcard
)

type rule struct {
	raw       string
	listID    string
	pattern   string
	kind      matchKind
	wildParts []string
	personal  bool
	allow     bool
	important bool
	prio      priority
	include   map[uint16]struct{}
	exclude   map[uint16]struct{}
}

type bucket struct {
	exact     map[string][]*rule
	suffix    map[string][]*rule
	wildcards []*rule
}

func newBucket() *bucket {
	return &bucket{
		exact:  make(map[string][]*rule),
		suffix: make(map[string][]*rule),
	}
}

func (b *bucket) add(r *rule) {
	switch r.kind {
	case matchExact:
		b.exact[r.pattern] = append(b.exact[r.pattern], r)
	case matchSuffix:
		b.suffix[r.pattern] = append(b.suffix[r.pattern], r)
	default:
		b.wildcards = append(b.wildcards, r)
	}
}

func (b *bucket) match(name string, qtype uint16, out []*rule) []*rule {
	for _, r := range b.exact[name] {
		if r.matchesType(qtype) {
			out = append(out, r)
		}
	}
	for d := name; ; {
		for _, r := range b.suffix[d] {
			if r.matchesType(qtype) {
				out = append(out, r)
			}
		}
		i := strings.IndexByte(d, '.')
		if i < 0 {
			break
		}
		d = d[i+1:]
	}
	for _, r := range b.wildcards {
		if r.matchesType(qtype) && globMatchParts(r.wildParts, name) {
			out = append(out, r)
		}
	}
	return out
}

// Engine is a concurrency-safe rule set. It is safe for concurrent Match
// calls and for loads that happen while queries are being matched.
type Engine struct {
	mu      sync.RWMutex
	buckets [numPriorities]*bucket
	rules   int
}

// New returns an empty engine.
func New() *Engine {
	e := &Engine{}
	for i := range e.buckets {
		e.buckets[i] = newBucket()
	}
	return e
}

// Len reports the number of parsed rules in the engine.
func (e *Engine) Len() int {
	if e == nil {
		return 0
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.rules
}

// Clear removes every rule from the engine.
func (e *Engine) Clear() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.buckets {
		e.buckets[i] = newBucket()
	}
	e.rules = 0
}

// LoadList parses all lines from r and adds them under listID. personal
// selects the personal-list priority band instead of the subscription one.
func (e *Engine) LoadList(listID string, personal bool, r io.Reader) (LoadStats, error) {
	stats := LoadStats{}
	if e == nil {
		return stats, fmt.Errorf("rules: nil engine")
	}
	if r == nil {
		return stats, fmt.Errorf("rules: nil reader")
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	first := true
	for sc.Scan() {
		line := sc.Text()
		stats.Lines++
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
			first = false
		}
		if e.AddRule(listID, personal, line) {
			stats.Added++
		} else {
			stats.Skipped++
		}
	}
	if err := sc.Err(); err != nil {
		return stats, fmt.Errorf("rules: scan list %q: %w", listID, err)
	}
	return stats, nil
}

// AddRule parses a single line and adds the resulting rule(s). It returns
// true when at least one rule was added.
func (e *Engine) AddRule(listID string, personal bool, line string) bool {
	if e == nil {
		return false
	}
	parsed := parseLine(listID, personal, line)
	if len(parsed) == 0 {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range parsed {
		e.buckets[r.prio-1].add(r)
		e.rules++
	}
	return true
}

// Match looks up domain (case insensitive, trailing dot tolerated) for the
// given query type. qtype 0 matches independent of the DNS type.
func (e *Engine) Match(domain string, qtype uint16) Result {
	if e == nil {
		return Result{}
	}
	name := normalizeQueryName(domain)
	if name == "" {
		return Result{}
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	for p := numPriorities - 1; p >= 0; p-- {
		b := e.buckets[p]
		if b == nil {
			continue
		}
		matched := b.match(name, qtype, nil)
		if len(matched) == 0 {
			continue
		}
		// Within one priority band an allow rule wins over a block rule.
		var block, allow *rule
		for _, r := range matched {
			if r.allow {
				if allow == nil {
					allow = r
				}
			} else if block == nil {
				block = r
			}
		}
		winner := block
		if allow != nil {
			winner = allow
		}
		return resultFrom(winner)
	}
	return Result{}
}

func resultFrom(r *rule) Result {
	if r == nil {
		return Result{}
	}
	v := VerdictBlock
	if r.allow {
		v = VerdictAllow
	}
	return Result{Verdict: v, Rule: r.raw, ListID: r.listID, Matched: r.pattern}
}

func (r *rule) matchesType(qtype uint16) bool {
	if qtype == 0 {
		return true
	}
	if _, ok := r.exclude[qtype]; ok {
		return false
	}
	if len(r.include) == 0 {
		return true
	}
	_, ok := r.include[qtype]
	return ok
}

func (r *rule) computePriority() priority {
	switch {
	case r.personal && r.allow:
		return prioPersonalAllow
	case r.personal && r.important:
		return prioPersonalImportant
	case r.personal:
		return prioPersonalBlock
	case r.allow:
		return prioSubAllow
	case r.important:
		return prioSubImportant
	default:
		return prioSubBlock
	}
}

func newRule(listID string, personal bool, raw, pattern string, kind matchKind, allow, important bool) *rule {
	r := &rule{
		raw:       raw,
		listID:    listID,
		pattern:   pattern,
		kind:      kind,
		personal:  personal,
		allow:     allow,
		important: important,
	}
	if kind == matchWildcard {
		r.wildParts = splitGlob(pattern)
	}
	r.prio = r.computePriority()
	return r
}

// parseLine turns one input line into zero or more rules.
func parseLine(listID string, personal bool, line string) []*rule {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil
	}
	line = strings.TrimPrefix(line, "\ufeff")
	if strings.HasPrefix(line, "!") || strings.HasPrefix(line, "#") {
		return nil
	}
	// Cosmetic / element-hiding rules are not applicable to DNS filtering.
	if strings.Contains(line, "##") || strings.Contains(line, "#@#") || strings.Contains(line, "#?#") {
		return nil
	}
	// Regex rules are not supported.
	if len(line) > 2 && strings.HasPrefix(line, "/") && strings.HasSuffix(line, "/") {
		return nil
	}
	// Strip inline comments used by hosts files.
	if i := strings.Index(line, " #"); i >= 0 {
		line = strings.TrimSpace(line[:i])
		if line == "" {
			return nil
		}
	}

	// raw keeps the cleaned rule text (without inline hosts comments) for
	// reporting in Result.Rule.
	raw := line

	// AdBlock modifiers ($important, $dnstype=...).
	var mods string
	if i := strings.IndexByte(line, '$'); i >= 0 {
		mods = line[i+1:]
		line = strings.TrimSpace(line[:i])
		if line == "" {
			return nil
		}
	}

	fields := strings.Fields(line)
	if len(fields) >= 2 {
		// Hosts line: "<ip> <domain> [<domain> ...]".
		if ip := net.ParseIP(fields[0]); ip != nil {
			if !isBlockIP(ip) {
				return nil
			}
			var out []*rule
			for _, host := range fields[1:] {
				if host == "" || strings.HasPrefix(host, "#") || net.ParseIP(host) != nil {
					continue
				}
				if skipHostName(host) {
					continue
				}
				pattern := normalizeDomain(host)
				if pattern == "" || strings.ContainsAny(pattern, " \t/\\") {
					continue
				}
				kind := matchExact
				if strings.Contains(pattern, "*") {
					kind = matchWildcard
				}
				out = append(out, buildRule(listID, personal, raw, pattern, kind, false, mods))
			}
			return out
		}
		// Anything with spaces that is not a hosts entry is unsupported.
		return nil
	}
	if len(fields) == 0 {
		return nil
	}
	line = fields[0]

	allow := false
	if strings.HasPrefix(line, "@@") {
		allow = true
		line = line[2:]
	}
	if line == "" {
		return nil
	}

	pattern, kind := parsePattern(line)
	if pattern == "" {
		return nil
	}
	return []*rule{buildRule(listID, personal, raw, pattern, kind, allow, mods)}
}

// parsePattern normalizes an AdBlock/hosts domain token into a pattern and
// its match kind. An empty pattern means the token is unsupported.
func parsePattern(token string) (string, matchKind) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", matchExact
	}
	if strings.HasPrefix(token, "||") {
		token = strings.TrimPrefix(token, "||")
		token = strings.TrimSuffix(token, "^")
		if token == "" || strings.ContainsAny(token, "/\\") {
			return "", matchExact
		}
	} else if strings.HasPrefix(token, "|") {
		// URL anchored rules (|http://...) are unsupported.
		return "", matchExact
	} else if strings.Contains(token, "://") {
		return "", matchExact
	} else {
		token = strings.TrimSuffix(token, "^")
		if strings.ContainsAny(token, "/\\") {
			return "", matchExact
		}
	}

	pattern := normalizeDomain(token)
	if pattern == "" || strings.ContainsAny(pattern, " \t") {
		return "", matchExact
	}
	if strings.Contains(pattern, "*") {
		return pattern, matchWildcard
	}
	// "||domain^" and plain domains match the domain and its subdomains.
	return pattern, matchSuffix
}

func buildRule(listID string, personal bool, raw, pattern string, kind matchKind, allow bool, mods string) *rule {
	important := false
	include, exclude := parseModifiers(mods, &important)
	r := newRule(listID, personal, raw, pattern, kind, allow, important)
	r.include = include
	r.exclude = exclude
	return r
}

func parseModifiers(mods string, important *bool) (map[uint16]struct{}, map[uint16]struct{}) {
	if mods == "" {
		return nil, nil
	}
	var include, exclude map[uint16]struct{}
	for _, mod := range strings.Split(mods, ",") {
		mod = strings.TrimSpace(mod)
		if mod == "" {
			continue
		}
		switch {
		case strings.EqualFold(mod, "important"):
			*important = true
		case strings.HasPrefix(strings.ToLower(mod), "dnstype="):
			spec := mod[len("dnstype="):]
			for _, part := range strings.Split(spec, "|") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				neg := strings.HasPrefix(part, "~")
				if neg {
					part = strings.TrimSpace(part[1:])
				}
				rrtype, ok := dns.StringToType[strings.ToUpper(part)]
				if !ok {
					continue
				}
				if neg {
					if exclude == nil {
						exclude = make(map[uint16]struct{})
					}
					exclude[rrtype] = struct{}{}
				} else {
					if include == nil {
						include = make(map[uint16]struct{})
					}
					include[rrtype] = struct{}{}
				}
			}
		default:
			// Unknown modifiers are ignored on purpose: filters often carry
			// browser-specific options that have no DNS meaning.
		}
	}
	return include, exclude
}

func normalizeDomain(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimSuffix(s, ".")
	s = strings.TrimPrefix(s, ".")
	return s
}

func normalizeQueryName(s string) string {
	return normalizeDomain(s)
}

func isBlockIP(ip net.IP) bool {
	return ip.IsUnspecified() || ip.IsLoopback()
}

func skipHostName(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	switch h {
	case "", "localhost", "localhost.localdomain", "local", "broadcasthost",
		"ip6-localhost", "ip6-loopback", "ip6-localnet", "ip6-mcastprefix",
		"ip6-allnodes", "ip6-allrouters", "0.0.0.0", "::", "::1":
		return true
	}
	return false
}

// globMatch matches s against a pattern where '*' matches any sequence of
// characters (including dots). Both inputs are expected to be lowercase.
func globMatch(pattern, s string) bool {
	return globMatchParts(splitGlob(pattern), s)
}

func splitGlob(pattern string) []string {
	return strings.Split(pattern, "*")
}

// globMatchParts is the allocation-free form of globMatch for rules that
// pre-split their pattern when loaded.
func globMatchParts(parts []string, s string) bool {
	if len(parts) == 0 {
		return s == ""
	}
	if len(parts) == 1 {
		return parts[0] == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for i := 1; i < len(parts); i++ {
		part := parts[i]
		if part == "" {
			continue
		}
		if i == len(parts)-1 {
			return strings.HasSuffix(s, part)
		}
		idx := strings.Index(s, part)
		if idx < 0 {
			return false
		}
		s = s[idx+len(part):]
	}
	return true
}
