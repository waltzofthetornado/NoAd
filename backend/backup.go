package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	backupFormat       = "noad-backup"
	backupVersion      = 1
	maxBackupBytes     = 16 << 20
	maxBackupRuleBytes = 2 << 20
)

// backupDocument is the on-disk snapshot. Only user-controlled settings and
// rules belong here: API keys, generated files, caches, logs and binaries do
// not. JSON field names are part of the versioned import format.
type backupDocument struct {
	Format           string         `json:"format"`
	Version          int            `json:"version"`
	ExportedAt       string         `json:"exported_at"`
	SourceVersion    string         `json:"source_version"`
	Config           Config         `json:"config"`
	Rules            backupRules    `json:"rules"`
	Subscriptions    []Subscription `json:"subscriptions"`
	ExcludedPackages []string       `json:"excluded_packages"`
}

type backupRules struct {
	CustomHosts string `json:"custom_hosts"`
	Allowlist   string `json:"allowlist"`
}

// Input DTOs use pointers so omitted and null fields are distinguishable from
// legitimate false/zero/empty values. All fields are required in version 1.
type backupInput struct {
	Format           *string                    `json:"format"`
	Version          *int                       `json:"version"`
	ExportedAt       *string                    `json:"exported_at"`
	SourceVersion    *string                    `json:"source_version"`
	Config           *backupConfigInput         `json:"config"`
	Rules            *backupRulesInput          `json:"rules"`
	Subscriptions    *[]backupSubscriptionInput `json:"subscriptions"`
	ExcludedPackages *[]string                  `json:"excluded_packages"`
}

type backupConfigInput struct {
	Enabled                  *bool     `json:"enabled"`
	HostsEnabled             *bool     `json:"hosts_enabled"`
	DNSEnabled               *bool     `json:"dns_enabled"`
	VPNCompat                *bool     `json:"vpn_compat"`
	CleanupEnabled           *bool     `json:"cleanup_enabled"`
	CleanupIntervalHours     *int      `json:"cleanup_interval_hours"`
	HostsAutoUpdate          *bool     `json:"hosts_auto_update"`
	HostsUpdateIntervalHours *int      `json:"hosts_update_interval_hours"`
	DNSUpstreams             *[]string `json:"dns_upstreams"`
}

type backupRulesInput struct {
	CustomHosts *string `json:"custom_hosts"`
	Allowlist   *string `json:"allowlist"`
}

type backupSubscriptionInput struct {
	Name     *string   `json:"name"`
	URLs     *[]string `json:"urls"`
	Enabled  *bool     `json:"enabled"`
	Category *string   `json:"category"`
}

type backupSummary struct {
	Version              int      `json:"version"`
	ExportedAt           string   `json:"exported_at"`
	SourceVersion        string   `json:"source_version"`
	Config               Config   `json:"config"`
	CustomHostsRules     int      `json:"custom_hosts_rules"`
	CustomHostsBytes     int      `json:"custom_hosts_bytes"`
	AllowlistRules       int      `json:"allowlist_rules"`
	AllowlistBytes       int      `json:"allowlist_bytes"`
	Subscriptions        int      `json:"subscriptions"`
	EnabledSubscriptions int      `json:"enabled_subscriptions"`
	ExcludedPackages     int      `json:"excluded_packages"`
	SubscriptionNames    []string `json:"subscription_names"`
}

// normalizedBackup is a fully validated snapshot ready to preview or apply.
type normalizedBackup struct {
	Document         backupDocument
	CustomHosts      []byte
	Allowlist        []byte
	Subscriptions    []Subscription
	ExcludedPackages []string
	CustomDomainCnt  int
	AllowDomainCnt   int
}

func backupSummaryFor(n normalizedBackup) backupSummary {
	names := make([]string, 0, len(n.Subscriptions))
	enabled := 0
	for _, s := range n.Subscriptions {
		names = append(names, s.Name)
		if s.Enabled {
			enabled++
		}
	}
	return backupSummary{
		Version:              backupVersion,
		ExportedAt:           n.Document.ExportedAt,
		SourceVersion:        n.Document.SourceVersion,
		Config:               n.Document.Config,
		CustomHostsRules:     n.CustomDomainCnt,
		CustomHostsBytes:     len(n.CustomHosts),
		AllowlistRules:       n.AllowDomainCnt,
		AllowlistBytes:       len(n.Allowlist),
		Subscriptions:        len(n.Subscriptions),
		EnabledSubscriptions: enabled,
		ExcludedPackages:     len(n.ExcludedPackages),
		SubscriptionNames:    names,
	}
}

// rejectDuplicateJSONKeys runs before typed decoding. encoding/json otherwise
// accepts duplicate object keys and keeps the last one, which makes a snapshot
// ambiguous to review.
func rejectDuplicateJSONKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := make(map[string]struct{})
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return err
				}
				key, ok := keyTok.(string)
				if !ok {
					return fmt.Errorf("对象字段名格式错误")
				}
				if _, exists := seen[key]; exists {
					return fmt.Errorf("对象包含重复字段 %q", key)
				}
				seen[key] = struct{}{}
				if err := walk(); err != nil {
					return err
				}
			}
			end, err := dec.Token()
			if err != nil {
				return err
			}
			if end != json.Delim('}') {
				return fmt.Errorf("对象未正确结束")
			}
		case '[':
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			end, err := dec.Token()
			if err != nil {
				return err
			}
			if end != json.Delim(']') {
				return fmt.Errorf("数组未正确结束")
			}
		default:
			return fmt.Errorf("JSON 结构格式错误")
		}
		return nil
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("备份文件包含多余内容")
		}
		return err
	}
	return nil
}

func requiredBackupString(v *string, name string) (string, error) {
	if v == nil {
		return "", fmt.Errorf("缺少必填字段 %s", name)
	}
	return *v, nil
}

// ValidateBackup strictly decodes and normalizes a version-1 snapshot. It does
// no filesystem writes and makes no network requests.
func ValidateBackup(raw []byte) (normalizedBackup, error) {
	var zero normalizedBackup
	if len(raw) == 0 {
		return zero, fmt.Errorf("备份文件为空")
	}
	if len(raw) > maxBackupBytes {
		return zero, fmt.Errorf("备份文件超过 %d MiB 限制", maxBackupBytes>>20)
	}
	if !utf8.Valid(raw) {
		return zero, fmt.Errorf("备份文件不是有效的 UTF-8 文本")
	}
	if err := rejectDuplicateJSONKeys(raw); err != nil {
		return zero, fmt.Errorf("备份 JSON 格式错误: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var in backupInput
	if err := dec.Decode(&in); err != nil {
		return zero, fmt.Errorf("备份 JSON 格式错误: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return zero, fmt.Errorf("备份文件包含多余内容")
		}
		return zero, fmt.Errorf("备份 JSON 格式错误: %w", err)
	}

	format, err := requiredBackupString(in.Format, "format")
	if err != nil {
		return zero, err
	}
	if format != backupFormat {
		return zero, fmt.Errorf("不支持的备份格式 %q", format)
	}
	if in.Version == nil {
		return zero, fmt.Errorf("缺少必填字段 version")
	}
	if *in.Version != backupVersion {
		return zero, fmt.Errorf("不支持的备份版本 %d（当前支持 %d）", *in.Version, backupVersion)
	}
	exportedAt, err := requiredBackupString(in.ExportedAt, "exported_at")
	if err != nil {
		return zero, err
	}
	if _, err := time.Parse(time.RFC3339, exportedAt); err != nil {
		return zero, fmt.Errorf("exported_at 不是 RFC3339 时间")
	}
	sourceVersion, err := requiredBackupString(in.SourceVersion, "source_version")
	if err != nil {
		return zero, err
	}
	sourceVersion = strings.TrimSpace(sourceVersion)
	if sourceVersion == "" || len(sourceVersion) > 80 || strings.ContainsAny(sourceVersion, "\r\n") {
		return zero, fmt.Errorf("source_version 无效")
	}
	if in.Config == nil {
		return zero, fmt.Errorf("缺少必填字段 config")
	}
	if in.Rules == nil {
		return zero, fmt.Errorf("缺少必填字段 rules")
	}
	if in.Subscriptions == nil {
		return zero, fmt.Errorf("缺少必填字段 subscriptions")
	}
	if in.ExcludedPackages == nil {
		return zero, fmt.Errorf("缺少必填字段 excluded_packages")
	}

	ci := in.Config
	if ci.Enabled == nil || ci.HostsEnabled == nil || ci.DNSEnabled == nil ||
		ci.VPNCompat == nil || ci.CleanupEnabled == nil || ci.CleanupIntervalHours == nil ||
		ci.HostsAutoUpdate == nil || ci.HostsUpdateIntervalHours == nil || ci.DNSUpstreams == nil {
		return zero, fmt.Errorf("config 缺少必填字段")
	}
	cfg := Config{
		Enabled: *ci.Enabled, HostsEnabled: *ci.HostsEnabled, DNSEnabled: *ci.DNSEnabled,
		VPNCompat: *ci.VPNCompat, CleanupEnabled: *ci.CleanupEnabled,
		CleanupIntervalHours: *ci.CleanupIntervalHours, HostsAutoUpdate: *ci.HostsAutoUpdate,
		HostsUpdateIntervalHours: *ci.HostsUpdateIntervalHours, DNSUpstreams: *ci.DNSUpstreams,
	}
	cfg, err = normalizeConfig(cfg)
	if err != nil {
		return zero, fmt.Errorf("config 无效: %w", err)
	}

	customHosts, err := requiredBackupString(in.Rules.CustomHosts, "rules.custom_hosts")
	if err != nil {
		return zero, err
	}
	allowlist, err := requiredBackupString(in.Rules.Allowlist, "rules.allowlist")
	if err != nil {
		return zero, err
	}
	if len(customHosts) > maxBackupRuleBytes || len(allowlist) > maxBackupRuleBytes {
		return zero, fmt.Errorf("自定义规则超过 %d MiB 限制", maxBackupRuleBytes>>20)
	}
	customDomains, err := ParseHostsStrict([]byte(customHosts))
	if err != nil {
		return zero, fmt.Errorf("自定义 Hosts 规则无效: %w", err)
	}
	allowDomains, err := ParseAllowlistStrict([]byte(allowlist))
	if err != nil {
		return zero, fmt.Errorf("白名单规则无效: %w", err)
	}

	subs := make([]Subscription, 0, len(*in.Subscriptions))
	for i, rawSub := range *in.Subscriptions {
		if rawSub.Name == nil || rawSub.URLs == nil || rawSub.Enabled == nil || rawSub.Category == nil {
			return zero, fmt.Errorf("第 %d 个规则集缺少必填字段", i+1)
		}
		category := strings.ToLower(strings.TrimSpace(*rawSub.Category))
		if category == "" {
			return zero, fmt.Errorf("第 %d 个规则集缺少 category", i+1)
		}
		subs = append(subs, Subscription{
			Name: *rawSub.Name, URLs: *rawSub.URLs, Enabled: *rawSub.Enabled, Category: category,
		})
	}
	subs, err = normalizeSubscriptions(subs)
	if err != nil {
		return zero, err
	}
	packages, err := normalizeAppExcludePackages(*in.ExcludedPackages)
	if err != nil {
		return zero, err
	}

	doc := backupDocument{
		Format: backupFormat, Version: backupVersion, ExportedAt: exportedAt,
		SourceVersion: sourceVersion, Config: cfg,
		Rules:         backupRules{CustomHosts: customHosts, Allowlist: allowlist},
		Subscriptions: subs, ExcludedPackages: packages,
	}
	return normalizedBackup{
		Document: doc, CustomHosts: []byte(customHosts), Allowlist: []byte(allowlist),
		Subscriptions: subs, ExcludedPackages: packages,
		CustomDomainCnt: len(customDomains), AllowDomainCnt: len(allowDomains),
	}, nil
}

func readOptionalManaged(path string, limit int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return []byte{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s 不是普通文件", filepath.Base(path))
	}
	if st.Size() > limit {
		return nil, fmt.Errorf("%s 超过 %d MiB 限制", filepath.Base(path), limit>>20)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%s 超过 %d MiB 限制", filepath.Base(path), limit>>20)
	}
	return raw, nil
}

// loadConfigStrictForBackup differs from LoadConfig deliberately: an invalid
// live line must not be silently replaced by an earlier/default value.
func loadConfigStrictForBackup(dataDir string) (Config, error) {
	c := defaultConfig()
	raw, err := readOptionalManaged(configPath(dataDir), 1<<20)
	if err != nil {
		return Config{}, err
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return Config{}, fmt.Errorf("config.conf 第 %d 行格式错误", lineNo)
		}
		if err := c.Apply(strings.TrimSpace(k), strings.TrimSpace(v)); err != nil {
			return Config{}, fmt.Errorf("config.conf 第 %d 行无效: %w", lineNo, err)
		}
	}
	if err := sc.Err(); err != nil {
		return Config{}, err
	}
	return normalizeConfig(c)
}

// BuildBackup reads and canonicalizes the current managed user data.
func BuildBackup(dataDir string) (backupDocument, normalizedBackup, error) {
	var doc backupDocument
	var normalized normalizedBackup
	cfg, err := loadConfigStrictForBackup(dataDir)
	if err != nil {
		return doc, normalized, err
	}
	customRaw, err := readOptionalManaged(dataFile(dataDir, customHostsFileName), maxBackupRuleBytes)
	if err != nil {
		return doc, normalized, err
	}
	allowRaw, err := readOptionalManaged(dataFile(dataDir, allowlistFileName), maxBackupRuleBytes)
	if err != nil {
		return doc, normalized, err
	}
	subs, err := LoadSubscriptions(dataDir)
	if err != nil {
		return doc, normalized, err
	}
	subs, err = normalizeSubscriptions(subs)
	if err != nil {
		return doc, normalized, err
	}
	packages, err := LoadAppExcludePackages(dataDir)
	if err != nil {
		return doc, normalized, err
	}
	packages, err = normalizeAppExcludePackages(packages)
	if err != nil {
		return doc, normalized, err
	}
	customDomains, err := ParseHostsStrict(customRaw)
	if err != nil {
		return doc, normalized, fmt.Errorf("自定义 Hosts 规则无效: %w", err)
	}
	allowDomains, err := ParseAllowlistStrict(allowRaw)
	if err != nil {
		return doc, normalized, fmt.Errorf("白名单规则无效: %w", err)
	}
	doc = backupDocument{
		Format: backupFormat, Version: backupVersion,
		ExportedAt: time.Now().UTC().Format(time.RFC3339), SourceVersion: Version,
		Config: cfg, Rules: backupRules{CustomHosts: string(customRaw), Allowlist: string(allowRaw)},
		Subscriptions: subs, ExcludedPackages: packages,
	}
	normalized = normalizedBackup{
		Document: doc, CustomHosts: customRaw, Allowlist: allowRaw,
		Subscriptions: subs, ExcludedPackages: packages,
		CustomDomainCnt: len(customDomains), AllowDomainCnt: len(allowDomains),
	}
	return doc, normalized, nil
}

func marshalBackup(doc backupDocument) ([]byte, error) {
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	raw = append(raw, '\n')
	if len(raw) > maxBackupBytes {
		return nil, fmt.Errorf("生成的备份超过 %d MiB 限制", maxBackupBytes>>20)
	}
	return raw, nil
}

// readBackupFile accepts only a bounded regular file. It checks the opened
// handle again, so exchanging the path for a symlink after lstat cannot make
// the root process read a different object.
func readBackupFile(path string) ([]byte, error) {
	lst, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("读取备份文件失败: %w", err)
	}
	if !lst.Mode().IsRegular() {
		return nil, fmt.Errorf("备份文件必须是普通文件")
	}
	if lst.Size() > maxBackupBytes {
		return nil, fmt.Errorf("备份文件超过 %d MiB 限制", maxBackupBytes>>20)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("读取备份文件失败: %w", err)
	}
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fst.Mode().IsRegular() || !os.SameFile(lst, fst) {
		return nil, fmt.Errorf("备份文件在读取时发生变化")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBackupBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取备份文件失败: %w", err)
	}
	if len(raw) > maxBackupBytes {
		return nil, fmt.Errorf("备份文件超过 %d MiB 限制", maxBackupBytes>>20)
	}
	return raw, nil
}

// writeBackupFile writes only to a regular path (normally an app-owned cache
// file created by BackupActivity). Existing ownership is preserved. It never
// logs or prints the snapshot itself.
func writeBackupFile(path string, raw []byte) error {
	if len(raw) > maxBackupBytes {
		return fmt.Errorf("备份文件超过 %d MiB 限制", maxBackupBytes>>20)
	}
	existed := false
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() {
			return fmt.Errorf("导出目标不是普通文件")
		}
		existed = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok && !existed {
			_ = os.Remove(path)
		}
	}()
	if err := f.Chmod(0600); err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

// CurrentBackupSummary returns a preview-compatible summary of live data. It
// is deliberately read-only, including when legacy sources.txt migration
// semantics are involved (LoadSubscriptions only reads in that case).
func CurrentBackupSummary(dataDir string) (backupSummary, error) {
	_, normalized, err := BuildBackup(dataDir)
	if err != nil {
		return backupSummary{}, err
	}
	return backupSummaryFor(normalized), nil
}

type fileSnapshot struct {
	path    string
	existed bool
	data    []byte
	perm    os.FileMode
}

func captureManaged(path string) (fileSnapshot, error) {
	snap := fileSnapshot{path: path}
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return snap, nil
	}
	if err != nil {
		return snap, err
	}
	if !st.Mode().IsRegular() {
		return snap, fmt.Errorf("恢复目标 %s 不是普通文件", filepath.Base(path))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return snap, err
	}
	snap.existed = true
	snap.data = raw
	snap.perm = st.Mode().Perm()
	return snap, nil
}

func rollbackManaged(snaps []fileSnapshot, dataDir string) error {
	var failures []string
	for i := len(snaps) - 1; i >= 0; i-- {
		s := snaps[i]
		var err error
		if s.existed {
			if s.path == dataFile(dataDir, hostsFileName) {
				_, err = replaceFilePreservingInode(s.path, s.data, s.perm, atomicWrite)
			} else {
				err = atomicWrite(s.path, s.data, s.perm)
			}
		} else {
			err = os.Remove(s.path)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			failures = append(failures, filepath.Base(s.path)+": "+err.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s", strings.Join(failures, "; "))
	}
	return nil
}

func renderBackupStore(v any) ([]byte, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// RestoreBackup validates again, then replaces one coherent managed snapshot.
// It regenerates generated sources/allow files and the active hosts file from
// local data only. It never downloads subscription content.
func RestoreBackup(dataDir string, raw []byte) (normalizedBackup, HostsBuildResult, error) {
	return restoreBackupWith(dataDir, raw, buildHostsLocked)
}

func restoreBackupWith(dataDir string, raw []byte, build func(string, bool) (HostsBuildResult, error)) (normalizedBackup, HostsBuildResult, error) {
	var result HostsBuildResult
	normalized, err := ValidateBackup(raw)
	if err != nil {
		return normalizedBackup{}, result, err
	}
	if err := ensureDirs(dataDir); err != nil {
		return normalizedBackup{}, result, err
	}
	subBytes, err := renderBackupStore(subscriptionStore{Subscriptions: normalized.Subscriptions})
	if err != nil {
		return normalizedBackup{}, result, err
	}
	appBytes, err := renderBackupStore(appExcludeStore{Packages: normalized.ExcludedPackages})
	if err != nil {
		return normalizedBackup{}, result, err
	}
	writes := []struct {
		path string
		data []byte
		perm os.FileMode
	}{
		{configPath(dataDir), normalized.Document.Config.Render(), 0600},
		{dataFile(dataDir, customHostsFileName), normalized.CustomHosts, 0600},
		{dataFile(dataDir, allowlistFileName), normalized.Allowlist, 0600},
		{subscriptionsPath(dataDir), subBytes, 0600},
		{dataFile(dataDir, sourcesFileName), renderSubscriptions(normalized.Subscriptions), 0600},
		{dataFile(dataDir, sourcesAllowFileName), renderSubscriptionsForCategory(normalized.Subscriptions, subscriptionCategoryAllow), 0600},
		{appExcludePath(dataDir), appBytes, 0600},
	}
	// These are also touched by the offline rebuild. Capturing them lets a
	// failed build put the previously active rules and generated files back.
	touched := []string{
		allowGeneratedFileName, hostsFileName, hostsRemoteFileName,
		filepath.Join("state", hostsMetaFileName),
		filepath.Join("state", sourceCacheReadyFileName),
	}
	lockErr := withFileLock(dataFile(dataDir, filepath.Join("state", "hosts.lock")), func() error {
		snaps := make([]fileSnapshot, 0, len(writes)+len(touched))
		for _, p := range writes {
			s, err := captureManaged(p.path)
			if err != nil {
				return err
			}
			snaps = append(snaps, s)
		}
		for _, name := range touched {
			s, err := captureManaged(dataFile(dataDir, name))
			if err != nil {
				return err
			}
			snaps = append(snaps, s)
		}
		fail := func(cause error) error {
			if rbErr := rollbackManaged(snaps, dataDir); rbErr != nil {
				return fmt.Errorf("恢复失败: %v；回滚不完整: %v", cause, rbErr)
			}
			return fmt.Errorf("恢复失败，已回滚: %w", cause)
		}
		for _, w := range writes {
			if err := atomicWrite(w.path, w.data, w.perm); err != nil {
				return fail(fmt.Errorf("写入 %s 失败: %w", filepath.Base(w.path), err))
			}
		}
		// Mark the per-source cache layout active so the offline build cannot
		// carry an unrelated legacy hosts.remote aggregate into this snapshot.
		if err := markSourceCacheReady(dataDir); err != nil {
			return fail(fmt.Errorf("写入规则集缓存状态失败: %w", err))
		}
		r, err := build(dataDir, false)
		if err != nil {
			return fail(fmt.Errorf("重建 Hosts 失败: %w", err))
		}
		result = r
		return nil
	})
	if lockErr != nil {
		return normalizedBackup{}, HostsBuildResult{}, lockErr
	}
	return normalized, result, nil
}
