package main

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	soOriginalDst = 80
)

type clientHelloInfo struct {
	SNI               string
	HasECH            bool
	ALPN              []string
	LegacyVersion     uint16
	CipherSuites      []uint16
	SupportedVersions []uint16
}

func (i clientHelloInfo) SupportsHTTP() bool {
	if len(i.ALPN) == 0 {
		// Clients without ALPN fall back to HTTP/1.1.
		return true
	}
	for _, p := range i.ALPN {
		if p == "h2" || p == "http/1.1" {
			return true
		}
	}
	return false
}

// mirrorNextProtos returns only the HTTP protocols that both the client and
// NoAd support, preserving the client's preference order.
func (i clientHelloInfo) mirrorNextProtos() []string {
	var out []string
	for _, p := range i.ALPN {
		if p != "h2" && p != "http/1.1" {
			continue
		}
		seen := false
		for _, existing := range out {
			if existing == p {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, p)
		}
	}
	return out
}

// tlsVersionRange limits the MITM server to certificate-authenticated TLS
// versions that the client actually offered. TLS 1.2 and 1.3 are the only
// versions NoAd can terminate.
func (i clientHelloInfo) tlsVersionRange() (uint16, uint16, bool) {
	if len(i.SupportedVersions) == 0 {
		if i.LegacyVersion == 0 {
			// Zero value used by older synthetic callers/tests.
			return tls.VersionTLS12, tls.VersionTLS13, true
		}
		if i.LegacyVersion < tls.VersionTLS12 {
			return 0, 0, false
		}
		return tls.VersionTLS12, tls.VersionTLS12, true
	}
	has12, has13 := false, false
	for _, v := range i.SupportedVersions {
		switch v {
		case tls.VersionTLS12:
			has12 = true
		case tls.VersionTLS13:
			has13 = true
		}
	}
	if !has12 && !has13 {
		return 0, 0, false
	}
	switch {
	case has13 && !has12:
		return tls.VersionTLS13, tls.VersionTLS13, true
	case has13:
		return tls.VersionTLS12, tls.VersionTLS13, true
	default:
		return tls.VersionTLS12, tls.VersionTLS12, true
	}
}

// tlsMirrorCipherSuites returns the ECDSA-capable TLS 1.2 suites offered by
// the client that Go can actually negotiate.
func tlsMirrorCipherSuites(client []uint16) []uint16 {
	available := make(map[uint16]bool)
	for _, cs := range tls.CipherSuites() {
		if !strings.Contains(cs.Name, "ECDHE_ECDSA") {
			continue
		}
		for _, v := range cs.SupportedVersions {
			if v == tls.VersionTLS12 {
				available[cs.ID] = true
				break
			}
		}
	}
	var out []uint16
	seen := make(map[uint16]bool)
	for _, id := range client {
		if available[id] && !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out
}

func (i clientHelloInfo) mirrorTLSCompatible() bool {
	_, maxVersion, ok := i.tlsVersionRange()
	if !ok {
		return false
	}
	if maxVersion >= tls.VersionTLS13 {
		return true
	}
	if len(i.CipherSuites) == 0 {
		// Synthetic callers without a parsed ClientHello.
		return true
	}
	return len(tlsMirrorCipherSuites(i.CipherSuites)) > 0
}

func (i clientHelloInfo) mirrorTLSConfig(leaf *tls.Certificate) *tls.Config {
	minVersion, maxVersion, ok := i.tlsVersionRange()
	if !ok {
		minVersion, maxVersion = tls.VersionTLS12, tls.VersionTLS12
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{*leaf},
		MinVersion:   minVersion,
		MaxVersion:   maxVersion,
		NextProtos:   i.mirrorNextProtos(),
	}
	if suites := tlsMirrorCipherSuites(i.CipherSuites); len(suites) > 0 {
		cfg.CipherSuites = suites
	}
	return cfg
}

// readClientHello reads the first TLS flight without consuming any bytes past
// the ClientHello. It returns the exact consumed record bytes so a transparent
// tunnel can replay them to the real server when decryption is not desired.
func readClientHello(c net.Conn) (clientHelloInfo, []byte, error) {
	var info clientHelloInfo
	raw := make([]byte, 0, 2048)
	hs := make([]byte, 0, 2048)
	hsLen := -1
	for {
		var hdr [5]byte
		if _, err := io.ReadFull(c, hdr[:]); err != nil {
			return info, raw, err
		}
		if hdr[0] != 0x16 {
			return info, raw, fmt.Errorf("not a TLS handshake record")
		}
		if hdr[1] != 0x03 {
			return info, raw, fmt.Errorf("unsupported TLS record version")
		}
		l := int(binary.BigEndian.Uint16(hdr[3:5]))
		if l <= 0 || l > 18432 || len(hs)+l > 262144 {
			return info, raw, fmt.Errorf("invalid TLS record length")
		}
		payload := make([]byte, l)
		if _, err := io.ReadFull(c, payload); err != nil {
			return info, raw, err
		}
		raw = append(raw, hdr[:]...)
		raw = append(raw, payload...)
		hs = append(hs, payload...)
		if hsLen < 0 {
			if len(hs) < 4 {
				continue
			}
			if hs[0] != 0x01 {
				return info, raw, fmt.Errorf("first handshake message is not ClientHello")
			}
			hsLen = 4 + int(hs[1])<<16 + int(hs[2])<<8 + int(hs[3])
			if hsLen > 131072 {
				return info, raw, fmt.Errorf("ClientHello too large")
			}
		}
		if len(hs) >= hsLen {
			break
		}
	}
	if len(hs) < 4 {
		return info, raw, fmt.Errorf("incomplete ClientHello")
	}
	body := hs[4:hsLen]
	info, err := parseClientHelloBody(body)
	if err != nil {
		return clientHelloInfo{}, raw, err
	}
	return info, raw, nil
}

func parseClientHelloBody(body []byte) (clientHelloInfo, error) {
	var info clientHelloInfo
	if len(body) < 34 {
		return info, fmt.Errorf("ClientHello too short")
	}
	info.LegacyVersion = binary.BigEndian.Uint16(body[0:2])
	off := 34 // legacy_version + random
	if off >= len(body) {
		return info, fmt.Errorf("missing session id")
	}
	sidLen := int(body[off])
	off++
	if off+sidLen > len(body) {
		return info, fmt.Errorf("bad session id")
	}
	off += sidLen
	if off+2 > len(body) {
		return info, fmt.Errorf("missing cipher suites")
	}
	csLen := int(binary.BigEndian.Uint16(body[off : off+2]))
	off += 2
	if csLen == 0 || csLen%2 != 0 || off+csLen > len(body) {
		return info, fmt.Errorf("bad cipher suites")
	}
	for i := 0; i < csLen; i += 2 {
		info.CipherSuites = append(info.CipherSuites, binary.BigEndian.Uint16(body[off+i:off+i+2]))
	}
	off += csLen
	if off >= len(body) {
		return info, fmt.Errorf("missing compression methods")
	}
	cmLen := int(body[off])
	off++
	if cmLen == 0 || off+cmLen > len(body) {
		return info, fmt.Errorf("bad compression methods")
	}
	off += cmLen
	if off == len(body) {
		return info, nil // No extensions, legal in old TLS.
	}
	if off+2 > len(body) {
		return info, fmt.Errorf("missing extensions length")
	}
	extTotal := int(binary.BigEndian.Uint16(body[off : off+2]))
	off += 2
	if off+extTotal > len(body) {
		return info, fmt.Errorf("extensions truncated")
	}
	end := off + extTotal
	for off+4 <= end {
		typ := binary.BigEndian.Uint16(body[off : off+2])
		el := int(binary.BigEndian.Uint16(body[off+2 : off+4]))
		off += 4
		if off+el > end {
			return info, fmt.Errorf("extension truncated")
		}
		ext := body[off : off+el]
		switch typ {
		case 0x0000:
			sni, err := parseSNIExtension(ext)
			if err == nil {
				info.SNI = sni
			}
		case 0xfe0d:
			// Encrypted ClientHello. A MITM of the outer ClientHello would
			// break ECH-capable clients, so always pass these through.
			info.HasECH = true
		case 0x0010:
			if alpn, err := parseALPNExtension(ext); err == nil {
				info.ALPN = alpn
			}
		case 0x002b:
			if versions, err := parseSupportedVersionsExtension(ext); err == nil {
				info.SupportedVersions = versions
			}
		}
		off += el
	}
	return info, nil
}

func parseALPNExtension(ext []byte) ([]string, error) {
	if len(ext) < 2 {
		return nil, fmt.Errorf("ALPN too short")
	}
	listLen := int(binary.BigEndian.Uint16(ext[:2]))
	if listLen == 0 || 2+listLen > len(ext) {
		return nil, fmt.Errorf("bad ALPN list")
	}
	off := 2
	end := 2 + listLen
	var protocols []string
	for off < end {
		if off+1 > end {
			return nil, fmt.Errorf("bad ALPN protocol length")
		}
		n := int(ext[off])
		off++
		if n == 0 || off+n > end {
			return nil, fmt.Errorf("bad ALPN protocol")
		}
		protocols = append(protocols, string(ext[off:off+n]))
		off += n
	}
	return protocols, nil
}

func parseSupportedVersionsExtension(ext []byte) ([]uint16, error) {
	if len(ext) < 3 {
		return nil, fmt.Errorf("supported_versions too short")
	}
	n := int(ext[0])
	if n == 0 || n%2 != 0 || 1+n > len(ext) {
		return nil, fmt.Errorf("bad supported_versions list")
	}
	out := make([]uint16, 0, n/2)
	for off := 1; off < 1+n; off += 2 {
		out = append(out, binary.BigEndian.Uint16(ext[off:off+2]))
	}
	return out, nil
}

func parseSNIExtension(ext []byte) (string, error) {
	if len(ext) < 2 {
		return "", fmt.Errorf("SNI too short")
	}
	listLen := int(binary.BigEndian.Uint16(ext[:2]))
	if listLen == 0 || 2+listLen > len(ext) {
		return "", fmt.Errorf("bad SNI list")
	}
	off := 2
	for off+3 <= 2+listLen {
		nameType := ext[off]
		nameLen := int(binary.BigEndian.Uint16(ext[off+1 : off+3]))
		off += 3
		if off+nameLen > 2+listLen {
			return "", fmt.Errorf("bad SNI name")
		}
		if nameType == 0 && nameLen > 0 {
			name := strings.ToLower(strings.TrimSuffix(string(ext[off:off+nameLen]), "."))
			if len(name) > 253 {
				return "", fmt.Errorf("SNI too long")
			}
			return name, nil
		}
		off += nameLen
	}
	return "", fmt.Errorf("no host_name SNI")
}

// getOriginalDst reads SO_ORIGINAL_DST from a connection redirected by
// iptables REDIRECT. It returns nil on any failure so callers can fall back to
// resolving the SNI/Host through the marked DNS resolver.
func getOriginalDst(c net.Conn) (net.IP, int) {
	tc, ok := c.(*net.TCPConn)
	if !ok {
		return nil, 0
	}
	raw, err := tc.SyscallConn()
	if err != nil {
		return nil, 0
	}
	levels := []uintptr{syscall.SOL_IP, syscall.SOL_IPV6}
	if la, ok := tc.LocalAddr().(*net.TCPAddr); ok && la.IP.To4() == nil {
		levels = []uintptr{syscall.SOL_IPV6, syscall.SOL_IP}
	}
	var outIP net.IP
	outPort := 0
	for _, level := range levels {
		var buf [128]byte
		olen := uint32(len(buf))
		var errno syscall.Errno
		ctrlErr := raw.Control(func(fd uintptr) {
			_, _, errno = syscall.Syscall6(
				syscall.SYS_GETSOCKOPT,
				fd,
				level,
				soOriginalDst,
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(unsafe.Pointer(&olen)),
				0,
			)
		})
		if ctrlErr != nil || errno != 0 || olen < 8 {
			continue
		}
		family := binary.NativeEndian.Uint16(buf[0:2])
		port := int(binary.BigEndian.Uint16(buf[2:4]))
		switch family {
		case syscall.AF_INET:
			ip := make(net.IP, 4)
			copy(ip, buf[4:8])
			outIP = ip
			outPort = port
		case syscall.AF_INET6:
			if olen < 24 {
				continue
			}
			ip := make(net.IP, 16)
			copy(ip, buf[8:24])
			outIP = ip
			outPort = port
		default:
			continue
		}
		if outIP != nil && outPort != 0 {
			return outIP, outPort
		}
	}
	return nil, 0
}

type replayConn struct {
	net.Conn
	mu   sync.Mutex
	buf  []byte
	meta *connMeta
}

func (r *replayConn) Read(p []byte) (int, error) {
	r.mu.Lock()
	if len(r.buf) > 0 {
		n := copy(p, r.buf)
		r.buf = r.buf[n:]
		r.mu.Unlock()
		return n, nil
	}
	r.mu.Unlock()
	return r.Conn.Read(p)
}

// sourceMeta lets net/http's ConnContext recover the connection metadata from
// the *tls.Conn after the ClientHello has been replayed.
func (r *replayConn) sourceMeta() *connMeta {
	return r.meta
}

func (e *ProxyEngine) handleTLSConn(client net.Conn) {
	origIP, origPort := getOriginalDst(client)
	meta := newConnMeta("https", origIP, origPort)

	_ = client.SetReadDeadline(time.Now().Add(10 * time.Second))
	hello, raw, err := readClientHello(client)
	if err != nil {
		// If we at least captured a prefix and have a destination, pass it
		// through instead of turning an odd client into a broken connection.
		if len(raw) > 0 {
			e.rawTunnel(client, raw, meta, "", 443)
		} else {
			_ = client.Close()
		}
		return
	}
	host := normalizeHost(hello.SNI)
	hostMatch := e.hosts.Match(host)

	if hostMatch.IsBlocked() {
		if e.ruleLog != nil {
			e.ruleLog.logf("TLS sni=%q host规则[%s] 动作=拦截(TLS告警)", host, hostMatchText(hostMatch))
		}
		if e.stats != nil {
			e.stats.HTTPSConnection(true, false)
		}
		sendTLSAlert(client)
		_ = client.Close()
		return
	}

	decision := e.decideMITM(host, hello)
	if !decision.MITM {
		if e.ruleLog != nil {
			e.ruleLog.logf("%s", tlsDecisionLogText(host, hostMatch, decision))
		}
		if host != "" {
			if e.stats != nil {
				e.stats.HTTPSConnection(false, false)
			}
		}
		e.rawTunnel(client, raw, meta, host, 443)
		return
	}
	if e.ruleLog != nil {
		e.ruleLog.logf("%s", tlsDecisionLogText(host, hostMatch, decision))
	}

	// Deep inspection: terminate TLS with a per-host certificate and hand the
	// decrypted HTTP stream to the HTTP filter server.
	leaf, err := e.ca.Leaf(host)
	if err != nil {
		if e.stats != nil {
			e.stats.HTTPSConnection(false, false)
		}
		_ = client.Close()
		return
	}
	replay := &replayConn{Conn: client, buf: raw, meta: meta}
	tlsConn := tls.Server(replay, hello.mirrorTLSConfig(leaf))
	hsCtx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
	err = tlsConn.HandshakeContext(hsCtx)
	cancel()
	if err != nil {
		if e.stats != nil {
			e.stats.HTTPSConnection(false, false)
		}
		e.temporarilyBypassMITM(host)
		log.Printf("HTTPS 解密握手失败，暂时绕过该域名 %s: %v", host, err)
		_ = client.Close()
		return
	}
	_ = tlsConn.SetDeadline(time.Time{})
	if e.stats != nil {
		e.stats.HTTPSConnection(false, true)
	}
	meta.sni = host
	if !e.mitmQueue.Push(tlsConn) {
		_ = tlsConn.Close()
	}
}

// shouldMITM decides whether a TLS connection should be terminated locally.
// HTTP clients are decrypted regardless of URL rules; HTTP/2-only clients are
// supported. ECH, allowlisted, bypassed, and temporarily bypassed hosts are
// passed through untouched.
func (e *ProxyEngine) shouldMITM(host string, hello clientHelloInfo) bool {
	return e.decideMITM(host, hello).MITM
}

type tlsMITMDecision struct {
	MITM       bool
	Reason     string
	BypassRule string
}

func (e *ProxyEngine) decideMITM(host string, hello clientHelloInfo) tlsMITMDecision {
	if e.mode != "mitm" {
		return tlsMITMDecision{Reason: "模式非mitm"}
	}
	if e.ca == nil {
		return tlsMITMDecision{Reason: "CA不可用"}
	}
	if host == "" {
		return tlsMITMDecision{Reason: "无SNI"}
	}
	if !isValidDomain(host) {
		return tlsMITMDecision{Reason: "无效域名"}
	}
	if hello.HasECH {
		return tlsMITMDecision{Reason: "ECH"}
	}
	if !hello.SupportsHTTP() {
		return tlsMITMDecision{Reason: "不支持HTTP"}
	}
	if e.hosts != nil && e.hosts.Allowed(host) {
		return tlsMITMDecision{Reason: "白名单"}
	}
	if rule, ok := e.bypass.MatchSuffix(host); ok {
		return tlsMITMDecision{Reason: "HTTPS绕过", BypassRule: rule}
	}
	if e.mitmAutoBypassed(host) {
		return tlsMITMDecision{Reason: "自动绕过"}
	}
	if !hello.mirrorTLSCompatible() {
		return tlsMITMDecision{Reason: "TLS参数不兼容"}
	}
	return tlsMITMDecision{MITM: true, Reason: "解密"}
}

func tlsDecisionLogText(host string, hostMatch HostMatch, decision tlsMITMDecision) string {
	text := fmt.Sprintf("TLS sni=%q host规则[%s]", host, hostMatchText(hostMatch))
	action := "直连"
	switch decision.Reason {
	case "HTTPS绕过":
		text += fmt.Sprintf(" 命中 HTTPS绕过规则 规则=%q", decision.BypassRule)
	case "自动绕过":
		text += " 命中 自动绕过"
	case "解密":
		text += " 未命中 HTTPS绕过规则 未命中 自动绕过"
		action = "解密"
	default:
		text += " 原因=" + decision.Reason
	}
	return text + " 动作=" + action
}

func sendTLSAlert(c net.Conn) {
	// Fatal handshake_failure alert; harmless if the client has already gone.
	_, _ = c.Write([]byte{0x15, 0x03, 0x03, 0x00, 0x02, 0x02, 0x28})
}

func (e *ProxyEngine) rawTunnel(client net.Conn, initial []byte, meta *connMeta, sni string, fallbackPort int) {
	ip, port, err := e.targetFor(sni, meta, fallbackPort)
	if err != nil {
		_ = client.Close()
		return
	}
	dialer := markedDialer(10 * time.Second)
	upstream, err := dialer.DialContext(e.ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		_ = client.Close()
		return
	}
	_ = client.SetDeadline(time.Time{})
	if len(initial) > 0 {
		if _, err := upstream.Write(initial); err != nil {
			_ = upstream.Close()
			_ = client.Close()
			return
		}
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(upstream, client)
		if cw, ok := upstream.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			_ = upstream.Close()
		}
		close(done)
	}()
	_, _ = io.Copy(client, upstream)
	if cw, ok := client.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	<-done
	_ = upstream.Close()
	_ = client.Close()
}
