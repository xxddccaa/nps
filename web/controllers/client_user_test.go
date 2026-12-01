package controllers_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"ehang.io/nps/lib/file"
)

// Flow counters, expiry and the config-connection switch were editable by the
// client user, who could reset usage to dodge FlowLimit, remove expiry or
// grant itself config-file access.
func TestClientUserCannotEditAdminOnlyFields(t *testing.T) {
	cl := newClient(t, "self-edit-vkey", "self-edit", "self-pass")
	cl.Flow.InletFlow, cl.Flow.ExportFlow = 100, 200
	cl.ExpireTime = "2030-01-01 00:00:00"
	r := ajax(t, login(t, "self-edit", "self-pass"), "/client/edit", url.Values{
		"id": {strconv.Itoa(cl.Id)}, "remark": {"mine"}, "web_username": {"self-edit"}, "web_password": {"self-pass"},
		"flow_inlet": {"0"}, "flow_export": {"0"}, "expire_time": {""}, "config_conn_allow": {"1"},
	})
	if r.Status(t) != 1 {
		t.Fatalf("edit: %s", r.Body)
	}
	if cl.Flow.InletFlow != 100 || cl.Flow.ExportFlow != 200 || cl.ExpireTime != "2030-01-01 00:00:00" || cl.ConfigConnAllow {
		t.Fatalf("admin-only fields changed: flow=%d/%d expire=%q config=%v",
			cl.Flow.InletFlow, cl.Flow.ExportFlow, cl.ExpireTime, cl.ConfigConnAllow)
	}
	if cl.Remark != "mine" {
		t.Fatalf("own remark not saved: %q", cl.Remark)
	}
}

func TestClientUserCannotDeleteOrToggleItself(t *testing.T) {
	cl := newClient(t, "self-del-vkey", "self-del", "self-pass")
	c := login(t, "self-del", "self-pass")
	ajax(t, c, "/client/changestatus", url.Values{"id": {strconv.Itoa(cl.Id)}, "status": {"false"}})
	if !cl.Status {
		t.Fatal("client user changed its own status")
	}
	ajax(t, c, "/client/del", url.Values{"id": {strconv.Itoa(cl.Id)}})
	if _, err := file.GetDb().GetClient(cl.Id); err != nil {
		t.Fatal("client user deleted its own client")
	}
}

// A disabled or expired client kept a working web session.
func TestDisabledClientSessionIsRejected(t *testing.T) {
	cl := newClient(t, "self-off-vkey", "self-off", "self-pass")
	c := login(t, "self-off", "self-pass")
	if r := get(t, c, "/client/list"); r.Code != 200 {
		t.Fatalf("enabled client list: %d", r.Code)
	}
	cl.Status = false
	r := get(t, c, "/client/list")
	if r.Code != 302 || !strings.HasSuffix(r.Location, "/login/index") {
		t.Fatalf("disabled client still served: %d %q", r.Code, r.Location)
	}
}
