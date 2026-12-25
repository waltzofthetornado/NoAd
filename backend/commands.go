package main

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func cmdConfig(args []string) int {
	if len(args) < 2 {
		printJSON(map[string]any{"ok": false, "error": "usage: config get <key> | config set <key> <value>"})
		return 1
	}
	dd := envDataDir()
	cfg := LoadConfig(dd)
	switch args[0] {
	case "get":
		v, ok := configValue(cfg, args[1])
		if !ok {
			printJSON(map[string]any{"ok": false, "error": "unknown key " + args[1]})
			return 1
		}
		printJSON(map[string]any{"ok": true, "key": args[1], "value": v})
		return 0
	case "set":
		if len(args) < 3 {
			printJSON(map[string]any{"ok": false, "error": "config set requires key and value"})
			return 1
		}
		if err := cfg.Apply(args[1], args[2]); err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		if err := SaveConfig(dd, cfg); err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{"ok": true, "config": cfg})
		return 0
	default:
		printJSON(map[string]any{"ok": false, "error": "unknown config action " + args[0]})
		return 1
	}
}

func configValue(c Config, key string) (any, bool) {
	switch key {
	case "enabled":
		return c.Enabled, true
	case "hosts_enabled":
		return c.HostsEnabled, true
	case "dns_enabled":
		return c.DNSEnabled, true
	case "vpn_compat":
		return c.VPNCompat, true
	case "cleanup_enabled":
		return c.CleanupEnabled, true
	case "cleanup_interval_hours":
		return c.CleanupIntervalHours, true
	case "hosts_auto_update":
		return c.HostsAutoUpdate, true
	case "hosts_update_interval_hours":
		return c.HostsUpdateIntervalHours, true
	case "dns_upstreams":
		return strings.Join(c.DNSUpstreams, " "), true
	}
	return nil, false
}

func backupWarnings(summary backupSummary) []string {
	warnings := []string{
		"导入会完整覆盖当前配置和规则；请先确认需要保留的设置。",
		"恢复过程不会联网下载规则集；已启用的外部规则集请在恢复后手动更新。",
	}
	if summary.Config.Enabled {
		warnings = append(warnings, "备份中的总开关为开启状态，恢复后可能立即启用过滤。")
	}
	if summary.EnabledSubscriptions > 0 {
		warnings = append(warnings, fmt.Sprintf("备份包含 %d 个已启用的规则集；本操作不会访问这些订阅地址。", summary.EnabledSubscriptions))
	}
	return warnings
}

// cmdDNSTest validates and probes candidate plain-DNS upstreams without saving
// any configuration. Each probe has its own deadline, so even eight silent
// endpoints finish in a bounded time.
func cmdDNSTest(args []string) int {
	if len(args) == 0 {
		printJSON(map[string]any{"ok": false, "error": "usage: dns test SERVER..."})
		return 1
	}
	normalized := make([]string, 0, len(args))
	seen := make(map[string]struct{}, len(args))
	for _, raw := range args {
		server, err := normalizeUpstream(raw)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": fmt.Sprintf("无效的 DNS 上游 %q: %v", raw, err)})
			return 1
		}
		if _, exists := seen[server]; exists {
			continue
		}
		seen[server] = struct{}{}
		normalized = append(normalized, server)
	}
	if len(normalized) == 0 || len(normalized) > 8 {
		printJSON(map[string]any{"ok": false, "error": "DNS 上游需要 1 到 8 个"})
		return 1
	}
	type probe struct {
		Server    string `json:"server"`
		Reachable bool   `json:"reachable"`
		LatencyMS int64  `json:"latency_ms"`
		Error     string `json:"error,omitempty"`
	}
	query, id := buildDNSQuery("example.com", 1)
	results := make([]probe, 0, len(normalized))
	reachable := 0
	for _, server := range normalized {
		start := time.Now()
		reply, err := exchangeRawDNSOne(
			context.Background(), query, upstreamEndpoint(server), "udp",
			time.Now().Add(upstreamProbeAttemptTimeout),
		)
		item := probe{Server: server}
		if err == nil {
			if len(reply) < 12 || binary.BigEndian.Uint16(reply[0:2]) != id || dnsFlags(reply)&0x8000 == 0 {
				err = fmt.Errorf("invalid DNS response")
			}
		}
		item.LatencyMS = time.Since(start).Milliseconds()
		if err != nil {
			item.Error = err.Error()
		} else {
			item.Reachable = true
			reachable++
		}
		results = append(results, item)
	}
	printJSON(map[string]any{"ok": true, "reachable": reachable, "results": results})
	return 0
}

func cmdBackup(args []string) int {
	if len(args) != 2 || (args[0] != "export" && args[0] != "preview" && args[0] != "import") {
		printJSON(map[string]any{"ok": false, "error": "usage: backup export FILE | backup preview FILE | backup import FILE"})
		return 1
	}
	dd := envDataDir()
	switch args[0] {
	case "export":
		doc, normalized, err := BuildBackup(dd)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "生成备份失败: " + err.Error()})
			return 1
		}
		raw, err := marshalBackup(doc)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "生成备份失败: " + err.Error()})
			return 1
		}
		if err := writeBackupFile(args[1], raw); err != nil {
			printJSON(map[string]any{"ok": false, "error": "写入备份失败: " + err.Error()})
			return 1
		}
		printJSON(map[string]any{
			"ok": true, "size": len(raw), "sha256": sha256Hex(raw), "summary": backupSummaryFor(normalized),
		})
		return 0
	case "preview":
		raw, err := readBackupFile(args[1])
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		normalized, err := ValidateBackup(raw)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		summary := backupSummaryFor(normalized)
		out := map[string]any{
			"ok": true, "incoming": summary, "warnings": backupWarnings(summary),
		}
		if current, err := CurrentBackupSummary(dd); err == nil {
			out["current"] = current
		} else {
			out["current_error"] = err.Error()
		}
		printJSON(out)
		return 0
	case "import":
		raw, err := readBackupFile(args[1])
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		normalized, result, err := RestoreBackup(dd, raw)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{
			"ok": true, "restored": true, "summary": backupSummaryFor(normalized), "hosts": result,
		})
		return 0
	}
	return 1
}

func cmdHosts(args []string) int {
	if len(args) == 0 {
		printJSON(map[string]any{"ok": false, "error": "usage: hosts build [--fetch]"})
		return 1
	}
	switch args[0] {
	case "build":
		fs := flag.NewFlagSet("hosts build", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		fetch := fs.Bool("fetch", false, "download configured remote sources")
		offline := fs.Bool("offline", false, "rebuild from local cache only")
		_ = fs.Parse(args[1:])
		if *fetch && *offline {
			printJSON(map[string]any{"ok": false, "error": "--fetch and --offline are mutually exclusive"})
			return 1
		}
		r, err := BuildHosts(envDataDir(), *fetch)
		printJSON(r)
		if err != nil {
			return 1
		}
		return 0
	case "count":
		dd := envDataDir()
		printJSON(map[string]any{"ok": true, "count": countHostsInFile(dataFile(dd, hostsFileName))})
		return 0
	default:
		printJSON(map[string]any{"ok": false, "error": "unknown hosts action " + args[0]})
		return 1
	}
}

func readLimitedFile(path string, limit int64) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s 不是普通文件", path)
	}
	if st.Size() > limit {
		return nil, fmt.Errorf("%s 超过 %d KiB 限制", filepath.Base(path), limit>>10)
	}
	return os.ReadFile(path)
}

func cmdRules(args []string) int {
	if len(args) == 0 {
		printJSON(map[string]any{"ok": false, "error": "usage: rules get | rules install --custom-hosts FILE --allowlist FILE"})
		return 1
	}
	dd := envDataDir()
	switch args[0] {
	case "get":
		out := map[string]any{"ok": true}
		for _, item := range []struct {
			key  string
			name string
		}{
			{"custom_hosts", customHostsFileName},
			{"allowlist", allowlistFileName},
		} {
			b, err := os.ReadFile(dataFile(dd, item.name))
			if err == nil {
				out[item.key] = string(b)
			} else {
				out[item.key] = ""
			}
		}
		printJSON(out)
		return 0
	case "install":
		fs := flag.NewFlagSet("rules install", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		customPath := fs.String("custom-hosts", "", "temp file with custom hosts rules")
		allowPath := fs.String("allowlist", "", "temp file with allowlist domains")
		if err := fs.Parse(args[1:]); err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		if *customPath == "" || *allowPath == "" {
			printJSON(map[string]any{"ok": false, "error": "rules install requires --custom-hosts and --allowlist"})
			return 1
		}
		const maxRulesFile = 2 << 20
		customData, err := readLimitedFile(*customPath, maxRulesFile)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "读取 Hosts 规则失败: " + err.Error()})
			return 1
		}
		allowData, err := readLimitedFile(*allowPath, maxRulesFile)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "读取白名单失败: " + err.Error()})
			return 1
		}
		hostsDomains, err := ParseHostsStrict(customData)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "Hosts 规则: " + err.Error()})
			return 1
		}
		allowDomains, err := ParseAllowlistStrict(allowData)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "白名单: " + err.Error()})
			return 1
		}
		var result HostsBuildResult
		buildErr := withFileLock(dataFile(dd, filepath.Join("state", "hosts.lock")), func() error {
			if err := atomicWrite(dataFile(dd, customHostsFileName), customData, 0600); err != nil {
				return err
			}
			if err := atomicWrite(dataFile(dd, allowlistFileName), allowData, 0600); err != nil {
				return err
			}
			var err error
			result, err = buildHostsLocked(dd, false)
			return err
		})
		out := map[string]any{
			"ok":           buildErr == nil,
			"custom_hosts": len(hostsDomains),
			"allowlist":    len(allowDomains),
			"hosts":        result,
		}
		if buildErr != nil {
			if buildErr == errBusy {
				out["error"] = "规则正在自动更新，请稍后重试"
			} else {
				out["error"] = buildErr.Error()
			}
			printJSON(out)
			return 1
		}
		printJSON(out)
		return 0
	default:
		printJSON(map[string]any{"ok": false, "error": "unknown rules action " + args[0]})
		return 1
	}
}

func cmdClean(args []string) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dryRun := fs.Bool("dry-run", false, "do not delete anything")
	human := fs.Bool("human", false, "print a short human-readable summary")
	_ = fs.Parse(args)
	res, err := RunCleanup(envDataDir(), *dryRun)
	if *human {
		if res.Human != "" {
			fmt.Println(res.Human)
		} else if err != nil {
			fmt.Println("清理失败：" + err.Error())
		}
		if err != nil {
			return 1
		}
		return 0
	}
	printJSON(res)
	if err != nil {
		return 1
	}
	return 0
}

func cmdFirewall(args []string) int {
	if len(args) > 0 && args[0] == "cleanup" {
		if err := NewFirewall().Cleanup(); err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{"ok": true})
		return 0
	}
	printJSON(map[string]any{"ok": false, "error": "usage: firewall cleanup"})
	return 1
}
