// Package tproxy implements the Linux-only pieces of per-app DNS takeover:
// UID policy-routing ranges, an empty TUN device that fails open, TPROXY
// listeners that recover the original destination, and NETLINK_SOCK_DIAG
// owner lookups. Build-tagged stubs keep the package compilable off Linux.
package tproxy

import "sort"

const (
	// DefaultMinUID keeps root, netd, radio, dns, network_stack and the other
	// system UIDs (0-9999) out of the default interception range.
	DefaultMinUID = 10000
	// DefaultMaxUID covers work profiles and HyperOS dual apps (99900000+)
	// while leaving the reserved 0xFFFFFFFF UID alone.
	DefaultMaxUID = 0xFFFFFFFE
)

// UIDRange is an inclusive start..end range of Linux UIDs.
type UIDRange struct {
	Start uint32
	End   uint32
}

// BuildUIDRanges returns the minimal sorted set of UID ranges to intercept
// inside [min, max]. With whitelist only the listed UIDs are kept; otherwise
// every UID except the listed ones is kept. Exempt ranges (the resolver's own
// UID, system reservations) are always removed.
func BuildUIDRanges(uids []uint32, whitelist bool, min, max uint32, exempt []UIDRange) []UIDRange {
	if min > max {
		return nil
	}
	var keep []UIDRange
	if whitelist {
		for _, uid := range uids {
			if uid >= min && uid <= max {
				keep = append(keep, UIDRange{Start: uid, End: uid})
			}
		}
	} else {
		keep = []UIDRange{{Start: min, End: max}}
		for _, uid := range uids {
			if uid >= min && uid <= max {
				keep = subtractRanges(keep, UIDRange{Start: uid, End: uid})
			}
		}
	}
	for _, r := range exempt {
		if r.Start < min {
			r.Start = min
		}
		if r.End > max {
			r.End = max
		}
		if r.Start <= r.End {
			keep = subtractRanges(keep, r)
		}
	}
	return mergeRanges(keep)
}

// mergeRanges sorts and merges overlapping or adjacent ranges.
func mergeRanges(in []UIDRange) []UIDRange {
	if len(in) == 0 {
		return nil
	}
	sort.Slice(in, func(i, j int) bool {
		if in[i].Start == in[j].Start {
			return in[i].End < in[j].End
		}
		return in[i].Start < in[j].Start
	})
	out := in[:1]
	for _, r := range in[1:] {
		last := &out[len(out)-1]
		// uint64 avoids an overflow when last.End is the UID maximum.
		if uint64(r.Start) <= uint64(last.End)+1 {
			if r.End > last.End {
				last.End = r.End
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// subtractRanges removes cut from set, splitting a range when cut is inside.
func subtractRanges(set []UIDRange, cut UIDRange) []UIDRange {
	out := make([]UIDRange, 0, len(set)+1)
	for _, r := range set {
		if cut.End < r.Start || cut.Start > r.End {
			out = append(out, r)
			continue
		}
		if cut.Start > r.Start {
			out = append(out, UIDRange{Start: r.Start, End: cut.Start - 1})
		}
		if cut.End < r.End {
			out = append(out, UIDRange{Start: cut.End + 1, End: r.End})
		}
	}
	return out
}
