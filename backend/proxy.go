package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type proxyPorts struct {
	TLS4  int
	TLS6  int
	HTTP4 int
	HTTP6 int
}

func defaultProxyPorts() proxyPorts {
	return proxyPorts{TLS4: tlsLocalPort, TLS6: tlsLocalPort, HTTP4: httpLocalPort, HTTP6: httpLocalPort}
}

type ProxyEngine struct {
	mode     string // sni | mitm
	hosts    *HostSet
	urlRules *URLRuleSet
	bypass   DomainSet
	stats    *Stats
	ca       *CertAuthority
	resolver *directResolver
	ruleLog  *RuleMatchLogger
	dataDir  string
	mitmMu   sync.Mutex
	// mitmAutoBypass temporarily disables decryption for hosts whose client
	// rejected the generated certificate (for example due to certificate
	// pinning). This keeps other applications working after the first failure.
	mitmAutoBypass map[string]time.Time

	ctx    context.Context
	cancel context.CancelFunc

	httpListeners []net.Listener
	tlsListeners  []net.Listener
	plainQueue    *connQueue
	mitmQueue     *connQueue
	plainServer   *http.Server
	mitmServer    *http.Server
	ports         proxyPorts

	wg        sync.WaitGroup
	closed    atomic.Bool
	closeOnce sync.Once
	connMu    sync.Mutex
	conns     map[net.Conn]struct{}

	fatalMu  sync.Mutex
	fatalErr error

	// Test hooks. Always nil / false in production.
	testResolve          func(host string) (net.IP, int, bool)
	testInsecureUpstream bool
}

func startProxyEngine(mode string, cfg Config, hosts *HostSet, rules *URLRuleSet, bypass []string, stats *Stats, ca *CertAuthority, ruleLog *RuleMatchLogger, dataDir string) (*ProxyEngine, error) {
	return startProxyEngineAt(mode, cfg, hosts, rules, bypass, stats, ca, defaultProxyPorts(), ruleLog, dataDir)
}

func startProxyEngineAt(mode string, cfg Config, hosts *HostSet, rules *URLRuleSet, bypass []string, stats *Stats, ca *CertAuthority, ports proxyPorts, ruleLog *RuleMatchLogger, dataDir string) (*ProxyEngine, error) {
	if mode != "sni" && mode != "mitm" {
		return nil, fmt.Errorf("invalid HTTPS mode %q", mode)
	}
	if mode == "mitm" && ca == nil {
		return nil, fmt.Errorf("HTTPS 解密模式缺少 CA")
	}
	upstreams, err := parseUpstreams(strings.Join(cfg.DNSUpstreams, " "))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &ProxyEngine{
		mode:           mode,
		hosts:          hosts,
		urlRules:       rules,
		bypass:         makeDomainSet(bypass),
		stats:          stats,
		ca:             ca,
		resolver:       newDirectResolver(upstreams),
		ruleLog:        ruleLog,
		dataDir:        dataDir,
		ctx:            ctx,
		cancel:         cancel,
		ports:          ports,
		conns:          make(map[net.Conn]struct{}),
		mitmAutoBypass: make(map[string]time.Time),
	}
	e.loadAutoBypass()
	closeAll := func() {
		for _, l := range e.tlsListeners {
			_ = l.Close()
		}
		for _, l := range e.httpListeners {
			_ = l.Close()
		}
		e.cancel()
	}
	// The HTTPS listener handles both SNI-only blocking and TLS termination;
	// the plain listener handles HTTP(S) URL filtering on port 80.
	if l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", ports.TLS4)); err == nil {
		e.tlsListeners = append(e.tlsListeners, l)
	} else {
		closeAll()
		return nil, fmt.Errorf("listen HTTPS v4: %w", err)
	}
	if l, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", ports.TLS6)); err == nil {
		e.tlsListeners = append(e.tlsListeners, l)
	} else {
		closeAll()
		return nil, fmt.Errorf("listen HTTPS v6: %w", err)
	}
	if l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", ports.HTTP4)); err == nil {
		e.httpListeners = append(e.httpListeners, l)
	} else {
		closeAll()
		return nil, fmt.Errorf("listen HTTP v4: %w", err)
	}
	if l, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", ports.HTTP6)); err == nil {
		e.httpListeners = append(e.httpListeners, l)
	} else {
		closeAll()
		return nil, fmt.Errorf("listen HTTP v6: %w", err)
	}

	e.plainQueue = newConnQueue()
	e.mitmQueue = newConnQueue()
	e.plainServer = &http.Server{
		Handler:           http.HandlerFunc(e.handlePlainHTTP),
		ConnContext:       metaContext,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	e.mitmServer = &http.Server{
		Handler:           http.HandlerFunc(e.handleMITMHTTP),
		ConnContext:       metaContext,
		TLSConfig:         &tls.Config{NextProtos: []string{"h2", "http/1.1"}},
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	// HTTP accepts directly from the queue. HTTPS needs a ClientHello parse
	// before deciding between raw tunneling and TLS termination.
	for _, l := range e.tlsListeners {
		e.wg.Add(1)
		go func(l net.Listener) {
			defer e.wg.Done()
			e.serveTLSListener(l)
		}(l)
	}
	for _, l := range e.httpListeners {
		e.wg.Add(1)
		go func(l net.Listener) {
			defer e.wg.Done()
			e.serveHTTPListener(l)
		}(l)
	}
	e.wg.Add(2)
	go func() {
		defer e.wg.Done()
		err := e.plainServer.Serve(e.plainQueue)
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) && !e.closed.Load() {
			e.setFatal(fmt.Errorf("HTTP 过滤服务: %w", err))
		}
	}()
	go func() {
		defer e.wg.Done()
		err := e.mitmServer.Serve(e.mitmQueue)
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) && !e.closed.Load() {
			e.setFatal(fmt.Errorf("HTTPS 解密服务: %w", err))
		}
	}()
	return e, nil
}

func (e *ProxyEngine) Close() {
	e.closeOnce.Do(func() {
		e.closed.Store(true)
		e.cancel()
		for _, l := range e.tlsListeners {
			_ = l.Close()
		}
		for _, l := range e.httpListeners {
			_ = l.Close()
		}
		if e.mitmServer != nil {
			_ = e.mitmServer.Close()
		}
		if e.plainServer != nil {
			_ = e.plainServer.Close()
		}
		if e.mitmQueue != nil {
			e.mitmQueue.Close()
		}
		if e.plainQueue != nil {
			e.plainQueue.Close()
		}
		e.connMu.Lock()
		for c := range e.conns {
			_ = c.Close()
		}
		e.connMu.Unlock()
		e.wg.Wait()
	})
}

func (e *ProxyEngine) Err() error {
	e.fatalMu.Lock()
	defer e.fatalMu.Unlock()
	return e.fatalErr
}

func (e *ProxyEngine) setFatal(err error) {
	if err == nil || e.closed.Load() {
		return
	}
	e.fatalMu.Lock()
	if e.fatalErr == nil {
		e.fatalErr = err
	}
	e.fatalMu.Unlock()
}

func (e *ProxyEngine) trackConn(c net.Conn) bool {
	e.connMu.Lock()
	defer e.connMu.Unlock()
	if e.closed.Load() {
		_ = c.Close()
		return false
	}
	e.conns[c] = struct{}{}
	return true
}

func (e *ProxyEngine) untrackConn(c net.Conn) {
	e.connMu.Lock()
	delete(e.conns, c)
	e.connMu.Unlock()
}

const mitmAutoBypassTTL = 24 * time.Hour

func (e *ProxyEngine) autoBypassFilePath() string {
	if e.dataDir == "" {
		return ""
	}
	return filepath.Join(e.dataDir, "state", "mitm-auto-bypass.json")
}

// loadAutoBypass restores unexpired pinning bypasses recorded before the
// daemon (or proxy engine) restarted.
func (e *ProxyEngine) loadAutoBypass() {
	path := e.autoBypassFilePath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved map[string]time.Time
	if err := json.Unmarshal(data, &saved); err != nil {
		return
	}
	now := time.Now()
	e.mitmMu.Lock()
	defer e.mitmMu.Unlock()
	if e.mitmAutoBypass == nil {
		e.mitmAutoBypass = make(map[string]time.Time)
	}
	for host, until := range saved {
		host = normalizeHost(host)
		if host != "" && now.Before(until) {
			e.mitmAutoBypass[host] = until
		}
	}
}

// saveAutoBypassLocked persists the in-memory bypass map. Callers must hold
// mitmMu. Failures are ignored: a persistence error must never break traffic.
func (e *ProxyEngine) saveAutoBypassLocked() {
	path := e.autoBypassFilePath()
	if path == "" {
		return
	}
	data, err := json.Marshal(e.mitmAutoBypass)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// temporarilyBypassMITM remembers a host that failed TLS termination on the
// client side. Subsequent connections to the same host are transparently
// tunnelled for a while, which restores connectivity for pinned applications
// without touching the user's persistent bypass list.
func (e *ProxyEngine) temporarilyBypassMITM(host string) {
	host = normalizeHost(host)
	if host == "" {
		return
	}
	now := time.Now()
	e.mitmMu.Lock()
	defer e.mitmMu.Unlock()
	if e.mitmAutoBypass == nil {
		e.mitmAutoBypass = make(map[string]time.Time)
	}
	e.mitmAutoBypass[host] = now.Add(mitmAutoBypassTTL)
	if len(e.mitmAutoBypass) > 2048 {
		for h, until := range e.mitmAutoBypass {
			if !now.Before(until) {
				delete(e.mitmAutoBypass, h)
			}
		}
	}
	e.saveAutoBypassLocked()
}

func (e *ProxyEngine) mitmAutoBypassed(host string) bool {
	host = normalizeHost(host)
	if host == "" {
		return false
	}
	e.mitmMu.Lock()
	defer e.mitmMu.Unlock()
	until, ok := e.mitmAutoBypass[host]
	if ok && !time.Now().Before(until) {
		delete(e.mitmAutoBypass, host)
		return false
	}
	return ok
}

type metaConn struct {
	net.Conn
	meta *connMeta
}

type connMeta struct {
	kind     string // http | https
	sni      string
	origIP   net.IP
	origPort int

	mu         sync.Mutex
	transports map[string]*http.Transport
}

type metaKeyType struct{}

var metaKey = metaKeyType{}

type connMetaSource interface {
	sourceMeta() *connMeta
}

func metaContext(ctx context.Context, c net.Conn) context.Context {
	switch mc := c.(type) {
	case *metaConn:
		if mc.meta != nil {
			return context.WithValue(ctx, metaKey, mc.meta)
		}
	case *tls.Conn:
		if src, ok := mc.NetConn().(connMetaSource); ok {
			if meta := src.sourceMeta(); meta != nil {
				return context.WithValue(ctx, metaKey, meta)
			}
		}
	}
	return ctx
}

func metaFromRequest(r *http.Request) *connMeta {
	m, _ := r.Context().Value(metaKey).(*connMeta)
	return m
}

func newConnMeta(kind string, origIP net.IP, origPort int) *connMeta {
	return &connMeta{kind: kind, origIP: origIP, origPort: origPort, transports: make(map[string]*http.Transport)}
}

func (e *ProxyEngine) serveTLSListener(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			if e.closed.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			e.setFatal(fmt.Errorf("HTTPS accept: %w", err))
			return
		}
		if !e.trackConn(c) {
			continue
		}
		go func(c net.Conn) {
			defer e.untrackConn(c)
			e.handleTLSConn(c)
		}(c)
	}
}

func (e *ProxyEngine) serveHTTPListener(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			if e.closed.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			e.setFatal(fmt.Errorf("HTTP accept: %w", err))
			return
		}
		ip, port := getOriginalDst(c)
		mc := &metaConn{Conn: c, meta: newConnMeta("http", ip, port)}
		if !e.plainQueue.Push(mc) {
			_ = c.Close()
		}
	}
}

func normalizeRequestHost(hostport string) string {
	h := hostWithoutPort(hostport)
	h = strings.TrimPrefix(h, ".")
	return h
}

func (e *ProxyEngine) handlePlainHTTP(w http.ResponseWriter, r *http.Request) {
	m := metaFromRequest(r)
	if m == nil {
		http.Error(w, "Bad Request (NoAd)", http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodConnect {
		http.Error(w, "Method Not Allowed (NoAd)", http.StatusMethodNotAllowed)
		return
	}
	host := normalizeRequestHost(r.Host)
	if host == "" {
		http.Error(w, "Bad Request (NoAd)", http.StatusBadRequest)
		return
	}
	blocked := e.filterRequest(m, host, r, false)
	if e.stats != nil {
		e.stats.HTTPRequest(blocked)
	}
	if blocked {
		w.Header().Set("Connection", "close")
		http.Error(w, "Blocked by NoAd", http.StatusForbidden)
		return
	}
	e.proxyRequest(w, r, m, host, "http", 80)
}

func (e *ProxyEngine) handleMITMHTTP(w http.ResponseWriter, r *http.Request) {
	m := metaFromRequest(r)
	if m == nil || m.sni == "" {
		http.Error(w, "Bad Request (NoAd)", http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodConnect {
		http.Error(w, "Method Not Allowed (NoAd)", http.StatusMethodNotAllowed)
		return
	}
	host := normalizeRequestHost(r.Host)
	if host == "" {
		host = m.sni
	}
	blocked := e.filterRequest(m, host, r, true)
	if blocked {
		if e.stats != nil {
			e.stats.HTTPSBlockedOnly()
		}
		if r.ProtoMajor < 2 {
			w.Header().Set("Connection", "close")
		}
		http.Error(w, "Blocked by NoAd", http.StatusForbidden)
		return
	}
	e.proxyRequest(w, r, m, m.sni, "https", 443)
}

func pathAndQuery(r *http.Request) string {
	p := r.URL.EscapedPath()
	if p == "" {
		p = "/"
	}
	if r.URL.RawQuery != "" {
		p += "?" + r.URL.RawQuery
	}
	return p
}

// filterRequest returns true if the request should be blocked. SNI-level
// blocking happens before TLS termination, so this is mainly for URL rules and
// missing SNI cases.
func (e *ProxyEngine) filterRequest(m *connMeta, host string, r *http.Request, isHTTPS bool) bool {
	sni := ""
	if m != nil {
		sni = m.sni
	}
	pq := pathAndQuery(r)
	hostMatch := e.hosts.Match(host)
	sniMatch := HostMatch{}
	if isHTTPS && sni != "" {
		sniMatch = e.hosts.Match(sni)
	}
	logDecision := func(action, urlResult string) {
		if e.ruleLog == nil {
			return
		}
		if isHTTPS {
			if sni != "" && sni != host {
				e.ruleLog.logf("HTTPS host=%q sni=%q 路径=%q host规则[%s] sni规则[%s] URL规则[%s] 动作=%s",
					host, sni, pq, hostMatchText(hostMatch), hostMatchText(sniMatch), urlResult, action)
				return
			}
			e.ruleLog.logf("HTTPS host=%q sni=%q 路径=%q host规则[%s] URL规则[%s] 动作=%s",
				host, sni, pq, hostMatchText(hostMatch), urlResult, action)
			return
		}
		e.ruleLog.logf("HTTP host=%q 路径=%q host规则[%s] URL规则[%s] 动作=%s",
			host, pq, hostMatchText(hostMatch), urlResult, action)
	}

	if hostMatch.IsBlocked() {
		logDecision("拦截", "未检查(Hosts拦截)")
		return true
	}
	if isHTTPS && sni != "" && sni != host && sniMatch.IsBlocked() {
		logDecision("拦截", "未检查(SNI拦截)")
		return true
	}
	if isHTTPS {
		if hostMatch.IsAllowed() || (sni != "" && sniMatch.IsAllowed()) {
			logDecision("放行", "未检查(白名单优先)")
			return false
		}
	} else {
		if hostMatch.IsAllowed() {
			logDecision("放行", "未检查(白名单优先)")
			return false
		}
	}
	if e.urlRules == nil {
		logDecision("放行", "未加载")
		return false
	}
	if rule, ok := e.urlRules.Match(host, pq); ok {
		logDecision("拦截", fmt.Sprintf("命中 URL规则 规则=%q", rule.String()))
		return true
	}
	if isHTTPS && sni != "" && sni != host {
		if rule, ok := e.urlRules.Match(sni, pq); ok {
			logDecision("拦截", fmt.Sprintf("命中 URL规则 规则=%q（SNI）", rule.String()))
			return true
		}
	}
	logDecision("放行", "未命中 URL规则")
	return false
}

func validOriginal(ip net.IP, port, expectedPort int) bool {
	if ip == nil || len(ip) == 0 || port <= 0 {
		return false
	}
	if port != expectedPort {
		return false
	}
	if ip.IsLoopback() {
		// Direct local test connections must not be mistaken for transparently
		// redirected traffic.
		return false
	}
	if ip.IsUnspecified() {
		return false
	}
	return true
}

// targetFor picks the real upstream destination. Redirected connections are
// routed to their original destination, preserving CDN/SNI behavior and
// avoiding a second DNS lookup. A plain direct test connection falls back to
// the resolver.
func (e *ProxyEngine) targetFor(host string, meta *connMeta, expectedPort int) (net.IP, int, error) {
	if meta != nil && validOriginal(meta.origIP, meta.origPort, expectedPort) {
		return meta.origIP, meta.origPort, nil
	}
	if e.testResolve != nil {
		if ip, port, ok := e.testResolve(host); ok {
			return ip, port, nil
		}
	}
	host = normalizeHost(host)
	if ip := net.ParseIP(host); ip != nil {
		return ip, expectedPort, nil
	}
	ctx, cancel := context.WithTimeout(e.ctx, 6*time.Second)
	defer cancel()
	ips, err := e.resolver.Lookup(ctx, host)
	if err != nil {
		return nil, 0, err
	}
	if len(ips) == 0 {
		return nil, 0, fmt.Errorf("no address for %s", host)
	}
	return ips[0], expectedPort, nil
}

func (e *ProxyEngine) transportFor(m *connMeta, host, scheme string, fallbackPort int) (*http.Transport, error) {
	m.mu.Lock()
	if m.transports == nil {
		m.transports = make(map[string]*http.Transport)
	}
	key := scheme + "|" + host
	if tr, ok := m.transports[key]; ok {
		m.mu.Unlock()
		return tr, nil
	}
	m.mu.Unlock()

	ip, port, err := e.targetFor(host, m, fallbackPort)
	if err != nil {
		return nil, err
	}
	dialer := markedDialer(10 * time.Second)
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
		},
		ForceAttemptHTTP2:     scheme == "https",
		DisableCompression:    true,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConnsPerHost:   2,
	}
	if scheme == "https" {
		tr.TLSClientConfig = &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
			RootCAs:    systemRootPool(),
		}
		if e.testInsecureUpstream {
			tr.TLSClientConfig.InsecureSkipVerify = true
		}
	}
	m.mu.Lock()
	if existing, ok := m.transports[key]; ok {
		m.mu.Unlock()
		tr.CloseIdleConnections()
		return existing, nil
	}
	m.transports[key] = tr
	m.mu.Unlock()
	return tr, nil
}

func (e *ProxyEngine) proxyRequest(w http.ResponseWriter, r *http.Request, m *connMeta, targetHost, scheme string, fallbackPort int) {
	hostForTLS := targetHost
	tr, err := e.transportFor(m, hostForTLS, scheme, fallbackPort)
	if err != nil {
		http.Error(w, "Bad Gateway (NoAd): upstream lookup failed", http.StatusBadGateway)
		return
	}
	target := &url.URL{Scheme: scheme, Host: targetHost}
	rewriteCoolapk := scheme == "https" && shouldRewriteCoolapk(targetHost, r.URL.Path)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = pr.In.Host
			if pr.Out.Host == "" && m.sni != "" {
				pr.Out.Host = m.sni
			}
			for _, h := range []string{
				"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto",
				"Forwarded", "Proxy-Connection", "Proxy-Authorization",
			} {
				pr.Out.Header.Del(h)
			}
			if rewriteCoolapk {
				// Ask Coolapk for an uncompressed feed so the JSON body can be
				// filtered without losing the original response on parse errors.
				pr.Out.Header.Set("Accept-Encoding", "identity")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if rewriteCoolapk {
				return rewriteCoolapkResponse(resp)
			}
			return nil
		},
		Transport:     tr,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if e.ctx.Err() != nil {
				return
			}
			http.Error(w, "Bad Gateway (NoAd)", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

// connQueue is a net.Listener fed from an accept loop after the TLS handshake
// has already been performed by NoAd.
type connQueue struct {
	mu       sync.Mutex
	ch       chan net.Conn
	closed   chan struct{}
	isClosed bool
	addr     net.Addr
}

type dummyAddr string

func (d dummyAddr) Network() string { return "noad" }
func (d dummyAddr) String() string  { return string(d) }

func newConnQueue() *connQueue {
	return &connQueue{ch: make(chan net.Conn, 256), closed: make(chan struct{}), addr: dummyAddr("noad-queue")}
}

func (q *connQueue) Accept() (net.Conn, error) {
	select {
	case c := <-q.ch:
		return c, nil
	case <-q.closed:
		return nil, net.ErrClosed
	}
}

func (q *connQueue) Close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.isClosed {
		return nil
	}
	q.isClosed = true
	close(q.closed)
	for {
		select {
		case c := <-q.ch:
			_ = c.Close()
		default:
			return nil
		}
	}
}

func (q *connQueue) Addr() net.Addr { return q.addr }

func (q *connQueue) Push(c net.Conn) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.isClosed {
		return false
	}
	select {
	case q.ch <- c:
		return true
	default:
		return false
	}
}
