package tests

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func reservePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return p
}

// reservePorts keeps all n listeners open at once, because reserving and
// closing one port at a time lets the kernel hand the same port out again.
// Call release right before the process that binds the ports starts; it is
// idempotent and also runs on test cleanup.
func reservePorts(t *testing.T, n int) (ports []int, release func()) {
	t.Helper()
	var listeners []net.Listener
	var once sync.Once
	release = func() {
		once.Do(func() {
			for _, l := range listeners {
				l.Close()
			}
		})
	}
	t.Cleanup(release)
	for i := 0; i < n; i++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		listeners = append(listeners, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return ports, release
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

type child struct {
	cmd      *exec.Cmd
	done     chan error
	logPath  string
	stopOnce sync.Once
}

func startChild(t *testing.T, binary, dir string, args ...string) *child {
	t.Helper()
	logPath := filepath.Join(dir, filepath.Base(binary)+".log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	c := &child{cmd: exec.Command(binary, args...), done: make(chan error, 1), logPath: logPath}
	c.cmd.Dir = dir
	c.cmd.Env = append(os.Environ(), "GOMAXPROCS=2")
	c.cmd.Stdout = f
	c.cmd.Stderr = f
	if err = c.cmd.Start(); err != nil {
		f.Close()
		t.Fatal(err)
	}
	go func() { c.done <- c.cmd.Wait(); f.Close() }()
	t.Cleanup(func() {
		c.stop()
		if t.Failed() {
			b, _ := os.ReadFile(logPath)
			if len(b) > 8000 {
				b = b[len(b)-8000:]
			}
			t.Logf("%s:\n%s", binary, b)
		}
	})
	return c
}

func (c *child) stop() { c.stopOnce.Do(func() { c.cmd.Process.Kill(); <-c.done }) }

func waitFor(t *testing.T, description string, fn func() error) {
	t.Helper()
	deadline := time.Now().Add(35 * time.Second)
	var err error
	for time.Now().Before(deadline) {
		if err = fn(); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s: %v", description, err)
}

func fetch(url string) ([]byte, error) {
	c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	r, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	return io.ReadAll(r.Body)
}

func goroutineCount(t *testing.T, url string) int {
	t.Helper()
	b, err := fetch(url + "/debug/pprof/goroutine?debug=2")
	if err != nil {
		t.Fatal(err)
	}
	for _, stack := range strings.Split(string(b), "\n\n") {
		if strings.Contains(stack, "[runnable]") && strings.Contains(stack, "receiveWindowQueue).Pop") {
			t.Fatalf("runnable receive queue:\n%s", stack)
		}
	}
	count := 0
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "goroutine ") {
			count++
		}
	}
	return count
}

func cpuTicks(t *testing.T, pid int) float64 {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(b[strings.LastIndex(string(b), ")")+1:]))
	u, _ := strconv.ParseFloat(f[11], 64)
	s, _ := strconv.ParseFloat(f[12], 64)
	return u + s
}

// roundTrips defaults to 10000; NPS_ROUND_TRIPS lowers it on hosts with a small
// ephemeral port range (macOS has 16384 ports and keeps TIME_WAIT for 30s).
func roundTrips(t *testing.T) int {
	t.Helper()
	n := 10000
	if v := os.Getenv("NPS_ROUND_TRIPS"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil || n < 16 {
			t.Fatalf("NPS_ROUND_TRIPS=%q: want an integer >= 16", v)
		}
	}
	return n
}

func TestCLIForwardReconnectAndIdle(t *testing.T) {
	nps, _ := filepath.Abs("../test-results/bin/nps")
	npc, _ := filepath.Abs("../test-results/bin/npc")
	if v := os.Getenv("NPS_TEST_BINARY"); v != "" {
		nps = v
	}
	if v := os.Getenv("NPC_TEST_BINARY"); v != "" {
		npc = v
	}
	for _, binary := range []string{nps, npc} {
		if _, err := os.Stat(binary); err != nil {
			t.Fatalf("build binaries first: %v", err)
		}
	}
	dir := t.TempDir()
	conf := filepath.Join(dir, "conf")
	if err := os.Mkdir(conf, 0700); err != nil {
		t.Fatal(err)
	}
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	httpTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "forwarded:%s", r.URL.Path) }))
	defer httpTarget.Close()
	serverPorts, releaseServerPorts := reservePorts(t, 5)
	clientPorts, releaseClientPort := reservePorts(t, 1)
	bridge, web, tunnel, httpPort, serverProf, clientProf := serverPorts[0], serverPorts[1], serverPorts[2], serverPorts[3], serverPorts[4], clientPorts[0]
	keyBytes := make([]byte, 16)
	if _, err = rand.Read(keyBytes); err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(keyBytes)
	client := map[string]any{"Id": 1, "VerifyKey": key, "Status": true, "Cnf": map[string]any{}, "Flow": map[string]any{}}
	writeJSON(t, filepath.Join(conf, "clients.json"), client)
	writeJSON(t, filepath.Join(conf, "tasks.json"), map[string]any{"Id": 1, "Client": map[string]any{"Id": 1}, "Mode": "tcp", "Port": tunnel, "ServerIp": "127.0.0.1", "Status": true, "Flow": map[string]any{}, "Target": map[string]any{"TargetStr": echo.Addr().String()}})
	writeJSON(t, filepath.Join(conf, "hosts.json"), map[string]any{"Id": 1, "Client": map[string]any{"Id": 1}, "Host": "integration.invalid", "Scheme": "all", "Location": "/", "Flow": map[string]any{}, "Target": map[string]any{"TargetStr": strings.TrimPrefix(httpTarget.URL, "http://")}})
	config := fmt.Sprintf("bridge_type=tcp\nbridge_ip=127.0.0.1\nbridge_port=%d\nweb_ip=127.0.0.1\nweb_port=%d\nweb_username=test\nweb_password=%s\nhttp_proxy_ip=127.0.0.1\nhttp_proxy_port=%d\nhttps_proxy_port=\ntls_enable=false\nlog_level=3\nflow_store_interval=0\npprof_ip=127.0.0.1\npprof_port=%d\n", bridge, web, key, httpPort, serverProf)
	if err = os.WriteFile(filepath.Join(conf, "nps.conf"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	releaseServerPorts()
	server := startChild(t, nps, dir, "-conf_path="+dir, "-log_path="+filepath.Join(dir, "server.log"))
	releaseClientPort()
	clientProc := startChild(t, npc, dir, fmt.Sprintf("-server=127.0.0.1:%d", bridge), "-vkey="+key, "-log_level=3", fmt.Sprintf("-pprof=127.0.0.1:%d", clientProf), "-log_path="+filepath.Join(dir, "client.log"))
	address := fmt.Sprintf("127.0.0.1:%d", tunnel)
	transfer := func() error {
		c, err := net.DialTimeout("tcp", address, time.Second)
		if err != nil {
			return err
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		payload := bytes.Repeat([]byte("nps-cpu-fix"), 64)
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
	waitFor(t, "initial tunnel", transfer)
	prof := fmt.Sprintf("http://127.0.0.1:%d", clientProf)
	base := goroutineCount(t, prof)
	total := roundTrips(t)
	perWorker := total / 16
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if err := transfer(); err != nil {
					errs <- err
					return
				}
				if i%7 == 0 {
					c, err := net.DialTimeout("tcp", address, time.Second)
					if err == nil {
						c.Write([]byte("abrupt close"))
						c.Close()
					}
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if t.Failed() {
		return
	}
	request, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/check", httpPort), nil)
	request.Host = "integration.invalid"
	hc := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := hc.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "forwarded:/check" {
		t.Fatalf("HTTP forwarding: %q %v", body, err)
	}
	server.stop()
	server = startChild(t, nps, dir, "-conf_path="+dir, "-log_path="+filepath.Join(dir, "server.log"))
	waitFor(t, "reconnected tunnel", transfer)
	// Let reusable worker pools and the old mux ping timer settle.
	time.Sleep(8 * time.Second)
	settled := goroutineCount(t, prof)
	if settled > base+20 {
		t.Fatalf("goroutines did not settle: baseline=%d now=%d", base, settled)
	}
	duration := 5 * time.Second
	if v := os.Getenv("NPS_SOAK_DURATION"); v != "" {
		duration, err = time.ParseDuration(v)
		if err != nil {
			t.Fatal(err)
		}
	}
	// Idle CPU is read from /proc, so it is only measured on Linux; the
	// goroutine growth check below runs everywhere.
	measureCPU := runtime.GOOS == "linux"
	var hz, before, beforeServer float64
	if measureCPU {
		clock, err := exec.Command("getconf", "CLK_TCK").Output()
		if err != nil {
			t.Fatal(err)
		}
		hz, _ = strconv.ParseFloat(strings.TrimSpace(string(clock)), 64)
		before = cpuTicks(t, clientProc.cmd.Process.Pid)
		beforeServer = cpuTicks(t, server.cmd.Process.Pid)
	}
	start := time.Now()
	for time.Since(start) < duration {
		remaining := duration - time.Since(start)
		if remaining > 30*time.Second {
			remaining = 30 * time.Second
		}
		if remaining > 0 {
			time.Sleep(remaining)
		}
		count := goroutineCount(t, prof)
		if count > settled+10 {
			t.Fatalf("idle goroutines growing: %d -> %d", settled, count)
		}
	}
	summary := fmt.Sprintf("%d round trips + abrupt closes; HTTP + reconnect OK; goroutines baseline=%d settled=%d; idle=%s", perWorker*16, base, settled, duration)
	if !measureCPU {
		t.Logf("%s; idle CPU not measured on %s", summary, runtime.GOOS)
		return
	}
	cpu := (cpuTicks(t, clientProc.cmd.Process.Pid) - before) / hz / time.Since(start).Seconds() * 100
	serverCPU := (cpuTicks(t, server.cmd.Process.Pid) - beforeServer) / hz / time.Since(start).Seconds() * 100
	t.Logf("%s npc_cpu=%.3f%% nps_cpu=%.3f%%", summary, cpu, serverCPU)
	if cpu > 2 || serverCPU > 2 {
		t.Fatalf("unexpected idle CPU: npc=%.3f%% nps=%.3f%%", cpu, serverCPU)
	}
}
