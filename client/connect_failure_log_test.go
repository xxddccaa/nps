package client

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedClientLogger struct {
	mu       sync.Mutex
	messages []string
}

func (logger *lockedClientLogger) record(format string, values ...interface{}) {
	logger.mu.Lock()
	defer logger.mu.Unlock()
	logger.messages = append(logger.messages, fmt.Sprintf(format, values...))
}

func (logger *lockedClientLogger) Info(format string, values ...interface{}) {
	logger.record(format, values...)
}
func (logger *lockedClientLogger) Error(format string, values ...interface{}) {
	logger.record(format, values...)
}
func (logger *lockedClientLogger) Warn(format string, values ...interface{}) {
	logger.record(format, values...)
}
func (logger *lockedClientLogger) Trace(format string, values ...interface{}) {
	logger.record(format, values...)
}

func (logger *lockedClientLogger) snapshot() []string {
	logger.mu.Lock()
	defer logger.mu.Unlock()
	return append([]string(nil), logger.messages...)
}

// The failure was logged with an extra argument and no verb, which printed
// "%!(EXTRA ...)" instead of the reason and hid why a client could not connect.
func TestConnectionFailureLogCarriesTheReason(testingContext *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	defer listener.Close()
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr == nil {
			defer connection.Close()
			rejectAuthentication(testingContext, connection)
		}
	}()
	logger := &lockedClientLogger{}
	instance := NewRPClient(listener.Addr().String(), "bad-key", "tcp", "", nil, 0)
	instance.SetTlsEnable(false)
	instance.SetLogger(logger)
	done := make(chan struct{})
	go func() { instance.Start(); close(done) }()
	defer func() {
		instance.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			testingContext.Error("client did not stop")
		}
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, message := range logger.snapshot() {
			if !strings.Contains(message, "reconnected in five seconds") {
				continue
			}
			if strings.Contains(message, "%!") || !strings.Contains(message, ErrAuthFailed.Error()) {
				testingContext.Fatalf("connection failure log lost its reason: %q", message)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	testingContext.Fatalf("connection failure was not logged: %q", logger.snapshot())
}
