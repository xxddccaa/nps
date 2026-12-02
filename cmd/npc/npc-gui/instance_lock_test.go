package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

const lockHelperEnv = "NPC_GUI_LOCK_HELPER"

// TestInstanceLockHelperProcess is the body of the child processes started by
// TestInstanceLockSerialisesProcessesSharingConfigDir; in a normal run it does nothing.
func TestInstanceLockHelperProcess(testHandle *testing.T) {
	mode := os.Getenv(lockHelperEnv)
	if mode == "" {
		return
	}
	lockOrExit()
	switch mode {
	case "hold":
		if err := addShortcut(ShortClient{Name: "first", Addr: "srv:1", Key: "k1"}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Println("LOCKED")
		_, _ = io.Copy(io.Discard, os.Stdin)
	case "try":
		fmt.Println("LOCKED")
		if err := updatePersistentStore(func(store *PersistentStore) error {
			store.Settings.ThemeMode = "dark"
			return nil
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	os.Exit(0)
}

func lockHelperCommand(mode string) *exec.Cmd {
	command := exec.Command(os.Args[0], "-test.run=^TestInstanceLockHelperProcess$")
	command.Env = append(os.Environ(), lockHelperEnv+"="+mode)
	return command
}

func runLockHelper(testHandle *testing.T, mode string) (stdout, stderr string, err error) {
	testHandle.Helper()
	var outBuffer, errBuffer bytes.Buffer
	command := lockHelperCommand(mode)
	command.Stdout, command.Stderr = &outBuffer, &errBuffer
	err = command.Run()
	return outBuffer.String(), errBuffer.String(), err
}

func TestInstanceLockSerialisesProcessesSharingConfigDir(testHandle *testing.T) {
	if runtime.GOOS == "windows" {
		testHandle.Skip("Windows relies on the Wails single-instance mutex instead of a lock file")
	}
	storagePath := isolateGUIStorage(testHandle)

	holder := lockHelperCommand("hold")
	holderIn, err := holder.StdinPipe()
	if err != nil {
		testHandle.Fatal(err)
	}
	holderOut, err := holder.StdoutPipe()
	if err != nil {
		testHandle.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		testHandle.Fatal(err)
	}
	testHandle.Cleanup(func() {
		_ = holderIn.Close()
		_ = holder.Process.Kill()
		_ = holder.Wait()
	})
	firstLine := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(holderOut).ReadString('\n')
		firstLine <- strings.TrimSpace(line)
	}()
	select {
	case line := <-firstLine:
		if line != "LOCKED" {
			testHandle.Fatalf("first process printed %q, want LOCKED", line)
		}
	case <-time.After(30 * time.Second):
		testHandle.Fatal("first process did not report the lock in time")
	}

	stdout, stderr, err := runLockHelper(testHandle, "try")
	if err != nil {
		testHandle.Fatalf("second process must exit cleanly while the lock is held: %v\nstderr: %s", err, stderr)
	}
	if strings.Contains(stdout, "LOCKED") {
		testHandle.Fatalf("second process started although the first one holds the lock; stdout %q", stdout)
	}
	if !strings.Contains(stderr, "已在运行") {
		testHandle.Fatalf("second process gave no clear message, stderr %q", stderr)
	}
	store, err := readStoreFile(storagePath)
	if err != nil || len(store.Shortcuts) != 1 || store.Shortcuts[0].Name != "first" || store.Settings.ThemeMode == "dark" {
		testHandle.Fatalf("store changed by the refused process or lost the first one's client: %+v, %v", store, err)
	}

	if err := holderIn.Close(); err != nil {
		testHandle.Fatal(err)
	}
	if err := holder.Wait(); err != nil {
		testHandle.Fatalf("first process exit: %v", err)
	}

	stdout, stderr, err = runLockHelper(testHandle, "try")
	if err != nil || !strings.Contains(stdout, "LOCKED") {
		testHandle.Fatalf("lock was not released when the first process exited: stdout %q, stderr %q, err %v", stdout, stderr, err)
	}
	store, err = readStoreFile(storagePath)
	if err != nil || len(store.Shortcuts) != 1 || store.Shortcuts[0].Name != "first" || store.Settings.ThemeMode != "dark" {
		testHandle.Fatalf("store after the third process: %+v, %v", store, err)
	}
}
