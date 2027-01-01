package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	Version          = "1.5.5-rc1"
	DefaultDataDir   = "/data/adb/noad"
	DefaultModuleDir = "/data/adb/modules/noad"

	// SO_MARK is stable on Linux and is accepted by Android kernels.
	soMark = 36
	// noadMark uses a high, otherwise-unused fwmark bit. Keeping the low 16 bits
	// (netid) and bit 16 (explicit network selection) clear is important: the
	// mark must not change Android's default network routing for our sockets.
	noadMark     = 0x04000000
	dnsLocalPort = 5353
)

func envDataDir() string {
	if v := os.Getenv("NOAD_DATA_DIR"); v != "" {
		return v
	}
	return DefaultDataDir
}

func envModuleDir() string {
	if v := os.Getenv("NOAD_MODULE_DIR"); v != "" {
		return v
	}
	return DefaultModuleDir
}

func ensureDirs(dataDir string) error {
	dirs := []string{
		dataDir,
		filepath.Join(dataDir, "state"),
		filepath.Join(dataDir, "run"),
		filepath.Join(dataDir, "log"),
		filepath.Join(dataDir, "source-cache"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0755); err != nil {
			return err
		}
	}
	_ = os.Chmod(filepath.Join(dataDir, "state"), 0700)
	_ = os.Chmod(filepath.Join(dataDir, "run"), 0700)
	_ = os.Chmod(dataDir, 0755)
	return nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// atomicWrite writes to a temporary file in the same directory and renames it
// into place. This prevents readers from seeing half-written configuration or
// rule files.
func atomicWrite(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if _, err := f.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chown(tmp, 0, 0)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// replaceFilePreservingInode replaces path with data. It first tries an atomic
// rename. Linux returns EBUSY when the target is the source of an active bind
// mount (the module bind-mounts hosts onto /system/etc/hosts), so on EBUSY it
// rewrites the existing inode in place. The mounted path then observes the new
// content without requiring an unmount/remount.
//
// atomic is injected for tests; production passes atomicWrite.
func replaceFilePreservingInode(path string, data []byte, perm os.FileMode,
	atomic func(string, []byte, os.FileMode) error) (bool, error) {
	err := atomic(path, data, perm)
	if err == nil {
		return false, nil
	}
	renameErr := err
	if !errors.Is(renameErr, syscall.EBUSY) {
		return false, renameErr
	}
	if err := writeFileInPlace(path, data, perm); err != nil {
		return true, fmt.Errorf("原子替换被挂载占用（%v），原地写入也失败: %w", renameErr, err)
	}
	return true, nil
}

func writeFileInPlace(path string, data []byte, perm os.FileMode) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, perm)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Chmod(perm); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return nil
}

func readJSONFile(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSONAtomic(path string, v any, perm os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return atomicWrite(path, b, perm)
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// markControl sets SO_MARK on sockets created by the process. The firewall
// returns early for sockets carrying noadMark, which prevents our upstream
// traffic from being redirected back into the local filter (a loop).
var disableMarkForTests bool

func markControl(network, address string, c syscall.RawConn) error {
	if disableMarkForTests {
		return nil
	}
	var serr error
	if err := c.Control(func(fd uintptr) {
		serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, soMark, noadMark)
	}); err != nil {
		return err
	}
	return serr
}

func markedDialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{Timeout: timeout, Control: markControl}
}

func testMarkSupport() error {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, soMark, noadMark); err != nil {
		return fmt.Errorf("SO_MARK unavailable: %w", err)
	}
	return nil
}

const upstreamProbeAttemptTimeout = 2 * time.Second

// A well-known public resolver on the DNS port. This is deliberately unrelated
// to the configured forwarders: redirect verification only needs an unmarked
// packet addressed to some port-53 server, which the firewall must intercept.
var localDNSRedirectTarget = "223.5.5.5:53"

// testMarkedUpstream verifies two critical assumptions before redirects are
// left active: SO_MARK succeeds, and sockets carrying our high-bit fwmark still
// follow Android's default network routing. Every configured endpoint is
// tried, each with a bounded timeout, so an unreachable first choice cannot
// mask a later working resolver.
func testMarkedUpstream(cfg Config) error {
	query, id := buildDNSQuery("example.com", 1)
	upstreams := normalizeUpstreamList(cfg.DNSUpstreams)
	var lastErr error
	for _, up := range upstreams {
		reply, err := exchangeRawDNSOne(context.Background(), query, upstreamEndpoint(up), "udp", time.Now().Add(upstreamProbeAttemptTimeout))
		if err == nil && len(reply) >= 12 && binary.BigEndian.Uint16(reply[0:2]) == id && dnsFlags(reply)&0x8000 != 0 {
			return nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("invalid reply from %s", up)
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no upstream replied")
	}
	return lastErr
}

// testLocalDNSRedirect verifies the full local DNS path while redirects are
// installed: an unmarked UDP query to a public upstream must be redirected to
// our resolver, which answers the reserved self-test rule with 0.0.0.0. If iptables
// rules were removed or the local resolver is unhealthy, the query would
// bypass us or fail, and the caller can take redirects down safely. The probe
// target is independent of the configured upstream list, which may use custom
// ports or begin with an IPv6-only address.
func testLocalDNSRedirect(cfg Config) error {
	query, id := buildDNSQuery(dnsSelfTestName, 1)
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.Dial("udp", localDNSRedirectTarget)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write(query); err != nil {
		return err
	}
	buf := make([]byte, 2048)
	n, err := c.Read(buf)
	if err != nil {
		return err
	}
	if n < 12 || binary.BigEndian.Uint16(buf[:2]) != id {
		return fmt.Errorf("local DNS redirect probe returned an invalid response")
	}
	ips, err := parseDNSAnswers(buf[:n])
	if err != nil {
		return err
	}
	for _, ip := range ips {
		if ip.Equal(net.IPv4zero) {
			return nil
		}
	}
	return fmt.Errorf("local DNS redirect probe was not answered by NoAd")
}

func ctxWithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, d)
}

func copyLimited(dst io.Writer, src io.Reader, limit int64) (int64, error) {
	return io.Copy(dst, io.LimitReader(src, limit))
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	f := float64(n)
	for _, u := range units {
		f /= 1024
		if f < 1024 || u == "TB" {
			if f >= 100 {
				return fmt.Sprintf("%.0f %s", f, u)
			}
			if f >= 10 {
				return fmt.Sprintf("%.1f %s", f, u)
			}
			return fmt.Sprintf("%.2f %s", f, u)
		}
	}
	return fmt.Sprintf("%d B", n)
}

func normalizeHost(host string) string {
	h := strings.TrimSpace(strings.ToLower(host))
	h = strings.TrimSuffix(h, ".")
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	}
	return h
}

func hostWithoutPort(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return normalizeHost(h)
	}
	return normalizeHost(hostport)
}

var errBusy = errors.New("busy")

// appendLog writes a timestamped diagnostic line to dataDir/log/<name>.
// Logging failures are deliberately ignored: diagnostics must never break
// filtering or cleanup.
func appendLog(dataDir, name, format string, args ...any) {
	if dataDir == "" {
		return
	}
	dir := filepath.Join(dataDir, "log")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	line := fmt.Sprintf(format, args...)
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), line)
}

// withFileLock runs fn while holding a non-blocking exclusive flock. It is used
// to serialize hosts rebuilds and cache cleanup between the daemon and CLI/app
// initiated operations.
func withFileLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return errBusy
		}
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

// acquireDaemonLock acquires a non-blocking exclusive lock that remains held
// for the lifetime of the daemon. Closing the returned file releases the lock.
// It returns errBusy if another NoAd daemon already owns the lock.
func acquireDaemonLock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errBusy
		}
		return nil, err
	}
	_ = f.Truncate(0)
	_, _ = f.WriteString(fmt.Sprintf("%d\n", os.Getpid()))
	return f, nil
}

func fileSignature(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return "missing"
	}
	ino := uint64(0)
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		ino = sys.Ino
	}
	return fmt.Sprintf("%d:%d:%d", st.ModTime().UnixNano(), st.Size(), ino)
}
