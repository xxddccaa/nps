package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var publicVkeyLine = regexp.MustCompile(`(?m)^public_vkey=(.*)$`)

func generatedPublicVkey(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	initConfig(dir)
	b, err := os.ReadFile(filepath.Join(dir, "nps.conf"))
	if err != nil {
		t.Fatal(err)
	}
	m := publicVkeyLine.FindStringSubmatch(string(b))
	if m == nil {
		t.Fatal("generated nps.conf has no public_vkey line")
	}
	return m[1]
}

// A fixed public_vkey lets anyone open the bridge config channel and register
// clients and tunnels, so every generated config must get its own secret.
func TestInitConfigRandomizesPublicVkey(t *testing.T) {
	a, b := generatedPublicVkey(t), generatedPublicVkey(t)
	if a == "123" || len(a) < 16 {
		t.Fatalf("public_vkey = %q, want a random value of at least 16 chars", a)
	}
	if a == b {
		t.Fatalf("two generated configs share public_vkey %q", a)
	}
}
