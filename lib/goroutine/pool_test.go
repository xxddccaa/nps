package goroutine

import (
	"bytes"
	"io"
	"sync"
	"testing"
	"time"

	"ehang.io/nps/lib/file"
)

// HTTP and websocket hosts call CopyBuffer with a nil task; crossing the
// client's flow limit used to dereference it and kill the server.
func TestCopyBufferStopsAtFlowLimitWithoutTask(t *testing.T) {
	flow := &file.Flow{FlowLimit: 1} // MB
	src := bytes.NewReader(make([]byte, 4<<20))
	var dst bytes.Buffer
	_ = CopyBuffer(&dst, src, flow, nil, nil, "")
	if dst.Len() >= 4<<20 {
		t.Fatalf("copied %d bytes, flow limit not enforced", dst.Len())
	}
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("boom") }
func (panicReader) Write(b []byte) (int, error) { return len(b), nil }
func (panicReader) Close() error               { return nil }

// The ants pool recovers task panics; the wait group must still be released
// or the paired copy and its connections hang forever.
func TestCopyConnGroupReleasesWaitGroupOnPanic(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(1)
	var n int64
	func() {
		defer func() { _ = recover() }()
		copyConnGroup(newConnGroup(panicReader{}, panicReader{}, &wg, &n, nil, nil, nil, ""))
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("wait group not released after panic")
	}
}

var _ io.ReadWriteCloser = panicReader{}
