package controllers_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"ehang.io/nps/lib/file"
)

func TestUnauthenticatedAjaxReturnsUnauthorizedJSON(t *testing.T) {
	for _, base := range []string{"", "/nps", "/nps/", "nps"} {
		t.Run(base, func(t *testing.T) {
			setWebCredential(t, "web_base_url", base)
			result := ajax(t, newBrowser(t), "/client/list", url.Values{"offset": {"0"}, "limit": {"20"}})
			if result.Code != http.StatusUnauthorized || result.Status(t) != 0 {
				t.Fatalf("expired AJAX returned %d %s", result.Code, result.Body)
			}
			expected := "/login/index"
			if normalized := strings.Trim(base, "/"); normalized != "" {
				expected = "/" + normalized + expected
			}
			if result.JSON(t)["login_url"] != expected || !strings.HasPrefix(result.Header.Get("Content-Type"), "application/json") {
				t.Fatalf("invalid login response: %s headers=%v", result.Body, result.Header)
			}
		})
	}
}

func TestUnauthenticatedMutationDoesNotRun(t *testing.T) {
	for _, ajaxRequest := range []bool{false, true} {
		t.Run(strconv.FormatBool(ajaxRequest), func(t *testing.T) {
			client := newClient(t, "expired-delete-"+strconv.FormatBool(ajaxRequest), "", "")
			var headers map[string]string
			if ajaxRequest {
				headers = map[string]string{"X-Requested-With": "XMLHttpRequest", "Origin": testServer.URL}
			}
			result := do(t, newBrowser(t), http.MethodPost, "/client/del", url.Values{"id": {strconv.Itoa(client.Id)}}, headers)
			if _, err := file.GetDb().GetClient(client.Id); err != nil {
				t.Fatal("unauthenticated request deleted a client after redirecting to login")
			}
			if !ajaxRequest && result.Code != http.StatusFound {
				t.Fatalf("normal expired request returned %d", result.Code)
			}
			if ajaxRequest && result.Code != http.StatusUnauthorized {
				t.Fatalf("expired AJAX mutation returned %d", result.Code)
			}
		})
	}
}

func TestDisabledClientAjaxReturnsUnauthorized(t *testing.T) {
	client := newClient(t, "expired-disabled", "expired-disabled", "client-pass")
	browser := login(t, client.WebUserName, client.WebPassword)
	client.Status = false
	result := ajax(t, browser, "/client/list", url.Values{})
	if result.Code != http.StatusUnauthorized || result.Status(t) != 0 || result.JSON(t)["login_url"] != "/login/index" {
		t.Fatalf("disabled client AJAX: %d %s", result.Code, result.Body)
	}
	if cookie := sessionCookie(browser); cookie != "" {
		t.Fatalf("disabled client's session was not destroyed: %q", cookie)
	}
}
