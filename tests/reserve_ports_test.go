package tests

import (
	"fmt"
	"net"
	"testing"
)

func TestReservePortsHoldsDistinctPortsUntilRelease(t *testing.T) {
	const n = 32
	ports, release := reservePorts(t, n)
	if len(ports) != n {
		t.Fatalf("got %d ports, want %d", len(ports), n)
	}
	seen := map[int]bool{}
	for _, p := range ports {
		if seen[p] {
			t.Fatalf("port %d was handed out twice", p)
		}
		seen[p] = true
		if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			l.Close()
			t.Fatalf("port %d can be bound while it should still be held", p)
		}
	}
	release()
	release()
	for _, p := range ports {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			t.Fatalf("port %d cannot be bound after release: %v", p, err)
		}
		l.Close()
	}
}
