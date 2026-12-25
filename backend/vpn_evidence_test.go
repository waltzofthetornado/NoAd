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
	if got := vpnInfoFromEvidence(nil, vpnOwner{UserID: -1, Indicated: true}); !got.Active {
		t.Fatalf("transport-only VPN evidence not active: %+v", got)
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

	// A VpnService/vpn_management/connectivity package is sufficient evidence
	// on its own: the TUN interface may be completely renamed or absent from
	// the net.Interfaces snapshot available to the daemon.
	ownerOnly := vpnInfoFromEvidence(nil, vpnOwner{Package: "com.tailscale.ipn", UserID: -1})
	if !ownerOnly.Active || ownerOnly.Package != "com.tailscale.ipn" {
		t.Fatalf("package-only VPN evidence not recognized: %+v", ownerOnly)
	}
	for _, name := range []string{"customvpn", "tailnet0", "my-tun7"} {
		if got := vpnInfoFromEvidence(nil, vpnOwner{UserID: -1, Interfaces: []string{name}}); !got.Active || !reflect.DeepEqual(got.Interfaces, []string{name}) {
			t.Fatalf("indicated interface %q not recognized: %+v", name, got)
		}
	}
	if got := vpnInfoFromEvidence(nil, vpnOwner{UserID: -1}); got.Active {
		t.Fatalf("no evidence must be inactive: %+v", got)
	}
}

func TestFilterVPNInterfaceNames(t *testing.T) {
	names := []string{"lo", "wlan0", "rmnet_data0", "eth0", "dummy0", "tun", "tunl0", "vpn_tun1", "tailscale0", "my-tun2"}
	want := []string{"my-tun2", "tailscale0", "tun", "tunl0", "vpn_tun1"}
	if got := filterVPNInterfaceNames(names); !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered interfaces=%v want=%v", got, want)
	}
}
