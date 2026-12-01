package bridge

import (
	"math"
	"testing"
	"time"
)

// ip_limit registrations used to be global: any vkey (even the public one)
// could register its IP and reach every client's tunnels.
func TestIpRegistrationScope(t *testing.T) {
	tb := newTestBridge(t)
	const a, b = 101, 102

	tb.registerIp(a, false, "10.0.0.1", 2)
	if !tb.ipAllowed(a, "10.0.0.1") {
		t.Error("client registration does not open its own tunnels")
	}
	if tb.ipAllowed(b, "10.0.0.1") {
		t.Error("client A's registration opened client B's tunnels")
	}

	tb.registerIp(a, true, "10.0.0.2", 2) // public vkey: documented as global
	if !tb.ipAllowed(b, "10.0.0.2") {
		t.Error("public-vkey registration is not global")
	}

	tb.AllowIp("10.0.0.3", 0, time.Now().Add(time.Hour)) // admin web login
	if !tb.ipAllowed(a, "10.0.0.3") || !tb.ipAllowed(b, "10.0.0.3") {
		t.Error("admin login registration is not global")
	}

	tb.registerIp(a, false, "10.0.0.4", -1)
	if tb.ipAllowed(a, "10.0.0.4") {
		t.Error("expired registration still allowed")
	}

	// time.Duration(hours)*time.Hour overflows for huge values and used to
	// produce an already-expired registration.
	tb.registerIp(a, false, "10.0.0.5", math.MaxInt32)
	if !tb.ipAllowed(a, "10.0.0.5") {
		t.Error("long registration overflowed into the past")
	}
}
