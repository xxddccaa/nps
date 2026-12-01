package bridge

import (
	"net"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
)

// typeDeal runs after the handshake has cleared every read deadline, so a work
// type it does not serve must be closed by the server or the socket stays open
// for as long as the peer likes.
func TestTypeDealClosesUnknownWorkType(t *testing.T) {
	tb := newTestBridge(t)
	cl := newDbClient(t, "work-type-vkey", false)
	for _, workType := range []string{"zzzz", "\x00\xff\x80\x7f", common.WORK_STATUS, common.WORK_P2P_SUCCESS} {
		t.Run(workType, func(t *testing.T) {
			server, peer := net.Pipe()
			defer peer.Close()
			go tb.typeDeal(workType, conn.NewConn(server), cl.Id, "")

			_ = peer.SetReadDeadline(time.Now().Add(2 * time.Second))
			if _, err := peer.Read(make([]byte, 1)); err == nil {
				t.Fatal("server wrote data for an unknown work type")
			} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatal("connection with an unknown work type was left open")
			}
		})
	}
}
