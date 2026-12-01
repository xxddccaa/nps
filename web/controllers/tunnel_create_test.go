package controllers

import (
	"net"
	"testing"

	"ehang.io/nps/lib/file"
	"ehang.io/nps/server"
)

func TestAddTunnelRollsBackFailedStart(t *testing.T) {
	client := file.NewClient("create-rollback-vkey", false, false)
	if err := file.GetDb().NewClient(client); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.GetDb().DelClient(client.Id) })
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	tunnel := &file.Tunnel{Mode: "tcp", Port: listener.Addr().(*net.TCPAddr).Port, Client: client,
		Status: true, Target: &file.Target{TargetStr: "127.0.0.1:22"}, Flow: &file.Flow{}}
	t.Cleanup(func() { _ = server.DelTask(tunnel.Id) })
	if err := addTunnel(tunnel); err == nil {
		t.Fatal("occupied port unexpectedly started")
	}
	if _, err := file.GetDb().GetTask(tunnel.Id); err == nil {
		t.Fatal("failed start left an orphan tunnel in the database")
	}
	if _, running := server.RunList.Load(tunnel.Id); running {
		t.Fatal("failed start left a running service")
	}
}
