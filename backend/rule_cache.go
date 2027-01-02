package main

import (
	"hash/maphash"
	"sync"
)

// A server owns one immutable ruleset. Replacing the server invalidates all
// verdicts, including misses. No addresses or TTLs are stored here.
const verdictSlots = 1024

var verdictSeed = maphash.MakeSeed()

type verdictSlot struct {
	mu     sync.Mutex
	host   string
	qtype  uint16
	result dnsRuleMatch
}

// host has already been normalized by handleDNS. A collision only evicts a
// previous result; compare both key fields before returning any decision.
func (s *DNSServer) matchRule(host string, qtype uint16) dnsRuleMatch {
	if s.engine == nil || host == "" {
		return dnsRuleMatch{}
	}
	if len(host) > 253 {
		s.stats.cacheEvent(true, true)
		return matchDNSEngine(s.engine, host, qtype)
	}
	slot := &s.verdicts[(maphash.String(verdictSeed, host)^uint64(qtype))%verdictSlots]
	slot.mu.Lock()
	if slot.host == host && slot.qtype == qtype {
		m := slot.result
		slot.mu.Unlock()
		return m
	}
	slot.mu.Unlock()
	s.stats.cacheEvent(true, false)
	m := matchDNSEngine(s.engine, host, qtype)
	slot.mu.Lock()
	slot.host, slot.qtype, slot.result = host, qtype, m
	slot.mu.Unlock()
	return m
}
