package nps_mux

import (
	"bytes"
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"
)

func queueElement(s string) *listElement {
	return &listElement{Buf: []byte(s), L: uint16(len(s))}
}

func TestReceiveQueueFIFOAndStop(t *testing.T) {
	q := newReceiveWindowQueue()
	for _, s := range []string{"first", "", "last"} {
		if err := q.Push(queueElement(s)); err != nil {
			t.Fatal(err)
		}
	}
	if q.Len() != 9 {
		t.Fatalf("length = %d", q.Len())
	}
	q.Stop()
	q.Stop()
	for _, s := range []string{"first", "", "last"} {
		e, err := q.Pop()
		if err != nil || string(e.Buf) != s {
			t.Fatalf("Pop = %v, %v; want %q", e, err, s)
		}
	}
	if _, err := q.Pop(); !errors.Is(err, io.EOF) {
		t.Fatalf("stop: %v", err)
	}
	if err := q.Push(queueElement("late")); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("late push: %v", err)
	}
	if q.Len() != 0 {
		t.Fatal("queue not drained")
	}
}

func TestReceiveQueueWakeAndDeadline(t *testing.T) {
	q := newReceiveWindowQueue()
	t.Cleanup(q.Stop)
	result := make(chan error, 1)
	go func() { _, err := q.Pop(); result <- err }()
	select {
	case err := <-result:
		t.Fatalf("empty queue did not block: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	q.SetTimeOut(time.Now().Add(-time.Second))
	select {
	case err := <-result:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("deadline: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("deadline update did not wake reader")
	}
	q.SetTimeOut(time.Now().Add(30 * time.Millisecond))
	go func() { _, err := q.Pop(); result <- err }()
	select {
	case err := <-result:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("future deadline: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("future deadline did not expire")
	}
	q.SetTimeOut(time.Time{})
	go func() {
		e, err := q.Pop()
		if err == nil && string(e.Buf) != "wake" {
			err = errors.New("wrong data")
		}
		result <- err
	}()
	if err := q.Push(queueElement("wake")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("push did not wake reader")
	}
}

func TestReceiveQueueStopWakesAll(t *testing.T) {
	q := newReceiveWindowQueue()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := q.Pop(); !errors.Is(err, io.EOF) {
				t.Errorf("stop: %v", err)
			}
		}()
	}
	q.Stop()
	waitReaders(t, &wg)
}

func waitReaders(t *testing.T, wg *sync.WaitGroup) {
	t.Helper()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		buf := make([]byte, 1<<20)
		n := runtime.Stack(buf, true)
		t.Fatalf("reader failed to exit:\n%s", buf[:n])
	}
}

func TestReceiveQueueCloseDrainRace(t *testing.T) {
	for batch := 0; batch < 100; batch++ {
		var wg sync.WaitGroup
		for i := 0; i < 100; i++ {
			q := newReceiveWindowQueue()
			if err := q.Push(queueElement("data")); err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			wg.Add(3)
			go func() {
				defer wg.Done()
				<-start
				e, err := q.Pop()
				if err != nil && !errors.Is(err, io.EOF) {
					t.Error(err)
				}
				if e != nil && string(e.Buf) != "data" {
					t.Error("corrupted data")
				}
			}()
			go func() {
				defer wg.Done()
				<-start
				q.Stop()
				for q.TryPop() != nil {
				}
			}()
			go func() { defer wg.Done(); <-start; q.Stop() }()
			close(start)
		}
		waitReaders(t, &wg)
	}
}

func TestReceiveQueueConcurrentDelivery(t *testing.T) {
	q := newReceiveWindowQueue()
	defer q.Stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10000; i++ {
			b := []byte{byte(i), byte(i >> 8)}
			if err := q.Push(&listElement{Buf: b, L: 2}); err != nil {
				t.Error(err)
				return
			}
		}
		q.Stop()
	}()
	for i := 0; i < 10000; i++ {
		e, err := q.Pop()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(e.Buf, []byte{byte(i), byte(i >> 8)}) {
			t.Fatalf("out of order at %d", i)
		}
	}
	<-done
	if _, err := q.Pop(); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

func TestReceiveWindowCloseRace(t *testing.T) {
	m := &Mux{bw: NewBandwidth(nil)}
	m.isClose.Store(true)
	for batch := 0; batch < 100; batch++ {
		var wg sync.WaitGroup
		for i := 0; i < 100; i++ {
			w := new(receiveWindow)
			w.New(m)
			start := make(chan struct{})
			wg.Add(3)
			go func() { defer wg.Done(); <-start; w.Read(make([]byte, 32), 1) }()
			go func() { defer wg.Done(); <-start; b := windowBuff.Get(); copy(b, "data"); w.Write(b[:4], 4, false, 1) }()
			go func() { defer wg.Done(); <-start; w.CloseWindow(); w.CloseWindow() }()
			close(start)
		}
		waitReaders(t, &wg)
	}
}
