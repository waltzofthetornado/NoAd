package main

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
)

// Helpers for the small subset of DNS we need: forwarding raw queries,
// generating synthetic negative answers and resolving the hostnames of rule
// update URLs without relying on Android's system resolver.

type dnsQuestion struct {
	Name  string
	Type  uint16
	Class uint16
	End   int
}

func parseDNSName(msg []byte, off int) (string, int, error) {
	if off < 0 || off >= len(msg) {
		return "", off, fmt.Errorf("dns name offset out of range")
	}
	labels := make([]string, 0, 4)
	cur := off
	end := -1
	jumps := 0
	for {
		if cur >= len(msg) {
			return "", end, fmt.Errorf("dns name truncated")
		}
		l := int(msg[cur])
		if l == 0 {
			if end < 0 {
				end = cur + 1
			}
			break
		}
		if l&0xc0 == 0xc0 {
			if cur+1 >= len(msg) {
				return "", end, fmt.Errorf("dns pointer truncated")
			}
			ptr := int(binary.BigEndian.Uint16(msg[cur:cur+2]) & 0x3fff)
			if end < 0 {
				end = cur + 2
			}
			jumps++
			if jumps > 32 || ptr >= len(msg) {
				return "", end, fmt.Errorf("dns pointer loop")
			}
			cur = ptr
			continue
		}
		if l > 63 || cur+1+l > len(msg) {
			return "", end, fmt.Errorf("dns label invalid")
		}
		labels = append(labels, string(msg[cur+1:cur+1+l]))
		cur += 1 + l
		if len(labels) > 127 {
			return "", end, fmt.Errorf("dns name too long")
		}
	}
	return strings.ToLower(strings.Join(labels, ".")), end, nil
}

func parseDNSQuestion(msg []byte) (dnsQuestion, error) {
	var q dnsQuestion
	if len(msg) < 12 {
		return q, fmt.Errorf("dns message too short")
	}
	if binary.BigEndian.Uint16(msg[0:2]) == 0 {
		return q, fmt.Errorf("empty dns id")
	}
	name, off, err := parseDNSName(msg, 12)
	if err != nil {
		return q, err
	}
	if off+4 > len(msg) {
		return q, fmt.Errorf("dns question truncated")
	}
	q.Name = name
	q.Type = binary.BigEndian.Uint16(msg[off : off+2])
	q.Class = binary.BigEndian.Uint16(msg[off+2 : off+4])
	q.End = off + 4
	return q, nil
}

func dnsFlags(msg []byte) uint16 {
	if len(msg) < 4 {
		return 0
	}
	return binary.BigEndian.Uint16(msg[2:4])
}

// syntheticDNSError builds an authoritative-looking negative response that
// preserves the question. NXDOMAIN is used for blocked names.
func syntheticDNSError(query []byte, rcode uint16) []byte {
	if len(query) < 12 {
		return nil
	}
	q, err := parseDNSQuestion(query)
	if err != nil {
		q.End = len(query)
	}
	hdr := make([]byte, 12)
	copy(hdr[0:2], query[0:2])
	rd := dnsFlags(query) & 0x0100
	cd := dnsFlags(query) & 0x0010
	flags := uint16(0x8000) | rd | cd | 0x0080 | (rcode & 0x000f)
	binary.BigEndian.PutUint16(hdr[2:4], flags)
	binary.BigEndian.PutUint16(hdr[4:6], 1)
	binary.BigEndian.PutUint16(hdr[6:8], 0)
	binary.BigEndian.PutUint16(hdr[8:10], 0)
	binary.BigEndian.PutUint16(hdr[10:12], 0)
	if q.End <= len(query) && q.End >= 12 {
		hdr = append(hdr, query[12:q.End]...)
	}
	return hdr
}

func buildDNSQuery(name string, qtype uint16) ([]byte, uint16) {
	idb := make([]byte, 2)
	if _, err := rand.Read(idb); err != nil {
		binary.BigEndian.PutUint16(idb, uint16(len(name))*7919)
	}
	id := binary.BigEndian.Uint16(idb)
	b := make([]byte, 0, 64)
	b = append(b, idb...)
	b = append(b, 0x01, 0x00) // RD
	b = append(b, 0, 1, 0, 0, 0, 0, 0, 0)
	name = normalizeHost(name)
	for _, lbl := range strings.Split(name, ".") {
		if len(lbl) == 0 || len(lbl) > 63 {
			return nil, id
		}
		b = append(b, byte(len(lbl)))
		b = append(b, lbl...)
	}
	b = append(b, 0)
	b = binary.BigEndian.AppendUint16(b, qtype)
	b = binary.BigEndian.AppendUint16(b, 1) // IN
	return b, id
}

func parseDNSAnswers(msg []byte) ([]net.IP, error) {
	if len(msg) < 12 {
		return nil, fmt.Errorf("dns response too short")
	}
	qd := int(binary.BigEndian.Uint16(msg[4:6]))
	an := int(binary.BigEndian.Uint16(msg[6:8]))
	off := 12
	var err error
	for i := 0; i < qd; i++ {
		_, off, err = parseDNSName(msg, off)
		if err != nil {
			return nil, err
		}
		if off+4 > len(msg) {
			return nil, fmt.Errorf("question truncated")
		}
		off += 4
	}
	ips := make([]net.IP, 0, 4)
	for i := 0; i < an; i++ {
		_, off, err = parseDNSName(msg, off)
		if err != nil {
			return nil, err
		}
		if off+10 > len(msg) {
			return nil, fmt.Errorf("answer header truncated")
		}
		typ := binary.BigEndian.Uint16(msg[off : off+2])
		class := binary.BigEndian.Uint16(msg[off+2 : off+4])
		rdlen := int(binary.BigEndian.Uint16(msg[off+8 : off+10]))
		off += 10
		if off+rdlen > len(msg) {
			return nil, fmt.Errorf("answer rdata truncated")
		}
		if class == 1 {
			if typ == 1 && rdlen == 4 {
				ip := make(net.IP, 4)
				copy(ip, msg[off:off+4])
				ips = append(ips, ip)
			} else if typ == 28 && rdlen == 16 {
				ip := make(net.IP, 16)
				copy(ip, msg[off:off+16])
				ips = append(ips, ip)
			}
		}
		off += rdlen
	}
	return ips, nil
}

func dnsNAMEFromQuery(query []byte) string {
	q, err := parseDNSQuestion(query)
	if err != nil {
		return ""
	}
	return q.Name
}

// syntheticDNSAnswerA returns a positive A answer (TTL 0) used by the local
// redirect self-test. The reserved name and 192.0.2.0/24 answer can never
// collide with a real public record.
func syntheticDNSAnswerA(query []byte, ip [4]byte) []byte {
	if len(query) < 12 {
		return nil
	}
	q, err := parseDNSQuestion(query)
	if err != nil {
		return syntheticDNSError(query, 1)
	}
	flags := uint16(0x8080) | (dnsFlags(query) & 0x0100) | (dnsFlags(query) & 0x0010)
	out := make([]byte, 0, q.End+16)
	out = append(out, query[:2]...)
	out = append(out, byte(flags>>8), byte(flags))
	out = append(out, 0, 1, 0, 1, 0, 0, 0, 0)
	out = append(out, query[12:q.End]...)
	out = append(out, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
	out = append(out, ip[:]...)
	return out
}
