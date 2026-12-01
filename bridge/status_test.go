package bridge

import (
	"encoding/binary"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/file"
)

// `npc status` lists the client's running tunnels. The bridge used to receive
// the server's run list by value, i.e. an empty copy taken at startup, so it
// never reported anything as running.
func TestStatusReportsRunningTunnels(t *testing.T) {
	runList := &sync.Map{}
	tb := newTestBridgeWithRunList(t, runList)
	owner := newDbClient(t, "status-vkey-1", true)
	tl := &file.Tunnel{Mode: "tcp", Port: freePort(t), Remark: "running-one", Client: owner, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "22"}}
	if err := file.GetDb().NewTask(tl); err != nil {
		t.Fatal(err)
	}
	runList.Store(tl.Id, nil) // what server.AddTask does after the bridge exists

	npc := tb.startConfig(t, false, owner)
	_ = npc.raw.SetWriteDeadline(time.Now().Add(2 * time.Second))
	npc.raw.Write([]byte(common.WORK_STATUS))
	npc.raw.Write([]byte(crypt.Md5(owner.VerifyKey)))
	_ = npc.raw.SetReadDeadline(time.Now().Add(2 * time.Second))
	var l int32
	if err := binary.Read(npc.raw, binary.LittleEndian, &l); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, l)
	if _, err := io.ReadFull(npc.raw, b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "running-one") {
		t.Fatalf("status = %q, want the running tunnel", b)
	}
}
