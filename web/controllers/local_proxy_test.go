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
	on := true
	withGlobal(t, func(global *file.Glob) { global.AllowLocalProxy, global.AllowUserLogin = &on, &on })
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

func TestLocalProxyEditPermissions(t *testing.T) {
	for _, resource := range []string{"tunnel", "host"} {
		t.Run(resource, func(t *testing.T) {
			enabled := true
			allowLogin := true
			withGlobal(t, func(global *file.Glob) { global.AllowLocalProxy, global.AllowUserLogin = &enabled, &allowLogin })
			client := newClient(t, "local-edit", "local-editor", "password")
			admin := loginAdmin(t)
			owner := login(t, client.WebUserName, client.WebPassword)
			target := &file.Target{TargetStr: "example.test:80", LocalProxy: true}
			form := url.Values{"client_id": {strconv.Itoa(client.Id)}, "remark": {"before"}, "target": {target.TargetStr}}
			path := "/index/edit"
			var current func() (*file.Target, string)
			if resource == "tunnel" {
				tunnel := &file.Tunnel{Mode: "secret", Client: client, Password: "key", Remark: "before", Target: target, Flow: &file.Flow{}}
				if err := file.GetDb().NewTask(tunnel); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = server.DelTask(tunnel.Id) })
				form.Set("id", strconv.Itoa(tunnel.Id))
				form.Set("type", tunnel.Mode)
				form.Set("password", tunnel.Password)
				current = func() (*file.Target, string) { return tunnel.Target, tunnel.Remark }
			} else {
				host := &file.Host{Host: "local-edit.test", Scheme: "http", Client: client, Remark: "before", Target: target, Flow: &file.Flow{}}
				if err := file.GetDb().NewHost(host); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = file.GetDb().DelHost(host.Id) })
				path = "/index/edithost"
				form.Set("id", strconv.Itoa(host.Id))
				form.Set("host", host.Host)
				form.Set("scheme", host.Scheme)
				current = func() (*file.Target, string) { return host.Target, host.Remark }
			}
			form.Set("remark", "after")
			form.Set("target", "other.test:80")
			form.Set("local_proxy", "0")
			if result := ajax(t, owner, path, form); result.Status(t) != 0 {
				t.Error("client target change accepted")
			}
			if actual, remark := current(); actual.TargetStr != target.TargetStr || !actual.LocalProxy || remark != "before" {
				t.Error("rejected edit mutated record")
			}
			form.Set("target", target.TargetStr)
			if resource == "tunnel" {
				form.Set("type", "httpProxy")
				if result := ajax(t, owner, path, form); result.Status(t) != 0 {
					t.Error("client mode change accepted")
				}
				form.Set("type", "secret")
			}
			enabled = false
			form.Del("local_proxy")
			if result := ajax(t, admin, path, form); result.Status(t) != 1 {
				t.Fatal(result.Body)
			}
			if actual, remark := current(); !actual.LocalProxy || remark != "after" {
				t.Error("remark edit lost local proxy setting")
			}
			enabled = true
			form.Set("local_proxy", "0")
			if result := ajax(t, admin, path, form); result.Status(t) != 1 {
				t.Fatal(result.Body)
			}
			if actual, _ := current(); actual.LocalProxy {
				t.Error("explicit admin change was ignored")
			}
		})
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
