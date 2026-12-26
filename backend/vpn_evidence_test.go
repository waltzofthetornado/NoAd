package main

import (
	"reflect"
	"testing"
)

func TestVPNInterfaceEvidenceAndRenamedInterfaces(t *testing.T) {
	management := "VPNs:\n" +
		"0: com.vpn.test\n" +
		"Active package name: com.vpn.test\n" +
		"Active vpn type: 2\n" +
		"InterfaceName: my-tun7\n"
	if got := parseVPNInterfaceNames(management); !reflect.DeepEqual(got, []string{"my-tun7"}) {
		t.Fatalf("vpn_management interfaces=%v", got)
	}

	connectivity := "NetworkAgentInfo{... VPN:com.tailscale.ipn ...\n" +
		"InterfaceName: wlan0 IpAddresses: ...}\n" +
		"NetworkAgentInfo{... InterfaceName: tailnet0 ...}"
	if got := regexPackage(vpnConnectivityPattern, connectivity); got != "com.tailscale.ipn" {
		t.Fatalf("connectivity package=%q", got)
	}
	if got := parseVPNInterfaceNames(connectivity); !reflect.DeepEqual(got, []string{"tailnet0"}) {
		t.Fatalf("connectivity interfaces=%v", got)
	}

	transportOnly := "NetworkAgentInfo{...} nc{[ Transports: WIFI|VPN Capabilities: ...] ...}\n" +
		"VpnTransportInfo{type=1 sessionId=42}\n"
	if !connectivityIndicatesVPN(transportOnly) {
		t.Fatal("common connectivity VPN transport indication not recognized")
	}
	if connectivityIndicatesVPN("NetworkAgentInfo{... Transports: WIFI} VpnService{...}") {
		t.Fatal("ordinary Wi-Fi connectivity dump misclassified as VPN")
	}
	if connectivityIndicatesVPN("VpnTransportInfo{type=1 sessionId=42}") {
		t.Fatal("VpnTransportInfo without an active VPN transport misclassified as VPN")
	}
	if got := vpnInfoFromEvidence(nil, vpnOwner{UserID: -1, Indicated: true}); got.Active {
		t.Fatalf("transport-only VPN evidence without a live interface must stay inactive: %+v", got)
	}

	fields := "InterfaceName: wlan0\n" +
		"mInterfaceName: rmnet_data0\n" +
		"IfaceName: customvpn\n" +
		"iface=tailscale0\n" +
		"mIfaceName: null\n" +
		"interfaceName: lo\n"
	if got := parseVPNInterfaceNames(fields); !reflect.DeepEqual(got, []string{"customvpn", "tailscale0"}) {
		t.Fatalf("parsed interface fields=%v", got)
	}

	// Package metadata alone is not proof that a VPN is connected. A VPN app
	// with a running/prepared VpnService or a stale vpn_management entry must
	// not pause NoAd while the user has no VPN enabled.
	ownerOnly := vpnInfoFromEvidence(nil, vpnOwner{Package: "com.tailscale.ipn", UserID: -1})
	if ownerOnly.Active {
		t.Fatalf("package-only VPN metadata must not activate VPN: %+v", ownerOnly)
	}
	for _, name := range []string{"customvpn", "tailnet0", "my-tun7"} {
		if got := vpnInfoFromEvidence(nil, vpnOwner{UserID: -1, Interfaces: []string{name}}); got.Active {
			t.Fatalf("owner interface %q without active evidence must not activate VPN: %+v", name, got)
		}
		if got := vpnInfoFromEvidence(nil, vpnOwner{UserID: -1, Indicated: true, Interfaces: []string{name}}); got.Active {
			t.Fatalf("owner interface %q without a live interface must not activate VPN: %+v", name, got)
		}
		if got := vpnInfoFromEvidence([]string{name, "wlan0"}, vpnOwner{UserID: -1, Indicated: true, Interfaces: []string{name}}); !got.Active || !reflect.DeepEqual(got.Interfaces, []string{name}) {
			t.Fatalf("active connectivity + interface %q not recognized: %+v", name, got)
		}
	}
	if got := vpnInfoFromEvidence([]string{"tun0"}, vpnOwner{Package: "com.vpn.test", UserID: -1}); !got.Active || got.Package != "com.vpn.test" {
		t.Fatalf("live interface with owner metadata not recognized: %+v", got)
	}
	if got := vpnInfoFromEvidence(nil, vpnOwner{UserID: -1}); got.Active {
		t.Fatalf("no evidence must be inactive: %+v", got)
	}

	normal := []string{"wlan0", "ccmni0", "pdp0", "clat4", "v4-rmnet_data0", "usb0", "tunl0", "ip_vti0"}
	if got := vpnInfoFromEvidence(normal, vpnOwner{UserID: -1}); got.Active {
		t.Fatalf("normal and fallback interfaces must not activate VPN: %+v", got)
	}
	if got := vpnInfoFromEvidence(normal, vpnOwner{UserID: -1, Indicated: true, Interfaces: normal}); got.Active {
		t.Fatalf("stale connectivity evidence with only normal/fallback interfaces must stay inactive: %+v", got)
	}
	if got := vpnInfoFromEvidence([]string{"tun"}, vpnOwner{UserID: -1}); got.Active {
		t.Fatalf("bare tun without VPN evidence must stay inactive: %+v", got)
	}
}

func TestFilterVPNInterfaceNames(t *testing.T) {
	names := []string{"lo", "wlan0", "rmnet_data0", "eth0", "dummy0", "tun", "tun0", "tunl0", "vpn_tun1", "tailscale0", "my-tun2"}
	want := []string{"my-tun2", "tailscale0", "tun0", "vpn_tun1"}
	if got := filterVPNInterfaceNames(names); !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered interfaces=%v want=%v", got, want)
	}
}
