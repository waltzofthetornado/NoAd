package tproxy

// NETLINK_SOCK_DIAG request construction and response parsing. Everything in
// this file is pure so it can be unit-tested without a netlink socket.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
)

const (
	// sockDiagByFamily is SOCK_DIAG_BY_FAMILY from linux/sock_diag.h.
	sockDiagByFamily = 0x14
	// inetDiagMark is INET_DIAG_MARK from linux/inet_diag.h.
	inetDiagMark = 15
	// nlmsgDone/nlmsgError are the netlink control message types.
	nlmsgDone  = 3
	nlmsgError = 2

	nlmsgHdrLen    = 16
	sockDiagReqLen = 56
	inetDiagMsgLen = 72

	afInet  = 2
	afInet6 = 10

	ipProtoTCP = 6
	ipProtoUDP = 17
)

// SockDiagResult is one socket entry from an INET_DIAG dump.
type SockDiagResult struct {
	Family uint8
	State  uint8
	UID    uint32
	Mark   uint32
	Inode  uint32
	Src    netip.AddrPort
	Dst    netip.AddrPort
}

// buildSockDiagRequest fills an inet_diag_req_v2 that asks for sockets whose
// remote address is dst. states=TCP_ESTABLISHED covers connected UDP sockets.
func buildSockDiagRequest(protocol uint8, dst netip.AddrPort) []byte {
	family := uint8(afInet)
	if dst.Addr().Is6() {
		family = afInet6
	}
	req := make([]byte, sockDiagReqLen)
	req[0] = family
	req[1] = protocol
	binary.NativeEndian.PutUint32(req[4:], 1) // idiag_states
	binary.BigEndian.PutUint16(req[10:], dst.Port())
	if raw := dst.Addr().AsSlice(); len(raw) > 0 {
		copy(req[28:44], raw)
	}
	binary.NativeEndian.PutUint32(req[48:], ^uint32(0)) // idiag_cookie[0]: any
	binary.NativeEndian.PutUint32(req[52:], ^uint32(0)) // idiag_cookie[1]: any
	return req
}

// sockDiagRequest wraps the request in a netlink dump message.
func sockDiagRequest(protocol uint8, dst netip.AddrPort) []byte {
	req := buildSockDiagRequest(protocol, dst)
	msg := make([]byte, nlmsgHdrLen+len(req))
	binary.NativeEndian.PutUint32(msg[0:], uint32(len(msg)))
	binary.NativeEndian.PutUint16(msg[4:], sockDiagByFamily)
	binary.NativeEndian.PutUint16(msg[6:], 0x301) // NLM_F_REQUEST|NLM_F_DUMP
	binary.NativeEndian.PutUint32(msg[8:], 1)     // nlmsg_seq
	copy(msg[nlmsgHdrLen:], req)
	return msg
}

// parseSockDiagResp parses a NETLINK_SOCK_DIAG dump chunk. done reports that
// NLMSG_DONE was seen, so a multi-part dump can stop reading.
func parseSockDiagResp(b []byte) (out []SockDiagResult, done bool, err error) {
	for len(b) >= nlmsgHdrLen {
		msgLen := int(binary.NativeEndian.Uint32(b[0:]))
		if msgLen < nlmsgHdrLen || msgLen > len(b) {
			return out, done, fmt.Errorf("tproxy: bad netlink message length %d", msgLen)
		}
		typ := binary.NativeEndian.Uint16(b[4:])
		body := b[nlmsgHdrLen:msgLen]
		switch typ {
		case nlmsgDone:
			return out, true, nil
		case nlmsgError:
			if len(body) < 4 {
				return out, done, errors.New("tproxy: short netlink error")
			}
			if code := int32(binary.NativeEndian.Uint32(body)); code != 0 {
				return out, done, fmt.Errorf("tproxy: netlink error %d", -code)
			}
		case sockDiagByFamily:
			if len(body) >= inetDiagMsgLen {
				out = append(out, parseInetDiagMsg(body))
			}
		}
		pad := (msgLen + 3) &^ 3
		if pad > len(b) {
			break
		}
		b = b[pad:]
	}
	return out, done, nil
}

func parseInetDiagMsg(msg []byte) SockDiagResult {
	r := SockDiagResult{
		Family: msg[0],
		State:  msg[1],
		Src:    sockDiagAddr(msg[4:6], msg[8:24], msg[0]),
		Dst:    sockDiagAddr(msg[6:8], msg[24:40], msg[0]),
		UID:    binary.NativeEndian.Uint32(msg[64:]),
		Inode:  binary.NativeEndian.Uint32(msg[68:]),
	}
	for attrs := msg[inetDiagMsgLen:]; len(attrs) >= 4; {
		attrLen := int(binary.NativeEndian.Uint16(attrs[0:]))
		attrType := binary.NativeEndian.Uint16(attrs[2:])
		if attrLen < 4 || attrLen > len(attrs) {
			break
		}
		if attrType == inetDiagMark && attrLen >= 8 {
			r.Mark = binary.NativeEndian.Uint32(attrs[4:])
		}
		pad := (attrLen + 3) &^ 3
		if pad > len(attrs) {
			break
		}
		attrs = attrs[pad:]
	}
	return r
}

// sockDiagAddr decodes inet_diag_sockid's port and address part.
func sockDiagAddr(portRaw, addrRaw []byte, family uint8) netip.AddrPort {
	port := binary.BigEndian.Uint16(portRaw)
	switch family {
	case afInet:
		addr, _ := netip.AddrFromSlice(addrRaw[0:4])
		return netip.AddrPortFrom(addr, port)
	case afInet6:
		addr, _ := netip.AddrFromSlice(addrRaw[0:16])
		return netip.AddrPortFrom(addr, port)
	}
	return netip.AddrPort{}
}
