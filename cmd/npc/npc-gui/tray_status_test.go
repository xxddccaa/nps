package main

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestTrayTooltip(t *testing.T) {
	for _, testCase := range []struct {
		connected, total int
		want             string
	}{
		{0, 0, "NPS 客户端 - 暂无客户端"},
		{0, 3, "NPS 客户端 - 已连接 0/3"},
		{2, 3, "NPS 客户端 - 已连接 2/3"},
		{-1, -1, "NPS 客户端 - 暂无客户端"},
	} {
		if got := trayTooltip(testCase.connected, testCase.total); got != testCase.want {
			t.Errorf("trayTooltip(%d,%d) = %q, want %q", testCase.connected, testCase.total, got, testCase.want)
		}
	}
}

func TestCountConnectedOnlyCountsConnectedStatus(t *testing.T) {
	connected, total := countConnected([]ShortClient{
		{Status: "connected"}, {Status: "connecting"}, {Status: "stopped"}, {Status: "connected"}, {},
	})
	if connected != 2 || total != 5 {
		t.Fatalf("got connected=%d total=%d, want 2/5", connected, total)
	}
	if connected, total := countConnected(nil); connected != 0 || total != 0 {
		t.Fatalf("nil input: got %d/%d", connected, total)
	}
}

func TestRunTooltipUpdaterAppliesOnlyOnChangeAndStopsOnCancel(t *testing.T) {
	var mutex sync.Mutex
	state := [3]int{1, 2, 1} // connected, total, ok
	var applied []string
	notify := make(chan struct{}, 16)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runTooltipUpdater(ctx, 5*time.Millisecond,
			func() (int, int, bool) {
				mutex.Lock()
				defer mutex.Unlock()
				return state[0], state[1], state[2] == 1
			},
			func(text string) {
				mutex.Lock()
				applied = append(applied, text)
				mutex.Unlock()
				notify <- struct{}{}
			})
	}()

	waitApplied := func(count int) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			mutex.Lock()
			n := len(applied)
			mutex.Unlock()
			if n >= count {
				return
			}
			select {
			case <-notify:
			case <-deadline:
				t.Fatalf("timed out waiting for %d applies, have %d", count, n)
			}
		}
	}

	waitApplied(1)
	time.Sleep(40 * time.Millisecond) // many ticks with unchanged state
	mutex.Lock()
	if len(applied) != 1 {
		t.Fatalf("unchanged state must not re-apply, got %v", applied)
	}
	state = [3]int{0, 0, 0} // fetch failure keeps the previous text
	mutex.Unlock()
	time.Sleep(20 * time.Millisecond)
	mutex.Lock()
	state = [3]int{2, 2, 1}
	mutex.Unlock()
	waitApplied(2)

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("updater did not stop after context cancel")
	}
	mutex.Lock()
	defer mutex.Unlock()
	want := []string{"NPS 客户端 - 已连接 1/2", "NPS 客户端 - 已连接 2/2"}
	if len(applied) != 2 || applied[0] != want[0] || applied[1] != want[1] {
		t.Fatalf("applied = %v, want %v", applied, want)
	}
}
