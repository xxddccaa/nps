package proxy

import (
	"net"
	"testing"
	"time"

	"ehang.io/nps/lib/file"
)

func shortHandshake(t *testing.T) {
	t.Helper()
	old := handshakeTimeout
	handshakeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { handshakeTimeout = old })
}

// A client that connects and sends nothing used to hold a goroutine and a
// file descriptor forever (and, for socks5, a slot of MaxConn).
func TestSocks5HandshakeTimesOut(t *testing.T) {
	shortHandshake(t)
	task := &file.Tunnel{Client: file.NewClient("hs", true, true), Flow: &file.Flow{}, Target: &file.Target{}}
	s := NewSock5ModeServer(nil, task)
	cli, srv := net.Pipe()
	defer cli.Close()
	done := make(chan struct{})
	go func() { s.handleConn(srv); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("idle socks5 handshake never timed out")
	}
}

func TestHttpsClientHelloTimesOut(t *testing.T) {
	shortHandshake(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	https := NewHttpsServer(l, failingBridge{}, false, 0)
	go https.Start()
	defer l.Close()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("unexpected data")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("server kept an idle TLS connection open")
	}
}

func TestHttpServersBoundHeaderReads(t *testing.T) {
	s := NewHttp(nil, nil, 0, 0, false, 0)
	if srv := s.NewServer(0, "http"); srv.ReadHeaderTimeout <= 0 {
		t.Fatal("http server has no ReadHeaderTimeout")
	}
}
