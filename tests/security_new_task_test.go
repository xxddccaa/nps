package tests

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// userModes are the tunnel types nps lets a config channel create.
var userModes = []string{"tcp", "udp", "socks5", "httpProxy", "secret", "p2p", "file"}

func isUserMode(mode any) bool {
	for _, m := range userModes {
		if mode == m {
			return true
		}
	}
	return false
}

func (e *securityEnv) taskBody(t *testing.T, mode string, ports string, target string) map[string]any {
	t.Helper()
	body := map[string]any{
		"Mode": mode, "Ports": ports, "ServerIp": "127.0.0.1", "Remark": "attacker-marker-task",
		"Target": map[string]any{"TargetStr": target},
	}
	if mode == "secret" || mode == "p2p" {
		// npc config files give these modes no server port, and their passwords
		// must be unique across all clients.
		body["Ports"] = ""
		body["Password"] = "attacker-" + randomHex(t, 8)
	}
	return body
}

// attackerClientID returns the id nps gave the client registered with vkey.
func attackerClientID(t *testing.T, e *securityEnv, vkey string) int {
	t.Helper()
	row := e.snapshot(t).clientByVkey(vkey)
	if row == nil {
		t.Fatalf("no client with vkey %q is listed", vkey)
	}
	id, _ := row["Id"].(float64)
	return int(id)
}

// assertOnlyUserModes fails if any tunnel of any client has a mode that a
// config channel must not be able to create.
func (e *securityEnv) assertOnlyUserModes(t *testing.T, after string) {
	t.Helper()
	for _, r := range e.snapshot(t).tunnels {
		if !isUserMode(r["Mode"]) {
			t.Fatalf("tunnel %v has mode %q after %s", r["Id"], r["Mode"], after)
		}
	}
}

func TestSecurityNewTaskModes(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})

	// Control: every documented mode is accepted, so the refusals below are
	// caused by the mode string and not by a broken channel or port.
	for _, mode := range userModes {
		t.Run("accepted/"+mode, func(t *testing.T) {
			ch, vkey := registerAttacker(t, e, "attacker-marker-mode-"+mode)
			if !ch.newTask(e.taskBody(t, mode, strconv.Itoa(reservePort(t)), e.echoAddr)) {
				t.Fatalf("mode %q was refused", mode)
			}
			if n := len(e.snapshot(t).tunnelsOf(attackerClientID(t, e, vkey))); n != 1 {
				t.Fatalf("mode %q: client has %d tunnels, want 1", mode, n)
			}
			e.assertIntact(t, "NEW_TASK mode "+mode)
		})
	}

	// secret/p2p tunnels have no server port, so a sender-supplied one is
	// ignored: the task is stored once without a port and nothing listens.
	for _, mode := range []string{"secret", "p2p"} {
		t.Run("port-less/"+mode+" with a server port", func(t *testing.T) {
			ch, vkey := registerAttacker(t, e, "attacker-marker-secret-port")
			body := e.taskBody(t, mode, "", e.echoAddr)
			port := reservePort(t)
			body["Ports"] = strconv.Itoa(port)
			if !ch.newTask(body) {
				t.Fatalf("%s task carrying a server port was refused", mode)
			}
			tunnels := e.snapshot(t).tunnelsOfVkey(vkey)
			if len(tunnels) != 1 || tunnels[0]["Port"] != float64(0) {
				t.Fatalf("%s: want one tunnel without a port, got %v", mode, tunnels)
			}
			if listening(fmt.Sprintf("127.0.0.1:%d", port)) {
				t.Errorf("%s task opened the sender-supplied port %d", mode, port)
			}
			e.assertIntact(t, mode+" task with a server port")
		})
	}

	// webServer and httpHostServer are the internal listeners: starting a second
	// one makes nps exit when its port is taken. tcpTrans is restored from old
	// data files but is not offered to users.
	invalid := []string{
		"", " ", "TCP", "Tcp", "tcp ", " tcp", "tcp\n", "tcp\x00", "udp,tcp", "tcp|udp", "tcp;socks5",
		"tcpTrans", "webServer", "httpHostServer", "http", "https", "httpproxy", "SOCKS5", "p2p\x00x", "file/../../etc",
		"\u0442cp", "t\u200bcp", "mode", "0", "-1", "%s%n", strings.Repeat("a", 70000),
	}
	for i, mode := range invalid {
		name := fmt.Sprintf("refused/%d", i)
		t.Run(name, func(t *testing.T) {
			ch, _ := registerAttacker(t, e, "attacker-marker-badmode")
			if ch.newTask(e.taskBody(t, mode, strconv.Itoa(reservePort(t)), e.echoAddr)) {
				t.Fatalf("mode %.40q was accepted", mode)
			}
			if !ch.closedByServer(bridgeIOTimeout) {
				t.Errorf("channel stayed open after refusing mode %.40q", mode)
			}
			e.assertIntact(t, fmt.Sprintf("NEW_TASK mode %.40q", mode))
			e.assertOnlyUserModes(t, fmt.Sprintf("NEW_TASK mode %.40q", mode))
		})
	}

	e.assertNormalClientStillWorks(t)
}
