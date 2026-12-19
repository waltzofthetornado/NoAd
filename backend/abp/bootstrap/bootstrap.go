// Package bootstrap resolves the host names of encrypted upstreams (DoT/DoH)
// and of remote subscription downloads through explicit IP DNS servers.
//
// The module redirects port 53 to its own listener, and inside the root
// network namespace there is no reliable /etc/resolv.conf. Go's default
// resolver then falls back to 127.0.0.1:53, which is the very listener that is
// waiting for this lookup: every DoT/DoH dial or subscription download would
// deadlock against itself. This package never consults net.DefaultResolver; it
// asks configured plain-IP servers (default 223.5.5.5 and 119.29.29.29) and
// dials the returned addresses directly.
//
// Offline tests that inject their own *http.Client or DialContext never reach
// this resolver, and literal IP addresses are dialed without any lookup.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"noad/abp/socketmark"
)

const (
	// DefaultTimeout bounds one bootstrap lookup.
	DefaultTimeout = 3 * time.Second
	// maxCacheTTL caps how long a resolved address is reused.
	maxCacheTTL = 10 * time.Minute
	// minCacheTTL keeps very short TTLs from hammering the bootstrap servers.
	minCacheTTL = 30 * time.Second
)

// defaultServers answer bootstrap lookups when the configuration names none.
var defaultServers = []string{"223.5.5.5:53", "119.29.29.29:53"}

// Servers normalizes configured bootstrap servers. Only literal IP addresses
// are accepted: a host name would need the resolver this package replaces.
// An empty or fully invalid list falls back to defaultServers.
func Servers(configured []string) []string {
	out := make([]string, 0, len(configured))
	for _, raw := range configured {
		if server, ok := normalizeServer(raw); ok {
			out = append(out, server)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), defaultServers...)
	}
	return out
}

func normalizeServer(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	host, port, err := net.SplitHostPort(raw)
	if err != nil {
		host, port = raw, "53"
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return "", false
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", false
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), true
}

type cacheEntry struct {
	addrs   []net.IP
	expires time.Time
}

// Resolver resolves host names through explicit IP DNS servers and dials the
// result directly. It is safe for concurrent use.
type Resolver struct {
	servers []string
	timeout time.Duration
	// mark is the SO_MARK of outgoing bootstrap lookups (0 disables it).
	// SetSocketMark must run before the first lookup.
	mark int

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// New builds a resolver. An empty server list selects the public defaults.
func New(configured []string, timeout time.Duration) *Resolver {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Resolver{
		servers: Servers(configured),
		timeout: timeout,
		cache:   make(map[string]cacheEntry),
	}
}

// SetSocketMark marks outgoing bootstrap sockets with SO_MARK so per-app
// policy routing lets them reach the configured plain servers. 0 disables it.
func (r *Resolver) SetSocketMark(mark int) {
	if r == nil {
		return
	}
	r.mark = mark
}

// Servers reports the normalized bootstrap servers in use.
func (r *Resolver) Servers() []string {
	if r == nil {
		return Servers(nil)
	}
	return append([]string(nil), r.servers...)
}

// LookupHost resolves host to its addresses. Literal IPs are returned as-is.
func (r *Resolver) LookupHost(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" {
		return nil, errors.New("bootstrap: empty host name")
	}
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	if r == nil {
		return nil, errors.New("bootstrap: nil resolver")
	}
	host = strings.ToLower(host)
	if addrs, ok := r.cached(host); ok {
		return addrs, nil
	}
	addrs, ttl, err := r.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	r.store(host, addrs, ttl)
	return addrs, nil
}

// DialContext resolves address with the bootstrap servers and dials the first
// usable address. A literal IP is dialed directly, so local test servers never
// trigger a lookup.
func (r *Resolver) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("bootstrap: dial %q: %w", address, err)
	}
	dialer := &net.Dialer{Timeout: r.lookupTimeout(), Control: socketmark.Control(r.mark)}
	if ip := net.ParseIP(host); ip != nil {
		return dialer.DialContext(ctx, network, net.JoinHostPort(host, port))
	}
	addrs, err := r.LookupHost(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("bootstrap: resolve %s: %w", host, err)
	}
	var lastErr error
	for _, ip := range addrs {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("bootstrap: no usable address for %s", host)
	}
	return nil, lastErr
}

func (r *Resolver) lookupTimeout() time.Duration {
	if r == nil || r.timeout <= 0 {
		return DefaultTimeout
	}
	return r.timeout
}

// Flush drops every cached bootstrap answer. A network switch invalidates the
// addresses resolved on the previous network, so callers reset them instead of
// dialing a stale encrypted upstream until the entry TTLs out.
func (r *Resolver) Flush() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.cache = make(map[string]cacheEntry)
	r.mu.Unlock()
}

func (r *Resolver) cached(host string) ([]net.IP, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.cache[host]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expires) {
		delete(r.cache, host)
		return nil, false
	}
	return entry.addrs, true
}

func (r *Resolver) store(host string, addrs []net.IP, ttl time.Duration) {
	if ttl < minCacheTTL {
		ttl = minCacheTTL
	}
	if ttl > maxCacheTTL {
		ttl = maxCacheTTL
	}
	r.mu.Lock()
	r.cache[host] = cacheEntry{addrs: addrs, expires: time.Now().Add(ttl)}
	r.mu.Unlock()
}

func (r *Resolver) resolve(ctx context.Context, host string) ([]net.IP, time.Duration, error) {
	var (
		addrs   []net.IP
		ttl     uint32
		lastErr error
	)
	for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
		resp, err := r.query(ctx, dns.Fqdn(host), qtype)
		if err != nil {
			lastErr = err
			continue
		}
		found, minTTL := addressesFrom(resp)
		if len(found) == 0 {
			continue
		}
		addrs = append(addrs, found...)
		if ttl == 0 || minTTL < ttl {
			ttl = minTTL
		}
	}
	if len(addrs) == 0 {
		if lastErr == nil {
			lastErr = errors.New("no address record")
		}
		return nil, 0, fmt.Errorf("bootstrap: %s: %w", host, lastErr)
	}
	return addrs, time.Duration(ttl) * time.Second, nil
}

func (r *Resolver) query(ctx context.Context, name string, qtype uint16) (*dns.Msg, error) {
	req := new(dns.Msg)
	req.SetQuestion(name, qtype)
	req.RecursionDesired = true
	client := &dns.Client{Timeout: r.timeout, Dialer: &net.Dialer{Timeout: r.timeout, Control: socketmark.Control(r.mark)}}
	var lastErr error
	for _, server := range r.servers {
		resp, _, err := client.ExchangeContext(ctx, req, server)
		if err != nil {
			lastErr = err
			continue
		}
		if resp == nil {
			lastErr = errors.New("empty response")
			continue
		}
		if resp.Rcode != dns.RcodeSuccess {
			lastErr = fmt.Errorf("%s answered %s", server, dns.RcodeToString[resp.Rcode])
			continue
		}
		return resp, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no bootstrap servers")
	}
	return nil, lastErr
}

func addressesFrom(msg *dns.Msg) ([]net.IP, uint32) {
	var (
		addrs []net.IP
		ttl   uint32
		seen  = make(map[string]bool)
	)
	for _, rr := range msg.Answer {
		var (
			ip net.IP
			h  dns.RR_Header
		)
		switch record := rr.(type) {
		case *dns.A:
			ip, h = record.A, record.Hdr
		case *dns.AAAA:
			ip, h = record.AAAA, record.Hdr
		default:
			continue
		}
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
			continue
		}
		key := ip.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		addrs = append(addrs, ip)
		if ttl == 0 || h.Ttl < ttl {
			ttl = h.Ttl
		}
	}
	return addrs, ttl
}
