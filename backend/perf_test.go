package main

import (
	"os"
	"testing"
)

func BenchmarkBuildBundledRules(b *testing.B) {
	data, err := os.ReadFile("../module/config/hosts.base")
	if err != nil {
		b.Fatal(err)
	}
	hosts := &HostSet{Block: makeDomainSet(ParseHostsData(data))}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := buildDNSEngine(hosts); err != nil {
			b.Fatal(err)
		}
	}
}
func BenchmarkHotRule(b *testing.B) {
	engine, err := buildDNSEngine(&HostSet{Block: makeDomainSet([]string{"ads.example.test"})})
	if err != nil {
		b.Fatal(err)
	}
	s := &DNSServer{engine: engine}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if s.matchRule("cdn.ads.example.test", 1).verdict != dnsRuleBlock {
			b.Fatal("rule missed")
		}
	}
}
func TestRuleCacheIsolation(t *testing.T) {
	blocked := DomainSet{"ads.test": {}}
	a, err := buildDNSEngine(&HostSet{Block: blocked})
	if err != nil {
		t.Fatal(err)
	}
	b, err := buildDNSEngine(&HostSet{Block: blocked, Allow: DomainSet{"ok.ads.test": {}}})
	if err != nil {
		t.Fatal(err)
	}
	old, fresh := &DNSServer{engine: a}, &DNSServer{engine: b}
	for i := 0; i < 2; i++ {
		if old.matchRule("ok.ads.test", 1).verdict != dnsRuleBlock || fresh.matchRule("ok.ads.test", 1).verdict != dnsRuleAllow {
			t.Fatal("stale verdict across reload")
		}
	}
	for i := 0; i < 8; i++ {
		t.Run("parallel", func(t *testing.T) {
			t.Parallel()
			for j := 0; j < 2048; j++ {
				host := []string{"ads.test", "ok.ads.test", "none.test"}[j%3]
				typ := uint16(j + 1)
				if fresh.matchRule(host, typ) != matchDNSEngine(b, host, typ) {
					t.Fatal("collision changed verdict")
				}
			}
		})
	}
}
func TestRuleText(t *testing.T) {
	d := DomainSet{dnsSelfTestName: {}, "ads.test": {}}
	if ruleText(d, "@@||") != "@@||ads.test^\n" || ruleText(d, "||") != "||ads.test^\n" {
		t.Fatal("wrong rule text")
	}
}
