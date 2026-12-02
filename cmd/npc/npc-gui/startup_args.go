package main

import (
	"strconv"
	"strings"
)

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

// waitPIDFlagPrefix carries the PID of the process that is replacing itself with a new version.
const waitPIDFlagPrefix = "--wait-pid="

// restartArgs builds the arguments for the relaunch after a self-update. The hidden flag is left out on
// purpose: the user just clicked "update" and expects to see the window again.
func restartArgs(parentPID int) []string {
	return []string{waitPIDFlagPrefix + strconv.Itoa(parentPID)}
}

// parseWaitPID finds the "--wait-pid=<n>" argument. Malformed or non-positive values are ignored so a
// stray argument can never make startup wait on a bogus PID.
func parseWaitPID(args []string) (int, bool) {
	for _, arg := range args {
		lower := strings.ToLower(arg)
		if !strings.HasPrefix(lower, waitPIDFlagPrefix) {
			continue
		}
		pid, err := strconv.Atoi(lower[len(waitPIDFlagPrefix):])
		if err == nil && pid > 0 {
			return pid, true
		}
	}
	return 0, false
}
