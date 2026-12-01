package main

import (
	"os"
	"path/filepath"
)

// onceMarker persists a one-shot flag as a file. A separate file keeps the flag out of npc_data.json,
// whose schema and rewrite cycle belong to the settings code.
type onceMarker struct{ path string }

// claim reports true only for the first caller across process restarts. O_EXCL makes the check and the
// write one atomic step. Any failure, including "already exists", reports false: a hint that cannot be
// remembered would otherwise repeat on every close.
func (m onceMarker) claim() bool {
	if err := os.MkdirAll(filepath.Dir(m.path), 0o755); err != nil {
		return false
	}
	file, err := os.OpenFile(m.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = file.Close()
	return true
}

func trayHintMarker() onceMarker {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return onceMarker{path: filepath.Join(dir, "npc", "tray_hint_shown")}
}
