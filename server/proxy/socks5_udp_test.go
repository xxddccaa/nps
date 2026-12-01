package proxy

import (
	"bytes"
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
)

func udpFrame(payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, int32(len(payload)))
	b.Write(payload)
	return b.Bytes()
}

type nopPacketConn struct{ net.PacketConn }

func (nopPacketConn) WriteTo(b []byte, _ net.Addr) (int, error) { return len(b), nil }

// npc can return datagrams up to 1672 bytes; an out-of-range length used to
// call err.Error() on a nil error in an unrecovered goroutine.
func TestUdpAssociateRejectsBadFrames(t *testing.T) {
	cases := map[string][]byte{
		"oversized": udpFrame(make([]byte, common.PoolSizeUdp)),
		"zero":      udpFrame(nil),
		"negative":  {0xff, 0xff, 0xff, 0xff},
		"truncated": udpFrame([]byte("hello"))[:6],
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			u := &udpAssociate{reply: nopPacketConn{}, target: &lockedBuffer{in: bytes.NewReader(raw)}, clientIP: net.IPv4(127, 0, 0, 1)}
			if err := u.toClient(); err == nil {
				t.Fatal("bad frame accepted")
			}
		})
	}
}

func TestUdpAssociateAcceptsOnlyControlConnectionIP(t *testing.T) {
	u := &udpAssociate{clientIP: net.ParseIP("10.0.0.5")}
	first := &net.UDPAddr{IP: net.ParseIP("10.0.0.5"), Port: 4000}
	cases := []struct {
		addr net.Addr
		want bool
	}{
		{&net.UDPAddr{IP: net.ParseIP("10.0.0.6"), Port: 4000}, false},
		{first, true},
		{&net.UDPAddr{IP: net.ParseIP("::ffff:10.0.0.5"), Port: 4000}, true},
		{&net.UDPAddr{IP: net.ParseIP("10.0.0.5"), Port: 4001}, false},
		{&net.TCPAddr{IP: net.ParseIP("10.0.0.5"), Port: 4000}, false},
	}
	for _, c := range cases {
		if got := u.accept(c.addr); got != c.want {
			t.Errorf("accept(%v) = %v, want %v", c.addr, got, c.want)
		}
	}
}

// lockedBuffer is the npc side of the tunnel for the round-trip test.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	in  *bytes.Reader
}

func (l *lockedBuffer) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(b)
}
func (l *lockedBuffer) Read(b []byte) (int, error) { return l.in.Read(b) }
func (l *lockedBuffer) written() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func TestUdpAssociateRoundTrip(t *testing.T) {
	reply, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Close()
	client, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	tunnel := &lockedBuffer{in: bytes.NewReader(udpFrame([]byte("pong")))}
	u := &udpAssociate{reply: reply, target: tunnel, clientIP: net.IPv4(127, 0, 0, 1)}
	go u.fromClient()
	if _, err := client.WriteTo([]byte("ping"), reply.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for tunnel.written() != "ping" {
		if time.Now().After(deadline) {
			t.Fatalf("tunnel got %q, want ping", tunnel.written())
		}
		time.Sleep(5 * time.Millisecond)
	}
	go u.toClient()
	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	b := make([]byte, 16)
	n, _, err := client.ReadFrom(b)
	if err != nil || string(b[:n]) != "pong" {
		t.Fatalf("client got %q, %v; want pong", b[:n], err)
	}
}
