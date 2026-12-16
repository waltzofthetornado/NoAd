package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type DNSServer struct {
	upstreams []string
	hosts     *HostSet
	stats     *Stats
	ruleLog   *RuleMatchLogger

	udp4 *net.UDPConn
	udp6 *net.UDPConn
	tcp4 net.Listener
	tcp6 net.Listener
	port int

	wg        sync.WaitGroup
	closed    atomic.Bool
	closeOnce sync.Once
	connMu    sync.Mutex
	conns     map[net.Conn]struct{}

	fatalMu  sync.Mutex
	fatalErr error
}

func startDNSServer(cfg Config, hosts *HostSet, stats *Stats, ruleLog *RuleMatchLogger) (*DNSServer, error) {
	return startDNSServerAt(cfg, hosts, stats, dnsLocalPort, ruleLog)
}

func startDNSServerAt(cfg Config, hosts *HostSet, stats *Stats, port int, ruleLog *RuleMatchLogger) (*DNSServer, error) {
	upstreams, err := parseUpstreams(strings.Join(cfg.DNSUpstreams, " "))
	if err != nil {
		return nil, err
	}
	s := &DNSServer{
		upstreams: upstreams,
		hosts:     hosts,
		stats:     stats,
		ruleLog:   ruleLog,
		port:      port,
		conns:     make(map[net.Conn]struct{}),
	}
	addr4 := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port}
	addr6 := &net.UDPAddr{IP: net.ParseIP("::1"), Port: port}
	s.udp4, err = net.ListenUDP("udp4", addr4)
	if err != nil {
		return nil, fmt.Errorf("listen udp4 %s: %w", addr4, err)
	}
	s.udp6, err = net.ListenUDP("udp6", addr6)
	if err != nil {
		s.udp4.Close()
		return nil, fmt.Errorf("listen udp6 %s: %w", addr6, err)
	}
	s.tcp4, err = net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		s.closeListeners()
		return nil, fmt.Errorf("listen tcp4: %w", err)
	}
	s.tcp6, err = net.Listen("tcp6", fmt.Sprintf("[::1]:%d", port))
	if err != nil {
		s.closeListeners()
		return nil, fmt.Errorf("listen tcp6: %w", err)
	}
	s.wg.Add(4)
	go s.serveUDP(s.udp4)
	go s.serveUDP(s.udp6)
	go s.serveTCP(s.tcp4)
	go s.serveTCP(s.tcp6)
	return s, nil
}

func (s *DNSServer) closeListeners() {
	if s.udp4 != nil {
		_ = s.udp4.Close()
	}
	if s.udp6 != nil {
		_ = s.udp6.Close()
	}
	if s.tcp4 != nil {
		_ = s.tcp4.Close()
	}
	if s.tcp6 != nil {
		_ = s.tcp6.Close()
	}
}

func (s *DNSServer) Close() {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		s.closeListeners()
		s.connMu.Lock()
		for c := range s.conns {
			_ = c.Close()
		}
		s.connMu.Unlock()
		s.wg.Wait()
	})
}

func (s *DNSServer) Err() error {
	s.fatalMu.Lock()
	defer s.fatalMu.Unlock()
	return s.fatalErr
}

func (s *DNSServer) setFatal(err error) {
	if err == nil || s.closed.Load() {
		return
	}
	s.fatalMu.Lock()
	if s.fatalErr == nil {
		s.fatalErr = err
	}
	s.fatalMu.Unlock()
}

func (s *DNSServer) serveUDP(c *net.UDPConn) {
	defer s.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, addr, err := c.ReadFromUDP(buf)
		if err != nil {
			if s.closed.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			s.setFatal(fmt.Errorf("DNS UDP read: %w", err))
			return
		}
		query := append([]byte(nil), buf[:n]...)
		go func() {
			reply := s.handleQuery(query)
			if len(reply) == 0 {
				return
			}
			_, _ = c.WriteToUDP(reply, addr)
		}()
	}
}

func (s *DNSServer) trackConn(c net.Conn) bool {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.closed.Load() {
		_ = c.Close()
		return false
	}
	s.conns[c] = struct{}{}
	return true
}

func (s *DNSServer) untrackConn(c net.Conn) {
	s.connMu.Lock()
	delete(s.conns, c)
	s.connMu.Unlock()
}

func (s *DNSServer) serveTCP(l net.Listener) {
	defer s.wg.Done()
	for {
		c, err := l.Accept()
		if err != nil {
			if s.closed.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			s.setFatal(fmt.Errorf("DNS TCP accept: %w", err))
			return
		}
		if !s.trackConn(c) {
			continue
		}
		go func(c net.Conn) {
			defer s.untrackConn(c)
			defer c.Close()
			s.handleTCPConn(c)
		}(c)
	}
}

func (s *DNSServer) handleTCPConn(c net.Conn) {
	for {
		_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
		var lenb [2]byte
		if _, err := io.ReadFull(c, lenb[:]); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(lenb[:]))
		if n < 12 || n > 65535 {
			return
		}
		query := make([]byte, n)
		if _, err := io.ReadFull(c, query); err != nil {
			return
		}
		reply := s.handleQuery(query)
		if len(reply) == 0 {
			return
		}
		frame := make([]byte, 2+len(reply))
		binary.BigEndian.PutUint16(frame[:2], uint16(len(reply)))
		copy(frame[2:], reply)
		_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := c.Write(frame); err != nil {
			return
		}
	}
}

func (s *DNSServer) handleQuery(query []byte) []byte {
	if len(query) < 12 {
		return nil
	}
	q, err := parseDNSQuestion(query)
	if err != nil {
		if len(query) >= 12 {
			return syntheticDNSError(query, 1) // FORMERR
		}
		return nil
	}
	if q.Name == "noad-selftest.invalid" && q.Type == 1 {
		return syntheticDNSAnswerA(query, [4]byte{192, 0, 2, 1})
	}
	hostMatch := s.hosts.Match(q.Name)
	if hostMatch.IsBlocked() {
		if s.stats != nil {
			s.stats.DNS(true)
		}
		if s.ruleLog != nil {
			s.ruleLog.logf("DNS 查询=%q 类型=%d %s 动作=拦截(NXDOMAIN)", q.Name, q.Type, hostMatchText(hostMatch))
		}
		return syntheticDNSError(query, 3) // NXDOMAIN
	}
	if s.stats != nil {
		s.stats.DNS(false)
	}
	if s.ruleLog != nil {
		s.ruleLog.logf("DNS 查询=%q 类型=%d %s 动作=转发", q.Name, q.Type, hostMatchText(hostMatch))
	}
	ctx := context.Background()
	reply, err := exchangeRawDNS(ctx, query, s.upstreams, dnsQueryTimeout)
	if err != nil || len(reply) < 12 {
		return syntheticDNSError(query, 2) // SERVFAIL
	}
	return reply
}

const dnsQueryTimeout = 1500 * time.Millisecond
