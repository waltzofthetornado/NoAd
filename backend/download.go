package main

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxRuleDownload  = 24 << 20
	dnsClientTimeout = 3 * time.Second
)

type directResolver struct {
	upstreams []string
	mu        sync.Mutex
	cache     map[string]resolveEntry
}

type resolveEntry struct {
	ips    []net.IP
	expiry time.Time
}

func newDirectResolver(upstreams []string) *directResolver {
	if len(upstreams) == 0 {
		upstreams = defaultConfig().DNSUpstreams
	}
	return &directResolver{upstreams: upstreams, cache: make(map[string]resolveEntry)}
}

// Lookup resolves a hostname using raw DNS queries to the configured upstreams
// instead of the Android system resolver. This lets rule downloads work even
// before or without Android's resolver configuration.
func (r *directResolver) Lookup(ctx context.Context, host string) ([]net.IP, error) {
	host = normalizeHost(host)
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	if !isValidDomain(host) {
		return nil, fmt.Errorf("invalid hostname %q", host)
	}
	r.mu.Lock()
	if e, ok := r.cache[host]; ok && time.Now().Before(e.expiry) {
		ips := append([]net.IP(nil), e.ips...)
		r.mu.Unlock()
		return ips, nil
	}
	r.mu.Unlock()

	var ips []net.IP
	seen := make(map[string]struct{})
	for _, qtype := range []uint16{1, 28} { // A, AAAA
		query, id := buildDNSQuery(host, qtype)
		reply, err := exchangeRawDNS(ctx, query, r.upstreams, dnsClientTimeout)
		if err != nil || len(reply) < 12 || binary.BigEndian.Uint16(reply[0:2]) != id {
			continue
		}
		recs, err := parseDNSAnswers(reply)
		if err != nil {
			continue
		}
		for _, ip := range recs {
			if _, ok := seen[ip.String()]; ok {
				continue
			}
			seen[ip.String()] = struct{}{}
			ips = append(ips, ip)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("cannot resolve %s", host)
	}
	// Prefer IPv4, then IPv6. Most mobile networks and upstreams still perform
	// best over IPv4, and it avoids long delays on IPv4-only networks.
	pref := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		if ip.To4() != nil {
			pref = append(pref, ip)
		}
	}
	for _, ip := range ips {
		if ip.To4() == nil {
			pref = append(pref, ip)
		}
	}
	r.mu.Lock()
	r.cache[host] = resolveEntry{ips: append([]net.IP(nil), pref...), expiry: time.Now().Add(5 * time.Minute)}
	r.mu.Unlock()
	return pref, nil
}

func (r *directResolver) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		ips, err = r.Lookup(ctx, host)
		if err != nil {
			return nil, err
		}
	}
	if len(ips) == 1 {
		dialer := markedDialer(8 * time.Second)
		return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ips[0].String(), port))
	}
	// Race all resolved addresses. Mobile networks often blackhole some CDN
	// addresses; trying them sequentially makes every rule update take tens of
	// seconds. The first successful connection wins and the rest are canceled.
	type dialResult struct {
		conn net.Conn
		err  error
	}
	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan dialResult, len(ips))
	var won atomic.Bool
	for _, ip := range ips {
		go func(ip net.IP) {
			dialer := markedDialer(6 * time.Second)
			c, err := dialer.DialContext(raceCtx, "tcp", net.JoinHostPort(ip.String(), port))
			if err == nil && !won.CompareAndSwap(false, true) {
				_ = c.Close()
				results <- dialResult{err: fmt.Errorf("another address won")}
				return
			}
			results <- dialResult{conn: c, err: err}
		}(ip)
	}
	var lastErr error
	for i := 0; i < len(ips); i++ {
		r := <-results
		if r.err == nil {
			cancel()
			return r.conn, nil
		}
		lastErr = r.err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no address for %s", host)
	}
	return nil, lastErr
}

func newRuleHTTPClient(dataDir string) *http.Client {
	cfg := LoadConfig(dataDir)
	upstreams, err := parseUpstreams(strings.Join(cfg.DNSUpstreams, " "))
	if err != nil {
		upstreams = defaultConfig().DNSUpstreams
	}
	r := newDirectResolver(upstreams)
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           r.DialContext,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: systemRootPool()},
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		ExpectContinueTimeout: time.Second,
		MaxIdleConns:          4,
	}
	return &http.Client{Transport: tr, Timeout: 120 * time.Second}
}

func downloadURL(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NoAd/"+Version+" (Magisk module)")
	req.Header.Set("Accept", "text/plain, */*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.CopyN(io.Discard, resp.Body, 4096)
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRuleDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxRuleDownload {
		return nil, fmt.Errorf("response exceeds %d MiB", maxRuleDownload>>20)
	}
	return data, nil
}

func normalizeUpstreamList(upstreams []string) []string {
	out := make([]string, 0, len(upstreams))
	for _, u := range upstreams {
		if n, err := normalizeUpstream(u); err == nil {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		out = defaultConfig().DNSUpstreams
	}
	return out
}

func exchangeRawDNS(ctx context.Context, query []byte, upstreams []string, timeout time.Duration) ([]byte, error) {
	upstreams = normalizeUpstreamList(upstreams)
	var lastErr error
	for _, up := range upstreams {
		deadline := time.Now().Add(timeout)
		endpoint := upstreamEndpoint(up)
		reply, err := exchangeRawDNSOne(ctx, query, endpoint, "udp", deadline)
		if err != nil {
			// A few networks drop fragmented/EDNS UDP replies; trying the other
			// upstream usually resolves it.
			lastErr = err
			continue
		}
		if dnsFlags(reply)&0x0200 != 0 {
			if r2, err2 := exchangeRawDNSOne(ctx, query, endpoint, "tcp", time.Now().Add(timeout)); err2 == nil {
				return r2, nil
			}
		}
		return reply, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no upstream replied")
	}
	return nil, lastErr
}

func exchangeRawDNSOne(ctx context.Context, query []byte, upstream, network string, deadline time.Time) ([]byte, error) {
	d := markedDialer(time.Until(deadline))
	if d.Timeout <= 0 {
		d.Timeout = time.Second
	}
	c, err := d.DialContext(ctx, network, upstream)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(deadline)
	if network == "udp" {
		if _, err := c.Write(query); err != nil {
			return nil, err
		}
		buf := make([]byte, 65535)
		n, err := c.Read(buf)
		if err != nil {
			return nil, err
		}
		return buf[:n], nil
	}
	if len(query) > 65535 {
		return nil, fmt.Errorf("dns query too large")
	}
	frame := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(frame[:2], uint16(len(query)))
	copy(frame[2:], query)
	if _, err := c.Write(frame); err != nil {
		return nil, err
	}
	var lenb [2]byte
	if _, err := io.ReadFull(c, lenb[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(lenb[:]))
	if n < 12 || n > 65535 {
		return nil, fmt.Errorf("invalid dns frame")
	}
	resp := make([]byte, n)
	if _, err := io.ReadFull(c, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func parseUpstreamPort(up string) (string, int) {
	if h, p, err := net.SplitHostPort(up); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			return h, n
		}
		return h, 53
	}
	return up, 53
}

func upstreamEndpoint(up string) string {
	h, p := parseUpstreamPort(up)
	return net.JoinHostPort(h, strconv.Itoa(p))
}

func readSourceGroups(dataDir string) ([][]string, error) {
	return readSourceGroupsFile(dataDir, sourcesFileName)
}

func readAllowSourceGroups(dataDir string) ([][]string, error) {
	return readSourceGroupsFile(dataDir, sourcesAllowFileName)
}

func readSourceGroupsFile(dataDir, fileName string) ([][]string, error) {
	b, err := os.ReadFile(filepath.Join(dataDir, fileName))
	if err != nil {
		return nil, err
	}
	var groups [][]string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		// A line can contain one or more fallback URLs separated by '|' or
		// whitespace. The group is considered successful if any URL works.
		fields := strings.Fields(strings.ReplaceAll(line, "|", " "))
		if len(fields) > 0 {
			groups = append(groups, fields)
		}
	}
	return groups, nil
}

func isTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "timeout")
}
