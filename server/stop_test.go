package server

import (
	"net"
	"testing"
	"time"

	"ehang.io/nps/lib/file"
	"ehang.io/nps/server/tool"
)

// freePort returns a port the tunnel of the given mode can really use. A port
// the kernel hands out is not enough: other processes hold ports in ways that
// one of the two binds AddTask performs cannot see. An outgoing connection's
// ephemeral port on the LAN address fails the wildcard pre-check, and on macOS
// a root-owned wildcard UDP socket (syslogd) passes the wildcard pre-check but
// fails the tunnel's bind on 127.0.0.1.
func freePort(t *testing.T, mode string) int {
	t.Helper()
	network := "tcp"
	if mode == "udp" {
		network = "udp"
	}
	for i := 0; i < 100; i++ {
		var port int
		if network == "udp" {
			l, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero})
			if err != nil {
				t.Fatal(err)
			}
			port = l.LocalAddr().(*net.UDPAddr).Port
			l.Close()
		} else {
			l, err := net.Listen("tcp", "0.0.0.0:0")
			if err != nil {
				t.Fatal(err)
			}
			port = l.Addr().(*net.TCPAddr).Port
			l.Close()
		}
		if tool.TestServerPort(port, mode) && released(network, port) {
			return port
		}
	}
	t.Fatalf("no %s port that passes both the pre-check and a bind on 127.0.0.1", network)
	return 0
}

func released(network string, port int) bool {
	addr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port}
	if network == "udp" {
		c, err := net.ListenUDP("udp", addr)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	l, err := net.Listen("tcp", addr.String())
	if err == nil {
		l.Close()
	}
	return err == nil
}

// Editing or stopping a tunnel right after it was added used to race with the
// Start goroutine: Close could see no listener yet (a nil interface panic for
// tcp/socks5) and the listener created afterwards stayed bound until restart.
func TestStopRightAfterAddReleasesPort(t *testing.T) {
	cl := file.NewClient("stop-vkey-1", false, false)
	if err := file.GetDb().NewClient(cl); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.GetDb().DelClient(cl.Id) })
	for _, mode := range []string{"tcp", "socks5", "udp"} {
		for i := 0; i < 20; i++ {
			port := freePort(t, mode)
			tl := &file.Tunnel{Mode: mode, Port: port, ServerIp: "127.0.0.1", Status: true, Client: cl,
				Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:1"}}
			if err := file.GetDb().NewTask(tl); err != nil {
				t.Fatal(err)
			}
			if err := AddTask(tl); err != nil {
				t.Fatalf("%s AddTask: %v", mode, err)
			}
			if err := DelTask(tl.Id); err != nil {
				t.Fatalf("%s DelTask: %v", mode, err)
			}
			deadline := time.Now().Add(2 * time.Second)
			for !released(mode, port) {
				if time.Now().After(deadline) {
					t.Fatalf("%s port %d still bound after stop", mode, port)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
}
