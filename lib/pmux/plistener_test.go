package pmux

import (
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

const closeBound = 2 * time.Second

func newTestPortListener() (*PortListener, chan *PortConn) {
	ch := make(chan *PortConn)
	return NewPortListener(ch, &net.TCPAddr{IP: net.IPv4zero}), ch
}

func acceptErr(l net.Listener) <-chan error {
	res := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if c != nil {
			c.Close()
		}
		res <- err
	}()
	return res
}

func waitAcceptClosed(t *testing.T, res <-chan error) {
	t.Helper()
	select {
	case err := <-res:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("Accept returned %v, want an error wrapping net.ErrClosed", err)
		}
	case <-time.After(closeBound):
		t.Fatal("Accept did not return")
	}
}

func countSuccesses(t *testing.T, closeFn func() error) int {
	t.Helper()
	const n = 8
	errs := make(chan error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- closeFn()
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	var ok int
	for err := range errs {
		if err == nil {
			ok++
		}
	}
	return ok
}

func TestPortListenerAcceptAfterClose(t *testing.T) {
	l, _ := newTestPortListener()
	if err := l.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	waitAcceptClosed(t, acceptErr(l))
}

func TestPortListenerCloseWakesBlockedAccept(t *testing.T) {
	l, _ := newTestPortListener()
	res := acceptErr(l)
	time.Sleep(20 * time.Millisecond)
	_ = l.Close()
	waitAcceptClosed(t, res)
}

// PortMux.Close closes the conn channels instead of the listeners.
func TestPortListenerAcceptOnClosedChannel(t *testing.T) {
	l, ch := newTestPortListener()
	res := acceptErr(l)
	time.Sleep(20 * time.Millisecond)
	close(ch)
	waitAcceptClosed(t, res)
	waitAcceptClosed(t, acceptErr(l))
}

func TestPortListenerCloseConcurrently(t *testing.T) {
	l, _ := newTestPortListener()
	if ok := countSuccesses(t, l.Close); ok != 1 {
		t.Fatalf("%d Close calls succeeded, want exactly 1", ok)
	}
	if err := l.Close(); err == nil {
		t.Fatal("Close after Close returned nil")
	}
}

func TestPortMuxCloseConcurrently(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	pMux := &PortMux{
		Listener:    l,
		done:        make(chan struct{}),
		clientConn:  make(chan *PortConn),
		httpConn:    make(chan *PortConn),
		httpsConn:   make(chan *PortConn),
		managerConn: make(chan *PortConn),
	}
	if ok := countSuccesses(t, pMux.Close); ok != 1 {
		t.Fatalf("%d Close calls succeeded, want exactly 1", ok)
	}
}
