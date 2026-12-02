package nps_mux

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

type queueTestItem struct{ id int }

// hammerBufChain pushes producers*perProducer items from concurrent goroutines
// while consumers pop. Consumers dereference the popped pointer, so the push
// side must publish the item's fields to them. After the producers finish, the
// chain is drained; every item must come out exactly once.
func hammerBufChain(t *testing.T, initSize, consumers int) {
	t.Helper()
	var chain bufChain
	chain.new(initSize)
	const producers, perProducer = 4, 2000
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
	hammerBufChain(t, 1<<14, 4)
}

// A tiny initial size forces the chain to grow many times while four producers
// push. Growth swaps the head dequeue, so two producers growing at once, or a
// producer pushing into a dequeue a consumer already dropped, would lose items.
// One consumer, as in the mux: popTail claims a slot by CAS on its value, so
// concurrent consumers can stall on a wrapped ring, which this test is not about.
func TestBufChainConcurrentGrowth(t *testing.T) {
	for i := 0; i < 20; i++ {
		hammerBufChain(t, 2, 1)
	}
}

const queueTestBound = 20 * time.Second

// Pop checks stop and then calls Wait while holding cond.L. If Stop did not
// take the same lock, a Stop landing between those two steps would broadcast to
// nobody and leave that Pop asleep forever.
func TestQueueStopSerializesWithWaiters(t *testing.T) {
	var pq priorityQueue
	pq.New()
	var cq connQueue
	cq.New()
	cases := []struct {
		name string
		lock sync.Locker
		stop func()
	}{
		{"priorityQueue", pq.cond.L, pq.Stop},
		{"connQueue", cq.cond.L, cq.Stop},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.lock.Lock()
			done := make(chan struct{})
			go func() {
				tc.stop()
				close(done)
			}()
			select {
			case <-done:
				tc.lock.Unlock()
				t.Fatal("Stop completed while a waiter held cond.L")
			case <-time.After(100 * time.Millisecond):
			}
			tc.lock.Unlock()
			select {
			case <-done:
			case <-time.After(queueTestBound):
				t.Fatal("Stop did not complete after cond.L was released")
			}
		})
	}
}

// hammerStoppableQueue runs producers, blocking consumers (Pop, as the
// writeSession goroutine does), polling consumers (TryPop, as Mux.release does
// while writeSession may still be popping) and a Stop call at the same time.
// total must stay below the smallest chain size the items land in: a growing
// chain is not what this test is about.
func hammerStoppableQueue(t *testing.T, total int, push func(id int), pop, tryPop func() (int, bool), stop func()) {
	t.Helper()
	const producers, blocking, polling = 2, 3, 2

	seen := make([]atomic.Int32, total)
	var popped atomic.Int64
	record := func(id int) {
		seen[id].Add(1)
		popped.Add(1)
	}

	var stopped atomic.Bool
	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for id := p; id < total; id += producers {
				push(id)
				runtime.Gosched()
			}
		}(p)
	}
	for c := 0; c < blocking; c++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				id, ok := pop()
				if !ok {
					return
				}
				record(id)
			}
		}()
	}
	for c := 0; c < polling; c++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if id, ok := tryPop(); ok {
					record(id)
					continue
				}
				if stopped.Load() {
					return
				}
				runtime.Gosched()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		deadline := time.Now().Add(queueTestBound / 2)
		for popped.Load() < int64(total)/2 && time.Now().Before(deadline) {
			runtime.Gosched()
		}
		stop()
		stopped.Store(true)
	}()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(queueTestBound):
		t.Fatal("goroutines did not finish: a blocked Pop missed the Stop wakeup")
	}
	// Pop gives up on stop even if items remain, so drain what is left.
	for {
		id, ok := tryPop()
		if !ok {
			break
		}
		record(id)
	}

	if n := popped.Load(); n != int64(total) {
		t.Fatalf("popped %d items, want %d", n, total)
	}
	for id := range seen {
		if n := seen[id].Load(); n != 1 {
			t.Fatalf("item %d popped %d times, want exactly once", id, n)
		}
	}
}

// Stop is a single write per queue, so one round only occasionally overlaps a
// Pop; repeating on fresh queues makes the detector see it reliably.
const hammerRounds = 30

func TestPriorityQueueConcurrentPushPopStop(t *testing.T) {
	unwrap := func(p *muxPackager) (int, bool) {
		if p == nil {
			return 0, false
		}
		return int(p.id), true
	}
	for round := 0; round < hammerRounds; round++ {
		var q priorityQueue
		q.New()
		// 200 items: 25 land in the 32-slot middle chain and 175 in the
		// 256-slot lowest chain, so both starving paths run and no chain grows.
		hammerStoppableQueue(t, 200,
			func(id int) {
				flag := muxNewMsg
				if id%8 == 0 {
					flag = muxNewConn
				}
				q.Push(&muxPackager{flag: flag, id: int32(id)})
			},
			func() (int, bool) { return unwrap(q.Pop()) },
			func() (int, bool) { return unwrap(q.TryPop()) },
			q.Stop,
		)
	}
}

func TestConnQueueConcurrentPushPopStop(t *testing.T) {
	unwrap := func(c *conn) (int, bool) {
		if c == nil {
			return 0, false
		}
		return int(c.connId), true
	}
	for round := 0; round < hammerRounds; round++ {
		var q connQueue
		q.New()
		hammerStoppableQueue(t, 28,
			func(id int) { q.Push(&conn{connId: int32(id)}) },
			func() (int, bool) { return unwrap(q.Pop()) },
			func() (int, bool) { return unwrap(q.TryPop()) },
			q.Stop,
		)
	}
}
