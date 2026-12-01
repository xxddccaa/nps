package main

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ehang.io/nps/client"
)

// fakeRPC stands in for client.TRPClient. Start blocks until Close (or lose) and can be told to
// finish its shutdown only after release, which models a slow teardown of an old connection.
type fakeRPC struct {
	connected    atomic.Bool
	closed       chan struct{}
	lost         chan struct{}
	release      chan struct{}
	exited       chan struct{}
	closeOnce    sync.Once
	lostOnce     sync.Once
	holdShutdown bool
}

func newFakeRPC(holdShutdown bool) *fakeRPC {
	return &fakeRPC{
		closed: make(chan struct{}), lost: make(chan struct{}), release: make(chan struct{}),
		exited: make(chan struct{}), holdShutdown: holdShutdown,
	}
}

func (f *fakeRPC) Start() {
	defer close(f.exited)
	f.connected.Store(true)
	select {
	case <-f.closed:
	case <-f.lost:
	}
	f.connected.Store(false)
	if f.holdShutdown {
		<-f.release
	}
}

func (f *fakeRPC) Close() {
	f.closeOnce.Do(func() { close(f.closed) })
	f.connected.Store(false)
}

func (f *fakeRPC) IsConnected() bool { return f.connected.Load() }

func (f *fakeRPC) lose() { f.lostOnce.Do(func() { close(f.lost) }) }

func (f *fakeRPC) isClosed() bool {
	select {
	case <-f.closed:
		return true
	default:
		return false
	}
}

type fakeFactory struct {
	mu           sync.Mutex
	created      []*fakeRPC
	holdShutdown bool
	dropAfter    time.Duration
}

func (factory *fakeFactory) build(string, string, bool, client.Logger) rpcClient {
	instance := newFakeRPC(factory.holdShutdown)
	factory.mu.Lock()
	factory.created = append(factory.created, instance)
	factory.mu.Unlock()
	if factory.dropAfter > 0 {
		time.AfterFunc(factory.dropAfter, instance.lose)
	}
	return instance
}

func (factory *fakeFactory) get(index int) *fakeRPC {
	factory.mu.Lock()
	defer factory.mu.Unlock()
	if index >= len(factory.created) {
		return nil
	}
	return factory.created[index]
}

func (factory *fakeFactory) count() int {
	factory.mu.Lock()
	defer factory.mu.Unlock()
	return len(factory.created)
}

func installFakeClients(testHandle *testing.T, factory *fakeFactory) {
	testHandle.Helper()
	isolateGUIStorage(testHandle)
	originalFactory, originalDelay := newRPCClient, reconnectDelay
	newRPCClient = factory.build
	reconnectDelay = time.Millisecond
	testHandle.Cleanup(func() {
		stopAllClients()
		closeAllLogStores()
		newRPCClient, reconnectDelay = originalFactory, originalDelay
	})
}

func eventually(testHandle *testing.T, what string, condition func() bool) {
	testHandle.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			testHandle.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func statusOf(testHandle *testing.T, addr, key string) string {
	testHandle.Helper()
	list, err := (&App{}).GetShortcuts()
	if err != nil {
		testHandle.Fatal(err)
	}
	for _, item := range list {
		if item.Addr == addr && item.Key == key {
			return item.Status
		}
	}
	testHandle.Fatalf("shortcut %s|%s not listed", addr, key)
	return ""
}

func TestRestartAfterStopIsNotClobberedByOldRun(testHandle *testing.T) {
	factory := &fakeFactory{holdShutdown: true}
	installFakeClients(testHandle, factory)
	app := &App{}
	addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "k"})
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "first run connected", func() bool { return statusOf(testHandle, "srv:1", "k") == "connected" })
	oldClient := factory.get(0)

	if err := app.ToggleClient("n", "srv:1", "k", false, false); err != nil {
		testHandle.Fatal(err)
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "second run connected", func() bool {
		return factory.count() == 2 && statusOf(testHandle, "srv:1", "k") == "connected"
	})
	newClient := factory.get(1)

	close(oldClient.release)
	<-oldClient.exited
	time.Sleep(200 * time.Millisecond)

	if newClient.isClosed() {
		testHandle.Fatal("old run closed the client of the new run")
	}
	if status := statusOf(testHandle, "srv:1", "k"); status != "connected" {
		testHandle.Fatalf("old run wiped the new run state: status = %q", status)
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, false); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "new client closed by stop", newClient.isClosed)
	if status := statusOf(testHandle, "srv:1", "k"); status != "stopped" {
		testHandle.Fatalf("status after stop = %q", status)
	}
}

func TestRapidRestartsLeaveExactlyOneLiveClient(testHandle *testing.T) {
	factory := &fakeFactory{}
	installFakeClients(testHandle, factory)
	app := &App{}
	addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "k"})
	for round := 0; round < 25; round++ {
		if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
			testHandle.Fatal(err)
		}
		if err := app.ToggleClient("n", "srv:1", "k", false, false); err != nil {
			testHandle.Fatal(err)
		}
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "final run connected", func() bool { return statusOf(testHandle, "srv:1", "k") == "connected" })
	time.Sleep(100 * time.Millisecond)
	live := 0
	for index := 0; index < factory.count(); index++ {
		if !factory.get(index).isClosed() {
			live++
		}
	}
	if live != 1 {
		testHandle.Fatalf("%d clients still open, want exactly 1", live)
	}
}

func TestStartingRunningClientCreatesNoSecondClient(testHandle *testing.T) {
	factory := &fakeFactory{}
	installFakeClients(testHandle, factory)
	app := &App{}
	addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "k"})
	for round := 0; round < 3; round++ {
		if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
			testHandle.Fatal(err)
		}
	}
	eventually(testHandle, "connected", func() bool { return statusOf(testHandle, "srv:1", "k") == "connected" })
	if count := factory.count(); count != 1 {
		testHandle.Fatalf("created %d clients for one run", count)
	}
}

func settledGoroutines() int {
	var count int
	for attempt := 0; attempt < 20; attempt++ {
		runtime.GC()
		count = runtime.NumGoroutine()
		time.Sleep(10 * time.Millisecond)
		if runtime.NumGoroutine() == count {
			break
		}
	}
	return count
}

func TestReconnectDoesNotLeakGoroutines(testHandle *testing.T) {
	factory := &fakeFactory{dropAfter: 3 * time.Millisecond}
	installFakeClients(testHandle, factory)
	app := &App{}
	addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "k"})
	baseline := settledGoroutines()
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "10 reconnects", func() bool { return factory.count() >= 10 })
	early := runtime.NumGoroutine()
	eventually(testHandle, "80 reconnects", func() bool { return factory.count() >= 80 })
	late := runtime.NumGoroutine()
	if late > early+10 {
		testHandle.Fatalf("goroutines grew from %d to %d across reconnects", early, late)
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, false); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "goroutines to wind down", func() bool { return runtime.NumGoroutine() <= baseline+3 })
	_ = fmt.Sprint(baseline)
}
