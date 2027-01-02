// Package upstream implements DNS upstream transports (UDP, TCP, DoT, DoH)
// with load balancing, parallel/fastest racing, fallback and a bounded LRU
// response cache.
package upstream

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"

	"noad/abp/bootstrap"
	"noad/abp/socketmark"
)

// Mode selects how multiple upstream servers are used.
type Mode string

const (
	// ModeLoadBalance sends each query to the next upstream (round robin).
	ModeLoadBalance Mode = "load_balance"
	// ModeParallel queries all upstreams and returns the first valid reply.
	ModeParallel Mode = "parallel"
	// ModeFastestAddr queries all upstreams and prefers the first reply that
	// carries answer records (appropriate for address lookups).
	ModeFastestAddr Mode = "fastest_addr"
)

// ParseMode normalizes a mode name. The empty string selects load_balance.
func ParseMode(s string) (Mode, error) {
	switch strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "-", "_")) {
	case "", string(ModeLoadBalance):
		return ModeLoadBalance, nil
	case string(ModeParallel):
		return ModeParallel, nil
	case string(ModeFastestAddr):
		return ModeFastestAddr, nil
	}
	return "", fmt.Errorf("upstream: unknown mode %q", s)
}

// Config configures a Client.
type Config struct {
	CacheEvent func(bool)
	// Mode defaults to ModeLoadBalance.
	Mode Mode
	// Servers is a list of upstream endpoints. Supported forms:
	//   host[:port]        UDP (port 53)
	//   udp://host[:port]  UDP
	//   tcp://host[:port]  TCP
	//   tls://host[:port]  DNS over TLS (port 853)
	//   https://host/path  DNS over HTTPS (path defaults to /dns-query)
	Servers []string
	// Fallback is used when every primary server fails.
	Fallback []string
	// Timeout bounds a single upstream exchange. Defaults to 5s.
	Timeout time.Duration
	// CacheSize is the number of cached responses. 0 selects the default
	// (4096), a negative value disables caching.
	CacheSize int
	// CacheMaxTTL caps how long responses may stay cached. Defaults to 1h.
	CacheMaxTTL time.Duration
	// OptimisticCache serves expired cache entries (TTL lowered to 5s) while
	// a single background lookup refreshes them. Missing means enabled.
	OptimisticCache *bool
	// OptimisticGrace bounds how long an expired entry may still be served.
	// Defaults to 24h.
	OptimisticGrace time.Duration
	// Bootstrap lists the plain-IP DNS servers used to resolve DoT/DoH host
	// names. Empty selects 223.5.5.5:53 and 119.29.29.29:53. The system
	// resolver is never used, because the module redirects port 53 to itself.
	Bootstrap []string
	// TLSConfig is used for DoT and (unless HTTPClient is set) DoH.
	TLSConfig *tls.Config
	// HTTPClient overrides the client used for DoH. Useful for tests.
	HTTPClient *http.Client
	// SocketMark is the SO_MARK applied to every outgoing resolver socket so
	// per-app policy routing lets the resolver's own upstream bypass the
	// takeover. 0 disables it.
	SocketMark int

	// resolver is built once in New when an encrypted endpoint needs it.
	resolver *bootstrap.Resolver
}

// Client is a concurrency-safe DNS upstream client.
type inFlight struct {
	done chan struct{}
	resp *dns.Msg
	err  error
}

type Client struct {
	cacheEvent func(bool)
	mode       Mode
	servers    []*endpoint
	fallbacks  []*endpoint
	timeout    time.Duration
	cache      *Cache
	next       atomic.Uint64
	closed     atomic.Bool

	optimistic bool
	grace      time.Duration
	bgCtx      context.Context
	bgCancel   context.CancelFunc
	bgWG       sync.WaitGroup
	// resolver, when set, resolves encrypted endpoint host names through the
	// bootstrap servers. ResetNetwork flushes its cached addresses.
	resolver *bootstrap.Resolver
	// refreshMu guards the single-flight keys and the refresh breaker state.
	refreshMu  sync.Mutex
	refreshing map[cacheKey]struct{}
	// refreshQ is the bounded queue drained by the fixed refresh worker pool.
	// A full queue drops the refresh instead of growing goroutines, so a weak
	// or offline network cannot turn a burst of expired names into an
	// unbounded upstream storm, and Exchange never waits on it.
	refreshQ chan *dns.Msg
	// failures counts consecutive upstream errors; once it reaches
	// refreshFailLimit the breaker pauses background refreshes for
	// refreshCooldown. Any successful exchange clears it again.
	failures      int
	cooldownUntil time.Time
	closeOnce     sync.Once
	flightMu      sync.Mutex
	flights       map[cacheKey]*inFlight
}

// ErrClosed is returned after Close.
var ErrClosed = errors.New("upstream: client closed")

// ErrNoPlainEndpoint is returned by ExchangePlain when no plaintext upstream
// is configured.
var ErrNoPlainEndpoint = errors.New("upstream: no plaintext upstream configured")

const (
	defaultCacheSize       = 4096
	defaultOptimisticGrace = 24 * time.Hour
	// refreshWorkers is the fixed background refresh pool size.
	refreshWorkers = 6
	// refreshQueueSize bounds the pending refresh queue. Extra refreshes are
	// dropped: a stale answer is already on the wire, and the next query for
	// the name retries the refresh.
	refreshQueueSize = 64
	// refreshFailLimit is the number of consecutive upstream failures that
	// trips the refresh breaker.
	refreshFailLimit = 5
	// refreshCooldown is how long the tripped breaker pauses refreshes. After
	// the cooldown one failed refresh trips it again, so an offline device
	// probes upstream at most once per cooldown instead of every query.
	refreshCooldown = 30 * time.Second
	// refreshTimeout bounds one background refresh. It is shorter than the
	// interactive timeout: a stale answer is already on the wire, so a slow
	// refresh must not hold a worker slot for the whole request budget.
	refreshTimeout = 3 * time.Second
)

// New creates a Client from cfg.
func New(cfg Config) (*Client, error) {
	if len(cfg.Servers) == 0 {
		return nil, errors.New("upstream: no servers configured")
	}
	mode := cfg.Mode
	if mode == "" {
		mode = ModeLoadBalance
	}
	switch mode {
	case ModeLoadBalance, ModeParallel, ModeFastestAddr:
	default:
		return nil, fmt.Errorf("upstream: unknown mode %q", mode)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	optimistic := true
	if cfg.OptimisticCache != nil {
		optimistic = *cfg.OptimisticCache
	}
	grace := cfg.OptimisticGrace
	if grace <= 0 {
		grace = defaultOptimisticGrace
	}

	c := &Client{
		cacheEvent: cfg.CacheEvent,
		mode:       mode,
		timeout:    timeout,
		optimistic: optimistic,
		grace:      grace,
		refreshing: make(map[cacheKey]struct{}),
		refreshQ:   make(chan *dns.Msg, refreshQueueSize),
		flights:    make(map[cacheKey]*inFlight),
	}
	c.bgCtx, c.bgCancel = context.WithCancel(context.Background())
	if needsBootstrap(cfg.Servers, cfg.Fallback) {
		cfg.resolver = bootstrap.New(cfg.Bootstrap, timeout)
		cfg.resolver.SetSocketMark(cfg.SocketMark)
	}
	c.resolver = cfg.resolver
	for _, raw := range cfg.Servers {
		ep, err := newEndpoint(raw, cfg, timeout)
		if err != nil {
			return nil, err
		}
		c.servers = append(c.servers, ep)
	}
	for _, raw := range cfg.Fallback {
		ep, err := newEndpoint(raw, cfg, timeout)
		if err != nil {
			return nil, err
		}
		c.fallbacks = append(c.fallbacks, ep)
	}

	switch {
	case cfg.CacheSize < 0:
		// caching disabled
	case cfg.CacheSize == 0:
		c.cache = NewCache(defaultCacheSize, effectiveMaxTTL(cfg.CacheMaxTTL))
	default:
		c.cache = NewCache(cfg.CacheSize, effectiveMaxTTL(cfg.CacheMaxTTL))
	}
	// Stale serving is the only producer of refresh jobs.
	if c.cache != nil && c.optimistic {
		for i := 0; i < refreshWorkers; i++ {
			c.bgWG.Add(1)
			go c.refreshWorker()
		}
	}
	return c, nil
}

func effectiveMaxTTL(d time.Duration) time.Duration {
	if d <= 0 {
		return time.Hour
	}
	return d
}

// needsBootstrap reports whether any endpoint carries a host name, which only
// DoT and DoH may do. Plain UDP/TCP upstreams are validated as literal IPs.
func needsBootstrap(groups ...[]string) bool {
	for _, group := range groups {
		for _, raw := range group {
			lower := strings.ToLower(strings.TrimSpace(raw))
			if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "tls://") {
				return true
			}
		}
	}
	return false
}

// Exchange resolves req, honoring the configured mode, fallback and cache.
func (c *Client) Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	if c == nil {
		return nil, errors.New("upstream: nil client")
	}
	if req == nil || len(req.Question) == 0 {
		return nil, errors.New("upstream: request has no question")
	}
	if c.closed.Load() {
		return nil, ErrClosed
	}
	if c.cache != nil {
		grace := time.Duration(0)
		if c.optimistic {
			grace = c.grace
		}
		msg, stale, ok := c.cache.lookup(req.Question[0], grace)
		if c.cacheEvent != nil {
			c.cacheEvent(ok)
		}
		if ok {
			// The cached answer carries the transaction ID of the query that
			// populated it; DNS clients drop replies whose ID does not match.
			msg.Id = req.Id
			if stale {
				c.refresh(req)
			}
			return msg, nil
		}
	}

	key := keyFromQuestion(req.Question[0])
	c.flightMu.Lock()
	if current, ok := c.flights[key]; ok {
		c.flightMu.Unlock()
		select {
		case <-current.done:
			if current.resp == nil {
				return nil, current.err
			}
			resp := current.resp.Copy()
			resp.Id = req.Id
			return resp, current.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	current := &inFlight{done: make(chan struct{})}
	c.flights[key] = current
	c.flightMu.Unlock()

	resp, err := c.query(ctx, req)
	if err != nil {
		c.recordFailure()
	} else {
		c.recordSuccess()
		if c.cache != nil {
			c.cache.Put(req.Question[0], resp)
		}
	}
	current.resp, current.err = resp, err
	c.flightMu.Lock()
	delete(c.flights, key)
	close(current.done)
	c.flightMu.Unlock()
	return resp, err
}

// ExchangePlain resolves req through plaintext UDP/TCP endpoints only and
// bypasses the response cache. It exists for the RFC 7050 NAT64 prefix probe,
// which must work on an IPv6-only network where the configured DoH/DoT
// endpoints are unreachable.
func (c *Client) ExchangePlain(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	if c == nil {
		return nil, errors.New("upstream: nil client")
	}
	if req == nil || len(req.Question) == 0 {
		return nil, errors.New("upstream: request has no question")
	}
	if c.closed.Load() {
		return nil, ErrClosed
	}
	eps := plainEndpoints(c.servers)
	if len(eps) == 0 {
		eps = plainEndpoints(c.fallbacks)
	}
	if len(eps) == 0 {
		return nil, ErrNoPlainEndpoint
	}
	resp, err := c.queryEndpoints(ctx, eps, req)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("upstream: empty response")
	}
	return resp, nil
}

// plainEndpoints keeps the endpoints that need no TLS and no bootstrap lookup.
func plainEndpoints(in []*endpoint) []*endpoint {
	out := make([]*endpoint, 0, len(in))
	for _, ep := range in {
		if ep.kind == endpointUDP || ep.kind == endpointTCP {
			out = append(out, ep)
		}
	}
	return out
}

// refresh queues at most one background refresh per cache key. Concurrent
// stale hits share the in-flight refresh instead of hammering the upstream.
// It never blocks: a full queue or an open breaker drops the refresh, and the
// stale answer stays on the wire.
func (c *Client) refresh(req *dns.Msg) {
	if c == nil || c.cache == nil || req == nil || len(req.Question) == 0 {
		return
	}
	key := keyFromQuestion(req.Question[0])
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	if c.closed.Load() || time.Now().Before(c.cooldownUntil) {
		return
	}
	if _, busy := c.refreshing[key]; busy {
		return
	}
	// The caller may reuse its request message once Exchange returns, so the
	// queued copy is private.
	select {
	case c.refreshQ <- req.Copy():
		c.refreshing[key] = struct{}{}
	default:
		// Queue full: drop this refresh.
	}
}

func (c *Client) refreshWorker() {
	defer c.bgWG.Done()
	for {
		select {
		case <-c.bgCtx.Done():
			return
		case req := <-c.refreshQ:
			c.runRefresh(req)
		}
	}
}

func (c *Client) runRefresh(req *dns.Msg) {
	q := req.Question[0]
	defer func() {
		c.refreshMu.Lock()
		delete(c.refreshing, keyFromQuestion(q))
		c.refreshMu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(c.bgCtx, refreshTimeout)
	defer cancel()
	resp, err := c.query(ctx, req)
	if err != nil || resp == nil {
		c.recordFailure()
		return
	}
	c.recordSuccess()
	if c.closed.Load() {
		return
	}
	if !c.cache.Put(q, resp) {
		// The refreshed answer is not cacheable (for example NXDOMAIN
		// without SOA); stop serving the outdated stale entry.
		c.cache.Delete(q)
	}
}

// recordFailure counts one upstream error and trips the breaker at the limit.
func (c *Client) recordFailure() {
	c.refreshMu.Lock()
	c.failures++
	if c.failures >= refreshFailLimit {
		c.cooldownUntil = time.Now().Add(refreshCooldown)
	}
	c.refreshMu.Unlock()
}

// recordSuccess clears the breaker: one answered query means the network is
// back, so refreshing may resume immediately instead of after the cooldown.
func (c *Client) recordSuccess() {
	c.refreshMu.Lock()
	c.failures = 0
	c.cooldownUntil = time.Time{}
	c.refreshMu.Unlock()
}

func (c *Client) query(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	resp, err := c.queryEndpoints(ctx, c.servers, req)
	if err == nil {
		return resp, nil
	}
	primaryErr := err
	if len(c.fallbacks) == 0 {
		return nil, err
	}
	resp, ferr := c.queryEndpoints(ctx, c.fallbacks, req)
	if ferr == nil {
		return resp, nil
	}
	return nil, fmt.Errorf("upstream: primary failed: %w; fallback failed: %w", primaryErr, ferr)
}

func (c *Client) queryEndpoints(ctx context.Context, eps []*endpoint, req *dns.Msg) (*dns.Msg, error) {
	if len(eps) == 0 {
		return nil, errors.New("upstream: no endpoints")
	}
	switch c.mode {
	case ModeParallel:
		return raceEndpoints(ctx, eps, req, false)
	case ModeFastestAddr:
		return raceEndpoints(ctx, eps, req, true)
	default:
		return loadBalance(ctx, eps, &c.next, req)
	}
}

func loadBalance(ctx context.Context, eps []*endpoint, next *atomic.Uint64, req *dns.Msg) (*dns.Msg, error) {
	start := int(next.Add(1)-1) % len(eps)
	var lastErr error
	for i := 0; i < len(eps); i++ {
		ep := eps[(start+i)%len(eps)]
		resp, err := ep.exchange(ctx, req)
		if err == nil && resp != nil {
			return resp, nil
		}
		if err == nil {
			err = errors.New("empty response")
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, fmt.Errorf("upstream: all servers failed: %w", lastErr)
}

type exchangeResult struct {
	resp *dns.Msg
	err  error
}

func raceEndpoints(ctx context.Context, eps []*endpoint, req *dns.Msg, preferAnswers bool) (*dns.Msg, error) {
	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	ch := make(chan exchangeResult, len(eps))
	for _, ep := range eps {
		ep := ep
		go func() {
			resp, err := ep.exchange(raceCtx, req)
			ch <- exchangeResult{resp: resp, err: err}
		}()
	}

	var first *dns.Msg
	var lastErr error
	for i := 0; i < len(eps); i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case res := <-ch:
			if res.err != nil || res.resp == nil {
				if res.err != nil {
					lastErr = res.err
				}
				continue
			}
			if !preferAnswers {
				return res.resp, nil
			}
			if first == nil {
				first = res.resp
			}
			if len(res.resp.Answer) > 0 {
				return res.resp, nil
			}
		}
	}
	if first != nil {
		return first, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no upstream response")
	}
	return nil, fmt.Errorf("upstream: all servers failed: %w", lastErr)
}

// Describe returns a short human-readable summary of the configured
// upstreams (mode and server addresses). It is used for query log reporting.
func (c *Client) Describe() string {
	if c == nil || len(c.servers) == 0 {
		return ""
	}
	parts := make([]string, 0, len(c.servers))
	for _, ep := range c.servers {
		parts = append(parts, ep.raw)
	}
	return string(c.mode) + " " + strings.Join(parts, ",")
}

// ClearCache drops all cached responses.
func (c *Client) ClearCache() {
	if c == nil || c.cache == nil {
		return
	}
	c.cache.Clear()
}

// ResetNetwork re-arms the client after a network switch (Wi-Fi <-> mobile,
// captive portal, VPN teardown). It releases pooled connections that belong to
// the previous network, invalidates cached answers and bootstrap addresses
// resolved there, and resets the background-refresh breaker so recovery is
// immediate instead of waiting for the cooldown.
//
// In-flight lookups keep using the connection they already established; only
// idle pool entries are dropped, so no query is interrupted.
func (c *Client) ResetNetwork() {
	if c == nil {
		return
	}
	for _, ep := range c.servers {
		ep.resetConnections()
	}
	for _, ep := range c.fallbacks {
		ep.resetConnections()
	}
	if c.resolver != nil {
		c.resolver.Flush()
	}
	if c.cache != nil {
		c.cache.BumpGeneration()
	}
	c.refreshMu.Lock()
	c.failures = 0
	c.cooldownUntil = time.Time{}
	for key := range c.refreshing {
		delete(c.refreshing, key)
	}
	c.refreshMu.Unlock()
}

// CacheLen reports the number of cached responses (0 when caching is off).
func (c *Client) CacheLen() int {
	if c == nil || c.cache == nil {
		return 0
	}
	return c.cache.Len()
}

// Close releases resources and waits for background optimistic refreshes to
// finish or be cancelled. The client must not be used afterwards.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		c.refreshMu.Lock()
		c.closed.Store(true)
		c.refreshMu.Unlock()
		if c.bgCancel != nil {
			c.bgCancel()
		}
		c.bgWG.Wait()
		c.ClearCache()
	})
	return nil
}

type endpointKind uint8

const (
	endpointUDP endpointKind = iota
	endpointTCP
	endpointTLS
	endpointHTTPS
)

type endpoint struct {
	raw     string
	kind    endpointKind
	addr    string
	url     string
	timeout time.Duration
	udp     *dns.Client
	stream  *dns.Client
	http    *http.Client
	// dialer is the marked dialer of the endpoint (Control is nil when the
	// SO_MARK option is disabled).
	dialer *net.Dialer
	// dialContext resolves encrypted endpoint host names through the
	// bootstrap servers instead of the system resolver.
	dialContext func(ctx context.Context, network, address string) (net.Conn, error)
	tlsConfig   *tls.Config
}

// directDialer is the fallback for endpoints without a bootstrap resolver
// (plain IP literals never need one).
func directDialer(timeout time.Duration, mark int) func(context.Context, string, string) (net.Conn, error) {
	return (&net.Dialer{Timeout: timeout, Control: socketmark.Control(mark)}).DialContext
}

func (cfg Config) dialContext(timeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	if cfg.resolver != nil {
		return cfg.resolver.DialContext
	}
	return directDialer(timeout, cfg.SocketMark)
}

func newEndpoint(raw string, cfg Config, timeout time.Duration) (*endpoint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("upstream: empty server address")
	}
	lower := strings.ToLower(raw)
	dialer := &net.Dialer{Timeout: timeout, Control: socketmark.Control(cfg.SocketMark)}

	switch {
	case strings.HasPrefix(lower, "https://"):
		u, err := url.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("upstream: invalid DoH URL %q: %w", raw, err)
		}
		if u.Path == "" || u.Path == "/" {
			u.Path = "/dns-query"
		}
		hc := cfg.HTTPClient
		if hc == nil {
			transport := &http.Transport{
				TLSClientConfig:   cloneTLSConfig(cfg.TLSConfig),
				ForceAttemptHTTP2: true,
				DialContext:       cfg.dialContext(timeout),
			}
			hc = &http.Client{Transport: transport, Timeout: timeout}
		}
		return &endpoint{raw: raw, kind: endpointHTTPS, url: u.String(), timeout: timeout, http: hc, dialer: dialer}, nil

	case strings.HasPrefix(lower, "tls://"):
		addr := ensurePort(raw[len("tls://"):], "853")
		tlsCfg := cloneTLSConfig(cfg.TLSConfig)
		if tlsCfg.ServerName == "" {
			host, _, err := net.SplitHostPort(addr)
			if err == nil && net.ParseIP(host) == nil {
				tlsCfg.ServerName = host
			}
		}
		return &endpoint{
			raw:         raw,
			kind:        endpointTLS,
			addr:        addr,
			timeout:     timeout,
			dialer:      dialer,
			tlsConfig:   tlsCfg,
			dialContext: cfg.dialContext(timeout),
		}, nil

	case strings.HasPrefix(lower, "tcp://"):
		return &endpoint{
			raw:     raw,
			kind:    endpointTCP,
			addr:    ensurePort(raw[len("tcp://"):], "53"),
			timeout: timeout,
			dialer:  dialer,
			stream:  &dns.Client{Net: "tcp", Timeout: timeout, Dialer: dialer},
		}, nil

	case strings.HasPrefix(lower, "udp://"):
		return newUDPEndpoint(raw, ensurePort(raw[len("udp://"):], "53"), timeout, dialer), nil

	case strings.Contains(raw, "://"):
		return nil, fmt.Errorf("upstream: unsupported scheme in %q", raw)

	default:
		return newUDPEndpoint(raw, ensurePort(raw, "53"), timeout, dialer), nil
	}
}

func newUDPEndpoint(raw, addr string, timeout time.Duration, dialer *net.Dialer) *endpoint {
	return &endpoint{
		raw:     raw,
		kind:    endpointUDP,
		addr:    addr,
		timeout: timeout,
		dialer:  dialer,
		udp:     &dns.Client{Net: "udp", Timeout: timeout, Dialer: dialer},
	}
}

// resetConnections drops idle keep-alive connections held by the endpoint.
// DoT and TCP exchanges dial a fresh connection for every query, so only the
// DoH HTTP transport can keep a socket alive; closing its idle pool makes the
// next exchange dial through the current network instead of a dead one.
func (e *endpoint) resetConnections() {
	if e == nil || e.http == nil {
		return
	}
	// http.Client.CloseIdleConnections closes the idle connections of the
	// client's transport, including a caller-supplied one.
	e.http.CloseIdleConnections()
}

func (e *endpoint) exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	if e == nil {
		return nil, errors.New("upstream: nil endpoint")
	}
	switch e.kind {
	case endpointUDP:
		resp, _, err := e.udp.ExchangeContext(ctx, req, e.addr)
		if err != nil {
			return nil, err
		}
		if resp != nil && resp.Truncated {
			tcpClient := &dns.Client{Net: "tcp", Timeout: e.timeout, Dialer: e.dialer}
			if retry, _, retryErr := tcpClient.ExchangeContext(ctx, req, e.addr); retryErr == nil {
				return retry, nil
			}
		}
		return resp, nil
	case endpointTCP:
		resp, _, err := e.stream.ExchangeContext(ctx, req, e.addr)
		return resp, err
	case endpointTLS:
		return e.exchangeTLS(ctx, req)
	case endpointHTTPS:
		return e.exchangeDoH(ctx, req)
	default:
		return nil, errors.New("upstream: invalid endpoint kind")
	}
}

// exchangeTLS performs one DNS-over-TLS exchange. The connection is dialed
// through the bootstrap resolver so a host name never depends on
// /etc/resolv.conf, while the TLS ServerName keeps certificate validation tied
// to the configured name.
func (e *endpoint) exchangeTLS(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	dial := e.dialContext
	if dial == nil {
		if e.dialer != nil {
			dial = e.dialer.DialContext
		} else {
			dial = directDialer(e.timeout, 0)
		}
	}
	rawConn, err := dial(ctx, "tcp", e.addr)
	if err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(e.timeout)
	}
	tlsConn := tls.Client(rawConn, e.tlsConfig)
	if err := tlsConn.SetDeadline(deadline); err != nil {
		_ = tlsConn.Close()
		return nil, err
	}
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = tlsConn.Close()
		return nil, fmt.Errorf("upstream: TLS handshake with %s: %w", e.addr, err)
	}
	conn := &dns.Conn{Conn: tlsConn}
	defer conn.Close()
	if err := conn.WriteMsg(req); err != nil {
		return nil, err
	}
	resp, err := conn.ReadMsg()
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func (e *endpoint) exchangeDoH(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	payload, err := req.Pack()
	if err != nil {
		return nil, fmt.Errorf("upstream: pack DoH request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, e.url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("upstream: build DoH request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/dns-message")
	httpReq.Header.Set("Accept", "application/dns-message")

	httpResp, err := e.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("upstream: DoH request: %w", err)
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream: DoH status %d", httpResp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(httpResp.Body, 64*1024))
	if err != nil {
		return nil, fmt.Errorf("upstream: read DoH response: %w", err)
	}
	resp := new(dns.Msg)
	if err := resp.Unpack(body); err != nil {
		return nil, fmt.Errorf("upstream: unpack DoH response: %w", err)
	}
	return resp, nil
}

func ensurePort(hostport, defaultPort string) string {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		hostport = "127.0.0.1"
	}
	if _, _, err := net.SplitHostPort(hostport); err == nil {
		return hostport
	}
	host := strings.Trim(hostport, "[]")
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, defaultPort)
}

func cloneTLSConfig(in *tls.Config) *tls.Config {
	if in != nil {
		return in.Clone()
	}
	return &tls.Config{MinVersion: tls.VersionTLS12}
}
