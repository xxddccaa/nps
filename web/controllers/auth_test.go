package controllers_test

import (
	"net/url"
	"strings"
	"testing"
)

func TestUnauthenticatedPageRedirectsToLogin(t *testing.T) {
	r := get(t, newBrowser(t), "/client/list")
	if r.Code != 302 || !strings.HasSuffix(r.Location, "/login/index") {
		t.Fatalf("got %d Location=%q, want 302 to /login/index", r.Code, r.Location)
	}
}

func TestAdminLogin(t *testing.T) {
	c := newBrowser(t)
	if r := ajax(t, c, "/login/verify", url.Values{"username": {adminUser}, "password": {"wrong"}}); r.Status(t) != 0 {
		t.Fatalf("wrong password accepted: %s", r.Body)
	}
	if r := get(t, c, "/index/index"); r.Code != 302 {
		t.Fatalf("failed login opened a session: %d", r.Code)
	}
	c = loginAdmin(t)
	if r := get(t, c, "/index/index"); r.Code != 200 {
		t.Fatalf("dashboard after login: %d", r.Code)
	}
}

func TestAdminListsClients(t *testing.T) {
	cl := newClient(t, "list-vkey-1", "", "")
	r := ajax(t, loginAdmin(t), "/client/list", url.Values{"offset": {"0"}, "limit": {"100"}})
	rows, ok := r.JSON(t)["rows"].([]interface{})
	if !ok {
		t.Fatalf("no rows in %s", r.Body)
	}
	for _, row := range rows {
		if m, _ := row.(map[string]interface{}); m != nil && int(m["Id"].(float64)) == cl.Id {
			return
		}
	}
	t.Fatalf("client %d missing from admin list", cl.Id)
}

func TestClientUserSeesOnlyOwnClient(t *testing.T) {
	own := newClient(t, "own-vkey", "own-user", "own-pass")
	other := newClient(t, "other-vkey", "", "")
	r := ajax(t, login(t, "own-user", "own-pass"), "/client/list", url.Values{"offset": {"0"}, "limit": {"100"}})
	rows, _ := r.JSON(t)["rows"].([]interface{})
	seen := map[int]bool{}
	for _, row := range rows {
		if m, _ := row.(map[string]interface{}); m != nil {
			seen[int(m["Id"].(float64))] = true
		}
	}
	if !seen[own.Id] || seen[other.Id] {
		t.Fatalf("client user list = %v, want only %d", seen, own.Id)
	}
}
