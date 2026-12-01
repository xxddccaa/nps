package bridge

import (
	"strconv"
	"testing"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/file"
)

func TestConfigChannelRegistersClientHostAndTask(t *testing.T) {
	tb := newTestBridge(t)
	pub := newPubClient(t, "cfg-pub-key-1")
	npc := tb.startConfig(t, true, pub)

	npc.send(common.NEW_CONF, &file.Client{VerifyKey: "cfg-new-vkey-1", Remark: "cfg", Cnf: &file.Config{}})
	npc.mustReply(true)
	if got := npc.readString(len("cfg-new-vkey-1")); got != "cfg-new-vkey-1" {
		t.Fatalf("server echoed vkey %q", got)
	}
	created := clientByVkey("cfg-new-vkey-1")
	if created == nil || !created.NoStore {
		t.Fatalf("config client not stored as temporary: %+v", created)
	}
	t.Cleanup(func() { cleanupClient(created.Id) })

	npc.send(common.NEW_HOST, &file.Host{Host: "cfg1.example.test", Target: &file.Target{TargetStr: "127.0.0.1:80"}})
	npc.mustReply(true)
	if !created.HasHost(&file.Host{Host: "cfg1.example.test", Location: "/"}) {
		t.Fatal("host not attached to the config client")
	}

	port := freePort(t)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(port), Target: &file.Target{TargetStr: "127.0.0.1:22"}})
	npc.mustReply(true)
	opened := tb.waitOpened(t, 1)
	if len(opened) != 1 || opened[0].Port != port || opened[0].Client != created {
		t.Fatalf("opened tasks = %+v", opened)
	}
}

func TestConfigChannelExistingClientAddsTask(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-owner-1", true)
	npc := tb.startConfig(t, false, owner)

	port := freePort(t)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(port), Target: &file.Target{TargetStr: "127.0.0.1:22"}})
	npc.mustReply(true)
	if opened := tb.waitOpened(t, 1); len(opened) != 1 || opened[0].Client != owner {
		t.Fatalf("opened tasks = %+v", opened)
	}
}

func TestConfigChannelRejectsPortTargetCountMismatch(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-owner-2", true)
	npc := tb.startConfig(t, false, owner)

	p := freePort(t)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(p) + "-" + strconv.Itoa(p+1), Target: &file.Target{TargetStr: "22"}})
	npc.mustReply(false)
	if opened := tb.openedTasks(); len(opened) != 0 {
		t.Fatalf("mismatched range opened %d tasks", len(opened))
	}
}
