package tests

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
)

// Seeded data. Alice is the victim whose npc stays connected for the whole
// test; Bob may use config channels (ConfigConnAllow) and is at his tunnel
// limit; Carol has a limit of one and nothing registered.
const (
	secAliceID, secBobID, secCarolID = 1, 2, 3
	secAliceHost, secBobHost         = "alice.example.test", "bob.example.test"
	secAliceSecretPassword           = "alice-secret-pw"
)

type securityOptions struct {
	// BlankPublicVkey writes "public_vkey=" and OmitPublicVkey leaves the key
	// out of nps.conf; both must disable public registration.
	BlankPublicVkey, OmitPublicVkey bool
	// AllowPorts restricts nps to the seeded tunnel ports plus this list
	// (nps.conf allow_ports); empty means no restriction.
	AllowPorts string
}

type securityEnv struct {
	dir                                        string
	nps, npc                                   *securityProc
	npsBin, npcBin                             string
	bridgeAddr, webAddr, httpAddr, pprofAddr   string
	publicVkey, authKey                        string
	aliceKey, bobKey, carolKey                 string
	echoAddr, internalAddr, internalSecret     string
	aliceTunnelAddr, bobTunnelAddr, aliceLocal string
	baseline                                   map[string]string
	persisted                                  []string
	warnedRecovered                            bool
	// strictPanics makes a per-connection recovered panic a failure, for tests
	// whose inputs the server is expected to handle without panicking.
	strictPanics bool
	seenPanics   int
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func serveTCPEcho(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	return l.Addr().String()
}

func serveHTTPTag(t *testing.T, tag string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s:%s", tag, r.URL.Path)
	}))
	t.Cleanup(s.Close)
	return strings.TrimPrefix(s.URL, "http://")
}

// writeRecords stores records in the separator format nps itself writes.
func writeRecords(t *testing.T, path string, records ...any) {
	t.Helper()
	var out []byte
	for _, r := range records {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b...)
		out = append(out, []byte("\n"+common.CONN_DATA_SEQ+"\n")...)
	}
	if err := os.WriteFile(path, out, 0600); err != nil {
		t.Fatal(err)
	}
}

func newSecurityEnv(t *testing.T, opts securityOptions) *securityEnv {
	t.Helper()
	e := &securityEnv{dir: t.TempDir()}
	e.npsBin, e.npcBin = securityBinaryPaths(t)
	conf := filepath.Join(e.dir, "conf")
	if err := os.Mkdir(conf, 0700); err != nil {
		t.Fatal(err)
	}
	e.publicVkey, e.authKey = randomHex(t, 8), randomHex(t, 8)
	e.aliceKey, e.bobKey, e.carolKey = randomHex(t, 8), randomHex(t, 8), randomHex(t, 8)
	e.echoAddr = serveTCPEcho(t)
	aliceHTTP, bobHTTP := serveHTTPTag(t, "alice-target"), serveHTTPTag(t, "bob-target")
	e.internalSecret = "internal-" + randomHex(t, 8)
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, e.internalSecret) }))
	t.Cleanup(internal.Close)
	e.internalAddr = strings.TrimPrefix(internal.URL, "http://")

	ports, releasePorts := reservePorts(t, 7)
	next := 0
	addr := func() string { next++; return fmt.Sprintf("127.0.0.1:%d", ports[next-1]) }
	e.bridgeAddr, e.webAddr, e.httpAddr, e.pprofAddr = addr(), addr(), addr(), addr()
	e.aliceTunnelAddr, e.bobTunnelAddr, e.aliceLocal = addr(), addr(), addr()
	port := func(a string) int { _, p, _ := net.SplitHostPort(a); var n int; fmt.Sscan(p, &n); return n }

	client := func(id int, key, remark string, extra map[string]any) map[string]any {
		m := map[string]any{"Id": id, "VerifyKey": key, "Status": true, "Remark": remark, "Cnf": map[string]any{}, "Flow": map[string]any{}}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	ref := func(id int) map[string]any { return map[string]any{"Id": id} }
	tunnel := func(id, clientID int, mode, listen string, target map[string]any, extra map[string]any) map[string]any {
		m := map[string]any{"Id": id, "Client": ref(clientID), "Mode": mode, "ServerIp": "127.0.0.1", "Port": port(listen), "Status": true, "Flow": map[string]any{}, "Target": target}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	host := func(id, clientID int, name, target string) map[string]any {
		return map[string]any{"Id": id, "Client": ref(clientID), "Host": name, "Scheme": "all", "Location": "/", "Flow": map[string]any{}, "Target": map[string]any{"TargetStr": target}}
	}
	writeRecords(t, filepath.Join(conf, "clients.json"),
		client(secAliceID, e.aliceKey, "alice", map[string]any{"MaxConn": 7, "RateLimit": 1024, "MaxTunnelNum": 5, "WebUserName": "alice", "WebPassword": "alice-web-pw", "Flow": map[string]any{"FlowLimit": 4096}}),
		client(secBobID, e.bobKey, "bob", map[string]any{"ConfigConnAllow": true, "MaxTunnelNum": 2, "WebUserName": "bob", "WebPassword": "bob-web-pw"}),
		client(secCarolID, e.carolKey, "carol", map[string]any{"ConfigConnAllow": true, "MaxTunnelNum": 1}))
	writeRecords(t, filepath.Join(conf, "tasks.json"),
		tunnel(1, secAliceID, "tcp", e.aliceTunnelAddr, map[string]any{"TargetStr": e.echoAddr}, nil),
		tunnel(2, secBobID, "tcp", e.bobTunnelAddr, map[string]any{"TargetStr": e.echoAddr}, nil),
		// An admin-created tunnel that dials from the nps host: the control that
		// shows the LocalProxy path really reaches e.internalAddr.
		tunnel(3, secAliceID, "tcp", e.aliceLocal, map[string]any{"TargetStr": e.internalAddr, "LocalProxy": true}, nil),
		map[string]any{"Id": 4, "Client": ref(secAliceID), "Mode": "secret", "Port": 0, "Password": secAliceSecretPassword, "Status": true, "Flow": map[string]any{}, "Target": map[string]any{"TargetStr": e.echoAddr}})
	writeRecords(t, filepath.Join(conf, "hosts.json"),
		host(1, secAliceID, secAliceHost, aliceHTTP), host(2, secBobID, secBobHost, bobHTTP))

	public := "public_vkey=" + e.publicVkey + "\n"
	if opts.BlankPublicVkey {
		public = "public_vkey=\n"
	} else if opts.OmitPublicVkey {
		public = ""
	}
	allowPorts := ""
	if opts.AllowPorts != "" {
		allowPorts = fmt.Sprintf("%d,%d,%d,%s", port(e.aliceTunnelAddr), port(e.bobTunnelAddr), port(e.aliceLocal), opts.AllowPorts)
	}
	nps := fmt.Sprintf("bridge_type=tcp\nbridge_ip=127.0.0.1\nbridge_port=%d\nweb_ip=127.0.0.1\nweb_port=%d\nweb_username=admin\nweb_password=%s\nauth_key=%s\n%shttp_proxy_ip=127.0.0.1\nhttp_proxy_port=%d\nhttps_proxy_port=\ntls_enable=false\nlog_level=6\nflow_store_interval=0\nallow_local_proxy=true\nallow_ports=%s\npprof_ip=127.0.0.1\npprof_port=%d\n",
		port(e.bridgeAddr), port(e.webAddr), randomHex(t, 8), e.authKey, public, port(e.httpAddr), allowPorts, port(e.pprofAddr))
	if err := os.WriteFile(filepath.Join(conf, "nps.conf"), []byte(nps), 0600); err != nil {
		t.Fatal(err)
	}

	releasePorts()
	e.nps = startSecurityProc(t, e.npsBin, e.dir, "nps", "-conf_path="+e.dir, "-log_path="+filepath.Join(e.dir, "nps.log"))
	err := eventually(30*time.Second, func() error {
		if !e.nps.alive() {
			return errProcessExited
		}
		if _, err := fetchWeb(e.webAddr); err != nil {
			return err
		}
		return bridgeResponsive(e.bridgeAddr)
	})
	if err != nil {
		t.Fatalf("nps did not start: %v", err)
	}
	e.startAliceNpc(t)
	e.baseline = e.snapshot(t).victimState()
	e.persisted = e.persistedIdentity(t)
	return e
}

func fetchWeb(addr string) ([]byte, error) { return fetch("http://" + addr + "/login/index") }

// startAliceNpc (re)starts the victim's real npc and waits until her tunnel
// and host both forward traffic.
func (e *securityEnv) startAliceNpc(t *testing.T) {
	t.Helper()
	if e.npc != nil {
		e.npc.kill()
	}
	e.npc = startSecurityProc(t, e.npcBin, e.dir, "npc", "-server="+e.bridgeAddr, "-vkey="+e.aliceKey, "-log_level=3", "-log_path="+filepath.Join(e.dir, "npc.log"))
	if err := eventually(30*time.Second, e.checkAliceServices); err != nil {
		t.Fatalf("alice's npc never became usable: %v", err)
	}
}
