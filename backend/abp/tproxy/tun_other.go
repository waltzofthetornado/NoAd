//go:build !linux

package tproxy

import "errors"

// TUN is only available on Linux.
type TUN struct{}

// OpenTUN is only available on Linux.
func OpenTUN(string) (*TUN, error) { return nil, errors.New("tproxy: only supported on Linux") }

// Name is only available on Linux.
func (t *TUN) Name() string { return "" }

// Close is only available on Linux.
func (t *TUN) Close() error { return nil }
