package file

import (
	"html"
	"testing"

	"ehang.io/nps/lib/crypt"
)

func TestStoredCredentialDigests(t *testing.T) {
	db := newTestDb(t)
	const original = `key&<>"'&amp;`
	stored := html.EscapeString(original)
	client := &Client{Id: 1, VerifyKey: stored, Status: true}
	db.JsonDb.Clients.Store(client.Id, client)
	check := func(input string, want bool) {
		t.Helper()
		digest := crypt.Md5(input)
		_, bridgeErr := db.GetIdByVerifyKey(digest, "127.0.0.1:1")
		_, statusErr := db.GetClientIdByVkey(digest)
		_, lookupErr := db.GetClientByVkey(digest)
		if (bridgeErr == nil) != want || (statusErr == nil) != want || (lookupErr == nil) != want {
			t.Errorf("unexpected vkey match for %q, want %v", input, want)
		}
	}
	check(original, true)
	check(stored, false)
	client.VerifyKey = ""
	check("", false)
	for _, mode := range []string{"secret", "p2p"} {
		tunnel := &Tunnel{Id: 1, Mode: mode, Password: stored}
		db.JsonDb.Tasks.Store(tunnel.Id, tunnel)
		if db.GetTaskByMd5Password(crypt.Md5(original), mode) != tunnel || db.GetTaskByMd5Password(crypt.Md5(stored), mode) != nil {
			t.Errorf("%s must match only the original password", mode)
		}
	}
}

// Secret/p2p visitors are matched by md5(password). Ordinary tcp/file tunnels
// usually have no password, so md5("") used to reach them and bypass their
// ServerIp binding through the bridge.
func TestGetTaskByMd5PasswordOnlyMatchesSecretTunnels(t *testing.T) {
	db := newTestDb(t)
	cl := newTestClient()
	if err := db.NewClient(cl); err != nil {
		t.Fatal(err)
	}
	add := func(mode, password string) *Tunnel {
		tl := &Tunnel{Mode: mode, Password: password, Client: cl, Flow: &Flow{}, Target: &Target{TargetStr: "127.0.0.1:22"}}
		if err := db.NewTask(tl); err != nil {
			t.Fatal(err)
		}
		return tl
	}
	add("tcp", "")
	add("tcp", "tcp-pw")
	secret := add("secret", "s1")
	p2p := add("p2p", "p1")

	cases := []struct {
		name  string
		pw    string
		modes []string
		want  *Tunnel
	}{
		{"empty password", "", []string{"secret", "p2p"}, nil},
		{"tcp tunnel password", "tcp-pw", []string{"secret", "p2p"}, nil},
		{"secret visitor", "s1", []string{"secret", "p2p"}, secret},
		{"p2p falls back to secret channel", "p1", []string{"secret", "p2p"}, p2p},
		{"p2p channel ignores secret", "s1", []string{"p2p"}, nil},
		{"p2p channel", "p1", []string{"p2p"}, p2p},
	}
	for _, c := range cases {
		if got := db.GetTaskByMd5Password(crypt.Md5(c.pw), c.modes...); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
