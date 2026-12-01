package controllers_test

import (
	"net"
	"net/url"
	"strconv"
	"testing"

	"ehang.io/nps/lib/file"
	"ehang.io/nps/server"
)

func newPausedTunnel(t *testing.T) *file.Tunnel {
	t.Helper()
	client := newClient(t, "edit-state-vkey", "", "")
	tunnel := &file.Tunnel{Mode: "tcp", Port: freePort(t), ServerIp: "127.0.0.1", Status: false, Client: client,
		Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:22"}}
	if err := file.GetDb().NewTask(tunnel); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.DelTask(tunnel.Id) })
	return tunnel
}

func tunnelEditForm(tunnel *file.Tunnel) url.Values {
	return url.Values{"id": {strconv.Itoa(tunnel.Id)}, "type": {tunnel.Mode}, "port": {strconv.Itoa(tunnel.Port)},
		"server_ip": {tunnel.ServerIp}, "target": {tunnel.Target.TargetStr}, "client_id": {strconv.Itoa(tunnel.Client.Id)}, "remark": {"edited"}}
}

func TestEditingPausedTunnelDoesNotStartIt(t *testing.T) {
	tunnel := newPausedTunnel(t)
	result := ajax(t, loginAdmin(t), "/index/edit", tunnelEditForm(tunnel))
	if result.Status(t) != 1 {
		t.Fatalf("paused edit failed: %s", result.Body)
	}
	if tunnel.Status {
		t.Fatal("editing a paused tunnel started it")
	}
	if _, running := server.RunList.Load(tunnel.Id); running {
		t.Fatal("paused tunnel was added to the running services")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(tunnel.Port)))
	if err != nil {
		t.Fatalf("paused tunnel is listening: %v", err)
	}
	listener.Close()
}

func TestFailedPortValidationDoesNotChangeTunnel(t *testing.T) {
	tunnel := newPausedTunnel(t)
	originalPort := tunnel.Port
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	form := tunnelEditForm(tunnel)
	form.Set("port", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
	result := ajax(t, loginAdmin(t), "/index/edit", form)
	if result.Status(t) != 0 {
		t.Fatalf("occupied port accepted: %s", result.Body)
	}
	if tunnel.Port != originalPort || tunnel.Remark != "" || tunnel.Status {
		t.Fatalf("rejected edit changed the tunnel: port=%d remark=%q status=%v", tunnel.Port, tunnel.Remark, tunnel.Status)
	}
}
