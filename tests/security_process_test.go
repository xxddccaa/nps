package tests

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// securityBinaries resolves the nps/npc executables once per test run.
// Resolution order: NPS_TEST_BINARY/NPC_TEST_BINARY, the binaries that
// scripts/test-cli.sh leaves in test-results/bin, then a fresh build.
var securityBinaries struct {
	once     sync.Once
	nps, npc string
	buildDir string
	err      error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if securityBinaries.buildDir != "" {
		os.RemoveAll(securityBinaries.buildDir)
	}
	os.Exit(code)
}

func securityBinaryPaths(t *testing.T) (nps, npc string) {
	t.Helper()
	securityBinaries.once.Do(func() {
		nps, _ := filepath.Abs("../test-results/bin/nps")
		npc, _ := filepath.Abs("../test-results/bin/npc")
		explicit := false
		if v := os.Getenv("NPS_TEST_BINARY"); v != "" {
			nps, explicit = v, true
		}
		if v := os.Getenv("NPC_TEST_BINARY"); v != "" {
			npc, explicit = v, true
		}
		_, npsErr := os.Stat(nps)
		_, npcErr := os.Stat(npc)
		if npsErr == nil && npcErr == nil {
			securityBinaries.nps, securityBinaries.npc = nps, npc
			return
		}
		if explicit {
			// Silently testing a different binary than the one requested would
			// make a regression check pass for the wrong reason.
			securityBinaries.err = fmt.Errorf("NPS_TEST_BINARY/NPC_TEST_BINARY not usable: nps=%v npc=%v", npsErr, npcErr)
			return
		}
		securityBinaries.nps, securityBinaries.npc, securityBinaries.err = buildSecurityBinaries()
	})
	if securityBinaries.err != nil {
		t.Fatalf("build nps/npc: %v", securityBinaries.err)
	}
	return securityBinaries.nps, securityBinaries.npc
}

func buildSecurityBinaries() (nps, npc string, err error) {
	dir, err := os.MkdirTemp("", "nps-security-bin-")
	if err != nil {
		return "", "", err
	}
	securityBinaries.buildDir = dir
	goTool, lookErr := exec.LookPath("go")
	if lookErr != nil {
		goTool = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		return "", "", err
	}
	build := func(name string) (string, error) {
		out := filepath.Join(dir, name)
		cmd := exec.Command(goTool, "build", "-o", out, "./cmd/"+name+"/"+name+".go")
		cmd.Dir = root
		// Matches scripts/test-cli.sh; also avoids needing a C toolchain.
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("go build %s: %v\n%s", name, err, b)
		}
		return out, nil
	}
	if nps, err = build("nps"); err != nil {
		return
	}
	npc, err = build("npc")
	return
}

// securityProc is a child process whose exit can be observed without
// consuming the wait result.
type securityProc struct {
	cmd     *exec.Cmd
	exited  chan struct{}
	logPath string
	stop    sync.Once
}

func startSecurityProc(t *testing.T, binary, dir, name string, args ...string) *securityProc {
	t.Helper()
	logPath := filepath.Join(dir, name+".out")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	p := &securityProc{cmd: exec.Command(binary, args...), exited: make(chan struct{}), logPath: logPath}
	p.cmd.Dir = dir
	// HOME points into the test directory so no per-user state is touched.
	p.cmd.Env = append(os.Environ(), "GOMAXPROCS=2", "HOME="+dir)
	p.cmd.Stdout, p.cmd.Stderr = f, f
	if err = p.cmd.Start(); err != nil {
		f.Close()
		t.Fatal(err)
	}
	go func() { p.cmd.Wait(); f.Close(); close(p.exited) }()
	t.Cleanup(func() {
		p.kill()
		if t.Failed() {
			t.Logf("%s output:\n%s", name, tail(logPath, 6000))
			t.Logf("%s log:\n%s", name, tail(filepath.Join(dir, name+".log"), 6000))
		}
	})
	return p
}

func (p *securityProc) kill() {
	p.stop.Do(func() { p.cmd.Process.Kill() })
	<-p.exited
}

func (p *securityProc) alive() bool {
	select {
	case <-p.exited:
		return false
	default:
		return true
	}
}

func tail(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "(no log: " + err.Error() + ")"
	}
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return string(b)
}

var errProcessExited = errors.New("process exited")

// eventually retries fn until it succeeds, the timeout passes, or fn reports
// that the process under test is gone (retrying cannot help then).
func eventually(timeout time.Duration, fn func() error) error {
	deadline := time.Now().Add(timeout)
	for {
		err := fn()
		if err == nil || errors.Is(err, errProcessExited) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}
