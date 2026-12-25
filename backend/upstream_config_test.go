package main

import (
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestNormalizeUpstreamsCanonicalDeduplicateAndValidate(t *testing.T) {
	got, err := normalizeUpstreams([]string{
		" 223.5.5.5 ", "223.5.5.5:53", "2001:0db8:0:0::1", "[2001:db8::1]:53",
		"1.1.1.1:5353", "::ffff:192.0.2.7", "192.0.2.7:53", "[::FFFF:192.0.2.8]:5353",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"223.5.5.5", "[2001:db8::1]:53", "1.1.1.1:5353", "192.0.2.7", "192.0.2.8:5353",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalizeUpstreams = %#v, want %#v", got, want)
	}

	parsed, err := parseUpstreams(" 223.5.5.5  119.29.29.29 ")
	if err != nil || !reflect.DeepEqual(parsed, []string{"223.5.5.5", "119.29.29.29"}) {
		t.Fatalf("parseUpstreams = %#v, %v", parsed, err)
	}
	// Deduplication happens after canonicalization and preserves first-seen order.
	parsed, err = parseUpstreams("8.8.8.8 1.1.1.1 [2606:4700:4700::1111]:53")
	if err != nil || len(parsed) != 3 || parsed[2] != "[2606:4700:4700::1111]:53" {
		t.Fatalf("IPv6 parse = %#v, %v", parsed, err)
	}

	badSingle := []string{
		"", "   ", "dns.google", "dns.google:53", "https://1.1.1.1/dns-query",
		"udp://1.1.1.1:53", "tls://1.1.1.1:853", "1.1.1.1/path", "1.1.1.1#x",
		"1.1.1.1:", "1.1.1.1:0", "1.1.1.1:65536", "1.1.1.1:+53", "1.1.1.1:53x",
		"[1.1.1.1]", "[1.1.1.1]:53", "[2001:db8::1", "[2001:db8::1]:", "[2001:db8::1]x",
		"fe80::1%eth0", "[fe80::1%wlan0]:53", "2001:db8::1:65536", "user@1.1.1.1",
	}
	for _, raw := range badSingle {
		if got, err := normalizeUpstream(raw); err == nil {
			t.Errorf("normalizeUpstream(%q) = %q, want rejection", raw, got)
		}
	}
	if _, err := parseUpstreams(""); err == nil || !strings.Contains(err.Error(), "cannot be empty") {
		t.Fatalf("empty list error = %v", err)
	}
	nine := []string{"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4", "9.9.9.9", "149.112.112.112", "101.101.101.101", "208.67.222.222", "208.67.220.220"}
	if _, err := normalizeUpstreams(nine); err == nil || !strings.Contains(err.Error(), "max 8") {
		t.Fatalf("nine endpoints error = %v", err)
	}
}

func TestConfigValidateAndSaveCanonicalizeUpstreams(t *testing.T) {
	cfg := defaultConfig()
	cfg.DNSUpstreams = []string{"8.8.8.8", " 8.8.8.8:53 ", "2001:4860:4860::8888"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	loaded := LoadConfig(dir)
	want := []string{"8.8.8.8", "[2001:4860:4860::8888]:53"}
	if !reflect.DeepEqual(loaded.DNSUpstreams, want) {
		t.Fatalf("saved upstreams = %#v, want %#v", loaded.DNSUpstreams, want)
	}

	cfg.DNSUpstreams = []string{"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4", "9.9.9.9", "149.112.112.112", "101.101.101.101", "208.67.222.222", "208.67.220.220"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate accepted more than 8 endpoints")
	}
	cfg.DNSUpstreams = []string{"1.1.1.1", "1.1.1.1", "1.1.1.1", "1.1.1.1", "1.1.1.1", "1.1.1.1", "1.1.1.1", "1.1.1.1", "1.1.1.1"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate accepted nine raw entries")
	}
	cfg.DNSUpstreams = []string{"dns.google"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate accepted a hostname")
	}
}

func startTestDNSServer(t *testing.T, answerZero bool) (string, func()) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{
		PacketConn: pc,
		Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
			resp := new(dns.Msg)
			resp.SetReply(r)
			if answerZero && len(r.Question) > 0 {
				resp.Answer = []dns.RR{&dns.A{
					Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
					A:   net.IPv4zero,
				}}
			}
			_ = w.WriteMsg(resp)
		}),
	}
	started := make(chan struct{})
	srv.NotifyStartedFunc = func() { close(started) }
	go func() { _ = srv.ActivateAndServe() }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		_ = pc.Close()
		t.Fatal("test DNS server did not start")
	}
	return pc.LocalAddr().String(), func() {
		_ = srv.Shutdown()
		_ = pc.Close()
	}
}

func TestUpstreamWatchdogTriesAllEndpoints(t *testing.T) {
	oldDisable := disableMarkForTests
	disableMarkForTests = true
	defer func() { disableMarkForTests = oldDisable }()

	good, stop := startTestDNSServer(t, false)
	defer stop()
	// Port 1 on loopback is closed. Two dead endpoints must not prevent the
	// third configured server from passing the marked-upstream probe.
	cfg := defaultConfig()
	cfg.DNSUpstreams = []string{"127.0.0.1:1", "127.0.0.1:1", good}
	start := time.Now()
	if err := testMarkedUpstream(cfg); err != nil {
		t.Fatalf("testMarkedUpstream with third working endpoint: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("probe took %v, want bounded short retry", elapsed)
	}
}

func TestLocalRedirectProbeIndependentOfConfiguredUpstreams(t *testing.T) {
	good, stop := startTestDNSServer(t, true)
	defer stop()
	oldTarget := localDNSRedirectTarget
	localDNSRedirectTarget = good
	defer func() { localDNSRedirectTarget = oldTarget }()

	cfg := defaultConfig()
	// The configured first upstream uses a custom port and is not listening.
	// The redirect probe must not derive its dial target from this list.
	cfg.DNSUpstreams = []string{"127.0.0.1:1"}
	if err := testLocalDNSRedirect(cfg); err != nil {
		t.Fatalf("testLocalDNSRedirect = %v", err)
	}
}
