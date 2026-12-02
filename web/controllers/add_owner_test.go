package controllers_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// The add pages are opened from a client's own page with ?client_id=. They
// must not depend on that client being inside the first 999 listed clients.
var addPages = []struct {
	name string
	path string
}{
	{"tunnel", "/index/add?type=tcp&client_id="},
	{"host", "/index/addhost?client_id="},
}

func TestAddPagesPreselectRequestedClientBeyondClientListWindow(t *testing.T) {
	for _, page := range addPages {
		t.Run(page.name, func(t *testing.T) {
			owner := newClient(t, "add-owner-"+page.name, "", "")
			addNewerClients(t, 1000)
			if ownerListedInFirst999(t, owner.Id) {
				t.Fatal("test setup: the client is still inside the first 999 listed clients")
			}
			response := get(t, loginAdmin(t), page.path+strconv.Itoa(owner.Id))
			if response.Code != 200 {
				t.Fatalf("add page returned %d", response.Code)
			}
			submitted, label := renderedClientSelect(t, response.Body)
			if submitted != strconv.Itoa(owner.Id) {
				t.Fatalf("the add form would submit client_id=%q instead of the requested client %d", submitted, owner.Id)
			}
			if want := strconv.Itoa(owner.Id) + "-" + owner.Remark; label != want {
				t.Fatalf("option label = %q, want %q", label, want)
			}
		})
	}
}

func TestAddPagesWithoutValidClientRenderNoPreselectedOption(t *testing.T) {
	for _, page := range addPages {
		for _, requested := range []string{"", "0", "999999999", "abc"} {
			t.Run(page.name+"/"+requested, func(t *testing.T) {
				response := get(t, loginAdmin(t), page.path+requested)
				if response.Code != 200 {
					t.Fatalf("add page returned %d", response.Code)
				}
				if submitted, _ := renderedClientSelect(t, response.Body); submitted != "" {
					t.Fatalf("client_id=%q renders a server-side option %q", requested, submitted)
				}
			})
		}
	}
}

func TestAddPagesDoNotRevealOtherClientsToClientUsers(t *testing.T) {
	for _, page := range addPages {
		t.Run(page.name, func(t *testing.T) {
			own := newClient(t, "add-self-"+page.name, "add-self-"+page.name, "pw-"+page.name)
			other := newClient(t, "add-other-"+page.name, "", "")
			other.Remark = "secret-remark-" + page.name

			response := get(t, login(t, own.WebUserName, own.WebPassword), page.path+url.QueryEscape(strconv.Itoa(other.Id)))
			if response.Code != 200 {
				t.Fatalf("add page returned %d", response.Code)
			}
			if strings.Contains(response.Body, other.Remark) {
				t.Fatalf("a client user can read another client's remark from the add page")
			}
			// The session overrides ?client_id= for client users, so they always get their own client.
			if submitted, _ := renderedClientSelect(t, response.Body); submitted != strconv.Itoa(own.Id) {
				t.Fatalf("a client user's add form preselects client %q instead of their own %d", submitted, own.Id)
			}
		})
	}
}
