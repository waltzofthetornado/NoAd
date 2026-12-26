package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestVPNManagementParse(t *testing.T) {
	out := "VPNs:\n" +
		"0: com.vpn.test\n" +
		"10: com.other.vpn\n" +
		"Active package name: com.vpn.test\n" +
		"Active vpn type: 2\n"
	pkg, user := parseVPNManagement(out)
	if pkg != "com.vpn.test" || user != 0 {
		t.Fatalf("got package=%q user=%d", pkg, user)
	}
	if pkg, user := parseVPNManagement("VPNs:\nActive package name: none\n"); pkg != "" || user != -1 {
		t.Fatalf("invalid active package should not parse: package=%q user=%d", pkg, user)
	}
	if pkg, user := parseVPNManagement("VPNs:\nActive package name: com.vpn.test\n"); pkg != "com.vpn.test" || user != -1 {
		t.Fatalf("missing user entry should yield -1: package=%q user=%d", pkg, user)
	}
}

func TestVPNConnectivityParse(t *testing.T) {
	connectivity := "NetworkAgentInfo{... VPN:com.cloudflare.cloudflareoneagent ... InterfaceName: tun0}"
	if got := regexPackage(vpnConnectivityPattern, connectivity); got != "com.cloudflare.cloudflareoneagent" {
		t.Fatalf("connectivity package=%q", got)
	}
}

func TestVPNOwnerOutputsRequireActiveConnectivity(t *testing.T) {
	management := "VPNs:\n" +
		"0: com.vpn.test\n" +
		"Active package name: com.vpn.test\n" +
		"InterfaceName: my-tun7\n"
	idleConnectivity := "NetworkAgentInfo{... Transports: WIFI Capabilities: INTERNET ...}\n" +
		"NetworkAgentInfo{... InterfaceName: ccmni0 ...}\n" +
		"NetworkAgentInfo{... mInterfaceName: v4-rmnet_data0 ...}\n" +
		"VpnTransportInfo{type=1 sessionId=42}\n"
	owner := parseVPNOwnerOutputs(management, idleConnectivity)
	if owner.Indicated {
		t.Fatalf("management metadata and unrelated interfaces must not indicate active VPN: %+v", owner)
	}
	if got := vpnInfoFromEvidence([]string{"ccmni0", "v4-rmnet_data0", "wlan0", "tunl0"}, owner); got.Active {
		t.Fatalf("prepared/stopped VPN must stay inactive: %+v", got)
	}

	activeConnectivity := "NetworkAgentInfo{... VPN:com.tailscale.ipn ... InterfaceName: tailnet0 ...}\n" +
		"NetworkAgentInfo{... InterfaceName: wlan0 ...}"
	owner = parseVPNOwnerOutputs(management, activeConnectivity)
	if !owner.Indicated || owner.Package != "com.tailscale.ipn" {
		t.Fatalf("active connectivity evidence not merged: %+v", owner)
	}
	if !reflect.DeepEqual(owner.Interfaces, []string{"my-tun7", "tailnet0"}) {
		t.Fatalf("merged interfaces=%v", owner.Interfaces)
	}
	if got := vpnInfoFromEvidence(nil, owner); got.Active {
		t.Fatalf("active metadata without a live VPN interface must stay inactive: %+v", got)
	}
	if got := vpnInfoFromEvidence([]string{"tailnet0", "wlan0"}, owner); !got.Active {
		t.Fatalf("active connectivity evidence did not activate VPN: %+v", got)
	}
}

func TestVPNAppIDParsing(t *testing.T) {
	list := "com.other.app 10001 0 /data/user/0/com.other.app default:\n" +
		"com.vpn.test 10234 0 /data/user/0/com.vpn.test default:\n"
	if got := parsePackagesListAppID(list, "com.vpn.test"); got != 10234 {
		t.Fatalf("packages.list appId=%d", got)
	}
	if got := parsePackagesListAppID(list, "com.missing.app"); got != 0 {
		t.Fatalf("missing appId=%d", got)
	}
	if got := parseDumpsysPackageAppID("  userId=10218\n  appId=10218\n"); got != 10218 {
		t.Fatalf("dumpsys userId=%d", got)
	}
	if got := parseDumpsysPackageAppID("userId=1000000"); got != 0 {
		t.Fatalf("out-of-range userId=%d", got)
	}
}

func TestVPNProcStatusParse(t *testing.T) {
	uids := parseProcStatusUIDs("Name:\tcom.vpn.test\nUid:\t10234\t10234\t10234\t10234\nGid:\t10234\n")
	if len(uids) != 4 || uids[0] != 10234 {
		t.Fatalf("proc UIDs=%v", uids)
	}
	if got := parseProcStatusUIDs("Name: without uid\n"); len(got) != 0 {
		t.Fatalf("expected no UIDs, got %v", got)
	}
}

func TestFirewallBypassRules(t *testing.T) {
	got := firewallBypassRules(FirewallSpec{
		VPNUIDs:      []int{10420, 0, 10420, 10200, -1},
		ExcludedUIDs: []int{10200, 10300, 10300},
	})
	want := [][]string{
		{"-m", "owner", "--uid-owner", "10420", "-j", "RETURN"},
		{"-m", "owner", "--uid-owner", "10200", "-j", "RETURN"},
		{"-m", "owner", "--uid-owner", "10300", "-j", "RETURN"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bypass rules=%v want=%v", got, want)
	}
}

func TestVPNInterfaceValidation(t *testing.T) {
	valid := map[string]bool{
		"tun0":                       true,
		"wg1":                        true,
		"ppp0":                       true,
		"ipsec0":                     true,
		"tun":                        true,
		"tunl0":                      true,
		"bad name":                   false,
		"tun+":                       false,
		"a.very.long.interface.name": false,
	}
	for name, want := range valid {
		if got := validVPNInterfaceName(name); got != want {
			t.Errorf("validVPNInterfaceName(%q)=%v want %v", name, got, want)
		}
	}
	matches := map[string]bool{
		"tun0":        true,
		"wg1":         true,
		"ppp0":        true,
		"ipsec0":      true,
		"tun":         true,
		"tunl0":       true,
		"my-tun0":     true,
		"vpn_tun1":    true,
		"tailscale0":  true,
		"nordlynx":    true,
		"sing-box":    true,
		"wlan0":       false,
		"rmnet_data0": false,
		"eth0":        false,
		"lo":          false,
		"bad name":    false,
		"tun+":        false,
	}
	for name, want := range matches {
		if got := vpnInterfacePattern.MatchString(name); got != want {
			t.Errorf("vpnInterfacePattern(%q)=%v want %v", name, got, want)
		}
	}
	automatic := map[string]bool{
		"tun0":        true,
		"wg1":         true,
		"ppp0":        true,
		"ipsec0":      true,
		"my-tun0":     true,
		"vpn_tun1":    true,
		"tailscale0":  true,
		"nordlynx":    true,
		"sing-box":    true,
		"tun":         false,
		"tunl0":       false,
		"ip_vti0":     false,
		"ip6_vti0":    false,
		"wlan0":       false,
		"rmnet_data0": false,
		"eth0":        false,
		"lo":          false,
	}
	for name, want := range automatic {
		if got := isAutomaticVPNInterfaceName(name); got != want {
			t.Errorf("isAutomaticVPNInterfaceName(%q)=%v want %v", name, got, want)
		}
	}
}

func TestVPNInfoSignature(t *testing.T) {
	if got := (VPNInfo{}).Signature(); got != "off" {
		t.Fatalf("inactive signature=%q", got)
	}
	v := VPNInfo{Active: true, Interfaces: []string{"tun0", "wg1"}, Package: "com.vpn.test", UIDs: []int{10234, 10235}}
	if got, want := v.Signature(), "on|tun0,wg1|com.vpn.test|10234,10235"; got != want {
		t.Fatalf("signature=%q want=%q", got, want)
	}
}

func TestVPNCompatConfig(t *testing.T) {
	c := defaultConfig()
	if !c.VPNCompat {
		t.Fatal("vpn_compat should default to true")
	}
	if err := c.Apply("vpn_compat", "off"); err != nil {
		t.Fatal(err)
	}
	if c.VPNCompat {
		t.Fatal("vpn_compat=off did not apply")
	}
	if !strings.Contains(string(c.Render()), "vpn_compat=0\n") {
		t.Fatalf("rendered config missing vpn_compat: %s", c.Render())
	}
}
