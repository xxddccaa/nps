package tests

import (
	"fmt"
	"strconv"
	"testing"
)

// hostBody is the NEW_HOST payload npc sends for a [host] section.
func hostBody(name, target string) map[string]any {
	return map[string]any{
		"Host": name, "Location": "/", "Scheme": "all", "Remark": "attacker-marker-host",
		"Target": map[string]any{"TargetStr": target},
	}
}

func TestSecurityNewTaskTunnelLimit(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})
	open := func(t *testing.T, key string) *configChannel {
		t.Helper()
		ch, err := openConfigChannel(e.bridgeAddr, key)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(ch.close)
		return ch
	}
	count := func(t *testing.T, clientID int) int {
		t.Helper()
		snap := e.snapshot(t)
		return len(snap.tunnelsOf(clientID)) + countHosts(snap, clientID)
	}

	t.Run("a client already at MaxTunnelNum cannot add a tunnel", func(t *testing.T) {
		// Bob owns one tunnel and one host and his limit is 2.
		ch := open(t, e.bobKey)
		if ch.newTask(e.taskBody(t, "tcp", strconv.Itoa(reservePort(t)), e.echoAddr)) {
			t.Error("tunnel beyond MaxTunnelNum was accepted")
		}
		if !ch.closedByServer(bridgeIOTimeout) {
			t.Error("channel stayed open after the refusal")
		}
		e.assertIntact(t, "NEW_TASK over MaxTunnelNum")
		if n := count(t, secBobID); n != 2 {
			t.Errorf("bob has %d tunnels+hosts, want 2", n)
		}
	})

	t.Run("a client already at MaxTunnelNum cannot add a host", func(t *testing.T) {
		ch := open(t, e.bobKey)
		if ch.newHost(hostBody("bob-extra.example.test", e.echoAddr)) {
			t.Error("host beyond MaxTunnelNum was accepted")
		}
		if !ch.closedByServer(bridgeIOTimeout) {
			t.Error("channel stayed open after the refusal")
		}
		e.assertIntact(t, "NEW_HOST over MaxTunnelNum")
		if got := e.snapshot(t).hostsNamed("bob-extra.example.test"); len(got) != 0 {
			t.Errorf("refused host is listed: %v", got)
		}
	})

	t.Run("a multi-port task cannot overshoot the limit", func(t *testing.T) {
		// Carol's limit is 1. Two ports in one request must stop after the first.
		ch := open(t, e.carolKey)
		ports, releasePorts := reservePorts(t, 2)
		body := e.taskBody(t, "tcp", fmt.Sprintf("%d,%d", ports[0], ports[1]), "")
		body["Target"] = map[string]any{"TargetStr": "1,2"}
		body["TargetAddr"] = "127.0.0.1"
		releasePorts()
		// nps acknowledges every port separately: the first may succeed, the
		// second must not.
		ch.newTask(body)
		ch.arm()
		if ch.c.GetAddStatus() {
			t.Error("the second port of a two-port task was accepted for MaxTunnelNum=1")
		}
		if n := count(t, secCarolID); n > 1 {
			t.Errorf("carol has %d tunnels+hosts with MaxTunnelNum=1", n)
		}
		e.assertIntact(t, "multi-port NEW_TASK over MaxTunnelNum")
	})

	t.Run("tunnels and hosts share one limit", func(t *testing.T) {
		// Carol now holds exactly one tunnel from the previous step.
		if n := count(t, secCarolID); n != 1 {
			t.Fatalf("carol has %d tunnels+hosts, want 1 (limit reached by the previous step)", n)
		}
		ch := open(t, e.carolKey)
		if ch.newHost(hostBody("carol-extra.example.test", e.echoAddr)) {
			t.Error("host accepted although a tunnel already used the whole limit")
		}
		ch = open(t, e.carolKey)
		if ch.newTask(e.taskBody(t, "tcp", strconv.Itoa(reservePort(t)), e.echoAddr)) {
			t.Error("second tunnel accepted for MaxTunnelNum=1")
		}
		if n := count(t, secCarolID); n != 1 {
			t.Errorf("carol has %d tunnels+hosts, want 1", n)
		}
		e.assertIntact(t, "NEW_TASK/NEW_HOST at the limit")
	})

	e.assertNormalClientStillWorks(t)
}

func countHosts(s *securitySnapshot, clientID int) (n int) {
	for _, r := range s.hosts {
		if c, _ := r["clientId"].(float64); int(c) == clientID {
			n++
		}
	}
	return
}
