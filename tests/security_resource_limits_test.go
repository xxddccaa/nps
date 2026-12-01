package tests

import (
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"
)

// maxPortsPerTaskInServer mirrors bridge.maxPortsPerTask: the largest number of
// listeners the server accepts for a single NEW_TASK. A client that may send
// any number of NEW_TASKs makes that bound meaningless unless the total is
// capped too.
const maxPortsPerTaskInServer = 1000

// TestSecurityPublicClientTunnelQuota registers one client over the public key
// and opens one tunnel per request. The client's MaxTunnelNum is 0, which the
// server reads as unlimited.
func TestSecurityPublicClientTunnelQuota(t *testing.T) {
	t.Parallel()
	e := newSecurityEnv(t, securityOptions{})
	ch, _ := registerAttacker(t, e, "attacker-marker-quota")

	accepted, taken := 0, 0
	for i := 0; accepted <= maxPortsPerTaskInServer && taken < 20; i++ {
		port := freePortBelow(t)
		if ch.newTask(e.taskBody(t, "tcp", strconv.Itoa(port), e.echoAddr)) {
			accepted++
			continue
		}
		// nps drops the channel when a port cannot be bound. If something else
		// grabbed the port between the probe and the request (other tests run in
		// parallel on the same host), carry on with a new channel; otherwise the
		// server refused for another reason, which ends the run.
		l, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
		if err == nil {
			l.Close()
			break
		}
		// A new channel registers a new client, so the count starts over.
		taken++
		accepted = 0
		ch, _ = registerAttacker(t, e, "attacker-marker-quota")
	}
	t.Logf("%d tunnels accepted on one config channel", accepted)
	e.assertAlive(t, "opening tunnels one request at a time")
	if d := e.victimDiff(t); d != "" {
		t.Fatalf("existing data changed:%s", d)
	}
	if accepted > maxPortsPerTaskInServer {
		knownDefect(t, "one client registered with the public vkey opened %d tunnels (and as many server listeners) over a single config channel; MaxTunnelNum=0 means unlimited, so the %d-port bound on one request is bypassed by sending several requests",
			accepted, maxPortsPerTaskInServer)
	}
}

// TestSecurityIdleHandshakeIsDropped checks that connections which never finish
// the handshake do not pin server goroutines or descriptors: nps arms a 10 s
// deadline for the handshake and closes them.
func TestSecurityIdleHandshakeIsDropped(t *testing.T) {
	t.Parallel()
	e := newSecurityEnv(t, securityOptions{})
	base := e.goroutines(t)

	const idle = 150
	conns := make([]net.Conn, 0, idle*2)
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()
	for i := 0; i < idle; i++ {
		c, err := net.DialTimeout("tcp", e.bridgeAddr, 3*time.Second)
		if err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		conns = append(conns, c)
		if i%2 == 1 {
			// Half of them stop in the middle of the hello.
			io.WriteString(c, "TST")
		}
	}
	if got := e.goroutines(t); got < base+idle/2 {
		t.Logf("only %d goroutines after %d idle connections (baseline %d); the server may not hold one per connection", got, idle, base)
	}
	if err := bridgeResponsive(e.bridgeAddr); err != nil {
		t.Fatalf("bridge stopped answering new clients while %d connections idle: %v", idle, err)
	}
	e.assertIntact(t, "idle pre-handshake connections")

	// The server closes each one on its own, without any byte from the client.
	var wg sync.WaitGroup
	notClosed := make(chan int, len(conns))
	deadline := time.Now().Add(20 * time.Second)
	for i, c := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.SetReadDeadline(deadline)
			if _, err := c.Read(make([]byte, 1)); err == nil || isTimeout(err) {
				notClosed <- i
			}
		}()
	}
	wg.Wait()
	close(notClosed)
	var stuck []int
	for i := range notClosed {
		stuck = append(stuck, i)
	}
	if len(stuck) > 0 {
		t.Errorf("%d of %d idle pre-handshake connections were still open 20 s later (first: %v)", len(stuck), len(conns), stuck[:min(5, len(stuck))])
	}
	e.waitGoroutinesSettle(t, base)
	e.assertIntact(t, fmt.Sprintf("%d idle connections timed out", len(conns)))
	e.assertNormalClientStillWorks(t)
}

func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}
