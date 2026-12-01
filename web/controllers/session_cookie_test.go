package controllers_test

import (
	"net/http"
	"net/url"
	"testing"
)

func TestSessionCookiesUseSameSite(t *testing.T) {
	browser := newBrowser(t)
	responses := []response{
		get(t, browser, "/login/index"),
		ajax(t, browser, "/login/verify", url.Values{"username": {adminUser}, "password": {adminPass}}),
		get(t, browser, "/login/out"),
	}
	for index, result := range responses {
		found := false
		for _, cookie := range (&http.Response{Header: result.Header}).Cookies() {
			if cookie.Name != "beegosessionID" {
				continue
			}
			found = true
			if cookie.SameSite != http.SameSiteLaxMode || !cookie.HttpOnly {
				t.Errorf("response %d has an unprotected session cookie: %s", index, cookie.String())
			}
		}
		if !found {
			t.Errorf("response %d did not set a session cookie", index)
		}
	}
}
