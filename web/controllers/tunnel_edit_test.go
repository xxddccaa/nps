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
