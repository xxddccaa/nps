package bridge

import (
	"net"
	"strconv"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/file"
)

// With allow_local_proxy off (the default) nps must never dial a link target
// itself: that would let tunnels reach the server's own network.
func TestSendLinkInfoIgnoresLocalProxyWhenDisabled(t *testing.T) {
	if file.GetDb().GetGlobalSettings().AllowLocalProxy {
		t.Fatal("test expects allow_local_proxy to default to false")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan struct{}, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			accepted <- struct{}{}
			c.Close()
		}
	}()
	tb := newTestBridge(t)
	link := conn.NewLink(common.CONN_TCP, l.Addr().String(), false, false, "1.2.3.4:5", true, "")
	if c, err := tb.SendLinkInfo(-424242, link, nil); err == nil {
		c.Close()
		t.Fatal("SendLinkInfo dialled the target from the server")
	}
	select {
	case <-accepted:
		t.Fatal("server-side connection reached the local listener")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestConfigChannelDropsLocalProxy(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-local-proxy", true)
	npc := tb.startConfig(t, false, owner)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "socks5", Ports: strconv.Itoa(freePort(t)), Target: &file.Target{LocalProxy: true}})
	npc.mustReply(true)
	npc.send(common.NEW_HOST, &file.Host{Host: "lp.example.test", Target: &file.Target{TargetStr: "127.0.0.1:80", LocalProxy: true}})
	npc.mustReply(true)
	opened := tb.waitOpened(t, 1)
	if len(opened) != 1 || opened[0].Target.LocalProxy {
		t.Fatalf("task kept LocalProxy: %+v", opened)
	}
	file.GetDb().JsonDb.Hosts.Range(func(_, v interface{}) bool {
		if h := v.(*file.Host); h.Host == "lp.example.test" && h.Target.LocalProxy {
			t.Error("host kept LocalProxy")
		}
		return true
	})
}
