package bridge

import (
	"io"
	"net"
	"strconv"
	"strings"
	"testing"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/file"
)

const xss = `<img src=x onerror=alert(1)>`

// The admin lists render stored fields by string concatenation and rely on
// web input being HTML-escaped before it is stored. Data arriving through the
// bridge skipped that step, so any vkey holder could run script in the admin's
// browser.
func TestConfigChannelStoresEscapedText(t *testing.T) {
	tb := newTestBridge(t)
	pub := newPubClient(t, "xss-pub-key")
	npc := tb.startConfig(t, true, pub)
	created := npc.registerClient(&file.Client{Remark: xss, WebUserName: xss, WebPassword: "p&w", Cnf: &file.Config{U: xss, P: xss}})
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "secret", Remark: xss, Password: "pw-" + xss, Target: &file.Target{TargetStr: xss}})
	npc.mustReply(true)
	npc.send(common.NEW_HOST, &file.Host{Host: "xss.cfg.test", Location: "/" + xss, Remark: xss, HeaderChange: xss, HostChange: xss, Target: &file.Target{TargetStr: xss}})
	npc.mustReply(true)

	check := func(what, v string) {
		if strings.ContainsAny(v, "<>") {
			t.Errorf("%s stored unescaped: %q", what, v)
		}
	}
	check("client remark", created.Remark)
	check("client web user", created.WebUserName)
	check("client basic user", created.Cnf.U)
	opened := tb.waitOpened(t, 1)
	if len(opened) != 1 {
		t.Fatalf("task not opened: %d", len(opened))
	}
	check("task remark", opened[0].Remark)
	check("task target", opened[0].Target.TargetStr)
	check("task password", opened[0].Password)
	file.GetDb().JsonDb.Hosts.Range(func(_, v interface{}) bool {
		if h := v.(*file.Host); h.Host == "xss.cfg.test" {
			check("host remark", h.Remark)
			check("host location", h.Location)
			check("host header", h.HeaderChange)
			check("host target", h.Target.TargetStr)
		}
		return true
	})
}

func TestReportedLocalAddrIsEscaped(t *testing.T) {
	tb := newTestBridge(t)
	cl := newDbClient(t, "xss-local-addr", false)
	srv, cli := net.Pipe()
	defer cli.Close()
	go func() {
		b := make([]byte, len(common.REPORT_LOCAL_IP))
		if _, err := io.ReadFull(cli, b); err == nil {
			conn.NewConn(cli).WriteLenContent([]byte(xss))
		}
	}()
	tb.requestClientLocalAddr(cl.Id, conn.NewConn(srv))
	if strings.ContainsAny(cl.LocalAddr, "<>") || cl.LocalAddr == "" {
		t.Fatalf("local addr stored as %q", cl.LocalAddr)
	}
}

var _ = strconv.Itoa
