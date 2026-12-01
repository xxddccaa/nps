package conn

import (
	"net"
	"strconv"
	"testing"
	"time"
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
