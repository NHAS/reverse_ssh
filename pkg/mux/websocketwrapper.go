package mux

import (
	"net"
	"time"

	"golang.org/x/net/websocket"
)

type websocketWrapper struct {
	wsConn  *websocket.Conn
	tcpConn net.Conn
	done    chan any
}

func (ww *websocketWrapper) notifyDone() {
	select {
	case ww.done <- true:
	default:
	}
}

func (ww *websocketWrapper) Read(b []byte) (n int, err error) {
	n, err = ww.wsConn.Read(b)
	if err != nil {
		ww.notifyDone()
	}
	return n, err
}

func (ww *websocketWrapper) Write(b []byte) (n int, err error) {
	n, err = ww.wsConn.Write(b)
	if err != nil {
		ww.notifyDone()
	}
	return
}

func (ww *websocketWrapper) Close() error {
	err := ww.wsConn.Close()
	ww.notifyDone()
	return err
}

func (ww *websocketWrapper) Unwrap() net.Conn {
	return ww.tcpConn
}

func (ww *websocketWrapper) LocalAddr() net.Addr {
	return ww.tcpConn.LocalAddr()
}

func (ww *websocketWrapper) RemoteAddr() net.Addr {
	return ww.tcpConn.RemoteAddr()
}

func (ww *websocketWrapper) SetDeadline(t time.Time) error {
	return ww.wsConn.SetDeadline(t)
}

func (ww *websocketWrapper) SetReadDeadline(t time.Time) error {
	return ww.wsConn.SetReadDeadline(t)
}

func (ww *websocketWrapper) SetWriteDeadline(t time.Time) error {
	return ww.wsConn.SetWriteDeadline(t)
}
