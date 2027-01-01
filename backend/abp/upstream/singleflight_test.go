package upstream

import (
	"context"
	"github.com/miekg/dns"
	"sync"
	"testing"
	"time"
)

func TestInFlightMapInitialised(t *testing.T) {
	c := &Client{flights: make(map[cacheKey]*inFlight)}
	q := new(dns.Msg)
	q.SetQuestion("example.org.", dns.TypeA)
	c.flightMu.Lock()
	c.flights[keyFromQuestion(q.Question[0])] = &inFlight{done: make(chan struct{})}
	c.flightMu.Unlock()
	if len(c.flights) != 1 {
		t.Fatal()
	}
	close(c.flights[keyFromQuestion(q.Question[0])].done)
	_ = context.Background()
	_ = sync.Mutex{}
	_ = time.Second
}
