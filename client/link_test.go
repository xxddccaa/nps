package client

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ehang.io/nps/lib/conn"
	"github.com/pires/go-proxyproto"
)

func TestServerCannotDialUnixSocket(testingContext *testing.T) {
	directory, err := os.MkdirTemp("", "npc-unix-")
	if err != nil {
		testingContext.Fatal(err)
	}
	defer os.RemoveAll(directory)
	listener, err := net.Listen("unix", filepath.Join(directory, "s:1"))
	if err != nil {
		testingContext.Skipf("Unix sockets unavailable: %v", err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() { connection, _ := listener.Accept(); accepted <- connection }()
	server, local := net.Pipe()
	defer server.Close()
	defer local.Close()
	go NewRPClient("", "", "tcp", "", nil, 0).handleChan(local)
	if _, err := conn.NewConn(server).SendInfo(conn.NewLink("unix", listener.Addr().String(), false, false, "", false, ""), ""); err != nil {
		testingContext.Fatal(err)
	}
	select {
	case connection := <-accepted:
		if connection != nil {
			connection.Close()
			testingContext.Fatal("server-controlled link dialed a Unix socket")
		}
	case <-time.After(150 * time.Millisecond):
	}
}

func TestProxyProtocolRemoteAddressValidation(testingContext *testing.T) {
	for _, remoteAddress := range []string{"[2001:db8::1]:1234", "invalid", "[::1]:70000", "example.com:1234"} {
		testingContext.Run(remoteAddress, func(testingContext *testing.T) {
			listener, err := net.Listen("tcp6", "[::1]:0")
			if err != nil {
				testingContext.Skipf("IPv6 unavailable: %v", err)
			}
			defer listener.Close()
			server, local := net.Pipe()
			defer server.Close()
			defer local.Close()
			panicResult := make(chan interface{}, 1)
			go func() {
				defer func() { panicResult <- recover() }()
				NewRPClient("", "", "tcp", "", nil, 0).handleChan(local)
			}()
			link := conn.NewLink("tcp", listener.Addr().String(), false, false, remoteAddress, false, "V2")
			if _, err := conn.NewConn(server).SendInfo(link, ""); err != nil {
				testingContext.Fatal(err)
			}
			listener.(*net.TCPListener).SetDeadline(time.Now().Add(300 * time.Millisecond))
			target, acceptErr := listener.Accept()
			valid := remoteAddress == "[2001:db8::1]:1234"
			if target != nil {
				target.SetDeadline(time.Now().Add(300 * time.Millisecond))
				header, headerErr := proxyproto.Read(bufio.NewReader(target))
				target.Close()
				if !valid || headerErr != nil || header.SourceAddr.String() != remoteAddress {
					testingContext.Errorf("unexpected PROXY header: %v, %v", header, headerErr)
				}
			} else if valid {
				testingContext.Errorf("IPv6 target not connected: %v", acceptErr)
			}
			server.Close()
			select {
			case panicValue := <-panicResult:
				if panicValue != nil {
					testingContext.Errorf("malformed address caused panic: %v", panicValue)
				}
			case <-time.After(time.Second):
				testingContext.Fatal("link handler did not close")
			}
		})
	}
}
