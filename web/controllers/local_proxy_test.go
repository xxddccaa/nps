package controllers_test

import (
	"net/url"
	"strconv"
	"testing"

	"ehang.io/nps/lib/file"
	"ehang.io/nps/server"
)

func tunnelByRemark(remark string) *file.Tunnel {
	var found *file.Tunnel
	file.GetDb().JsonDb.Tasks.Range(func(_, v interface{}) bool {
		if tl := v.(*file.Tunnel); tl.Remark == remark {
			found = tl
			return false
		}
		return true
	})
	return found
}


// Secret tunnels open no listener, so these tests only exercise the
// LocalProxy permission logic.

// Only the admin may make the server dial a tunnel's target itself.
func TestClientUserCannotSetLocalProxy(t *testing.T) {
	cl := newClient(t, "lp-vkey-1", "lp-user", "lp-pass")
	for _, tc := range []struct {
		who, remark string
		want        bool
	}{{"client", "lp-client", false}, {"admin", "lp-admin", true}} {
		c := loginAdmin(t)
		if tc.who == "client" {
			c = login(t, "lp-user", "lp-pass")
		}
		r := ajax(t, c, "/index/add", url.Values{
			"type": {"secret"}, "password": {"pw-" + tc.remark}, "target": {"127.0.0.1:22"}, "local_proxy": {"1"},
			"client_id": {strconv.Itoa(cl.Id)}, "remark": {tc.remark},
		})
		if r.Status(t) != 1 {
			t.Fatalf("%s add: %s", tc.who, r.Body)
		}
		tl := tunnelByRemark(tc.remark)
		if tl == nil {
			t.Fatalf("%s tunnel not stored", tc.who)
		}
		t.Cleanup(func() { _ = server.DelTask(tl.Id) })
		if tl.Target.LocalProxy != tc.want {
			t.Errorf("%s: LocalProxy = %v, want %v", tc.who, tl.Target.LocalProxy, tc.want)
		}
	}
}

func TestClientUserEditKeepsAdminLocalProxy(t *testing.T) {
	cl := newClient(t, "lp-vkey-2", "lp-user2", "lp-pass2")
	tl := &file.Tunnel{Mode: "secret", Password: "pw-lp-keep", Remark: "lp-keep", Client: cl, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:22", LocalProxy: true}}
	if err := file.GetDb().NewTask(tl); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.DelTask(tl.Id) })
	r := ajax(t, login(t, "lp-user2", "lp-pass2"), "/index/edit", url.Values{
		"id": {strconv.Itoa(tl.Id)}, "type": {"secret"}, "password": {"pw-lp-keep"}, "target": {"127.0.0.1:22"},
		"client_id": {strconv.Itoa(cl.Id)}, "remark": {"lp-keep"},
	})
	if r.Status(t) != 1 {
		t.Fatalf("edit: %s", r.Body)
	}
	if !tl.Target.LocalProxy {
		t.Fatal("client user edit cleared the admin's LocalProxy setting")
	}
}
