package controllers_test

import (
	stdhtml "html"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"ehang.io/nps/lib/file"
	"golang.org/x/net/html"
)

// The edit pages fill the client dropdown from /client/list with limit=999,
// newest first. addNewerClients pushes every existing client past that window
// without writing the clients file.
func addNewerClients(t *testing.T, n int) {
	t.Helper()
	db := file.GetDb().JsonDb
	const base = 5000000
	for i := 0; i < n; i++ {
		db.Clients.Store(base+i, &file.Client{Id: base + i, VerifyKey: "newer-" + strconv.Itoa(i), Status: true, Cnf: &file.Config{}, Flow: &file.Flow{}})
	}
	t.Cleanup(func() {
		for i := 0; i < n; i++ {
			db.Clients.Delete(base + i)
		}
	})
}

func ownerListedInFirst999(t *testing.T, ownerId int) bool {
	t.Helper()
	r := ajax(t, loginAdmin(t), "/client/list", url.Values{"order": {"asc"}, "offset": {"0"}, "limit": {"999"}})
	rows, _ := r.JSON(t)["rows"].([]interface{})
	for _, row := range rows {
		if int(row.(map[string]interface{})["Id"].(float64)) == ownerId {
			return true
		}
	}
	return false
}

// renderedClientSelect returns what the browser would submit for client_id
// without running any script (the selected option, else the first one) and
// that option's visible label.
func renderedClientSelect(t *testing.T, body string) (submitted, label string) {
	t.Helper()
	document, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "option" && n.Parent != nil && n.Parent.Data == "select" {
			named := false
			for _, a := range n.Parent.Attr {
				named = named || (a.Key == "name" && a.Val == "client_id")
			}
			selected, value := false, ""
			for _, a := range n.Attr {
				switch a.Key {
				case "value":
					value = a.Val
				case "selected":
					selected = true
				}
			}
			if named && (!found || selected) {
				found = true
				submitted = value
				label = ""
				if n.FirstChild != nil {
					label = n.FirstChild.Data
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(document)
	return submitted, label
}

func TestTunnelEditKeepsOwnerBeyondClientListWindow(t *testing.T) {
	tunnel := newPausedTunnel(t)
	tunnel.Client.Remark = stdhtml.EscapeString(`A & B <tag>`)
	addNewerClients(t, 1000)
	if ownerListedInFirst999(t, tunnel.Client.Id) {
		t.Fatal("test setup: the owner is still inside the first 999 listed clients")
	}
	browser := loginAdmin(t)
	page := get(t, browser, "/index/edit?id="+strconv.Itoa(tunnel.Id))
	if page.Code != 200 {
		t.Fatalf("edit page returned %d", page.Code)
	}
	submitted, label := renderedClientSelect(t, page.Body)
	if submitted != strconv.Itoa(tunnel.Client.Id) {
		t.Fatalf("the edit form would submit client_id=%q instead of its owner %d", submitted, tunnel.Client.Id)
	}
	if want := strconv.Itoa(tunnel.Client.Id) + `-A & B <tag>`; label != want {
		t.Fatalf("owner option label = %q, want %q", label, want)
	}

	form := tunnelEditForm(tunnel)
	form.Set("client_id", submitted)
	if result := ajax(t, browser, "/index/edit", form); result.Status(t) != 1 {
		t.Fatalf("edit failed: %s", result.Body)
	}
	stored, err := file.GetDb().GetTask(tunnel.Id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Client.Id != tunnel.Client.Id || stored.Remark != "edited" {
		t.Fatalf("owner=%d remark=%q after a remark-only edit", stored.Client.Id, stored.Remark)
	}
}

func TestHostEditKeepsOwnerBeyondClientListWindow(t *testing.T) {
	owner := newClient(t, "host-edit-owner", "", "")
	host := &file.Host{Host: "owner-window.test", Location: "/", Scheme: "all", Client: owner, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:80"}}
	if err := file.GetDb().NewHost(host); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.GetDb().DelHost(host.Id) })
	addNewerClients(t, 1000)
	if ownerListedInFirst999(t, owner.Id) {
		t.Fatal("test setup: the owner is still inside the first 999 listed clients")
	}
	browser := loginAdmin(t)
	page := get(t, browser, "/index/edithost?id="+strconv.Itoa(host.Id))
	if page.Code != 200 {
		t.Fatalf("edit page returned %d", page.Code)
	}
	submitted, _ := renderedClientSelect(t, page.Body)
	if submitted != strconv.Itoa(owner.Id) {
		t.Fatalf("the edit form would submit client_id=%q instead of its owner %d", submitted, owner.Id)
	}

	result := ajax(t, browser, "/index/edithost", url.Values{
		"id": {strconv.Itoa(host.Id)}, "host": {host.Host}, "location": {"/"}, "scheme": {"all"},
		"target": {"127.0.0.1:80"}, "client_id": {submitted}, "remark": {"edited"},
	})
	if result.Status(t) != 1 {
		t.Fatalf("edit failed: %s", result.Body)
	}
	stored, err := file.GetDb().GetHostById(host.Id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Client.Id != owner.Id || stored.Remark != "edited" {
		t.Fatalf("owner=%d remark=%q after a remark-only edit", stored.Client.Id, stored.Remark)
	}
}
