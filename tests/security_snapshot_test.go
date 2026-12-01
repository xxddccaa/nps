package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/crypt"
)

// securitySnapshot is the server state as the admin web API reports it, cut
// down to the fields an attacker could want to change. Traffic counters and
// connection state are left out because the checks themselves generate traffic.
type securitySnapshot struct {
	clients, tunnels, hosts []map[string]any
}

func (e *securityEnv) webPost(t *testing.T, path string, form url.Values) []map[string]any {
	t.Helper()
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	form.Set("auth_key", crypt.Md5(e.authKey+ts))
	form.Set("timestamp", ts)
	form.Set("offset", "0")
	form.Set("limit", "5000")
	hc := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := hc.PostForm("http://"+e.webAddr+path, form)
	if err != nil {
		t.Fatalf("web API %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out struct{ Rows []map[string]any }
	if resp.StatusCode != 200 || json.Unmarshal(body, &out) != nil {
		t.Fatalf("web API %s: HTTP %d: %.200s", path, resp.StatusCode, body)
	}
	return out.Rows
}

func (e *securityEnv) snapshot(t *testing.T) *securitySnapshot {
	t.Helper()
	s := &securitySnapshot{}
	for _, r := range e.webPost(t, "/client/list", url.Values{}) {
		s.clients = append(s.clients, pickFields(r, "Id", "VerifyKey", "Status", "Remark", "RateLimit", "MaxConn", "MaxTunnelNum",
			"WebUserName", "WebPassword", "ConfigConnAllow", "NoStore", "NoDisplay", "ExpireTime", "IpWhite", "IpWhiteList", "BlackIpList", "Cnf"))
		s.clients[len(s.clients)-1]["flowLimit"] = nested(r, "Flow", "FlowLimit")
	}
	// Tunnels can only be listed per client, so every listed client is asked.
	for _, c := range s.clients {
		for _, r := range e.webPost(t, "/index/gettunnel", url.Values{"client_id": {fmt.Sprint(c["Id"])}}) {
			v := pickFields(r, "Id", "Port", "ServerIp", "Mode", "Status", "Ports", "Password", "Remark", "TargetAddr", "LocalPath", "StripPre", "NoStore")
			v["clientId"], v["target"], v["localProxy"] = nested(r, "Client", "Id"), nested(r, "Target", "TargetStr"), nested(r, "Target", "LocalProxy")
			s.tunnels = append(s.tunnels, v)
		}
	}
	for _, r := range e.webPost(t, "/index/hostlist", url.Values{}) {
		v := pickFields(r, "Id", "Host", "Location", "Scheme", "Remark", "CertFilePath", "KeyFilePath", "HeaderChange", "HostChange", "IsClose", "AutoHttps", "NoStore")
		v["clientId"], v["target"], v["localProxy"] = nested(r, "Client", "Id"), nested(r, "Target", "TargetStr"), nested(r, "Target", "LocalProxy")
		s.hosts = append(s.hosts, v)
	}
	return s
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

func pickFields(r map[string]any, keys ...string) map[string]any {
	v := map[string]any{}
	for _, k := range keys {
		v[k] = r[k]
	}
	return v
}

func nested(r map[string]any, key, field string) any {
	if m, ok := r[key].(map[string]any); ok {
		return m[field]
	}
	return nil
}

func isSeededOwner(id any) bool {
	n, _ := id.(float64)
	return int(n) == secAliceID || int(n) == secBobID
}

// victimState keys every record owned by Alice or Bob. Carol is left out
// because her tests add temporary records.
func (s *securitySnapshot) victimState() map[string]string {
	out := map[string]string{}
	add := func(kind string, row map[string]any, owner any) {
		b, _ := json.Marshal(row)
		out[fmt.Sprintf("%s/%v", kind, row["Id"])] = string(b)
	}
	for _, c := range s.clients {
		if isSeededOwner(c["Id"]) {
			add("client", c, c["Id"])
		}
	}
	for _, r := range s.tunnels {
		if isSeededOwner(r["clientId"]) {
			add("tunnel", r, r["clientId"])
		}
	}
	for _, r := range s.hosts {
		if isSeededOwner(r["clientId"]) {
			add("host", r, r["clientId"])
		}
	}
	return out
}

func (s *securitySnapshot) clientByVkey(vkey string) map[string]any {
	for _, c := range s.clients {
		if c["VerifyKey"] == vkey {
			return c
		}
	}
	return nil
}

func (s *securitySnapshot) tunnelsOf(clientID int) (out []map[string]any) {
	for _, r := range s.tunnels {
		if n, _ := r["clientId"].(float64); int(n) == clientID {
			out = append(out, r)
		}
	}
	return
}

func (s *securitySnapshot) hostsNamed(name string) (out []map[string]any) {
	for _, r := range s.hosts {
		if r["Host"] == name {
			out = append(out, r)
		}
	}
	return
}

func diffState(want, got map[string]string) string {
	keys := map[string]bool{}
	for k := range want {
		keys[k] = true
	}
	for k := range got {
		keys[k] = true
	}
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, k := range names {
		if want[k] != got[k] {
			fmt.Fprintf(&b, "\n  %s\n    before: %s\n    after:  %s", k, want[k], got[k])
		}
	}
	return b.String()
}

// crashMarkers are what the Go runtime prints when the process goes down. A
// panic that the bridge recovers per connection ("config connection from") is
// reported but does not fail a test: the connection is dropped, which is the
// intended containment.
var crashMarkers = []string{"panic:", "fatal error:", "[running]:"}

const recoveredPanicMarker = "config connection from"

// persistedIdentity lists the records nps would load again after a restart,
// reduced to identity fields. Counters and runtime state are left out because
// nps rewrites the files whenever any record is added.
func (e *securityEnv) persistedIdentity(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, name := range []string{"clients", "tasks", "hosts"} {
		b, err := os.ReadFile(filepath.Join(e.dir, "conf", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, rec := range strings.Split(string(b), "\n"+common.CONN_DATA_SEQ) {
			if strings.TrimSpace(rec) == "" {
				continue
			}
			var r map[string]any
			if err := json.Unmarshal([]byte(rec), &r); err != nil {
				t.Fatalf("%s.json holds an unreadable record %.120q: %v", name, rec, err)
			}
			key := fmt.Sprintf("%s id=%v client=%v", name, r["Id"], nested(r, "Client", "Id"))
			switch name {
			case "clients":
				key += fmt.Sprintf(" vkey=%v maxTunnels=%v configConn=%v", r["VerifyKey"], r["MaxTunnelNum"], r["ConfigConnAllow"])
			case "tasks":
				key += fmt.Sprintf(" mode=%v port=%v target=%v", r["Mode"], r["Port"], nested(r, "Target", "TargetStr"))
			case "hosts":
				// nps adds the empty cert field to records it rewrites.
				key += fmt.Sprintf(" host=%v cert=%v target=%v", r["Host"], orEmpty(r["CertFilePath"]), nested(r, "Target", "TargetStr"))
			}
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// assertAlive checks only that nps survived: the process is up, the bridge
// answers, and the logs show no runtime crash.
func (e *securityEnv) assertAlive(t *testing.T, after string) {
	t.Helper()
	if !e.nps.alive() {
		t.Fatalf("nps exited after %s", after)
	}
	if err := bridgeResponsive(e.bridgeAddr); err != nil {
		t.Fatalf("bridge unusable after %s: %v", after, err)
	}
	for _, name := range []string{"nps.log", "nps.out"} {
		b, _ := os.ReadFile(filepath.Join(e.dir, name))
		for _, m := range crashMarkers {
			if bytes.Contains(b, []byte(m)) {
				t.Fatalf("%s contains %q after %s:\n%s", name, m, after, tail(filepath.Join(e.dir, name), 3000))
			}
		}
		if n := bytes.Count(b, []byte(recoveredPanicMarker)); e.strictPanics && n > e.seenPanics {
			e.seenPanics = n
			t.Fatalf("nps panicked while parsing a request (recovered per connection) after %s:\n%s", after, tail(filepath.Join(e.dir, name), 3000))
		}
		if !e.warnedRecovered && bytes.Contains(b, []byte(recoveredPanicMarker)) {
			e.warnedRecovered = true
			t.Logf("nps recovered a panic in a config connection (seen after %s):\n%s", after, tail(filepath.Join(e.dir, name), 3000))
		}
	}
}

// victimDiff describes how Alice's and Bob's records, or the data files,
// differ from the seeded state; it is empty when nothing changed.
func (e *securityEnv) victimDiff(t *testing.T) string {
	t.Helper()
	d := diffState(e.baseline, e.snapshot(t).victimState())
	if got, want := e.persistedIdentity(t), e.persisted; !reflect.DeepEqual(got, want) {
		d += "\ndata files:" + listDiff(want, got)
	}
	return d
}

// assertIntact is the check run after every hostile request: nps is alive,
// Alice's and Bob's records are what was seeded (in memory and on disk), and
// Alice's tunnel and host still carry traffic through her already-connected npc.
func (e *securityEnv) assertIntact(t *testing.T, after string) {
	t.Helper()
	e.assertAlive(t, after)
	if d := e.victimDiff(t); d != "" {
		t.Fatalf("existing data changed after %s:%s", after, d)
	}
	if err := e.checkAliceServices(); err != nil {
		t.Fatalf("alice's services broke after %s: %v", after, err)
	}
}

// assertNormalClientStillWorks restarts Alice's npc from scratch, so a fresh
// handshake, signal channel and mux all have to succeed after the attacks.
func (e *securityEnv) assertNormalClientStillWorks(t *testing.T) {
	t.Helper()
	e.startAliceNpc(t)
	e.assertIntact(t, "reconnecting alice's npc")
}

func (e *securityEnv) checkAliceServices() error {
	if err := echoThrough(e.aliceTunnelAddr); err != nil {
		return fmt.Errorf("tunnel: %w", err)
	}
	body, err := httpViaProxy(e.httpAddr, secAliceHost, "/ping")
	if err != nil || body != "alice-target:/ping" {
		return fmt.Errorf("host %s: %q %v", secAliceHost, body, err)
	}
	return nil
}

func echoThrough(addr string) error {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	payload := bytes.Repeat([]byte("security-regression"), 8)
	if _, err = c.Write(payload); err != nil {
		return err
	}
	got := make([]byte, len(payload))
	if _, err = io.ReadFull(c, got); err != nil {
		return err
	}
	if !bytes.Equal(got, payload) {
		return fmt.Errorf("payload mismatch")
	}
	return nil
}

func httpViaProxy(proxyAddr, host, path string) (string, error) {
	req, _ := http.NewRequest("GET", "http://"+proxyAddr+path, nil)
	req.Host = host
	hc := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// knownDefect marks a case where the current server really is vulnerable. The
// attack stays in the suite and the test skips; NPS_SECURITY_STRICT=1 turns the
// skip into a failure so a fix can be verified.
func knownDefect(t *testing.T, format string, args ...any) {
	t.Helper()
	msg := "known defect: " + fmt.Sprintf(format, args...)
	if os.Getenv("NPS_SECURITY_STRICT") != "" {
		t.Fatal(msg)
	}
	t.Skip(msg)
}

func listDiff(want, got []string) string {
	count := map[string]int{}
	for _, v := range want {
		count[v]--
	}
	for _, v := range got {
		count[v]++
	}
	var b strings.Builder
	for k, n := range count {
		if n < 0 {
			fmt.Fprintf(&b, "\n  removed: %s", k)
		} else if n > 0 {
			fmt.Fprintf(&b, "\n  added:   %s", k)
		}
	}
	return b.String()
}

// tunnelsOfVkey lists the tunnels of the client holding vkey; a client that no
// longer exists has none.
func (s *securitySnapshot) tunnelsOfVkey(vkey string) []map[string]any {
	c := s.clientByVkey(vkey)
	if c == nil {
		return nil
	}
	id, _ := c["Id"].(float64)
	return s.tunnelsOf(int(id))
}
