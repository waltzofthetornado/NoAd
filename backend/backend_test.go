package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDomainAndHostMatching(t *testing.T) {
	lines := "# comment\n" +
		"0.0.0.0 ads.example.com\n" +
		"0.0.0.0 tracker.example.net\n" +
		"127.0.0.1 localhost\n" +
		"||banner.example.org^\n" +
		"0.0.0.0 0.0.0.0\n" +
		"bad_domain.example\n"
	got := ParseHostsData([]byte(lines))
	if len(got) != 3 {
		t.Fatalf("got %d domains: %v", len(got), got)
	}
	hs := NewHostSet([]string{"ads.example.com", "tracker.example.net", "banner.example.org"}, []string{"cdn.ads.example.com"})
	cases := map[string]bool{
		"ads.example.com":         true,
		"x.ads.example.com":       true,
		"cdn.ads.example.com":     false,
		"sub.cdn.ads.example.com": false,
		"tracker.example.net":     true,
		"example.net":             false,
		"banner.example.org":      true,
		"localhost":               false,
	}
	for host, want := range cases {
		if got := hs.Blocked(host); got != want {
			t.Errorf("Blocked(%q)=%v want %v", host, got, want)
		}
	}
	if _, err := ParseHostsStrict([]byte("0.0.0.0 good.example.com\nnot a hosts rule\n")); err == nil {
		t.Fatal("expected strict parser to reject an invalid line")
	}
	allow, err := ParseAllowlistStrict([]byte("# ok\n@@||example.com^\nexample.org/path\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(allow) != 2 || allow[0] != "example.com" || allow[1] != "example.org" {
		t.Fatalf("unexpected allowlist %v", allow)
	}
}

func TestDNSEngineKeepsSuffixAndAllowPrecedence(t *testing.T) {
	hs := NewHostSet([]string{"ads.example.test", "example.com"}, []string{"ok.ads.example.test"})
	engine, err := buildDNSEngine(hs)
	if err != nil {
		t.Fatal(err)
	}
	if got := matchDNSEngine(engine, "sub.ads.example.test", 1); got.verdict != dnsRuleBlock {
		t.Fatalf("subdomain verdict=%v want block", got.verdict)
	}
	if got := matchDNSEngine(engine, "ok.ads.example.test", 1); got.verdict != dnsRuleAllow {
		t.Fatalf("allowlist verdict=%v want allow", got.verdict)
	}
	if got := matchDNSEngine(engine, "example.com", 1); got.verdict != dnsRuleBlock {
		t.Fatalf("exact verdict=%v want block", got.verdict)
	}
	if got := matchDNSEngine(engine, "example.org", 1); got.verdict != dnsRuleNone {
		t.Fatalf("unrelated verdict=%v want none", got.verdict)
	}
	if got := matchDNSEngine(engine, "noad-selftest.invalid", 1); got.verdict != dnsRuleNone {
		t.Fatalf("selftest verdict=%v want none (handled directly by handler)", got.verdict)
	}
}

func TestBuildHostsOffline(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 a.example.com\n0.0.0.0 keep.example.com\n")
	mustWrite(t, filepath.Join(dir, customHostsFileName), "0.0.0.0 custom.example.com\n")
	mustWrite(t, filepath.Join(dir, allowlistFileName), "keep.example.com\n")
	mustWrite(t, filepath.Join(dir, cleanupSkipFileName), "com.noad.app\n")
	r, err := BuildHosts(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Domains != 2 {
		t.Fatalf("domains=%d want 2", r.Domains)
	}
	data, _ := os.ReadFile(filepath.Join(dir, hostsFileName))
	if !strings.Contains(string(data), "0.0.0.0 custom.example.com") {
		t.Fatal("custom rule missing")
	}
	if strings.Contains(string(data), "keep.example.com") {
		t.Fatal("allowlisted domain was written to hosts")
	}
	if r.LastUpdateUnix == 0 {
		t.Fatal("last update timestamp missing")
	}
}

func TestIsAdCacheName(t *testing.T) {
	trueNames := []string{"admob", "AdMobCache", "ad_cache", "ads", "banner_ad.html", "applovin", "UnityAdsCache", "ads.json", "mopub-cache", "bytedance_sdk", "csj"}
	for _, n := range trueNames {
		if !isAdCacheName(n) {
			t.Errorf("isAdCacheName(%q) = false, want true", n)
		}
	}
	falseNames := []string{"downloads", "shadow", "header", "adapter", "unity3d", "cache", "data", "uploads", "readme.txt", "graphics"}
	for _, n := range falseNames {
		if isAdCacheName(n) {
			t.Errorf("isAdCacheName(%q) = true, want false", n)
		}
	}
}

func TestCleanupOnlyDeletesAdCache(t *testing.T) {
	base := t.TempDir()
	oldUser, oldDE, oldMedia := cleanupUserRoot, cleanupUserDERoot, cleanupMediaRoot
	defer func() {
		cleanupUserRoot, cleanupUserDERoot, cleanupMediaRoot = oldUser, oldDE, oldMedia
	}()
	cleanupUserRoot = filepath.Join(base, "user")
	cleanupUserDERoot = filepath.Join(base, "user_de")
	cleanupMediaRoot = filepath.Join(base, "media")

	app := filepath.Join(cleanupUserRoot, "0", "com.example.app", "cache")
	mustWrite(t, filepath.Join(app, "admob", "banner.bin"), strings.Repeat("a", 100))
	mustWrite(t, filepath.Join(app, "downloads", "keep.bin"), strings.Repeat("b", 50))
	mustWrite(t, filepath.Join(app, "unity3d", "ads", "ad.json"), strings.Repeat("c", 10))
	mustWrite(t, filepath.Join(app, "shadow", "keep.bin"), "keep")
	mustWrite(t, filepath.Join(app, "header.dat"), "keep")
	sys := filepath.Join(cleanupUserRoot, "0", "com.android.systemui", "cache", "ads")
	mustWrite(t, filepath.Join(sys, "protected.bin"), "protected")
	de := filepath.Join(cleanupUserDERoot, "0", "com.example.de", "cache", "applovin")
	mustWrite(t, filepath.Join(de, "x.bin"), "12345")
	ext := filepath.Join(cleanupMediaRoot, "0", "Android", "data", "com.example.ext", "cache", "mopub")
	mustWrite(t, filepath.Join(ext, "y.bin"), "1234567")

	dd := filepath.Join(base, "data")
	mustWrite(t, filepath.Join(dd, cleanupSkipFileName), "com.noad.app\n")
	res, err := RunCleanup(dd, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.FreedBytes != 100+10+5+7 {
		t.Fatalf("freed=%d want %d (result=%+v)", res.FreedBytes, 100+10+5+7, res)
	}
	if _, err := os.Stat(filepath.Join(app, "downloads", "keep.bin")); err != nil {
		t.Fatal("unrelated cache was deleted")
	}
	if _, err := os.Stat(filepath.Join(app, "shadow", "keep.bin")); err != nil {
		t.Fatal("unrelated shadow cache was deleted")
	}
	if _, err := os.Stat(filepath.Join(sys, "protected.bin")); err != nil {
		t.Fatal("protected system cache was deleted")
	}
	entries, _ := os.ReadDir(filepath.Join(app, "admob"))
	if len(entries) != 0 {
		t.Fatalf("matched directory should be left empty, found %d entries", len(entries))
	}
	state := loadCleanupState(dd)
	if state.LastCleanupUnix == 0 || state.TotalFreedBytes != res.FreedBytes || state.TotalRuns != 1 {
		t.Fatalf("bad cleanup state %+v", state)
	}
	res2, err := RunCleanup(dd, false)
	if err != nil {
		t.Fatal(err)
	}
	if res2.FreedBytes != 0 || res2.DeletedFiles != 0 {
		t.Fatalf("second run should find no new files: %+v", res2)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func fakeDNSReply(query []byte, ip [4]byte) []byte {
	if len(query) < 12 {
		return nil
	}
	q, err := parseDNSQuestion(query)
	if err != nil {
		return nil
	}
	resp := make([]byte, 0, q.End+16)
	resp = append(resp, query[:2]...)
	flags := uint16(0x8180)
	resp = append(resp, byte(flags>>8), byte(flags))
	resp = append(resp, 0, 1, 0, 1, 0, 0, 0, 0)
	resp = append(resp, query[12:q.End]...)
	resp = append(resp, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
	resp = append(resp, ip[:]...)
	return resp
}

func freePort(t *testing.T) int {
	t.Helper()
	for i := 0; i < 20; i++ {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		c, err := net.ListenPacket("udp4", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue
		}
		c.Close()
		return port
	}
	t.Fatal("no free port")
	return 0
}

func TestDNSServerBlockAndForward(t *testing.T) {
	disableMarkForTests = true
	defer func() { disableMarkForTests = false }()

	up, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	upAddr := up.LocalAddr().(*net.UDPAddr)
	go func() {
		buf := make([]byte, 65535)
		for {
			n, addr, err := up.ReadFromUDP(buf)
			if err != nil {
				return
			}
			q := append([]byte(nil), buf[:n]...)
			name := ""
			if qq, err := parseDNSQuestion(q); err == nil {
				name = qq.Name
			}
			var reply []byte
			if name == "normal.example.test" {
				reply = fakeDNSReply(q, [4]byte{1, 2, 3, 4})
			} else {
				reply = syntheticDNSError(q, 3)
			}
			_, _ = up.WriteToUDP(reply, addr)
		}
	}()

	port := freePort(t)
	cfg := defaultConfig()
	cfg.DNSUpstreams = []string{upAddr.String()}
	hs := NewHostSet([]string{"ads.example.test"}, nil)
	stats := NewStats(t.TempDir())
	srv, err := startDNSServerAt(cfg, hs, stats, port, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	udp, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	_ = udp.SetDeadline(time.Now().Add(5 * time.Second))

	buf := make([]byte, 65535)

	// The reserved self-test rule is answered by the core and must not affect
	// user-visible statistics.
	qs, ids := buildDNSQuery(dnsSelfTestName, 1)
	if _, err := udp.Write(qs); err != nil {
		t.Fatal(err)
	}
	n, err := udp.Read(buf)
	if err != nil {
		t.Fatalf("self-test DNS query failed: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != ids {
		t.Fatal("self-test DNS id mismatch")
	}
	selfIPs, err := parseDNSAnswers(buf[:n])
	if err != nil || len(selfIPs) != 1 || selfIPs[0].String() != "0.0.0.0" {
		t.Fatalf("self-test DNS answer unexpected: %v %v", selfIPs, err)
	}
	if snap0 := stats.Snapshot(); snap0.Today.DNSQueries != 0 || snap0.Today.DNSBlocked != 0 {
		t.Fatalf("self-test query changed stats: %+v", snap0.Today)
	}

	// Blocked query → AdGuard DNS core IP block answer (0.0.0.0), stats blocked++.
	q1, id1 := buildDNSQuery("ad.ads.example.test", 1)
	if _, err := udp.Write(q1); err != nil {
		t.Fatal(err)
	}
	n, err = udp.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != id1 {
		t.Fatal("DNS id mismatch")
	}
	if dnsFlags(buf[:n])&0x000f != 0 {
		t.Fatalf("blocked RCODE=%d want 0", dnsFlags(buf[:n])&0x000f)
	}
	blockedIPs, err := parseDNSAnswers(buf[:n])
	if err != nil || len(blockedIPs) != 1 || blockedIPs[0].String() != "0.0.0.0" {
		t.Fatalf("blocked answer unexpected: %v %v", blockedIPs, err)
	}
	snap := stats.Snapshot()
	if snap.Today.DNSBlocked != 1 || snap.Today.DNSQueries != 1 {
		t.Fatalf("bad DNS stats %+v", snap.Today)
	}

	// Normal query is forwarded to the fake upstream through the core.
	q2, id2 := buildDNSQuery("normal.example.test", 1)
	if _, err := udp.Write(q2); err != nil {
		t.Fatal(err)
	}
	n, err = udp.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != id2 {
		t.Fatal("DNS id mismatch")
	}
	ips, err := parseDNSAnswers(buf[:n])
	if err != nil || len(ips) != 1 || ips[0].String() != "1.2.3.4" {
		t.Fatalf("forwarded response unexpected: ips=%v err=%v", ips, err)
	}
	snap = stats.Snapshot()
	if snap.Today.DNSBlocked != 1 || snap.Today.DNSQueries != 2 {
		t.Fatalf("bad DNS stats after forward %+v", snap.Today)
	}
}

// Network integration test. Run with NOAD_NET_TEST=1 go test -run TestFetchHostsNetwork.
func TestFetchHostsNetwork(t *testing.T) {
	if os.Getenv("NOAD_NET_TEST") == "" {
		t.Skip("set NOAD_NET_TEST=1 to run network tests")
	}
	disableMarkForTests = true
	defer func() { disableMarkForTests = false }()
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, hostsBaseFileName), "0.0.0.0 base.example.com\n")
	mustWrite(t, filepath.Join(dir, allowlistFileName), "adaway.org\n")
	mustWrite(t, filepath.Join(dir, sourcesFileName), "https://adaway.org/hosts.txt\n")
	mustWrite(t, filepath.Join(dir, customHostsFileName), "")
	r, err := BuildHosts(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Fetched || r.SourcesOK != 1 || r.RemoteDomains < 5000 || r.Domains < 5000 {
		t.Fatalf("unexpected fetch result: %+v", r)
	}
	if r.LastUpdateUnix == 0 {
		t.Fatal("last_update was not set")
	}
}
