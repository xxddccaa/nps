package main

import "time"

const (
	// A well-behaved predecessor exits within a second or two; the bound only covers a hung one.
	restartWaitTimeout = 30 * time.Second
	restartWaitPoll    = 50 * time.Millisecond
)

// waitForProcessExit polls isRunning until the process is gone and reports whether it exited before
// the timeout. It is injectable so tests do not need a real second process.
func waitForProcessExit(pid int, timeout, poll time.Duration, isRunning func(pid int) bool) bool {
	deadline := time.Now().Add(timeout)
	for isRunning(pid) {
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(poll)
	}
	return true
}

// waitForPredecessor blocks a relaunched process until the instance that started it has really exited.
// It must run before application.New: the single-instance check there makes a second launch notify the
// old window and exit, which after a self-update leaves no GUI process at all.
func waitForPredecessor(args []string) {
	if pid, ok := parseWaitPID(args); ok {
		waitForProcessExit(pid, restartWaitTimeout, restartWaitPoll, processRunning)
	}
}
