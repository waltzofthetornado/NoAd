//go:build !linux

package socketmark

import (
	"errors"
	"syscall"
)

func control(int) func(network, address string, c syscall.RawConn) error {
	return func(_, _ string, _ syscall.RawConn) error {
		return errors.New("socketmark: only supported on Linux")
	}
}
