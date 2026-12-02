package main

import (
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseWaitPID(testHandle *testing.T) {
	for _, testCase := range []struct {
		args    []string
		wantPID int
		wantOK  bool
	}{
		{nil, 0, false},
		{[]string{"--hidden"}, 0, false},
		{[]string{"--wait-pid=4321"}, 4321, true},
		{[]string{"--hidden", "--wait-pid=7"}, 7, true},
		{[]string{"--WAIT-PID=88"}, 88, true},
		{[]string{"--wait-pid="}, 0, false},
		{[]string{"--wait-pid=abc"}, 0, false},
		{[]string{"--wait-pid=0"}, 0, false},
		{[]string{"--wait-pid=-5"}, 0, false},
		{[]string{"--wait-pid=12x"}, 0, false},
		{[]string{"--wait-pid", "12"}, 0, false},
		{[]string{"--wait-pid=bad", "--wait-pid=9"}, 9, true},
	} {
		pid, ok := parseWaitPID(testCase.args)
		if pid != testCase.wantPID || ok != testCase.wantOK {
			testHandle.Errorf("parseWaitPID(%v) = (%d, %v), want (%d, %v)", testCase.args, pid, ok, testCase.wantPID, testCase.wantOK)
		}
	}
}

func TestRestartArgsCarryPIDAndShowWindow(testHandle *testing.T) {
	args := restartArgs(2468)
	if pid, ok := parseWaitPID(args); !ok || pid != 2468 {
		testHandle.Fatalf("parseWaitPID(restartArgs(2468)) = (%d, %v)", pid, ok)
	}
	if hasHiddenFlag(args) {
		testHandle.Fatalf("restart arguments %v must not start the new window hidden", args)
	}
}

func TestWaitForProcessExitReturnsOnceProcessExits(testHandle *testing.T) {
	var calls atomic.Int32
	isRunning := func(pid int) bool {
		if pid != 1234 {
			testHandle.Errorf("isRunning called with pid %d, want 1234", pid)
		}
		return calls.Add(1) <= 3
	}
	start := time.Now()
	if !waitForProcessExit(1234, 10*time.Second, time.Millisecond, isRunning) {
		testHandle.Fatal("waitForProcessExit reported a timeout although the process exited")
	}
	if got := calls.Load(); got != 4 {
		testHandle.Fatalf("isRunning called %d times, want 4 (three still-running polls, then exited)", got)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		testHandle.Fatalf("waited %v although the process exited after a few polls", elapsed)
	}
}

func TestWaitForProcessExitGivesUpAfterTimeout(testHandle *testing.T) {
	const timeout = 80 * time.Millisecond
	start := time.Now()
	if waitForProcessExit(1234, timeout, 5*time.Millisecond, func(int) bool { return true }) {
		testHandle.Fatal("waitForProcessExit reported an exit for a process that never exits")
	}
	elapsed := time.Since(start)
	if elapsed < timeout {
		testHandle.Fatalf("returned after %v, before the %v bound", elapsed, timeout)
	}
	if elapsed > 5*time.Second {
		testHandle.Fatalf("returned after %v, far beyond the %v bound", elapsed, timeout)
	}
}

func TestProcessRunningTracksRealProcess(testHandle *testing.T) {
	if !processRunning(os.Getpid()) {
		testHandle.Fatal("processRunning(own pid) = false")
	}
	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Start(); err != nil {
		testHandle.Fatal(err)
	}
	pid := child.Process.Pid
	if err := child.Wait(); err != nil {
		testHandle.Fatal(err)
	}
	if processRunning(pid) {
		testHandle.Fatalf("processRunning(%d) = true after the process was reaped", pid)
	}
}

func TestRestartAppPassesOwnPIDToNewProcess(testHandle *testing.T) {
	var gotPath string
	var gotArgs []string
	original := startProcess
	startProcess = func(path string, args []string) error {
		gotPath, gotArgs = path, args
		return nil
	}
	testHandle.Cleanup(func() { startProcess = original })

	if err := (&App{}).RestartApp(); err != nil {
		testHandle.Fatal(err)
	}
	wantPath, err := getExecutablePath()
	if err != nil {
		testHandle.Fatal(err)
	}
	if gotPath != wantPath {
		testHandle.Errorf("started %q, want %q", gotPath, wantPath)
	}
	if want := []string{"--wait-pid=" + strconv.Itoa(os.Getpid())}; !reflect.DeepEqual(gotArgs, want) {
		testHandle.Errorf("started with args %v, want %v", gotArgs, want)
	}
}
