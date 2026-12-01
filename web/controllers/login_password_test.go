package controllers_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/astaxie/beego"
)

func setWebCredential(t *testing.T, key, value string) {
	t.Helper()
	previous := beego.AppConfig.String(key)
	if err := beego.AppConfig.Set(key, value); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = beego.AppConfig.Set(key, previous) })
}

func TestAdminEmptyPasswordIsRejected(t *testing.T) {
	setWebCredential(t, "web_password", "")
	browser := newBrowser(t)
	result := ajax(t, browser, "/login/verify", url.Values{"username": {adminUser}, "password": {""}})
	if result.Status(t) != 0 {
		t.Fatalf("empty admin password accepted: %s", result.Body)
	}
	if result := get(t, browser, "/index/index"); result.Code != http.StatusFound {
		t.Fatalf("empty-password login opened a session: %d", result.Code)
	}
}

func TestEmptyAdminCredentialsDoNotSkipLogin(t *testing.T) {
	setWebCredential(t, "web_username", "")
	setWebCredential(t, "web_password", "")
	browser := newBrowser(t)
	if result := get(t, browser, "/login/index"); result.Code != http.StatusOK {
		t.Fatalf("empty credentials bypassed the login page: %d %q", result.Code, result.Location)
	}
	if result := get(t, browser, "/index/index"); result.Code != http.StatusFound {
		t.Fatalf("login page authenticated empty admin credentials: %d", result.Code)
	}
}

func TestClientEmptyPasswordIsRejected(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		username string
		vkey     string
	}{
		{name: "web-password", username: "empty-password-user", vkey: "empty-password-vkey"},
		{name: "vkey-fallback", username: "user", vkey: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			webUser := testCase.username
			if testCase.name == "vkey-fallback" {
				webUser = ""
			}
			client := newClient(t, "initial-"+testCase.name, webUser, "")
			client.VerifyKey = testCase.vkey
			browser := newBrowser(t)
			result := ajax(t, browser, "/login/verify", url.Values{"username": {testCase.username}, "password": {""}})
			if result.Status(t) != 0 {
				t.Fatalf("empty client password accepted: %s", result.Body)
			}
		})
	}
}
