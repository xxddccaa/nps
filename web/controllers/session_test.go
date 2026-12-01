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

// The session id was kept across login, so an id planted before login (for
// example by a page on another port of the same host) was authenticated too.
func TestLoginRotatesSessionId(t *testing.T) {
	const planted = "0123456789abcdef0123456789abcdef"
	victim := browserWithSession(t, planted)
	get(t, victim, "/login/index") // the planted id becomes a real session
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
	if r := get(t, browserWithSession(t, sid), "/index/index"); r.Code != 302 {
		t.Fatalf("session still valid after logout (%d)", r.Code)
	}
}
