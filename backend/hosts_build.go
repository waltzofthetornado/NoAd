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
	hostsFileName       = "hosts"
	hostsBaseFileName   = "hosts.base"
	hostsRemoteFileName = "hosts.remote"
	hostsCleanFileName  = "hosts.clean"
	customHostsFileName = "custom-hosts.txt"
	allowlistFileName   = "allowlist.txt"
	urlRulesFileName    = "url-rules.txt"
	bypassFileName      = "https-bypass.txt"
	sourcesFileName     = "sources.txt"
	cleanupSkipFileName = "cleanup-skip.txt"
	hostsMetaFileName   = "hosts.json"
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

func buildHostsLocked(dataDir string, fetch bool) (HostsBuildResult, error) {
	result := HostsBuildResult{OK: false, Fetched: fetch}
	oldMeta := loadHostsMeta(dataDir)
	now := time.Now()

	baseDomains := loadDomainsFile(dataFile(dataDir, hostsBaseFileName))
	customDomains := loadDomainsFile(dataFile(dataDir, customHostsFileName))
	allowDomains := loadAllowlistFile(dataFile(dataDir, allowlistFileName))
	oldRemote := loadDomainsFile(dataFile(dataDir, hostsRemoteFileName))
	remoteDomains := oldRemote
	lastUpdate := oldMeta.LastUpdateUnix

	if fetch {
		groups, err := readSourceGroups(dataDir)
		if err != nil {
			return result, fmt.Errorf("无法读取 sources.txt: %w", err)
		}
		if len(groups) == 0 {
			return result, fmt.Errorf("sources.txt 中没有启用的规则源")
		}
		client := newRuleHTTPClient(dataDir)
		remoteSet := make(map[string]struct{}, len(oldRemote)+65536)
		for _, d := range oldRemote {
			remoteSet[d] = struct{}{}
		}
		var failed []string
		okCount := 0
		for _, group := range groups {
			var data []byte
			var lastErr error
			for _, u := range group {
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				data, lastErr = downloadURL(ctx, client, u)
				cancel()
				if lastErr == nil {
					break
				}
			}
			if lastErr != nil {
				failed = append(failed, strings.Join(group, " | ")+": "+lastErr.Error())
				continue
			}
			domains := ParseHostsData(data)
			if len(domains) == 0 {
				failed = append(failed, strings.Join(group, " | ")+": 未解析到有效域名")
				continue
			}
			okCount++
			for _, d := range domains {
				remoteSet[d] = struct{}{}
			}
			appendLog(dataDir, "hosts.log", "source ok: %s (%d domains)", strings.Join(group, " | "), len(domains))
		}
		if okCount == 0 {
			return result, fmt.Errorf("规则更新失败，已保留现有规则：%s", strings.Join(failed, "; "))
		}
		result.SourcesTotal = len(groups)
		result.SourcesOK = okCount
		result.SourcesFailed = len(groups) - okCount
		result.FailedSources = failed
		remoteDomains = sortedSet(remoteSet)
		lastUpdate = now.Unix()
		// Cache the union of all successfully fetched lists. Retaining domains
		// from a temporarily failing source avoids losing protection while a
		// mirror or upstream is unavailable.
		if err := atomicWrite(dataFile(dataDir, hostsRemoteFileName), renderHostsFile(remoteDomains), 0644); err != nil {
			return result, fmt.Errorf("写入远程规则缓存失败: %w", err)
		}
		for _, f := range failed {
			appendLog(dataDir, "hosts.log", "source failed: %s", f)
		}
	}

	if lastUpdate == 0 {
		// The bundled base list is treated as a fresh snapshot on first use.
		lastUpdate = now.Unix()
	}
	allowSet := make(map[string]struct{}, len(allowDomains))
	for _, d := range allowDomains {
		allowSet[d] = struct{}{}
	}
	allSet := make(map[string]struct{}, len(baseDomains)+len(remoteDomains)+len(customDomains)+16)
	for _, list := range [][]string{baseDomains, remoteDomains, customDomains} {
		for _, d := range list {
			if _, allowed := allowSet[d]; allowed {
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
		AllowCount:     len(allowDomains),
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
	result.AllowDomains = len(allowDomains)
	result.LastUpdateUnix = lastUpdate
	result.GeneratedAtUnix = now.Unix()
	result.SourcesTotal = meta.SourcesTotal
	result.SourcesOK = meta.SourcesOK
	result.SourcesFailed = meta.SourcesFailed
	result.FailedSources = meta.FailedSources
	appendLog(dataDir, "hosts.log", "hosts built: %d domains (base=%d remote=%d custom=%d allow=%d, fetched=%v)", len(domains), len(baseDomains), len(remoteDomains), len(customDomains), len(allowDomains), fetch)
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
