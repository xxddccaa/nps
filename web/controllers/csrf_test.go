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

func TestCrossSiteAjaxOriginIsRejected(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		headers map[string]string
	}{
		{"origin", map[string]string{"Origin": "https://attacker.example", "Referer": testServer.URL + "/"}},
		{"null-origin", map[string]string{"Origin": "null", "Referer": testServer.URL + "/"}},
		{"referer", map[string]string{"Referer": "https://attacker.example/form"}},
		{"missing", map[string]string{}},
		{"malformed", map[string]string{"Origin": "://"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			client := newClient(t, "csrf-origin-"+testCase.name, "", "")
			testCase.headers["X-Requested-With"] = "XMLHttpRequest"
			result := do(t, loginAdmin(t), http.MethodPost, "/client/del", url.Values{"id": {strconv.Itoa(client.Id)}}, testCase.headers)
			if result.Code != http.StatusForbidden {
				t.Fatalf("cross-site AJAX accepted: %d %s", result.Code, result.Body)
			}
			if _, err := file.GetDb().GetClient(client.Id); err != nil {
				t.Fatal("cross-site AJAX deleted the client")
			}
		})
	}
}

func TestSameSiteRefererAllowsAjaxWithoutOrigin(t *testing.T) {
	client := newClient(t, "csrf-referer", "", "")
	result := do(t, loginAdmin(t), http.MethodPost, "/client/del", url.Values{"id": {strconv.Itoa(client.Id)}}, map[string]string{
		"X-Requested-With": "XMLHttpRequest", "Referer": testServer.URL + "/client/list",
	})
	if result.Status(t) != 1 {
		t.Fatalf("same-site Referer rejected: %d %s", result.Code, result.Body)
	}
}

func TestMutationsRequirePost(t *testing.T) {
	for _, path := range []string{"/client/del", "/client/changestatus", "/index/start", "/index/stop", "/index/copy", "/index/del", "/index/hoststart", "/index/hoststop", "/index/delhost", "/client/add", "/client/edit", "/index/add", "/index/edit", "/index/addhost", "/index/edithost"} {
		for _, method := range []string{http.MethodHead, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
			t.Run(path+"/"+method, func(t *testing.T) {
				result := do(t, loginAdmin(t), method, path, url.Values{}, map[string]string{"X-Requested-With": "XMLHttpRequest", "Origin": testServer.URL})
				if result.Code != http.StatusMethodNotAllowed {
					t.Fatalf("non-POST mutation accepted: %d %s", result.Code, result.Body)
				}
			})
		}
	}
}
