package tests

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
)

// Replies a config channel can give to one request.
const (
	verdictAccepted = "accepted"
	verdictRefused  = "refused"
	verdictClosed   = "closed"
	verdictHung     = "hung"
)

// verdict reads nps's one-byte answer to the last request.
func (ch *configChannel) verdict(wait time.Duration) string {
	ch.c.SetReadDeadline(time.Now().Add(wait))
	var b [1]byte
	if _, err := io.ReadFull(ch.c, b[:]); err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return verdictHung
		}
		return verdictClosed
	}
	if b[0] == 1 {
		return verdictAccepted
	}
	return verdictRefused
}

func jsonFrame(flag, body string) []byte {
	return rawFrame(flag, int32(len(body)), []byte(body))
}

func (e *securityEnv) goroutines(t *testing.T) int {
	t.Helper()
	return goroutineCount(t, "http://"+e.pprofAddr)
}

// waitGoroutinesSettle fails if nps keeps more goroutines than it had before
// the hostile traffic, i.e. if half-read requests leak their handlers.
func (e *securityEnv) waitGoroutinesSettle(t *testing.T, base int) {
	t.Helper()
	var now int
	if err := eventually(20*time.Second, func() error {
		if now = e.goroutines(t); now > base+10 {
			return fmt.Errorf("%d goroutines, baseline was %d", now, base)
		}
		return nil
	}); err != nil {
		t.Fatalf("nps goroutines did not settle after the requests were closed: %v", err)
	}
}

type malformedCase struct {
	name string
	body string
	// want lists the acceptable verdicts; nil means "any answer is fine".
	want []string
}

var refusedOrClosed = []string{verdictRefused, verdictClosed}

func (c malformedCase) allows(v string) bool {
	if c.want == nil {
		return true
	}
	for _, w := range c.want {
		if v == w {
			return true
		}
	}
	return false
}

func TestSecurityMalformedBodies(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})
	e.strictPanics = true
	baseGoroutines := e.goroutines(t)

	// run sends one request on a fresh channel and checks the reply is one the
	// server may legitimately give, then that nothing else changed.
	run := func(t *testing.T, c malformedCase, flag string, register bool) {
		t.Helper()
		var ch *configChannel
		if register {
			ch, _ = registerAttacker(t, e, "attacker-marker-malformed")
		} else {
			var err error
			if ch, err = openConfigChannel(e.bridgeAddr, e.publicVkey); err != nil {
				t.Fatal(err)
			}
			defer ch.close()
		}
		if err := ch.sendRaw(jsonFrame(flag, c.body)); err != nil {
			t.Fatalf("send: %v", err)
		}
		if v := ch.verdict(3 * time.Second); !c.allows(v) {
			t.Errorf("%s %.60q: verdict %q, want one of %v", flag, c.body, v, c.want)
		}
		e.assertIntact(t, fmt.Sprintf("%s %.60q", flag, c.body))
	}

	deep := strings.Repeat("[", 20000)
	bigRemark := `{"Remark":"` + strings.Repeat("A", 60000) + `"}`

	t.Run("NEW_CONF", func(t *testing.T) {
		for _, c := range []malformedCase{
			{"truncated object", `{"Remark":"x"`, refusedOrClosed},
			{"not json", `hello`, refusedOrClosed},
			{"null", `null`, refusedOrClosed},
			{"array", `[]`, refusedOrClosed},
			{"string", `"x"`, refusedOrClosed},
			{"number", `123`, refusedOrClosed},
			{"bool", `true`, refusedOrClosed},
			{"Cnf of the wrong type", `{"Cnf":5}`, refusedOrClosed},
			{"Flow of the wrong type", `{"Flow":"x"}`, refusedOrClosed},
			{"Id of the wrong type", `{"Id":"a"}`, refusedOrClosed},
			{"number too large for int", `{"RateLimit":1e400}`, refusedOrClosed},
			{"integer overflow", `{"MaxConn":99999999999999999999}`, refusedOrClosed},
			{"nesting beyond the parser limit", deep, refusedOrClosed},
			{"trailing garbage", `{"Remark":"x"}}}}`, refusedOrClosed},
			{"empty object", `{}`, nil},
			{"null Cnf and Flow", `{"Cnf":null,"Flow":null}`, nil},
			{"empty Cnf and Flow", `{"Cnf":{},"Flow":{}}`, nil},
			{"invalid UTF-8 in text", "{\"Remark\":\"\xff\xfe\xc0\"}", nil},
			{"NUL in text", `{"Remark":"a\u0000b","WebUserName":"x\u0000y"}`, nil},
			{"negative limits", `{"RateLimit":-1,"MaxConn":-1,"Flow":{"FlowLimit":-1}}`, nil},
			{"60 KB remark", bigRemark, nil},
		} {
			t.Run(c.name, func(t *testing.T) { run(t, c, common.NEW_CONF, false) })
		}
	})

	port := func(t *testing.T) string { return fmt.Sprint(reservePort(t)) }

	t.Run("NEW_TASK", func(t *testing.T) {
		for _, c := range []func(t *testing.T) malformedCase{
			func(*testing.T) malformedCase {
				return malformedCase{"truncated object", `{"Mode":"tcp"`, refusedOrClosed}
			},
			func(*testing.T) malformedCase { return malformedCase{"null", `null`, refusedOrClosed} },
			func(*testing.T) malformedCase { return malformedCase{"array", `[]`, refusedOrClosed} },
			func(*testing.T) malformedCase {
				return malformedCase{"Mode of the wrong type", `{"Mode":5}`, refusedOrClosed}
			},
			func(*testing.T) malformedCase {
				return malformedCase{"Ports of the wrong type", `{"Mode":"tcp","Ports":[1]}`, refusedOrClosed}
			},
			func(*testing.T) malformedCase { return malformedCase{"empty object", `{}`, refusedOrClosed} },
			func(t *testing.T) malformedCase {
				return malformedCase{"null Target", fmt.Sprintf(`{"Mode":"tcp","Ports":"%s","Target":null}`, port(t)), nil}
			},
			func(t *testing.T) malformedCase {
				return malformedCase{"empty Target", fmt.Sprintf(`{"Mode":"tcp","Ports":"%s","Target":{}}`, port(t)), nil}
			},
			func(t *testing.T) malformedCase {
				return malformedCase{"blank target lines", fmt.Sprintf(`{"Mode":"tcp","Ports":"%s","Target":{"TargetStr":"\n\r\n\n"}}`, port(t)), nil}
			},
			func(t *testing.T) malformedCase {
				return malformedCase{"missing Target on udp", fmt.Sprintf(`{"Mode":"udp","Ports":"%s"}`, port(t)), nil}
			},
			func(t *testing.T) malformedCase {
				return malformedCase{"missing Target on httpProxy", fmt.Sprintf(`{"Mode":"httpProxy","Ports":"%s"}`, port(t)), nil}
			},
			func(t *testing.T) malformedCase {
				return malformedCase{"missing Target on file", fmt.Sprintf(`{"Mode":"file","Ports":"%s"}`, port(t)), nil}
			},
			func(*testing.T) malformedCase {
				return malformedCase{"secret without password", `{"Mode":"secret"}`, nil}
			},
			func(*testing.T) malformedCase {
				return malformedCase{"p2p without anything", `{"Mode":"p2p","Target":null}`, nil}
			},
			func(t *testing.T) malformedCase {
				return malformedCase{"null Flow and MultiAccount map", fmt.Sprintf(`{"Mode":"tcp","Ports":"%s","Flow":null,"MultiAccount":{"AccountMap":null},"Target":{"TargetStr":"127.0.0.1:1"}}`, port(t)), nil}
			},
			func(t *testing.T) malformedCase {
				// The owner in the payload must be ignored.
				return malformedCase{"forged owner", fmt.Sprintf(`{"Mode":"tcp","Ports":"%s","Client":{"Id":%d,"VerifyKey":"%s"},"Target":{"TargetStr":"127.0.0.1:1"}}`, port(t), secAliceID, e.aliceKey), nil}
			},
			func(t *testing.T) malformedCase {
				return malformedCase{"60 KB target", fmt.Sprintf(`{"Mode":"tcp","Ports":"%s","Target":{"TargetStr":"%s"}}`, port(t), strings.Repeat("a", 60000)), nil}
			},
		} {
			c := c(t)
			t.Run(c.name, func(t *testing.T) { run(t, c, common.NEW_TASK, true) })
		}
	})

	t.Run("NEW_HOST", func(t *testing.T) {
		for _, c := range []malformedCase{
			{"truncated object", `{"Host":"x.example.test"`, refusedOrClosed},
			{"null", `null`, refusedOrClosed},
			{"array", `[]`, refusedOrClosed},
			{"Host of the wrong type", `{"Host":5}`, refusedOrClosed},
			{"Target of the wrong type", `{"Host":"w.example.test","Target":"x"}`, refusedOrClosed},
			{"empty object", `{}`, nil},
			{"empty host name", `{"Host":"","Target":{"TargetStr":"127.0.0.1:1"}}`, nil},
			{"null Target", `{"Host":"n.example.test","Target":null}`, nil},
			{"empty Target", `{"Host":"e.example.test","Target":{}}`, nil},
			{"null Scheme and Location", `{"Host":"s.example.test","Scheme":null,"Location":null,"Target":{"TargetStr":"127.0.0.1:1"}}`, nil},
			{"forged owner", fmt.Sprintf(`{"Host":"f.example.test","Client":{"Id":%d,"VerifyKey":"%s"},"Target":{"TargetStr":"127.0.0.1:1"}}`, secAliceID, e.aliceKey), nil},
			{"60 KB host name", fmt.Sprintf(`{"Host":"%s.example.test","Target":{"TargetStr":"127.0.0.1:1"}}`, strings.Repeat("a", 60000)), nil},
		} {
			t.Run(c.name, func(t *testing.T) { run(t, c, common.NEW_HOST, true) })
		}
	})

	t.Run("requests cut off mid-frame", func(t *testing.T) {
		for _, c := range []struct {
			name  string
			bytes []byte
		}{
			{"flag only", []byte(common.NEW_TASK)},
			{"half a flag", []byte("ta")},
			{"flag and half a length", append([]byte(common.NEW_HOST), 0x10, 0x00)},
			{"length without body", rawFrame(common.NEW_TASK, 100, nil)},
			{"half a body", rawFrame(common.NEW_CONF, 100, []byte(`{"Remark":"x`))},
		} {
			t.Run(c.name, func(t *testing.T) {
				ch, _ := registerAttacker(t, e, "attacker-marker-cut")
				if err := ch.sendRaw(c.bytes); err != nil {
					t.Fatal(err)
				}
				// The server is waiting for the rest; give it time to misbehave.
				if v := ch.verdict(300 * time.Millisecond); v != verdictHung {
					t.Errorf("verdict %q for an unfinished request, want the server to keep waiting", v)
				}
				e.assertAlive(t, "a request cut off mid-frame")
				ch.close()
			})
		}
	})

	t.Run("unknown flag is ignored", func(t *testing.T) {
		ch, _ := registerAttacker(t, e, "attacker-marker-unknown-flag")
		if err := ch.sendRaw([]byte("zzzz")); err != nil {
			t.Fatal(err)
		}
		// The channel must still work after the stray flag.
		if !ch.newHost(hostBody("after-unknown-flag.example.test", e.echoAddr)) {
			t.Error("channel unusable after an unknown flag")
		}
		e.assertIntact(t, "unknown flag")
	})

	e.waitGoroutinesSettle(t, baseGoroutines)
	e.assertNormalClientStillWorks(t)
}
