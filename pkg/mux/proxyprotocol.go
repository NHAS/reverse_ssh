package mux

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	proxyProtocolReadTimeout = 5 * time.Second
	maxProxyV1HeaderLen      = 107
	proxyV2Signature         = "\r\n\r\n\x00\r\nQUIT\n"

	proxyV2CommandLocal = 0
	proxyV2CommandProxy = 1

	proxyV2FamilyUnspec = 0
	proxyV2FamilyInet   = 1
	proxyV2FamilyInet6  = 2

	proxyV2TransportStream = 1
)

type proxyProtocolConn struct {
	net.Conn
	remoteAddr net.Addr
}

func (c *proxyProtocolConn) RemoteAddr() net.Addr {
	return c.remoteAddr
}

func (c *proxyProtocolConn) Unwrap() net.Conn {
	return c.Conn
}

func newProxyProtocolConn(conn net.Conn) (net.Conn, error) {
	if err := conn.SetReadDeadline(time.Now().Add(proxyProtocolReadTimeout)); err != nil {
		return nil, fmt.Errorf("setting PROXY protocol read deadline: %w", err)
	}

	prefix := make([]byte, 12)
	if _, err := io.ReadFull(conn, prefix); err != nil {
		_ = conn.SetReadDeadline(time.Time{})
		return nil, fmt.Errorf("reading PROXY protocol header: %w", err)
	}
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("clearing PROXY protocol read deadline: %w", err)
	}

	var (
		remoteAddr net.Addr
		err        error
	)
	switch {
	case bytes.Equal(prefix, []byte(proxyV2Signature)):
		remoteAddr, err = readProxyProtocolV2(conn)
	case bytes.HasPrefix(prefix, []byte("PROXY ")):
		remoteAddr, err = readProxyProtocolV1(conn, prefix)
	default:
		return &bufferedConn{prefix: prefix, conn: conn}, nil
	}
	if err != nil {
		return nil, err
	}
	if remoteAddr == nil {
		return conn, nil
	}

	if tcpAddr, ok := remoteAddr.(*net.TCPAddr); ok && tcpAddr.Port == 0 {
		if peerAddr, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
			clone := *tcpAddr
			clone.Port = peerAddr.Port
			remoteAddr = &clone
		}
	}

	return &proxyProtocolConn{
		Conn:       conn,
		remoteAddr: remoteAddr,
	}, nil
}

func readProxyProtocolV2(conn net.Conn) (net.Addr, error) {
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, fmt.Errorf("reading PROXY protocol v2 header: %w", err)
	}

	version := header[0] >> 4
	if version != 2 {
		return nil, fmt.Errorf("unsupported PROXY protocol version %d", version)
	}

	command := header[0] & 0x0f
	family := header[1] >> 4
	transport := header[1] & 0x0f
	addressLength := int(binary.BigEndian.Uint16(header[2:4]))

	addressData := make([]byte, addressLength)
	if _, err := io.ReadFull(conn, addressData); err != nil {
		return nil, fmt.Errorf("reading PROXY protocol v2 address: %w", err)
	}

	switch command {
	case proxyV2CommandLocal:
		return nil, nil
	case proxyV2CommandProxy:
	default:
		return nil, fmt.Errorf("unsupported PROXY protocol command %d", command)
	}

	if family == proxyV2FamilyUnspec {
		return nil, nil
	}
	if transport != proxyV2TransportStream {
		return nil, fmt.Errorf("unsupported PROXY protocol transport %d", transport)
	}

	switch family {
	case proxyV2FamilyInet:
		if len(addressData) < 12 {
			return nil, errors.New("short IPv4 PROXY protocol address")
		}
		ip := make(net.IP, net.IPv4len)
		copy(ip, addressData[0:4])
		port := int(binary.BigEndian.Uint16(addressData[8:10]))
		return &net.TCPAddr{IP: ip, Port: port}, nil

	case proxyV2FamilyInet6:
		if len(addressData) < 36 {
			return nil, errors.New("short IPv6 PROXY protocol address")
		}
		ip := make(net.IP, net.IPv6len)
		copy(ip, addressData[0:16])
		port := int(binary.BigEndian.Uint16(addressData[32:34]))
		return &net.TCPAddr{IP: ip, Port: port}, nil

	default:
		return nil, fmt.Errorf("unsupported PROXY protocol address family %d", family)
	}
}

func readProxyProtocolV1(conn net.Conn, prefix []byte) (net.Addr, error) {
	line := make([]byte, 0, maxProxyV1HeaderLen)
	line = append(line, prefix...)

	var next [1]byte
	for !bytes.HasSuffix(line, []byte("\r\n")) {
		if len(line) >= maxProxyV1HeaderLen {
			return nil, errors.New("PROXY protocol v1 header too long")
		}
		if _, err := io.ReadFull(conn, next[:]); err != nil {
			return nil, fmt.Errorf("reading PROXY protocol v1 header: %w", err)
		}
		line = append(line, next[0])
	}

	fields := strings.Fields(string(line[:len(line)-2]))
	if len(fields) < 2 || fields[0] != "PROXY" {
		return nil, errors.New("invalid PROXY protocol v1 header")
	}
	if fields[1] == "UNKNOWN" {
		return nil, nil
	}
	if len(fields) != 6 {
		return nil, fmt.Errorf("invalid PROXY protocol v1 header %q", string(line))
	}

	var srcIP, dstIP net.IP
	switch fields[1] {
	case "TCP4":
		srcIP = net.ParseIP(fields[2]).To4()
		dstIP = net.ParseIP(fields[3]).To4()
		if srcIP == nil || dstIP == nil {
			return nil, errors.New("invalid IPv4 address in PROXY protocol v1 header")
		}
	case "TCP6":
		srcIP = net.ParseIP(fields[2])
		dstIP = net.ParseIP(fields[3])
		if srcIP == nil || dstIP == nil || srcIP.To4() != nil || dstIP.To4() != nil {
			return nil, errors.New("invalid IPv6 address in PROXY protocol v1 header")
		}
	default:
		return nil, fmt.Errorf("unsupported PROXY protocol v1 protocol %q", fields[1])
	}

	srcPort, err := strconv.ParseUint(fields[4], 10, 16)
	if err != nil {
		return nil, fmt.Errorf("invalid source port in PROXY protocol v1 header: %w", err)
	}
	if _, err := strconv.ParseUint(fields[5], 10, 16); err != nil {
		return nil, fmt.Errorf("invalid destination port in PROXY protocol v1 header: %w", err)
	}

	return &net.TCPAddr{IP: srcIP, Port: int(srcPort)}, nil
}
