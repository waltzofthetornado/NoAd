package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	case "https_mode":
		return c.HTTPSMode, true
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
		printJSON(map[string]any{"ok": false, "error": "usage: rules get | rules install ..."})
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
			{"url_rules", urlRulesFileName},
			{"bypass", bypassFileName},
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
		urlPath := fs.String("url-rules", "", "temp file with URL rules")
		bypassPath := fs.String("bypass", "", "temp file with HTTPS bypass domains")
		if err := fs.Parse(args[1:]); err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		if *customPath == "" || *allowPath == "" || *urlPath == "" || *bypassPath == "" {
			printJSON(map[string]any{"ok": false, "error": "rules install requires --custom-hosts, --allowlist, --url-rules and --bypass"})
			return 1
		}
		const maxRulesFile = 2 << 20
		readAll := func(p string) ([]byte, error) {
			return readLimitedFile(p, maxRulesFile)
		}
		customData, err := readAll(*customPath)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "读取 Hosts 规则失败: " + err.Error()})
			return 1
		}
		allowData, err := readAll(*allowPath)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "读取白名单失败: " + err.Error()})
			return 1
		}
		urlData, err := readAll(*urlPath)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "读取 URL 规则失败: " + err.Error()})
			return 1
		}
		bypassData, err := readAll(*bypassPath)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "读取 CDN 绕过列表失败: " + err.Error()})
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
		urlRules, err := ParseURLRulesData(urlData)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "URL 规则: " + err.Error()})
			return 1
		}
		bypassDomains, err := ParseBypassStrict(bypassData)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "解密绕过: " + err.Error()})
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
			if err := atomicWrite(dataFile(dd, urlRulesFileName), urlData, 0600); err != nil {
				return err
			}
			if err := atomicWrite(dataFile(dd, bypassFileName), bypassData, 0600); err != nil {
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
			"url_rules":    len(urlRules),
			"bypass":       len(bypassDomains),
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

func cmdCA(args []string) int {
	if len(args) == 0 {
		printJSON(map[string]any{"ok": false, "error": "usage: ca init | ca info | ca export --dest <path>"})
		return 1
	}
	dd := envDataDir()
	switch args[0] {
	case "init":
		info, err := ensureCA(dd)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{"ok": true, "ca": info})
		return 0
	case "info":
		printJSON(map[string]any{"ok": true, "ca": loadCAInfo(dd)})
		return 0
	case "export":
		fs := flag.NewFlagSet("ca export", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		dest := fs.String("dest", "/sdcard/Download/NoAd-CA.crt", "destination PEM path")
		if err := fs.Parse(args[1:]); err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		res, err := exportCA(dd, *dest)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(res)
		return 0
	default:
		printJSON(map[string]any{"ok": false, "error": "unknown ca action " + args[0]})
		return 1
	}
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
