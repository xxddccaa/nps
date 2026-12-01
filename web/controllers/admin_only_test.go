package controllers_test

import (
	"net/url"
	"strings"
	"testing"

	"ehang.io/nps/lib/file"
)

// /global had no admin check: a client user could set the server address
// used in every start command the admin copies (leaking vkeys and pointing
// npc at a rogue server) or blacklist everyone's visitors.
func TestClientUserCannotUseGlobalSettings(t *testing.T) {
	newClient(t, "global-vkey", "global-user", "global-pass")
	serverUrl := func() string {
		if g := file.GetDb().JsonDb.Global; g != nil {
			return g.ServerUrl
		}
		return ""
	}
	before := serverUrl()
	c := login(t, "global-user", "global-pass")
	if r := get(t, c, "/global/index"); r.Code != 403 {
		t.Fatalf("client user opened global settings: %d", r.Code)
	}
	r := ajax(t, c, "/global/save", url.Values{"serverUrl": {"evil.example"}, "globalBlackIpList": {"0.0.0.0"}})
	if r.Code != 403 {
		t.Fatalf("client user saved global settings: %d %s", r.Code, r.Body)
	}
	if after := serverUrl(); after != before {
		t.Fatalf("server url changed to %q", after)
	}
	if r := get(t, loginAdmin(t), "/global/index"); r.Code != 200 {
		t.Fatalf("admin global settings: %d", r.Code)
	}
}

// The dashboard shows server-wide data (all counts, p2p address, load).
func TestClientUserDashboardRedirectsToOwnClients(t *testing.T) {
	newClient(t, "dash-vkey", "dash-user", "dash-pass")
	c := login(t, "dash-user", "dash-pass")
	for _, p := range []string{"/", "/index/index"} {
		r := get(t, c, p)
		if r.Code != 302 || !strings.HasSuffix(r.Location, "/client/list") {
			t.Fatalf("client user %s: %d -> %q", p, r.Code, r.Location)
		}
	}
	if r := get(t, loginAdmin(t), "/index/index"); r.Code != 200 {
		t.Fatalf("admin dashboard: %d", r.Code)
	}
}
