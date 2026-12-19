//go:build linux

package tproxy

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// TUN is an open, intentionally unread tuntap device. The kernel tears the
// interface and every route through it down when the fd closes, so the
// resolver process exiting fails open with no cleanup ordering to get wrong.
type TUN struct {
	file *os.File
	name string
}

// OpenTUN attaches an IFF_TUN|IFF_NO_PI device to /dev/net/tun. name may be
// empty to let the kernel choose one. The device is never read from.
func OpenTUN(name string) (*TUN, error) {
	f, err := os.OpenFile("/dev/net/tun", os.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("tproxy: open /dev/net/tun: %w", err)
	}
	ifr, err := unix.NewIfreq(name)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("tproxy: tun interface name: %w", err)
	}
	ifr.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(int(f.Fd()), unix.TUNSETIFF, ifr); err != nil {
		f.Close()
		return nil, fmt.Errorf("tproxy: TUNSETIFF: %w", err)
	}
	return &TUN{file: f, name: ifr.Name()}, nil
}

// Name reports the kernel-assigned interface name.
func (t *TUN) Name() string {
	if t == nil {
		return ""
	}
	return t.name
}

// Close detaches the interface. Routes pointing at it disappear immediately.
func (t *TUN) Close() error {
	if t == nil || t.file == nil {
		return nil
	}
	return t.file.Close()
}
