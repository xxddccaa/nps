package file

import (
	"runtime"
	"testing"
	"time"
)

func settledGoroutines() int {
	for i := 0; i < 20; i++ {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	return runtime.NumGoroutine()
}

// Every successful IP-whitelist authorisation calls UpdateClient, which used
// to start a new rate ticker goroutine without stopping the previous one;
// deleting a client never stopped its ticker either.
func TestClientRateGoroutinesDoNotLeak(t *testing.T) {
	db := newTestDb(t)
	before := settledGoroutines()
	c := newTestClient()
	if err := db.NewClient(c); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if err := db.UpdateClient(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DelClient(c.Id); err != nil {
		t.Fatal(err)
	}
	if after := settledGoroutines(); after > before+2 {
		t.Fatalf("goroutines grew from %d to %d", before, after)
	}
}
