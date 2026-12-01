package file

import (
	"net/http"
	"net/url"
	"testing"
)

type hostSpec struct {
	id       int
	client   int
	host     string
	location string
	scheme   string
	closed   bool
}

func routingDb(t *testing.T, specs []hostSpec) *DbUtils {
	t.Helper()
	db := newTestDb(t)
	clients := map[int]*Client{}
	for _, sp := range specs {
		cl := clients[sp.client]
		if cl == nil {
			cl = &Client{Id: sp.client, Cnf: &Config{}, Flow: &Flow{}}
			clients[sp.client] = cl
		}
		scheme := sp.scheme
		if scheme == "" {
			scheme = "all"
		}
		db.JsonDb.Hosts.Store(sp.id, &Host{Id: sp.id, Client: cl, Host: sp.host, Location: sp.location,
			Scheme: scheme, IsClose: sp.closed, Flow: &Flow{}, Target: &Target{}})
	}
	return db
}

func lookup(t *testing.T, db *DbUtils, host, uri, scheme string) int {
	t.Helper()
	r := &http.Request{RequestURI: uri, Host: host}
	r.URL = &url.URL{Scheme: scheme}
	h, err := db.GetInfoByHost(host, r)
	if err != nil {
		return 0
	}
	return h.Id
}

func TestGetInfoByHostRouting(t *testing.T) {
	db := routingDb(t, []hostSpec{
		{id: 1, client: 1, host: "a.victim.test", location: "/"},
		{id: 2, client: 2, host: "*.victim.test", location: "/login"},
		{id: 3, client: 3, host: "*.b.victim.test", location: "/"},
		{id: 4, client: 4, host: "*", location: "/"},
		{id: 5, client: 1, host: "a.victim.test", location: "/api"},
		{id: 6, client: 5, host: "https.only.test", location: "/", scheme: "https"},
		{id: 7, client: 6, host: "closed.test", location: "/", closed: true},
		{id: 8, client: 7, host: "*.other.test", location: "/x"},
	})
	cases := []struct {
		host, uri, scheme string
		want              int
	}{
		{"a.victim.test", "/login", "http", 1},         // exact host beats a wildcard with a longer location
		{"a.victim.test:8080", "/", "http", 1},         // port is ignored
		{"a.victim.test", "/api/v1", "http", 5},        // longest location on the same host
		{"z.victim.test", "/login/x", "http", 2},       // wildcard by suffix
		{"z.victim.test", "/", "http", 4},              // wildcard location does not match: catch-all
		{"c.b.victim.test", "/", "http", 3},            // most specific wildcard
		{"victim.test.evil.test", "/login", "http", 4}, // suffix only, not substring
		{"evilvictim.test", "/login", "http", 4},       // label boundary
		{"https.only.test", "/", "http", 4},            // scheme filter
		{"https.only.test", "/", "https", 6},
		{"closed.test", "/", "http", 4}, // closed hosts ignored
		{"a.other.test", "/", "http", 4},
		{"a.victim.test", "*", "https", 5}, // SNI lookup: exact host, longest location
	}
	for _, c := range cases {
		if got := lookup(t, db, c.host, c.uri, c.scheme); got != c.want {
			t.Errorf("%s%s (%s) routed to host %d, want %d", c.host, c.uri, c.scheme, got, c.want)
		}
	}
}

func TestHostConflictsWithOtherClient(t *testing.T) {
	db := routingDb(t, []hostSpec{
		{id: 1, client: 1, host: "a.victim.test", location: "/"},
		{id: 2, client: 1, host: "*.wild.test", location: "/"},
		{id: 3, client: 1, host: "paused.test", location: "/", closed: true},
	})
	owner := &Client{Id: 1}
	other := &Client{Id: 2}
	cases := []struct {
		client *Client
		host   string
		want   bool
	}{
		{other, "a.victim.test", true}, // same host, any location
		{other, "*.victim.test", true}, // wildcard covering another client's host
		{other, "x.wild.test", true},   // host covered by another client's wildcard
		{other, "*.x.wild.test", true}, // narrower wildcard inside another's
		{other, "*", true},             // catch-all covers everything
		{other, "paused.test", true},   // a paused host still belongs to its client
		{other, "b.victim.test", false},
		{other, "wild.test", false},
		{owner, "a.victim.test", false}, // a client may add its own paths
		{owner, "*.victim.test", false},
	}
	for _, c := range cases {
		h := &Host{Host: c.host, Location: "/x", Client: c.client}
		if got := db.HostConflictsWithOtherClient(h); got != c.want {
			t.Errorf("client %d adding %q: conflict=%v, want %v", c.client.Id, c.host, got, c.want)
		}
	}
}
