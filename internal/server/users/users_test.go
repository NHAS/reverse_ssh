package users

import (
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type blockingCloseSSHConn struct {
	closeStarted chan struct{}
	releaseClose chan struct{}
}

func (c *blockingCloseSSHConn) User() string          { return "testuser" }
func (c *blockingCloseSSHConn) SessionID() []byte     { return nil }
func (c *blockingCloseSSHConn) ClientVersion() []byte { return []byte("SSH-2.0-test") }
func (c *blockingCloseSSHConn) ServerVersion() []byte { return []byte("SSH-2.0-test") }
func (c *blockingCloseSSHConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1234}
}
func (c *blockingCloseSSHConn) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}
}
func (c *blockingCloseSSHConn) SendRequest(string, bool, []byte) (bool, []byte, error) {
	return false, nil, nil
}
func (c *blockingCloseSSHConn) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	return nil, nil, nil
}
func (c *blockingCloseSSHConn) Close() error {
	close(c.closeStarted)
	<-c.releaseClose
	return nil
}
func (c *blockingCloseSSHConn) Wait() error { return nil }

func TestDisconnectUserDoesNotHoldLockWhileClosing(t *testing.T) {
	conn := &blockingCloseSSHConn{
		closeStarted: make(chan struct{}),
		releaseClose: make(chan struct{}),
	}
	serverConn := &ssh.ServerConn{
		Conn: conn,
		Permissions: &ssh.Permissions{
			Extensions: map[string]string{"privilege": "5"},
		},
	}

	if _, _, err := CreateOrGetUser("testuser", serverConn); err != nil {
		t.Fatalf("CreateOrGetUser failed: %v", err)
	}

	released := false
	defer func() {
		if !released {
			close(conn.releaseClose)
		}
	}()

	disconnected := make(chan struct{})
	go func() {
		DisconnectUser(serverConn)
		close(disconnected)
	}()

	select {
	case <-conn.closeStarted:
	case <-time.After(time.Second):
		t.Fatal("DisconnectUser did not call Close")
	}

	lockFree := make(chan struct{})
	go func() {
		lck.Lock()
		lck.Unlock()
		close(lockFree)
	}()

	select {
	case <-lockFree:
	case <-time.After(100 * time.Millisecond):
		close(conn.releaseClose)
		released = true
		<-disconnected
		t.Fatal("DisconnectUser held the users lock while closing the connection")
	}

	close(conn.releaseClose)
	released = true

	select {
	case <-disconnected:
	case <-time.After(time.Second):
		t.Fatal("DisconnectUser did not return after Close")
	}
}
