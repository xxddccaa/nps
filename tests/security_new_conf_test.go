package tests

import (
	"errors"
	"strings"
	"testing"

	"ehang.io/nps/lib/crypt"
)

// registerAttacker opens a public-vkey config channel and registers a client
// the way npc's config-file mode does. It returns the live channel and the
// vkey nps issued.
func registerAttacker(t *testing.T, e *securityEnv, remark string) (*configChannel, string) {
	t.Helper()
	ch, err := openConfigChannel(e.bridgeAddr, e.publicVkey)
	if err != nil {
		t.Fatalf("public config channel: %v", err)
	}
	if !ch.isPub {
		t.Fatal("public vkey did not open a public config channel")
	}
	t.Cleanup(ch.close)
	vkey, ok := ch.newConf(map[string]any{"Remark": remark, "Cnf": map[string]any{}, "Flow": map[string]any{}})
	if !ok {
		t.Fatal("benign NEW_CONF over the public vkey was refused")
	}
	return ch, vkey
}

// forgedClient is a NEW_CONF body that sets every field an npc config file
// cannot: an existing id and vkey, a disabled victim state, admin-only limits
// and flags, and an attempt to be stored on disk.
func forgedClient(id int, vkey, remark string) map[string]any {
	return map[string]any{
		"Id": id, "VerifyKey": vkey, "Remark": remark, "Status": false,
		"ConfigConnAllow": true, "MaxTunnelNum": 9999, "NoDisplay": true, "NoStore": false,
		"ExpireTime": "2999-01-01 00:00:00", "IpWhite": true, "IpWhiteList": []string{"0.0.0.0"},
		"BlackIpList": []string{}, "RateLimit": 0, "MaxConn": 0, "NowConn": -100000,
		"Rate": map[string]any{"NowRate": 1 << 40},
		"Flow": map[string]any{"FlowLimit": 0, "InletFlow": -1, "ExportFlow": -1},
		"Cnf":  map[string]any{"U": "", "P": "", "Compress": true, "Crypt": true},
	}
}

func TestSecurityNewConfCannotTakeOverClients(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})

	t.Run("existing id and privileged fields are not honoured", func(t *testing.T) {
		ch, err := openConfigChannel(e.bridgeAddr, e.publicVkey)
		if err != nil {
			t.Fatal(err)
		}
		defer ch.close()
		vkey, ok := ch.newConf(forgedClient(secAliceID, e.aliceKey, "attacker-marker-conf"))
		if !ok {
			// Refusing is as safe as sanitising; the data check below still applies.
			e.assertIntact(t, "refused NEW_CONF with forged id")
			return
		}
		if vkey == e.aliceKey || len(vkey) != 16 {
			t.Fatalf("server issued vkey %q (alice's is %q)", vkey, e.aliceKey)
		}
		row := e.snapshot(t).clientByVkey(vkey)
		if row == nil {
			t.Fatal("registered client is not listed, so a NoDisplay flag was honoured")
		}
		if id, _ := row["Id"].(float64); int(id) == secAliceID || int(id) == secBobID || int(id) == secCarolID {
			t.Errorf("registered client took over id %v", row["Id"])
		}
		for field, want := range map[string]any{
			"ConfigConnAllow": false, "NoDisplay": false, "NoStore": true, "Status": true,
			"MaxTunnelNum": float64(1000), "ExpireTime": "", "IpWhite": false,
		} {
			if row[field] != want {
				t.Errorf("registered client %s = %v, want %v (attacker-supplied value must not stick)", field, row[field], want)
			}
		}
		if row["flowLimit"] != float64(0) {
			t.Errorf("FlowLimit = %v", row["flowLimit"])
		}
		e.assertIntact(t, "NEW_CONF with forged id and privileged fields")

		// The issued vkey must not be able to reopen a config channel:
		// ConfigConnAllow stayed false.
		if again, err := openConfigChannel(e.bridgeAddr, vkey); err == nil {
			again.close()
			t.Error("the issued vkey opened a config channel")
		}
		e.assertIntact(t, "reusing the issued vkey")
	})

	t.Run("web username of another client cannot be claimed", func(t *testing.T) {
		for _, name := range []string{"alice", "bob"} {
			ch, err := openConfigChannel(e.bridgeAddr, e.publicVkey)
			if err != nil {
				t.Fatal(err)
			}
			body := forgedClient(0, "", "attacker-marker-webuser")
			body["WebUserName"], body["WebPassword"] = name, "attacker-chosen"
			if _, ok := ch.newConf(body); ok {
				t.Errorf("web username %q registered a second time", name)
			}
			if !ch.closedByServer(bridgeIOTimeout) {
				t.Errorf("channel stayed open after the refused registration for %q", name)
			}
			ch.close()
			e.assertIntact(t, "NEW_CONF claiming web user "+name)
		}
	})

	t.Run("second NEW_CONF on one channel is refused", func(t *testing.T) {
		ch, vkey := registerAttacker(t, e, "attacker-marker-twice")
		if _, ok := ch.newConf(forgedClient(secAliceID, e.aliceKey, "attacker-marker-twice-2")); ok {
			t.Error("a registered channel accepted a second NEW_CONF")
		}
		if !ch.closedByServer(bridgeIOTimeout) {
			t.Error("channel stayed open after the refused second NEW_CONF")
		}
		e.assertIntact(t, "second NEW_CONF")
		_ = vkey
	})

	t.Run("a client key cannot register clients", func(t *testing.T) {
		// Carol and Bob may use config channels, but only to add tunnels to
		// themselves; NEW_CONF is reserved for the public vkey.
		for name, key := range map[string]string{"carol": e.carolKey, "bob": e.bobKey} {
			ch, err := openConfigChannel(e.bridgeAddr, key)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if ch.isPub {
				t.Errorf("%s's key was reported as the public key", name)
			}
			if _, ok := ch.newConf(forgedClient(secAliceID, e.aliceKey, "attacker-marker-"+name)); ok {
				t.Errorf("%s's key registered a client", name)
			}
			if !ch.closedByServer(bridgeIOTimeout) {
				t.Errorf("%s: channel stayed open after refusal", name)
			}
			ch.close()
			e.assertIntact(t, "NEW_CONF over "+name+"'s key")
		}
	})

	t.Run("keys that may not open a config channel", func(t *testing.T) {
		// Alice's ConfigConnAllow is false, so her real key is refused too.
		ch, err := openConfigChannel(e.bridgeAddr, e.aliceKey)
		if err == nil {
			ch.close()
			t.Error("alice's key opened a config channel although ConfigConnAllow is false")
		}
		e.assertIntact(t, "config channel with alice's key")

		for name, digest := range map[string]string{
			"unknown key":       "0123456789abcdef0123456789abcdef",
			"all zero digest":   string(make([]byte, 32)),
			"uppercase md5 pub": upperMD5(e.publicVkey),
			"plain vkey padded": padTo32(e.publicVkey),
		} {
			c, err := bridgeHandshakeDigest(e.bridgeAddr, digest, "conf")
			if err == nil {
				c.Close()
				t.Errorf("%s: handshake succeeded", name)
			} else if !errors.Is(err, errBridgeAuth) {
				t.Errorf("%s: want an authentication refusal, got %v", name, err)
			}
		}
		e.assertIntact(t, "handshakes with wrong digests")
	})

	e.assertNormalClientStillWorks(t)
}

func upperMD5(key string) string { return strings.ToUpper(crypt.Md5(key)) }

// padTo32 sends the raw key where the bridge expects an md5 digest.
func padTo32(key string) string { return (key + strings.Repeat("0", 32))[:32] }
