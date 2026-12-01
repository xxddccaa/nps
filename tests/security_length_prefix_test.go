package tests

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"strings"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/version"
)

func lengthPrefix(n int32) []byte {
	return binary.LittleEndian.AppendUint32(nil, uint32(n))
}

// TestSecurityLengthPrefixes sends frames whose declared length is absurd and
// whose body never arrives. nps must refuse them from the header alone: an
// allocation or a read of the declared size would hang the handler or the host.
func TestSecurityLengthPrefixes(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})
	e.strictPanics = true
	base := e.goroutines(t)

	lengths := map[string]int32{
		"zero": 0, "minus one": -1, "min int32": math.MinInt32,
		"one over the 64 KiB buffer": 64<<10 + 1, "1 MiB": 1 << 20, "1 GiB": 1 << 30, "max int32": math.MaxInt32,
	}
	for _, flag := range []string{common.NEW_CONF, common.NEW_TASK, common.NEW_HOST} {
		for name, n := range lengths {
			t.Run(fmt.Sprintf("%s/%s", flag, name), func(t *testing.T) {
				var ch *configChannel
				if flag == common.NEW_CONF {
					var err error
					if ch, err = openConfigChannel(e.bridgeAddr, e.publicVkey); err != nil {
						t.Fatal(err)
					}
					defer ch.close()
				} else {
					ch, _ = registerAttacker(t, e, "attacker-marker-length")
				}
				// Eight bytes and a little body: far less than declared.
				if err := ch.sendRaw(rawFrame(flag, n, []byte(`{"Mode":"tcp"}`))); err != nil {
					t.Fatal(err)
				}
				if v := ch.verdict(3 * time.Second); v != verdictRefused && v != verdictClosed {
					t.Errorf("verdict %q for declared length %d, want a refusal", v, n)
				}
				if !ch.closedByServer(3 * time.Second) {
					t.Errorf("connection stayed open after declared length %d", n)
				}
				e.assertIntact(t, fmt.Sprintf("%s with declared length %d", flag, n))
			})
		}
	}

	t.Run("a large frame within the limit is still served", func(t *testing.T) {
		ch, err := openConfigChannel(e.bridgeAddr, e.publicVkey)
		if err != nil {
			t.Fatal(err)
		}
		defer ch.close()
		if _, ok := ch.newConf(map[string]any{"Remark": strings.Repeat("A", 30000)}); !ok {
			t.Fatal("a 30 KB NEW_CONF was refused")
		}
		e.assertIntact(t, "30 KB NEW_CONF")
	})

	e.waitGoroutinesSettle(t, base)
	e.assertNormalClientStillWorks(t)
}

// helloBytes is the start of a real npc connection up to the verify digest.
func helloBytes() []byte {
	var b bytes.Buffer
	b.WriteString(common.CONN_TEST)
	for _, v := range []string{version.GetVersion(), version.VERSION} {
		b.Write(lengthPrefix(int32(len(v))))
		b.WriteString(v)
	}
	return b.Bytes()
}

// TestSecurityPreAuthGarbage throws bytes at the bridge port before any
// authentication; nobody holds a key at this stage.
func TestSecurityPreAuthGarbage(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})
	e.strictPanics = true
	base := e.goroutines(t)

	tlsHello := append([]byte{0x16, 0x03, 0x01, 0x02, 0x00, 0x01, 0x00, 0x01, 0xfc, 0x03, 0x03}, bytes.Repeat([]byte{0x42}, 64)...)
	cases := []struct {
		name  string
		bytes []byte
	}{
		{"http request", []byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n")},
		{"tls client hello", tlsHello},
		{"first version length -1", append([]byte(common.CONN_TEST), lengthPrefix(-1)...)},
		{"first version length over 32 KiB", append([]byte(common.CONN_TEST), lengthPrefix(32<<10+1)...)},
		{"first version length max int32", append([]byte(common.CONN_TEST), lengthPrefix(math.MaxInt32)...)},
		{"first version length min int32", append([]byte(common.CONN_TEST), lengthPrefix(math.MinInt32)...)},
		{"second version length max int32", append(append([]byte(common.CONN_TEST), lengthPrefix(3)...), append([]byte("abc"), lengthPrefix(math.MaxInt32)...)...)},
		{"1 MiB of zeros", make([]byte, 1<<20)},
		{"1 MiB of 0xff", bytes.Repeat([]byte{0xff}, 1<<20)},
		{"digest cut short", append(helloBytes(), bytes.Repeat([]byte("a"), 31)...)},
		{"wrong digest", append(helloBytes(), bytes.Repeat([]byte("a"), 32)...)},
		{"digest with NUL bytes", append(helloBytes(), make([]byte, 32)...)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nc, err := net.DialTimeout("tcp", e.bridgeAddr, 3*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer nc.Close()
			nc.SetDeadline(time.Now().Add(5 * time.Second))
			// Large blobs may be cut off by the server's close; that is fine.
			nc.Write(c.bytes)
			e.assertAlive(t, c.name)
			if err := bridgeResponsive(e.bridgeAddr); err != nil {
				t.Fatalf("bridge stopped answering other clients: %v", err)
			}
		})
	}

	// The handshake succeeded with the public key, but the work type is not one
	// nps serves. After the handshake nps clears every read deadline, so such a
	// connection is only closed if nps closes it deliberately.
	for _, wt := range []string{"zzzz", "\x00\xff\x80\x7f", "stus"} {
		t.Run(fmt.Sprintf("unknown work type %q is closed", wt), func(t *testing.T) {
			c, err := bridgeHandshake(e.bridgeAddr, e.publicVkey, wt)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.SetReadDeadline(time.Now().Add(3 * time.Second))
			_, err = c.Read(make([]byte, 1))
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				knownDefect(t, "nps neither serves nor closes a connection that authenticated and then sent work type %q: it was still open 3 s later. Any holder of a valid key can keep sockets open indefinitely", wt)
			}
			e.assertAlive(t, fmt.Sprintf("work type %q", wt))
		})
	}

	// Channel types that make no sense for the shared public key.
	t.Run("public key on main, chan and file channels", func(t *testing.T) {
		for _, wt := range []string{common.WORK_MAIN, common.WORK_CHAN, common.WORK_FILE, common.WORK_REGISTER, common.WORK_STATUS, common.WORK_SECRET, common.WORK_P2P} {
			c, err := bridgeHandshake(e.bridgeAddr, e.publicVkey, wt)
			if err != nil {
				t.Fatalf("%s: %v", wt, err)
			}
			// A short, wrong follow-up where the type expects a key or an hour count.
			c.SetDeadline(time.Now().Add(time.Second))
			c.Write([]byte("short"))
			c.Close()
			e.assertAlive(t, "public key with work type "+wt)
		}
		e.assertIntact(t, "public key on every work type")
	})

	e.waitGoroutinesSettle(t, base)
	e.assertNormalClientStillWorks(t)
}
