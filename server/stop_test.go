package server

import (
	"net"
	"testing"
	"time"

	"ehang.io/nps/lib/file"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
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
			port := freePort(t)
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
