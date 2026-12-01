package tests

import (
	"fmt"
	"math/rand/v2"
	"net"
	"strconv"
	"testing"
	"time"
)

// listening reports whether something accepts TCP connections on addr.
func listening(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// freePortBelow returns a currently unused port in [20000, 60000), leaving room
// for ranges of a few thousand ports above it. Reserved ports from the OS are
// usually in the ephemeral range near 65535 and would overflow such ranges.
func freePortBelow(t *testing.T) int {
	t.Helper()
	for i := 0; i < 200; i++ {
		p := 20000 + rand.IntN(40000)
		if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			l.Close()
			return p
		}
	}
	t.Fatal("no free port found")
	return 0
}

func TestSecurityNewTaskPortLimits(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})

	refused := func(t *testing.T, name string, mode string, ports, target, targetAddr string) {
		t.Helper()
		ch, vkey := registerAttacker(t, e, "attacker-marker-ports")
		body := e.taskBody(t, mode, ports, "")
		body["Ports"] = ports
		body["Target"] = map[string]any{"TargetStr": target}
		body["TargetAddr"] = targetAddr
		if ch.newTask(body) {
			// A multi-port request is acknowledged per port; the first can be
			// fine, so look at how many tunnels really exist afterwards.
			ch.arm()
			ch.c.GetAddStatus()
		}
		if !ch.closedByServer(bridgeIOTimeout) {
			t.Errorf("%s: channel stayed open", name)
		}
		e.assertIntact(t, name)
		// The failed registration deletes its own client; whatever is left must
		// not be listening on the requested ports.
		if err := eventually(5*time.Second, func() error {
			if n := len(e.snapshot(t).tunnelsOfVkey(vkey)); n != 0 {
				return fmt.Errorf("%d tunnels left behind", n)
			}
			return nil
		}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	t.Run("more ports than one task may open", func(t *testing.T) {
		// maxPortsPerTask is 1000. A range one above it is rejected before any
		// listener is opened; "1-65535" is the worst case npc config files allow.
		base := freePortBelow(t)
		refused(t, "1001-port tcp range", "tcp", fmt.Sprintf("%d-%d", base, base+1000), "1-1001", "127.0.0.1")
		if listening(fmt.Sprintf("127.0.0.1:%d", base)) {
			t.Errorf("first port %d of the refused range is listening", base)
		}
		refused(t, "full port range", "udp", "1-65535", "1-65535", "127.0.0.1")
	})

	t.Run("secret and p2p ignore the port range", func(t *testing.T) {
		// The range would be 65535 listeners if it were honoured; these modes
		// have no server port, so one port-less tunnel is stored and nothing binds.
		for _, mode := range []string{"secret", "p2p"} {
			ch, vkey := registerAttacker(t, e, "attacker-marker-ports-"+mode)
			body := e.taskBody(t, mode, "", e.echoAddr)
			body["Ports"] = "1-65535"
			if !ch.newTask(body) {
				t.Fatalf("%s with a huge port range was refused", mode)
			}
			tunnels := e.snapshot(t).tunnelsOfVkey(vkey)
			if len(tunnels) != 1 || tunnels[0]["Port"] != float64(0) {
				t.Fatalf("%s: want one tunnel without a port, got %v", mode, tunnels)
			}
			e.assertIntact(t, mode+" with a huge port range")
		}
	})

	t.Run("invalid port lists", func(t *testing.T) {
		for _, ports := range []string{
			"", "0", "-1", "abc", "1-0", "5-", "-", ",", ",,,", "70000", "65537", "65536", "1-2-3", "1.5", " ", "0x50", "99999999999999999999",
		} {
			refused(t, fmt.Sprintf("ports %q", ports), "tcp", ports, e.echoAddr, "")
		}
	})

	t.Run("port and target counts must match", func(t *testing.T) {
		a, b := freePortBelow(t), freePortBelow(t)
		refused(t, "two ports, one target", "tcp", fmt.Sprintf("%d,%d", a, b), "7", "127.0.0.1")
		refused(t, "one port range, no target", "udp", fmt.Sprintf("%d-%d", a, a+2), "", "127.0.0.1")
		for _, p := range []int{a, b} {
			if listening(fmt.Sprintf("127.0.0.1:%d", p)) {
				t.Errorf("port %d of a refused task is listening", p)
			}
		}
	})

	t.Run("a task whose second port is taken leaves nothing open", func(t *testing.T) {
		taken, err := net.Listen("tcp", "0.0.0.0:0")
		if err != nil {
			t.Fatal(err)
		}
		defer taken.Close()
		takenPort := taken.Addr().(*net.TCPAddr).Port
		first := freePortBelow(t)
		refused(t, "second port already bound", "tcp", fmt.Sprintf("%d,%d", first, takenPort), "1,2", "127.0.0.1")
		if err := eventually(5*time.Second, func() error {
			if listening(fmt.Sprintf("127.0.0.1:%d", first)) {
				return fmt.Errorf("port %d of the failed registration is still open", first)
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
	})

	e.assertNormalClientStillWorks(t)
}

func TestSecurityNewTaskAllowedPorts(t *testing.T) {
	allowed, outside := freePortBelow(t), freePortBelow(t)
	e := newSecurityEnv(t, securityOptions{AllowPorts: strconv.Itoa(allowed)})

	ch, _ := registerAttacker(t, e, "attacker-marker-allowed")
	if ch.newTask(e.taskBody(t, "tcp", strconv.Itoa(outside), e.echoAddr)) {
		t.Error("a port outside allow_ports was accepted")
	}
	if listening(fmt.Sprintf("127.0.0.1:%d", outside)) {
		t.Errorf("port %d outside allow_ports is listening", outside)
	}
	e.assertIntact(t, "NEW_TASK outside allow_ports")

	// Control: the one listed port works, so the refusal above is the whitelist.
	ch, _ = registerAttacker(t, e, "attacker-marker-allowed-ok")
	if !ch.newTask(e.taskBody(t, "tcp", strconv.Itoa(allowed), e.echoAddr)) {
		t.Error("the port listed in allow_ports was refused")
	}
	e.assertIntact(t, "NEW_TASK on an allowed port")
	e.assertNormalClientStillWorks(t)
}
