package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDaemonLockIsExclusive(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "run", "daemon.lock")
	first, err := acquireDaemonLock(lockPath)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	second, err := acquireDaemonLock(lockPath)
	if second != nil {
		second.Close()
		t.Fatal("second lock unexpectedly succeeded")
	}
	if !errors.Is(err, errBusy) {
		t.Fatalf("second lock error = %v, want errBusy", err)
	}
	first.Close()
	third, err := acquireDaemonLock(lockPath)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	third.Close()
}

func TestRemoveDaemonPIDIfOwn(t *testing.T) {
	dataDir := t.TempDir()
	runDir := filepath.Join(dataDir, "run")
	if err := os.MkdirAll(runDir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(runDir, "daemon.pid")
	if err := os.WriteFile(path, []byte("123\n"), 0644); err != nil {
		t.Fatal(err)
	}
	removeDaemonPIDIfOwn(dataDir, 456)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("removed another process's PID file: %v", err)
	}
	removeDaemonPIDIfOwn(dataDir, 123)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("own PID file still exists: %v", err)
	}
}
