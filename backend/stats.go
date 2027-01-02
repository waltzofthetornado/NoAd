package main

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

type StatsCounts struct {
	DNSQueries int64 `json:"dns_queries"`
	DNSBlocked int64 `json:"dns_blocked"`
}

type Metrics struct {
	Hour           [24]StatsCounts `json:"hour"`
	RuleHits       int64           `json:"rule_hits"`
	RuleChecks     int64           `json:"rule_checks"`
	ResponseHits   int64           `json:"response_hits"`
	ResponseChecks int64           `json:"response_checks"`
	Since          int64           `json:"since"`
}

type StatsData struct {
	Metrics Metrics     `json:"metrics"`
	Date    string      `json:"date"`
	Today   StatsCounts `json:"today"`
	Total   StatsCounts `json:"total"`
}

type Stats struct {
	mu    sync.Mutex
	path  string
	data  StatsData
	dirty bool
}

func statsPath(dataDir string) string {
	return filepath.Join(dataDir, "state", "stats.json")
}

func todayString() string { return time.Now().Format("2006-01-02") }

func NewStats(dataDir string) *Stats {
	s := &Stats{path: statsPath(dataDir), data: StatsData{Date: todayString()}}
	if err := readJSONFile(s.path, &s.data); err == nil {
		if s.data.Date != todayString() {
			s.data.Date = todayString()
			s.data.Today = StatsCounts{}
			s.data.Metrics = Metrics{}
			s.dirty = true
		}
	} else {
		s.data.Date = todayString()
		s.dirty = true
	}
	return s
}

func (s *Stats) rolloverLocked() {
	today := todayString()
	if s.data.Date != today {
		s.data.Date = today
		s.data.Today = StatsCounts{}
		s.data.Metrics = Metrics{}
	}
}

func (s *Stats) add(fn func(today, total *StatsCounts)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rolloverLocked()
	fn(&s.data.Today, &s.data.Total)
	s.dirty = true
}

func (s *Stats) DNS(blocked bool) {
	s.add(func(today, total *StatsCounts) {
		m := &s.data.Metrics
		now := time.Now()
		if m.Since == 0 {
			m.Since = now.Unix()
		}
		h := &m.Hour[now.Hour()]
		h.DNSQueries++
		if blocked {
			h.DNSBlocked++
		}
		today.DNSQueries++
		total.DNSQueries++
		if blocked {
			today.DNSBlocked++
			total.DNSBlocked++
		}
	})
}

func (s *Stats) cacheEvent(rule, hit bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rolloverLocked()
	m := &s.data.Metrics
	if rule {
		m.RuleChecks++
		if hit {
			m.RuleHits++
		}
	} else {
		m.ResponseChecks++
		if hit {
			m.ResponseHits++
		}
	}
	s.dirty = true
}

func (s *Stats) Snapshot() StatsData {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rolloverLocked()
	return s.data
}

func (s *Stats) SaveIfDirty() error {
	s.mu.Lock()
	if !s.dirty {
		s.mu.Unlock()
		return nil
	}
	s.rolloverLocked()
	data := s.data
	s.dirty = false
	s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return err
	}
	if err := writeJSONAtomic(s.path, data, 0600); err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
		return err
	}
	return nil
}

func loadStatsSnapshot(dataDir string) StatsData {
	data := StatsData{Date: todayString()}
	if err := readJSONFile(statsPath(dataDir), &data); err != nil {
		return StatsData{Date: todayString()}
	}
	if data.Date != todayString() {
		data.Date = todayString()
		data.Today = StatsCounts{}
		data.Metrics = Metrics{}
	}
	return data
}
