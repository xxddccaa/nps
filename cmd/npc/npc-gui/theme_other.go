//go:build !windows

package main

// There is no pre-Run system theme probe outside Windows; dark matches the previous fixed colour and the
// stylesheet's default palette.
func systemUsesDarkMode() bool { return true }
