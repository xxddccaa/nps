package rate

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

// The ticker goroutine updates the current rate while clients.json is being
// serialized and the web list reads it; run with -race.
func TestNowRateConcurrentReadAndMarshal(t *testing.T) {
	r := NewRate(1 << 20)
	r.Start()
	defer r.Stop()
	deadline := time.Now().Add(2500 * time.Millisecond)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(deadline) {
				r.Get(64)
				if _, err := json.Marshal(r); err != nil {
					t.Error(err)
					return
				}
				_ = r.Current()
			}
		}()
	}
	wg.Wait()
}

func TestMarshalKeepsNowRateField(t *testing.T) {
	r := NewRate(0)
	r.NowRate = 42
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ NowRate int64 }
	if err := json.Unmarshal(b, &got); err != nil || got.NowRate != 42 {
		t.Fatalf("marshal = %s, %v; want NowRate 42", b, err)
	}
	var back Rate
	if err := json.Unmarshal(b, &back); err != nil || back.Current() != 42 {
		t.Fatalf("unmarshal = %+v, %v", back, err)
	}
}
