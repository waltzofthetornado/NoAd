//go:build !linux

package tproxy

import "errors"

// errRulesUnsupported is returned by every policy-routing helper off Linux.
var errRulesUnsupported = errors.New("tproxy: policy routing rules are only supported on Linux")

// InstallRules is only available on Linux.
func InstallRules(RuleConfig, []UIDRange) error { return errRulesUnsupported }

// RemoveRules is only available on Linux.
func RemoveRules(RuleConfig, []UIDRange) error { return errRulesUnsupported }

// CleanupPriority is only available on Linux.
func CleanupPriority(uint32) error { return errRulesUnsupported }

// ProbeRule is only available on Linux.
func ProbeRule() error { return errRulesUnsupported }
