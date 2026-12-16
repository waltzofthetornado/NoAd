package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	appExcludeFileName      = "app-exclude.json"
	maxAppExcludePackages   = 512
	appExcludeUIDRefreshTTL = 2 * time.Second
)

type appExcludeStore struct {
	Packages []string `json:"packages"`
}

type appExcludeState struct {
	Packages  []string
	UIDs      []int
	Signature string
	Error     string
}

func appExcludePath(dataDir string) string {
	return dataFile(dataDir, appExcludeFileName)
}

func normalizeAppExcludePackages(pkgs []string) ([]string, error) {
	seen := make(map[string]struct{}, len(pkgs))
	out := make([]string, 0, len(pkgs))
	for _, raw := range pkgs {
		pkg := strings.TrimSpace(raw)
		if pkg == "" {
			continue
		}
		if len(pkg) > 255 || !vpnPackagePattern.MatchString(pkg) {
			return nil, fmt.Errorf("无效的应用包名：%s", pkg)
		}
		if _, ok := seen[pkg]; ok {
			continue
		}
		seen[pkg] = struct{}{}
		out = append(out, pkg)
		if len(out) > maxAppExcludePackages {
			return nil, fmt.Errorf("最多支持排除 %d 个应用", maxAppExcludePackages)
		}
	}
	sort.Strings(out)
	return out, nil
}

// LoadAppExcludePackages reads the persisted package-name list. A missing file
// means no applications are excluded.
func LoadAppExcludePackages(dataDir string) ([]string, error) {
	raw, err := os.ReadFile(appExcludePath(dataDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, nil
		}
		return nil, fmt.Errorf("读取 app-exclude.json 失败: %w", err)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("app-exclude.json 为空")
	}
	var store appExcludeStore
	if err := json.Unmarshal(trimmed, &store); err != nil {
		return nil, fmt.Errorf("app-exclude.json 格式错误: %w", err)
	}
	return normalizeAppExcludePackages(store.Packages)
}

func SaveAppExcludePackages(dataDir string, pkgs []string) ([]string, error) {
	normalized, err := normalizeAppExcludePackages(pkgs)
	if err != nil {
		return nil, err
	}
	if normalized == nil {
		normalized = []string{}
	}
	if err := writeJSONAtomic(appExcludePath(dataDir), appExcludeStore{Packages: normalized}, 0600); err != nil {
		return nil, fmt.Errorf("写入 app-exclude.json 失败: %w", err)
	}
	return normalized, nil
}

func decodeAppExcludePayload(raw []byte) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("排除应用 JSON 为空")
	}
	if trimmed[0] == '[' {
		var pkgs []string
		if err := json.Unmarshal(trimmed, &pkgs); err != nil {
			return nil, fmt.Errorf("排除应用 JSON 格式错误: %w", err)
		}
		return pkgs, nil
	}
	var store appExcludeStore
	if err := json.Unmarshal(trimmed, &store); err != nil {
		return nil, fmt.Errorf("排除应用 JSON 格式错误: %w", err)
	}
	return store.Packages, nil
}

func parsePackagesListUserID(dataDir string) int {
	for _, prefix := range []string{"/data/user/", "/data/user_de/"} {
		if !strings.HasPrefix(dataDir, prefix) {
			continue
		}
		rest := strings.TrimPrefix(dataDir, prefix)
		if i := strings.IndexByte(rest, '/'); i > 0 {
			if n, err := strconv.Atoi(rest[:i]); err == nil && n >= 0 {
				return n
			}
		}
		return -1
	}
	if strings.HasPrefix(dataDir, "/data/data/") {
		return 0
	}
	return -1
}

// parsePackagesListExcludedUIDs extracts all user-specific UIDs for the
// selected packages from /data/system/packages.list. The file format is:
// <package> <appId> <debugFlag> <dataDir>.
func parsePackagesListExcludedUIDs(out string, packages map[string]struct{}) []int {
	var uids []int
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if _, ok := packages[fields[0]]; !ok {
			continue
		}
		appID, err := strconv.Atoi(fields[1])
		if err != nil || appID <= 0 || appID >= 100000 {
			continue
		}
		userID := parsePackagesListUserID(fields[3])
		if userID < 0 || userID >= 1000 {
			continue
		}
		uids = append(uids, userID*100000+appID)
	}
	return uids
}

func runningExcludedUIDs(packages map[string]struct{}) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var uids []int
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid := entry.Name()
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		dir := filepath.Join("/proc", pid)
		cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err != nil || len(cmdline) == 0 {
			continue
		}
		name := string(cmdline)
		if i := strings.IndexByte(name, 0); i >= 0 {
			name = name[:i]
		}
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = name[:i]
		}
		if _, ok := packages[name]; !ok {
			continue
		}
		status, err := os.ReadFile(filepath.Join(dir, "status"))
		if err != nil {
			continue
		}
		uids = append(uids, parseProcStatusUIDs(string(status))...)
	}
	return uids
}

// uidsFromDataDirs resolves package UIDs from the ownership of each
// user's app data directory. This complements /data/system/packages.list and
// /proc scanning on Android versions where those sources are unavailable or
// restricted for the module process. On Android, /data/user/<user>/<pkg> is
// owned by the UID that owns the app's network sockets.
func uidsFromDataDirs(roots []string, packages []string) []int {
	return uidsFromDataDirsWithOwner(roots, packages, func(path string, info os.FileInfo) (int, error) {
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return 0, fmt.Errorf("no stat ownership for %s", path)
		}
		return int(st.Uid), nil
	})
}

// uidsFromDataDirsWithOwner is separated from uidsFromDataDirs so tests can
// simulate app directory ownership without requiring privileged chown calls.
func uidsFromDataDirsWithOwner(roots []string, packages []string,
	owner func(path string, info os.FileInfo) (int, error)) []int {
	var uids []int
	for _, root := range roots {
		users, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, user := range users {
			if !user.IsDir() {
				continue
			}
			uid, err := strconv.Atoi(user.Name())
			if err != nil || uid < 0 || uid >= 1000 {
				continue
			}
			for _, pkg := range packages {
				path := filepath.Join(root, user.Name(), pkg)
				info, err := os.Stat(path)
				if err != nil || !info.IsDir() {
					continue
				}
				appUID, err := owner(path, info)
				if err == nil && appUID > 0 {
					uids = append(uids, appUID)
				}
			}
		}
	}
	return uids
}

func resolveExcludedAppUIDs(packages []string) []int {
	if len(packages) == 0 {
		return nil
	}
	pkgSet := make(map[string]struct{}, len(packages))
	for _, pkg := range packages {
		pkgSet[pkg] = struct{}{}
	}
	var uids []int
	if data, err := os.ReadFile("/data/system/packages.list"); err == nil {
		uids = append(uids, parsePackagesListExcludedUIDs(string(data), pkgSet)...)
	}
	uids = append(uids, runningExcludedUIDs(pkgSet)...)
	uids = append(uids, uidsFromDataDirs([]string{"/data/user", "/data/user_de"}, packages)...)
	sort.Ints(uids)
	out := uids[:0]
	for _, uid := range uids {
		if uid <= 0 {
			continue
		}
		if len(out) == 0 || out[len(out)-1] != uid {
			out = append(out, uid)
		}
	}
	return out
}

type appExcludeDetector struct {
	mu           sync.Mutex
	fileSig      string
	packages     []string
	errorText    string
	uids         []int
	uidCheckedAt time.Time
}

func newAppExcludeDetector() *appExcludeDetector {
	return &appExcludeDetector{}
}

// Detect returns a cached package/UID view. The package file is rechecked on
// every call so a SIGHUP after saving takes effect immediately; the more
// expensive /proc and packages.list scan is refreshed on a short TTL so a
// newly launched excluded app is picked up quickly.
func (d *appExcludeDetector) Detect(dataDir string) appExcludeState {
	sig := fileSignature(appExcludePath(dataDir))
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if sig != d.fileSig {
		d.fileSig = sig
		packages, err := LoadAppExcludePackages(dataDir)
		if err != nil {
			d.packages = nil
			d.errorText = err.Error()
		} else {
			d.packages = packages
			d.errorText = ""
		}
		d.uids = nil
		d.uidCheckedAt = time.Time{}
	}
	if d.errorText == "" && (d.uidCheckedAt.IsZero() || now.Sub(d.uidCheckedAt) >= appExcludeUIDRefreshTTL) {
		d.uids = resolveExcludedAppUIDs(d.packages)
		d.uidCheckedAt = now
	}
	state := appExcludeState{
		Packages: append([]string(nil), d.packages...),
		UIDs:     append([]int(nil), d.uids...),
		Error:    d.errorText,
	}
	state.Signature = appExcludeSignature(state)
	return state
}

func appExcludeSignature(state appExcludeState) string {
	if state.Error != "" {
		return "error|" + state.Error
	}
	var b strings.Builder
	b.WriteString(strings.Join(state.Packages, ","))
	b.WriteByte('|')
	for i, uid := range state.UIDs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(uid))
	}
	return b.String()
}

func cmdAppExclude(args []string) int {
	if len(args) == 0 {
		printJSON(map[string]any{"ok": false, "error": "usage: app-exclude get | app-exclude set FILE"})
		return 1
	}
	dd := envDataDir()
	switch args[0] {
	case "get":
		packages, err := LoadAppExcludePackages(dd)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{"ok": true, "packages": packages})
		return 0
	case "set":
		if len(args) != 2 {
			printJSON(map[string]any{"ok": false, "error": "usage: app-exclude set FILE"})
			return 1
		}
		payload, err := readLimitedFile(args[1], 1<<20)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "读取排除应用文件失败: " + err.Error()})
			return 1
		}
		packages, err := decodeAppExcludePayload(payload)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		saved, err := SaveAppExcludePackages(dd, packages)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{"ok": true, "packages": saved})
		return 0
	default:
		printJSON(map[string]any{"ok": false, "error": "unknown app-exclude action " + args[0]})
		return 1
	}
}
