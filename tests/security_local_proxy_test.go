package tests

import (
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// askTunnel connects to a server-side tunnel port (waiting for nps to bind it
// after NEW_TASK was acknowledged), sends request and returns whatever comes
// back before the server closes the connection.
func askTunnel(t *testing.T, addr, request string) string {
	t.Helper()
	var c net.Conn
	err := eventually(10*time.Second, func() (err error) {
		c, err = net.DialTimeout("tcp", addr, time.Second)
		return
	})
	if err != nil {
		t.Fatalf("tunnel %s never started listening: %v", addr, err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, request)
	b, _ := io.ReadAll(c)
	return string(b)
}

// requirePortFree fails the test as inconclusive when a refused request used a
// port that something else held: that refusal says nothing about the feature.
func requirePortFree(t *testing.T, port string) {
	t.Helper()
	l, err := net.Listen("tcp", "0.0.0.0:"+port)
	if err != nil {
		t.Fatalf("inconclusive: the request was refused but port %s is not free: %v", port, err)
	}
	l.Close()
}

func TestSecurityNewTaskLocalProxyIgnored(t *testing.T) {
	e := newSecurityEnv(t, securityOptions{})

	// nps.conf enables allow_local_proxy, so only the per-task flag decides
	// whether the server dials from its own network. The fixture test shows an
	// admin-created LocalProxy tunnel reaches the internal service.
	cases := []struct {
		mode    string
		request func(target string) string
	}{
		{"tcp", func(string) string { return "GET / HTTP/1.0\r\n\r\n" }},
		{"httpProxy", func(target string) string {
			return fmt.Sprintf("GET http://%s/ HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", target, target)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			ch, vkey := registerAttacker(t, e, "attacker-marker-localproxy-"+tc.mode)
			listen := fmt.Sprintf("127.0.0.1:%d", reservePort(t))
			_, port, _ := net.SplitHostPort(listen)
			body := e.taskBody(t, tc.mode, port, e.internalAddr)
			body["Target"] = map[string]any{"TargetStr": e.internalAddr, "LocalProxy": true}
			if !ch.newTask(body) {
				// Refusing the request outright is also safe, as long as the
				// refusal was not caused by the port being taken.
				requirePortFree(t, port)
				e.assertIntact(t, "refused LocalProxy task")
				return
			}
			rows := e.snapshot(t).tunnelsOf(attackerClientID(t, e, vkey))
			if len(rows) != 1 {
				t.Fatalf("client has %d tunnels, want 1", len(rows))
			}
			if rows[0]["localProxy"] == true {
				t.Error("the stored tunnel kept LocalProxy=true")
			}
			if got := askTunnel(t, listen, tc.request(e.internalAddr)); strings.Contains(got, e.internalSecret) {
				t.Fatalf("a public-vkey tunnel reached a service on the nps host: %q", got)
			}
			e.assertIntact(t, "LocalProxy "+tc.mode+" task")
		})
	}

	t.Run("multi-port list", func(t *testing.T) {
		// Several ports expand into one tunnel per port and build each Target
		// from TargetAddr in a different branch of the handler.
		ch, vkey := registerAttacker(t, e, "attacker-marker-localproxy-list")
		ports, releasePorts := reservePorts(t, 2)
		first, second := ports[0], ports[1]
		_, internalPort, _ := net.SplitHostPort(e.internalAddr)
		body := e.taskBody(t, "tcp", fmt.Sprintf("%d,%d", first, second), "")
		body["Target"] = map[string]any{"TargetStr": internalPort + "," + internalPort, "LocalProxy": true}
		body["TargetAddr"] = "127.0.0.1"
		releasePorts()
		if !ch.newTask(body) {
			requirePortFree(t, fmt.Sprint(first))
			e.assertIntact(t, "refused multi-port LocalProxy task")
			return
		}
		rows := e.snapshot(t).tunnelsOf(attackerClientID(t, e, vkey))
		if len(rows) != 2 {
			t.Fatalf("client has %d tunnels, want 2", len(rows))
		}
		for _, r := range rows {
			if r["localProxy"] == true {
				t.Errorf("tunnel %v kept LocalProxy=true", r["Id"])
			}
		}
		for _, port := range []int{first, second} {
			if got := askTunnel(t, fmt.Sprintf("127.0.0.1:%d", port), "GET / HTTP/1.0\r\n\r\n"); strings.Contains(got, e.internalSecret) {
				t.Fatalf("tunnel on port %d reached a service on the nps host: %q", port, got)
			}
		}
		e.assertIntact(t, "multi-port LocalProxy task")
	})

	e.assertNormalClientStillWorks(t)
}
