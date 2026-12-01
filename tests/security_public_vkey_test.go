package tests

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"ehang.io/nps/lib/crypt"
)

// TestSecurityBlankPublicVkeyDisablesRegistration covers both ways of turning
// the shared key off: "public_vkey=" and no public_vkey line at all.
func TestSecurityBlankPublicVkeyDisablesRegistration(t *testing.T) {
	for name, opts := range map[string]securityOptions{
		"empty value":  {BlankPublicVkey: true},
		"line omitted": {OmitPublicVkey: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSecurityEnv(t, opts)

			// Everything a client could send as "the public key" when none is set:
			// the digest of the empty string, the old documented default, the
			// digests of a few other empty-looking values, and raw filler.
			guesses := map[string]string{
				"md5 of empty string":  crypt.Md5(""),
				"md5 of default 123":   crypt.Md5("123"),
				"md5 of a space":       crypt.Md5(" "),
				"md5 of a NUL byte":    crypt.Md5("\x00"),
				"md5 of 'null'":        crypt.Md5("null"),
				"32 NUL bytes":         string(make([]byte, 32)),
				"32 spaces":            strings.Repeat(" ", 32),
				"upper-case empty md5": strings.ToUpper(crypt.Md5("")),
			}
			for what, digest := range guesses {
				for _, workType := range []string{"conf", "rgst", "main", "chan"} {
					c, err := bridgeHandshakeDigest(e.bridgeAddr, digest, workType)
					if err == nil {
						c.Close()
						t.Errorf("%s was accepted for work type %s", what, workType)
					} else if !errors.Is(err, errBridgeAuth) {
						t.Errorf("%s / %s: want an authentication refusal, got %v", what, workType, err)
					}
				}
				e.assertAlive(t, "handshake with "+what)
			}

			// No client should have appeared as a side effect.
			if n := len(e.snapshot(t).clients); n != 3 {
				t.Errorf("%d clients listed, want the 3 seeded ones", n)
			}

			// The previously configured public key is not special any more either.
			if _, err := openConfigChannel(e.bridgeAddr, e.publicVkey); err == nil || !errors.Is(err, errBridgeAuth) {
				t.Errorf("the old public vkey still opens a config channel: %v", err)
			}

			// Control: real client keys still work, so the refusals above are about
			// the missing public key and not a broken bridge. Bob may use config
			// channels; over his key NEW_CONF stays refused.
			ch, err := openConfigChannel(e.bridgeAddr, e.bobKey)
			if err != nil {
				t.Fatalf("bob's key no longer opens a config channel: %v", err)
			}
			if ch.isPub {
				t.Error("a client key was reported as the public key")
			}
			if _, ok := ch.newConf(forgedClient(0, "", "attacker-marker-blank")); ok {
				t.Error("NEW_CONF was accepted although public registration is off")
			}
			ch.close()
			e.assertIntact(t, fmt.Sprint("registration attempts with ", name))
			e.assertNormalClientStillWorks(t)
		})
	}
}
