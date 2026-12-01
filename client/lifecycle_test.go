package client

import (
	"io"
	"net"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/config"
)

type retryObserver struct{ failed chan struct{} }

func (observer *retryObserver) Info(format string, values ...interface{})  {}
func (observer *retryObserver) Warn(format string, values ...interface{})  {}
func (observer *retryObserver) Trace(format string, values ...interface{}) {}
func (observer *retryObserver) Error(format string, values ...interface{}) {
	select {
	case observer.failed <- struct{}{}:
	default:
	}
}

func TestClosingOneClientDoesNotStopAnother(testingContext *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	observer := &retryObserver{failed: make(chan struct{}, 2)}
	active := NewRPClient(address, "key", "tcp", "", nil, 0)
	active.SetLogger(observer)
	done := make(chan struct{})
	go func() { active.Start(); close(done) }()
	select {
	case <-observer.failed:
	case <-time.After(time.Second):
		testingContext.Fatal("no first attempt")
	}
	NewRPClient("", "", "tcp", "", nil, 0).Close()
	select {
	case <-observer.failed:
	case <-time.After(6 * time.Second):
		testingContext.Error("closing another client disabled reconnection")
	}
	active.Close()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		testingContext.Fatal("client did not stop")
	}
}

func TestClientTLSConfigurationIsIndependent(testingContext *testing.T) {
	previousDefault := GetTlsEnable()
	defer SetTlsEnable(previousDefault)
	for _, tlsEnabled := range []bool{true, false} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			testingContext.Fatal(err)
		}
		preface := make(chan byte, 1)
		go func() {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			defer connection.Close()
			connection.SetDeadline(time.Now().Add(time.Second))
			buffer := make([]byte, 1)
			if _, readErr := io.ReadFull(connection, buffer); readErr == nil {
				preface <- buffer[0]
			}
		}()
		SetTlsEnable(tlsEnabled)
		instance := NewRPClient(listener.Addr().String(), "key", "tcp", "", &config.Config{CommonConfig: &config.CommonConfig{TlsEnable: tlsEnabled}}, 0)
		SetTlsEnable(!tlsEnabled)
		done := make(chan struct{})
		go func() { instance.Start(); close(done) }()
		select {
		case firstByte := <-preface:
			expected := byte(common.CONN_TEST[0])
			if tlsEnabled {
				expected = 0x16
			}
			if firstByte != expected {
				testingContext.Errorf("instance TLS=%t sent preface %x, expected %x", tlsEnabled, firstByte, expected)
			}
		case <-time.After(2 * time.Second):
			testingContext.Error("client did not dial")
		}
		instance.Close()
		listener.Close()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			testingContext.Fatal("closed client did not stop")
		}
	}
}

func TestClientCloseInterruptsRetry(testingContext *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	instance := NewRPClient(address, "key", "tcp", "", nil, 0)
	done := make(chan struct{})
	go func() { instance.Start(); close(done) }()
	time.Sleep(100 * time.Millisecond)
	instance.Close()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		testingContext.Error("stopping a client did not cancel the reconnect delay")
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			testingContext.Fatal("client did not stop")
		}
	}
}
