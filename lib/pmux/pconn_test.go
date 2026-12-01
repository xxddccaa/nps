package pmux

import (
	"io"
	"net"
	"testing"
)

// The port multiplexer replays the bytes it peeked to detect the protocol. A
// reader with a buffer smaller than that prefix used to get its start again
// on every call ("abcdef" read 2 bytes at a time came back as "ababef").
func TestPortConnReplaysPrefixInSmallReads(t *testing.T) {
	for _, size := range []int{1, 2, 3, 4, 7, 64} {
		cli, srv := net.Pipe()
		go func() { cli.Write([]byte("ghi")); cli.Close() }()
		pc := newPortConn(srv, []byte("abcdef"), true)
		var got []byte
		buf := make([]byte, size)
		for {
			n, err := pc.Read(buf)
			got = append(got, buf[:n]...)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if string(got) != "abcdefghi" {
			t.Errorf("buffer %d: read %q, want abcdefghi", size, got)
		}
	}
}
