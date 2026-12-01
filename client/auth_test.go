package client

import (
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/version"
)

func rejectAuthentication(testingContext *testing.T, connection net.Conn) {
	testingContext.Helper()
	connection.SetDeadline(time.Now().Add(time.Second))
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
	wire.Write([]byte(common.VERIFY_EER))
}

func TestAuthenticationErrorDoesNotExposeKeyAndClosesConnection(testingContext *testing.T) {
	previousDefault := GetTlsEnable()
	SetTlsEnable(false)
	defer SetTlsEnable(previousDefault)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	defer listener.Close()
	closed := make(chan bool, 1)
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer connection.Close()
		rejectAuthentication(testingContext, connection)
		connection.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		_, readErr := connection.Read(make([]byte, 1))
		closed <- readErr == io.EOF
	}()
	secret := "private-vkey-test"
	_, err = NewConn("tcp", secret, listener.Addr().String(), common.WORK_MAIN, "")
	if !errors.Is(err, ErrAuthFailed) || strings.Contains(err.Error(), secret) {
		testingContext.Errorf("authentication error must be recognizable and redacted: %v", err)
	}
	if !<-closed {
		testingContext.Error("failed authentication left the socket open")
	}
}

func TestAuthenticationRetryCanBeDisabledWithoutChangingDefault(testingContext *testing.T) {
	for _, stopOnFailure := range []bool{true, false} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			testingContext.Fatal(err)
		}
		go func() {
			connection, acceptErr := listener.Accept()
			if acceptErr == nil {
				defer connection.Close()
				rejectAuthentication(testingContext, connection)
			}
		}()
		instance := NewRPClient(listener.Addr().String(), "bad-key", "tcp", "", nil, 0)
		instance.SetTlsEnable(false)
		if stopOnFailure {
			instance.SetStopOnAuthFailure(true)
		}
		done := make(chan struct{})
		go func() { instance.Start(); close(done) }()
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			state, _ := instance.ConnectionStatus()
			if state == StateAuthFailed {
				break
			}
			time.Sleep(time.Millisecond)
		}
		state, failure := instance.ConnectionStatus()
		if state != StateAuthFailed || !errors.Is(failure, ErrAuthFailed) || instance.IsConnected() {
			testingContext.Errorf("invalid authentication state: %s, %v", state, failure)
		}
		select {
		case <-done:
			if !stopOnFailure {
				testingContext.Error("CLI default stopped retrying authentication")
			}
		case <-time.After(100 * time.Millisecond):
			if stopOnFailure {
				testingContext.Error("opt-in did not stop authentication retries")
			}
		}
		instance.Close()
		listener.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			testingContext.Fatal("client did not stop")
		}
	}
}

func TestStoppingClientCancelsPendingHandshake(testingContext *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() { connection, _ := listener.Accept(); accepted <- connection }()
	instance := NewRPClient(listener.Addr().String(), "key", "tcp", "", nil, 0)
	instance.SetTlsEnable(false)
	done := make(chan struct{})
	go func() { instance.Start(); close(done) }()
	connection := <-accepted
	defer connection.Close()
	instance.Close()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		testingContext.Fatal("stop did not cancel handshake")
	}
}

func TestClosedClientDoesNotReportConnected(testingContext *testing.T) {
	instance := NewRPClient("", "", "tcp", "", nil, 0)
	server, local := net.Pipe()
	defer server.Close()
	instance.signal = conn.NewConn(local)
	instance.Close()
	if instance.IsConnected() {
		testingContext.Fatal("closed signal still reports connected")
	}
}
