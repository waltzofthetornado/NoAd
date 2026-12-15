package main

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

type StatsCounts struct {
	DNSQueries       int64 `json:"dns_queries"`
	DNSBlocked       int64 `json:"dns_blocked"`
	HTTPSConnections int64 `json:"https_connections"`
	HTTPSBlocked     int64 `json:"https_blocked"`
	HTTPSInspected   int64 `json:"https_inspected"`
	HTTPRequests     int64 `json:"http_requests"`
	HTTPBlocked      int64 `json:"http_blocked"`
}

type StatsData struct {
	Date  string      `json:"date"`
	Today StatsCounts `json:"today"`
	Total StatsCounts `json:"total"`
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
		today.DNSQueries++
		total.DNSQueries++
		if blocked {
			today.DNSBlocked++
			total.DNSBlocked++
		}
	})
}

func (s *Stats) HTTPSConnection(blocked, inspected bool) {
	s.add(func(today, total *StatsCounts) {
		today.HTTPSConnections++
		total.HTTPSConnections++
		if blocked {
			today.HTTPSBlocked++
			total.HTTPSBlocked++
		}
		if inspected {
			today.HTTPSInspected++
			total.HTTPSInspected++
		}
	})
}

func (s *Stats) HTTPSBlockedOnly() {
	s.add(func(today, total *StatsCounts) {
		today.HTTPSBlocked++
		total.HTTPSBlocked++
	})
}

func (s *Stats) HTTPRequest(blocked bool) {
	s.add(func(today, total *StatsCounts) {
		today.HTTPRequests++
		total.HTTPRequests++
		if blocked {
			today.HTTPBlocked++
			total.HTTPBlocked++
		}
	})
}

func (s *Stats) HTTPBlockedOnly() {
	s.add(func(today, total *StatsCounts) {
		today.HTTPBlocked++
		total.HTTPBlocked++
	})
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
	}
	return data
}
