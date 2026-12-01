package controllers_test

import (
	"net/http"
	"net/url"
	"testing"
)

func sessionCookie(c *http.Client) string {
	u, _ := url.Parse(testServer.URL)
	for _, ck := range c.Jar.Cookies(u) {
		if ck.Name == "beegosessionID" {
			return ck.Value
		}
	}
	return ""
}

func browserWithSession(t *testing.T, sid string) *http.Client {
	t.Helper()
	c := newBrowser(t)
	u, _ := url.Parse(testServer.URL)
	c.Jar.SetCookies(u, []*http.Cookie{{Name: "beegosessionID", Value: sid, Path: "/"}})
	return c
}

func TestLoginRotatesSessionId(t *testing.T) {
	victim := newBrowser(t)
	get(t, victim, "/login/index")
	planted := sessionCookie(victim)
	if planted == "" {
		t.Fatal("login page did not issue a session cookie")
	}
	if r := ajax(t, victim, "/login/verify", url.Values{"username": {adminUser}, "password": {adminPass}}); r.Status(t) != 1 {
		t.Fatalf("login failed: %s", r.Body)
	}
	if sessionCookie(victim) == planted {
		t.Fatal("session id not rotated at login")
	}
	if r := get(t, browserWithSession(t, planted), "/index/index"); r.Code != 302 {
		t.Fatalf("planted session id is logged in (%d)", r.Code)
	}
}

func TestLogoutDestroysSession(t *testing.T) {
	c := loginAdmin(t)
	sid := sessionCookie(c)
	get(t, c, "/login/out")
	if cookie := sessionCookie(c); cookie != "" {
		t.Fatalf("logout kept the session cookie: %q", cookie)
	}
	if r := get(t, browserWithSession(t, sid), "/index/index"); r.Code != 302 {
		t.Fatalf("session still valid after logout (%d)", r.Code)
	}
}
