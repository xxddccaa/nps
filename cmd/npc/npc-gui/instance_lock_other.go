//go:build !darwin && !linux

package main

// Windows already has Wails single-instance (main.go); no other platform ships a GUI.
func acquireInstanceLock(path string) error { return nil }
