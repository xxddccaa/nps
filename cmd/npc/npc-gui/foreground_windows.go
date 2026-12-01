//go:build windows

package main

import "golang.org/x/sys/windows"

// asfwAny is the documented ASFW_ANY value ((DWORD)-1) for AllowSetForegroundWindow.
const asfwAny = 0xFFFFFFFF

// allowForegroundHandover lets the already-running instance call SetForegroundWindow when this process
// turns out to be the second launch; otherwise Windows only flashes its taskbar button.
func allowForegroundHandover() {
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")
	_, _, _ = proc.Call(uintptr(asfwAny))
}
