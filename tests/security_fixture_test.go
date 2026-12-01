package tests

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// TestSecurityFixture proves the harness itself: the seeded records load, the
// victim's npc forwards traffic, and the two kinds of probes used by the
// attack tests (snapshot diff and tunnel traffic) can see a change.
func TestSecurityFixture(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})
	snap := e.snapshot(t)
	if len(snap.clients) != 3 {
		t.Fatalf("want 3 visible clients (public client hidden), got %d: %v", len(snap.clients), snap.clients)
	}
	if got := len(snap.tunnelsOf(secAliceID)); got != 3 {
		t.Fatalf("alice has %d tunnels, want 3", got)
	}
	if got := len(snap.hostsNamed(secAliceHost)); got != 1 {
		t.Fatalf("alice host rows: %d", got)
	}
	if len(e.baseline) != 2+4+2 {
		t.Fatalf("baseline has %d records: %v", len(e.baseline), e.baseline)
	}
	// Twice: the check sends traffic itself and must not disturb what it compares.
	e.assertIntact(t, "startup")
	e.assertIntact(t, "startup (second pass)")

	// Control for the LocalProxy tests: an admin-made LocalProxy tunnel does
	// reach the nps host's own network, so a leaked secret there is detectable.
	c, err := net.DialTimeout("tcp", e.aliceLocal, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "GET / HTTP/1.0\r\n\r\n")
	b, _ := io.ReadAll(c)
	if !strings.Contains(string(b), e.internalSecret) {
		t.Fatalf("admin LocalProxy tunnel did not reach the internal service: %q", b)
	}

	// The probe must notice tampering: a changed seed file would diverge.
	tampered := map[string]string{}
	for k, v := range e.baseline {
		tampered[k] = v
	}
	tampered["client/1"] += "x"
	if diffState(e.baseline, tampered) == "" {
		t.Fatal("diffState cannot see a change")
	}
}
