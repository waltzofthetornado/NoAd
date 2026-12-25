package main

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

// fakeFirewall is a tiny iptables state machine used to test cleanup without
// root. It models only the commands issued by Firewall.Cleanup and Apply.
type fakeFirewall struct {
	chains  map[string]map[string]bool
	jumps   map[string]map[string]int
	fail    map[string]string
	history []string
}

func newFakeFirewall() *fakeFirewall {
	return &fakeFirewall{
		chains: make(map[string]map[string]bool),
		jumps:  make(map[string]map[string]int),
		fail:   make(map[string]string),
	}
}

func (ff *fakeFirewall) seedChain(table, chain string, jumps int) {
	if ff.chains[table] == nil {
		ff.chains[table] = make(map[string]bool)
	}
	ff.chains[table][chain] = true
	if jumps > 0 {
		if ff.jumps[table] == nil {
			ff.jumps[table] = make(map[string]int)
		}
		ff.jumps[table][chain] = jumps
	}
}

func fakeMissing() (string, error) {
	return "iptables: No chain/target/match by that name.", errors.New("exit status 1")
}

func (ff *fakeFirewall) run(gotArgs ...string) (string, error) {
	key := strings.Join(gotArgs, " ")
	ff.history = append(ff.history, key)
	if message, ok := ff.fail[key]; ok {
		return message, errors.New("exit status 1")
	}
	args := append([]string(nil), gotArgs...)
	if len(args) >= 2 && args[0] == "-w" && args[1] == "3" {
		args = args[2:]
	}
	table := "filter"
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-t" {
			table = args[i+1]
			args = append(args[:i], args[i+2:]...)
			break
		}
	}
	if len(args) == 0 {
		return "fake iptables: missing operation", errors.New("exit status 2")
	}
	if ff.chains[table] == nil {
		ff.chains[table] = make(map[string]bool)
	}
	if ff.jumps[table] == nil {
		ff.jumps[table] = make(map[string]int)
	}
	switch args[0] {
	case "-N":
		chain := args[1]
		if ff.chains[table][chain] {
			return "iptables: Chain already exists.", errors.New("exit status 1")
		}
		ff.chains[table][chain] = true
		return "", nil
	case "-A":
		if !ff.chains[table][args[1]] {
			return fakeMissing()
		}
		return "", nil
	case "-D":
		target := ""
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-j" {
				target = args[i+1]
			}
		}
		if target == "" {
			return "fake iptables: missing delete target", errors.New("exit status 2")
		}
		if ff.jumps[table][target] > 0 {
			ff.jumps[table][target]--
			return "", nil
		}
		return "iptables: Bad rule (does a matching rule exist in that chain?).", errors.New("exit status 1")
	case "-F":
		if !ff.chains[table][args[1]] {
			return fakeMissing()
		}
		return "", nil
	case "-X":
		chain := args[1]
		if !ff.chains[table][chain] {
			return fakeMissing()
		}
		if ff.jumps[table][chain] > 0 {
			return "iptables: Too many links.", errors.New("exit status 1")
		}
		delete(ff.chains[table], chain)
		return "", nil
	case "-I":
		target := ""
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-j" {
				target = args[i+1]
			}
		}
		if target == "" || !ff.chains[table][target] {
			return fakeMissing()
		}
		ff.jumps[table][target]++
		return "", nil
	default:
		return "fake iptables: unsupported operation " + args[0], errors.New("exit status 2")
	}
}

func TestFirewallCleanupRemovesAllChainsAndJumps(t *testing.T) {
	v4 := newFakeFirewall()
	v6 := newFakeFirewall()
	for _, ff := range []*fakeFirewall{v4, v6} {
		ff.seedChain("nat", noadNATChain, 2)
		ff.seedChain("filter", noadFilterChain, 1)
		// testOwnerMatch creates this chain in both tables and a crash can
		// leave either copy behind.
		ff.seedChain("filter", noadOwnerTestChain, 0)
		ff.seedChain("nat", noadOwnerTestChain, 0)
	}
	fw := &Firewall{
		v4: &firewallFamily{name: "ipv4", run: v4.run},
		v6: &firewallFamily{name: "ipv6", v6: true, run: v6.run},
	}
	if err := fw.Cleanup(); err != nil {
		t.Fatalf("Cleanup() error = %v", err)
	}
	for name, ff := range map[string]*fakeFirewall{"ipv4": v4, "ipv6": v6} {
		for table, chains := range ff.chains {
			for chain := range chains {
				if strings.HasPrefix(chain, "NOAD_") {
					t.Errorf("%s left chain %s/%s", name, table, chain)
				}
			}
		}
		for table, jumps := range ff.jumps {
			for chain, count := range jumps {
				if strings.HasPrefix(chain, "NOAD_") && count != 0 {
					t.Errorf("%s left %d jumps to %s/%s", name, count, table, chain)
				}
			}
		}
	}
	// A second cleanup must be idempotent even though every chain is absent.
	if err := fw.Cleanup(); err != nil {
		t.Fatalf("second Cleanup() error = %v", err)
	}
}

func TestFirewallCleanupReportsFlushFailure(t *testing.T) {
	v4 := newFakeFirewall()
	v4.seedChain("nat", noadNATChain, 1)
	v4.fail["-w 3 -t nat -F NOAD_OUT"] = "iptables: Permission denied (are you root?)"
	fw := &Firewall{v4: &firewallFamily{name: "ipv4", run: v4.run}}
	err := fw.Cleanup()
	if err == nil {
		t.Fatal("Cleanup() hid a non-benign iptables failure")
	}
	for _, want := range []string{"nat flush NOAD_OUT", "Permission denied"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Cleanup() error %q does not contain %q", err, want)
		}
	}
}

func TestFirewallCleanupReportsJumpDeleteFailure(t *testing.T) {
	v4 := newFakeFirewall()
	v4.seedChain("nat", noadNATChain, 1)
	v4.fail["-w 3 -t nat -D OUTPUT -j NOAD_OUT"] = "iptables v1.8.11: can't initialize iptables table `nat': Permission denied"
	fw := &Firewall{v4: &firewallFamily{name: "ipv4", run: v4.run}}
	err := fw.Cleanup()
	if err == nil {
		t.Fatal("Cleanup() treated a permission error from -D as an absent rule")
	}
	if !strings.Contains(err.Error(), "remove OUTPUT jump to NOAD_OUT") || !strings.Contains(err.Error(), "Permission denied") {
		t.Fatalf("unexpected Cleanup() error: %v", err)
	}
}

func TestFirewallApplyWithoutDNSStillCleans(t *testing.T) {
	v4 := newFakeFirewall()
	v4.seedChain("nat", noadNATChain, 1)
	v4.seedChain("nat", noadOwnerTestChain, 0)
	fw := &Firewall{v4: &firewallFamily{name: "ipv4", run: v4.run}}
	if err := fw.Apply(FirewallSpec{}); err != nil {
		t.Fatalf("Apply(empty) error = %v", err)
	}
	for chain := range v4.chains["nat"] {
		if strings.HasPrefix(chain, "NOAD_") {
			t.Errorf("Apply(empty) left nat chain %s", chain)
		}
	}
	for chain, count := range v4.jumps["nat"] {
		if strings.HasPrefix(chain, "NOAD_") && count != 0 {
			t.Errorf("Apply(empty) left %d jumps to %s", count, chain)
		}
	}
}

func TestMissingIptablesRuleClassification(t *testing.T) {
	cases := []struct {
		output string
		want   bool
	}{
		{"iptables: No chain/target/match by that name.", true},
		{"iptables v1.8.11 (legacy): Couldn't find target `NOAD_OUT'", true},
		{"ip6tables v1.8.11 (legacy): Couldn't find target `NOAD_OWNER_TEST'", true},
		{"iptables v1.8.11 (legacy): Could not find target `NOAD_FILTER'", true},
		{"iptables: Bad rule (does a matching rule exist in that chain?).", true},
		{"ip6tables v1.8.7: can't initialize ip6tables table `nat': Table does not exist (do you need to insmod?)", true},
		{"Error: No such file or directory; did you mean table 'nat' in family ip6?", true},
		{"fork/exec /system/bin/iptables: No such file or directory", false},
		{"iptables: Permission denied (are you root?)", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := isMissingIptablesRule(tc.output, errors.New("exit status 1")); got != tc.want {
			t.Errorf("isMissingIptablesRule(%q)=%v want %v", tc.output, got, tc.want)
		}
	}
	if isMissingIptablesRule("iptables: No chain/target/match by that name.", nil) {
		t.Error("successful command must not be classified as a missing rule")
	}
}

func TestFirewallCleanupIgnoresLegacyMissingTargets(t *testing.T) {
	v4 := newFakeFirewall()
	v6 := newFakeFirewall()
	for _, ff := range []*fakeFirewall{v4, v6} {
		for _, target := range []struct {
			table string
			chain string
		}{
			{"nat", noadNATChain},
			{"filter", noadFilterChain},
			{"filter", noadOwnerTestChain},
			{"nat", noadOwnerTestChain},
		} {
			key := "-w 3 -t " + target.table + " -D OUTPUT -j " + target.chain
			ff.fail[key] = "iptables v1.8.11 (legacy): Couldn't find target `" + target.chain + "'"
		}
	}
	fw := &Firewall{
		v4: &firewallFamily{name: "ipv4", run: v4.run},
		v6: &firewallFamily{name: "ipv6", v6: true, run: v6.run},
	}
	if err := fw.Cleanup(); err != nil {
		t.Fatalf("Cleanup() with legacy missing targets error = %v", err)
	}
}

func TestHostsNeutralPolicy(t *testing.T) {
	vpnOn := VPNInfo{Active: true}
	enabled, vpnCompat := true, true
	if desiredHostsNeutral(enabled, vpnCompat, VPNInfo{}, false) {
		t.Fatal("normal filtering must not request neutral hosts")
	}
	if !desiredHostsNeutral(enabled, vpnCompat, vpnOn, false) {
		t.Fatal("VPNCompat + active VPN must request neutral hosts")
	}
	if desiredHostsNeutral(enabled, false, vpnOn, false) {
		t.Fatal("VPNCompat=false must retain the old behavior")
	}
	if desiredHostsNeutral(false, true, vpnOn, false) {
		t.Fatal("disabled protection must not leave a neutral override")
	}
	if !desiredHostsNeutral(enabled, vpnCompat, VPNInfo{}, true) {
		t.Fatal("configured app exclusion must request neutral hosts")
	}
}

func TestAppExcludePauseReason(t *testing.T) {
	if got := appExcludePauseReason(nil, nil, "", false); got != "" {
		t.Errorf("no exclusion should not pause DNS: %q", got)
	}
	packages := []string{"com.example.app"}
	uids := []int{10200}
	if got := appExcludePauseReason(packages, uids, "", true); got != "" {
		t.Errorf("resolved exclusion with owner support should filter normal apps: %q", got)
	}
	if got := appExcludePauseReason(packages, uids, "", false); !strings.Contains(got, "UID") {
		t.Errorf("owner-match failure should explain UID limitation: %q", got)
	}
	if got := appExcludePauseReason(packages, nil, "", true); !strings.Contains(got, "尚未解析") {
		t.Errorf("unresolved UID should pause redirects: %q", got)
	}
	if got := appExcludePauseReason(nil, nil, "bad json", true); !strings.Contains(got, "bad json") {
		t.Errorf("configuration error should pause redirects: %q", got)
	}
}

func TestHostsNeutralFlagLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := hostsNeutralFlagPath(dir)
	if err := setHostsNeutral(dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("neutral flag was not created: %v", err)
	}
	if err := setHostsNeutral(dir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("neutral flag still exists after removal: %v", err)
	}
	if err := setHostsNeutral(dir, false); err != nil {
		t.Fatalf("removing an absent flag must be idempotent: %v", err)
	}
}

func TestFirewallBypassRulesStillSkipExcludedUIDs(t *testing.T) {
	got := firewallBypassRules(FirewallSpec{ExcludedUIDs: []int{10200, 0, 10200, 10300}})
	want := [][]string{
		{"-m", "owner", "--uid-owner", "10200", "-j", "RETURN"},
		{"-m", "owner", "--uid-owner", "10300", "-j", "RETURN"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bypass rules=%v want=%v", got, want)
	}
}
