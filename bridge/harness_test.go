package bridge

import (
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/file"
	"github.com/astaxie/beego"
	"github.com/astaxie/beego/logs"
)

const testConf = `appname = nps
runmode = pro
public_vkey=
allow_ports=
bridge_port=0
`

// TestMain points the process-wide file DB and beego config at a throwaway
// directory so config-channel tests never touch the repository's conf/.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nps-bridge-test")
	if err != nil {
		panic(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "conf"), 0700); err != nil {
		panic(err)
	}
	confPath := filepath.Join(dir, "conf", "nps.conf")
	if err := os.WriteFile(confPath, []byte(testConf), 0600); err != nil {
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

// testBridge is a Bridge whose task channels are drained into opened, as
// server.DealBridgeTask would do.
type testBridge struct {
	*Bridge
	mu     sync.Mutex
	opened []*file.Tunnel
	// openErr, when set, is the start result reported for every opened task.
	openErr error
}

func newTestBridge(t *testing.T) *testBridge {
	t.Helper()
	return newTestBridgeWithRunList(t, &sync.Map{})
}

func newTestBridgeWithRunList(t *testing.T, runList *sync.Map) *testBridge {
	t.Helper()
	tb := &testBridge{Bridge: NewTunnel(0, "tcp", runList, 60)}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case req := <-tb.OpenTask:
				tb.mu.Lock()
				tb.opened = append(tb.opened, req.Task)
				err := tb.openErr
				tb.mu.Unlock()
				req.Result <- err
			case <-tb.CloseTask:
			case <-tb.CloseClient:
			case <-tb.SecretChan:
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(func() { close(stop) })
	return tb
}

func (tb *testBridge) openedTasks() []*file.Tunnel {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	return append([]*file.Tunnel(nil), tb.opened...)
}

// waitOpened waits for n tasks: the server replies add-ok right after handing
// a task to OpenTask, so the drain goroutine may record it slightly later.
func (tb *testBridge) waitOpened(t *testing.T, n int) []*file.Tunnel {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		got := tb.openedTasks()
		if len(got) >= n || time.Now().After(deadline) {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// fakeNpc drives Bridge.getConfig over an in-memory pipe the way npc's
// config-file mode does.
type fakeNpc struct {
	t    *testing.T
	raw  net.Conn
	c    *conn.Conn
	done chan struct{}
	pan  interface{}
}

func (tb *testBridge) startConfig(t *testing.T, isPub bool, client *file.Client) *fakeNpc {
	t.Helper()
	cli, srv := net.Pipe()
	f := &fakeNpc{t: t, raw: cli, c: conn.NewConn(cli), done: make(chan struct{})}
	go func() {
		defer close(f.done)
		defer func() { f.pan = recover() }()
		tb.getConfig(conn.NewConn(srv), isPub, client)
	}()
	t.Cleanup(func() {
		cli.Close()
		f.wait()
	})
	return f
}

// wait returns once getConfig has exited and fails the test if it panicked;
// an unrecovered panic there would kill the whole nps process.
func (f *fakeNpc) wait() {
	f.t.Helper()
	select {
	case <-f.done:
	case <-time.After(5 * time.Second):
		f.t.Fatal("getConfig did not exit")
	}
	if f.pan != nil {
		f.t.Fatalf("getConfig panicked: %v", f.pan)
	}
}

func (f *fakeNpc) send(flag string, v interface{}) {
	f.t.Helper()
	_ = f.raw.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := f.c.SendInfo(v, flag); err != nil {
		f.t.Fatalf("send %s: %v", flag, err)
	}
}

// sendRaw writes an arbitrary frame (4-byte flag, int32 length, body), used to
// feed malformed payloads. Write errors are ignored because the server may
// legitimately hang up first.
func (f *fakeNpc) sendRaw(flag string, length int32, body []byte) {
	_ = f.raw.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, _ = f.raw.Write([]byte(flag))
	_ = binary.Write(f.raw, binary.LittleEndian, length)
	if len(body) > 0 {
		_, _ = f.raw.Write(body)
	}
}

// reply reads the server's add-ok/add-fail byte; ok is false on fail or EOF.
func (f *fakeNpc) reply() (ok bool, err error) {
	_ = f.raw.SetReadDeadline(time.Now().Add(5 * time.Second))
	err = binary.Read(f.raw, binary.LittleEndian, &ok)
	return ok, err
}

func (f *fakeNpc) mustReply(want bool) {
	f.t.Helper()
	ok, err := f.reply()
	if err != nil {
		f.t.Fatalf("read reply: %v", err)
	}
	if ok != want {
		f.t.Fatalf("reply = %v, want %v", ok, want)
	}
}

func (f *fakeNpc) readString(n int) string {
	f.t.Helper()
	_ = f.raw.SetReadDeadline(time.Now().Add(5 * time.Second))
	b := make([]byte, n)
	if _, err := io.ReadFull(f.raw, b); err != nil {
		f.t.Fatalf("read %d bytes: %v", n, err)
	}
	return string(b)
}

// newDbClient stores a client and removes it, with its tasks and hosts, after the test.
func newDbClient(t *testing.T, vkey string, configConnAllow bool) *file.Client {
	t.Helper()
	c := file.NewClient(vkey, false, false)
	c.ConfigConnAllow = configConnAllow
	if err := file.GetDb().NewClient(c); err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { cleanupClient(c.Id) })
	return c
}

func newPubClient(t *testing.T, vkey string) *file.Client {
	t.Helper()
	c := file.NewClient(vkey, true, true)
	if err := file.GetDb().NewClient(c); err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { cleanupClient(c.Id) })
	return c
}

func cleanupClient(id int) {
	db := file.GetDb()
	db.JsonDb.Tasks.Range(func(k, v interface{}) bool {
		if v.(*file.Tunnel).Client != nil && v.(*file.Tunnel).Client.Id == id {
			db.JsonDb.Tasks.Delete(k)
		}
		return true
	})
	db.JsonDb.Hosts.Range(func(k, v interface{}) bool {
		if v.(*file.Host).Client != nil && v.(*file.Host).Client.Id == id {
			db.JsonDb.Hosts.Delete(k)
		}
		return true
	})
	_ = db.DelClient(id)
}

// registerClient performs npc's NEW_CONF step: npc reads back a 16-byte vkey
// (client/control.go) and uses it for the rest of the session.
func (f *fakeNpc) registerClient(in *file.Client) *file.Client {
	f.t.Helper()
	f.send(common.NEW_CONF, in)
	f.mustReply(true)
	vkey := f.readString(16)
	c := clientByVkey(vkey)
	if c == nil {
		f.t.Fatalf("no client stored for returned vkey %q", vkey)
	}
	f.t.Cleanup(func() { cleanupClient(c.Id) })
	return c
}

func countClients() int {
	n := 0
	file.GetDb().JsonDb.Clients.Range(func(_, _ interface{}) bool { n++; return true })
	return n
}

func clientByVkey(vkey string) *file.Client {
	var found *file.Client
	file.GetDb().JsonDb.Clients.Range(func(_, v interface{}) bool {
		if c := v.(*file.Client); c.VerifyKey == vkey {
			found = c
			return false
		}
		return true
	})
	return found
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
