package main

import "strings"

// hiddenLaunchFlag is appended to the autostart command so a login-time launch stays in the tray.
const hiddenLaunchFlag = "--hidden"

// buildRunCommand always quotes the path: an unquoted Run value with spaces (C:\Program Files\...)
// is split at the first space by the shell and either fails or runs the wrong executable.
func buildRunCommand(exePath string) string {
	return `"` + exePath + `" ` + hiddenLaunchFlag
}

// hasHiddenFlag scans manually instead of using the flag package so that unknown arguments added by
// the shell or by future versions never abort startup.
func hasHiddenFlag(args []string) bool {
	for _, arg := range args {
		switch strings.ToLower(arg) {
		case "--hidden", "-hidden":
			return true
		}
	}
	return false
}

// isLegacyRunCommand recognises values written by earlier versions (bare or quoted path, no flag) for
// this same executable. Values pointing at another path are left alone: they belong to another install.
func isLegacyRunCommand(current, exePath string) bool {
	current = strings.TrimSpace(current)
	return strings.EqualFold(current, exePath) || strings.EqualFold(current, `"`+exePath+`"`)
}
