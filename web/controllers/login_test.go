package controllers_test

import (
	"net/url"
	"testing"

	"ehang.io/nps/lib/file"
)

func withGlobal(t *testing.T, set func(g *file.Glob)) {
	t.Helper()
	db := file.GetDb().JsonDb
	old := db.Global
	g := new(file.Glob)
	if old != nil {
		*g = *old
	}
	set(g)
	db.Global = g
	t.Cleanup(func() { db.Global = old })
}

// The captcha check wrote an error response but kept going, so a correct
// password still logged in: the captcha never protected against guessing.
func TestWrongCaptchaDoesNotLogIn(t *testing.T) {
	on := true
	withGlobal(t, func(g *file.Glob) { g.OpenCaptcha = &on })
	c := newBrowser(t)
	r := ajax(t, c, "/login/verify", url.Values{
		"username": {adminUser}, "password": {adminPass}, "captcha_id": {"nope"}, "captcha": {"0000"},
	})
	if r.Status(t) != 0 {
		t.Fatalf("login with a wrong captcha succeeded: %s", r.Body)
	}
	if page := get(t, c, "/index/index"); page.Code != 302 {
		t.Fatalf("wrong captcha still opened a session (dashboard %d)", page.Code)
	}
}
