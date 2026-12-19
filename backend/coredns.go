package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	abprules "noad/abp/rules"
	abpserver "noad/abp/server"
	abpupstream "noad/abp/upstream"
)

const (
	// dnsQueryTimeout follows the AdBlock Pro core default for one upstream
	// exchange. The core also supports per-upstream racing and caching.
	dnsQueryTimeout = 5 * time.Second
	// dnsSelfTestName is answered locally so the daemon can prove that port 53
	// redirects reach this process. It is filtered out of user statistics and
	// rule-hit logs.
	dnsSelfTestName = "noad-selftest.invalid"
)

// DNSServer adapts the AdBlock Pro abp-dns core (server, rule engine and
// upstream client) to NoAd's daemon lifecycle and status/stats hooks.
type DNSServer struct {
	srv *abpserver.Server
	up  *abpupstream.Client

	fatalMu  sync.Mutex
	fatalErr error

	closeOnce sync.Once
}

func startDNSServer(cfg Config, hosts *HostSet, stats *Stats, ruleLog *RuleMatchLogger) (*DNSServer, error) {
	return startDNSServerAt(cfg, hosts, stats, dnsLocalPort, ruleLog)
}

func startDNSServerAt(cfg Config, hosts *HostSet, stats *Stats, port int, ruleLog *RuleMatchLogger) (*DNSServer, error) {
	engine, err := buildCoreDNSRules(hosts)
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
		return nil, fmt.Errorf("启动 AdBlock Pro DNS 核心失败: %w", err)
	}
	s := &DNSServer{up: upstreamClient}
	srv, err := abpserver.New(abpserver.Config{
		ListenUDP: fmt.Sprintf("127.0.0.1:%d", port),
		ListenTCP: fmt.Sprintf("127.0.0.1:%d", port),
		Listen6:   fmt.Sprintf("[::1]:%d", port),
		BlockMode: abpserver.BlockModeIP,
		Timeout:   dnsQueryTimeout,
		Upstream:  upstreamClient,
		Engine:    engine,
		OnQuery: func(ev abpserver.QueryEvent) {
			if strings.EqualFold(ev.QName, dnsSelfTestName) {
				return
			}
			if stats != nil {
				stats.DNS(ev.Blocked)
			}
			if ruleLog != nil {
				logCoreDNSQuery(ruleLog, ev)
			}
		},
	})
	if err != nil {
		_ = upstreamClient.Close()
		return nil, err
	}
	if err := srv.Start(); err != nil {
		_ = upstreamClient.Close()
		return nil, err
	}
	s.srv = srv
	return s, nil
}

// buildCoreDNSRules converts NoAd's active hosts/allowlist domains into
// AdBlock Pro core rules. Suffix rules preserve NoAd's existing domain-level
// matching (including subdomains), and allow rules use the core's subscription
// allow band so a whitelist still wins over a matching block rule.
func buildCoreDNSRules(hosts *HostSet) (*abprules.Engine, error) {
	engine := abprules.New()
	var b strings.Builder
	if hosts != nil {
		for domain := range hosts.Block {
			b.WriteString("||")
			b.WriteString(domain)
			b.WriteString("^\n")
		}
	}
	if b.Len() > 0 {
		if _, err := engine.LoadList("noad-hosts", false, strings.NewReader(b.String())); err != nil {
			return nil, fmt.Errorf("加载 AdBlock Pro DNS 拦截规则失败: %w", err)
		}
	}
	b.Reset()
	if hosts != nil {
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
	}
	if b.Len() > 0 {
		if _, err := engine.LoadList("noad-allow", false, strings.NewReader(b.String())); err != nil {
			return nil, fmt.Errorf("加载 AdBlock Pro DNS 放行规则失败: %w", err)
		}
	}
	// The reserved probe is not part of user rules and must always be blocked
	// with the core's 0.0.0.0/:: answer, independently of the loaded lists.
	engine.AddRule("noad-selftest", false, "||"+dnsSelfTestName+"^")
	return engine, nil
}

func logCoreDNSQuery(ruleLog *RuleMatchLogger, ev abpserver.QueryEvent) {
	verdict := "未命中 AdBlock Pro 规则"
	action := "转发"
	switch {
	case ev.Blocked:
		verdict = "命中 拦截规则"
		action = "拦截"
	case ev.Verdict == abprules.VerdictAllow:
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
	ruleLog.logf("DNS 查询=%q 类型=%d 引擎=AdBlockPro 结论=%s%s 动作=%s",
		ev.QName, ev.QType, verdict, detail, action)
}

func (s *DNSServer) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		if s.srv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = s.srv.Shutdown(ctx)
			cancel()
		}
		if s.up != nil {
			_ = s.up.Close()
		}
	})
}

// IPv6Ready reports whether the core's optional IPv6 UDP/TCP listeners are
// both serving. The daemon must not install an IPv6 DNS redirect when they are
// unavailable, or IPv6-only resolvers would be pointed at a dead listener.
func (s *DNSServer) IPv6Ready() bool {
	if s == nil || s.srv == nil {
		return false
	}
	udp, tcp := s.srv.IPv6Addrs()
	return udp != nil && tcp != nil
}

func (s *DNSServer) Err() error {
	if s == nil {
		return nil
	}
	s.fatalMu.Lock()
	if s.fatalErr != nil {
		err := s.fatalErr
		s.fatalMu.Unlock()
		return err
	}
	s.fatalMu.Unlock()
	if s.srv == nil {
		return nil
	}
	select {
	case err := <-s.srv.Errors():
		if err == nil {
			return nil
		}
		s.fatalMu.Lock()
		if s.fatalErr == nil {
			s.fatalErr = err
		}
		s.fatalMu.Unlock()
		return err
	default:
		return nil
	}
}
