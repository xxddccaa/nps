package server

import (
	"testing"

	"ehang.io/nps/lib/file"
)

// 203.0.113.0/24 is TEST-NET-3: never assigned to a local interface, so
// net.Listen fails with "cannot assign requested address" after the port
// pre-check (which binds the wildcard address) has already passed.
const unbindableIp = "203.0.113.1"

func newBindTestClient(t *testing.T, vkey string) *file.Client {
	t.Helper()
	cl := file.NewClient(vkey, false, false)
	if err := file.GetDb().NewClient(cl); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.GetDb().DelClient(cl.Id) })
	return cl
}

func newBindTestTask(t *testing.T, cl *file.Client, mode, serverIp string) *file.Tunnel {
	t.Helper()
	port := freePort(t, mode)
	tl := &file.Tunnel{Mode: mode, Port: port, ServerIp: serverIp, Status: true, Client: cl,
		Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:1"}}
	if err := file.GetDb().NewTask(tl); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = DelTask(tl.Id) })
	return tl
}

func TestAddTaskReportsBindFailure(t *testing.T) {
	cl := newBindTestClient(t, "bind-vkey-1")
	for _, mode := range []string{"tcp", "udp", "socks5", "httpProxy", "file"} {
		tl := newBindTestTask(t, cl, mode, unbindableIp)
		if err := AddTask(tl); err == nil {
			t.Fatalf("%s: AddTask reported success although the listener cannot bind", mode)
		}
		if _, running := RunList.Load(tl.Id); running {
			t.Fatalf("%s: failed bind left a RunList entry", mode)
		}
	}
}

func TestStartTaskKeepsTunnelStoppedOnBindFailure(t *testing.T) {
	cl := newBindTestClient(t, "bind-vkey-2")
	tl := newBindTestTask(t, cl, "tcp", unbindableIp)
	tl.Status = false
	if err := StartTask(tl.Id); err == nil {
		t.Fatal("StartTask reported success although the listener cannot bind")
	}
	if tl.Status {
		t.Fatal("failed start left the tunnel marked as running")
	}
	if _, running := RunList.Load(tl.Id); running {
		t.Fatal("failed start left a RunList entry")
	}
}

func TestAddTaskAcknowledgesOnlyBoundListener(t *testing.T) {
	cl := newBindTestClient(t, "bind-vkey-3")
	for _, mode := range []string{"tcp", "socks5", "udp"} {
		network := "tcp"
		if mode == "udp" {
			network = "udp"
		}
		for i := 0; i < 30; i++ {
			tl := newBindTestTask(t, cl, mode, "127.0.0.1")
			if err := AddTask(tl); err != nil {
				t.Fatalf("%s AddTask: %v", mode, err)
			}
			// Probing by bind (not by dialing) leaves no client socket behind
			// that could make a later test's port pre-check fail.
			if released(network, tl.Port) {
				t.Fatalf("%s: AddTask returned before port %d was bound", mode, tl.Port)
			}
			if _, running := RunList.Load(tl.Id); !running {
				t.Fatalf("%s: started task is missing from RunList", mode)
			}
			if err := DelTask(tl.Id); err != nil {
				t.Fatal(err)
			}
		}
	}
}
