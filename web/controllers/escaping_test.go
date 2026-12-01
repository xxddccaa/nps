package controllers_test

import (
	stdhtml "html"
	"strconv"
	"strings"
	"testing"

	"ehang.io/nps/lib/file"
)

func TestClientLoginAcceptsStoredEscapedCredentials(testingContext *testing.T) {
	on := true
	withGlobal(testingContext, func(g *file.Glob) { g.AllowUserLogin = &on })
	client := newClient(testingContext, "escaping-vkey", stdhtml.EscapeString(`user&name`), stdhtml.EscapeString(`pass&word`))
	browser := login(testingContext, `user&name`, `pass&word`)
	if page := get(testingContext, browser, "/client/list"); page.Code != 200 {
		testingContext.Fatalf("escaped credentials did not open the client page: %d", page.Code)
	}
	if client.WebUserName != `user&amp;name` || client.WebPassword != `pass&amp;word` {
		testingContext.Fatalf("stored credentials changed: %q %q", client.WebUserName, client.WebPassword)
	}
}

func TestClientEditPageDoesNotDoubleEscapeValues(testingContext *testing.T) {
	client := newClient(testingContext, "edit-escape-vkey", "", "")
	client.Remark = stdhtml.EscapeString(`A & B <tag>`)
	client.Cnf.U = stdhtml.EscapeString(`u&ser`)
	client.Cnf.P = stdhtml.EscapeString(`p&ss`)
	page := get(testingContext, loginAdmin(testingContext), "/client/edit?id="+strconv.Itoa(client.Id))
	if page.Code != 200 {
		testingContext.Fatalf("edit page returned %d", page.Code)
	}
	for _, expected := range []string{`value="A &amp; B &lt;tag&gt;"`, `value="u&amp;ser"`, `value="p&amp;ss"`} {
		if !strings.Contains(page.Body, expected) {
			testingContext.Errorf("edit page does not contain %q", expected)
		}
	}
	if strings.Contains(page.Body, "&amp;amp;") || strings.Contains(page.Body, "&amp;lt;") {
		testingContext.Fatal("edit page double-escaped stored values")
	}
}

func TestClientVkeyLoginAcceptsStoredEscapedValue(testingContext *testing.T) {
	on := true
	withGlobal(testingContext, func(g *file.Glob) { g.AllowUserLogin = &on })
	newClient(testingContext, stdhtml.EscapeString(`key&value`), "", "")
	browser := login(testingContext, "user", `key&value`)
	if page := get(testingContext, browser, "/client/list"); page.Code != 200 {
		testingContext.Fatalf("escaped vkey did not open the client page: %d", page.Code)
	}
}
