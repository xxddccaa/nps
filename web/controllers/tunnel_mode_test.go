package controllers_test

import (
	"net"
	"net/url"
	"strconv"
	"testing"

	"ehang.io/nps/lib/file"
	"ehang.io/nps/server"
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

func tunnelsWithMode(mode string) int {
	n := 0
	file.GetDb().JsonDb.Tasks.Range(func(_, v interface{}) bool {
		if v.(*file.Tunnel).Mode == mode {
			n++
		}
		return true
	})
	return n
}

// A stored httpHostServer/webServer task makes nps os.Exit on every start.
func TestAddTunnelRejectsInternalModes(t *testing.T) {
	cl := newClient(t, "mode-vkey-1", "mode-user", "mode-pass")
	for _, who := range []string{"admin", "client"} {
		c := loginAdmin(t)
		if who == "client" {
			c = login(t, "mode-user", "mode-pass")
		}
		for _, mode := range []string{"httpHostServer", "webServer"} {
			r := ajax(t, c, "/index/add", url.Values{
				"type": {mode}, "port": {strconv.Itoa(freePort(t))}, "target": {"127.0.0.1:22"},
				"client_id": {strconv.Itoa(cl.Id)}, "remark": {"x"},
			})
			if r.Status(t) != 0 || tunnelsWithMode(mode) != 0 {
				t.Fatalf("%s added a %s tunnel: %s", who, mode, r.Body)
			}
		}
	}
}

func TestEditTunnelRejectsInternalModes(t *testing.T) {
	cl := newClient(t, "mode-vkey-2", "", "")
	port := freePort(t)
	tl := &file.Tunnel{Mode: "tcp", Port: port, Status: false, Client: cl, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:22"}}
	if err := file.GetDb().NewTask(tl); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.DelTask(tl.Id) })
	r := ajax(t, loginAdmin(t), "/index/edit", url.Values{
		"id": {strconv.Itoa(tl.Id)}, "type": {"httpHostServer"}, "port": {strconv.Itoa(port)},
		"target": {"127.0.0.1:22"}, "client_id": {strconv.Itoa(cl.Id)}, "remark": {"x"},
	})
	if r.Status(t) != 0 || tl.Mode != "tcp" {
		t.Fatalf("edit switched tunnel to %q: %s", tl.Mode, r.Body)
	}
}
