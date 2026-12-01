package main

import (
	"errors"
	"io"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ehang.io/nps/client"
	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/version"
)

// fakeRPC stands in for client.TRPClient. Start blocks until Close (or lose) and can be told to
// finish its shutdown only after release, which models a slow teardown of an old connection.
type fakeRPC struct {
	connected    atomic.Bool
	statusMu     sync.Mutex
	state        client.ConnectionState
	failure      error
	offline      bool
	closed       chan struct{}
	lost         chan struct{}
	release      chan struct{}
	exited       chan struct{}
	closeOnce    sync.Once
	lostOnce     sync.Once
	holdShutdown bool
	returnNow    bool
	onStart      func(*fakeRPC)
}

func newFakeRPC(holdShutdown bool) *fakeRPC {
	return &fakeRPC{
		closed: make(chan struct{}), lost: make(chan struct{}), release: make(chan struct{}),
		exited: make(chan struct{}), holdShutdown: holdShutdown,
	}
}

func (f *fakeRPC) setStatus(state client.ConnectionState, failure error) {
	f.statusMu.Lock()
	f.state, f.failure = state, failure
	f.statusMu.Unlock()
}

func (f *fakeRPC) ConnectionStatus() (client.ConnectionState, error) {
	f.statusMu.Lock()
	defer f.statusMu.Unlock()
	return f.state, f.failure
}

func (f *fakeRPC) Start() {
	defer close(f.exited)
	if f.onStart != nil {
		f.onStart(f)
	}
	if f.returnNow {
		return
	}
	if !f.offline {
		f.connected.Store(true)
	}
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
	offline      bool
	onStart      func(*fakeRPC)
	returnNow    bool
}

func (factory *fakeFactory) build(string, string, bool, client.Logger) rpcClient {
	instance := newFakeRPC(factory.holdShutdown)
	instance.offline, instance.onStart, instance.returnNow = factory.offline, factory.onStart, factory.returnNow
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
}

func TestStatusDistinguishesFailureKinds(testHandle *testing.T) {
	testCases := []struct {
		name      string
		state     client.ConnectionState
		failure   error
		wantState string
		wantText  string
	}{
		{name: "connecting", state: client.StateConnecting, wantState: "connecting"},
		{name: "network failure", state: client.StateNetworkFailed, failure: errors.New("dial tcp srv:1: connection refused to private-key"), wantState: "network_failed", wantText: "网络连接失败，正在重试: dial tcp srv:1: connection refused to ***"},
		{name: "authentication failure", state: client.StateAuthFailed, failure: client.ErrAuthFailed, wantState: "auth_failed"},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			factory := &fakeFactory{offline: true, onStart: func(instance *fakeRPC) { instance.setStatus(testCase.state, testCase.failure) }}
			installFakeClients(testHandle, factory)
			app := &App{}
			addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "private-key"})
			if err := app.ToggleClient("n", "srv:1", "private-key", false, true); err != nil {
				testHandle.Fatal(err)
			}
			eventually(testHandle, testCase.wantState, func() bool { return statusOf(testHandle, "srv:1", "private-key") == testCase.wantState })
			list, _ := app.GetShortcuts()
			if testCase.wantText != "" && list[0].Error != testCase.wantText {
				testHandle.Fatalf("error text = %q, want %q", list[0].Error, testCase.wantText)
			}
			if testCase.wantState == "auth_failed" && list[0].Error == "" {
				testHandle.Fatal("authentication failure shows no explanation")
			}
			if list[0].Running {
				testHandle.Fatal("a client that is not connected must not report Running")
			}
		})
	}
}

func TestFailureTextDoesNotClaimADropForAClientThatNeverConnected(testHandle *testing.T) {
	factory := &fakeFactory{returnNow: true, onStart: func(instance *fakeRPC) {
		instance.setStatus(client.StateNetworkFailed, errors.New("connection refused"))
	}}
	installFakeClients(testHandle, factory)
	app := &App{}
	addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "k"})
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "two attempts", func() bool { return factory.count() >= 2 })
	list, _ := app.GetShortcuts()
	if want := "网络连接失败，正在重试: connection refused"; list[0].Error != want {
		testHandle.Fatalf("error text between attempts = %q, want %q", list[0].Error, want)
	}
}

func TestConnectedStatusRequiresRealConnection(testHandle *testing.T) {
	factory := &fakeFactory{offline: true, onStart: func(instance *fakeRPC) { instance.setStatus(client.StateConnected, nil) }}
	installFakeClients(testHandle, factory)
	app := &App{}
	addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "k"})
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "client started", func() bool { return factory.count() == 1 })
	time.Sleep(50 * time.Millisecond)
	if status := statusOf(testHandle, "srv:1", "k"); status == "connected" {
		testHandle.Fatal("status reported connected although IsConnected is false")
	}
}

func TestAuthenticationFailureStopsRetryingButNetworkFailureRetries(testHandle *testing.T) {
	authFactory := &fakeFactory{returnNow: true, onStart: func(instance *fakeRPC) {
		instance.setStatus(client.StateAuthFailed, client.ErrAuthFailed)
	}}
	installFakeClients(testHandle, authFactory)
	app := &App{}
	addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "k"})
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "auth_failed", func() bool { return statusOf(testHandle, "srv:1", "k") == "auth_failed" })
	time.Sleep(100 * time.Millisecond)
	if count := authFactory.count(); count != 1 {
		testHandle.Fatalf("retried %d times after authentication failure", count)
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if count := authFactory.count(); count != 1 {
		testHandle.Fatal("starting an authentication-failed client must wait for the user to stop it first")
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, false); err != nil {
		testHandle.Fatal(err)
	}
	if status := statusOf(testHandle, "srv:1", "k"); status != "stopped" {
		testHandle.Fatalf("status after stop = %q", status)
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "fresh attempt after stop and start", func() bool { return authFactory.count() == 2 })

	networkFactory := &fakeFactory{returnNow: true, onStart: func(instance *fakeRPC) {
		instance.setStatus(client.StateNetworkFailed, errors.New("connection refused"))
	}}
	newRPCClient = networkFactory.build
	addShortcut(ShortClient{Name: "m", Addr: "srv:2", Key: "k"})
	if err := app.ToggleClient("m", "srv:2", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "network failure retried", func() bool { return networkFactory.count() >= 3 })
	if status := statusOf(testHandle, "srv:2", "k"); status != "network_failed" {
		testHandle.Fatalf("status between retries = %q", status)
	}
}

func rejectingAuthServer(testHandle *testing.T, accepted *atomic.Int32) string {
	testHandle.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testHandle.Fatal(err)
	}
	testHandle.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			accepted.Add(1)
			go func() {
				defer connection.Close()
				_ = connection.SetDeadline(time.Now().Add(2 * time.Second))
				wire := conn.NewConn(connection)
				if _, err := wire.GetShortContent(len(common.CONN_TEST)); err != nil {
					return
				}
				if _, err := wire.GetShortLenContent(); err != nil {
					return
				}
				if _, err := wire.GetShortLenContent(); err != nil {
					return
				}
				if _, err := wire.Write([]byte(crypt.Md5(version.GetVersion()))); err != nil {
					return
				}
				if _, err := wire.GetShortContent(32); err != nil {
					return
				}
				_, _ = wire.Write([]byte(common.VERIFY_EER))
				_, _ = io.Copy(io.Discard, connection)
			}()
		}
	}()
	return listener.Addr().String()
}

func TestRealClientStopsRetryingAfterRejectedKey(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	testHandle.Cleanup(func() { stopAllClients(); closeAllLogStores() })
	originalDelay := reconnectDelay
	reconnectDelay = time.Millisecond
	testHandle.Cleanup(func() { reconnectDelay = originalDelay })
	var accepted atomic.Int32
	addr := rejectingAuthServer(testHandle, &accepted)
	addShortcut(ShortClient{Name: "n", Addr: addr, Key: "wrong-key"})
	if err := (&App{}).ToggleClient("n", addr, "wrong-key", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "auth_failed", func() bool { return statusOf(testHandle, addr, "wrong-key") == "auth_failed" })
	time.Sleep(300 * time.Millisecond)
	if count := accepted.Load(); count != 1 {
		testHandle.Fatalf("server saw %d connection attempts with a rejected key", count)
	}
}
