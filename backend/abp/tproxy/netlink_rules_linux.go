//go:build linux

package tproxy

// IPv4 policy-routing rules installed through NETLINK_ROUTE. Android's
// /system/bin/ip is iproute2-ss171113, which rejects the `dport` argument, so
// the resolver talks to the kernel directly with RTM_NEWRULE / RTM_DELRULE.
//
// Message layout (all integers little-endian on supported architectures):
//
//	nlmsghdr                    16 bytes
//	struct fib_rule_hdr         12 bytes
//	rtattr FRA_TABLE            8  bytes (u32)
//	rtattr FRA_PRIORITY         8  bytes (u32)
//	rtattr FRA_FWMARK           8  bytes (u32 = 0)
//	rtattr FRA_FWMASK           8  bytes (u32 = bypass mark)
//	rtattr FRA_UID_RANGE        12 bytes (fib_rule_uid_range)
//	rtattr FRA_IP_PROTO         8  bytes (u8 + 3 pad)
//	rtattr FRA_DPORT_RANGE      8  bytes (fib_rule_port_range)

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

const (
	// rtnetlink message types (linux/rtnetlink.h).
	rtmNewRule = 32
	rtmDelRule = 33
	rtmGetRule = 34

	// netlink message flags (linux/netlink.h).
	nlmsgRequest = 0x1
	nlmsgAck     = 0x4
	nlmsgCreate  = 0x400
	nlmsgExcl    = 0x200
	nlmsgDump    = 0x300 // NLM_F_ROOT | NLM_F_MATCH

	// fib_rule_hdr is family, dst_len, src_len, tos, table, res1, res2,
	// action and a 32-bit flags word: 12 bytes.
	fibRuleHdrLen = 12
	// FR_ACT_TO_TBL routes matching packets through the rule's table.
	frActToTbl = 1

	// fib_rule attribute types (linux/fib_rules.h).
	fraPriority   = 6
	fraFwmark     = 10
	fraTable      = 15
	fraFwmask     = 16
	fraUIDRange   = 20
	fraIPProto    = 22
	fraDPortRange = 24

	dnsPort = 53

	// probePriority is the inert priority used by ProbeRule.
	probePriority = 31999
)

// netlinkSequence numbers every request so acknowledgements can be matched.
var netlinkSequence atomic.Uint32

func nextSequence() uint32 {
	return netlinkSequence.Add(1)
}

// ruleSpec is one policy rule: a UID range, one IP protocol and the DNS port.
type ruleSpec struct {
	Config RuleConfig
	Proto  uint8
	UID    UIDRange
	DPort  uint16
}

// message encodes spec as an RTM_NEWRULE / RTM_DELRULE request.
func (s ruleSpec) message(typ, flags uint16, seq uint32) []byte {
	body := make([]byte, fibRuleHdrLen)
	body[0] = afInet
	body[7] = frActToTbl

	body = appendAttr(body, fraTable, binary.NativeEndian.AppendUint32(nil, s.Config.Table))
	body = appendAttr(body, fraPriority, binary.NativeEndian.AppendUint32(nil, s.Config.Priority))
	body = appendAttr(body, fraFwmark, binary.NativeEndian.AppendUint32(nil, 0))
	body = appendAttr(body, fraFwmask, binary.NativeEndian.AppendUint32(nil, s.Config.BypassMark))
	uidRange := binary.NativeEndian.AppendUint32(nil, s.UID.Start)
	uidRange = binary.NativeEndian.AppendUint32(uidRange, s.UID.End)
	body = appendAttr(body, fraUIDRange, uidRange)
	body = appendAttr(body, fraIPProto, []byte{s.Proto})
	portRange := binary.NativeEndian.AppendUint16(nil, s.DPort)
	portRange = binary.NativeEndian.AppendUint16(portRange, s.DPort)
	body = appendAttr(body, fraDPortRange, portRange)

	msg := make([]byte, nlmsgHdrLen+len(body))
	binary.NativeEndian.PutUint32(msg[0:], uint32(len(msg)))
	binary.NativeEndian.PutUint16(msg[4:], typ)
	binary.NativeEndian.PutUint16(msg[6:], flags)
	binary.NativeEndian.PutUint32(msg[8:], seq)
	// nlmsg_pid stays zero: the kernel fills it from the sending socket.
	copy(msg[nlmsgHdrLen:], body)
	return msg
}

// appendAttr appends one rta with 4-byte alignment padding.
func appendAttr(buf []byte, typ uint16, data []byte) []byte {
	buf = binary.NativeEndian.AppendUint16(buf, uint16(4+len(data)))
	buf = binary.NativeEndian.AppendUint16(buf, typ)
	buf = append(buf, data...)
	for len(buf)%4 != 0 {
		buf = append(buf, 0)
	}
	return buf
}

// dumpRuleRequest asks the kernel for every IPv4 policy rule.
func dumpRuleRequest(seq uint32) []byte {
	msg := make([]byte, nlmsgHdrLen+fibRuleHdrLen)
	binary.NativeEndian.PutUint32(msg[0:], uint32(len(msg)))
	binary.NativeEndian.PutUint16(msg[4:], rtmGetRule)
	binary.NativeEndian.PutUint16(msg[6:], nlmsgRequest|nlmsgDump)
	binary.NativeEndian.PutUint32(msg[8:], seq)
	msg[nlmsgHdrLen] = afInet
	return msg
}

// parseRuleMessage decodes one RTM_NEWRULE reply. ok is false for non-IPv4
// messages and for rules that do not carry the attributes we install.
func parseRuleMessage(msg []byte) (ruleSpec, bool) {
	if len(msg) < nlmsgHdrLen+fibRuleHdrLen {
		return ruleSpec{}, false
	}
	body := msg[nlmsgHdrLen:]
	if body[0] != afInet {
		return ruleSpec{}, false
	}
	var (
		// The one-byte header table covers legacy rules that omit FRA_TABLE;
		// FRA_TABLE overrides it when present.
		spec                         = ruleSpec{Config: RuleConfig{Table: uint32(body[4])}}
		haveUID, haveProto, havePort bool
	)
	for attrs := body[fibRuleHdrLen:]; len(attrs) >= 4; {
		length := int(binary.NativeEndian.Uint16(attrs[0:]))
		typ := binary.NativeEndian.Uint16(attrs[2:])
		if length < 4 || length > len(attrs) {
			return ruleSpec{}, false
		}
		data := attrs[4:length]
		switch typ {
		case fraTable:
			if len(data) >= 4 {
				spec.Config.Table = binary.NativeEndian.Uint32(data)
			}
		case fraPriority:
			if len(data) >= 4 {
				spec.Config.Priority = binary.NativeEndian.Uint32(data)
			}
		case fraFwmask:
			if len(data) >= 4 {
				spec.Config.BypassMark = binary.NativeEndian.Uint32(data)
			}
		case fraUIDRange:
			if len(data) >= 8 {
				spec.UID = UIDRange{
					Start: binary.NativeEndian.Uint32(data),
					End:   binary.NativeEndian.Uint32(data[4:]),
				}
				haveUID = true
			}
		case fraIPProto:
			if len(data) >= 1 {
				spec.Proto = data[0]
				haveProto = true
			}
		case fraDPortRange:
			if len(data) >= 4 {
				start := binary.NativeEndian.Uint16(data)
				end := binary.NativeEndian.Uint16(data[2:])
				if start == end {
					spec.DPort = start
					havePort = true
				}
			}
		}
		pad := (length + 3) &^ 3
		if pad > len(attrs) {
			break
		}
		attrs = attrs[pad:]
	}
	return spec, haveUID && haveProto && havePort
}

// splitNetlink slices a datagram into messages and reports NLMSG_DONE.
func splitNetlink(b []byte) (msgs [][]byte, done bool, err error) {
	for len(b) >= nlmsgHdrLen {
		length := int(binary.NativeEndian.Uint32(b[0:]))
		if length < nlmsgHdrLen || length > len(b) {
			return msgs, done, fmt.Errorf("tproxy: bad netlink message length %d", length)
		}
		typ := binary.NativeEndian.Uint16(b[4:])
		msgs = append(msgs, append([]byte(nil), b[:length]...))
		if typ == nlmsgDone {
			return msgs, true, nil
		}
		pad := (length + 3) &^ 3
		if pad > len(b) {
			break
		}
		b = b[pad:]
	}
	return msgs, done, nil
}

// netlinkRuleError is a negative errno returned in an NLMSG_ERROR reply.
type netlinkRuleError struct {
	code int32
}

func (e *netlinkRuleError) Error() string {
	return fmt.Sprintf("tproxy: netlink rule error: %v", unix.Errno(-e.code))
}

func ruleErrno(err error) (unix.Errno, bool) {
	var e *netlinkRuleError
	if errors.As(err, &e) {
		return unix.Errno(-e.code), true
	}
	return 0, false
}

// checkAck turns the NLMSG_ERROR acknowledgement of one request into an error.
func checkAck(msgs [][]byte) error {
	for _, msg := range msgs {
		if len(msg) < nlmsgHdrLen {
			continue
		}
		if binary.NativeEndian.Uint16(msg[4:]) != nlmsgError {
			continue
		}
		body := msg[nlmsgHdrLen:]
		if len(body) < 4 {
			return errors.New("tproxy: short netlink acknowledgement")
		}
		if code := int32(binary.NativeEndian.Uint32(body)); code != 0 {
			return &netlinkRuleError{code: code}
		}
		return nil
	}
	return errors.New("tproxy: netlink acknowledgement missing")
}

// ruleConn is the netlink transport, replaced in tests.
type ruleConn interface {
	exchange(msg []byte, dump bool) ([][]byte, error)
	close() error
}

// dialRules opens the NETLINK_ROUTE socket, replaced in tests.
var dialRules = func() (ruleConn, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("tproxy: netlink route socket: %w", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("tproxy: bind netlink route: %w", err)
	}
	return &netlinkRuleConn{fd: fd}, nil
}

type netlinkRuleConn struct {
	fd int
}

func (c *netlinkRuleConn) exchange(msg []byte, dump bool) ([][]byte, error) {
	if err := unix.Sendto(c.fd, msg, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, fmt.Errorf("tproxy: send netlink rule: %w", err)
	}
	var out [][]byte
	buf := make([]byte, 32*1024)
	for {
		n, _, err := unix.Recvfrom(c.fd, buf, 0)
		if err != nil {
			return out, fmt.Errorf("tproxy: read netlink rule: %w", err)
		}
		msgs, done, err := splitNetlink(buf[:n])
		out = append(out, msgs...)
		if err != nil {
			return out, err
		}
		if !dump || done {
			return out, nil
		}
		// A dump error (NLM_F_DUMP without DONE) is terminal; waiting for
		// NLMSG_DONE would block forever.
		for _, m := range msgs {
			if binary.NativeEndian.Uint16(m[4:]) == nlmsgError {
				return out, nil
			}
		}
	}
}

func (c *netlinkRuleConn) close() error {
	return unix.Close(c.fd)
}

// transact sends one rule request and checks its acknowledgement.
func transact(conn ruleConn, spec ruleSpec, typ, flags uint16) error {
	msgs, err := conn.exchange(spec.message(typ, flags, nextSequence()), false)
	if err != nil {
		return err
	}
	return checkAck(msgs)
}

// InstallRules adds one rule per (UID range, UDP/TCP) pair. The DNS port is
// matched with FRA_DPORT_RANGE, which older iproute2 cannot express.
// Pre-existing identical rules (EEXIST) are accepted so a restart after a
// crash converges instead of failing forever.
func InstallRules(cfg RuleConfig, ranges []UIDRange) error {
	conn, err := dialRules()
	if err != nil {
		return err
	}
	defer conn.close()
	var errs []error
	for _, uidRange := range ranges {
		for _, proto := range []uint8{ipProtoUDP, ipProtoTCP} {
			spec := ruleSpec{Config: cfg, Proto: proto, UID: uidRange, DPort: dnsPort}
			err := transact(conn, spec, rtmNewRule, nlmsgRequest|nlmsgAck|nlmsgCreate|nlmsgExcl)
			if errno, ok := ruleErrno(err); ok && errno == unix.EEXIST {
				continue
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("add rule uid %d-%d proto %d: %w", uidRange.Start, uidRange.End, proto, err))
			}
		}
	}
	return errors.Join(errs...)
}

// RemoveRules deletes the rules InstallRules would have added. Rules that are
// already gone (ENOENT) are ignored so shutdown is idempotent.
func RemoveRules(cfg RuleConfig, ranges []UIDRange) error {
	conn, err := dialRules()
	if err != nil {
		return err
	}
	defer conn.close()
	var errs []error
	for _, uidRange := range ranges {
		for _, proto := range []uint8{ipProtoUDP, ipProtoTCP} {
			spec := ruleSpec{Config: cfg, Proto: proto, UID: uidRange, DPort: dnsPort}
			err := transact(conn, spec, rtmDelRule, nlmsgRequest|nlmsgAck)
			if errno, ok := ruleErrno(err); ok && (errno == unix.ENOENT || errno == unix.ESRCH) {
				continue
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("delete rule uid %d-%d proto %d: %w", uidRange.Start, uidRange.End, proto, err))
			}
		}
	}
	return errors.Join(errs...)
}

// CleanupPriority deletes every IPv4 rule with the given priority. It is used
// at startup to clear rules a crashed previous instance left behind.
func CleanupPriority(priority uint32) error {
	conn, err := dialRules()
	if err != nil {
		return err
	}
	defer conn.close()

	msgs, err := conn.exchange(dumpRuleRequest(nextSequence()), true)
	if err != nil {
		return err
	}
	var errs []error
	for _, msg := range msgs {
		switch binary.NativeEndian.Uint16(msg[4:]) {
		case nlmsgError:
			body := msg[nlmsgHdrLen:]
			if len(body) < 4 {
				errs = append(errs, errors.New("tproxy: short netlink rule dump error"))
				continue
			}
			if code := int32(binary.NativeEndian.Uint32(body)); code != 0 {
				errs = append(errs, &netlinkRuleError{code: code})
			}
		case rtmNewRule:
			spec, ok := parseRuleMessage(msg)
			if !ok || spec.Config.Priority != priority {
				continue
			}
			err := transact(conn, spec, rtmDelRule, nlmsgRequest|nlmsgAck)
			if errno, ok := ruleErrno(err); ok && (errno == unix.ENOENT || errno == unix.ESRCH) {
				continue
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("cleanup rule uid %d-%d proto %d: %w", spec.UID.Start, spec.UID.End, spec.Proto, err))
			}
		}
	}
	return errors.Join(errs...)
}

// ProbeRule adds and immediately deletes one inert rule. It proves that the
// kernel accepts FRA_UID_RANGE and FRA_DPORT_RANGE even when the bundled
// iproute2 cannot express them. Exposed as `abp-dns -probe-netlink-rule` so
// scripts and real-device tests can check support without changing DNS.
func ProbeRule() error {
	spec := ruleSpec{
		Config: RuleConfig{Priority: probePriority, Table: DefaultRouteTable, BypassMark: DefaultBypassMark},
		Proto:  ipProtoUDP,
		UID:    UIDRange{Start: DefaultMinUID, End: DefaultMinUID},
		DPort:  dnsPort,
	}
	conn, err := dialRules()
	if err != nil {
		return err
	}
	defer conn.close()
	if err := transact(conn, spec, rtmNewRule, nlmsgRequest|nlmsgAck|nlmsgCreate|nlmsgExcl); err != nil {
		if errno, ok := ruleErrno(err); !ok || errno != unix.EEXIST {
			return fmt.Errorf("add probe rule: %w", err)
		}
		// A stale probe rule from an interrupted run is deleted below.
	}
	if err := transact(conn, spec, rtmDelRule, nlmsgRequest|nlmsgAck); err != nil {
		if errno, ok := ruleErrno(err); !ok || (errno != unix.ENOENT && errno != unix.ESRCH) {
			return fmt.Errorf("delete probe rule: %w", err)
		}
	}
	return nil
}
