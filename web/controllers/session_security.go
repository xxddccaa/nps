package controllers

import (
	"net/http"

	"github.com/astaxie/beego"
)

func secureSessionCookies(header http.Header) {
	values := header.Values("Set-Cookie")
	header.Del("Set-Cookie")
	for _, value := range values {
		cookie, err := http.ParseSetCookie(value)
		if err == nil && cookie.Name == beego.BConfig.WebConfig.Session.SessionName {
			cookie.SameSite = http.SameSiteLaxMode
			value = cookie.String()
		}
		header.Add("Set-Cookie", value)
	}
}
