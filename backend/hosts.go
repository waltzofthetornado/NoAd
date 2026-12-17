package main

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DomainSet is a set of normalized domain names. Lookups use suffix matching:
// a rule for "ads.example.com" also matches "cdn.ads.example.com".
type DomainSet map[string]struct{}

func (s DomainSet) ContainsSuffix(host string) bool {
	_, ok := s.MatchSuffix(host)
	return ok
}

// MatchSuffix returns the matched rule from the set. The rule is the suffix
// that was found, which can be shorter than the queried host.
func (s DomainSet) MatchSuffix(host string) (string, bool) {
	h := normalizeHost(host)
	if h == "" || net.ParseIP(h) != nil {
		return "", false
	}
	return s.matchSuffixNormalized(h)
}

func (s DomainSet) matchSuffixNormalized(h string) (string, bool) {
	for {
		if _, ok := s[h]; ok {
			return h, true
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			return "", false
		}
		h = h[i+1:]
	}
}

func makeDomainSet(domains []string) DomainSet {
	s := make(DomainSet, len(domains))
	for _, d := range domains {
		h := normalizeHost(d)
		if isValidDomain(h) {
			s[h] = struct{}{}
		}
	}
	return s
}

func ParseHostsData(data []byte) []string {
	seen := make(map[string]struct{})
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimSuffix(sc.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "[") {
			continue
		}
		domains, _ := parseHostLine(line)
		for _, d := range domains {
			seen[d] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// ParseHostsStrict is used for user supplied custom rules. It rejects a line
// that looks like a host rule but contains no valid domain. Comments and blank
// lines are accepted.
func ParseHostsStrict(data []byte) ([]string, error) {
	seen := make(map[string]struct{})
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(strings.TrimSuffix(sc.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		domains, ok := parseHostLine(line)
		if !ok {
			return nil, fmt.Errorf("第 %d 行不是有效的 hosts 规则：%s", n, truncateForError(line))
		}
		for _, d := range domains {
			seen[d] = struct{}{}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

func truncateForError(s string) string {
	r := []rune(s)
	if len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return s
}

// parseHostLine returns domains if the line is a supported hosts/adblock-style
// rule. ok is false only when the line's shape is not understood at all.
func parseHostLine(line string) (domains []string, ok bool) {
	line = stripInlineComment(line)
	line = strings.TrimSpace(line)
	if line == "" {
		return nil, true
	}
	if strings.HasPrefix(line, "@@") {
		return nil, true
	}
	if strings.HasPrefix(line, "||") {
		d, _ := domainFromABP(line[2:])
		if d == "" {
			// Allow localhost-style names in a block list to be silently skipped.
			if isLocalHostName(firstToken(line[2:])) {
				return nil, true
			}
			return nil, false
		}
		return []string{d}, true
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil, true
	}
	if ip := parseIPToken(fields[0]); ip {
		out := make([]string, 0, len(fields)-1)
		for _, f := range fields[1:] {
			if isLocalHostName(f) {
				continue
			}
			d, _ := domainFromABP(f)
			if !isValidDomain(d) {
				return nil, false
			}
			out = append(out, d)
		}
		return out, true
	}
	if len(fields) != 1 {
		return nil, false
	}
	tok := fields[0]
	if isLocalHostName(tok) {
		return nil, true
	}
	d, _ := domainFromABP(tok)
	if !isValidDomain(d) {
		return nil, false
	}
	return []string{d}, true
}

func stripInlineComment(s string) string {
	if i := strings.IndexByte(s, '#'); i >= 0 {
		return s[:i]
	}
	return s
}

func firstToken(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

func parseIPToken(tok string) bool {
	tok = strings.Trim(tok, "[]")
	if i := strings.IndexByte(tok, '%'); i >= 0 {
		tok = tok[:i]
	}
	return net.ParseIP(tok) != nil
}

// domainFromABP extracts a host from a token such as "example.com/path^" or
// "example.com^$third-party". The second return value reports whether a path
// or ABP option suffix was present.
func domainFromABP(tok string) (string, bool) {
	tok = strings.TrimSpace(tok)
	tok = strings.TrimPrefix(tok, "||")
	hasSuffix := false
	if i := strings.IndexAny(tok, "^$"); i >= 0 {
		tok = tok[:i]
		hasSuffix = true
	}
	if i := strings.IndexByte(tok, '/'); i >= 0 {
		tok = tok[:i]
		hasSuffix = true
	}
	tok = strings.TrimSpace(strings.TrimPrefix(tok, "*."))
	tok = strings.TrimPrefix(tok, ".")
	tok = strings.TrimSuffix(tok, ".")
	h := normalizeHost(tok)
	if !isValidDomain(h) {
		return "", false
	}
	return h, hasSuffix
}

var ignoredHostNames = map[string]struct{}{
	"localhost":             {},
	"localhost.localdomain": {},
	"local":                 {},
	"localdomain":           {},
	"broadcasthost":         {},
	"ip6-localhost":         {},
	"ip6-loopback":          {},
	"ip6-localnet":          {},
	"ip6-mcastprefix":       {},
	"ip6-allnodes":          {},
	"ip6-allrouters":        {},
	"ip6-allhosts":          {},
	"loopback":              {},
	"home.arpa":             {},
}

func isLocalHostName(h string) bool {
	_, ok := ignoredHostNames[normalizeHost(h)]
	return ok
}

func isValidDomain(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	if net.ParseIP(h) != nil {
		return false
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return false
	}
	for i, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		allDigits := true
		for j := 0; j < len(label); j++ {
			c := label[j]
			if c >= '0' && c <= '9' {
				continue
			}
			allDigits = false
			if c < 'a' || c > 'z' {
				if c != '-' {
					return false
				}
			}
		}
		if allDigits && i == len(labels)-1 {
			// A numeric TLD is not a hostname (IPv4 literals are rejected above).
			return false
		}
	}
	return true
}

func ParseAllowlistData(data []byte) []string {
	seen := make(map[string]struct{})
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimSuffix(sc.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		if d, ok := parseAllowLine(line); ok {
			seen[d] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

func parseAllowLine(line string) (string, bool) {
	line = stripInlineComment(line)
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "@@")
	line = strings.TrimPrefix(line, "||")
	if i := strings.IndexAny(line, "^/$"); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimPrefix(line, "*.")
	line = strings.TrimPrefix(line, ".")
	line = strings.TrimSuffix(line, ".")
	h := normalizeHost(line)
	if !isValidDomain(h) {
		return "", false
	}
	return h, true
}

// ParseAllowSourceData parses external allow rules. It accepts AdGuard-style
// allow rules, plain domains, and hosts-format allow sources.
func ParseAllowSourceData(data []byte) []string {
	seen := make(map[string]struct{})
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimSuffix(sc.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		if d, ok := parseAllowLine(line); ok {
			seen[d] = struct{}{}
			continue
		}
		if domains, ok := parseHostLine(line); ok {
			for _, d := range domains {
				seen[d] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

func ParseAllowlistStrict(data []byte) ([]string, error) {
	seen := make(map[string]struct{})
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(strings.TrimSuffix(sc.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		d, ok := parseAllowLine(line)
		if !ok {
			return nil, fmt.Errorf("第 %d 行不是有效的域名：%s", n, truncateForError(line))
		}
		seen[d] = struct{}{}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

// HostSet is the common domain matcher used by the DNS server and the HTTPS
// proxy. Allowlisted suffixes take precedence over block rules.
type HostSet struct {
	Block DomainSet
	Allow DomainSet
}

// HostMatch describes all domain rules matching a host. Both AllowRule and
// BlockRule can be set at the same time; in that case soft allow takes
// precedence for blocking decisions.
type HostMatch struct {
	AllowRule string
	BlockRule string
}

func (m HostMatch) IsAllowed() bool {
	return m.AllowRule != ""
}

func (m HostMatch) IsBlocked() bool {
	return m.BlockRule != "" && m.AllowRule == ""
}

// Match evaluates a host against both the allowlist and the block list without
// applying allowlist precedence. Callers use IsAllowed/IsBlocked for the
// effective decision.
func (h *HostSet) Match(host string) HostMatch {
	if h == nil {
		return HostMatch{}
	}
	host = normalizeHost(host)
	if host == "" || net.ParseIP(host) != nil {
		return HostMatch{}
	}
	var m HostMatch
	if rule, ok := h.Allow.matchSuffixNormalized(host); ok {
		m.AllowRule = rule
	}
	if rule, ok := h.Block.matchSuffixNormalized(host); ok {
		m.BlockRule = rule
	}
	return m
}

func NewHostSet(blockDomains, allowDomains []string) *HostSet {
	return &HostSet{Block: makeDomainSet(blockDomains), Allow: makeDomainSet(allowDomains)}
}

func (h *HostSet) Allowed(host string) bool {
	if h == nil {
		return false
	}
	return h.Allow.ContainsSuffix(host)
}

func (h *HostSet) Blocked(host string) bool {
	return h.Match(host).IsBlocked()
}

func (h *HostSet) Count() int {
	if h == nil {
		return 0
	}
	return len(h.Block)
}

// URLRule matches a host suffix plus an optional path glob. An empty Pattern
// blocks the whole host. Patterns are matched against the escaped path plus
// "?query" (when present). Only '*' is special and matches any sequence of
// characters, including '/'.
type URLRule struct {
	Host    string
	Pattern string
}

func (r URLRule) String() string {
	return r.Host + r.Pattern
}

type URLRuleSet struct {
	Rules []URLRule
}

// ParseURLRulesData parses the user's HTTPS URL rule file. Lines starting with
// '#' or '!' are comments. Both "example.com/ads/*" and the common ABP form
// "||example.com/ads^" are accepted. A trailing '^' means "prefix" and is
// translated to '*'.
func ParseURLRulesData(data []byte) ([]URLRule, error) {
	var rules []URLRule
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(strings.TrimSuffix(sc.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		if strings.HasPrefix(line, "@@") {
			continue
		}
		line = strings.TrimPrefix(line, "||")
		line = strings.TrimPrefix(line, "|http://")
		line = strings.TrimPrefix(line, "|https://")
		line = strings.TrimPrefix(line, "http://")
		line = strings.TrimPrefix(line, "https://")
		if i := strings.Index(line, "$"); i >= 0 {
			line = line[:i]
		}
		prefixMode := false
		if strings.HasSuffix(line, "^") {
			line = strings.TrimSuffix(line, "^")
			prefixMode = true
		}
		host := line
		path := ""
		if i := strings.IndexByte(line, '/'); i >= 0 {
			host = line[:i]
			path = line[i:]
		}
		host = strings.TrimPrefix(host, "*.")
		host = strings.TrimPrefix(host, ".")
		host = strings.TrimSuffix(host, ".")
		host = normalizeHost(host)
		if !isValidDomain(host) {
			return nil, fmt.Errorf("第 %d 行不是有效的 URL 规则：%s", n, truncateForError(strings.TrimSuffix(line, "\r")))
		}
		if path == "" {
			rules = append(rules, URLRule{Host: host})
			continue
		}
		if prefixMode {
			path += "*"
		}
		rules = append(rules, URLRule{Host: host, Pattern: path})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return rules, nil
}

func (u *URLRuleSet) Blocked(host, pathQuery string) bool {
	_, ok := u.Match(host, pathQuery)
	return ok
}

// Match returns the first URL rule that matches the host and escaped
// path-plus-query string.
func (u *URLRuleSet) Match(host, pathQuery string) (URLRule, bool) {
	if u == nil {
		return URLRule{}, false
	}
	host = normalizeHost(host)
	for _, r := range u.Rules {
		if !suffixMatch(host, r.Host) {
			continue
		}
		if r.Pattern == "" || globMatch(r.Pattern, pathQuery) {
			return r, true
		}
	}
	return URLRule{}, false
}

func suffixMatch(host, suffix string) bool {
	return host == suffix || strings.HasSuffix(host, "."+suffix)
}

// globMatch implements '*' as the only wildcard. Matching is case-sensitive
// because URL paths are case-sensitive.
func globMatch(pattern, s string) bool {
	pi, si := 0, 0
	star, match := -1, 0
	for si < len(s) {
		if pi < len(pattern) && pattern[pi] == '*' {
			star = pi
			match = si
			pi++
		} else if pi < len(pattern) && pattern[pi] == s[si] {
			pi++
			si++
			if pi == len(pattern) && si < len(s) {
				if star >= 0 {
					pi = star + 1
					match++
					si = match
				} else {
					return false
				}
			}
		} else if star >= 0 {
			pi = star + 1
			match++
			si = match
		} else {
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

func ParseBypassData(data []byte) []string {
	return ParseAllowlistData(data)
}

func ParseBypassStrict(data []byte) ([]string, error) {
	return ParseAllowlistStrict(data)
}

func loadDomainsFile(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return ParseHostsData(b)
}

func loadAllowlistFile(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return ParseAllowlistData(b)
}

func loadURLRulesFile(path string) (*URLRuleSet, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &URLRuleSet{}, nil
		}
		return nil, err
	}
	rules, err := ParseURLRulesData(b)
	if err != nil {
		return nil, err
	}
	return &URLRuleSet{Rules: rules}, nil
}

func loadHostSet(dataDir string) (*HostSet, error) {
	hosts, err := os.ReadFile(filepath.Join(dataDir, "hosts"))
	if err != nil {
		return nil, err
	}
	allow, _ := os.ReadFile(filepath.Join(dataDir, "allowlist.txt"))
	generatedAllow, _ := os.ReadFile(filepath.Join(dataDir, allowGeneratedFileName))
	allowDomains := ParseAllowlistData(allow)
	allowDomains = append(allowDomains, ParseAllowlistData(generatedAllow)...)
	return NewHostSet(ParseHostsData(hosts), allowDomains), nil
}
