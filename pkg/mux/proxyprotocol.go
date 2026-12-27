package mux

import (
	"net"
	"time"

	"github.com/pires/go-proxyproto"
)

const proxyProtocolReadTimeout = 5 * time.Second

type proxyProtocolConn struct {
	*proxyproto.Conn
	peerConn net.Conn
}

func (c *proxyProtocolConn) RemoteAddr() net.Addr {
	remoteAddr := c.Conn.RemoteAddr()
	tcpAddr, ok := remoteAddr.(*net.TCPAddr)
	if !ok || tcpAddr.Port != 0 {
		return remoteAddr
	}

	peerAddr, ok := c.peerConn.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return remoteAddr
	}

	clone := *tcpAddr
	clone.Port = peerAddr.Port
	return &clone
}

func (c *proxyProtocolConn) Unwrap() net.Conn {
	return c.peerConn
}

func newProxyProtocolConn(conn net.Conn) (net.Conn, error) {
	proxyConn := proxyproto.NewConn(
		conn,
		proxyproto.WithPolicy(proxyproto.USE),
		proxyproto.SetReadHeaderTimeout(proxyProtocolReadTimeout),
	)

	return &proxyProtocolConn{
		Conn:     proxyConn,
		peerConn: conn,
	}, nil
}
