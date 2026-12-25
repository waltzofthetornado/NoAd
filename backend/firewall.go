package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	noadNATChain       = "NOAD_OUT"
	noadFilterChain    = "NOAD_FILTER"
	noadOwnerTestChain = "NOAD_OWNER_TEST"
)

// hostsNeutralFlagPath is a small persistent override understood by mounts.sh.
// Its presence makes mounts.sh bind the clean hosts file regardless of
// hosts_enabled. It is written before mounts.sh runs and removed only after
// neither VPN compatibility nor app exclusion requests clean hosts.
func hostsNeutralFlagPath(dataDir string) string {
	return filepath.Join(dataDir, "state", "hosts-neutral")
}

func setHostsNeutral(dataDir string, neutral bool) error {
	path := hostsNeutralFlagPath(dataDir)
	if !neutral {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("1\n"), 0600)
}

// desiredHostsNeutral decides whether the system hosts file must stop carrying
// blocking entries while DNS policy takes over. It deliberately takes only the
// booleans needed from Config/appExcludeState so this policy is platform-neutral
// and unit-testable without Android/Linux dependencies.
func desiredHostsNeutral(enabled, vpnCompat bool, vpn VPNInfo, exclusionConfigured bool) bool {
	if !enabled {
		return false
	}
	return (vpnCompat && vpn.Active) || exclusionConfigured
}

// appExcludePauseReason returns why app exclusion cannot safely run DNS
// interception, or "" when UID-based bypass is available. When interception is
// paused, mounts.sh still uses the neutral hosts file so excluded apps keep
// working; normal apps simply have no DNS filtering until the condition clears.
func appExcludePauseReason(packages []string, uids []int, configErr string, ownerOK bool) string {
	if configErr != "" {
		return "排除应用配置不可用: " + configErr
	}
	if len(packages) == 0 {
		return ""
	}
	if len(uids) == 0 {
		return "排除应用尚未解析到 UID，无法为它们绕过 DNS 透明过滤"
	}
	if !ownerOK {
		return "当前内核不支持按 UID 匹配，无法排除应用"
	}
	return ""
}

type FirewallSpec struct {
	VPNUIDs      []int
	ExcludedUIDs []int
	DNS          bool
	DNS4         bool
	DNS6         bool
}

type firewallFamily struct {
	name string
	v6   bool
	bin  string
	// run overrides exec for unit tests. Production families leave it nil.
	run func(args ...string) (string, error)
}

type Firewall struct {
	v4           *firewallFamily
	v6           *firewallFamily
	ownerMu      sync.Mutex
	ownerOK      bool
	ownerChecked time.Time
}

func findSystemBinary(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	for _, p := range []string{
		"/system/bin/iptables", "/system/bin/ip6tables",
		"/vendor/bin/iptables", "/vendor/bin/ip6tables",
		"/data/adb/magisk/iptables", "/data/adb/magisk/ip6tables",
	} {
		for _, name := range names {
			if strings.HasSuffix(p, "/"+name) {
				if _, err := exec.LookPath(p); err == nil {
					return p
				}
			}
		}
	}
	return ""
}

func NewFirewall() *Firewall {
	fw := &Firewall{}
	if bin := findSystemBinary("iptables"); bin != "" {
		fw.v4 = &firewallFamily{name: "ipv4", bin: bin}
	}
	if bin := findSystemBinary("ip6tables"); bin != "" {
		fw.v6 = &firewallFamily{name: "ipv6", v6: true, bin: bin}
	}
	return fw
}

func (f *Firewall) hasAny() bool { return (f.v4 != nil) || (f.v6 != nil) }

func (f *Firewall) run(fam *firewallFamily, args ...string) (string, error) {
	full := append([]string{"-w", "3"}, args...)
	if fam.run != nil {
		out, err := fam.run(full...)
		return strings.TrimSpace(out), err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, fam.bin, full...).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)), err
	}
	return strings.TrimSpace(string(out)), nil
}

// isMissingIptablesRule reports the normal "already absent" errors produced by
// both the legacy and nft iptables backends. Cleanup must ignore only these;
// permission errors, a busy table and command failures have to reach callers.
func isMissingIptablesRule(output string, err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(output + " " + err.Error())
	return strings.Contains(s, "no chain/target/match") ||
		// iptables-legacy reports an absent OUTPUT jump target this way.
		strings.Contains(s, "couldn't find target") ||
		strings.Contains(s, "could not find target") ||
		strings.Contains(s, "bad rule") ||
		strings.Contains(s, "does a matching rule exist") ||
		strings.Contains(s, "did you mean table") ||
		// Some kernels, notably older ip6tables, have no nat table at all.
		// Such a table cannot contain a NoAd chain, so cleanup is complete.
		strings.Contains(s, "table does not exist")
}

// deleteUnreferencedChain flushes and deletes a chain which is not jumped to
// from a builtin chain. It is idempotent: an already absent chain is success.
func (f *Firewall) deleteUnreferencedChain(fam *firewallFamily, table, chain string) error {
	out, err := f.run(fam, "-t", table, "-F", chain)
	if err != nil {
		if isMissingIptablesRule(out, err) {
			return nil
		}
		return fmt.Errorf("%s %s flush %s: %v (%s)", fam.name, table, chain, err, out)
	}
	out, err = f.run(fam, "-t", table, "-X", chain)
	if err != nil && !isMissingIptablesRule(out, err) {
		return fmt.Errorf("%s %s delete %s: %v (%s)", fam.name, table, chain, err, out)
	}
	return nil
}

// deleteChain first removes every OUTPUT jump, then flushes and deletes the
// chain. Repeated -D is used instead of a blind flush so no builtin chain is
// ever modified. All real errors are returned to Cleanup/Apply.
func (f *Firewall) deleteChain(fam *firewallFamily, table, chain string) error {
	const maxJumpDeletes = 64
	deleted := 0
	for ; deleted < maxJumpDeletes; deleted++ {
		out, err := f.run(fam, "-t", table, "-D", "OUTPUT", "-j", chain)
		if err != nil {
			if isMissingIptablesRule(out, err) {
				break
			}
			return fmt.Errorf("%s %s remove OUTPUT jump to %s: %v (%s)", fam.name, table, chain, err, out)
		}
	}
	if deleted == maxJumpDeletes {
		out, err := f.run(fam, "-t", table, "-D", "OUTPUT", "-j", chain)
		if err == nil {
			return fmt.Errorf("%s %s still has more than %d OUTPUT jumps to %s", fam.name, table, maxJumpDeletes, chain)
		}
		if !isMissingIptablesRule(out, err) {
			return fmt.Errorf("%s %s verify OUTPUT jumps to %s: %v (%s)", fam.name, table, chain, err, out)
		}
	}
	return f.deleteUnreferencedChain(fam, table, chain)
}

func validVPNInterfaceName(name string) bool {
	if len(name) == 0 || len(name) > 15 {
		return false
	}
	for i := 0; i < len(name); i++ {
		r := name[i]
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		if i > 0 && (r == '_' || r == '-' || r == '.') {
			continue
		}
		return false
	}
	return true
}

func (f *Firewall) ownerMatchSupported() bool {
	f.ownerMu.Lock()
	defer f.ownerMu.Unlock()
	if !f.ownerChecked.IsZero() && time.Since(f.ownerChecked) < 5*time.Minute {
		return f.ownerOK
	}
	f.ownerOK = f.testOwnerMatch(f.v4) && f.testOwnerMatch(f.v6)
	f.ownerChecked = time.Now()
	return f.ownerOK
}

func (f *Firewall) testOwnerMatch(fam *firewallFamily) bool {
	if fam == nil {
		return true
	}
	for _, table := range []string{"filter", "nat"} {
		if err := f.deleteOwnerTestChain(fam, table); err != nil {
			return false
		}
		if out, err := f.run(fam, "-t", table, "-N", noadOwnerTestChain); err != nil {
			_ = out
			return false
		}
		_, addErr := f.run(fam, "-t", table, "-A", noadOwnerTestChain, "-m", "owner", "--uid-owner", "0", "-j", "RETURN")
		deleteErr := f.deleteOwnerTestChain(fam, table)
		if addErr != nil || deleteErr != nil {
			return false
		}
	}
	return true
}

func (f *Firewall) deleteOwnerTestChain(fam *firewallFamily, table string) error {
	return f.deleteUnreferencedChain(fam, table, noadOwnerTestChain)
}

func firewallBypassRules(spec FirewallSpec) [][]string {
	var rules [][]string
	seenUID := make(map[int]bool)
	for _, uids := range [][]int{spec.VPNUIDs, spec.ExcludedUIDs} {
		for _, uid := range uids {
			if uid <= 0 || seenUID[uid] {
				continue
			}
			seenUID[uid] = true
			rules = append(rules, []string{"-m", "owner", "--uid-owner", strconv.Itoa(uid), "-j", "RETURN"})
		}
	}
	return rules
}

func (f *Firewall) Cleanup() error {
	var errs []string
	for _, fam := range []*firewallFamily{f.v4, f.v6} {
		if fam == nil {
			continue
		}
		for _, target := range []struct {
			table string
			chain string
		}{
			{"nat", noadNATChain},
			{"filter", noadFilterChain},
			{"filter", noadOwnerTestChain},
			{"nat", noadOwnerTestChain},
		} {
			if err := f.deleteChain(fam, target.table, target.chain); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("firewall cleanup failed: %s", strings.Join(errs, "; "))
	}
	return nil
}

func (f *Firewall) applyChain(fam *firewallFamily, table, chain string, rules [][]string) error {
	if err := f.deleteChain(fam, table, chain); err != nil {
		return err
	}
	if len(rules) == 0 {
		return nil
	}
	if out, err := f.run(fam, "-t", table, "-N", chain); err != nil {
		return fmt.Errorf("%s %s create %s: %v (%s)", fam.name, table, chain, err, out)
	}
	for _, r := range rules {
		args := append([]string{"-t", table, "-A", chain}, r...)
		if out, err := f.run(fam, args...); err != nil {
			cleanupErr := f.deleteChain(fam, table, chain)
			if cleanupErr != nil {
				return fmt.Errorf("%s %s append %s: %v (%s); rollback: %v", fam.name, table, chain, err, out, cleanupErr)
			}
			return fmt.Errorf("%s %s append %s: %v (%s)", fam.name, table, chain, err, out)
		}
	}
	if out, err := f.run(fam, "-t", table, "-I", "OUTPUT", "1", "-j", chain); err != nil {
		cleanupErr := f.deleteChain(fam, table, chain)
		if cleanupErr != nil {
			return fmt.Errorf("%s %s jump %s: %v (%s); rollback: %v", fam.name, table, chain, err, out, cleanupErr)
		}
		return fmt.Errorf("%s %s jump %s: %v (%s)", fam.name, table, chain, err, out)
	}
	return nil
}

// Apply rebuilds NoAd's chains to match spec. A failure on one address family
// does not remove a successfully applied chain for the other family, so IPv4
// filtering can continue to work on devices with restricted IPv6 netfilter.
func (f *Firewall) Apply(spec FirewallSpec) error {
	if err := f.Cleanup(); err != nil {
		return err
	}
	if !spec.DNS {
		return nil
	}
	if !f.hasAny() {
		return fmt.Errorf("未找到 iptables/ip6tables，无法启用 DNS 重定向")
	}
	if err := testMarkSupport(); err != nil {
		return fmt.Errorf("SO_MARK 不可用，已停用重定向以避免 DNS 回环：%w", err)
	}
	var problems []string
	bypass := firewallBypassRules(spec)
	families := []struct {
		fam   *firewallFamily
		dnsOn bool
	}{
		{f.v4, spec.DNS && spec.DNS4},
		{f.v6, spec.DNS && spec.DNS6},
	}
	for idx, item := range families {
		fam := item.fam
		if fam == nil {
			if item.dnsOn {
				name := "ip6tables"
				if idx == 0 {
					name = "iptables"
				}
				problems = append(problems, name+" 不可用")
			}
			continue
		}
		var rules [][]string
		if item.dnsOn {
			rules = append(rules, []string{"-m", "mark", "--mark", fmt.Sprintf("0x%x", noadMark), "-j", "RETURN"})
			rules = append(rules, bypass...)
		}
		if item.dnsOn {
			if fam.v6 {
				rules = append(rules, []string{"-d", "::1/128", "-j", "RETURN"})
			} else {
				rules = append(rules, []string{"-d", "127.0.0.0/8", "-j", "RETURN"})
			}
			rules = append(rules,
				[]string{"-p", "udp", "--dport", "53", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", dnsLocalPort)},
				[]string{"-p", "tcp", "--dport", "53", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", dnsLocalPort)},
			)
		}
		if err := f.applyChain(fam, "nat", noadNATChain, rules); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return nil
}
