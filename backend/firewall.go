package main

import (
	"context"
	"fmt"
	"os/exec"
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

type FirewallSpec struct {
	VPNInterfaces []string
	VPNUIDs       []int
	ExcludedUIDs  []int
	DNS           bool
	HTTPS         bool
	DNS4          bool
	DNS6          bool
	HTTPS4        bool
	HTTPS6        bool
}

type firewallFamily struct {
	name string
	v6   bool
	bin  string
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	full := append([]string{"-w", "3"}, args...)
	out, err := exec.CommandContext(ctx, fam.bin, full...).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)), err
	}
	return strings.TrimSpace(string(out)), nil
}

func (f *Firewall) deleteChain(fam *firewallFamily, table, chain string) {
	for i := 0; i < 8; i++ {
		if _, err := f.run(fam, "-t", table, "-D", "OUTPUT", "-j", chain); err != nil {
			break
		}
	}
	_, _ = f.run(fam, "-t", table, "-F", chain)
	_, _ = f.run(fam, "-t", table, "-X", chain)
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
		f.deleteOwnerTestChain(fam, table)
		if _, err := f.run(fam, "-t", table, "-N", noadOwnerTestChain); err != nil {
			return false
		}
		_, err := f.run(fam, "-t", table, "-A", noadOwnerTestChain, "-m", "owner", "--uid-owner", "0", "-j", "RETURN")
		f.deleteOwnerTestChain(fam, table)
		if err != nil {
			return false
		}
	}
	return true
}

func (f *Firewall) deleteOwnerTestChain(fam *firewallFamily, table string) {
	_, _ = f.run(fam, "-t", table, "-F", noadOwnerTestChain)
	_, _ = f.run(fam, "-t", table, "-X", noadOwnerTestChain)
}

func firewallBypassRules(spec FirewallSpec) [][]string {
	var rules [][]string
	seenIface := make(map[string]bool)
	for _, iface := range spec.VPNInterfaces {
		if !validVPNInterfaceName(iface) || seenIface[iface] {
			continue
		}
		seenIface[iface] = true
		rules = append(rules, []string{"-o", iface, "-j", "RETURN"})
	}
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
		f.deleteChain(fam, "nat", noadNATChain)
		f.deleteChain(fam, "filter", noadFilterChain)
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func (f *Firewall) applyChain(fam *firewallFamily, table, chain string, rules [][]string) error {
	f.deleteChain(fam, table, chain)
	if len(rules) == 0 {
		return nil
	}
	if out, err := f.run(fam, "-t", table, "-N", chain); err != nil {
		return fmt.Errorf("%s %s create %s: %v (%s)", fam.name, table, chain, err, out)
	}
	for _, r := range rules {
		args := append([]string{"-t", table, "-A", chain}, r...)
		if out, err := f.run(fam, args...); err != nil {
			f.deleteChain(fam, table, chain)
			return fmt.Errorf("%s %s append %s: %v (%s)", fam.name, table, chain, err, out)
		}
	}
	if out, err := f.run(fam, "-t", table, "-I", "OUTPUT", "1", "-j", chain); err != nil {
		f.deleteChain(fam, table, chain)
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
	if !spec.DNS && !spec.HTTPS {
		return nil
	}
	if !f.hasAny() {
		return fmt.Errorf("未找到 iptables/ip6tables，无法启用 DNS/HTTPS 重定向")
	}
	if err := testMarkSupport(); err != nil {
		return fmt.Errorf("SO_MARK 不可用，已停用重定向以避免 DNS/HTTPS 回环：%w", err)
	}
	var problems []string
	bypass := firewallBypassRules(spec)
	families := []struct {
		fam     *firewallFamily
		dnsOn   bool
		httpsOn bool
	}{
		{f.v4, spec.DNS && spec.DNS4, spec.HTTPS && spec.HTTPS4},
		{f.v6, spec.DNS && spec.DNS6, spec.HTTPS && spec.HTTPS6},
	}
	for idx, item := range families {
		fam := item.fam
		if fam == nil {
			if item.dnsOn || item.httpsOn {
				name := "ip6tables"
				if idx == 0 {
					name = "iptables"
				}
				problems = append(problems, name+" 不可用")
			}
			continue
		}
		var rules [][]string
		if item.dnsOn || item.httpsOn {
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
		if item.httpsOn {
			if fam.v6 {
				for _, dst := range []string{"::1/128", "fe80::/10", "fc00::/7", "ff00::/8"} {
					rules = append(rules, []string{"-d", dst, "-j", "RETURN"})
				}
			} else {
				for _, dst := range []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/4"} {
					rules = append(rules, []string{"-d", dst, "-j", "RETURN"})
				}
			}
			rules = append(rules,
				[]string{"-p", "tcp", "--dport", "80", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", httpLocalPort)},
				[]string{"-p", "tcp", "--dport", "443", "-j", "REDIRECT", "--to-ports", fmt.Sprintf("%d", tlsLocalPort)},
			)
		}
		if err := f.applyChain(fam, "nat", noadNATChain, rules); err != nil {
			problems = append(problems, err.Error())
		}

		var filterRules [][]string
		if item.httpsOn {
			filterRules = append(filterRules, []string{"-m", "mark", "--mark", fmt.Sprintf("0x%x", noadMark), "-j", "RETURN"})
			filterRules = append(filterRules, bypass...)
			reject := "icmp-port-unreachable"
			if fam.v6 {
				reject = "icmp6-port-unreachable"
			}
			filterRules = append(filterRules, []string{"-p", "udp", "--dport", "443", "-j", "REJECT", "--reject-with", reject})
		}
		if err := f.applyChain(fam, "filter", noadFilterChain, filterRules); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return nil
}
