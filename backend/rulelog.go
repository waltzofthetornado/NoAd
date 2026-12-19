package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	ruleLogFileName = "rule-matches.log"
	maxRuleLogBytes = 2 * 1024 * 1024
)

// RuleMatchLogger appends DNS rule hit/miss decisions to a dedicated runtime
// log. It is written by the AdBlock Pro DNS core hook, so all access is
// serialized and logging failures never affect traffic handling.
type RuleMatchLogger struct {
	mu   sync.Mutex
	path string
	file *os.File
	size int64
}

func newRuleMatchLogger(dataDir string) (*RuleMatchLogger, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("empty data dir")
	}
	logDir := filepath.Join(dataDir, "log")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, err
	}
	l := &RuleMatchLogger{path: filepath.Join(logDir, ruleLogFileName)}
	if err := l.openLocked(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *RuleMatchLogger) openLocked() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	l.file = f
	if st, err := f.Stat(); err == nil {
		l.size = st.Size()
	} else {
		l.size = 0
	}
	return nil
}

func (l *RuleMatchLogger) logf(format string, args ...any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return
	}
	line := fmt.Sprintf("%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	if l.size+int64(len(line)) > maxRuleLogBytes {
		l.rotateLocked()
	}
	if l.file == nil {
		return
	}
	if _, err := l.file.WriteString(line); err != nil {
		_ = l.file.Close()
		l.file = nil
		return
	}
	l.size += int64(len(line))
}

func (l *RuleMatchLogger) rotateLocked() {
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	old := l.path + ".old"
	_ = os.Remove(old)
	_ = os.Rename(l.path, old)
	_ = l.openLocked()
}

func (l *RuleMatchLogger) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Sync()
		_ = l.file.Close()
		l.file = nil
	}
}
