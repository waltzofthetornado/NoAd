//go:build linux

package tproxy

import (
	"fmt"
	"net/netip"

	"golang.org/x/sys/unix"
)

// Lookup sends one INET_DIAG dump and returns the sockets whose remote address
// is dst. It talks to the kernel only; no DNS or network traffic is involved.
func Lookup(protocol uint8, dst netip.AddrPort) ([]SockDiagResult, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return nil, fmt.Errorf("tproxy: netlink socket: %w", err)
	}
	defer unix.Close(fd)
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, fmt.Errorf("tproxy: bind netlink: %w", err)
	}
	if err := unix.Sendto(fd, sockDiagRequest(protocol, dst), 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, fmt.Errorf("tproxy: send sock_diag: %w", err)
	}
	var out []SockDiagResult
	buf := make([]byte, 32*1024)
	for {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if err != nil {
			return out, fmt.Errorf("tproxy: read sock_diag: %w", err)
		}
		entries, done, perr := parseSockDiagResp(buf[:n])
		out = append(out, entries...)
		if perr != nil {
			return out, perr
		}
		if done {
			return out, nil
		}
	}
}

// ClientUID identifies the owner UID and fwmark of the socket that sent a
// query from src to dst. ok is false when no live socket matches; a marked
// socket (the resolver's own upstream) is reported so the caller can skip it.
func ClientUID(proto string, src, dst netip.AddrPort) (uid, mark uint32, ok bool) {
	protocol := uint8(ipProtoUDP)
	if proto == "tcp" {
		protocol = ipProtoTCP
	}
	results, err := Lookup(protocol, dst)
	if err != nil {
		return 0, 0, false
	}
	for _, r := range results {
		if r.Src == src && r.Dst == dst {
			return r.UID, r.Mark, true
		}
	}
	return 0, 0, false
}
