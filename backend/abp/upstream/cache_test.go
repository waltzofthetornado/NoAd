package upstream

import (
	"github.com/miekg/dns"
	"sync"
	"testing"
)

func TestConcurrentSnapshotIsolation(t *testing.T) {
	c := NewCache(8, 0)
	m := new(dns.Msg)
	m.SetQuestion("example.org.", dns.TypeA)
	q := m.Question[0]
	rr, err := dns.NewRR("example.org. 600 IN A 192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	m.Answer = []dns.RR{rr}
	if !c.Put(q, m) {
		t.Fatal("put")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				if j%10 == 0 {
					c.Put(q, m)
				}
				r, ok := c.Get(q)
				if !ok || r.Answer[0].Header().Ttl == 0 {
					t.Error("snapshot corrupted")
					return
				}
				r.Answer[0].Header().Ttl = 0
			}
		}()
	}
	wg.Wait()
	c.BumpGeneration()
	if _, ok := c.Get(q); ok {
		t.Fatal("previous network replayed")
	}
}
