package tproxy

import "noad/abp/socketmark"

// Policy-routing defaults for per-app DNS TPROXY. Android's /system/bin/ip is
// iproute2-ss171113, which rejects `ip rule ... dport`; the resolver therefore
// installs these rules itself over NETLINK_ROUTE (see netlink_rules_linux.go).
const (
	// DefaultRulePriority sits after local proxy rules (100-200) and before
	// netd's EXPLICIT_NETWORK rules (10000-16000), so an app's own network
	// selection still wins.
	DefaultRulePriority = 9000
	// DefaultRouteTable is a routing table no other Android component uses.
	// Android uses 1000+, the kernel reserves 253-255.
	DefaultRouteTable = 236
	// DefaultBypassMark is the SO_MARK applied to the resolver's own upstream
	// sockets. It is reused as the policy-rule FRA_FWMASK, so those sockets
	// skip the per-app rules and keep the system route.
	DefaultBypassMark = socketmark.DefaultBypassMark
)

// RuleConfig describes the IPv4 policy-routing rules installed for per-app
// DNS TPROXY.
type RuleConfig struct {
	// Priority is the FRA_PRIORITY of every installed rule.
	Priority uint32
	// Table is the FRA_TABLE the matching packets are routed through.
	Table uint32
	// BypassMark is the FRA_FWMASK that keeps marked sockets out of the rules.
	// FRA_FWMARK itself is always zero: the rule matches unmarked sockets.
	BypassMark uint32
}

// DefaultRuleConfig returns the Android-safe defaults for per-app TPROXY.
func DefaultRuleConfig() RuleConfig {
	return RuleConfig{
		Priority:   DefaultRulePriority,
		Table:      DefaultRouteTable,
		BypassMark: DefaultBypassMark,
	}
}
