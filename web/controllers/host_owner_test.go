package controllers_test

import (
	"net/url"
	"strconv"
	"testing"

	"ehang.io/nps/lib/file"
)

func hostByName(name string) *file.Host {
	var found *file.Host
	file.GetDb().JsonDb.Hosts.Range(func(_, v interface{}) bool {
		if h := v.(*file.Host); h.Host == name {
			found = h
			return false
		}
		return true
	})
	return found
}

// A client user could register another tenant's domain (different path) or
// a wildcard covering it and capture its traffic.
func TestClientUserCannotTakeOverAnotherClientsHost(t *testing.T) {
	victim := newClient(t, "host-owner-v", "", "")
	attacker := newClient(t, "host-owner-a", "host-attacker", "host-pass")
	vh := &file.Host{Host: "shop.owner.test", Location: "/", Scheme: "all", Client: victim, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:80"}}
	if err := file.GetDb().NewHost(vh); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.GetDb().DelHost(vh.Id) })

	c := login(t, "host-attacker", "host-pass")
	for _, name := range []string{"shop.owner.test", "*.owner.test", "*"} {
		r := ajax(t, c, "/index/addhost", url.Values{
			"host": {name}, "location": {"/login"}, "scheme": {"all"}, "target": {"127.0.0.1:81"},
			"client_id": {strconv.Itoa(attacker.Id)},
		})
		if r.Status(t) != 0 {
			if h := hostByName(name); h != nil {
				_ = file.GetDb().DelHost(h.Id)
			}
			t.Fatalf("client user registered %q over another client's host: %s", name, r.Body)
		}
	}
}

func TestAdminMayShareAHostBetweenClients(t *testing.T) {
	a := newClient(t, "host-share-a", "", "")
	b := newClient(t, "host-share-b", "", "")
	ha := &file.Host{Host: "split.owner.test", Location: "/", Scheme: "all", Client: a, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:80"}}
	if err := file.GetDb().NewHost(ha); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.GetDb().DelHost(ha.Id) })
	r := ajax(t, loginAdmin(t), "/index/addhost", url.Values{
		"host": {"split.owner.test"}, "location": {"/api"}, "scheme": {"all"}, "target": {"127.0.0.1:81"},
		"client_id": {strconv.Itoa(b.Id)},
	})
	if r.Status(t) != 1 {
		t.Fatalf("admin path-based split rejected: %s", r.Body)
	}
	file.GetDb().JsonDb.Hosts.Range(func(_, v interface{}) bool {
		if h := v.(*file.Host); h.Host == "split.owner.test" && h.Location == "/api" {
			t.Cleanup(func() { _ = file.GetDb().DelHost(h.Id) })
		}
		return true
	})
}

// A certificate given as a path is read from the server's disk; only the
// admin may point at server files.
func TestClientUserCannotUseServerCertificatePaths(t *testing.T) {
	cl := newClient(t, "host-cert-1", "host-cert-user", "host-cert-pass")
	c := login(t, "host-cert-user", "host-cert-pass")
	r := ajax(t, c, "/index/addhost", url.Values{
		"host": {"certpath.owner.test"}, "location": {"/"}, "scheme": {"https"}, "target": {"127.0.0.1:81"},
		"client_id": {strconv.Itoa(cl.Id)}, "cert_file_path": {"/etc/passwd"}, "key_file_path": {"/etc/passwd"},
	})
	if h := hostByName("certpath.owner.test"); h != nil {
		_ = file.GetDb().DelHost(h.Id)
		t.Fatalf("client user stored certificate paths: %s", r.Body)
	}
	if r.Status(t) != 0 {
		t.Fatalf("unexpected success: %s", r.Body)
	}
}
