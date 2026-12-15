package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type HostsStatus struct {
	Count          int      `json:"count"`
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

type StatusOut struct {
	OK              bool         `json:"ok"`
	Error           string       `json:"error,omitempty"`
	ModuleFound     bool         `json:"module_found"`
	ModuleVersion   string       `json:"module_version"`
	DaemonRunning   bool         `json:"daemon_running"`
	Config          Config       `json:"config"`
	Runtime         RuntimeState `json:"runtime"`
	Stats           StatsData    `json:"stats"`
	Hosts           HostsStatus  `json:"hosts"`
	AppExcludeCount int          `json:"app_exclude_count"`
	Cleanup         CleanupState `json:"cleanup"`
	CA              CAInfo       `json:"ca"`
}

func moduleVersionFromProp(moduleDir string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(moduleDir, "module.prop"))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "version=") {
			return strings.TrimSpace(strings.TrimPrefix(line, "version=")), true
		}
	}
	return "", true
}

func readDaemonPID(dataDir string) int {
	b, err := os.ReadFile(filepath.Join(dataDir, "run", "daemon.pid"))
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 {
		return 0
	}
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return 0
	}
	// A stale PID file whose PID was reused for an unrelated process must not
	// make the app think the daemon is alive.
	if strings.Contains(string(cmdline), "noad") {
		return pid
	}
	return 0
}

func buildStatus() StatusOut {
	dd := envDataDir()
	md := envModuleDir()
	out := StatusOut{OK: true}
	version, found := moduleVersionFromProp(md)
	out.ModuleFound = found
	out.ModuleVersion = version
	out.Config = LoadConfig(dd)
	out.DaemonRunning = false

	rt := RuntimeState{
		DaemonPID:          0,
		HTTPSModeConfig:    out.Config.HTTPSMode,
		HTTPSModeEffective: "off",
	}
	if pid := readDaemonPID(dd); pid > 0 {
		out.DaemonRunning = true
		var diskRt RuntimeState
		if err := readJSONFile(runtimePath(dd), &diskRt); err == nil {
			rt = diskRt
		}
		rt.DaemonPID = pid
	}
	out.Runtime = rt

	out.Stats = loadStatsSnapshot(dd)
	meta := loadHostsMeta(dd)
	hostsCount := meta.Count
	if hostsCount == 0 {
		hostsCount = countHostsInFile(dataFile(dd, hostsFileName))
	}
	out.Hosts = HostsStatus{
		Count:          hostsCount,
		LastUpdateUnix: meta.LastUpdateUnix,
		BaseCount:      meta.BaseCount,
		RemoteCount:    meta.RemoteCount,
		CustomCount:    meta.CustomCount,
		AllowCount:     meta.AllowCount,
		SourcesTotal:   meta.SourcesTotal,
		SourcesOK:      meta.SourcesOK,
		SourcesFailed:  meta.SourcesFailed,
		FailedSources:  meta.FailedSources,
	}
	out.Cleanup = loadCleanupState(dd)
	out.CA = loadCAInfo(dd)
	if packages, err := LoadAppExcludePackages(dd); err == nil {
		out.AppExcludeCount = len(packages)
	}

	// Basic sanity marker for callers that cannot render a partial status.
	if !out.ModuleFound && !out.DaemonRunning {
		out.OK = false
		out.Error = "未检测到 NoAd Magisk 模块"
	}
	return out
}

func cmdStatus(args []string) int {
	printJSON(buildStatus())
	return 0
}

func formatStatusHuman(s StatusOut) string {
	var b strings.Builder
	state := "已开启"
	if !s.Config.Enabled {
		state = "已关闭"
	}
	b.WriteString("NoAd " + s.ModuleVersion + "  保护" + state + "\n")
	b.WriteString(fmt.Sprintf("  守护进程: %v\n", s.DaemonRunning))
	b.WriteString(fmt.Sprintf("  Hosts:    %d 条规则，上次更新 %s\n", s.Hosts.Count, formatUnix(s.Hosts.LastUpdateUnix)))
	b.WriteString(fmt.Sprintf("  DNS:      %v，今日拦截 %d / %d\n", s.Runtime.DNSActive, s.Stats.Today.DNSBlocked, s.Stats.Today.DNSQueries))
	b.WriteString(fmt.Sprintf("  HTTPS:    %s，今日拦截 %d，解密检查 %d\n", s.Runtime.HTTPSModeEffective, s.Stats.Today.HTTPSBlocked, s.Stats.Today.HTTPSInspected))
	b.WriteString(fmt.Sprintf("  排除应用: %d 个\n", s.AppExcludeCount))
	b.WriteString(fmt.Sprintf("  清理:     上次 %s，释放 %s\n", formatUnix(s.Cleanup.LastCleanupUnix), humanBytes(s.Cleanup.LastFreedBytes)))
	if s.Runtime.AppExcludePaused {
		b.WriteString("  排除应用已暂停透明过滤: 当前内核不支持按 UID 匹配\n")
	}
	if s.Runtime.AppExcludeError != "" {
		b.WriteString("  排除应用配置错误: " + s.Runtime.AppExcludeError + "\n")
	}
	if s.Runtime.FirewallError != "" {
		b.WriteString("  防火墙错误: " + s.Runtime.FirewallError + "\n")
	}
	return b.String()
}

func formatUnix(ts int64) string {
	if ts <= 0 {
		return "从未"
	}
	return time.Unix(ts, 0).Format("2006-01-02 15:04")
}
