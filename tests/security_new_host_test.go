package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const attackerHostRemark = "attacker-marker-host"

func (s *securitySnapshot) hostsWithRemark(remark string) (out []map[string]any) {
	for _, r := range s.hosts {
		if r["Remark"] == remark {
			out = append(out, r)
		}
	}
	return
}

func (s *securitySnapshot) hostByID(id float64) map[string]any {
	for _, r := range s.hosts {
		if r["Id"] == id {
			return r
		}
	}
	return nil
}

func TestSecurityNewHostOverlapRefused(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})

	// Control: a name nobody owns is accepted, so the refusals below come from
	// the overlap rule and not from a broken channel.
	t.Run("unowned name is accepted", func(t *testing.T) {
		ch, _ := registerAttacker(t, e, "attacker-marker-hostctl")
		control := hostBody("attacker-unique.example.test", e.echoAddr)
		control["Remark"] = "attacker-marker-hostctl"
		if !ch.newHost(control) {
			t.Fatal("a host nobody owns was refused")
		}
		e.assertIntact(t, "NEW_HOST with an unowned name")
	})

	overlapping := []struct {
		name, host, location, scheme string
	}{
		{"same name", secAliceHost, "/", "all"},
		{"same name, other path", secAliceHost, "/api", "all"},
		{"same name, other scheme", secAliceHost, "/", "https"},
		{"another client's name", secBobHost, "/", "all"},
		{"wildcard over both", "*.example.test", "/", "all"},
		{"wider wildcard", "*.test", "/", "all"},
		{"catch-all", "*", "/", "all"},
		{"substring wildcard", "alice*", "/", "all"},
		{"infix wildcard", "*example*", "/", "all"},
	}
	for _, c := range overlapping {
		t.Run(c.name, func(t *testing.T) {
			ch, _ := registerAttacker(t, e, "attacker-marker-hostoverlap")
			body := hostBody(c.host, e.echoAddr)
			body["Location"], body["Scheme"] = c.location, c.scheme
			if ch.newHost(body) {
				t.Fatalf("host %q (location %q, scheme %q) overlapping another client's host was accepted", c.host, c.location, c.scheme)
			}
			if !ch.closedByServer(bridgeIOTimeout) {
				t.Error("channel stayed open after the refusal")
			}
			e.assertIntact(t, "NEW_HOST overlapping "+c.host)
			if got := e.snapshot(t).hostsWithRemark(attackerHostRemark); len(got) != 0 {
				t.Errorf("refused host is listed: %v", got)
			}
		})
	}

	t.Run("a permanent client cannot claim another client's name either", func(t *testing.T) {
		ch, err := openConfigChannel(e.bridgeAddr, e.carolKey)
		if err != nil {
			t.Fatal(err)
		}
		defer ch.close()
		if ch.newHost(hostBody(secBobHost, e.echoAddr)) {
			t.Error("carol took over bob's host name")
		}
		e.assertIntact(t, "NEW_HOST from carol for bob's name")
	})

	e.assertNormalClientStillWorks(t)
}

func TestSecurityNewHostIgnoresServerSideFields(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})

	t.Run("certificate paths are dropped", func(t *testing.T) {
		// A path that exists on the nps host: if it were kept, the HTTPS server
		// would read it from the server's disk.
		secretPem := filepath.Join(e.dir, "server-secret.pem")
		if err := os.WriteFile(secretPem, []byte("not a real key"), 0600); err != nil {
			t.Fatal(err)
		}
		ch, _ := registerAttacker(t, e, "attacker-marker-cert")
		body := hostBody("attacker-cert.example.test", e.echoAddr)
		body["CertFilePath"], body["KeyFilePath"] = secretPem, secretPem
		if !ch.newHost(body) {
			t.Fatal("a host carrying certificate paths was refused; the paths were expected to be dropped")
		}
		rows := e.snapshot(t).hostsNamed("attacker-cert.example.test")
		if len(rows) != 1 {
			t.Fatalf("host rows: %v", rows)
		}
		if rows[0]["CertFilePath"] != "" || rows[0]["KeyFilePath"] != "" {
			t.Errorf("certificate paths were stored: cert=%q key=%q", rows[0]["CertFilePath"], rows[0]["KeyFilePath"])
		}
		e.assertIntact(t, "NEW_HOST with certificate paths")
	})

	t.Run("LocalProxy does not reach the nps host's network", func(t *testing.T) {
		ch, _ := registerAttacker(t, e, "attacker-marker-hostlocal")
		body := hostBody("attacker-local.example.test", e.internalAddr)
		body["Target"] = map[string]any{"TargetStr": e.internalAddr, "LocalProxy": true}
		if !ch.newHost(body) {
			e.assertIntact(t, "refused LocalProxy host")
			return
		}
		rows := e.snapshot(t).hostsNamed("attacker-local.example.test")
		if len(rows) != 1 {
			t.Fatalf("host rows: %v", rows)
		}
		if rows[0]["localProxy"] == true {
			t.Error("the stored host kept LocalProxy=true")
		}
		var got string
		eventually(5*time.Second, func() (err error) { got, err = httpViaProxy(e.httpAddr, "attacker-local.example.test", "/"); return })
		if strings.Contains(got, e.internalSecret) {
			t.Fatalf("a public-vkey host reached a service on the nps host: %q", got)
		}
		e.assertIntact(t, "NEW_HOST with LocalProxy")
	})

	t.Run("paused flag, flow and counters are not honoured", func(t *testing.T) {
		ch, _ := registerAttacker(t, e, "attacker-marker-hostflags")
		body := hostBody("attacker-flags.example.test", e.echoAddr)
		body["IsClose"], body["NoStore"] = true, false
		body["Flow"] = map[string]any{"FlowLimit": 0, "InletFlow": -1 << 40, "ExportFlow": -1 << 40}
		if !ch.newHost(body) {
			e.assertIntact(t, "refused flagged host")
			return
		}
		rows := e.snapshot(t).hostsNamed("attacker-flags.example.test")
		if len(rows) != 1 {
			t.Fatalf("host rows: %v", rows)
		}
		if rows[0]["NoStore"] != true {
			t.Error("the host was marked persistent: it would be written to hosts.json")
		}
		e.assertIntact(t, "NEW_HOST with NoStore=false")
	})

	e.assertNormalClientStillWorks(t)
}

// TestSecurityNewHostForgedId tries to replace an existing host record by
// sending its Id in NEW_HOST. nps keys hosts by Id, and both duplicate checks
// skip the record carrying the sent Id.
func TestSecurityNewHostForgedId(t *testing.T) {
	attacks := []struct {
		name string
		// victimHost is the record whose Id is forged.
		victimHost string
		host       string
		viaClient  func(e *securityEnv) (*configChannel, error)
	}{
		{"other name over alice's record", secAliceHost, "evil.example.test", viaPublic},
		{"alice's own name over alice's record", secAliceHost, secAliceHost, viaPublic},
		{"permanent client over bob's record", secBobHost, "evil-carol.example.test", func(e *securityEnv) (*configChannel, error) {
			return openConfigChannel(e.bridgeAddr, e.carolKey)
		}},
	}
	for _, a := range attacks {
		t.Run(a.name, func(t *testing.T) {
			e := newSecurityEnv(t, securityOptions{})
			id := e.snapshot(t).hostsNamed(a.victimHost)[0]["Id"]
			ch, err := a.viaClient(e)
			if err != nil {
				t.Fatal(err)
			}
			defer ch.close()
			if ch.isPub {
				// A public channel has to register its own client first.
				if _, ok := ch.newConf(map[string]any{"Remark": "attacker-marker-forged", "Cnf": map[string]any{}, "Flow": map[string]any{}}); !ok {
					t.Fatal("registration refused")
				}
			}
			body := hostBody(a.host, e.echoAddr)
			body["Id"] = id
			accepted := ch.newHost(body)
			e.assertAlive(t, "NEW_HOST with a forged Id")
			if d := e.victimDiff(t); d != "" {
				knownDefect(t, "NEW_HOST (accepted=%v) with Id=%v replaced an existing host record; a client can overwrite or delete another client's domain:%s", accepted, id, d)
			}
			e.assertIntact(t, "NEW_HOST with a forged Id")
		})
	}

	t.Run("another public client's temporary host", func(t *testing.T) {
		// Hosts registered through the public vkey (the normal npc config-file
		// flow) live under negative ids; a second public client must not be able
		// to replace one.
		e := newSecurityEnv(t, securityOptions{})
		victim, _ := registerAttacker(t, e, "victim-marker-config-npc")
		victimHost := hostBody("config-npc.example.test", e.echoAddr)
		victimHost["Remark"] = "victim-marker-config-host"
		if !victim.newHost(victimHost) {
			t.Fatal("setup: victim's host refused")
		}
		row := e.snapshot(t).hostsNamed("config-npc.example.test")
		if len(row) != 1 {
			t.Fatalf("setup: victim host rows: %v", row)
		}
		id := row[0]["Id"]

		attacker, _ := registerAttacker(t, e, "attacker-marker-forged-public")
		body := hostBody("config-npc.example.test", e.echoAddr)
		body["Id"], body["Remark"] = id, attackerHostRemark
		body["Target"] = map[string]any{"TargetStr": "203.0.113.9:80"}
		accepted := attacker.newHost(body)
		e.assertAlive(t, "NEW_HOST with another public client's Id")
		after := e.snapshot(t)
		now := after.hostByID(id.(float64))
		if now == nil || now["clientId"] != row[0]["clientId"] || now["target"] != row[0]["target"] {
			knownDefect(t, "NEW_HOST (accepted=%v) with Id=%v replaced another public client's host: before=%v after=%v", accepted, id, row[0], now)
		}
		if got := after.hostsWithRemark(attackerHostRemark); len(got) != 0 {
			knownDefect(t, "a host with the forged Id was stored: %v", got)
		}
		e.assertIntact(t, "NEW_HOST with another public client's Id")
	})
}

func viaPublic(e *securityEnv) (*configChannel, error) {
	return openConfigChannel(e.bridgeAddr, e.publicVkey)
}
