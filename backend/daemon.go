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
	UpdatedAt          int64    `json:"updated_at"`
	DaemonPID          int      `json:"daemon_pid"`
	DNSActive          bool     `json:"dns_active"`
	HTTPSActive        bool     `json:"https_active"`
	HTTPSModeEffective string   `json:"https_mode_effective"`
	HTTPSModeConfig    string   `json:"https_mode_config"`
	VPNActive          bool     `json:"vpn_active,omitempty"`
	VPNPaused          bool     `json:"vpn_paused,omitempty"`
	VPNPackage         string   `json:"vpn_package,omitempty"`
	VPNInterfaces      []string `json:"vpn_interfaces,omitempty"`
	AppExcludePaused   bool     `json:"app_exclude_paused,omitempty"`
	AppExcludeError    string   `json:"app_exclude_error,omitempty"`
	FirewallOK         bool     `json:"firewall_ok"`
	FirewallError      string   `json:"firewall_error,omitempty"`
	DNSError           string   `json:"dns_error,omitempty"`
	HTTPSError         string   `json:"https_error,omitempty"`
	HostsError         string   `json:"hosts_error,omitempty"`
	CAError            string   `json:"ca_error,omitempty"`
	URLRulesError      string   `json:"url_rules_error,omitempty"`
}

func runtimePath(dataDir string) string {
	return filepath.Join(dataDir, "state", "runtime.json")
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
	if _, err := ensureCA(dd); err != nil {
		log.Printf("ensure CA: %v", err)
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

	rt := RuntimeState{DaemonPID: os.Getpid(), HTTPSModeConfig: "off", HTTPSModeEffective: "off"}
	writeRuntime(dd, rt)

	started := time.Now()
	lastNetSig := ""
	var dnsSrv *DNSServer
	var proxy *ProxyEngine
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
		if proxy != nil {
			proxy.Close()
			proxy = nil
		}
		// Never leave redirects aimed at a half-reconfigured or stopped local
		// listener. In particular, the pre-firewall self-test below can return
		// before a new rule set is installed.
		_ = fw.Cleanup()

		rt = RuntimeState{
			DaemonPID:          os.Getpid(),
			HTTPSModeConfig:    cfg.HTTPSMode,
			HTTPSModeEffective: "off",
			FirewallOK:         false,
		}
		if vpn.Active {
			rt.VPNActive = true
			rt.VPNPackage = vpn.Package
			rt.VPNInterfaces = append([]string(nil), vpn.Interfaces...)
		}
		if appEx.Error != "" {
			rt.AppExcludeError = appEx.Error
		} else if len(appEx.Packages) > 0 && len(appEx.UIDs) == 0 {
			rt.AppExcludeError = "排除应用尚未解析到 UID，无法为它们绕过 DNS/HTTPS 透明过滤"
		}
		// Make sure CA and hosts state follow configuration. These helpers are
		// idempotent and are also called from post-fs-data.sh.
		if out, err := runMountsHelper(dd, "apply-hosts"); err != nil {
			rt.HostsError = strings.TrimSpace(out + " " + err.Error())
		}
		if out, err := runMountsHelper(dd, "apply-ca"); err != nil {
			rt.CAError = strings.TrimSpace(out + " " + err.Error())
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

		hostSet, hostErr := loadHostSet(dd)
		if hostErr != nil {
			rt.HTTPSError = "规则文件不可用: " + hostErr.Error()
			rt.DNSError = "规则文件不可用: " + hostErr.Error()
			_ = fw.Apply(FirewallSpec{})
			writeRuntime(dd, rt)
			return
		}
		rules, urlErr := loadURLRulesFile(dataFile(dd, urlRulesFileName))
		if urlErr != nil {
			rt.URLRulesError = urlErr.Error()
			rules = &URLRuleSet{}
		}
		bypass := loadBypassFile(dd)

		effective := cfg.HTTPSMode
		var ca *CertAuthority
		if effective == "mitm" {
			info := loadCAInfo(dd)
			if !info.Trusted {
				rt.HTTPSError = "CA 证书尚未系统生效，已临时降级为域名拦截；请重启设备"
				effective = "sni"
			} else {
				var err error
				ca, err = loadCertAuthority(dd)
				if err != nil {
					rt.HTTPSError = "加载 CA 失败，已临时降级为域名拦截: " + err.Error()
					effective = "sni"
					ca = nil
				}
			}
		}

		wantRedirect := cfg.DNSEnabled || effective != "off"
		vpnBypass := false
		if wantRedirect && cfg.VPNCompat && vpn.Active {
			vpnBypass = vpn.Package != "" && len(vpn.UIDs) > 0 && fw.ownerMatchSupported()
			if !vpnBypass {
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
				log.Printf("VPN/加速器已启用，暂停透明过滤（pkg=%q uids=%v ifaces=%v）", vpn.Package, vpn.UIDs, vpn.Interfaces)
				return
			}
		}
		var excludeBypassUIDs []int
		if wantRedirect && appEx.Error == "" && len(appEx.Packages) > 0 {
			if !fw.ownerMatchSupported() {
				rt.AppExcludePaused = true
				if err := fw.Apply(FirewallSpec{}); err != nil {
					rt.FirewallError = err.Error()
					rt.FirewallOK = false
				} else {
					rt.FirewallOK = true
				}
				writeRuntime(dd, rt)
				log.Printf("当前内核不支持按 UID 匹配，无法排除应用，暂停透明过滤（apps=%d）", len(appEx.Packages))
				return
			}
			excludeBypassUIDs = append([]int(nil), appEx.UIDs...)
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
		httpsStarted := false
		if effective != "off" {
			eng, err := startProxyEngine(effective, cfg, hostSet, rules, bypass, stats, ca, ruleLog, dd)
			if err != nil {
				rt.HTTPSError = err.Error()
				effective = "off"
			} else {
				proxy = eng
				httpsStarted = true
			}
		}
		rt.DNSActive = dnsStarted
		rt.HTTPSActive = httpsStarted
		rt.HTTPSModeEffective = effective

		// Safety net 1: before installing any redirects, prove that marked
		// upstream sockets can still reach the internet. If not (offline, or a
		// routing policy that dislikes the fwmark), leave redirects off.
		redirectWanted := dnsStarted || httpsStarted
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
			DNS: dnsStarted, HTTPS: httpsStarted,
			DNS4: dnsStarted, DNS6: dnsStarted,
			HTTPS4: httpsStarted, HTTPS6: httpsStarted,
		}
		if vpnBypass {
			spec.VPNUIDs = append([]int(nil), vpn.UIDs...)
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
		// own upstream queries loop and take down DNS/HTTPS for the device.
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
		log.Printf("reconcile: dns=%v https=%v(%s) firewall=%v hostsErr=%q caErr=%q", dnsStarted, httpsStarted, effective, rt.FirewallOK, rt.HostsError, rt.CAError)
	}

	shutdown := func() {
		if dnsSrv != nil {
			dnsSrv.Close()
		}
		if proxy != nil {
			proxy.Close()
		}
		_ = fw.Cleanup()
		_ = stats.SaveIfDirty()
		rt.DNSActive = false
		rt.HTTPSActive = false
		rt.VPNActive = false
		rt.VPNPaused = false
		rt.VPNPackage = ""
		rt.VPNInterfaces = nil
		rt.AppExcludePaused = false
		rt.AppExcludeError = ""
		rt.FirewallOK = false
		rt.HTTPSModeEffective = "off"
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
		if proxy != nil && proxy.Err() != nil {
			rt.HTTPSError = proxy.Err().Error()
			reconcile(true)
		}

		if !nextRetry.IsZero() && now.After(nextRetry) {
			nextRetry = time.Time{}
			reconcile(true)
		}
		if (!nextRetry.IsZero() || rt.FirewallError != "" || rt.DNSError != "" || rt.HTTPSError != "" || rt.HostsError != "" || rt.CAError != "") && cfg.Enabled {
			if nextRetry.IsZero() {
				nextRetry = now.Add(30 * time.Second)
			}
		} else if rt.FirewallError == "" && rt.DNSError == "" && rt.HTTPSError == "" && rt.HostsError == "" && rt.CAError == "" {
			nextRetry = time.Time{}
		}

		// Detect hosts/rules/config changes and reconcile.
		reconcile(false)

		// Runtime safety watchdog: a network switch can change policy routing
		// in ways a boot-time check cannot predict. If our marked upstream path
		// stops working while redirects are active, take the redirects down
		// before the user experiences broken DNS/HTTPS. The normal retry loop
		// will re-enable filtering once connectivity is healthy again.
		if now.Sub(lastWatchdog) >= 60*time.Second {
			lastWatchdog = now
			if rt.FirewallOK && cfg.Enabled && (rt.DNSActive || rt.HTTPSActive) {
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

func loadBypassFile(dataDir string) []string {
	b, err := os.ReadFile(dataFile(dataDir, bypassFileName))
	if err != nil {
		return nil
	}
	return ParseBypassData(b)
}

func computeNetSignature(dataDir string, cfg Config, vpn VPNInfo, appExcludeSig string) string {
	var b strings.Builder
	b.WriteString(Version)
	b.WriteByte('|')
	b.WriteString(boolInt(cfg.Enabled))
	b.WriteString(boolInt(cfg.HostsEnabled))
	b.WriteString(boolInt(cfg.DNSEnabled))
	b.WriteString(cfg.HTTPSMode)
	b.WriteString("|")
	b.WriteString(strings.Join(cfg.DNSUpstreams, " "))
	b.WriteByte('|')
	b.WriteString(boolInt(cfg.VPNCompat))
	b.WriteByte('|')
	b.WriteString(vpn.Signature())
	b.WriteByte('|')
	b.WriteString(appExcludeSig)
	for _, name := range []string{
		hostsFileName, allowlistFileName, allowGeneratedFileName, urlRulesFileName, bypassFileName,
		filepath.Join("certs", "ca.crt"),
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
