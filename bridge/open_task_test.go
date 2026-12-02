package bridge

import (
	"errors"
	"net"
	"strconv"
	"testing"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/file"
)

func tasksOnPort(port int) int {
	n := 0
	file.GetDb().JsonDb.Tasks.Range(func(_, v interface{}) bool {
		if v.(*file.Tunnel).Port == port {
			n++
		}
		return true
	})
	return n
}

// The server starts listeners asynchronously behind OpenTask; npc used to get
// add-ok and keep a stored task even when the listener could not be bound.
func TestConfigChannelReportsListenerStartFailure(t *testing.T) {
	tb := newTestBridge(t)
	tb.mu.Lock()
	tb.openErr = errors.New("listen tcp 203.0.113.1:1: bind: can't assign requested address")
	tb.mu.Unlock()
	owner := newDbClient(t, "cfg-bindfail-1", true)
	npc := tb.startConfig(t, false, owner)

	port := freePort(t)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(port), ServerIp: "203.0.113.1", Target: &file.Target{TargetStr: "127.0.0.1:22"}})
	npc.mustReply(false)
	if n := tasksOnPort(port); n != 0 {
		t.Fatalf("failed start left %d stored task(s)", n)
	}
	if owner.GetTunnelNum() != 0 {
		t.Fatalf("owner still has %d tunnel(s)", owner.GetTunnelNum())
	}
}

func TestConfigChannelOccupiedPortLeavesNoStoredTask(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-bindfail-2", true)
	npc := tb.startConfig(t, false, owner)

	l, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(port), Target: &file.Target{TargetStr: "127.0.0.1:22"}})
	npc.mustReply(false)
	if n := tasksOnPort(port); n != 0 {
		t.Fatalf("rejected task left %d stored task(s)", n)
	}
	if opened := tb.openedTasks(); len(opened) != 0 {
		t.Fatalf("occupied port was handed to the server: %+v", opened)
	}
}
