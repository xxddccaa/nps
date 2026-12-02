package controllers_test

import (
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"testing"
)

func TestClientEditPreservesUnsubmittedFields(t *testing.T) {
	for _, role := range []string{"admin", "client"} {
		t.Run(role, func(t *testing.T) {
			client := newClient(t, "partial-"+role, "partial-"+role, "partial-pass")
			client.Flow.FlowLimit = 321
			client.Flow.InletFlow = 123
			client.Flow.ExportFlow = 456
			client.RateLimit = 8
			client.MaxConn = 9
			client.MaxTunnelNum = 10
			client.ConfigConnAllow = true
			client.ExpireTime = "2030-01-01 00:00:00"
			client.Cnf.U, client.Cnf.P = "proxy-user", "proxy-pass"
			client.Cnf.Crypt, client.Cnf.Compress = true, true
			client.IpWhite, client.IpWhitePass = true, "white-pass"
			client.IpWhiteList = []string{"127.0.0.1"}
			client.BlackIpList = []string{"192.0.2.1"}
			originalRate := client.Rate
			var browser *http.Client
			if role == "admin" {
				browser = loginAdmin(t)
			} else {
				browser = login(t, client.WebUserName, client.WebPassword)
			}
			result := ajax(t, browser, "/client/edit", url.Values{"id": {strconv.Itoa(client.Id)}, "remark": {"changed"}})
			if result.Status(t) != 1 {
				t.Fatalf("sparse edit failed: %s", result.Body)
			}
			if client.Remark != "changed" || client.VerifyKey != "partial-"+role || client.WebUserName != "partial-"+role || client.WebPassword != "partial-pass" {
				t.Fatalf("sparse edit changed credentials or lost remark: %+v", client)
			}
			if client.Flow.FlowLimit != 321 || client.Flow.InletFlow != 123 || client.Flow.ExportFlow != 456 || client.RateLimit != 8 || client.MaxConn != 9 || client.MaxTunnelNum != 10 || !client.ConfigConnAllow || client.ExpireTime != "2030-01-01 00:00:00" {
				t.Fatalf("sparse edit changed quotas: %+v", client)
			}
			if client.Cnf.U != "proxy-user" || client.Cnf.P != "proxy-pass" || !client.Cnf.Crypt || !client.Cnf.Compress || !client.IpWhite || client.IpWhitePass != "white-pass" || !reflect.DeepEqual(client.IpWhiteList, []string{"127.0.0.1"}) || !reflect.DeepEqual(client.BlackIpList, []string{"192.0.2.1"}) {
				t.Fatalf("sparse edit changed proxy or IP settings: %+v", client)
			}
			if client.Rate != originalRate {
				t.Fatal("remark-only edit replaced the rate limiter")
			}
		})
	}
}

func TestClientEditCanUpdatePasswordWithoutResubmittingUsername(t *testing.T) {
	client := newClient(t, "partial-password", "partial-password", "before")
	result := ajax(t, loginAdmin(t), "/client/edit", url.Values{"id": {strconv.Itoa(client.Id)}, "web_password": {"after"}})
	if result.Status(t) != 1 || client.WebUserName != "partial-password" || client.WebPassword != "after" {
		t.Fatalf("password-only edit: %s username=%q password=%q", result.Body, client.WebUserName, client.WebPassword)
	}
}

func TestClientEditRejectsEmptyVkey(t *testing.T) {
	client := newClient(t, "keep-vkey", "", "")
	result := ajax(t, loginAdmin(t), "/client/edit", url.Values{"id": {strconv.Itoa(client.Id)}, "vkey": {""}, "remark": {"changed"}})
	if result.Status(t) != 0 || client.VerifyKey != "keep-vkey" || client.Remark == "changed" {
		t.Fatal("clearing the vkey must reject the entire edit")
	}
}

func TestClientEditExplicitEmptyFieldsStillClearValues(t *testing.T) {
	client := newClient(t, "partial-clear", "partial-clear", "before")
	client.Remark = "before"
	result := ajax(t, loginAdmin(t), "/client/edit", url.Values{"id": {strconv.Itoa(client.Id)}, "web_username": {""}, "web_password": {""}, "remark": {""}})
	if result.Status(t) != 1 || client.WebUserName != "" || client.WebPassword != "" || client.Remark != "" {
		t.Fatalf("explicit empty fields did not clear values: %s", result.Body)
	}
}
