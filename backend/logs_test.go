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

func TestBundleLogFilesOrdersAndFilters(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "log")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"daemon.log":       "d1\nd2\nd3\n",
		"hosts.log":        "h1\nh2\n",
		"mount.log":        "m1\n",
		"apk-install.log":  "apk1\n",
		"init.log":         "i1\n",
		"ca-init.log":      "ca1\n",
		"hosts-build.log":  "hb1\n",
		"install.log":      "inst1\n",
		"clean.log":        "clean\n",
		"rule-matches.log": "rule\n",
		"daemon.log.old":   "old\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(logDir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}

	tails, err := bundleLogFiles(dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"daemon.log", "hosts.log", "mount.log", "apk-install.log",
		"init.log", "ca-init.log", "hosts-build.log", "install.log",
	}
	if len(tails) != len(want) {
		t.Fatalf("unexpected bundle length %d: %+v", len(tails), tails)
	}
	for i, name := range want {
		if tails[i].File != name {
			t.Fatalf("bundle[%d] = %q, want %q", i, tails[i].File, name)
		}
	}
	if tails[0].Content != "d2\nd3" || tails[0].Lines != 2 || !tails[0].Truncated {
		t.Fatalf("unexpected daemon tail: %+v", tails[0])
	}
}
