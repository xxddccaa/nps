package server

import (
	"os"
	"path/filepath"
	"testing"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/file"
	"github.com/astaxie/beego"
	"github.com/astaxie/beego/logs"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nps-server-test")
	if err != nil {
		panic(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "conf"), 0700); err != nil {
		panic(err)
	}
	// Empty proxy ports keep an accidentally started httpHostServer from binding.
	conf := "public_vkey=\nhttp_proxy_port=\nhttps_proxy_port=\nallow_ports=\n"
	confPath := filepath.Join(dir, "conf", "nps.conf")
	if err := os.WriteFile(confPath, []byte(conf), 0600); err != nil {
		panic(err)
	}
	common.ConfPath = dir
	if err := beego.LoadAppConfig("ini", confPath); err != nil {
		panic(err)
	}
	logs.SetLevel(logs.LevelEmergency)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// A stored internal-mode task would otherwise be started at every boot; with a
// real http_proxy_port that second http server makes nps os.Exit.
func TestInitFromCsvSkipsInternalModeTasks(t *testing.T) {
	cl := file.NewClient("restore-vkey-1", false, false)
	if err := file.GetDb().NewClient(cl); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.GetDb().DelClient(cl.Id) })
	// webServer is covered by file.IsUserTunnelMode: restoring it blocks
	// forever when web_port is unset, which would hang this test.
	tl := &file.Tunnel{Id: -1000, Mode: "httpHostServer", Status: true, Client: cl, Flow: &file.Flow{}, Target: &file.Target{}}
	file.GetDb().JsonDb.Tasks.Store(tl.Id, tl)
	t.Cleanup(func() { file.GetDb().JsonDb.Tasks.Delete(tl.Id); RunList.Delete(tl.Id) })
	InitFromCsv()
	if _, started := RunList.Load(tl.Id); started {
		t.Fatal("stored httpHostServer task was started")
	}
}
