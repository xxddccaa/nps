//go:build darwin || linux

package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// instanceLockFile stays referenced for the whole process: os.File closes its descriptor when it is
// garbage collected, and closing it would drop the lock.
var instanceLockFile *os.File

// acquireInstanceLock takes an exclusive non-blocking flock that the OS drops when the process exits,
// even after a crash. os.OpenFile sets O_CLOEXEC, so a relaunched child does not inherit the lock.
func acquireInstanceLock(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return errInstanceRunning
		}
		return err
	}
	instanceLockFile = file
	return nil
}
