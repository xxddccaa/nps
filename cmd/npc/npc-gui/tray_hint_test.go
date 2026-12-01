package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOnceMarkerClaimsOnlyOnceAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "npc", "tray_hint_shown")

	if !(onceMarker{path: path}).claim() {
		t.Fatal("first claim must succeed")
	}
	// A fresh value simulates a process restart: state must come from disk, not memory.
	if (onceMarker{path: path}).claim() {
		t.Fatal("second claim must fail after the marker was persisted")
	}
}

func TestOnceMarkerIsIndependentPerPath(t *testing.T) {
	dir := t.TempDir()
	if !(onceMarker{path: filepath.Join(dir, "a")}).claim() || !(onceMarker{path: filepath.Join(dir, "b")}).claim() {
		t.Fatal("distinct markers must not interfere")
	}
}

func TestOnceMarkerReportsFalseWhenNotPersistable(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if (onceMarker{path: filepath.Join(blocker, "sub", "marker")}).claim() {
		t.Fatal("claim must not report success when the marker cannot be written")
	}
}
