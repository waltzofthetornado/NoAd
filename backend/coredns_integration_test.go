package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// startCoreTestUpstream serves the small DNS matrix used by the core
// integration test: normal A/AAAA answers and a CNAME chain whose target is
// blocked by the NoAd rule set.
func startCoreTestUpstream(t *testing.T) (string, func()) {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	handler := dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		resp := new(dns.Msg)
		resp.SetReply(req)
		resp.Authoritative = true
		if len(req.Question) == 0 {
			_ = w.WriteMsg(resp)
			return
		}
		name := strings.ToLower(strings.TrimSuffix(req.Question[0].Name, "."))
		qtype := req.Question[0].Qtype
		addA := func(owner string, ip net.IP) {
			resp.Answer = append(resp.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: dns.Fqdn(owner), Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
				A:   ip,
			})
		}
		switch name {
		case "alias.example.test", "allowalias.example.test":
			if qtype == dns.TypeA {
				resp.Answer = append(resp.Answer, &dns.CNAME{
					Hdr:    dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 60},
					Target: dns.Fqdn("blocked.example.test"),
				})
				addA("blocked.example.test", net.IPv4(1, 2, 3, 4))
			}
		default:
			if qtype == dns.TypeA {
				addA(name, net.IPv4(1, 2, 3, 4))
			} else if qtype == dns.TypeAAAA {
				resp.Answer = append(resp.Answer, &dns.AAAA{
					Hdr:  dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: 60},
					AAAA: net.ParseIP("2001:db8::1"),
				})
			} else {
				resp.Rcode = dns.RcodeNameError
			}
		}
		_ = w.WriteMsg(resp)
	})
	srv := &dns.Server{PacketConn: pc, Handler: handler}
	started := make(chan struct{})
	srv.NotifyStartedFunc = func() { close(started) }
	go func() { _ = srv.ActivateAndServe() }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("fake DNS upstream did not start")
	}
	return pc.LocalAddr().String(), func() { _ = srv.Shutdown() }
}

func queryCoreTestDNS(t *testing.T, port int, name string, qtype uint16) *dns.Msg {
	t.Helper()
	c := &dns.Client{Net: "udp", Timeout: 5 * time.Second}
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	resp, rtt, err := c.Exchange(m, fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("query %s type %d failed after %s: %v", name, qtype, rtt, err)
	}
	return resp
}

func hasCoreTestA(t *testing.T, resp *dns.Msg, ip string) bool {
	t.Helper()
	for _, rr := range resp.Answer {
		if a, ok := rr.(*dns.A); ok && a.A.String() == ip {
			return true
		}
	}
	return false
}

func TestDNSCoreIntegration(t *testing.T) {
	disableMarkForTests = true
	defer func() { disableMarkForTests = false }()

	upstream, closeUpstream := startCoreTestUpstream(t)
	defer closeUpstream()

	port := freePort(t)
	stats := NewStats(t.TempDir())
	logDir := t.TempDir()
	logger, err := newRuleMatchLogger(logDir)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.Close()

	hosts := NewHostSet(
		[]string{"ads.example.test", "blocked.example.test", "ipv4only.arpa"},
		[]string{"ok.ads.example.test", "allowalias.example.test"},
	)
	cfg := defaultConfig()
	cfg.DNSUpstreams = []string{upstream}
	srv, err := startDNSServerAt(cfg, hosts, stats, port, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// selftest: direct block, not counted or logged.
	resp := queryCoreTestDNS(t, port, dnsSelfTestName, dns.TypeA)
	if resp.Rcode != dns.RcodeSuccess || !hasCoreTestA(t, resp, "0.0.0.0") {
		t.Fatalf("selftest response=%v", resp)
	}
	if snap := stats.Snapshot(); snap.Today.DNSQueries != 0 || snap.Today.DNSBlocked != 0 {
		t.Fatalf("selftest counted in stats: %+v", snap.Today)
	}

	// blocked: 0.0.0.0, counted.
	resp = queryCoreTestDNS(t, port, "x.ads.example.test", dns.TypeA)
	if resp.Rcode != dns.RcodeSuccess || !hasCoreTestA(t, resp, "0.0.0.0") {
		t.Fatalf("blocked response=%v", resp)
	}
	if snap := stats.Snapshot(); snap.Today.DNSQueries != 1 || snap.Today.DNSBlocked != 1 {
		t.Fatalf("stats after block: %+v", snap.Today)
	}

	// allow/normal: forwarded to the fake upstream.
	resp = queryCoreTestDNS(t, port, "ok.ads.example.test", dns.TypeA)
	if !hasCoreTestA(t, resp, "1.2.3.4") || hasCoreTestA(t, resp, "0.0.0.0") {
		t.Fatalf("allow response=%v", resp)
	}
	resp = queryCoreTestDNS(t, port, "normal.example.test", dns.TypeA)
	if !hasCoreTestA(t, resp, "1.2.3.4") {
		t.Fatalf("normal response=%v", resp)
	}

	// CNAME target blocked while the query name itself is not blocked.
	resp = queryCoreTestDNS(t, port, "alias.example.test", dns.TypeA)
	if resp.Rcode != dns.RcodeSuccess || !hasCoreTestA(t, resp, "0.0.0.0") || hasCoreTestA(t, resp, "1.2.3.4") {
		t.Fatalf("CNAME blocked response=%v", resp)
	}

	// An allow rule for the query name bypasses CNAME target filtering.
	resp = queryCoreTestDNS(t, port, "allowalias.example.test", dns.TypeA)
	if !hasCoreTestA(t, resp, "1.2.3.4") || hasCoreTestA(t, resp, "0.0.0.0") {
		t.Fatalf("allow CNAME response=%v", resp)
	}

	// NAT64 probe bypasses filtering even when it is present in the block set.
	resp = queryCoreTestDNS(t, port, "ipv4only.arpa", dns.TypeA)
	if !hasCoreTestA(t, resp, "1.2.3.4") {
		t.Fatalf("NAT64 probe response=%v", resp)
	}

	// AAAA block answer is ::.
	resp = queryCoreTestDNS(t, port, "ads.example.test", dns.TypeAAAA)
	if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 1 {
		t.Fatalf("AAAA block response=%v", resp)
	}
	if aaaa, ok := resp.Answer[0].(*dns.AAAA); !ok || aaaa.AAAA.String() != "::" {
		t.Fatalf("AAAA block answer=%v", resp.Answer)
	}

	// HTTPS block answer is empty NOERROR.
	resp = queryCoreTestDNS(t, port, "ads.example.test", dns.TypeHTTPS)
	if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 0 {
		t.Fatalf("HTTPS block response=%v", resp)
	}

	snap := stats.Snapshot()
	if snap.Today.DNSQueries != 8 || snap.Today.DNSBlocked != 4 {
		t.Fatalf("final stats=%+v want queries=8 blocked=4", snap.Today)
	}

	data, err := os.ReadFile(filepath.Join(logDir, "log", ruleLogFileName))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"引擎=AdGuard",
		`DNS 查询="x.ads.example.test"`,
		`规则="||ads.example.test^"`,
		`列表="noad-hosts"`,
		`DNS 查询="ipv4only.arpa"`,
		`CNAME="blocked.example.test"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rule log missing %q:\n%s", want, text)
		}
	}
	for _, banned := range []string{"AdBlockPro", "AdBlock Pro", dnsSelfTestName} {
		if strings.Contains(text, banned) {
			t.Errorf("rule log contains %q:\n%s", banned, text)
		}
	}
}
