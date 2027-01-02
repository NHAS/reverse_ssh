package mux

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

const (
	proxyV2Signature       = "\r\n\r\n\x00\r\nQUIT\n"
	proxyV2CommandLocal    = 0
	proxyV2CommandProxy    = 1
	proxyV2FamilyInet      = 1
	proxyV2FamilyInet6     = 2
	proxyV2TransportStream = 1
)

type memoryConn struct {
	reader *bytes.Reader
	remote net.Addr
}

func (c *memoryConn) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}
func (c *memoryConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *memoryConn) Close() error                { return nil }
func (c *memoryConn) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 2222}
}
func (c *memoryConn) SetDeadline(time.Time) error      { return nil }
func (c *memoryConn) SetReadDeadline(time.Time) error  { return nil }
func (c *memoryConn) SetWriteDeadline(time.Time) error { return nil }

func (c *memoryConn) RemoteAddr() net.Addr {
	if c.remote != nil {
		return c.remote
	}
	return &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 12345}
}

func proxyV2Header(command, familyTransport byte, addressData []byte) []byte {
	header := make([]byte, 16+len(addressData))
	copy(header, []byte(proxyV2Signature))
	header[12] = 0x20 | command
	header[13] = familyTransport
	binary.BigEndian.PutUint16(header[14:16], uint16(len(addressData)))
	copy(header[16:], addressData)
	return header
}

func proxyV2IPv4AddressData(srcIP string, srcPort uint16) []byte {
	data := make([]byte, 12)
	copy(data[0:4], net.ParseIP(srcIP).To4())
	copy(data[4:8], net.ParseIP("10.0.0.1").To4())
	binary.BigEndian.PutUint16(data[8:10], srcPort)
	binary.BigEndian.PutUint16(data[10:12], 2222)
	return data
}

func proxyV2IPv6AddressData(srcIP string, srcPort uint16) []byte {
	data := make([]byte, 36)
	copy(data[0:16], net.ParseIP(srcIP).To16())
	copy(data[16:32], net.ParseIP("2001:db8::10").To16())
	binary.BigEndian.PutUint16(data[32:34], srcPort)
	binary.BigEndian.PutUint16(data[34:36], 2222)
	return data
}

func newMemoryConn(header, payload []byte) *memoryConn {
	return &memoryConn{reader: bytes.NewReader(append(append([]byte(nil), header...), payload...))}
}

func TestProxyProtocolV2IPv4(t *testing.T) {
	payload := []byte("SSH-2.0-test")
	raw := newMemoryConn(proxyV2Header(proxyV2CommandProxy, (proxyV2FamilyInet<<4)|proxyV2TransportStream, proxyV2IPv4AddressData("203.0.113.7", 4242)), payload)

	conn, err := newProxyProtocolConn(raw)
	if err != nil {
		t.Fatalf("newProxyProtocolConn failed: %v", err)
	}
	if got, want := conn.RemoteAddr().String(), "203.0.113.7:4242"; got != want {
		t.Fatalf("RemoteAddr() = %q, want %q", got, want)
	}

	gotPayload, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading payload: %v", err)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload = %q, want %q", gotPayload, payload)
	}
}

func TestProxyProtocolV2IPv6(t *testing.T) {
	payload := []byte("GET /ws HTTP/1.1\r\n")
	raw := newMemoryConn(proxyV2Header(proxyV2CommandProxy, (proxyV2FamilyInet6<<4)|proxyV2TransportStream, proxyV2IPv6AddressData("2001:db8::1", 5353)), payload)

	conn, err := newProxyProtocolConn(raw)
	if err != nil {
		t.Fatalf("newProxyProtocolConn failed: %v", err)
	}
	if got, want := conn.RemoteAddr().String(), "[2001:db8::1]:5353"; got != want {
		t.Fatalf("RemoteAddr() = %q, want %q", got, want)
	}

	gotPayload, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading payload: %v", err)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload = %q, want %q", gotPayload, payload)
	}
}

func TestProxyProtocolV1(t *testing.T) {
	payload := []byte("SSH-2.0-test")
	header := []byte("PROXY TCP4 198.51.100.9 10.0.0.1 54321 2222\r\n")
	raw := newMemoryConn(header, payload)

	conn, err := newProxyProtocolConn(raw)
	if err != nil {
		t.Fatalf("newProxyProtocolConn failed: %v", err)
	}
	if got, want := conn.RemoteAddr().String(), "198.51.100.9:54321"; got != want {
		t.Fatalf("RemoteAddr() = %q, want %q", got, want)
	}

	gotPayload, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading payload: %v", err)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload = %q, want %q", gotPayload, payload)
	}
}

func TestProxyProtocolLocalKeepsPeerAddress(t *testing.T) {
	payload := []byte("SSH-2.0-test")
	raw := newMemoryConn(proxyV2Header(proxyV2CommandLocal, 0, nil), payload)

	conn, err := newProxyProtocolConn(raw)
	if err != nil {
		t.Fatalf("newProxyProtocolConn failed: %v", err)
	}
	if got, want := conn.RemoteAddr().String(), "127.0.0.1:12345"; got != want {
		t.Fatalf("RemoteAddr() = %q, want %q", got, want)
	}

	gotPayload, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading payload: %v", err)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload = %q, want %q", gotPayload, payload)
	}
}

func TestProxyProtocolV1UnknownKeepsPeerAddress(t *testing.T) {
	payload := []byte("SSH-2.0-test")
	raw := newMemoryConn([]byte("PROXY UNKNOWN\r\n"), payload)

	conn, err := newProxyProtocolConn(raw)
	if err != nil {
		t.Fatalf("newProxyProtocolConn failed: %v", err)
	}
	if got, want := conn.RemoteAddr().String(), "127.0.0.1:12345"; got != want {
		t.Fatalf("RemoteAddr() = %q, want %q", got, want)
	}

	gotPayload, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading payload: %v", err)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload = %q, want %q", gotPayload, payload)
	}
}

func TestProxyProtocolV2ZeroPortUsesPeerPort(t *testing.T) {
	payload := []byte("SSH-2.0-test")
	raw := newMemoryConn(proxyV2Header(proxyV2CommandProxy, (proxyV2FamilyInet<<4)|proxyV2TransportStream, proxyV2IPv4AddressData("203.0.113.7", 0)), payload)

	conn, err := newProxyProtocolConn(raw)
	if err != nil {
		t.Fatalf("newProxyProtocolConn failed: %v", err)
	}
	if got, want := conn.RemoteAddr().String(), "203.0.113.7:12345"; got != want {
		t.Fatalf("RemoteAddr() = %q, want %q", got, want)
	}
}

func TestProxyProtocolMissingHeaderKeepsPeerAddressAndPayload(t *testing.T) {
	payload := []byte("SSH-2.0-test")
	raw := newMemoryConn(nil, payload)

	conn, err := newProxyProtocolConn(raw)
	if err != nil {
		t.Fatalf("newProxyProtocolConn failed: %v", err)
	}
	if got, want := conn.RemoteAddr().String(), "127.0.0.1:12345"; got != want {
		t.Fatalf("RemoteAddr() = %q, want %q", got, want)
	}

	gotPayload, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("reading payload: %v", err)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload = %q, want %q", gotPayload, payload)
	}
}

func TestProxyProtocolRejectsInvalidHeaders(t *testing.T) {
	tests := []struct {
		name   string
		header []byte
	}{
		{
			name: "unsupported v2 version",
			header: func() []byte {
				header := proxyV2Header(proxyV2CommandProxy, (proxyV2FamilyInet<<4)|proxyV2TransportStream, proxyV2IPv4AddressData("203.0.113.7", 4242))
				header[12] = 0x31
				return header
			}(),
		},
		{
			name:   "short ipv4 address",
			header: proxyV2Header(proxyV2CommandProxy, (proxyV2FamilyInet<<4)|proxyV2TransportStream, make([]byte, 4)),
		},
		{
			name:   "invalid v1 addresses",
			header: []byte("PROXY TCP4 999.1.1.1 10.0.0.1 54321 2222\r\n"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := newMemoryConn(tt.header, []byte("SSH-2.0-test"))
			conn, err := newProxyProtocolConn(raw)
			if err != nil {
				t.Fatalf("newProxyProtocolConn failed: %v", err)
			}
			if _, err := io.ReadAll(conn); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
