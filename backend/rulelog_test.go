package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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

func TestDNSLogsBlockedAndForwarded(t *testing.T) {
	disableMarkForTests = true
	defer func() { disableMarkForTests = false }()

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
	defer logger.Close()
	cfg := defaultConfig()
	cfg.DNSUpstreams = []string{up.LocalAddr().String()}
	port := freePort(t)
	srv, err := startDNSServerAt(cfg, NewHostSet([]string{"blocked.example.test"}, nil),
		NewStats(t.TempDir()), port, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	conn, err := net.Dial("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 65535)
	for _, name := range []string{dnsSelfTestName, "ad.blocked.example.test", "normal.example.test"} {
		q, _ := buildDNSQuery(name, 1)
		if _, err := conn.Write(q); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Read(buf); err != nil {
			t.Fatalf("DNS query %s failed: %v", name, err)
		}
	}

	data, err := os.ReadFile(filepath.Join(dir, "log", ruleLogFileName))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		`DNS 查询="ad.blocked.example.test" 类型=1 引擎=AdBlockPro 结论=命中 拦截规则 规则="||blocked.example.test^" 列表="noad-hosts" 动作=拦截`,
		`DNS 查询="normal.example.test" 类型=1 引擎=AdBlockPro 结论=未命中 AdBlock Pro 规则 动作=转发`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("DNS rule log missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, dnsSelfTestName) {
		t.Fatalf("self-test query was logged:\n%s", text)
	}
}
