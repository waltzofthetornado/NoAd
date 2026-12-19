package tproxy

// TPROXY original-destination recovery. The parser is pure so the cmsg layout
// is unit-testable without a live transparent socket.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"unsafe"
)

const (
	// Both constants are IPPROTO_IP/IP_ORIGDSTADDR from linux/in.h.
	cmsgLevelIP        = 0
	cmsgTypeOrigDst    = 20
	sockaddrInFamily   = 2
	cmsgSockaddrInSize = 16
)

// UDPConn is a transparent UDP socket that receives packets addressed to an
// original destination other than the local address.
type UDPConn struct {
	conn *net.UDPConn
}

// ReadFrom reads one datagram and also reports the original destination
// recovered from the IP_ORIGDSTADDR control message. oob must have room for
// at least one control message (the caller owns the buffer).
func (c *UDPConn) ReadFrom(b, oob []byte) (n, oobn int, src, dst netip.AddrPort, err error) {
	n, oobn, _, src, err = c.conn.ReadMsgUDPAddrPort(b, oob)
	if err != nil {
		return n, oobn, src, dst, err
	}
	dst, err = parseOrigDstAddr(oob[:oobn])
	return n, oobn, src, dst, err
}

// LocalAddr reports the bound address (nil when the socket is not open).
func (c *UDPConn) LocalAddr() net.Addr {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.LocalAddr()
}

// Close closes the underlying socket.
func (c *UDPConn) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// parseOrigDstAddr extracts the original destination from a control buffer
// carrying IP_ORIGDSTADDR. Every supported target (arm64, amd64) is
// little-endian and 64-bit, matching the kernel's cmsghdr layout there.
//
// shortcut: no 32-bit or big-endian target; add layout selection if one is
// ever supported.
func parseOrigDstAddr(oob []byte) (netip.AddrPort, error) {
	word := int(unsafe.Sizeof(uintptr(0)))
	headerLen := word + 8 // size_t + level + type
	for len(oob) >= headerLen {
		level := int32(binary.LittleEndian.Uint32(oob[word:]))
		typ := int32(binary.LittleEndian.Uint32(oob[word+4:]))
		var msgLen int
		if word == 8 {
			msgLen = int(binary.LittleEndian.Uint64(oob[0:]))
		} else {
			msgLen = int(binary.LittleEndian.Uint32(oob[0:]))
		}
		if msgLen < headerLen || msgLen > len(oob) {
			return netip.AddrPort{}, fmt.Errorf("tproxy: bad control message length %d", msgLen)
		}
		if level == cmsgLevelIP && typ == cmsgTypeOrigDst {
			return parseSockaddrIn(oob[headerLen:msgLen])
		}
		pad := (msgLen + word - 1) &^ (word - 1)
		oob = oob[pad:]
	}
	return netip.AddrPort{}, errors.New("tproxy: no IP_ORIGDSTADDR control message")
}

func parseSockaddrIn(data []byte) (netip.AddrPort, error) {
	if len(data) < cmsgSockaddrInSize {
		return netip.AddrPort{}, fmt.Errorf("tproxy: short sockaddr_in (%d bytes)", len(data))
	}
	if family := binary.LittleEndian.Uint16(data[0:]); family != sockaddrInFamily {
		return netip.AddrPort{}, fmt.Errorf("tproxy: unexpected sockaddr family %d", family)
	}
	port := binary.BigEndian.Uint16(data[2:])
	addr, ok := netip.AddrFromSlice(data[4:8])
	if !ok {
		return netip.AddrPort{}, errors.New("tproxy: bad IPv4 address")
	}
	return netip.AddrPortFrom(addr, port), nil
}
