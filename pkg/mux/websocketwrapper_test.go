package mux

import (
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func newTestWebsocketWrapper(t *testing.T) *websocketWrapper {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	serverConn := make(chan *websocket.Conn, 1)
	releaseHandler := make(chan struct{})
	var cleanupOnce sync.Once
	cleanup := func() {
		cleanupOnce.Do(func() {
			close(releaseHandler)
			_ = ln.Close()
		})
	}
	t.Cleanup(cleanup)

	httpServer := &http.Server{
		Handler: websocket.Server{
			Handler: func(c *websocket.Conn) {
				c.PayloadType = websocket.BinaryFrame
				serverConn <- c
				<-releaseHandler
			},
		},
	}
	go func() {
		_ = httpServer.Serve(ln)
	}()

	origin := "ws://" + ln.Addr().String()
	cfg, err := websocket.NewConfig(origin+"/ws", origin)
	if err != nil {
		t.Fatal(err)
	}
	clientNetConn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	clientWS, err := websocket.NewClient(cfg, clientNetConn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = clientWS.Close()
		_ = httpServer.Close()
	})

	return &websocketWrapper{
		wsConn:  <-serverConn,
		tcpConn: clientNetConn,
		done:    make(chan any),
	}
}

func TestWebsocketWrapperCloseDoesNotBlockAfterHandlerExits(t *testing.T) {
	ww := newTestWebsocketWrapper(t)

	received := make(chan struct{})
	go func() {
		<-ww.done
		close(received)
	}()

	if err := ww.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}

	select {
	case <-received:
	case <-time.After(time.Second):
		t.Fatal("handler did not receive done signal from Close")
	}

	finished := make(chan struct{})
	go func() {
		_ = ww.Close()
		close(finished)
	}()

	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("Close blocked after the handler had already stopped receiving")
	}
}
