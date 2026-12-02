package nps_mux

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"
)

type queueTestItem struct{ id int }

// hammerBufChain pushes producers*perProducer items from concurrent goroutines
// while consumers pop. Consumers dereference the popped pointer, so the push
// side must publish the item's fields to them. After the producers finish, the
// chain is drained; every item must come out exactly once.
func hammerBufChain(t *testing.T, initSize int) {
	t.Helper()
	var chain bufChain
	chain.new(initSize)
	const producers, perProducer, consumers = 4, 2000, 4
	const total = producers * perProducer

	seen := make([]atomic.Int32, total)
	var popped atomic.Int64
	consume := func(stop *atomic.Bool) {
		for {
			ptr, ok := chain.popTail()
			if ok {
				seen[(*queueTestItem)(ptr).id].Add(1)
				popped.Add(1)
				continue
			}
			if stop.Load() {
				return
			}
			runtime.Gosched()
		}
	}

	var producersDone atomic.Bool
	var prod, cons sync.WaitGroup
	for p := 0; p < producers; p++ {
		prod.Add(1)
		go func(p int) {
			defer prod.Done()
			for i := 0; i < perProducer; i++ {
				chain.pushHead(unsafe.Pointer(&queueTestItem{id: p*perProducer + i}))
			}
		}(p)
	}
	for c := 0; c < consumers; c++ {
		cons.Add(1)
		go func() {
			defer cons.Done()
			consume(&producersDone)
		}()
	}
	prod.Wait()
	producersDone.Store(true)
	cons.Wait()
	// A consumer may have seen "empty" just before the last push landed.
	var final atomic.Bool
	final.Store(true)
	consume(&final)

	if n := popped.Load(); n != total {
		t.Fatalf("popped %d items, want %d", n, total)
	}
	for id := range seen {
		if n := seen[id].Load(); n != 1 {
			t.Fatalf("item %d popped %d times, want exactly once", id, n)
		}
	}
}

func TestBufChainConcurrentPushPop(t *testing.T) {
	// Large enough that the chain never grows: isolates the slot hand-off.
	hammerBufChain(t, 1<<14)
}
