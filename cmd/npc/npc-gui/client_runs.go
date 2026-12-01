package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"ehang.io/nps/client"
	"ehang.io/nps/lib/common"
)

// Values of ShortClient.Status. The tray counts statusConnected only.
const (
	statusStopped       = "stopped"
	statusConnecting    = "connecting"
	statusConnected     = "connected"
	statusAuthFailed    = "auth_failed"
	statusNetworkFailed = "network_failed"
)

const authFailedText = "认证失败：密钥不正确，已停止重试。请检查密钥后重新开启"

// rpcClient is the part of client.TRPClient the GUI drives; tests substitute a fake.
type rpcClient interface {
	Start()
	Close()
	IsConnected() bool
	ConnectionStatus() (client.ConnectionState, error)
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
	// A wrong key never starts working by retrying, and repeated rejections only fill the server log.
	instance.SetStopOnAuthFailure(true)
	return instance
}

// clientRun is one start-to-stop cycle of a client. The registry holds a run under its client id and
// a goroutine only ever writes to the run it was started for, so a restart under the same id is not
// disturbed by the previous run still winding down.
type clientRun struct {
	id     string
	vkey   string
	cancel context.CancelFunc
	done   chan struct{}

	// Captured at start so the goroutine never reads the package-level seams, which tests swap.
	newClient func(server, vkey string, tlsEnable bool, logger client.Logger) rpcClient
	retryWait time.Duration

	mu          sync.Mutex
	rpc         rpcClient
	authFailed  bool
	lastFailure string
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
	run := &clientRun{id: id, vkey: vkey, cancel: cancel, done: make(chan struct{}), newClient: newRPCClient, retryWait: reconnectDelay}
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
		unhook := context.AfterFunc(ctx, instance.Close)

		instance.Start()

		unhook()
		// Close resets the library state to stopped, so the outcome has to be read first.
		state, failure := instance.ConnectionStatus()
		instance.Close()
		if ctx.Err() != nil {
			return
		}
		if state == client.StateAuthFailed || errors.Is(failure, client.ErrAuthFailed) {
			logger.Error("认证失败，已停止重试，请检查密钥是否正确")
			r.finishAuthFailed()
			return
		}
		r.endAttempt(failure)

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
	r.mu.Unlock()
}

func (r *clientRun) endAttempt(failure error) {
	text := "连接已断开，正在重新连接"
	if failure != nil {
		text += ": " + common.RedactSecrets(failure.Error(), r.vkey)
	}
	r.mu.Lock()
	r.rpc = nil
	r.lastFailure = text
	r.mu.Unlock()
}

// finishAuthFailed keeps the run registered so the failure stays visible until the user stops it.
func (r *clientRun) finishAuthFailed() {
	r.mu.Lock()
	r.rpc = nil
	r.authFailed = true
	r.mu.Unlock()
}

// snapshot derives the status shown for this run from the library state on demand. The failure text
// is sticky until the next successful connection so the status does not flicker back to "connecting"
// every time the library starts a new retry.
func (r *clientRun) snapshot() (status, errText string) {
	r.mu.Lock()
	instance, authFailed := r.rpc, r.authFailed
	r.mu.Unlock()
	if authFailed {
		return statusAuthFailed, authFailedText
	}
	if instance != nil {
		if instance.IsConnected() {
			r.mu.Lock()
			r.lastFailure = ""
			r.mu.Unlock()
			return statusConnected, ""
		}
		state, failure := instance.ConnectionStatus()
		switch {
		case state == client.StateAuthFailed || errors.Is(failure, client.ErrAuthFailed):
			return statusAuthFailed, authFailedText
		case state == client.StateNetworkFailed:
			text := "无法连接服务器，正在重试"
			if failure != nil {
				text += ": " + common.RedactSecrets(failure.Error(), r.vkey)
			}
			r.mu.Lock()
			r.lastFailure = text
			r.mu.Unlock()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lastFailure != "" {
		return statusNetworkFailed, r.lastFailure
	}
	return statusConnecting, ""
}
