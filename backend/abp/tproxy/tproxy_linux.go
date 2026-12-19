//go:build linux

package tproxy

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"syscall"

	"golang.org/x/sys/unix"
)

// ListenUDP binds a transparent UDP socket. IP_TRANSPARENT allows accepting
// TPROXY-redirected packets, IP_RECVORIGDSTADDR exposes their original
// destination as a control message.
func ListenUDP(addr string) (*UDPConn, error) {
	pc, err := listenPacket(context.Background(), "udp", addr, func(fd uintptr) error {
		if err := unix.SetsockoptInt(int(fd), unix.SOL_IP, unix.IP_TRANSPARENT, 1); err != nil {
			return err
		}
		return unix.SetsockoptInt(int(fd), unix.SOL_IP, unix.IP_RECVORIGDSTADDR, 1)
	})
	if err != nil {
		return nil, err
	}
	conn, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close()
		return nil, fmt.Errorf("tproxy: unexpected packet connection %T", pc)
	}
	return &UDPConn{conn: conn}, nil
}

// ListenTCP binds a transparent TCP listener; an accepted connection's
// LocalAddr is the original destination.
func ListenTCP(addr string) (net.Listener, error) {
	lc := net.ListenConfig{Control: rawControl(func(fd uintptr) error {
		return unix.SetsockoptInt(int(fd), unix.SOL_IP, unix.IP_TRANSPARENT, 1)
	})}
	return lc.Listen(context.Background(), "tcp", addr)
}

func listenPacket(ctx context.Context, network, addr string, opts func(uintptr) error) (net.PacketConn, error) {
	lc := net.ListenConfig{Control: rawControl(opts)}
	return lc.ListenPacket(ctx, network, addr)
}

func rawControl(opts func(uintptr) error) func(string, string, syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) error {
		var sockErr error
		if err := c.Control(func(fd uintptr) { sockErr = opts(fd) }); err != nil {
			return err
		}
		return sockErr
	}
}

// Reply sends b to src as if it came from dst. A TPROXY client receives the
// response on a socket connected to the original destination, so the reply
// source must equal dst: an IP_TRANSPARENT socket bound to dst provides it.
// The socket is short-lived: DNS traffic is bursty and a cached socket per
// destination would need revalidation the kernel does not offer.
func (c *UDPConn) Reply(src, dst netip.AddrPort, b []byte) error {
	if !src.Addr().Is4() || !dst.Addr().Is4() {
		return fmt.Errorf("tproxy: reply supports IPv4 only")
	}
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.IPPROTO_UDP)
	if err != nil {
		return fmt.Errorf("tproxy: reply socket: %w", err)
	}
	defer unix.Close(fd)
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("tproxy: reply SO_REUSEADDR: %w", err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_TRANSPARENT, 1); err != nil {
		return fmt.Errorf("tproxy: reply IP_TRANSPARENT: %w", err)
	}
	bound := &unix.SockaddrInet4{Port: int(dst.Port()), Addr: dst.Addr().As4()}
	if err := unix.Bind(fd, bound); err != nil {
		return fmt.Errorf("tproxy: reply bind %s: %w", dst, err)
	}
	peer := &unix.SockaddrInet4{Port: int(src.Port()), Addr: src.Addr().As4()}
	if err := unix.Sendto(fd, b, 0, peer); err != nil {
		return fmt.Errorf("tproxy: reply send %s: %w", src, err)
	}
	return nil
}
