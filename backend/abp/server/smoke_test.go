package server

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"noad/abp/rules"
	"noad/abp/upstream"
)

func TestSmokeBlockAndForward(t *testing.T) {
	upConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	mux := dns.NewServeMux()
	mux.HandleFunc(".", func(w dns.ResponseWriter, req *dns.Msg) {
		resp := new(dns.Msg)
		resp.SetReply(req)
		if len(req.Question) == 1 && (req.Question[0].Name == "normal.example.test." || req.Question[0].Name == "ok.ads.example.test.") {
			rr, _ := dns.NewRR(req.Question[0].Name + " 30 IN A 1.2.3.4")
			resp.Answer = []dns.RR{rr}
		}
		_ = w.WriteMsg(resp)
	})
	upSrv := &dns.Server{PacketConn: upConn, Handler: mux}
	go func() { _ = upSrv.ActivateAndServe() }()
	defer upSrv.Shutdown()

	eng := rules.New()
	eng.AddRule("test", false, "||ads.example.test^")
	eng.AddRule("test", false, "@@||ok.ads.example.test^")
	eng.AddRule("test", false, "||noad-selftest.invalid^")
	up, err := upstream.New(upstream.Config{
		Servers:    []string{upConn.LocalAddr().String()},
		Mode:       upstream.ModeLoadBalance,
		Timeout:    2 * time.Second,
		SocketMark: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(Config{
		ListenUDP: "127.0.0.1:0",
		BlockMode: BlockModeIP,
		Timeout:   2 * time.Second,
		Upstream:  up,
		Engine:    eng,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown(context.Background())

	questions := []struct {
		name string
		ip   string
	}{
		{"noad-selftest.invalid.", "0.0.0.0"},
		{"x.ads.example.test.", "0.0.0.0"},
		{"ok.ads.example.test.", "1.2.3.4"},
		{"normal.example.test.", "1.2.3.4"},
	}
	c := &dns.Client{Timeout: 3 * time.Second}
	for _, tc := range questions {
		m := new(dns.Msg)
		m.SetQuestion(tc.name, dns.TypeA)
		r, _, err := c.Exchange(m, srv.UDPAddr().String())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var got []string
		for _, a := range r.Answer {
			if rr, ok := a.(*dns.A); ok {
				got = append(got, rr.A.String())
			}
		}
		if len(got) == 0 || got[0] != tc.ip {
			t.Fatalf("%s answers=%v want %s (rcode=%d)", tc.name, got, tc.ip, r.Rcode)
		}
		if strings.HasPrefix(tc.name, "x.ads") && r.Rcode != dns.RcodeSuccess {
			t.Fatalf("blocked query rcode=%d", r.Rcode)
		}
	}
}
