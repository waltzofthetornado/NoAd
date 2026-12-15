package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailLogFile(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "log")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	body := "line1\nline2\nline3\nline4\n"
	if err := os.WriteFile(filepath.Join(logDir, "hosts.log"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	tail, err := tailLogFile(dir, "hosts.log", 2)
	if err != nil {
		t.Fatal(err)
	}
	if tail.Content != "line3\nline4" || tail.Lines != 2 || !tail.Truncated {
		t.Fatalf("unexpected tail: %+v", tail)
	}
	missing, err := tailLogFile(dir, "daemon.log", 10)
	if err != nil {
		t.Fatal(err)
	}
	if !missing.OK || !missing.Missing || missing.Content != "" {
		t.Fatalf("unexpected missing result: %+v", missing)
	}
	for _, bad := range []string{"../hosts.log", "sub/hosts.log", "hosts.txt", "", "."} {
		if _, err := tailLogFile(dir, bad, 10); err == nil {
			t.Errorf("expected invalid log name %q to be rejected", bad)
		}
	}
}

func TestLogListAndTailLargeFile(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "log")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	// More than maxLogReadBytes so the tail must seek into the file.
	line := strings.Repeat("x", 80) + "\n"
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		b.WriteString(line)
	}
	if err := os.WriteFile(filepath.Join(logDir, "daemon.log"), []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := listLogFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "daemon.log" {
		t.Fatalf("unexpected log list: %+v", files)
	}
	tail, err := tailLogFile(dir, "daemon.log", 300)
	if err != nil {
		t.Fatal(err)
	}
	if !tail.Truncated || tail.Lines != 300 || !tail.OK {
		t.Fatalf("unexpected large tail: lines=%d truncated=%v ok=%v", tail.Lines, tail.Truncated, tail.OK)
	}
}

func TestTailLogRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "log")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(logDir, "daemon.log")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := tailLogFile(dir, "daemon.log", 10); err == nil {
		t.Fatal("symlink log file must be rejected")
	}
}
