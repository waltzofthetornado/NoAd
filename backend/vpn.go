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
	vpnInterfacePattern       = regexp.MustCompile(`(?i)^(tun|ppp|wg|ipsec|utun|vti|l2tp|tap|vpn)[0-9]+$`)
	vpnPackagePattern         = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+$`)
	vpnActivePackagePattern   = regexp.MustCompile(`(?m)^\s*Active package name:\s*([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)\s*$`)
	vpnManagementEntryPattern = regexp.MustCompile(`(?m)^\s*([0-9]+):\s*([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)\s*$`)
	vpnServiceRecordPattern   = regexp.MustCompile(`(?m)ServiceRecord\{[^}\n]*\s([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)/[A-Za-z0-9_.$]+`)
	vpnConnectivityPattern    = regexp.MustCompile(`(?m)\bVPN:\s*([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+)`)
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
	Package string
	UserID  int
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
// when the set of VPN-like interfaces changes. Owner lookups use dumpsys and
// /proc and are therefore cached for a while.
func (d *vpnDetector) Detect() VPNInfo {
	ifaces := detectVPNInterfaces()
	key := strings.Join(ifaces, ",")

	d.mu.Lock()
	info := d.info
	ttl := vpnOwnerKnownTTL
	if info.Active && (info.Package == "" || len(info.UIDs) == 0) {
		ttl = vpnOwnerUnknownTTL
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

func detectVPNInterfaces() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		if !validVPNInterfaceName(iface.Name) || !vpnInterfacePattern.MatchString(iface.Name) {
			continue
		}
		out = append(out, iface.Name)
	}
	sort.Strings(out)
	return out
}

func detectVPNInfo(ifaces []string) VPNInfo {
	if len(ifaces) == 0 {
		return VPNInfo{}
	}
	info := VPNInfo{
		Active:     true,
		Interfaces: append([]string(nil), ifaces...),
		UserID:     -1,
	}
	owner := detectVPNOwner()
	info.Package = owner.Package
	info.UserID = owner.UserID
	if owner.Package != "" {
		info.UIDs = resolvePackageUIDs(owner.Package, owner.UserID)
	}
	return info
}

func detectVPNOwner() vpnOwner {
	owner := vpnOwner{UserID: -1}
	bin := dumpsysBinary()
	if bin == "" {
		return owner
	}
	if out, err := runDumpsys(bin, "vpn_management"); err == nil || strings.TrimSpace(out) != "" {
		if pkg, user := parseVPNManagement(out); pkg != "" {
			owner.Package = pkg
			owner.UserID = user
			return owner
		}
	}
	if out, err := runDumpsys(bin, "connectivity"); err == nil || strings.TrimSpace(out) != "" {
		if pkg := regexPackage(vpnConnectivityPattern, out); pkg != "" {
			owner.Package = pkg
			return owner
		}
	}
	if out, err := runDumpsys(bin, "activity", "services", "android.net.VpnService"); err == nil || strings.TrimSpace(out) != "" {
		if pkg := regexPackage(vpnServiceRecordPattern, out); pkg != "" {
			owner.Package = pkg
		}
	}
	return owner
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
