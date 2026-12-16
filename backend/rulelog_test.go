package main

import (
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuleMatchDetails(t *testing.T) {
	hs := NewHostSet([]string{"ads.example.test"}, []string{"ok.ads.example.test"})
	blocked := hs.Match("x.ads.example.test")
	if blocked.AllowRule != "" || blocked.BlockRule != "ads.example.test" || !blocked.IsBlocked() {
		t.Fatalf("blocked match = %+v", blocked)
	}
	allowed := hs.Match("ok.ads.example.test")
	if allowed.AllowRule != "ok.ads.example.test" || allowed.BlockRule != "ads.example.test" || !allowed.IsAllowed() || allowed.IsBlocked() {
		t.Fatalf("allowlist match = %+v", allowed)
	}
	miss := hs.Match("clean.example.test")
	if miss.AllowRule != "" || miss.BlockRule != "" || miss.IsAllowed() || miss.IsBlocked() {
		t.Fatalf("miss match = %+v", miss)
	}
	if !hs.Blocked("x.ads.example.test") || hs.Blocked("ok.ads.example.test") {
		t.Fatal("HostSet.Blocked changed allowlist precedence")
	}

	rules := &URLRuleSet{Rules: []URLRule{
		{Host: "ads.example.test", Pattern: "/ad/*"},
		{Host: "whole.example.test"},
	}}
	rule, ok := rules.Match("cdn.ads.example.test", "/ad/x.js?q=1")
	if !ok || rule.String() != "ads.example.test/ad/*" {
		t.Fatalf("URL rule match = %+v ok=%v", rule, ok)
	}
	if _, ok := rules.Match("ads.example.test", "/other"); ok {
		t.Fatal("URL path miss unexpectedly matched")
	}
	rule, ok = rules.Match("deep.whole.example.test", "/any?q=1")
	if !ok || rule.String() != "whole.example.test" {
		t.Fatalf("host URL rule match = %+v ok=%v", rule, ok)
	}
}

func TestRuleLogFormattingAndRotation(t *testing.T) {
	dir := t.TempDir()
	logger, err := newRuleMatchLogger(dir)
	if err != nil {
		t.Fatal(err)
	}
	logger.logf("first %d", 1)
	logger.mu.Lock()
	logger.size = maxRuleLogBytes
	logger.mu.Unlock()
	logger.logf("rotated")
	logger.Close()

	path := filepath.Join(dir, "log", ruleLogFileName)
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(current)), "\n")
	if len(lines) != 1 || !strings.HasSuffix(lines[0], " rotated") ||
		len(lines[0]) < 20 || lines[0][4] != '-' || lines[0][7] != '-' || lines[0][10] != ' ' ||
		lines[0][13] != ':' || lines[0][16] != ':' {
		t.Fatalf("unexpected current rule log: %q", string(current))
	}
	old, err := os.ReadFile(path + ".old")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(old), " first 1") {
		t.Fatalf("rotated rule log missing old line: %q", string(old))
	}
}

func TestProxyFilterLogsDecisions(t *testing.T) {
	dir := t.TempDir()
	logger, err := newRuleMatchLogger(dir)
	if err != nil {
		t.Fatal(err)
	}
	hs := NewHostSet([]string{"ads.example.test"}, []string{"ok.ads.example.test"})
	rules := &URLRuleSet{Rules: []URLRule{{Host: "rule.example.test", Pattern: "/ad/*"}}}
	eng := &ProxyEngine{hosts: hs, urlRules: rules, ruleLog: logger}
	req := httptest.NewRequest("GET", "http://x/ad/x?q=1", nil)
	if !eng.filterRequest(nil, "ads.example.test", req, false) {
		t.Fatal("blocked host was not blocked")
	}
	if eng.filterRequest(nil, "ok.ads.example.test", req, false) {
		t.Fatal("allowlisted host was blocked")
	}
	if !eng.filterRequest(&connMeta{sni: "rule.example.test"}, "other.example.test", req, true) {
		t.Fatal("SNI URL rule did not block")
	}
	if eng.filterRequest(nil, "clean.example.test", req, false) {
		t.Fatal("clean request was blocked")
	}
	logger.Close()

	data, err := os.ReadFile(filepath.Join(dir, "log", ruleLogFileName))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		`HTTP host="ads.example.test" 路径="/ad/x?q=1" host规则[命中 Hosts规则 规则="ads.example.test"] URL规则[未检查(Hosts拦截)] 动作=拦截`,
		`HTTPS host="other.example.test" sni="rule.example.test" 路径="/ad/x?q=1" host规则[未命中 Hosts规则/白名单] sni规则[未命中 Hosts规则/白名单] URL规则[命中 URL规则 规则="rule.example.test/ad/*"（SNI）] 动作=拦截`,
		`未检查(白名单优先)`,
		`未命中 URL规则`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("rule log missing %q:\n%s", want, text)
		}
	}
}

func TestDNSLogsBlockedAndForwarded(t *testing.T) {
	up, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	go func() {
		buf := make([]byte, 65535)
		for {
			n, addr, err := up.ReadFromUDP(buf)
			if err != nil {
				return
			}
			q := append([]byte(nil), buf[:n]...)
			_, _ = up.WriteToUDP(fakeDNSReply(q, [4]byte{1, 2, 3, 4}), addr)
		}
	}()

	dir := t.TempDir()
	logger, err := newRuleMatchLogger(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := &DNSServer{
		hosts:     NewHostSet([]string{"blocked.example.test"}, nil),
		stats:     NewStats(t.TempDir()),
		ruleLog:   logger,
		upstreams: []string{up.LocalAddr().String()},
	}
	q, _ := buildDNSQuery("noad-selftest.invalid", 1)
	if resp := srv.handleQuery(q); resp == nil {
		t.Fatal("self-test query returned nil")
	}
	q, _ = buildDNSQuery("ad.blocked.example.test", 1)
	if resp := srv.handleQuery(q); resp == nil {
		t.Fatal("blocked query returned nil")
	}
	q, _ = buildDNSQuery("normal.example.test", 1)
	if resp := srv.handleQuery(q); resp == nil {
		t.Fatal("forwarded query returned nil")
	}
	logger.Close()

	data, err := os.ReadFile(filepath.Join(dir, "log", ruleLogFileName))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		`DNS 查询="ad.blocked.example.test" 类型=1 命中 Hosts规则 规则="blocked.example.test" 动作=拦截(NXDOMAIN)`,
		`DNS 查询="normal.example.test" 类型=1 未命中 Hosts规则/白名单 动作=转发`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("DNS rule log missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "noad-selftest.invalid") {
		t.Fatalf("self-test query was logged:\n%s", text)
	}
}
