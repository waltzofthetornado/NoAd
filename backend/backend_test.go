package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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

func TestURLRules(t *testing.T) {
	rules, err := ParseURLRulesData([]byte(`
# comment
example.com/ads/*
||banner.example.net/api^
plain.example.org
example.com/*/promo/*
`))
	if err != nil {
		t.Fatal(err)
	}
	set := &URLRuleSet{Rules: rules}
	cases := []struct {
		host, path string
		want       bool
	}{
		{"example.com", "/ads/a.js", true},
		{"cdn.example.com", "/ads/x?y=1", true},
		{"example.com", "/ok", false},
		{"example.com/ads", "/ads", false},
		{"banner.example.net", "/api/v2", true},
		{"banner.example.net", "/api", true},
		{"banner.example.net", "/other", false},
		{"plain.example.org", "/anything", true},
		{"sub.plain.example.org", "/", true},
		{"example.org", "/", false},
		{"example.com", "/x/promo/1", true},
		{"example.com", "/x/y/promo/1", true},
	}
	for _, c := range cases {
		if got := set.Blocked(c.host, c.path); got != c.want {
			t.Errorf("Blocked(%q,%q)=%v want %v", c.host, c.path, got, c.want)
		}
	}
	if globMatch("/ads/*", "/ads/a/b") != true {
		t.Error("glob should let * cross '/'")
	}
	if globMatch("/ads?x", "/ads?x") != true {
		t.Error("question mark must be literal in path patterns")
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

	// Regular app: an ad SDK cache and unrelated caches.
	app := filepath.Join(cleanupUserRoot, "0", "com.example.app", "cache")
	mustWrite(t, filepath.Join(app, "admob", "banner.bin"), strings.Repeat("a", 100))
	mustWrite(t, filepath.Join(app, "downloads", "keep.bin"), strings.Repeat("b", 50))
	mustWrite(t, filepath.Join(app, "unity3d", "ads", "ad.json"), strings.Repeat("c", 10))
	mustWrite(t, filepath.Join(app, "shadow", "keep.bin"), "keep")
	mustWrite(t, filepath.Join(app, "header.dat"), "keep")
	// Protected system app must not be touched.
	sys := filepath.Join(cleanupUserRoot, "0", "com.android.systemui", "cache", "ads")
	mustWrite(t, filepath.Join(sys, "protected.bin"), "protected")
	// Device-encrypted cache.
	de := filepath.Join(cleanupUserDERoot, "0", "com.example.de", "cache", "applovin")
	mustWrite(t, filepath.Join(de, "x.bin"), "12345")
	// External cache.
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
	// A second run with no new ad data should not grow totals.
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
		// Make sure it is free for UDP too.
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
	upstreamDone := make(chan struct{})
	go func() {
		defer close(upstreamDone)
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

	// The reserved self-test name is answered locally with a fixed A record
	// and must not affect user-visible statistics.
	qs, ids := buildDNSQuery("noad-selftest.invalid", 1)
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
	if err != nil || len(selfIPs) != 1 || selfIPs[0].String() != "192.0.2.1" {
		t.Fatalf("self-test DNS answer unexpected: %v %v", selfIPs, err)
	}
	if snap0 := stats.Snapshot(); snap0.Today.DNSQueries != 0 || snap0.Today.DNSBlocked != 0 {
		t.Fatalf("self-test query changed stats: %+v", snap0.Today)
	}

	// Blocked query → NXDOMAIN, stats blocked++.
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
	if dnsFlags(buf[:n])&0x000f != 3 {
		t.Fatalf("blocked RCODE=%d want 3", dnsFlags(buf[:n])&0x000f)
	}
	snap := stats.Snapshot()
	if snap.Today.DNSBlocked != 1 || snap.Today.DNSQueries != 1 {
		t.Fatalf("bad DNS stats %+v", snap.Today)
	}

	// Allowed normal query is forwarded to the fake upstream.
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

func TestClientHelloParsing(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	_ = c1.SetDeadline(time.Now().Add(4 * time.Second))
	_ = c2.SetDeadline(time.Now().Add(4 * time.Second))
	done := make(chan struct{})
	go func() {
		defer close(done)
		tc := tls.Client(c1, &tls.Config{ServerName: "ads.example.test", InsecureSkipVerify: true, NextProtos: []string{"h2", "http/1.1"}})
		_ = tc.Handshake()
		_ = c1.Close()
	}()
	info, raw, err := readClientHello(c2)
	if err != nil {
		t.Fatalf("readClientHello: %v", err)
	}
	if info.SNI != "ads.example.test" {
		t.Fatalf("SNI=%q", info.SNI)
	}
	if len(info.ALPN) != 2 || info.ALPN[0] != "h2" || info.ALPN[1] != "http/1.1" {
		t.Fatalf("ALPN=%v", info.ALPN)
	}
	if info.LegacyVersion == 0 {
		t.Fatal("LegacyVersion was not parsed")
	}
	if len(info.CipherSuites) == 0 {
		t.Fatal("CipherSuites were not parsed")
	}
	if len(info.SupportedVersions) == 0 {
		t.Fatal("SupportedVersions were not parsed")
	}
	if !info.SupportsHTTP() {
		t.Fatal("expected HTTP/1.1 or HTTP/2 ALPN")
	}
	if !(clientHelloInfo{}).SupportsHTTP() {
		t.Fatal("expected missing ALPN to be treated as HTTP/1.1")
	}
	if !(clientHelloInfo{ALPN: []string{"h2"}}).SupportsHTTP() {
		t.Fatal("expected h2-only ALPN to be supported")
	}
	if (clientHelloInfo{ALPN: []string{"ftp"}}).SupportsHTTP() {
		t.Fatal("unexpected support for non-HTTP ALPN")
	}
	if len(raw) == 0 {
		t.Fatal("no raw ClientHello bytes")
	}
	_ = c2.Close()
	<-done
}

func newEngineTest(t *testing.T, mode string, hs *HostSet, rules *URLRuleSet, ca *CertAuthority) (*ProxyEngine, *Stats, *httptest.Server, *httptest.Server) {
	t.Helper()
	disableMarkForTests = true
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "upstream-ok:"+r.URL.Path+":"+r.Host)
	})
	upstream := httptest.NewUnstartedServer(handler)
	upstream.EnableHTTP2 = true
	upstream.StartTLS()
	plainUpstream := httptest.NewServer(handler)
	tlsURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	plainURL, err := url.Parse(plainUpstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg := defaultConfig()
	cfg.HTTPSMode = mode
	stats := NewStats(t.TempDir())
	eng, err := startProxyEngineAt(mode, cfg, hs, rules, []string{"allowed.test.example"}, stats, ca, proxyPorts{TLS4: 19443, TLS6: 19443, HTTP4: 19080, HTTP6: 19080}, nil, "")
	if err != nil {
		upstream.Close()
		plainUpstream.Close()
		t.Fatal(err)
	}
	eng.testInsecureUpstream = true
	eng.testResolve = func(host string) (net.IP, int, bool) {
		switch host {
		case "normal.test.example":
			p, _ := strconv.Atoi(tlsURL.Port())
			return net.ParseIP("127.0.0.1"), p, true
		case "unlisted.test.example":
			p, _ := strconv.Atoi(tlsURL.Port())
			return net.ParseIP("127.0.0.1"), p, true
		case "plain.test.example":
			p, _ := strconv.Atoi(plainURL.Port())
			return net.ParseIP("127.0.0.1"), p, true
		}
		return nil, 0, false
	}
	return eng, stats, upstream, plainUpstream
}

func loadTestCA(t *testing.T, dir string) *x509.CertPool {
	t.Helper()
	data, err := os.ReadFile(caCertPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		t.Fatal("cannot parse test CA")
	}
	return pool
}

func TestHTTPSMITMFiltering(t *testing.T) {
	dir := t.TempDir()
	if _, err := ensureCA(dir); err != nil {
		t.Fatal(err)
	}
	ca, err := loadCertAuthority(dir)
	if err != nil {
		t.Fatal(err)
	}
	hs := NewHostSet([]string{"ads.test.example"}, []string{"allowed.test.example"})
	rules, _ := ParseURLRulesData([]byte("normal.test.example/ads/*\nplain.test.example/ads/*\n"))
	eng, stats, upstream, plainUpstream := newEngineTest(t, "mitm", hs, &URLRuleSet{Rules: rules}, ca)
	defer upstream.Close()
	defer plainUpstream.Close()
	defer eng.Close()
	pool := loadTestCA(t, dir)

	doReq := func(path string) (string, error) {
		d := &net.Dialer{Timeout: 5 * time.Second}
		conn, err := tls.DialWithDialer(d, "tcp", "127.0.0.1:19443", &tls.Config{
			ServerName: "normal.test.example",
			RootCAs:    pool,
			NextProtos: []string{"http/1.1"},
		})
		if err != nil {
			return "", err
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
		if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: normal.test.example\r\nConnection: close\r\n\r\n", path); err != nil {
			return "", err
		}
		b, err := io.ReadAll(conn)
		return string(b), err
	}
	resp, err := doReq("/ok")
	if err != nil {
		t.Fatalf("MITM request failed: %v", err)
	}
	if !strings.Contains(resp, "200 OK") || !strings.Contains(resp, "upstream-ok:/ok:normal.test.example") {
		t.Fatalf("unexpected MITM response: %q", resp)
	}
	resp, err = doReq("/ads/banner.js")
	if err != nil {
		t.Fatalf("blocked MITM request failed: %v", err)
	}
	if !strings.Contains(resp, "403") || !strings.Contains(resp, "Blocked by NoAd") {
		t.Fatalf("URL rule did not block: %q", resp)
	}
	snap := stats.Snapshot()
	if snap.Today.HTTPSInspected < 2 || snap.Today.HTTPSBlocked < 1 {
		t.Fatalf("bad HTTPS stats %+v", snap.Today)
	}

	// Blocked SNI must fail before a certificate is presented.
	conn, err := tls.Dial("tcp", "127.0.0.1:19443", &tls.Config{ServerName: "ads.test.example", InsecureSkipVerify: true})
	if err == nil {
		_ = conn.Close()
		t.Fatal("blocked SNI unexpectedly completed TLS handshake")
	}
}

func TestMITMSelectionAndAutoBypass(t *testing.T) {
	dir := t.TempDir()
	if _, err := ensureCA(dir); err != nil {
		t.Fatal(err)
	}
	ca, err := loadCertAuthority(dir)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := ParseURLRulesData([]byte("normal.test.example/ads/*\n"))
	if err != nil {
		t.Fatal(err)
	}
	hs := NewHostSet(nil, nil)
	eng, _, upstream, plainUpstream := newEngineTest(t, "mitm", hs, &URLRuleSet{Rules: rules}, ca)
	defer upstream.Close()
	defer plainUpstream.Close()
	defer eng.Close()
	upstreamCert := upstream.Certificate().Raw

	dial := func(serverName string, nextProtos []string, verify func(tls.ConnectionState) error) (*tls.Conn, error) {
		d := &net.Dialer{Timeout: 5 * time.Second}
		return tls.DialWithDialer(d, "tcp", "127.0.0.1:19443", &tls.Config{
			ServerName:         serverName,
			InsecureSkipVerify: true,
			NextProtos:         nextProtos,
			VerifyConnection:   verify,
		})
	}
	sameCert := func(conn *tls.Conn) bool {
		st := conn.ConnectionState()
		return len(st.PeerCertificates) > 0 && bytes.Equal(st.PeerCertificates[0].Raw, upstreamCert)
	}

	// Full MITM: a host outside URL rules is also decrypted.
	conn, err := dial("unlisted.test.example", []string{"http/1.1"}, nil)
	if err != nil {
		t.Fatalf("unlisted host dial: %v", err)
	}
	if sameCert(conn) {
		_ = conn.Close()
		t.Fatal("host outside URL rules was passed through instead of decrypted")
	}
	_ = conn.Close()

	// HTTP/2-only clients must be decrypted and negotiate h2.
	conn, err = dial("normal.test.example", []string{"h2"}, nil)
	if err != nil {
		t.Fatalf("h2-only dial: %v", err)
	}
	if sameCert(conn) {
		_ = conn.Close()
		t.Fatal("HTTP/2-only client was passed through instead of decrypted")
	}
	if proto := conn.ConnectionState().NegotiatedProtocol; proto != "h2" {
		_ = conn.Close()
		t.Fatalf("negotiated ALPN=%q want h2", proto)
	}
	_ = conn.Close()

	// Clients without ALPN fall back to HTTP/1.1 and are still decrypted.
	conn, err = dial("normal.test.example", nil, nil)
	if err != nil {
		t.Fatalf("no-ALPN dial: %v", err)
	}
	if sameCert(conn) {
		_ = conn.Close()
		t.Fatal("no-ALPN client was passed through instead of decrypted")
	}
	_ = conn.Close()

	// A well-behaved HTTP/1.1 client to a URL-rule host is still decrypted.
	conn, err = dial("normal.test.example", []string{"http/1.1"}, nil)
	if err != nil {
		t.Fatalf("MITM dial: %v", err)
	}
	if sameCert(conn) {
		conn.Close()
		t.Fatal("URL-rule host was not decrypted")
	}
	_ = conn.Close()

	// A client that rejects the generated certificate (for example due to
	// pinning) should trigger a temporary raw-tunnel fallback for that host.
	rejected := false
	verify := func(st tls.ConnectionState) error {
		if len(st.PeerCertificates) > 0 && st.PeerCertificates[0].Issuer.CommonName == "NoAd Intermediate CA" {
			rejected = true
			return fmt.Errorf("simulated certificate pinning rejection")
		}
		return nil
	}
	if conn, err := dial("normal.test.example", []string{"http/1.1"}, verify); err == nil {
		_ = conn.Close()
		t.Fatal("first client-pinned connection unexpectedly succeeded")
	}
	if !rejected {
		t.Fatal("client did not receive a NoAd-signed certificate")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !eng.mitmAutoBypassed("normal.test.example") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !eng.mitmAutoBypassed("normal.test.example") {
		t.Fatal("host was not scheduled for automatic bypass")
	}
	conn, err = dial("normal.test.example", []string{"http/1.1"}, verify)
	if err != nil {
		t.Fatalf("dial after automatic bypass: %v", err)
	}
	if !sameCert(conn) {
		_ = conn.Close()
		t.Fatal("automatic bypass did not pass through the real certificate")
	}
	_ = conn.Close()
}

func TestHTTPSMITMHTTP2(t *testing.T) {
	dir := t.TempDir()
	if _, err := ensureCA(dir); err != nil {
		t.Fatal(err)
	}
	ca, err := loadCertAuthority(dir)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := ParseURLRulesData([]byte("normal.test.example/ads/*\n"))
	if err != nil {
		t.Fatal(err)
	}
	eng, stats, upstream, plainUpstream := newEngineTest(t, "mitm", NewHostSet(nil, nil), &URLRuleSet{Rules: rules}, ca)
	defer upstream.Close()
	defer plainUpstream.Close()
	defer eng.Close()
	pool := loadTestCA(t, dir)

	newClient := func(host string) (*http.Client, *http.Transport) {
		tr := &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", "127.0.0.1:19443")
			},
			TLSClientConfig: &tls.Config{
				ServerName: host,
				RootCAs:    pool,
				NextProtos: []string{"h2"},
			},
			ForceAttemptHTTP2: true,
		}
		return &http.Client{Transport: tr, Timeout: 15 * time.Second}, tr
	}
	doGet := func(host, path string) (int, string, string) {
		client, tr := newClient(host)
		defer tr.CloseIdleConnections()
		resp, err := client.Get("https://" + host + path)
		if err != nil {
			t.Fatalf("%s%s: %v", host, path, err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Proto, string(body)
	}

	for _, host := range []string{"normal.test.example", "unlisted.test.example"} {
		status, proto, body := doGet(host, "/ok")
		if status != http.StatusOK {
			t.Fatalf("%s HTTP/2 status=%d", host, status)
		}
		if proto != "HTTP/2.0" {
			t.Fatalf("%s proto=%q want HTTP/2.0", host, proto)
		}
		want := "upstream-ok:/ok:" + host
		if body != want {
			t.Fatalf("%s body=%q want %q", host, body, want)
		}
	}

	status, proto, body := doGet("normal.test.example", "/ads/banner.js")
	if status != http.StatusForbidden || proto != "HTTP/2.0" || !strings.Contains(body, "Blocked by NoAd") {
		t.Fatalf("HTTP/2 URL block: status=%d proto=%q body=%q", status, proto, body)
	}

	snap := stats.Snapshot()
	if snap.Today.HTTPSInspected < 2 || snap.Today.HTTPSBlocked < 1 {
		t.Fatalf("bad HTTP/2 HTTPS stats: %+v", snap.Today)
	}
}

func TestHTTPSSNIPassthroughAndPlainHTTP(t *testing.T) {
	hs := NewHostSet(nil, nil)
	rules, _ := ParseURLRulesData([]byte("normal.test.example/ads/*\nplain.test.example/ads/*\n"))
	eng, _, upstream, plainUpstream := newEngineTest(t, "sni", hs, &URLRuleSet{Rules: rules}, nil)
	defer upstream.Close()
	defer plainUpstream.Close()
	defer eng.Close()

	// SNI-only mode must pass raw TLS to the real server without requiring the
	// NoAd CA.
	d := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := tls.DialWithDialer(d, "tcp", "127.0.0.1:19443", &tls.Config{
		ServerName: "normal.test.example", InsecureSkipVerify: true,
	})
	if err != nil {
		t.Fatalf("SNI passthrough failed: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	_, _ = fmt.Fprintf(conn, "GET /ok HTTP/1.1\r\nHost: normal.test.example\r\nConnection: close\r\n\r\n")
	resp, err := io.ReadAll(conn)
	_ = conn.Close()
	if err != nil {
		t.Fatalf("read SNI passthrough: %v", err)
	}
	if !strings.Contains(string(resp), "upstream-ok:/ok:normal.test.example") {
		t.Fatalf("unexpected SNI passthrough response: %q", string(resp))
	}

	// Plain HTTP is URL-filtered in the same engine.
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:19080/ok", nil)
	req.Host = "plain.test.example"
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 8 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("plain HTTP request failed: %v", err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "upstream-ok:/ok:plain.test.example") {
		t.Fatalf("unexpected plain HTTP response: %d %q", res.StatusCode, body)
	}
	req2, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:19080/ads/x", nil)
	req2.Host = "plain.test.example"
	res2, err := client.Do(req2)
	if err != nil {
		t.Fatalf("plain HTTP blocked request failed: %v", err)
	}
	_, _ = io.ReadAll(res2.Body)
	res2.Body.Close()
	if res2.StatusCode != 403 {
		t.Fatalf("plain URL rule status=%d want 403", res2.StatusCode)
	}
}

// Network integration test. Run with NOAD_NET_TEST=1 go test -run TestFetchHostsNetwork.
// It uses an explicitly small source so it is quick and reliable; the default
// production sources are checked by the live module, not by unit tests.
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

func TestHTTPSMitmModeRemoved(t *testing.T) {
	c := defaultConfig()
	if err := c.Apply("https_mode", "mitm"); err == nil {
		t.Fatal("https_mode=mitm should be rejected")
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("default config should remain valid: %v", err)
	}
	dir := t.TempDir()
	mustWrite(t, configPath(dir), "https_mode=mitm\n")
	if got := LoadConfig(dir).HTTPSMode; got != "sni" {
		t.Fatalf("legacy mitm config normalized to %q, want sni", got)
	}
}
