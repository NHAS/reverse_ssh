package client

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

type recordingConn struct {
	deadlines []time.Time
}

func (c *recordingConn) Read([]byte) (int, error)  { return 0, net.ErrClosed }
func (c *recordingConn) Write([]byte) (int, error) { return 0, net.ErrClosed }
func (c *recordingConn) Close() error              { return nil }
func (c *recordingConn) LocalAddr() net.Addr       { return nil }
func (c *recordingConn) RemoteAddr() net.Addr      { return nil }
func (c *recordingConn) SetDeadline(t time.Time) error {
	c.deadlines = append(c.deadlines, t)
	return nil
}
func (c *recordingConn) SetReadDeadline(time.Time) error  { return nil }
func (c *recordingConn) SetWriteDeadline(time.Time) error { return nil }

func TestHandshakeDeadlineLifecycle(t *testing.T) {
	t.Run("zero timeout leaves connection untouched", func(t *testing.T) {
		conn := &recordingConn{}
		called := false
		err := withHandshakeDeadline(conn, 0, func() error {
			called = true
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !called {
			t.Fatal("handshake function was not called")
		}
		if len(conn.deadlines) != 0 {
			t.Fatalf("expected no deadline changes, got %v", conn.deadlines)
		}
	})

	t.Run("deadline set and cleared on success", func(t *testing.T) {
		conn := &recordingConn{}
		err := withHandshakeDeadline(conn, time.Second, func() error { return nil })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(conn.deadlines) != 2 {
			t.Fatalf("expected deadline set and cleared, got %v", conn.deadlines)
		}
		if conn.deadlines[0].IsZero() {
			t.Fatal("expected a non-zero handshake deadline")
		}
		if !conn.deadlines[1].IsZero() {
			t.Fatalf("expected deadline to be cleared, got %v", conn.deadlines[1])
		}
	})

	t.Run("deadline cleared on failure", func(t *testing.T) {
		conn := &recordingConn{}
		wantErr := errors.New("handshake failed")
		err := withHandshakeDeadline(conn, time.Second, func() error { return wantErr })
		if !errors.Is(err, wantErr) {
			t.Fatalf("expected %v, got %v", wantErr, err)
		}
		if len(conn.deadlines) != 2 || !conn.deadlines[1].IsZero() {
			t.Fatalf("expected deadline to be cleared after failure, got %v", conn.deadlines)
		}
	})
}

func TestTLSHandshakeRespectsConnectTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	accepted := make(chan struct{})
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		close(accepted)

		buf := make([]byte, 1024)
		for {
			if _, err := conn.Read(buf); err != nil {
				return
			}
		}
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec
	start := time.Now()
	err = withHandshakeDeadline(conn, 100*time.Millisecond, tlsConn.Handshake)
	if err == nil {
		t.Fatal("expected TLS handshake to time out")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("TLS handshake timeout took too long: %v", elapsed)
	}

	_ = conn.Close()
	select {
	case <-accepted:
	case <-time.After(time.Second):
		t.Fatal("listener never accepted connection")
	}
	select {
	case <-serverDone:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not observe client closing connection")
	}
}

func TestWebSocketHandshakeRespectsConnectTimeout(t *testing.T) {
	cert := newTestCertificate(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		tlsConn, ok := conn.(*tls.Conn)
		if !ok {
			return
		}
		if err := tlsConn.Handshake(); err != nil {
			return
		}

		// Consume the HTTP upgrade request but never send a response.
		buf := make([]byte, 4096)
		for {
			if _, err := tlsConn.Read(buf); err != nil {
				return
			}
		}
	}()

	rawConn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rawConn.Close() })

	tlsConn := tls.Client(rawConn, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec
	if err := withHandshakeDeadline(rawConn, 2*time.Second, tlsConn.Handshake); err != nil {
		t.Fatalf("TLS setup handshake failed: %v", err)
	}

	addr := ln.Addr().String()
	cfg, err := websocket.NewConfig("ws://"+addr+"/ws", "ws://"+addr)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	err = withHandshakeDeadline(tlsConn, 100*time.Millisecond, func() error {
		ws, err := websocket.NewClient(cfg, tlsConn)
		if err == nil {
			_ = ws.Close()
		}
		return err
	})
	if err == nil {
		t.Fatal("expected WebSocket upgrade to time out")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("WebSocket handshake timeout took too long: %v", elapsed)
	}

	_ = tlsConn.Close()
	select {
	case <-serverDone:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not observe client closing connection")
	}
}

func newTestCertificate(t *testing.T) tls.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
	}
}
