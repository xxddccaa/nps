package controllers_test

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/file"
)

// Every state-changing endpoint accepted GET and plain cross-site form posts,
// so a page the admin visited could delete clients or tunnels.
func TestMutatingEndpointsRejectGet(t *testing.T) {
	cl := newClient(t, "csrf-get-vkey", "", "")
	c := loginAdmin(t)
	r := get(t, c, "/client/del?id="+strconv.Itoa(cl.Id))
	if r.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /client/del: %d", r.Code)
	}
	if _, err := file.GetDb().GetClient(cl.Id); err != nil {
		t.Fatal("GET deleted the client")
	}
}

func TestCrossSiteFormPostIsRejected(t *testing.T) {
	cl := newClient(t, "csrf-form-vkey", "", "")
	c := loginAdmin(t)
	// What a cross-site <form method=post> sends: cookies, no custom header.
	r := do(t, c, http.MethodPost, "/client/del", url.Values{"id": {strconv.Itoa(cl.Id)}}, nil)
	if r.Code != http.StatusForbidden {
		t.Fatalf("form post without X-Requested-With: %d %s", r.Code, r.Body)
	}
	if _, err := file.GetDb().GetClient(cl.Id); err != nil {
		t.Fatal("cross-site form post deleted the client")
	}
	if r := ajax(t, c, "/client/del", url.Values{"id": {strconv.Itoa(cl.Id)}}); r.Status(t) != 1 {
		t.Fatalf("same-site AJAX delete failed: %s", r.Body)
	}
}

// API calls signed with auth_key carry no cookie and need no extra header.
func TestSignedApiCallsStillWork(t *testing.T) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	form := url.Values{"auth_key": {crypt.Md5("test-auth-key" + ts)}, "timestamp": {ts}, "offset": {"0"}, "limit": {"10"}}
	r := do(t, newBrowser(t), http.MethodPost, "/client/list", form, nil)
	if r.Code != 200 {
		t.Fatalf("signed API call: %d %s", r.Code, r.Body)
	}
	if _, ok := r.JSON(t)["rows"]; !ok {
		t.Fatalf("signed API call returned %s", r.Body)
	}
}
