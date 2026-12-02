//go:build windows

package main

import "golang.org/x/sys/windows"

// processRunning waits on a SYNCHRONIZE handle with a zero timeout. If the PID cannot be opened (it
// is gone, or access is denied) there is nothing to wait on, so startup must not stall on it.
func processRunning(pid int) bool {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	event, err := windows.WaitForSingleObject(handle, 0)
	return err == nil && event == uint32(windows.WAIT_TIMEOUT)
}
