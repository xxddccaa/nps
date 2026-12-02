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

func persistedServerIp(t *testing.T, id int) string {
	t.Helper()
	stored, err := file.GetDb().GetTask(id)
	if err != nil {
		t.Fatal(err)
	}
	return stored.ServerIp
}

func TestEditWithoutServerIpFieldKeepsListenAddress(t *testing.T) {
	off := false
	withGlobal(t, func(g *file.Glob) { g.AllowMultiIp = &off })
	tunnel := newPausedTunnel(t)
	form := tunnelEditForm(tunnel)
	form.Del("server_ip")
	result := ajax(t, loginAdmin(t), "/index/edit", form)
	if result.Status(t) != 1 {
		t.Fatalf("edit failed: %s", result.Body)
	}
	if got := persistedServerIp(t, tunnel.Id); got != "127.0.0.1" {
		t.Fatalf("remark-only edit changed the listen address to %q", got)
	}
	if tunnel.Remark != "edited" {
		t.Fatalf("remark was not saved: %q", tunnel.Remark)
	}
}

func TestEditIgnoresServerIpWhenMultiIpDisabled(t *testing.T) {
	off := false
	withGlobal(t, func(g *file.Glob) { g.AllowMultiIp = &off })
	tunnel := newPausedTunnel(t)
	form := tunnelEditForm(tunnel)
	form.Set("server_ip", "0.0.0.0")
	result := ajax(t, loginAdmin(t), "/index/edit", form)
	if result.Status(t) != 1 {
		t.Fatalf("edit failed: %s", result.Body)
	}
	if got := persistedServerIp(t, tunnel.Id); got != "127.0.0.1" {
		t.Fatalf("server_ip was applied while multi-ip is off: %q", got)
	}
}

func TestEditWithoutServerIpFieldKeepsListenAddressWhenMultiIpEnabled(t *testing.T) {
	on := true
	withGlobal(t, func(g *file.Glob) { g.AllowMultiIp = &on })
	tunnel := newPausedTunnel(t)
	form := tunnelEditForm(tunnel)
	form.Del("server_ip")
	result := ajax(t, loginAdmin(t), "/index/edit", form)
	if result.Status(t) != 1 {
		t.Fatalf("edit failed: %s", result.Body)
	}
	if got := persistedServerIp(t, tunnel.Id); got != "127.0.0.1" {
		t.Fatalf("edit without server_ip changed the listen address to %q", got)
	}
}

func TestEditUpdatesServerIpWhenMultiIpEnabled(t *testing.T) {
	on := true
	withGlobal(t, func(g *file.Glob) { g.AllowMultiIp = &on })
	tunnel := newPausedTunnel(t)
	form := tunnelEditForm(tunnel)
	form.Set("server_ip", "127.0.0.2")
	browser := loginAdmin(t)
	result := ajax(t, browser, "/index/edit", form)
	if result.Status(t) != 1 {
		t.Fatalf("edit failed: %s", result.Body)
	}
	if got := persistedServerIp(t, tunnel.Id); got != "127.0.0.2" {
		t.Fatalf("explicit server_ip was not applied: %q", got)
	}
	form.Set("server_ip", "")
	result = ajax(t, browser, "/index/edit", form)
	if result.Status(t) != 1 {
		t.Fatalf("edit failed: %s", result.Body)
	}
	if got := persistedServerIp(t, tunnel.Id); got != "" {
		t.Fatalf("explicitly cleared server_ip was not applied: %q", got)
	}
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
