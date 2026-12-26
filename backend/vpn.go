package main

import (
	"bufio"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	vpnDumpsysTimeout  = 3 * time.Second
	vpnOwnerKnownTTL   = 30 * time.Second
	vpnOwnerUnknownTTL = 5 * time.Second
)

var (
	// VPN-like interface names with a separator prefix or a common engine name.
	// Bare "tun" and kernel fallback tunnel devices (tunl0, ip_vti0, ...) are
	// deliberately filtered out by isAutomaticVPNInterfaceName: they can exist
	// even when no VPN is connected. Such names only count when connectivity
	// has already provided explicit active-VPN evidence.
	vpnInterfacePattern       = regexp.MustCompile(`(?i)^(?:[a-z0-9][a-z0-9_-]*[._-])?(?:tun|ppp|wg|ipsec|utun|vti|l2tp|tap|vpn|wireguard|tailscale|nordlynx|clash|mihomo|sing-?box|nekobox|nekoray)[a-z0-9._-]*$`)
	vpnInterfaceFieldPattern  = regexp.MustCompile(`(?i)(?:^|[{,;\s])(?:interfaceName|mInterfaceName|mIfaceName|ifaceName|iface|interface)\s*[:=]\s*["']?([A-Za-z0-9_.-]{1,15})`)
	vpnPackagePattern         = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+$`)
	vpnActivePackagePattern   = regexp.MustCompile(`(?m)^\s*Active package name:\s*([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)\s*$`)
	vpnManagementEntryPattern = regexp.MustCompile(`(?m)^\s*([0-9]+):\s*([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)\s*$`)
	vpnConnectivityPattern    = regexp.MustCompile(`(?m)\bVPN:\s*([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)`)
	vpnTransportPattern       = regexp.MustCompile(`(?i)\bTransports:\s*[A-Z|_-]*\bVPN\b`)
	vpnUserIdPattern          = regexp.MustCompile(`(?m)^\s*userId=([0-9]+)\b`)
)

// VPNInfo describes the currently active VPN-like interface together with the
// package and UIDs that own it. The owner may be unknown even while an
// interface exists; callers must not assume Package/UIDs are populated.
type VPNInfo struct {
	Active     bool
	Interfaces []string
	Package    string
	UserID     int
	UIDs       []int
}

func (v VPNInfo) Signature() string {
	if !v.Active {
		return "off"
	}
	var b strings.Builder
	b.WriteString("on|")
	b.WriteString(strings.Join(v.Interfaces, ","))
	b.WriteByte('|')
	b.WriteString(v.Package)
	b.WriteByte('|')
	for i, uid := range v.UIDs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(uid))
	}
	return b.String()
}

type vpnOwner struct {
	Package    string
	UserID     int
	Interfaces []string
	Indicated  bool
}

type vpnDetector struct {
	mu        sync.Mutex
	ifaceKey  string
	checkedAt time.Time
	info      VPNInfo
}

func newVPNDetector() *vpnDetector {
	return &vpnDetector{}
}

// Detect returns a cached view of the active VPN and refreshes it immediately
// when the set of UP interfaces changes. Owner lookups use dumpsys and /proc
// and are therefore cached for a while.
func (d *vpnDetector) Detect() VPNInfo {
	ifaces := detectUpInterfaces()
	key := strings.Join(ifaces, ",")

	d.mu.Lock()
	info := d.info
	ttl := vpnOwnerUnknownTTL
	if info.Active && len(info.Interfaces) > 0 && info.Package != "" && len(info.UIDs) > 0 {
		ttl = vpnOwnerKnownTTL
	}
	if key == d.ifaceKey && !d.checkedAt.IsZero() && time.Since(d.checkedAt) < ttl {
		d.mu.Unlock()
		return info
	}
	d.mu.Unlock()

	info = detectVPNInfo(ifaces)
	d.mu.Lock()
	d.info = info
	d.ifaceKey = key
	d.checkedAt = time.Now()
	d.mu.Unlock()
	return info
}

func filterVPNInterfaceNames(names []string) []string {
	var out []string
	for _, name := range names {
		if isAutomaticVPNInterfaceName(name) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func detectUpInterfaces() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var names []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		names = append(names, iface.Name)
	}
	sort.Strings(names)
	return names
}

// isFallbackTunnelInterface identifies kernel fallback tunnel devices which
// exist independently of a user VPN. tunl0 is particularly common on Android.
func isFallbackTunnelInterface(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "tunl") || lower == "ip_vti0" || lower == "ip6_vti0"
}

// isAmbiguousTunnelInterface includes fallback devices and the bare "tun"
// name. Bare "tun" is commonly a driver/control interface, but can also be a
// real renamed tunnel, so it is accepted only when connectivity explicitly
// indicates an active VPN.
func isAmbiguousTunnelInterface(name string) bool {
	return strings.EqualFold(name, "tun") || isFallbackTunnelInterface(name)
}

func isAutomaticVPNInterfaceName(name string) bool {
	if !validVPNInterfaceName(name) || !vpnInterfacePattern.MatchString(name) {
		return false
	}
	return !isAmbiguousTunnelInterface(name)
}

func detectVPNInfo(upIfaces []string) VPNInfo {
	// The active VPN must have at least one live network interface. This
	// prevents stale connectivity records, vpn_management metadata, or kernel
	// fallback devices from pausing NoAd while no VPN is connected.
	owner := detectVPNOwner()
	return vpnInfoFromEvidence(upIfaces, owner)
}

// vpnInfoFromEvidence merges live UP interfaces and connectivity evidence.
// Owner metadata (package/UID/interface names) only enriches an already-proven
// VPN; it must never turn package-only state into an active VPN on its own.
// A live interface matching the VPN pattern, or a live interface confirmed by
// active connectivity evidence, is required.
func vpnInfoFromEvidence(upIfaces []string, owner vpnOwner) VPNInfo {
	live := make(map[string]string, len(upIfaces))
	for _, name := range upIfaces {
		if validVPNInterfaceName(name) {
			live[strings.ToLower(name)] = name
		}
	}
	seen := make(map[string]bool)
	var merged []string
	add := func(name string, indicated bool) {
		actual, ok := live[strings.ToLower(name)]
		if !ok || seen[actual] || !validVPNInterfaceName(actual) {
			return
		}
		if isFallbackTunnelInterface(actual) {
			return
		}
		if !isAutomaticVPNInterfaceName(actual) && !(indicated && isIndicatedVPNInterfaceName(actual)) {
			return
		}
		seen[actual] = true
		merged = append(merged, actual)
	}
	for _, name := range upIfaces {
		add(name, false)
	}
	if owner.Indicated {
		for _, name := range owner.Interfaces {
			add(name, true)
		}
	}
	if len(merged) == 0 {
		return VPNInfo{}
	}
	sort.Strings(merged)
	info := VPNInfo{
		Active:     true,
		Interfaces: merged,
		Package:    owner.Package,
		UserID:     owner.UserID,
	}
	if owner.Package != "" {
		info.UIDs = resolvePackageUIDs(owner.Package, owner.UserID)
	}
	return info
}

func isIndicatedVPNInterfaceName(name string) bool {
	if !validVPNInterfaceName(name) {
		return false
	}
	if isFallbackTunnelInterface(name) {
		return false
	}
	lower := strings.ToLower(name)
	for _, prefix := range []string{
		"lo", "wlan", "wifi", "swlan", "softap", "p2p", "rmnet", "eth",
		"dummy", "sit", "ip6tnl", "gre", "erspan", "ifb", "veth", "bridge",
		"ccmni", "pdp", "clat", "v4-", "v6-", "usb", "rndis", "ncm", "bt",
		"bond", "team", "virbr", "docker",
	} {
		// "lo" would also match random names such as "local"; only exclude the
		// loopback name itself. Other prefixes identify normal Android data
		// interfaces which may appear alongside VPN fields in dumpsys output.
		if prefix == "lo" {
			if lower == "lo" {
				return false
			}
			continue
		}
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return lower != "none" && lower != "null" && lower != "unknown"
}

// parseVPNInterfaceNames extracts interface fields from VPN diagnostics. It is
// deliberately restricted to fields named like an interface and excludes
// ordinary Wi-Fi/cellular data interfaces. Connectivity names are parsed only
// after explicit active-VPN evidence was recognized; management metadata is
// never treated as active-state evidence by itself.
func parseVPNInterfaceNames(out string) []string {
	matches := vpnInterfaceFieldPattern.FindAllStringSubmatch(out, -1)
	set := make(map[string]bool)
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		name := match[1]
		if isIndicatedVPNInterfaceName(name) {
			set[name] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func detectVPNOwner() vpnOwner {
	owner := vpnOwner{UserID: -1}
	bin := dumpsysBinary()
	if bin == "" {
		return owner
	}
	var managementOut, connectivityOut string
	if out, err := runDumpsys(bin, "vpn_management"); err == nil || strings.TrimSpace(out) != "" {
		managementOut = out
	}
	if out, err := runDumpsys(bin, "connectivity"); err == nil || strings.TrimSpace(out) != "" {
		connectivityOut = out
	}
	return parseVPNOwnerOutputs(managementOut, connectivityOut)
}

// parseVPNOwnerOutputs combines package metadata from vpn_management with
// active-network evidence from connectivity. A prepared VPN can appear in
// vpn_management (and its VpnService can be listed as a running service) while
// no tunnel is connected, so those outputs only enrich metadata. Only explicit
// active connectivity VPN evidence (VPN:<package> or a VPN transport) sets
// Indicated. Merely listing an interface in a large connectivity dump is not
// proof of a connected VPN.
func parseVPNOwnerOutputs(managementOut, connectivityOut string) vpnOwner {
	owner := vpnOwner{UserID: -1}
	if strings.TrimSpace(managementOut) != "" {
		pkg, user := parseVPNManagement(managementOut)
		owner.Package = pkg
		owner.UserID = user
		owner.Interfaces = parseVPNInterfaceNames(managementOut)
	}
	if strings.TrimSpace(connectivityOut) == "" {
		return owner
	}
	pkg := regexPackage(vpnConnectivityPattern, connectivityOut)
	if pkg == "" && !connectivityIndicatesVPN(connectivityOut) {
		return owner
	}
	names := parseVPNInterfaceNames(connectivityOut)
	if pkg != "" && pkg != owner.Package {
		owner.Package = pkg
		owner.UserID = -1
	}
	if len(names) > 0 {
		owner.Interfaces = append(owner.Interfaces, names...)
		sort.Strings(owner.Interfaces)
		if len(owner.Interfaces) > 1 {
			n := 1
			for i := 1; i < len(owner.Interfaces); i++ {
				if owner.Interfaces[i] != owner.Interfaces[n-1] {
					owner.Interfaces[n] = owner.Interfaces[i]
					n++
				}
			}
			owner.Interfaces = owner.Interfaces[:n]
		}
	}
	owner.Indicated = true
	return owner
}

// connectivityIndicatesVPN recognizes Android connectivity dumps even when
// they omit the older "VPN:<package>" token. NetworkCapabilities renders an
// active VPN transport as "Transports: ...VPN". A VpnTransportInfo object is
// also printed for prepared/non-active VPN objects on some releases, so the
// mere presence of that object is not treated as active evidence.
func connectivityIndicatesVPN(out string) bool {
	return vpnTransportPattern.MatchString(out)
}

func dumpsysBinary() string {
	if p, err := exec.LookPath("dumpsys"); err == nil {
		return p
	}
	if _, err := os.Stat("/system/bin/dumpsys"); err == nil {
		return "/system/bin/dumpsys"
	}
	return ""
}

func runDumpsys(bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), vpnDumpsysTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	return string(out), err
}

func parseVPNManagement(out string) (string, int) {
	m := vpnActivePackagePattern.FindStringSubmatch(out)
	if len(m) < 2 || !vpnPackagePattern.MatchString(m[1]) {
		return "", -1
	}
	pkg := m[1]
	user := -1
	for _, entry := range vpnManagementEntryPattern.FindAllStringSubmatch(out, -1) {
		if len(entry) < 3 || entry[2] != pkg {
			continue
		}
		if n, err := strconv.Atoi(entry[1]); err == nil && n >= 0 {
			user = n
			break
		}
	}
	return pkg, user
}

func regexPackage(re *regexp.Regexp, out string) string {
	m := re.FindStringSubmatch(out)
	if len(m) < 2 {
		return ""
	}
	if !vpnPackagePattern.MatchString(m[1]) {
		return ""
	}
	return m[1]
}

func resolvePackageUIDs(pkg string, userHint int) []int {
	if userHint < 0 {
		userHint = 0
	}
	appID := 0
	if data, err := os.ReadFile("/data/system/packages.list"); err == nil {
		appID = parsePackagesListAppID(string(data), pkg)
	}
	if appID == 0 {
		if bin := dumpsysBinary(); bin != "" {
			if out, err := runDumpsys(bin, "package", pkg); err == nil || strings.TrimSpace(out) != "" {
				appID = parseDumpsysPackageAppID(out)
			}
		}
	}
	set := make(map[int]bool)
	if appID > 0 && appID < 100000 {
		if uid := userHint*100000 + appID; uid > 0 {
			set[uid] = true
		}
	}
	for _, uid := range runningPackageUIDs(pkg) {
		if uid > 0 {
			set[uid] = true
		}
	}
	out := make([]int, 0, len(set))
	for uid := range set {
		out = append(out, uid)
	}
	sort.Ints(out)
	return out
}

func parsePackagesListAppID(out, pkg string) int {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != pkg {
			continue
		}
		n, err := strconv.Atoi(fields[1])
		if err == nil && n > 0 && n < 100000 {
			return n
		}
	}
	return 0
}

func parseDumpsysPackageAppID(out string) int {
	m := vpnUserIdPattern.FindStringSubmatch(out)
	if len(m) < 2 {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 || n >= 100000 {
		return 0
	}
	return n
}

func parseProcStatusUIDs(status string) []int {
	var out []int
	sc := bufio.NewScanner(strings.NewReader(status))
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "Uid:") {
			continue
		}
		for _, field := range strings.Fields(strings.TrimPrefix(line, "Uid:")) {
			if n, err := strconv.Atoi(field); err == nil && n > 0 {
				out = append(out, n)
			}
		}
		break
	}
	return out
}

func runningPackageUIDs(pkg string) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	set := make(map[int]bool)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid := entry.Name()
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		dir := filepath.Join("/proc", pid)
		cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err != nil || len(cmdline) == 0 {
			continue
		}
		name := string(cmdline)
		if i := strings.IndexByte(name, 0); i >= 0 {
			name = name[:i]
		}
		if name != pkg && !strings.HasPrefix(name, pkg+":") {
			continue
		}
		status, err := os.ReadFile(filepath.Join(dir, "status"))
		if err != nil {
			continue
		}
		for _, uid := range parseProcStatusUIDs(string(status)) {
			if uid > 0 {
				set[uid] = true
			}
		}
	}
	out := make([]int, 0, len(set))
	for uid := range set {
		out = append(out, uid)
	}
	sort.Ints(out)
	return out
}
