package bridge

import (
	"net"
	"testing"
	"time"

	"ehang.io/nps/lib/conn"
)

// After npc reconnects, the previous signal connection's health loop exits
// too; it must not tear down the session that replaced it, or every
// reconnect is followed by a second forced disconnect.
func TestOldHealthLoopDoesNotDropReconnectedClient(t *testing.T) {
	tb := newTestBridge(t)
	cl := newDbClient(t, "reconnect-vkey-1", false)
	oldSrv, oldCli := net.Pipe()
	newSrv, newCli := net.Pipe()
	defer newCli.Close()
	oldSignal, newSignal := conn.NewConn(oldSrv), conn.NewConn(newSrv)

	// State after typeDeal(WORK_MAIN) registered the reconnected signal.
	tb.Client.Store(cl.Id, NewClient(nil, nil, newSignal, "0.26.39"))

	oldCli.Close() // the replaced connection drops
	done := make(chan struct{})
	go func() { tb.GetHealthFromClient(cl.Id, oldSignal); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("old health loop did not exit")
	}

	v, ok := tb.Client.Load(cl.Id)
	if !ok {
		t.Fatal("reconnected client was removed")
	}
	c := v.(*Client)
	c.mu.Lock()
	sig := c.signal
	c.mu.Unlock()
	if sig != newSignal {
		t.Fatal("reconnected signal connection was replaced or closed")
	}
	_ = newCli.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, err := newCli.Read(make([]byte, 1)); err != nil && !isTimeout(err) {
		t.Fatalf("new signal connection was closed: %v", err)
	}
}

func TestHealthLoopRemovesClientWhenItsOwnSignalDrops(t *testing.T) {
	tb := newTestBridge(t)
	cl := newDbClient(t, "reconnect-vkey-2", false)
	srv, cli := net.Pipe()
	signal := conn.NewConn(srv)
	tb.Client.Store(cl.Id, NewClient(nil, nil, signal, "0.26.39"))
	cli.Close()
	tb.GetHealthFromClient(cl.Id, signal)
	if _, ok := tb.Client.Load(cl.Id); ok {
		t.Fatal("client kept after its only signal connection dropped")
	}
}

func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}
