package controllers_test

import (
	"net/url"
	"strconv"
	"testing"

	"ehang.io/nps/lib/file"
	"ehang.io/nps/server"
)

func tunnelsOnPort(port int) int {
	n := 0
	file.GetDb().JsonDb.Tasks.Range(func(_, v interface{}) bool {
		if v.(*file.Tunnel).Port == port {
			n++
		}
		return true
	})
	return n
}

// 203.0.113.1 (TEST-NET-3) passes the wildcard port pre-check but can never be
// bound, so only the real listener start can reject it.
func TestAddTunnelReportsBindFailure(t *testing.T) {
	cl := newClient(t, "bind-fail-vkey", "", "")
	for _, mode := range []string{"tcp", "udp", "socks5"} {
		port := freePort(t)
		t.Cleanup(func() {
			file.GetDb().JsonDb.Tasks.Range(func(_, v interface{}) bool {
				if tl := v.(*file.Tunnel); tl.Port == port {
					_ = server.DelTask(tl.Id)
				}
				return true
			})
		})
		r := ajax(t, loginAdmin(t), "/index/add", url.Values{
			"type": {mode}, "port": {strconv.Itoa(port)}, "server_ip": {"203.0.113.1"}, "target": {"127.0.0.1:22"},
			"client_id": {strconv.Itoa(cl.Id)}, "remark": {"bind-fail"},
		})
		if r.Status(t) != 0 {
			t.Fatalf("%s: unbindable tunnel reported as added: %s", mode, r.Body)
		}
		if n := tunnelsOnPort(port); n != 0 {
			t.Fatalf("%s: failed add left %d tunnel(s) in the database", mode, n)
		}
	}
}
