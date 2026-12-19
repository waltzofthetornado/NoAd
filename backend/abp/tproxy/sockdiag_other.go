//go:build !linux

package tproxy

import (
	"errors"
	"net/netip"
)

// Lookup is only available on Linux.
func Lookup(uint8, netip.AddrPort) ([]SockDiagResult, error) {
	return nil, errors.New("tproxy: only supported on Linux")
}

// ClientUID is only available on Linux.
func ClientUID(string, netip.AddrPort, netip.AddrPort) (uint32, uint32, bool) {
	return 0, 0, false
}
