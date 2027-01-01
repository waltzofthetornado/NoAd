package main

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// CleanupState is stored at state/cleanup.json. The daemon uses LastCleanupUnix
// to enforce the 24 hour schedule across reboots.
type CleanupState struct {
	LastCleanupUnix   int64  `json:"last_cleanup_unix"`
	LastDurationMs    int64  `json:"last_duration_ms"`
	LastFreedBytes    int64  `json:"last_freed_bytes"`
	LastDeletedFiles  int64  `json:"last_deleted_files"`
	LastMatchedDirs   int64  `json:"last_matched_dirs"`
	LastPackages      int    `json:"last_packages"`
	TotalFreedBytes   int64  `json:"total_freed_bytes"`
	TotalDeletedFiles int64  `json:"total_deleted_files"`
	TotalRuns         int64  `json:"total_runs"`
	LastError         string `json:"last_error,omitempty"`
}

type CleanResult struct {
	OK              bool   `json:"ok"`
	DryRun          bool   `json:"dry_run"`
	StartedAtUnix   int64  `json:"started_at_unix"`
	FinishedAtUnix  int64  `json:"finished_at_unix"`
	DurationMs      int64  `json:"duration_ms"`
	FreedBytes      int64  `json:"freed_bytes"`
	DeletedFiles    int64  `json:"deleted_files"`
	MatchedDirs     int64  `json:"matched_dirs"`
	PackagesTouched int    `json:"packages_touched"`
	Errors          int    `json:"errors"`
	Error           string `json:"error,omitempty"`
	Human           string `json:"human,omitempty"`
}

const maxCacheScanDepth = 6

// Package-level roots are overridden by unit tests. Production always scans
// Android's real locations.
var (
	cleanupUserRoot   = "/data/user"
	cleanupUserDERoot = "/data/user_de"
	cleanupMediaRoot  = "/data/media"
)

var builtinSkipPackages = []string{
	"android",
	"com.noad.app",
	"com.noad.preview",
	"com.android.systemui",
	"com.android.phone",
	"com.android.settings",
	"com.android.bluetooth",
	"com.android.nfc",
	"com.android.keychain",
	"com.android.certinstaller",
	"com.android.packageinstaller",
	"com.android.permissioncontroller",
	"com.android.providers.*",
	"com.android.server.*",
	"com.android.networkstack*",
}

var adTokens = map[string]struct{}{
	"ad": {}, "ads": {}, "adv": {}, "advert": {}, "adverts": {},
	"advertise": {}, "advertising": {}, "advertisement": {}, "advertisements": {},
	"admob": {}, "adcache": {}, "adsdk": {}, "adserver": {}, "adservice": {},
	"adservices": {}, "admanager": {}, "adunit": {}, "adunits": {},
	"adbanner": {}, "adbanners": {}, "applovin": {}, "unityads": {},
	"vungle": {}, "chartboost": {}, "mopub": {}, "inmobi": {}, "adcolony": {},
	"ironsource": {}, "supersonic": {}, "tapjoy": {}, "mintegral": {},
	"fyber": {}, "startapp": {}, "pangle": {}, "ogury": {}, "buzzvil": {},
	"gdt": {}, "csj": {}, "ksad": {}, "kuaishou": {},
}

var adSubstrings = []string{
	"admob", "applovin", "unityads", "vungle", "chartboost", "mopub",
	"inmobi", "adcolony", "ironsource", "supersonic", "tapjoy", "mintegral",
	"fyber", "startapp", "pangle", "bytedance", "kuaishou", "ogury",
	"adcache", "adsdk", "adserver", "adservice", "admanager", "adunit",
	"adbanner", "advert", "audiencenetwork", "facebookads", "amazonads",
}

func isAdCacheName(name string) bool {
	lower := strings.ToLower(name)
	lower = strings.Trim(lower, "._- ")
	if lower == "" {
		return false
	}
	// Camel-case and separator-aware tokenization avoids matching unrelated
	// words such as "download", "shadow" or "header".
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			flush()
			continue
		}
		if c >= 'A' && c <= 'Z' && cur.Len() > 0 {
			prev := name[i-1]
			if prev >= 'a' && prev <= 'z' || prev >= '0' && prev <= '9' {
				flush()
			} else if i+1 < len(name) && name[i+1] >= 'a' && name[i+1] <= 'z' && prev >= 'A' && prev <= 'Z' {
				flush()
			}
		}
		if c >= 'a' && c <= 'z' {
			c = c - 'a' + 'A'
		}
		cur.WriteByte(c)
	}
	flush()
	for _, t := range tokens {
		if _, ok := adTokens[strings.ToLower(t)]; ok {
			return true
		}
	}
	flat := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(name))
	for _, sub := range adSubstrings {
		if strings.Contains(flat, sub) {
			return true
		}
	}
	return false
}

type skipMatcher struct {
	patterns []string
}

func loadSkipMatcher(dataDir string) skipMatcher {
	m := skipMatcher{patterns: append([]string(nil), builtinSkipPackages...)}
	f, err := os.Open(dataFile(dataDir, cleanupSkipFileName))
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		m.patterns = append(m.patterns, line)
	}
	return m
}

func (m skipMatcher) skip(pkg string) bool {
	for _, p := range m.patterns {
		if ok, _ := path.Match(p, pkg); ok {
			return true
		}
		if p == pkg {
			return true
		}
	}
	return false
}

func cleanupStatePath(dataDir string) string {
	return filepath.Join(dataDir, "state", "cleanup.json")
}

func loadCleanupState(dataDir string) CleanupState {
	var s CleanupState
	_ = readJSONFile(cleanupStatePath(dataDir), &s)
	return s
}

type cleanupCollector struct {
	root   string
	dryRun bool
	result CleanResult
}

func (c *cleanupCollector) scanCache(pkg, cacheDir string) {
	st, err := os.Lstat(cacheDir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return
	}
	freed, files, dirs, errs := c.scanDir(cacheDir, 0)
	if freed > 0 || files > 0 || dirs > 0 {
		c.result.PackagesTouched++
	}
	c.result.FreedBytes += freed
	c.result.DeletedFiles += files
	c.result.MatchedDirs += dirs
	c.result.Errors += errs
}

func (c *cleanupCollector) scanDir(dir string, depth int) (freed, files, matchedDirs int64, errs int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, 0, 1
	}
	for _, ent := range entries {
		name := ent.Name()
		full := filepath.Join(dir, name)
		info, err := ent.Info()
		if err != nil {
			errs++
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if isAdCacheName(name) {
			if info.IsDir() {
				if c.dryRun {
					b, f, _ := measureTree(full)
					freed += b
					files += f
					matchedDirs++
				} else {
					b, f, _, e := purgeDirContents(full)
					freed += b
					files += f
					matchedDirs++
					errs += e
				}
			} else if info.Mode().IsRegular() {
				if c.dryRun {
					freed += info.Size()
					files++
				} else if err := os.Remove(full); err != nil {
					errs++
				} else {
					freed += info.Size()
					files++
				}
			}
			continue
		}
		if info.IsDir() && depth < maxCacheScanDepth {
			b, f, d, e := c.scanDir(full, depth+1)
			freed += b
			files += f
			matchedDirs += d
			errs += e
		}
	}
	return
}

func measureTree(dir string) (bytes, files int64, dirs int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, 0
	}
	for _, ent := range entries {
		info, err := ent.Info()
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		full := filepath.Join(dir, ent.Name())
		if info.IsDir() {
			b, f, d := measureTree(full)
			bytes += b
			files += f
			dirs += d + 1
		} else if info.Mode().IsRegular() {
			bytes += info.Size()
			files++
		}
	}
	return
}

// purgeDirContents removes everything inside dir but leaves dir itself, with
// its ownership and permissions, intact. This keeps apps from failing on a
// missing cache directory while reclaiming its contents.
func purgeDirContents(dir string) (freed, files, dirs int64, errs int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, 0, 1
	}
	for _, ent := range entries {
		name := ent.Name()
		full := filepath.Join(dir, name)
		info, err := ent.Info()
		if err != nil {
			errs++
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(full); err != nil {
				errs++
			} else {
				files++
			}
			continue
		}
		if info.IsDir() {
			b, f, d, e := purgeDirContents(full)
			freed += b
			files += f
			dirs += d
			errs += e
			if err := os.Remove(full); err != nil {
				errs++
			} else {
				dirs++
			}
			continue
		}
		if err := os.Remove(full); err != nil {
			errs++
			continue
		}
		files++
		if info.Mode().IsRegular() {
			freed += info.Size()
		}
	}
	return
}

func scanUserApps(root, user string, dataDir string, skip skipMatcher, c *cleanupCollector) {
	userDir := filepath.Join(root, user)
	st, err := os.Stat(userDir)
	if err != nil || !st.IsDir() {
		return
	}
	pkgs, err := os.ReadDir(userDir)
	if err != nil {
		return
	}
	for _, pkgEnt := range pkgs {
		pkg := pkgEnt.Name()
		if skip.skip(pkg) {
			continue
		}
		pkgDir := filepath.Join(userDir, pkg)
		st, err := os.Stat(pkgDir)
		if err != nil || !st.IsDir() {
			continue
		}
		c.scanCache(pkg, filepath.Join(pkgDir, "cache"))
	}
}

func scanExternalApps(root, user string, skip skipMatcher, c *cleanupCollector) {
	androidData := filepath.Join(root, user, "Android", "data")
	pkgs, err := os.ReadDir(androidData)
	if err != nil {
		return
	}
	for _, pkgEnt := range pkgs {
		pkg := pkgEnt.Name()
		if skip.skip(pkg) {
			continue
		}
		c.scanCache(pkg, filepath.Join(androidData, pkg, "cache"))
	}
}

func numericUsers(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var users []string
	for _, ent := range entries {
		if !ent.IsDir() || !isAllDigits(ent.Name()) {
			continue
		}
		users = append(users, ent.Name())
	}
	return users
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// RunCleanup scans known cache locations and removes only entries whose names
// look like advertising SDK caches. It never recurses outside a package's
// cache directory and never follows symlinks.
func RunCleanup(dataDir string, dryRun bool) (CleanResult, error) {
	res := CleanResult{DryRun: dryRun, OK: false, StartedAtUnix: time.Now().Unix()}
	err := withFileLock(filepath.Join(dataDir, "state", "clean.lock"), func() error {
		start := time.Now()
		c := &cleanupCollector{root: dataDir, dryRun: dryRun, result: res}
		skip := loadSkipMatcher(dataDir)

		for _, user := range numericUsers(cleanupUserRoot) {
			scanUserApps(cleanupUserRoot, user, dataDir, skip, c)
		}
		for _, user := range numericUsers(cleanupUserDERoot) {
			scanUserApps(cleanupUserDERoot, user, dataDir, skip, c)
		}
		for _, user := range numericUsers(cleanupMediaRoot) {
			scanExternalApps(cleanupMediaRoot, user, skip, c)
		}
		// Some unusual layouts expose external storage only under /sdcard.
		// The /data/media path is authoritative and avoids duplicate work.
		c.result.FinishedAtUnix = time.Now().Unix()
		c.result.DurationMs = time.Since(start).Milliseconds()
		c.result.OK = true
		c.result.Human = fmt.Sprintf("清理完成：释放 %s，删除 %d 个文件，处理 %d 个广告缓存目录，涉及 %d 个应用%s",
			humanBytes(c.result.FreedBytes), c.result.DeletedFiles, c.result.MatchedDirs, c.result.PackagesTouched, busySuffix(c.result.Errors))
		if !dryRun {
			state := loadCleanupState(dataDir)
			state.LastCleanupUnix = time.Now().Unix()
			state.LastDurationMs = c.result.DurationMs
			state.LastFreedBytes = c.result.FreedBytes
			state.LastDeletedFiles = c.result.DeletedFiles
			state.LastMatchedDirs = c.result.MatchedDirs
			state.LastPackages = c.result.PackagesTouched
			state.TotalFreedBytes += c.result.FreedBytes
			state.TotalDeletedFiles += c.result.DeletedFiles
			state.TotalRuns++
			if c.result.Errors > 0 {
				state.LastError = fmt.Sprintf("%d 个条目因权限或 IO 错误未能清理", c.result.Errors)
			} else {
				state.LastError = ""
			}
			if err := writeJSONAtomic(cleanupStatePath(dataDir), state, 0600); err != nil {
				return err
			}
			appendLog(dataDir, "clean.log", "freed=%d files=%d ad_dirs=%d packages=%d errors=%d duration_ms=%d",
				c.result.FreedBytes, c.result.DeletedFiles, c.result.MatchedDirs, c.result.PackagesTouched, c.result.Errors, c.result.DurationMs)
		}
		res = c.result
		return nil
	})
	if err != nil {
		res.OK = false
		res.Error = err.Error()
		res.FinishedAtUnix = time.Now().Unix()
		if err == errBusy {
			res.Human = "已有缓存清理任务正在运行"
		}
	}
	return res, err
}

func busySuffix(errors int) string {
	if errors == 0 {
		return ""
	}
	return fmt.Sprintf("（%d 个条目因权限或 IO 错误跳过）", errors)
}
