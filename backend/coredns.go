package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	agproxy "github.com/AdguardTeam/dnsproxy/proxy"
	agupstream "github.com/AdguardTeam/dnsproxy/upstream"
	"github.com/AdguardTeam/urlfilter"
	"github.com/AdguardTeam/urlfilter/filterlist"
	ufrules "github.com/AdguardTeam/urlfilter/rules"
	"github.com/miekg/dns"

	abpupstream "noad/abp/upstream"
)

const (
	// dnsQueryTimeout bounds one DNS query end to end, including the upstream
	// exchange.  dnsproxy supplies listener/cache management and our marked
	// upstream client supplies transport, caching and SO_MARK.
	dnsQueryTimeout = 5 * time.Second
	// dnsSelfTestName is answered locally so the daemon can prove that port 53
	// redirects reach this process. It is filtered out of user statistics and
	// rule-hit logs.
	dnsSelfTestName = "noad-selftest.invalid"
)

const (
	// dnsListHosts and dnsListAllow are the rule-list IDs reported in query
	// logs.  They are deliberately stable and distinct.
	dnsListHosts ufrules.ListID = iota + 1
	dnsListAllow
)

type dnsRuleVerdict uint8

const (
	dnsRuleNone dnsRuleVerdict = iota
	dnsRuleBlock
	dnsRuleAllow
)

type dnsRuleMatch struct {
	verdict dnsRuleVerdict
	rule    string
	list    string
}

type dnsQueryEvent struct {
	QName   string
	QType   uint16
	Verdict dnsRuleVerdict
	Blocked bool
	Rule    string
	ListID  string
	CNAME   string
}

// DNSServer adapts the AdGuard DNS proxy (dnsproxy) and URL filter engine to
// NoAd's daemon lifecycle and status/stats hooks.  Upstream transport remains
// NoAd's marked client: dnsproxy has no SO_MARK hook, and the mark is needed to
// keep the resolver's own upstream queries from looping back through NoAd's
// port-53 redirect.
type DNSServer struct {
	proxy *agproxy.Proxy
	up    *abpupstream.Client

	engine  *urlfilter.DNSEngine
	stats   *Stats
	ruleLog *RuleMatchLogger
	ipv6    bool

	closeOnce sync.Once
}

// markedUpstream adapts NoAd's upstream client to dnsproxy's upstream
// interface.  The client owns the SO_MARK socket control, caching and all
// upstream transport handling.
type markedUpstream struct {
	client *abpupstream.Client
}

var _ agupstream.Upstream = (*markedUpstream)(nil)

func (u *markedUpstream) Exchange(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	if u == nil || u.client == nil {
		return nil, fmt.Errorf("NoAd 上游未初始化")
	}
	return u.client.Exchange(ctx, req)
}

func (u *markedUpstream) Address() string {
	if u == nil || u.client == nil {
		return ""
	}
	return u.client.Describe()
}

func (u *markedUpstream) Close() error {
	if u == nil || u.client == nil {
		return nil
	}
	return u.client.Close()
}

func startDNSServer(cfg Config, hosts *HostSet, stats *Stats, ruleLog *RuleMatchLogger) (*DNSServer, error) {
	return startDNSServerAt(cfg, hosts, stats, dnsLocalPort, ruleLog)
}

func startDNSServerAt(cfg Config, hosts *HostSet, stats *Stats, port int, ruleLog *RuleMatchLogger) (*DNSServer, error) {
	engine, err := buildDNSEngine(hosts)
	if err != nil {
		return nil, err
	}
	socketMark := noadMark
	if disableMarkForTests {
		socketMark = 0
	}
	upstreamClient, err := abpupstream.New(abpupstream.Config{
		Servers:    append([]string(nil), cfg.DNSUpstreams...),
		Mode:       abpupstream.ModeLoadBalance,
		Timeout:    dnsQueryTimeout,
		SocketMark: socketMark,
	})
	if err != nil {
		return nil, fmt.Errorf("启动 AdGuard DNS 核心失败: %w", err)
	}

	s := &DNSServer{
		up:      upstreamClient,
		engine:  engine,
		stats:   stats,
		ruleLog: ruleLog,
	}
	proxy, ipv6, err := s.startProxy(port)
	if err != nil {
		_ = upstreamClient.Close()
		return nil, err
	}
	s.proxy = proxy
	s.ipv6 = ipv6
	return s, nil
}

// startProxy starts dnsproxy with both loopback families.  IPv6 support is
// optional on Android; if the dual-stack bind fails, retry with IPv4 only so
// IPv4 DNS filtering still starts.  IPv6Ready reports which listener set is in
// effect so the daemon can decide whether to install the IPv6 redirect.
func (s *DNSServer) startProxy(port int) (*agproxy.Proxy, bool, error) {
	start := func(withIPv6 bool) (*agproxy.Proxy, error) {
		udp := []*net.UDPAddr{{IP: net.ParseIP("127.0.0.1"), Port: port}}
		tcp := []*net.TCPAddr{{IP: net.ParseIP("127.0.0.1"), Port: port}}
		if withIPv6 {
			udp = append(udp, &net.UDPAddr{IP: net.ParseIP("::1"), Port: port})
			tcp = append(tcp, &net.TCPAddr{IP: net.ParseIP("::1"), Port: port})
		}
		p, err := agproxy.New(&agproxy.Config{
			Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
			UDPListenAddr: udp,
			TCPListenAddr: tcp,
			UpstreamConfig: &agproxy.UpstreamConfig{
				Upstreams: []agupstream.Upstream{&markedUpstream{client: s.up}},
			},
			UpstreamMode:   agproxy.UpstreamModeLoadBalance,
			RequestHandler: agproxy.HandlerFunc(s.handleDNS),
			CacheEnabled:   true,
			CacheSizeBytes: 4 * 1024 * 1024, // 4MB DNS 响应缓存，提升重复查询性能
			CacheMinTTL:    60,                // 最小缓存时间 60 秒
			CacheMaxTTL:    3600,              // 最大缓存时间 1 小时
		})
		if err != nil {
			return nil, err
		}
		if err := p.Start(context.Background()); err != nil {
			return nil, err
		}
		return p, nil
	}

	p, err := start(true)
	if err == nil {
		return p, true, nil
	}
	p, err = start(false)
	if err != nil {
		return nil, false, fmt.Errorf("启动 AdGuard DNS 核心失败: %w", err)
	}
	return p, false, nil
}

// buildDNSEngine converts NoAd's active block/allow domain sets into AdGuard
// URL-filter network rules.  Suffix rules preserve NoAd's existing
// domain-level matching, and @@ allow rules take precedence over block rules.
// 优化: 预分配更精确的内存大小，减少内存重分配次数
func buildDNSEngine(hosts *HostSet) (*urlfilter.DNSEngine, error) {
	lists := make([]filterlist.Interface, 0, 2)
	if hosts != nil {
		if len(hosts.Block) > 0 {
			var b strings.Builder
			// 优化内存预分配: 平均每个域名约 20 字节（||domain^换行），预留 25% buffer
			estimatedSize := len(hosts.Block) * 25
			b.Grow(estimatedSize)
			for domain := range hosts.Block {
				if domain == dnsSelfTestName {
					continue
				}
				b.WriteString("||")
				b.WriteString(domain)
				b.WriteString("^\n")
			}
			if b.Len() > 0 {
				lists = append(lists, filterlist.NewString(&filterlist.StringConfig{
					ID:             dnsListHosts,
					RulesText:      b.String(),
					IgnoreCosmetic: true,
				}))
			}
		}
		if len(hosts.Allow) > 0 {
			var b strings.Builder
			// 优化内存预分配: 允许规则包含 @@ 前缀，平均约 22 字节，预留 25% buffer
			estimatedSize := len(hosts.Allow) * 27
			b.Grow(estimatedSize)
			for domain := range hosts.Allow {
				// Never let a user allowlist disable the daemon's deterministic
				// redirect self-test probe.
				if domain == dnsSelfTestName {
					continue
				}
				b.WriteString("@@||")
				b.WriteString(domain)
				b.WriteString("^\n")
			}
			if b.Len() > 0 {
				lists = append(lists, filterlist.NewString(&filterlist.StringConfig{
					ID:             dnsListAllow,
					RulesText:      b.String(),
					IgnoreCosmetic: true,
				}))
			}
		}
	}
	storage, err := filterlist.NewRuleStorage(lists)
	if err != nil {
		return nil, fmt.Errorf("加载 AdGuard DNS 规则失败: %w", err)
	}
	return urlfilter.NewDNSEngine(storage), nil
}

func dnsRuleListName(id ufrules.ListID) string {
	switch id {
	case dnsListHosts:
		return "noad-hosts"
	case dnsListAllow:
		return "noad-allow"
	default:
		return ""
	}
}

func matchDNSEngine(engine *urlfilter.DNSEngine, host string, qtype uint16) dnsRuleMatch {
	if engine == nil {
		return dnsRuleMatch{}
	}
	name := normalizeHost(host)
	if name == "" {
		return dnsRuleMatch{}
	}
	res, _ := engine.MatchRequest(&urlfilter.DNSRequest{
		Hostname: name,
		DNSType:  ufrules.RRType(qtype),
	})
	if res == nil || res.NetworkRule == nil {
		return dnsRuleMatch{}
	}
	rule := res.NetworkRule
	m := dnsRuleMatch{
		verdict: dnsRuleBlock,
		rule:    rule.Text(),
		list:    dnsRuleListName(rule.GetFilterListID()),
	}
	if rule.Whitelist {
		m.verdict = dnsRuleAllow
	}
	return m
}

// handleDNS implements dnsproxy's Handler.  dnsproxy performs protocol-level
// request validation before calling us; we apply NoAd's allow/block policy,
// preserve the NAT64 probe and CNAME-chain checks, and report the same query
// statistics and rule-hit logs as the previous core.
func (s *DNSServer) handleDNS(ctx context.Context, p *agproxy.Proxy, dctx *agproxy.DNSContext) error {
	if dctx == nil || dctx.Req == nil {
		return nil
	}
	req := dctx.Req
	if len(req.Question) == 0 {
		resp := new(dns.Msg)
		resp.SetRcode(req, dns.RcodeFormatError)
		dctx.Res = resp
		return nil
	}
	q := req.Question[0]
	qname := strings.TrimSuffix(q.Name, ".")
	name := normalizeHost(q.Name)
	if name == dnsSelfTestName {
		dctx.Res = blockedDNSResponse(req, q)
		return nil
	}

	nat64Probe := name == "ipv4only.arpa"
	match := dnsRuleMatch{}
	if s.engine != nil && !nat64Probe {
		match = matchDNSEngine(s.engine, name, q.Qtype)
	}
	event := dnsQueryEvent{
		QName:   qname,
		QType:   q.Qtype,
		Verdict: match.verdict,
		Rule:    match.rule,
		ListID:  match.list,
	}

	var resp *dns.Msg
	blocked := false
	switch match.verdict {
	case dnsRuleBlock:
		blocked = true
		resp = blockedDNSResponse(req, q)
	default:
		queryCtx, cancel := context.WithTimeout(ctx, dnsQueryTimeout)
		var upstreamResp *dns.Msg
		var err error
		if nat64Probe {
			upstreamResp, err = exchangeNAT64Probe(queryCtx, s.up, req)
		} else {
			err = p.Resolve(queryCtx, dctx)
			upstreamResp = dctx.Res
		}
		cancel()

		if err != nil || upstreamResp == nil {
			resp = new(dns.Msg)
			resp.SetRcode(req, dns.RcodeServerFailure)
		} else {
			// An explicit allow rule for the question name bypasses filtering
			// of the whole response, including CNAME targets.
			if match.verdict == dnsRuleAllow {
				resp = upstreamResp
			} else if target := blockedCNAME(s.engine, upstreamResp, q); target != "" && !nat64Probe {
				blocked = true
				event.CNAME = target
				resp = blockedDNSResponse(req, q)
			} else {
				resp = upstreamResp
			}
		}
	}

	if resp == nil {
		resp = new(dns.Msg)
		resp.SetRcode(req, dns.RcodeServerFailure)
	}
	event.Blocked = blocked
	dctx.Res = resp

	if s.stats != nil {
		s.stats.DNS(blocked)
	}
	if s.ruleLog != nil {
		logDNSQuery(s.ruleLog, event)
	}
	return nil
}

func exchangeNAT64Probe(ctx context.Context, up *abpupstream.Client, req *dns.Msg) (*dns.Msg, error) {
	if up == nil {
		return nil, fmt.Errorf("NoAd 上游未初始化")
	}
	resp, err := up.ExchangePlain(ctx, req)
	if err != nil {
		return up.Exchange(ctx, req)
	}
	return resp, nil
}

func blockedDNSResponse(req *dns.Msg, q dns.Question) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(req)
	m.Authoritative = true
	switch q.Qtype {
	case dns.TypeA:
		m.Answer = append(m.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 0},
			A:   net.IPv4zero.To4(),
		})
	case dns.TypeAAAA:
		m.Answer = append(m.Answer, &dns.AAAA{
			Hdr:  dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 0},
			AAAA: net.IPv6zero,
		})
	}
	// Other types, including HTTPS (65) and SVCB (64), receive an empty
	// NOERROR so that no upstream HTTPS/SVCB/ECH/QUIC parameters leak to the
	// client.
	return m
}

// blockedCNAME walks the CNAME chain in resp starting at the query name and
// returns the first blocked target, if any.
func blockedCNAME(engine *urlfilter.DNSEngine, resp *dns.Msg, q dns.Question) string {
	if engine == nil || resp == nil {
		return ""
	}
	chain := make(map[string]string)
	for _, rr := range resp.Answer {
		cname, ok := rr.(*dns.CNAME)
		if !ok {
			continue
		}
		from := normalizeHost(cname.Hdr.Name)
		to := normalizeHost(cname.Target)
		if from != "" && to != "" {
			chain[from] = to
		}
	}
	if len(chain) == 0 {
		return ""
	}

	seen := make(map[string]struct{})
	current := normalizeHost(q.Name)
	for {
		next, ok := chain[current]
		if !ok {
			return ""
		}
		if _, dup := seen[next]; dup {
			return ""
		}
		seen[next] = struct{}{}
		if matchDNSEngine(engine, next, q.Qtype).verdict == dnsRuleBlock {
			return next
		}
		current = next
	}
}

func logDNSQuery(ruleLog *RuleMatchLogger, ev dnsQueryEvent) {
	verdict := "未命中 AdGuard 规则"
	action := "转发"
	switch {
	case ev.Blocked:
		verdict = "命中 拦截规则"
		action = "拦截"
	case ev.Verdict == dnsRuleAllow:
		verdict = "命中 放行规则"
		action = "放行"
	}
	detail := ""
	if ev.Rule != "" {
		detail += fmt.Sprintf(" 规则=%q", ev.Rule)
	}
	if ev.ListID != "" {
		detail += fmt.Sprintf(" 列表=%q", ev.ListID)
	}
	if ev.CNAME != "" {
		detail += fmt.Sprintf(" CNAME=%q", ev.CNAME)
	}
	ruleLog.logf("DNS 查询=%q 类型=%d 引擎=AdGuard 结论=%s%s 动作=%s",
		ev.QName, ev.QType, verdict, detail, action)
}

func (s *DNSServer) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		if s.proxy != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = s.proxy.Shutdown(ctx)
			cancel()
		}
		if s.up != nil {
			_ = s.up.Close()
		}
	})
}

// IPv6Ready reports whether the AdGuard core's optional IPv6 UDP/TCP listeners
// are both serving. The daemon must not install an IPv6 DNS redirect when they
// are unavailable, or IPv6-only resolvers would be pointed at a dead listener.
func (s *DNSServer) IPv6Ready() bool {
	return s != nil && s.ipv6
}

// Err retains the old DNSServer contract.  dnsproxy reports listener startup
// failures from Start and has no post-start error channel; runtime upstream
// failures are surfaced per-query as SERVFAIL.
func (s *DNSServer) Err() error {
	return nil
}
