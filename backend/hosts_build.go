package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	hostsFileName          = "hosts"
	hostsBaseFileName      = "hosts.base"
	hostsRemoteFileName    = "hosts.remote"
	hostsCleanFileName     = "hosts.clean"
	customHostsFileName    = "custom-hosts.txt"
	allowlistFileName      = "allowlist.txt"
	allowGeneratedFileName = "allowlist.generated.txt"
	sourcesFileName        = "sources.txt"
	sourcesAllowFileName   = "sources-allow.txt"
	cleanupSkipFileName    = "cleanup-skip.txt"
	hostsMetaFileName      = "hosts.json"
)

type HostsMeta struct {
	Count          int      `json:"count"`
	GeneratedAt    int64    `json:"generated_at"`
	LastUpdateUnix int64    `json:"last_update_unix"`
	BaseCount      int      `json:"base_count"`
	RemoteCount    int      `json:"remote_count"`
	CustomCount    int      `json:"custom_count"`
	AllowCount     int      `json:"allow_count"`
	SourcesTotal   int      `json:"sources_total"`
	SourcesOK      int      `json:"sources_ok"`
	SourcesFailed  int      `json:"sources_failed"`
	FailedSources  []string `json:"failed_sources,omitempty"`
}

type HostsBuildResult struct {
	OK              bool     `json:"ok"`
	Domains         int      `json:"domains"`
	BaseDomains     int      `json:"base_domains"`
	RemoteDomains   int      `json:"remote_domains"`
	CustomDomains   int      `json:"custom_domains"`
	AllowDomains    int      `json:"allow_domains"`
	Fetched         bool     `json:"fetched"`
	SourcesTotal    int      `json:"sources_total"`
	SourcesOK       int      `json:"sources_ok"`
	SourcesFailed   int      `json:"sources_failed"`
	FailedSources   []string `json:"failed_sources,omitempty"`
	LastUpdateUnix  int64    `json:"last_update_unix"`
	GeneratedAtUnix int64    `json:"generated_at_unix"`
	Error           string   `json:"error,omitempty"`
}

func dataFile(dataDir, name string) string { return filepath.Join(dataDir, name) }

func loadHostsMeta(dataDir string) HostsMeta {
	var m HostsMeta
	_ = readJSONFile(dataFile(dataDir, filepath.Join("state", hostsMetaFileName)), &m)
	return m
}

func BuildHosts(dataDir string, fetch bool) (HostsBuildResult, error) {
	var result HostsBuildResult
	err := withFileLock(dataFile(dataDir, filepath.Join("state", "hosts.lock")), func() error {
		r, err := buildHostsLocked(dataDir, fetch)
		result = r
		return err
	})
	if err != nil {
		result.OK = false
		result.Error = err.Error()
		appendLog(dataDir, "hosts.log", "hosts build failed: %v", err)
	}
	return result, err
}

const sourceFetchTimeout = 90 * time.Second

// refreshSourceCachesLocked downloads every enabled rule-set group, updating
// one cache file per group. A failed group keeps its previous cache (when one
// exists), so a temporary mirror failure does not lose protection. The caller
// must hold state/hosts.lock.
func refreshSourceCachesLocked(ctx context.Context, dataDir string) (HostsBuildResult, error) {
	result := HostsBuildResult{Fetched: true}
	blockGroups, err := readSourceGroups(dataDir)
	if err != nil {
		return result, fmt.Errorf("无法读取 sources.txt: %w", err)
	}
	allowGroups, allowErr := readAllowSourceGroups(dataDir)
	if allowErr != nil && !os.IsNotExist(allowErr) {
		return result, fmt.Errorf("无法读取 sources-allow.txt: %w", allowErr)
	}
	if allowErr != nil {
		allowGroups = nil
	}
	if len(blockGroups) == 0 && len(allowGroups) == 0 {
		return result, fmt.Errorf("没有启用的规则源")
	}
	result.SourcesTotal = len(blockGroups) + len(allowGroups)
	client := newRuleHTTPClient(dataDir)
	var failed []string

	tasks := []struct {
		category string
		groups   [][]string
		parse    func([]byte) []string
	}{
		{category: subscriptionCategoryBlock, groups: blockGroups, parse: ParseHostsData},
		{category: subscriptionCategoryAllow, groups: allowGroups, parse: ParseAllowSourceData},
	}
	for _, task := range tasks {
		for _, group := range task.groups {
			label := strings.Join(group, " | ")
			if task.category == subscriptionCategoryAllow {
				label = "放行规则集: " + label
			}
			var data []byte
			var lastErr error
			for _, u := range group {
				reqCtx, cancel := context.WithTimeout(ctx, sourceFetchTimeout)
				data, lastErr = downloadURL(reqCtx, client, u)
				cancel()
				if lastErr == nil {
					break
				}
				if ctx.Err() != nil {
					break
				}
			}
			if lastErr != nil {
				failed = append(failed, label+": "+lastErr.Error())
				appendLog(dataDir, "hosts.log", "source failed: %s: %v", label, lastErr)
				continue
			}
			domains := task.parse(data)
			if len(domains) == 0 {
				failed = append(failed, label+": 未解析到有效域名")
				appendLog(dataDir, "hosts.log", "source failed: %s: 未解析到有效域名", label)
				continue
			}
			if err := writeSourceCacheDomainsForCategory(dataDir, task.category, group, domains); err != nil {
				return result, fmt.Errorf("写入规则集缓存失败: %w", err)
			}
			result.SourcesOK++
			appendLog(dataDir, "hosts.log", "source ok: %s (%d domains)", label, len(domains))
		}
	}
	result.SourcesFailed = result.SourcesTotal - result.SourcesOK
	result.FailedSources = failed

	// Drop caches whose rule set has been removed from subscriptions.json. If
	// subscriptions.json cannot be read, leave cleanup for the next successful
	// run rather than risking deletion of valid caches.
	if subs, loadErr := LoadSubscriptions(dataDir); loadErr != nil {
		appendLog(dataDir, "hosts.log", "读取规则集列表失败，暂不清理旧缓存: %v", loadErr)
	} else if cleanErr := cleanupSourceCaches(dataDir, validSourceCacheKeys(subs)); cleanErr != nil {
		appendLog(dataDir, "hosts.log", "清理旧规则集缓存失败: %v", cleanErr)
	}

	// Preserve the legacy aggregate snapshot until at least one group has been
	// cached; SaveSubscriptions can force this marker when a deleted rule set
	// must be purged even if all remaining downloads fail.
	if result.SourcesOK > 0 || sourceCacheReady(dataDir) {
		if err := markSourceCacheReady(dataDir); err != nil {
			return result, fmt.Errorf("写入规则集缓存标记失败: %w", err)
		}
	}
	return result, nil
}

func buildHostsLocked(dataDir string, fetch bool) (HostsBuildResult, error) {
	result := HostsBuildResult{OK: false, Fetched: fetch}
	oldMeta := loadHostsMeta(dataDir)
	now := time.Now()

	baseDomains := loadDomainsFile(dataFile(dataDir, hostsBaseFileName))
	customDomains := loadDomainsFile(dataFile(dataDir, customHostsFileName))
	allowDomains := loadAllowlistFile(dataFile(dataDir, allowlistFileName))
	oldRemote := loadDomainsFile(dataFile(dataDir, hostsRemoteFileName))
	remoteDomains := oldRemote
	var remoteAllowDomains []string
	lastUpdate := oldMeta.LastUpdateUnix

	if fetch {
		refresh, err := refreshSourceCachesLocked(context.Background(), dataDir)
		if err != nil {
			return result, err
		}
		result.SourcesTotal = refresh.SourcesTotal
		result.SourcesOK = refresh.SourcesOK
		result.SourcesFailed = refresh.SourcesFailed
		result.FailedSources = refresh.FailedSources
		if refresh.SourcesOK == 0 {
			return result, fmt.Errorf("规则更新失败，已保留现有规则：%s", strings.Join(refresh.FailedSources, "; "))
		}
		groups, err := readSourceGroups(dataDir)
		if err != nil {
			return result, fmt.Errorf("无法读取 sources.txt: %w", err)
		}
		var missing int
		remoteDomains, missing = loadRemoteFromSourceCaches(dataDir, groups)
		allowGroups, allowErr := readAllowSourceGroups(dataDir)
		if allowErr != nil && !os.IsNotExist(allowErr) {
			return result, fmt.Errorf("无法读取 sources-allow.txt: %w", allowErr)
		}
		if allowErr != nil {
			allowGroups = nil
		}
		var missingAllow int
		remoteAllowDomains, missingAllow = loadRemoteFromSourceCachesForCategory(
			dataDir, subscriptionCategoryAllow, allowGroups)
		missing += missingAllow
		if missing > 0 {
			appendLog(dataDir, "hosts.log", "有 %d 个规则集没有可用缓存，其规则将在下次更新时补充", missing)
		}
		// Protect against a successful HTTP response that is actually an error
		// page or a truncated list. Never replace a mature ruleset with a tiny
		// one without explicit user action.
		if len(oldRemote) >= 1000 && len(remoteDomains) < len(oldRemote)/20 {
			return result, fmt.Errorf("规则数量异常下降：旧远程规则 %d，新规则 %d，已保留旧规则", len(oldRemote), len(remoteDomains))
		}
		lastUpdate = now.Unix()
		// hosts.remote remains the merged snapshot for compatibility and tooling,
		// but the source-cache files are now the source of truth. A successful
		// fetch no longer merges the previous aggregate, so rules belonging to a
		// removed rule set cannot survive in the active mount.
		if err := atomicWrite(dataFile(dataDir, hostsRemoteFileName), renderHostsFile(remoteDomains), 0644); err != nil {
			return result, fmt.Errorf("写入远程规则缓存失败: %w", err)
		}
	} else if sourceCacheReady(dataDir) {
		groups, err := readSourceGroups(dataDir)
		var missing int
		if err != nil {
			// sources.txt can only disappear due to manual tampering. Keep the
			// current merged remote snapshot rather than silently dropping every
			// external block rule.
			appendLog(dataDir, "hosts.log", "读取 sources.txt 失败，保留当前远程规则: %v", err)
		} else {
			remoteDomains, missing = loadRemoteFromSourceCaches(dataDir, groups)
			if err := atomicWrite(dataFile(dataDir, hostsRemoteFileName), renderHostsFile(remoteDomains), 0644); err != nil {
				return result, fmt.Errorf("写入远程规则缓存失败: %w", err)
			}
		}
		allowGroups, allowErr := readAllowSourceGroups(dataDir)
		if allowErr != nil {
			if !os.IsNotExist(allowErr) {
				appendLog(dataDir, "hosts.log", "读取 sources-allow.txt 失败: %v", allowErr)
			}
			allowGroups = nil
		}
		var missingAllow int
		remoteAllowDomains, missingAllow = loadRemoteFromSourceCachesForCategory(
			dataDir, subscriptionCategoryAllow, allowGroups)
		missing += missingAllow
		if missing > 0 {
			appendLog(dataDir, "hosts.log", "有 %d 个规则集没有可用缓存", missing)
		}
	}

	if lastUpdate == 0 {
		// The bundled base list is treated as a fresh snapshot on first use.
		lastUpdate = now.Unix()
	}
	allowDomains = append(allowDomains, remoteAllowDomains...)
	allowLookup := makeDomainSet(allowDomains)
	if err := atomicWrite(dataFile(dataDir, allowGeneratedFileName), renderAllowlistFile(remoteAllowDomains), 0600); err != nil {
		return result, fmt.Errorf("写入放行规则文件失败: %w", err)
	}
	allSet := make(map[string]struct{}, len(baseDomains)+len(remoteDomains)+len(customDomains)+16)
	for _, list := range [][]string{baseDomains, remoteDomains, customDomains} {
		for _, d := range list {
			if _, allowed := allowLookup.MatchSuffix(d); allowed {
				continue
			}
			allSet[d] = struct{}{}
		}
	}
	domains := sortedSet(allSet)
	if len(domains) == 0 {
		return result, fmt.Errorf("规则为空，拒绝写入 hosts")
	}
	body := renderHostsFile(domains)
	active := dataFile(dataDir, hostsFileName)
	inPlace, err := replaceFilePreservingInode(active, body, 0644, atomicWrite)
	if err != nil {
		return result, fmt.Errorf("写入 hosts 失败: %w", err)
	}
	if inPlace {
		appendLog(dataDir, "hosts.log", "hosts 文件正被 bind mount 使用，已原地更新 (%d 个域名)", len(domains))
	}
	_ = os.Chown(active, 0, 0)
	setSELinuxLabel(active, "u:object_r:system_file:s0")

	meta := HostsMeta{
		Count:          len(domains),
		GeneratedAt:    now.Unix(),
		LastUpdateUnix: lastUpdate,
		BaseCount:      len(baseDomains),
		RemoteCount:    len(remoteDomains),
		CustomCount:    len(customDomains),
		AllowCount:     len(allowLookup),
	}
	if fetch {
		meta.SourcesTotal = result.SourcesTotal
		meta.SourcesOK = result.SourcesOK
		meta.SourcesFailed = result.SourcesFailed
		meta.FailedSources = result.FailedSources
	} else {
		meta.SourcesTotal = oldMeta.SourcesTotal
		meta.SourcesOK = oldMeta.SourcesOK
		meta.SourcesFailed = oldMeta.SourcesFailed
		meta.FailedSources = oldMeta.FailedSources
	}
	if err := writeJSONAtomic(dataFile(dataDir, filepath.Join("state", hostsMetaFileName)), meta, 0600); err != nil {
		return result, fmt.Errorf("写入规则元数据失败: %w", err)
	}
	result.OK = true
	result.Domains = len(domains)
	result.BaseDomains = len(baseDomains)
	result.RemoteDomains = len(remoteDomains)
	result.CustomDomains = len(customDomains)
	result.AllowDomains = len(allowLookup)
	result.LastUpdateUnix = lastUpdate
	result.GeneratedAtUnix = now.Unix()
	result.SourcesTotal = meta.SourcesTotal
	result.SourcesOK = meta.SourcesOK
	result.SourcesFailed = meta.SourcesFailed
	result.FailedSources = meta.FailedSources
	appendLog(dataDir, "hosts.log", "hosts built: %d domains (base=%d remote=%d custom=%d allow=%d, fetched=%v)", len(domains), len(baseDomains), len(remoteDomains), len(customDomains), len(allowLookup), fetch)
	return result, nil
}

func sortedSet(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// renderHostsFile renders domains in hosts format. If domains is nil, only the
// localhost entries and header are emitted.
func renderHostsFile(domains []string) []byte {
	var b strings.Builder
	b.WriteString("# NoAd hosts file — generated by NoAd. Do not edit directly.\n")
	if domains != nil {
		b.WriteString(fmt.Sprintf("# Domains: %d\n", len(domains)))
	}
	b.WriteString(fmt.Sprintf("# Generated: %s\n", time.Now().Format(time.RFC3339)))
	b.WriteString("127.0.0.1 localhost\n")
	b.WriteString("::1 localhost\n")
	for _, d := range domains {
		b.WriteString("0.0.0.0 ")
		b.WriteString(d)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func renderAllowlistFile(domains []string) []byte {
	var b strings.Builder
	b.WriteString("# NoAd generated allow list — from enabled external allow rule sets. Do not edit directly.\n")
	for _, d := range domains {
		b.WriteString(d)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func countHostsInFile(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return len(ParseHostsData(b))
}

func setSELinuxLabel(path, label string) {
	candidates := [][]string{
		{"chcon", label, path},
		{"/system/bin/chcon", label, path},
		{"/system/bin/toybox", "chcon", label, path},
		{"/data/adb/magisk/busybox", "chcon", label, path},
	}
	for _, c := range candidates {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err == nil {
			return
		} else {
			_ = out
		}
	}
}
