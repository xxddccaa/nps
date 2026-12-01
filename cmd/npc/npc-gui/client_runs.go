package main

import (
	"context"
	"sync"
	"time"

	"ehang.io/nps/client"
)

// rpcClient is the part of client.TRPClient the GUI drives; tests substitute a fake.
type rpcClient interface {
	Start()
	Close()
	IsConnected() bool
}

var (
	disconnectTimeout = 60
	connType          = "tcp"
	reconnectDelay    = 5 * time.Second
)

var newRPCClient = func(server, vkey string, tlsEnable bool, logger client.Logger) rpcClient {
	instance := client.NewRPClient(server, vkey, connType, "", nil, disconnectTimeout)
	instance.SetTlsEnable(tlsEnable)
	instance.SetLogger(logger)
	return instance
}

// clientRun is one start-to-stop cycle of a client. The registry holds a run under its client id and
// a goroutine only ever writes to the run it was started for, so a restart under the same id is not
// disturbed by the previous run still winding down.
type clientRun struct {
	id     string
	cancel context.CancelFunc
	done   chan struct{}

	// Captured at start so the goroutine never reads the package-level seams, which tests swap.
	newClient func(server, vkey string, tlsEnable bool, logger client.Logger) rpcClient
	retryWait time.Duration

	mu        sync.Mutex
	rpc       rpcClient
	attempted bool
	connected bool
	errText   string
}

var (
	runsMu sync.Mutex
	runs   = make(map[string]*clientRun)
)

// startClientRun reports false when the id already has a live run.
func startClientRun(id, server, vkey string, tlsEnable bool) bool {
	runsMu.Lock()
	defer runsMu.Unlock()
	if _, ok := runs[id]; ok {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &clientRun{id: id, cancel: cancel, done: make(chan struct{}), newClient: newRPCClient, retryWait: reconnectDelay}
	runs[id] = run
	go run.loop(ctx, server, vkey, tlsEnable)
	return true
}

// stopClientRun closes the live connection before returning, so an immediate restart does not
// connect while the old session still holds the server-side slot for the same key.
func stopClientRun(id string) bool {
	runsMu.Lock()
	run, ok := runs[id]
	delete(runs, id)
	runsMu.Unlock()
	if !ok {
		return false
	}
	run.cancel()
	run.mu.Lock()
	current := run.rpc
	run.mu.Unlock()
	if current != nil {
		current.Close()
	}
	return true
}

func stopAllClients() {
	runsMu.Lock()
	all := make([]*clientRun, 0, len(runs))
	for id, run := range runs {
		all = append(all, run)
		delete(runs, id)
	}
	runsMu.Unlock()
	for _, run := range all {
		run.cancel()
		run.mu.Lock()
		current := run.rpc
		run.mu.Unlock()
		if current != nil {
			current.Close()
		}
	}
	for _, run := range all {
		select {
		case <-run.done:
		case <-time.After(3 * time.Second):
		}
	}
}

func lookupClientRun(id string) *clientRun {
	runsMu.Lock()
	defer runsMu.Unlock()
	return runs[id]
}

func (r *clientRun) loop(ctx context.Context, server, vkey string, tlsEnable bool) {
	defer close(r.done)
	logger := &trpcLogger{store: getClientLogStore(r.id)}
	logger.Info("启动 NPC 客户端: server=%s, vkey=%s, tls=%v", server, vkey, tlsEnable)
	defer logger.Info("停止 NPC 客户端")

	for ctx.Err() == nil {
		logger.Info("连接服务器")
		instance := r.newClient(server, vkey, tlsEnable, logger)
		r.beginAttempt(instance)

		attemptCtx, endAttempt := context.WithCancel(ctx)
		unhook := context.AfterFunc(ctx, instance.Close)
		monitorDone := make(chan struct{})
		go func() {
			defer close(monitorDone)
			r.monitor(attemptCtx, instance, logger)
		}()

		instance.Start()

		endAttempt()
		<-monitorDone
		unhook()
		instance.Close()
		r.endAttempt()

		timer := time.NewTimer(r.retryWait)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (r *clientRun) beginAttempt(instance rpcClient) {
	r.mu.Lock()
	r.rpc = instance
	r.connected = false
	r.mu.Unlock()
}

func (r *clientRun) endAttempt() {
	r.mu.Lock()
	r.rpc = nil
	r.connected = false
	r.mu.Unlock()
}

// monitor mirrors the connection state of one attempt into the run until that attempt ends.
func (r *clientRun) monitor(ctx context.Context, instance rpcClient, logger *trpcLogger) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	initialTimeout := time.NewTimer(5 * time.Second)
	defer initialTimeout.Stop()
	connected := false

	for {
		select {
		case <-ctx.Done():
			return
		case <-initialTimeout.C:
			if !connected {
				r.mu.Lock()
				r.attempted = true
				r.connected = false
				r.errText = "连接服务器失败，正在重新连接..."
				r.mu.Unlock()
				logger.Error("连接服务器失败 (timeout)，将自动重连")
			}
		case <-ticker.C:
			isNowConnected := instance.IsConnected()
			if isNowConnected && !connected {
				r.mu.Lock()
				r.attempted = true
				r.connected = true
				r.errText = ""
				r.mu.Unlock()
				logger.Info("客户端连接成功")
				connected = true
			} else if !isNowConnected && connected {
				r.mu.Lock()
				r.connected = false
				r.errText = "连接已断开，正在重新连接..."
				r.mu.Unlock()
				logger.Warn("客户端连接已断开")
				connected = false
			}
		}
	}
}

// snapshot returns the status string and error text shown for this run.
func (r *clientRun) snapshot() (status, errText string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.connected {
		return "connected", ""
	}
	return "connecting", r.errText
}
