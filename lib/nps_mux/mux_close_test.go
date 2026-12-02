package nps_mux

import (
	"net"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const closeTestBound = 5 * time.Second

func newTestMuxPair(t *testing.T) (client, server *Mux) {
	t.Helper()
	c1, c2 := net.Pipe()
	client = NewMux(c1, "tcp", 0)
	server = NewMux(c2, "tcp", 0)
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Close()
	})
	return client, server
}

// goroutineHeaders returns the "goroutine N [state]:" header of every
// goroutine whose stack mentions fn.
func goroutineHeaders(fn string) (headers []string) {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	for _, g := range strings.Split(string(buf), "\n\n") {
		if !strings.Contains(g, fn) {
			continue
		}
		if i := strings.Index(g, "\n"); i >= 0 {
			g = g[:i]
		}
		headers = append(headers, g)
	}
	return headers
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(closeTestBound)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func anyHeaderHas(headers []string, states ...string) bool {
	for _, h := range headers {
		for _, s := range states {
			if strings.Contains(h, s) {
				return true
			}
		}
	}
	return false
}

func TestMuxAcceptDeliversNewConn(t *testing.T) {
	client, server := newTestMuxPair(t)
	client.sendInfo(muxNewConn, 7, nil)

	type result struct {
		c   net.Conn
		err error
	}
	res := make(chan result, 1)
	go func() {
		c, err := server.Accept()
		res <- result{c, err}
	}()
	select {
	case r := <-res:
		if r.err != nil {
			t.Fatalf("Accept: %v", r.err)
		}
		if id := r.c.(*conn).connId; id != 7 {
			t.Fatalf("accepted conn id %d, want 7", id)
		}
	case <-time.After(closeTestBound):
		t.Fatal("Accept did not return the new conn")
	}
}

// The delivery goroutine must not panic ("send on closed channel") when the
// mux is closed while it waits for someone to Accept the conn it just popped.
func TestMuxCloseWhileNewConnDeliveryBlocked(t *testing.T) {
	client, server := newTestMuxPair(t)
	const connId = 1
	client.sendInfo(muxNewConn, connId, nil)

	waitUntil(t, "readSession parked delivering the new conn", func() bool {
		return anyHeaderHas(goroutineHeaders("(*Mux).readSession.func1"), "[chan send", "[select")
	})
	if _, ok := server.connMap.Get(connId); !ok {
		t.Fatal("new conn was not registered before delivery")
	}

	if err := server.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_ = client.Close()

	waitUntil(t, "readSession goroutines to exit", func() bool {
		return len(goroutineHeaders("(*Mux).readSession.func1")) == 0
	})
	waitUntil(t, "the undelivered conn to be released", func() bool {
		return server.connMap.Size() == 0
	})
	if _, err := server.Accept(); err == nil || !strings.Contains(err.Error(), "the mux has closed") {
		t.Fatalf("Accept after Close: got %v, want an error containing %q", err, "the mux has closed")
	}
}

// lib/conn.Accept only stops on an error containing "the mux has closed", so a
// pending Accept must report exactly that when the mux closes under it.
func TestMuxCloseWakesPendingAccept(t *testing.T) {
	_, server := newTestMuxPair(t)
	errCh := make(chan error, 1)
	go func() {
		_, err := server.Accept()
		errCh <- err
	}()
	waitUntil(t, "Accept to block", func() bool {
		return anyHeaderHas(goroutineHeaders("(*Mux).Accept"), "[chan receive", "[select")
	})

	_ = server.Close()
	select {
	case err := <-errCh:
		if err == nil || !strings.Contains(err.Error(), "the mux has closed") {
			t.Fatalf("pending Accept returned %v, want an error containing %q", err, "the mux has closed")
		}
	case <-time.After(closeTestBound):
		t.Fatal("pending Accept was not woken by Close")
	}
}

func TestMuxConcurrentClose(t *testing.T) {
	_, server := newTestMuxPair(t)
	const n = 8
	errs := make(chan error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- server.Close()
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
	if ok != 1 {
		t.Fatalf("%d Close calls succeeded, want exactly 1", ok)
	}
}

// A processed ping reply's buffer goes back to windowBuff and may belong to
// another goroutine. When Close wakes the ping reader it must not parse that
// buffer again: that is a data race with the buffer's next owner and it records
// a bogus latency sample, which is what this test observes.
func TestMuxClosePingReaderIgnoresProcessedReply(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close() // nobody reads c2, so the mux has no traffic of its own
	m := NewMux(c1, "tcp", 0)
	t.Cleanup(func() { _ = m.Close() })

	ts, err := time.Now().Add(-time.Second).UTC().MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	buf := windowBuff.Get()[:len(ts)]
	copy(buf, ts)
	m.pingCh <- buf
	waitUntil(t, "the ping reply to be processed", func() bool {
		return atomic.LoadUint64(&m.latency) != 0
	})
	waitUntil(t, "the ping reader to wait for the next reply", func() bool {
		return anyHeaderHas(goroutineHeaders("(*Mux).ping.func2"), "[select")
	})
	before := atomic.LoadUint64(&m.latency)

	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitUntil(t, "the ping reader to exit", func() bool {
		return len(goroutineHeaders("(*Mux).ping.func2")) == 0
	})
	if after := atomic.LoadUint64(&m.latency); after != before {
		t.Fatal("Close made the ping reader record a latency sample from an already processed reply")
	}
}
