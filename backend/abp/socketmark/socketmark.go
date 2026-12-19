// Package socketmark builds the SO_MARK socket option used to keep the
// resolver's own upstream traffic out of per-app policy routing.
package socketmark

import "syscall"

// DefaultBypassMark is the SO_MARK for the resolver's own upstream sockets.
// The high bit sits outside the low 20 fwmark bits Android uses for network
// selection, so the mark only excludes those sockets from per-app rules.
const DefaultBypassMark = 0x20000000

// Control returns a net.Dialer control hook that sets SO_MARK on the socket.
// A non-positive mark returns nil, so callers can pass it unconditionally.
func Control(mark int) func(network, address string, c syscall.RawConn) error {
	if mark <= 0 {
		return nil
	}
	return control(mark)
}
