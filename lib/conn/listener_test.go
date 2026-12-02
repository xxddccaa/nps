package conn

import (
	"errors"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"ehang.io/nps/lib/pmux"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// portReleased retries because Accept may still be returning when Close does.
func portReleased(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		l, err := net.Listen("tcp", addr)
		if err == nil {
			l.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s still bound after Close: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Stopping a tunnel can run before its Start goroutine has created the
// listener; that listener must not stay bound afterwards.
func TestManagedListenerCloseBeforeListen(t *testing.T) {
	addr := freeAddr(t)
	var m ManagedListener
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if err := m.ListenAndProcess(addr, func(c net.Conn) { c.Close() }); err == nil {
		t.Fatal("ListenAndProcess succeeded after Close")
	}
	portReleased(t, addr)
}

func TestManagedListenerConcurrentStartAndClose(t *testing.T) {
	for i := 0; i < 50; i++ {
		addr := freeAddr(t)
		var m ManagedListener
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = m.ListenAndProcess(addr, func(c net.Conn) { c.Close() })
		}()
		if i%2 == 0 {
			time.Sleep(time.Millisecond)
		}
		_ = m.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("accept loop did not exit after Close (iteration " + strconv.Itoa(i) + ")")
		}
		portReleased(t, addr)
	}
}

// acceptCounter bails out of a spinning accept loop so a regression fails the
// test instead of hanging it.
type acceptCounter struct {
	net.Listener
	calls   atomic.Int32
	entered chan struct{}
}

const acceptSpinLimit = 1000

func (a *acceptCounter) Accept() (net.Conn, error) {
	n := a.calls.Add(1)
	if n == 1 {
		close(a.entered)
	}
	if n > acceptSpinLimit {
		return nil, errors.New("use of closed network connection")
	}
	return a.Listener.Accept()
}

func startAcceptLoop(l net.Listener) (*acceptCounter, <-chan struct{}) {
	ac := &acceptCounter{Listener: l, entered: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Accept(ac, func(c net.Conn) { c.Close() })
	}()
	return ac, done
}

func requireLoopStopped(t *testing.T, ac *acceptCounter, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("accept loop did not exit")
	}
	if n := ac.calls.Load(); n > 2 {
		t.Fatalf("accept loop kept calling Accept on a closed listener: %d calls", n)
	}
}

func newClosablePortListener() (*pmux.PortListener, chan *pmux.PortConn) {
	ch := make(chan *pmux.PortConn)
	return pmux.NewPortListener(ch, &net.TCPAddr{IP: net.IPv4zero}), ch
}

func TestAcceptStopsWhenPortListenerClosedBeforeAccept(t *testing.T) {
	l, _ := newClosablePortListener()
	_ = l.Close()
	ac, done := startAcceptLoop(l)
	requireLoopStopped(t, ac, done)
}

func TestAcceptStopsWhenPortListenerClosedWhileBlocked(t *testing.T) {
	l, _ := newClosablePortListener()
	ac, done := startAcceptLoop(l)
	<-ac.entered
	time.Sleep(20 * time.Millisecond)
	_ = l.Close()
	requireLoopStopped(t, ac, done)
}

// PortMux.Close closes the conn channels rather than the listeners.
func TestAcceptStopsWhenPortConnChannelClosed(t *testing.T) {
	l, ch := newClosablePortListener()
	ac, done := startAcceptLoop(l)
	<-ac.entered
	time.Sleep(20 * time.Millisecond)
	close(ch)
	requireLoopStopped(t, ac, done)
}
