package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultLogTailLines   = 300
	defaultBundleLogLines = 400
	maxLogTailLines       = 2000
	maxLogReadBytes       = 256 * 1024
)

var bundleLogOrder = []string{
	"daemon.log",
	"hosts.log",
	"mount.log",
	"apk-install.log",
	"init.log",
	"ca-init.log",
	"hosts-build.log",
}

// LogFileInfo is one entry returned by `noad logs list`.
type LogFileInfo struct {
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	ModifiedUnix int64  `json:"modified_unix"`
}

// LogTail is the response of `noad logs tail`.
type LogTail struct {
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
	File         string `json:"file"`
	Lines        int    `json:"lines"`
	Content      string `json:"content"`
	Size         int64  `json:"size"`
	ModifiedUnix int64  `json:"modified_unix"`
	Truncated    bool   `json:"truncated,omitempty"`
	Missing      bool   `json:"missing,omitempty"`
}

func validLogName(name string) bool {
	if name == "" || name == "." || name == ".." || name != filepath.Base(name) {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return false
	}
	return strings.HasSuffix(name, ".log") || strings.HasSuffix(name, ".log.old")
}

func listLogFiles(dataDir string) ([]LogFileInfo, error) {
	logDir := filepath.Join(dataDir, "log")
	entries, err := os.ReadDir(logDir)
	if os.IsNotExist(err) {
		return []LogFileInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	files := make([]LogFileInfo, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !validLogName(name) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, LogFileInfo{
			Name:         name,
			Size:         info.Size(),
			ModifiedUnix: info.ModTime().Unix(),
		})
	}
	return files, nil
}

// tailLogFile reads at most the last 256 KiB, drops a partial first line when
// seeking into the middle, and returns the last maxLines lines. Symlinks and
// directories are rejected so the control API cannot be used to read files
// outside the log directory.
func tailLogFile(dataDir, name string, maxLines int) (LogTail, error) {
	out := LogTail{File: name}
	if !validLogName(name) {
		return out, fmt.Errorf("无效的日志文件名")
	}
	if maxLines <= 0 {
		maxLines = defaultLogTailLines
	}
	if maxLines > maxLogTailLines {
		maxLines = maxLogTailLines
	}
	full := filepath.Join(dataDir, "log", name)
	info, err := os.Lstat(full)
	if os.IsNotExist(err) {
		out.OK = true
		out.Missing = true
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return out, fmt.Errorf("不是普通日志文件")
	}
	f, err := os.Open(full)
	if err != nil {
		return out, err
	}
	defer f.Close()

	start := int64(0)
	if info.Size() > maxLogReadBytes {
		start = info.Size() - maxLogReadBytes
		out.Truncated = true
	}
	if start > 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return out, err
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, maxLogReadBytes))
	if err != nil {
		return out, err
	}
	if start > 0 {
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		} else {
			b = nil
			out.Truncated = true
		}
	}

	text := strings.TrimRight(string(b), "\r\n")
	lines := make([]string, 0, maxLines)
	if text != "" {
		for _, line := range strings.Split(text, "\n") {
			lines = append(lines, strings.TrimSuffix(line, "\r"))
		}
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
		out.Truncated = true
	}
	out.OK = true
	out.Lines = len(lines)
	out.Content = strings.Join(lines, "\n")
	out.Size = info.Size()
	out.ModifiedUnix = info.ModTime().Unix()
	return out, nil
}

// bundleLogFiles returns the logs shown in the app's aggregated application
// log: all module logs except the standalone rule-match and cleanup logs.
func bundleLogFiles(dataDir string, maxLines int) ([]LogTail, error) {
	files, err := listLogFiles(dataDir)
	if err != nil {
		return nil, err
	}
	present := make(map[string]bool, len(files))
	for _, info := range files {
		name := info.Name
		if !strings.HasSuffix(name, ".log") || name == ruleLogFileName || name == "clean.log" {
			continue
		}
		present[name] = true
	}
	ordered := make([]string, 0, len(present))
	seen := make(map[string]bool, len(present))
	for _, name := range bundleLogOrder {
		if present[name] {
			ordered = append(ordered, name)
			seen[name] = true
		}
	}
	for _, info := range files {
		name := info.Name
		if present[name] && !seen[name] {
			ordered = append(ordered, name)
			seen[name] = true
		}
	}
	out := make([]LogTail, 0, len(ordered))
	for _, name := range ordered {
		tail, err := tailLogFile(dataDir, name, maxLines)
		if err != nil {
			out = append(out, LogTail{File: name, Error: err.Error()})
			continue
		}
		if tail.Missing || tail.Lines == 0 {
			continue
		}
		out = append(out, tail)
	}
	return out, nil
}

func cmdLogs(args []string) int {
	if len(args) == 0 {
		printJSON(map[string]any{"ok": false, "error": "usage: logs list | logs tail --file NAME [--lines N] | logs bundle [--lines N]"})
		return 1
	}
	dd := envDataDir()
	switch args[0] {
	case "list":
		files, err := listLogFiles(dd)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{"ok": true, "files": files})
		return 0
	case "tail":
		fs := flag.NewFlagSet("logs tail", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		file := fs.String("file", "", "log file name in the log directory")
		lines := fs.Int("lines", defaultLogTailLines, "number of trailing lines to return")
		if err := fs.Parse(args[1:]); err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		if *file == "" {
			printJSON(map[string]any{"ok": false, "error": "logs tail requires --file NAME"})
			return 1
		}
		tail, err := tailLogFile(dd, *file, *lines)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(tail)
		return 0
	case "bundle":
		fs := flag.NewFlagSet("logs bundle", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		lines := fs.Int("lines", defaultBundleLogLines, "maximum trailing lines per bundled log file")
		if err := fs.Parse(args[1:]); err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		files, err := bundleLogFiles(dd, *lines)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{"ok": true, "files": files})
		return 0
	default:
		printJSON(map[string]any{"ok": false, "error": "unknown logs action " + args[0]})
		return 1
	}
}
