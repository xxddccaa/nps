package proxy

import (
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
)

// TestHandleP2PConcurrent 覆盖 #227：P2P 报文由独立协程处理，
// handleP2P 并发读写 s.p2p 时不能触发 concurrent map writes / data race。
func TestHandleP2PConcurrent(t *testing.T) {
	listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	server := NewP2PServer(0)
	server.listener = listener

	addr, err := net.ResolveUDPAddr("udp", "127.0.0.1:23456")
	if err != nil {
		t.Fatal(err)
	}

	const count = 100
	var wg sync.WaitGroup

	// provider 先上线，避免 visitor 走 20 秒的等待分支
	for i := 0; i < count; i++ {
		key := "key" + strconv.Itoa(i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			server.handleP2P(addr, key+common.CONN_DATA_SEQ+common.WORK_P2P_PROVIDER)
		}()
	}
	wg.Wait()

	for i := 0; i < count; i++ {
		key := "key" + strconv.Itoa(i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			server.handleP2P(addr, key+common.CONN_DATA_SEQ+common.WORK_P2P_VISITOR)
		}()
	}
	wg.Wait()

	server.mu.Lock()
	left := len(server.p2p)
	server.mu.Unlock()
	if left != 0 {
		t.Fatalf("expected all p2p pairs to be cleaned up, got %d left", left)
	}
}

func TestHandleP2PIgnoresMalformedPacket(t *testing.T) {
	server := NewP2PServer(0)
	addr, err := net.ResolveUDPAddr("udp", "127.0.0.1:23457")
	if err != nil {
		t.Fatal(err)
	}
	server.handleP2P(addr, "no-separator")
	if len(server.p2p) != 0 {
		t.Fatalf("malformed packet should be ignored")
	}
}

// Provider entries were only removed when a matching visitor showed up, so
// unauthenticated packets with random keys grew the table without bound.
func TestP2PTableIsBounded(t *testing.T) {
	old := p2pMaxEntries
	p2pMaxEntries = 50
	defer func() { p2pMaxEntries = old }()
	server := NewP2PServer(0)
	addr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 23458}
	for i := 0; i < 500; i++ {
		server.handleP2P(addr, "flood"+strconv.Itoa(i)+common.CONN_DATA_SEQ+common.WORK_P2P_PROVIDER)
	}
	server.mu.Lock()
	n := len(server.p2p)
	server.mu.Unlock()
	if n > p2pMaxEntries {
		t.Fatalf("p2p table grew to %d entries, cap %d", n, p2pMaxEntries)
	}
}

func TestP2PExpiredProvidersMakeRoom(t *testing.T) {
	old := p2pMaxEntries
	p2pMaxEntries = 10
	defer func() { p2pMaxEntries = old }()
	server := NewP2PServer(0)
	addr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 23459}
	for i := 0; i < p2pMaxEntries; i++ {
		server.handleP2P(addr, "stale"+strconv.Itoa(i)+common.CONN_DATA_SEQ+common.WORK_P2P_PROVIDER)
	}
	server.mu.Lock()
	for _, v := range server.p2p {
		v.updated = time.Now().Add(-2 * p2pEntryTTL)
	}
	server.mu.Unlock()
	server.handleP2P(addr, "fresh"+common.CONN_DATA_SEQ+common.WORK_P2P_PROVIDER)
	server.mu.Lock()
	_, fresh := server.p2p["fresh"]
	n := len(server.p2p)
	server.mu.Unlock()
	if !fresh || n != 1 {
		t.Fatalf("fresh provider stored=%v, table size %d; want stale entries swept", fresh, n)
	}
}

// Every visitor packet used to start its own 20-second waiter.
func TestP2PSingleWaiterPerKey(t *testing.T) {
	listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := NewP2PServer(0)
	server.listener = listener
	visitor := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 23460}
	go server.handleP2P(visitor, "wait"+common.CONN_DATA_SEQ+common.WORK_P2P_VISITOR)
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	server.handleP2P(visitor, "wait"+common.CONN_DATA_SEQ+common.WORK_P2P_VISITOR)
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("second visitor packet for the same key started another waiter")
	}
	server.handleP2P(&net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 23461}, "wait"+common.CONN_DATA_SEQ+common.WORK_P2P_PROVIDER)
	deadline := time.Now().Add(3 * time.Second)
	for {
		server.mu.Lock()
		_, pending := server.p2p["wait"]
		server.mu.Unlock()
		if !pending {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("waiter did not pair with the provider")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
