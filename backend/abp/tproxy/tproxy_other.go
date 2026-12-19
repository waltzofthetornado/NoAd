//go:build !linux

package tproxy

import (
	"errors"
	"net"
	"net/netip"
)

var errUnsupported = errors.New("tproxy: only supported on Linux")

// ListenUDP is only available on Linux.
func ListenUDP(string) (*UDPConn, error) { return nil, errUnsupported }

// ListenTCP is only available on Linux.
func ListenTCP(string) (net.Listener, error) { return nil, errUnsupported }

// Reply is only available on Linux.
func (c *UDPConn) Reply(netip.AddrPort, netip.AddrPort, []byte) error { return errUnsupported }
