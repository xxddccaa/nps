package file

import (
	"testing"

	"ehang.io/nps/lib/crypt"
)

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
