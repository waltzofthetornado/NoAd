package main

import (
	"strings"
	"testing"
	"time"
)

func TestDashboardMetrics(t *testing.T) {
	d := t.TempDir()
	s := NewStats(d)
	s.DNS(true)
	s.DNS(false)
	s.cacheEvent(true, true)
	s.cacheEvent(false, false)
	if err := s.SaveIfDirty(); err != nil {
		t.Fatal(err)
	}
	m := loadStatsSnapshot(d).Metrics
	var n int64
	for _, h := range m.Hour {
		n += h.DNSQueries
	}
	if n != 2 || m.RuleHits != 1 || m.ResponseHits != 0 || m.ResponseChecks != 1 || m.Since > time.Now().Unix() {
		t.Fatal(m)
	}
	s.data.Date = "2000-01-01"
	if s.Snapshot().Metrics != (Metrics{}) {
		t.Fatal("rollover")
	}
}
func TestLocalRuleTrace(t *testing.T) {
	d := t.TempDir()
	mustWrite(t, dataFile(d, "hosts"), "0.0.0.0 ads.example.org\n")
	mustWrite(t, dataFile(d, "hosts.base"), "0.0.0.0 ads.example.org\n")
	mustWrite(t, dataFile(d, "allowlist.txt"), "ok.ads.example.org\n")
	for _, x := range []struct{ q, w string }{{"ok.ads.example.org", "判定：放行"}, {"x.ads.example.org", "判定：拦截"}, {"example.org", "未命中"}} {
		r, e := traceLocal(d, x.q)
		if e != nil || !strings.Contains(r, x.w) {
			t.Fatal(e, r)
		}
	}
}
