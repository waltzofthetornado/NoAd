package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// daemonExitAlreadyRunning tells service.sh that another NoAd daemon owns the
// single-instance lock. The caller must exit without touching the active
// daemon's PID, runtime state, or firewall rules.
const daemonExitAlreadyRunning = 76

type RuntimeState struct {
	UpdatedAt        int64    `json:"updated_at"`
	DaemonPID        int      `json:"daemon_pid"`
	DNSActive        bool     `json:"dns_active"`
	VPNActive        bool     `json:"vpn_active,omitempty"`
	VPNPaused        bool     `json:"vpn_paused,omitempty"`
	VPNPackage       string   `json:"vpn_package,omitempty"`
	VPNInterfaces    []string `json:"vpn_interfaces,omitempty"`
	AppExcludePaused bool     `json:"app_exclude_paused,omitempty"`
	AppExcludeError  string   `json:"app_exclude_error,omitempty"`
	FirewallOK       bool     `json:"firewall_ok"`
	FirewallError    string   `json:"firewall_error,omitempty"`
	DNSError         string   `json:"dns_error,omitempty"`
	HostsError       string   `json:"hosts_error,omitempty"`
}

func runtimePath(dataDir string) string {
	return filepath.Join(dataDir, "state", "runtime.json")
}

func appExcludeConfigured(appEx appExcludeState) bool {
	// An unreadable/malformed exclusion configuration is also treated as
	// configured: enabling global hosts blocking in that state could break the
	// apps the user intended to exclude.
	return appEx.Error != "" || len(appEx.Packages) > 0
}

func writeRuntime(dataDir string, rt RuntimeState) {
	rt.UpdatedAt = time.Now().Unix()
	_ = writeJSONAtomic(runtimePath(dataDir), rt, 0600)
}

func removeDaemonPIDIfOwn(dataDir string, pid int) {
	path := filepath.Join(dataDir, "run", "daemon.pid")
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if strings.TrimSpace(string(b)) != strconv.Itoa(pid) {
		return
	}
	_ = os.Remove(path)
}

type daemonJobResult struct {
	kind     string
	hosts    HostsBuildResult
	hostsErr error
	clean    CleanResult
	cleanErr error
}

func cmdDaemon(args []string) int {
	// Recover from any panic to prevent service.sh from entering crash loop
	defer func() {
		if r := recover(); r != nil {
			appendLog("", "daemon.log", "!!! PANIC RECOVERED: %v", r)
			appendLog("", "daemon.log", "!!! STACK TRACE:\n%s", debug.Stack())
			log.Fatalf("PANIC: %v", r)
		}
	}()

	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	dataDir := fs.String("data-dir", envDataDir(), "NoAd data directory")
	_ = fs.String("module-dir", envModuleDir(), "NoAd module directory")
	_ = fs.Parse(args)
	dd := *dataDir
	log.SetFlags(log.Ldate | log.Ltime)
	log.SetPrefix("noad: ")

	if err := ensureDirs(dd); err != nil {
		log.Printf("ensure dirs: %v", err)
		return 1
	}
	lockFile, lockErr := acquireDaemonLock(filepath.Join(dd, "run", "daemon.lock"))
	if lockErr != nil {
		if errors.Is(lockErr, errBusy) {
			log.Printf("另一个 NoAd 后台实例已在运行，拒绝重复启动")
			return daemonExitAlreadyRunning
		}
		log.Printf("获取后台实例锁失败: %v", lockErr)
		return 1
	}
	defer lockFile.Close()
	if !fileExists(configPath(dd)) {
		if err := SaveConfig(dd, defaultConfig()); err != nil {
			log.Printf("write default config: %v", err)
		}
	}
	if !fileExists(dataFile(dd, hostsFileName)) {
		if r, err := BuildHosts(dd, false); err != nil {
			log.Printf("initial hosts build failed: %v (%s)", err, r.Error)
		}
	}
	_ = os.WriteFile(filepath.Join(dd, "run", "daemon.pid"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0644)
	defer removeDaemonPIDIfOwn(dd, os.Getpid())

	stats := NewStats(dd)
	ruleLog, err := newRuleMatchLogger(dd)
	if err != nil {
		log.Printf("初始化规则命中日志失败: %v", err)
	} else {
		defer ruleLog.Close()
	}
	fw := NewFirewall()
	vpnDet := newVPNDetector()
	appDet := newAppExcludeDetector()
	// Remove chains left over by a previous crash before starting. If this
	// fails the apply step below retries and records the error for the app.
	if err := fw.Cleanup(); err != nil {
		log.Printf("initial firewall cleanup: %v", err)
	}

	rt := RuntimeState{DaemonPID: os.Getpid()}
	writeRuntime(dd, rt)

	started := time.Now()
	lastNetSig := ""
	var dnsSrv *DNSServer
	lastStatsSave := time.Time{}
	lastCleanupCheck := time.Time{}
	lastUpdateCheck := time.Time{}
	lastWatchdog := time.Time{}
	nextRetry := time.Time{}
	var nextUpdateAttempt time.Time
	updatingHosts := false
	cleaning := false
	bgCh := make(chan daemonJobResult, 4)
	reconcile := func(force bool) {
		cfg := LoadConfig(dd)
		var vpn VPNInfo
		if cfg.Enabled && cfg.VPNCompat {
			vpn = vpnDet.Detect()
		}
		var appEx appExcludeState
		if cfg.Enabled {
			appEx = appDet.Detect(dd)
		}
		netSig := computeNetSignature(dd, cfg, vpn, appEx.Signature)
		if !force && netSig == lastNetSig {
			return
		}
		lastNetSig = netSig

		if dnsSrv != nil {
			dnsSrv.Close()
			dnsSrv = nil
		}
		// Never leave redirects aimed at a half-reconfigured or stopped local
		// listener. In particular, the pre-firewall self-test below can return
		// before a new rule set is installed.
		if err := fw.Cleanup(); err != nil {
			log.Printf("reconcile pre-cleanup: %v", err)
		}

		rt = RuntimeState{DaemonPID: os.Getpid(), FirewallOK: false}
		if vpn.Active {
			rt.VPNActive = true
			rt.VPNPackage = vpn.Package
			rt.VPNInterfaces = append([]string(nil), vpn.Interfaces...)
		}
		if appEx.Error != "" {
			rt.AppExcludeError = appEx.Error
		} else if len(appEx.Packages) > 0 && len(appEx.UIDs) == 0 {
			rt.AppExcludeError = "排除应用尚未解析到 UID，无法为它们绕过 DNS 透明过滤"
		}

		vpnPaused := cfg.Enabled && cfg.VPNCompat && vpn.Active
		exclusionsActive := cfg.Enabled && appExcludeConfigured(appEx)
		hostsNeutral := desiredHostsNeutral(cfg.Enabled, cfg.VPNCompat, vpn, appExcludeConfigured(appEx))
		flagErr := setHostsNeutral(dd, hostsNeutral)
		if flagErr != nil {
			rt.HostsError = "设置 hosts 中性状态失败: " + flagErr.Error()
		}
		// Make sure hosts state follows configuration. The helper is idempotent
		// and is also called from post-fs-data.sh. The flag must already exist
		// when called: mounts.sh then selects hosts.clean instead of blocked
		// hosts. If a neutral switch fails, leave every DNS redirect down until
		// a later retry makes the safe hosts state effective.
		if flagErr == nil || !hostsNeutral {
			if out, err := runMountsHelper(dd, "apply-hosts"); err != nil {
				rt.HostsError = strings.TrimSpace(out + " " + err.Error())
			}
		}
		if hostsNeutral && rt.HostsError != "" {
			err := fw.Apply(FirewallSpec{})
			if err != nil {
				rt.FirewallError = err.Error()
			} else {
				rt.FirewallOK = true
			}
			writeRuntime(dd, rt)
			log.Printf("无法切换到干净 hosts，已暂停全部过滤（hostsErr=%q firewallErr=%q）", rt.HostsError, rt.FirewallError)
			return
		}
		if !cfg.Enabled {
			if err := fw.Apply(FirewallSpec{}); err != nil {
				rt.FirewallError = err.Error()
			} else {
				rt.FirewallOK = true
			}
			writeRuntime(dd, rt)
			log.Printf("保护已关闭（hosts 已恢复为系统干净文件）")
			return
		}

		if vpnPaused {
			// VPNCompat suspends NoAd completely while a VPN/accelerator is
			// active: DNS is already closed and its redirects were cleaned
			// above, and mounts.sh has switched hosts to the clean file. Do not
			// fall through to the UID-owner bypass path: that only avoided the
			// VPN's own sockets and still broke DNS for all other apps.
			rt.VPNPaused = true
			rt.VPNPackage = vpn.Package
			rt.VPNInterfaces = append([]string(nil), vpn.Interfaces...)
			if err := fw.Apply(FirewallSpec{}); err != nil {
				rt.FirewallError = err.Error()
				rt.FirewallOK = false
			} else {
				rt.FirewallOK = true
			}
			writeRuntime(dd, rt)
			log.Printf("VPN/加速器已启用，完整暂停 NoAd（hosts 使用干净文件，已关闭本地 DNS 并清除重定向；pkg=%q uids=%v ifaces=%v）", vpn.Package, vpn.UIDs, vpn.Interfaces)
			return
		}

		hostSet, hostErr := loadHostSet(dd)
		if hostErr != nil {
			rt.DNSError = "规则文件不可用: " + hostErr.Error()
			_ = fw.Apply(FirewallSpec{})
			writeRuntime(dd, rt)
			return
		}

		var excludeBypassUIDs []int
		if cfg.DNSEnabled && exclusionsActive {
			// Exclusion is implemented by skipping the redirect for the
			// excluded UIDs, so normal apps remain filtered at DNS level. If
			// those UIDs cannot be resolved or owner match is unsupported,
			// pause interception rather than silently breaking excluded apps.
			ownerOK := false
			if appEx.Error == "" && len(appEx.Packages) > 0 && len(appEx.UIDs) > 0 {
				ownerOK = fw.ownerMatchSupported()
			}
			if reason := appExcludePauseReason(appEx.Packages, appEx.UIDs, appEx.Error, ownerOK); reason != "" {
				rt.AppExcludePaused = true
				if err := fw.Apply(FirewallSpec{}); err != nil {
					rt.FirewallError = err.Error()
					rt.FirewallOK = false
				} else {
					rt.FirewallOK = true
				}
				writeRuntime(dd, rt)
				log.Printf("排除应用无法安全绕过，已暂停透明 DNS 过滤（hosts 保持干净；%s）", reason)
				return
			}
			excludeBypassUIDs = append([]int(nil), appEx.UIDs...)
			log.Printf("排除应用已启用：hosts 使用干净文件；DNS 过滤对普通应用生效并跳过 UID %v（apps=%v）", excludeBypassUIDs, appEx.Packages)
		}

		dnsStarted := false
		if cfg.DNSEnabled {
			srv, err := startDNSServer(cfg, hostSet, stats, ruleLog)
			if err != nil {
				rt.DNSError = err.Error()
			} else {
				dnsSrv = srv
				dnsStarted = true
			}
		}
		rt.DNSActive = dnsStarted

		// Safety net 1: before installing any redirects, prove that marked
		// upstream sockets can still reach the internet. If not (offline, or a
		// routing policy that dislikes the fwmark), leave redirects off.
		redirectWanted := dnsStarted
		if redirectWanted {
			if err := testMarkedUpstream(cfg); err != nil {
				rt.FirewallError = "网络自检未通过，重定向暂未启用：" + err.Error()
				rt.FirewallOK = false
				writeRuntime(dd, rt)
				log.Printf("pre-firewall self-test failed: %v", err)
				return
			}
		}
		spec := FirewallSpec{
			DNS: dnsStarted, DNS4: dnsStarted, DNS6: dnsStarted && dnsSrv != nil && dnsSrv.IPv6Ready(),
		}
		spec.ExcludedUIDs = excludeBypassUIDs
		if err := fw.Apply(spec); err != nil {
			rt.FirewallError = err.Error()
			rt.FirewallOK = false
		} else {
			rt.FirewallOK = true
		}
		// Safety net 2: after installing redirects, verify the marked bypass
		// still works. Without this, a missed bypass rule would make even our
		// own upstream queries loop and take down DNS for the device.
		if rt.FirewallOK && redirectWanted {
			var selftestErr error
			if err := testMarkedUpstream(cfg); err != nil {
				selftestErr = err
			} else if dnsStarted {
				selftestErr = testLocalDNSRedirect(cfg)
			}
			if selftestErr != nil {
				_ = fw.Apply(FirewallSpec{})
				rt.FirewallOK = false
				rt.FirewallError = "网络自检未通过，已临时停用重定向以避免断网：" + selftestErr.Error()
				log.Printf("post-firewall self-test failed: %v", selftestErr)
			}
		}
		writeRuntime(dd, rt)
		log.Printf("reconcile: dns=%v firewall=%v hostsErr=%q", dnsStarted, rt.FirewallOK, rt.HostsError)
	}

	shutdown := func() {
		if dnsSrv != nil {
			dnsSrv.Close()
		}
		_ = fw.Cleanup()
		_ = stats.SaveIfDirty()
		rt.DNSActive = false
		rt.VPNActive = false
		rt.VPNPaused = false
		rt.VPNPackage = ""
		rt.VPNInterfaces = nil
		rt.AppExcludePaused = false
		rt.AppExcludeError = ""
		rt.FirewallOK = false
		writeRuntime(dd, rt)
		removeDaemonPIDIfOwn(dd, os.Getpid())
	}

	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer signal.Stop(sigCh)

	// Initial reconcile. It also creates/refreshes helper-mount state before
	// any traffic is redirected.
	reconcile(true)

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case sig := <-sigCh:
			if sig == syscall.SIGHUP {
				reconcile(true)
				continue
			}
			shutdown()
			return 0
		case res := <-bgCh:
			if res.kind == "hosts" {
				updatingHosts = false
				if res.hostsErr != nil {
					log.Printf("自动更新规则失败: %v", res.hostsErr)
					nextUpdateAttempt = time.Now().Add(6 * time.Hour)
				} else {
					log.Printf("自动更新规则成功: %d 个域名", res.hosts.Domains)
					nextUpdateAttempt = time.Time{}
					reconcile(false)
				}
			}
			if res.kind == "clean" {
				cleaning = false
				if res.cleanErr != nil {
					log.Printf("定时清理失败: %v", res.cleanErr)
				} else {
					log.Printf("定时清理: %s", res.clean.Human)
				}
			}
		case <-ticker.C:
		}

		cfg := LoadConfig(dd)
		now := time.Now()

		// Detect component death/fatal errors.
		if dnsSrv != nil && dnsSrv.Err() != nil {
			rt.DNSError = dnsSrv.Err().Error()
			reconcile(true)
		}
		if !nextRetry.IsZero() && now.After(nextRetry) {
			nextRetry = time.Time{}
			reconcile(true)
		}
		if (!nextRetry.IsZero() || rt.FirewallError != "" || rt.DNSError != "" || rt.HostsError != "") && cfg.Enabled {
			if nextRetry.IsZero() {
				nextRetry = now.Add(30 * time.Second)
			}
		} else if rt.FirewallError == "" && rt.DNSError == "" && rt.HostsError == "" {
			nextRetry = time.Time{}
		}

		// Detect hosts/rules/config changes and reconcile.
		reconcile(false)

		// Runtime safety watchdog: a network switch can change policy routing
		// in ways a boot-time check cannot predict. If our marked upstream path
		// stops working while redirects are active, take the redirects down
		// before the user experiences broken DNS. The normal retry loop
		// will re-enable filtering once connectivity is healthy again.
		if now.Sub(lastWatchdog) >= 60*time.Second {
			lastWatchdog = now
			if rt.FirewallOK && cfg.Enabled && rt.DNSActive {
				var selftestErr error
				if err := testMarkedUpstream(cfg); err != nil {
					selftestErr = err
				} else if rt.DNSActive {
					selftestErr = testLocalDNSRedirect(cfg)
				}
				if selftestErr != nil {
					_ = fw.Apply(FirewallSpec{})
					rt.FirewallOK = false
					rt.FirewallError = "网络变化后自检未通过，已临时停用重定向：" + selftestErr.Error()
					writeRuntime(dd, rt)
					log.Printf("watchdog self-test failed: %v", selftestErr)
				}
			}
		}

		if now.Sub(lastStatsSave) >= 3*time.Second {
			lastStatsSave = now
			_ = stats.SaveIfDirty()
		}

		// Cache cleanup scheduler. It checks every 30 seconds and uses a
		// persistent timestamp so frequent reboots still result in one cleanup
		// per configured interval (24 hours by default).
		if now.Sub(lastCleanupCheck) >= 30*time.Second {
			lastCleanupCheck = now
			if cfg.Enabled && cfg.CleanupEnabled && !cleaning {
				state := loadCleanupState(dd)
				due := state.LastCleanupUnix == 0 || now.Unix()-state.LastCleanupUnix >= int64(cfg.CleanupIntervalHours)*3600
				if due {
					cleaning = true
					go func() {
						r, err := RunCleanup(dd, false)
						bgCh <- daemonJobResult{kind: "clean", clean: r, cleanErr: err}
					}()
				}
			}
		}

		// Rule auto-update scheduler.
		if now.Sub(lastUpdateCheck) >= 30*time.Second {
			lastUpdateCheck = now
			if cfg.Enabled && cfg.HostsAutoUpdate && !updatingHosts && now.Sub(started) > 45*time.Second && now.After(nextUpdateAttempt) {
				meta := loadHostsMeta(dd)
				interval := int64(cfg.HostsUpdateIntervalHours) * 3600
				due := meta.LastUpdateUnix == 0 || now.Unix()-meta.LastUpdateUnix >= interval
				if due {
					updatingHosts = true
					go func() {
						r, err := BuildHosts(dd, true)
						bgCh <- daemonJobResult{kind: "hosts", hosts: r, hostsErr: err}
					}()
				}
			}
		}
	}
}

func computeNetSignature(dataDir string, cfg Config, vpn VPNInfo, appExcludeSig string) string {
	var b strings.Builder
	b.WriteString(Version)
	b.WriteByte('|')
	b.WriteString(boolInt(cfg.Enabled))
	b.WriteString(boolInt(cfg.HostsEnabled))
	b.WriteString(boolInt(cfg.DNSEnabled))
	b.WriteString(strings.Join(cfg.DNSUpstreams, " "))
	b.WriteByte('|')
	b.WriteString(boolInt(cfg.VPNCompat))
	b.WriteByte('|')
	b.WriteString(vpn.Signature())
	b.WriteByte('|')
	b.WriteString(appExcludeSig)
	for _, name := range []string{
		hostsFileName, allowlistFileName, allowGeneratedFileName,
	} {
		b.WriteByte('|')
		b.WriteString(fileSignature(dataFile(dataDir, name)))
	}
	return b.String()
}

func runMountsHelper(dataDir, action string) (string, error) {
	script := filepath.Join(dataDir, "scripts", "mounts.sh")
	if !fileExists(script) {
		return "", fmt.Errorf("缺少挂载脚本 %s", script)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/system/bin/sh", script, action)
	cmd.Env = append(os.Environ(), "NOAD_DATA_DIR="+dataDir)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
