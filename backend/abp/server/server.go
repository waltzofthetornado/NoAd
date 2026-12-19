// Package server implements the local UDP and TCP DNS listeners used by
// abp-dns. Queries are filtered by the rule engine and forwarded to the
// configured upstream. Responses whose CNAME chain resolves to a blocked
// domain are blocked as well.
package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"

	"noad/abp/rules"
	"noad/abp/tproxy"
	"noad/abp/upstream"
)

// BlockMode selects the response used for blocked queries.
type BlockMode string

const (
	// BlockModeIP answers A with 0.0.0.0 and AAAA with ::. Other query types,
	// including HTTPS (65) and SVCB (64), get an empty NOERROR answer so that
	// no upstream HTTPS/SVCB/ECH/QUIC parameters leak to the client.
	BlockModeIP BlockMode = "ip"
	// BlockModeNXDOMAIN answers with NXDOMAIN.
	BlockModeNXDOMAIN BlockMode = "nxdomain"
	// BlockModeRefused answers with REFUSED.
	BlockModeRefused BlockMode = "refused"
)

const (
	// nat64ProbeName is the RFC 7050 NAT64 prefix-discovery name.
	nat64ProbeName = "ipv4only.arpa"
	// dohCanaryRule is the synthetic rule reported for canary NXDOMAINs.
	dohCanaryRule = "dns.block_doh_canary"
)

// dohCanaryNames are the documented probes of application-level DoH: the
// Firefox canary domain and the iCloud Private Relay masks.
var dohCanaryNames = []string{
	"use-application-dns.net",
	"mask.icloud.com",
	"mask-h2.icloud.com",
}

func isDoHCanary(name string) bool {
	for _, canary := range dohCanaryNames {
		if name == canary {
			return true
		}
	}
	return false
}

// exchangeUpstream resolves one query. For the NAT64 prefix probe it prefers
// plaintext endpoints: on an IPv6-only network the configured DoH/DoT servers
// may be unreachable, while the plaintext ones come from the network itself.
// A configuration without plain servers still answers through the normal path.
func exchangeUpstream(ctx context.Context, client *upstream.Client, req *dns.Msg, plainOnly bool) (*dns.Msg, error) {
	if !plainOnly {
		return client.Exchange(ctx, req)
	}
	resp, err := client.ExchangePlain(ctx, req)
	if err != nil {
		return client.Exchange(ctx, req)
	}
	return resp, nil
}

// QueryEvent is passed to Config.OnQuery after a query has been handled.
type QueryEvent struct {
	Time     time.Time
	QName    string
	QType    uint16
	ClientIP string
	// Proto is the transport the query arrived on ("udp" or "tcp").
	Proto    string
	Verdict  rules.Verdict
	Blocked  bool
	Rule     string
	ListID   string
	CNAME    string
	RCode    int
	Duration time.Duration
	// Upstream describes the configured upstream that handled the query
	// (empty for blocked queries answered locally).
	Upstream string
	// ClientUID is the owner UID of the querying socket when the transport
	// can identify it (per-app TPROXY). Nil when unknown.
	ClientUID *uint32
}

// Config configures a Server.
type Config struct {
	// ListenUDP is the UDP listen address (default 127.0.0.1:53).
	ListenUDP string
	// ListenTCP is the TCP listen address. When empty the same host and port
	// as the UDP listener are used.
	ListenTCP string
	// Listen6 optionally binds an IPv6 UDP and TCP listener such as
	// [::1]:5591. Binding problems never stop the IPv4 listeners.
	Listen6 string
	// TPROXYListen enables the transparent UDP and TCP listener on this
	// address (Linux only), accepting TPROXY-redirected DNS traffic. An empty
	// value disables it. Enabling it also forces PerAppMode.
	TPROXYListen string
	// BlockDoHCanary answers NXDOMAIN for use-application-dns.net and the
	// iCloud Private Relay masks.
	BlockDoHCanary bool
	// OnWarn reports non-fatal listener problems. Defaults to the std logger.
	OnWarn func(string)
	// Upstream handles forwarded queries. When nil, non-blocked queries get
	// SERVFAIL (useful for rule-only tests).
	Upstream *upstream.Client
	// Engine is the initial rule engine (may be nil).
	Engine *rules.Engine
	// BlockMode defaults to BlockModeIP.
	BlockMode BlockMode
	// BlockIPv4 is returned for blocked A queries (default 0.0.0.0).
	BlockIPv4 net.IP
	// BlockIPv6 is returned for blocked AAAA queries (default ::).
	BlockIPv6 net.IP
	// BlockTTL is the TTL of the synthetic A/AAAA records in a blocked
	// answer. The zero value (the default) keeps the answer out of the
	// Android netd shared cache: a block cached under a shared resolver would
	// leak into excluded apps and would survive a paused filter.
	BlockTTL uint32
	// PerAppMode marks the server as intercepting only selected applications.
	// It forces block TTL 0 even when BlockTTL asks for a longer cache.
	PerAppMode bool
	// ClientUID, when set, resolves the owner UID of the querying socket.
	// The per-app TPROXY listener uses it to fill QueryEvent.ClientUID.
	ClientUID func(client, local net.Addr) (uint32, bool)
	// Timeout bounds one upstream lookup. Defaults to 5s.
	Timeout time.Duration
	// OnQuery is an optional logging hook. It is called synchronously before
	// the response is written so that every handled query is observed.
	OnQuery func(QueryEvent)
}

// Server is a DNS filtering server listening on UDP and TCP.
type Server struct {
	cfg      Config
	engine   atomic.Pointer[rules.Engine]
	upstream atomic.Pointer[upstream.Client]

	udpServer *dns.Server
	tcpServer *dns.Server
	udpConn   net.PacketConn
	tcpLn     net.Listener

	udp6Server *dns.Server
	tcp6Server *dns.Server
	udp6Conn   net.PacketConn
	tcp6Ln     net.Listener

	// tproxyUDP receives transparent UDP packets and tproxyTCPServer serves the
	// transparent TCP listener. Both stay nil unless TPROXYListen is set.
	tproxyUDP       *tproxy.UDPConn
	tproxyTCPServer *dns.Server
	tproxyTCPLn     net.Listener

	started      atomic.Bool
	done         chan struct{}
	shutdownOnce sync.Once
	wg           sync.WaitGroup
	errCh        chan error

	// gcBusy/gcPending serialize and coalesce post-hot-swap memory releases.
	gcBusy    atomic.Bool
	gcPending atomic.Int32
}

// New validates cfg and returns a server. Call Start or ListenAndServe to
// bind the sockets.
func New(cfg Config) (*Server, error) {
	if cfg.ListenUDP == "" {
		cfg.ListenUDP = "127.0.0.1:53"
	}
	if cfg.BlockMode == "" {
		cfg.BlockMode = BlockModeIP
	}
	switch cfg.BlockMode {
	case BlockModeIP, BlockModeNXDOMAIN, BlockModeRefused:
	default:
		return nil, fmt.Errorf("server: unknown block mode %q", cfg.BlockMode)
	}
	if cfg.BlockIPv4 == nil {
		cfg.BlockIPv4 = net.IPv4zero
	}
	if cfg.BlockIPv6 == nil {
		cfg.BlockIPv6 = net.IPv6zero
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	// A transparent listener only serves selected apps, so blocked answers must
	// stay out of the shared netd cache (TTL 0) whatever BlockTTL asks for.
	if cfg.TPROXYListen != "" {
		cfg.PerAppMode = true
	}

	s := &Server{cfg: cfg, done: make(chan struct{}), errCh: make(chan error, 4)}
	if cfg.Engine != nil {
		s.engine.Store(cfg.Engine)
	}
	if cfg.Upstream != nil {
		s.upstream.Store(cfg.Upstream)
	}
	return s, nil
}

// SetEngine atomically swaps the rule engine used for new queries and hands
// the retired engine back to the runtime. The former rule tables are the
// largest allocation of the process, so the release runs right after the swap
// instead of waiting for an arbitrary GC cycle; it happens in a background
// goroutine so a DNS query is never blocked behind it.
func (s *Server) SetEngine(e *rules.Engine) {
	if s.engine.Swap(e) == e {
		return
	}
	s.releaseMemory()
}

// releaseMemory coalesces engine releases: concurrent swaps while a release is
// running collapse into a single trailing pass, so a rapid sequence of
// configuration updates cannot trigger a GC storm.
func (s *Server) releaseMemory() {
	s.gcPending.Add(1)
	if !s.gcBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		for {
			for s.gcPending.Swap(0) > 0 {
				runtime.GC()
				debug.FreeOSMemory()
			}
			s.gcBusy.Store(false)
			// A release that raced with the unlock above must not be lost.
			if s.gcPending.Load() == 0 || !s.gcBusy.CompareAndSwap(false, true) {
				return
			}
		}
	}()
}

// SetUpstream atomically swaps the upstream client used for new queries.
// In-flight lookups keep using the previous client.
func (s *Server) SetUpstream(c *upstream.Client) {
	s.upstream.Store(c)
}

func (s *Server) upstreamClient() *upstream.Client {
	if c := s.upstream.Load(); c != nil {
		return c
	}
	return s.cfg.Upstream
}

// Engine returns the currently installed rule engine (may be nil).
func (s *Server) Engine() *rules.Engine {
	return s.engine.Load()
}

// Start binds the UDP and TCP sockets and starts serving in the background.
func (s *Server) Start() error {
	if !s.started.CompareAndSwap(false, true) {
		return errors.New("server: already started")
	}
	// When the TCP address is derived from an ephemeral UDP port, the chosen
	// port may already be taken by an unrelated TCP listener. Retry with a
	// fresh ephemeral port in that case.
	autoPort := s.cfg.ListenTCP == "" && portIsZero(s.cfg.ListenUDP)
	var udpConn net.PacketConn
	var tcpLn net.Listener
	for attempt := 0; ; attempt++ {
		var err error
		udpConn, err = net.ListenPacket("udp", s.cfg.ListenUDP)
		if err != nil {
			s.started.Store(false)
			return fmt.Errorf("server: listen udp %s: %w", s.cfg.ListenUDP, err)
		}
		tcpAddr := s.cfg.ListenTCP
		if tcpAddr == "" {
			host, port, splitErr := net.SplitHostPort(udpConn.LocalAddr().String())
			if splitErr != nil {
				host, port = "127.0.0.1", "53"
			}
			tcpAddr = net.JoinHostPort(host, port)
		}
		tcpLn, err = net.Listen("tcp", tcpAddr)
		if err == nil {
			break
		}
		udpConn.Close()
		if autoPort && attempt < 8 {
			continue
		}
		s.started.Store(false)
		return fmt.Errorf("server: listen tcp %s: %w", tcpAddr, err)
	}

	s.udpConn = udpConn
	s.tcpLn = tcpLn
	s.udpServer = &dns.Server{PacketConn: udpConn, Net: "udp", Handler: s}
	s.tcpServer = &dns.Server{Listener: tcpLn, Net: "tcp", Handler: s}

	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		if err := s.udpServer.ActivateAndServe(); err != nil && !isClosedError(err) {
			s.reportError(fmt.Errorf("server: udp serve: %w", err))
		}
	}()
	go func() {
		defer s.wg.Done()
		if err := s.tcpServer.ActivateAndServe(); err != nil && !isClosedError(err) {
			s.reportError(fmt.Errorf("server: tcp serve: %w", err))
		}
	}()
	s.startIPv6()
	if s.cfg.TPROXYListen != "" {
		if err := s.startTPROXY(); err != nil {
			// TPROXY mode replaces the NAT REDIRECT chain, so a resolver
			// without its transparent listener would black-hole DNS. Tear the
			// normal listeners down again instead of reporting a false ready.
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = s.Shutdown(shutdownCtx)
			cancel()
			return err
		}
	}
	return nil
}

// startTPROXY binds the transparent UDP and TCP listeners. The UDP socket
// recovers the original destination of every packet from IP_ORIGDSTADDR; the
// accepted TCP connection carries it in LocalAddr.
func (s *Server) startTPROXY() error {
	if _, _, err := net.SplitHostPort(s.cfg.TPROXYListen); err != nil {
		return fmt.Errorf("server: tproxy listen address %q: %w", s.cfg.TPROXYListen, err)
	}
	udpConn, err := tproxy.ListenUDP(s.cfg.TPROXYListen)
	if err != nil {
		return fmt.Errorf("server: listen tproxy udp %s: %w", s.cfg.TPROXYListen, err)
	}
	// The TCP listener shares the UDP port, including an ephemeral one.
	tcpAddr := s.cfg.TPROXYListen
	if local := udpConn.LocalAddr(); local != nil {
		tcpAddr = local.String()
	}
	tcpLn, err := tproxy.ListenTCP(tcpAddr)
	if err != nil {
		_ = udpConn.Close()
		return fmt.Errorf("server: listen tproxy tcp %s: %w", tcpAddr, err)
	}
	s.tproxyUDP = udpConn
	s.tproxyTCPLn = tcpLn
	s.tproxyTCPServer = &dns.Server{Listener: tcpLn, Net: "tcp", Handler: s}

	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		if err := s.tproxyTCPServer.ActivateAndServe(); err != nil && !isClosedError(err) {
			s.reportError(fmt.Errorf("server: tproxy tcp serve: %w", err))
		}
	}()
	go func() {
		defer s.wg.Done()
		s.serveTPROXYUDP(udpConn)
	}()
	return nil
}

// serveTPROXYUDP reads transparent datagrams until the socket closes. Each
// packet is handled in its own goroutine: an upstream lookup must never stall
// the listener and make the kernel drop queued queries.
func (s *Server) serveTPROXYUDP(conn *tproxy.UDPConn) {
	buf := make([]byte, 64*1024)
	oob := make([]byte, 256)
	for {
		n, _, src, dst, err := conn.ReadFrom(buf, oob)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			s.reportError(fmt.Errorf("server: read tproxy udp: %w", err))
			continue
		}
		if n == 0 {
			continue
		}
		packet := make([]byte, n)
		copy(packet, buf[:n])
		go s.handleTPROXYUDP(conn, packet, src, dst)
	}
}

// handleTPROXYUDP answers one transparent datagram. The reply is sent from a
// socket bound to the original destination, so the client sees the response
// coming from the address it queried and its connected socket accepts it.
func (s *Server) handleTPROXYUDP(conn *tproxy.UDPConn, packet []byte, src, dst netip.AddrPort) {
	req := new(dns.Msg)
	if err := req.Unpack(packet); err != nil {
		return
	}
	resp := s.handle(req, udpAddr(src), udpAddr(dst))
	if resp == nil {
		return
	}
	out, err := resp.Pack()
	if err != nil {
		s.reportError(fmt.Errorf("server: pack tproxy response: %w", err))
		return
	}
	if err := conn.Reply(src, dst, out); err != nil {
		s.reportError(fmt.Errorf("server: reply tproxy udp: %w", err))
	}
}

func udpAddr(ap netip.AddrPort) net.Addr {
	return net.UDPAddrFromAddrPort(ap)
}

// startIPv6 binds the optional IPv6 listeners. Any failure is reported as a
// warning only: an environment without IPv6 must keep its IPv4 DNS service.
func (s *Server) startIPv6() {
	if s.cfg.Listen6 == "" {
		return
	}
	warn := s.cfg.OnWarn
	if warn == nil {
		warn = func(msg string) { log.Print(msg) }
	}
	udpConn, err := net.ListenPacket("udp", s.cfg.Listen6)
	if err != nil {
		warn(fmt.Sprintf("ipv6 udp listener %s unavailable: %v", s.cfg.Listen6, err))
		return
	}
	host, port, err := net.SplitHostPort(udpConn.LocalAddr().String())
	if err != nil {
		_ = udpConn.Close()
		warn(fmt.Sprintf("ipv6 udp listener %s unavailable: %v", s.cfg.Listen6, err))
		return
	}
	tcpLn, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		_ = udpConn.Close()
		warn(fmt.Sprintf("ipv6 tcp listener on %s unavailable: %v", net.JoinHostPort(host, port), err))
		return
	}
	s.udp6Conn, s.tcp6Ln = udpConn, tcpLn
	s.udp6Server = &dns.Server{PacketConn: udpConn, Net: "udp", Handler: s}
	s.tcp6Server = &dns.Server{Listener: tcpLn, Net: "tcp", Handler: s}
	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		if err := s.udp6Server.ActivateAndServe(); err != nil && !isClosedError(err) {
			s.reportError(fmt.Errorf("server: ipv6 udp serve: %w", err))
		}
	}()
	go func() {
		defer s.wg.Done()
		if err := s.tcp6Server.ActivateAndServe(); err != nil && !isClosedError(err) {
			s.reportError(fmt.Errorf("server: ipv6 tcp serve: %w", err))
		}
	}()
}

// ListenAndServe starts the server and blocks until Shutdown is called.
func (s *Server) ListenAndServe() error {
	if err := s.Start(); err != nil {
		return err
	}
	<-s.done
	s.wg.Wait()
	return nil
}

// Shutdown stops both listeners and waits for in-flight handlers.
func (s *Server) Shutdown(ctx context.Context) error {
	if s == nil || !s.started.Load() {
		return nil
	}
	var errs []error
	s.shutdownOnce.Do(func() {
		close(s.done)
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, srv := range []*dns.Server{s.udpServer, s.tcpServer, s.udp6Server, s.tcp6Server, s.tproxyTCPServer} {
			if srv == nil {
				continue
			}
			wg.Add(1)
			go func(srv *dns.Server) {
				defer wg.Done()
				if err := srv.ShutdownContext(ctx); err != nil && !isNotStartedError(err) {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
				}
			}(srv)
		}
		wg.Wait()
		// ShutdownContext refuses to act when ActivateAndServe has not marked
		// the server as started yet. Close the sockets ourselves so that a
		// Shutdown immediately after Start cannot leave a listener behind.
		for _, conn := range []net.PacketConn{s.udpConn, s.udp6Conn} {
			if conn != nil {
				_ = conn.Close()
			}
		}
		// The transparent UDP socket is not a dns.Server; close it directly so
		// its read loop exits.
		if s.tproxyUDP != nil {
			_ = s.tproxyUDP.Close()
		}
		for _, ln := range []net.Listener{s.tcpLn, s.tcp6Ln, s.tproxyTCPLn} {
			if ln != nil {
				_ = ln.Close()
			}
		}
		s.wg.Wait()
	})
	return errors.Join(errs...)
}

// UDPAddr returns the bound UDP address (nil before Start).
func (s *Server) UDPAddr() net.Addr {
	if s.udpConn == nil {
		return nil
	}
	return s.udpConn.LocalAddr()
}

// TCPAddr returns the bound TCP address (nil before Start).
func (s *Server) TCPAddr() net.Addr {
	if s.tcpLn == nil {
		return nil
	}
	return s.tcpLn.Addr()
}

// IPv6Addrs returns the bound IPv6 UDP and TCP addresses. Both are nil when
// the optional IPv6 listener is disabled or could not be bound.
func (s *Server) IPv6Addrs() (net.Addr, net.Addr) {
	var udp, tcp net.Addr
	if s.udp6Conn != nil {
		udp = s.udp6Conn.LocalAddr()
	}
	if s.tcp6Ln != nil {
		tcp = s.tcp6Ln.Addr()
	}
	return udp, tcp
}

// Errors reports asynchronous serve errors.
func (s *Server) Errors() <-chan error {
	return s.errCh
}

func (s *Server) reportError(err error) {
	select {
	case s.errCh <- err:
	default:
	}
}

// ServeDNS implements dns.Handler.
func (s *Server) ServeDNS(w dns.ResponseWriter, req *dns.Msg) {
	if req == nil || len(req.Question) == 0 {
		return
	}
	if resp := s.handle(req, w.RemoteAddr(), w.LocalAddr()); resp != nil {
		_ = w.WriteMsg(resp)
	}
}

// handle filters one query and returns the response to write. client and local
// are the transport addresses of the request. The TPROXY UDP path passes the
// recovered original destination as local, so the UID lookup resolves the true
// owner of the intercepted socket.
func (s *Server) handle(req *dns.Msg, client, local net.Addr) *dns.Msg {
	if req == nil || len(req.Question) == 0 {
		return nil
	}
	start := time.Now()
	q := req.Question[0]
	event := QueryEvent{
		Time:  start,
		QName: strings.TrimSuffix(q.Name, "."),
		QType: q.Qtype,
	}
	if client != nil {
		if host, _, err := net.SplitHostPort(client.String()); err == nil {
			event.ClientIP = host
		} else {
			event.ClientIP = client.String()
		}
	}
	if local != nil {
		event.Proto = local.Network()
	}
	if s.cfg.ClientUID != nil {
		if uid, ok := s.cfg.ClientUID(client, local); ok {
			event.ClientUID = &uid
		}
	}

	name := strings.ToLower(event.QName)
	engine := s.engine.Load()
	// The RFC 7050 NAT64 prefix probe must never be filtered: a suppressed
	// answer breaks IPv4-only applications on IPv6-only mobile networks.
	nat64Probe := name == nat64ProbeName
	canary := s.cfg.BlockDoHCanary && isDoHCanary(name)
	var match rules.Result
	if engine != nil && !nat64Probe && !canary {
		match = engine.Match(name, q.Qtype)
	}
	event.Verdict = match.Verdict
	event.Rule = match.Rule
	event.ListID = match.ListID

	upstreamClient := s.upstreamClient()
	var resp *dns.Msg
	switch {
	case canary:
		event.Blocked = true
		event.Rule = dohCanaryRule
		resp = new(dns.Msg)
		resp.SetRcode(req, dns.RcodeNameError)
		resp.Authoritative = true
	case match.Verdict == rules.VerdictBlock:
		event.Blocked = true
		resp = s.blockedResponse(req, q)
	case upstreamClient == nil:
		resp = new(dns.Msg)
		resp.SetRcode(req, dns.RcodeServerFailure)
	default:
		event.Upstream = upstreamClient.Describe()
		ctx, cancel := context.WithTimeout(context.Background(), s.cfg.Timeout)
		upstreamResp, err := exchangeUpstream(ctx, upstreamClient, req, nat64Probe)
		cancel()
		switch {
		case err != nil || upstreamResp == nil:
			resp = new(dns.Msg)
			resp.SetRcode(req, dns.RcodeServerFailure)
		default:
			// An explicit allow rule for the question name bypasses filtering
			// of the whole response, including CNAME targets.
			if match.Verdict == rules.VerdictAllow {
				resp = upstreamResp
				break
			}
			if target := blockedCNAME(engine, upstreamResp, q); target != "" && !nat64Probe {
				event.Blocked = true
				event.CNAME = target
				resp = s.blockedResponse(req, q)
			} else {
				resp = upstreamResp
			}
		}
	}

	if resp != nil {
		event.RCode = resp.Rcode
	}
	event.Duration = time.Since(start)
	// Report before writing so that observers see every handled query even if
	// the client disconnects while reading the response.
	if s.cfg.OnQuery != nil {
		s.cfg.OnQuery(event)
	}
	return resp
}

func (s *Server) blockedResponse(req *dns.Msg, q dns.Question) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(req)
	m.Authoritative = true
	switch s.cfg.BlockMode {
	case BlockModeNXDOMAIN:
		m.Rcode = dns.RcodeNameError
		return m
	case BlockModeRefused:
		m.Rcode = dns.RcodeRefused
		return m
	}
	ttl := uint32(0)
	if !s.cfg.PerAppMode {
		// netd caches answers per resolver, not per app: in per-app mode a
		// cached block would leak into excluded apps and outlive a paused
		// filter, so it always stays 0 there.
		ttl = s.cfg.BlockTTL
	}
	switch q.Qtype {
	case dns.TypeA:
		if ip := s.cfg.BlockIPv4.To4(); ip != nil {
			m.Answer = append(m.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: ttl},
				A:   ip,
			})
		}
	case dns.TypeAAAA:
		if ip := s.cfg.BlockIPv6.To16(); ip != nil {
			m.Answer = append(m.Answer, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: ttl},
				AAAA: ip,
			})
		}
	case dns.TypeHTTPS, dns.TypeSVCB:
		// Intentionally empty: an authoritative NOERROR with no answer hides
		// the upstream HTTPS/SVCB/ECH/QUIC parameters entirely.
	}
	return m
}

// blockedCNAME walks the CNAME chain in resp starting at the query name and
// returns the first blocked target, if any.
func blockedCNAME(engine *rules.Engine, resp *dns.Msg, q dns.Question) string {
	if engine == nil || resp == nil {
		return ""
	}
	chain := make(map[string]string)
	for _, rr := range resp.Answer {
		cname, ok := rr.(*dns.CNAME)
		if !ok {
			continue
		}
		from := strings.ToLower(strings.TrimSuffix(cname.Hdr.Name, "."))
		to := strings.ToLower(strings.TrimSuffix(cname.Target, "."))
		if from != "" && to != "" {
			chain[from] = to
		}
	}
	if len(chain) == 0 {
		return ""
	}

	seen := make(map[string]struct{})
	current := strings.ToLower(strings.TrimSuffix(q.Name, "."))
	for {
		next, ok := chain[current]
		if !ok {
			return ""
		}
		if _, dup := seen[next]; dup {
			return ""
		}
		seen[next] = struct{}{}
		if res := engine.Match(next, q.Qtype); res.Verdict == rules.VerdictBlock {
			return next
		}
		current = next
	}
}

func portIsZero(addr string) bool {
	_, port, err := net.SplitHostPort(addr)
	return err == nil && port == "0"
}

func isClosedError(err error) bool {
	return errors.Is(err, net.ErrClosed)
}

func isNotStartedError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "server not started")
}
