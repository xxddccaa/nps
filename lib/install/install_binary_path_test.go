package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template"

	"ehang.io/nps/lib/common"
)

// The service must be registered with the path npc was installed to, so the caller needs it back.
var _ func() string = InstallNpc

func writeUnpackedBinary(testingContext *testing.T) string {
	testingContext.Helper()
	if common.IsWindows() {
		testingContext.Skip("Windows replaces the binary in place and does not use the unix bin directories")
	}
	unpacked := filepath.Join(testingContext.TempDir(), "npc-unpacked")
	if err := os.Mkdir(unpacked, 0755); err != nil {
		testingContext.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unpacked, "npc"), []byte("#!/bin/sh\n"), 0755); err != nil {
		testingContext.Fatal(err)
	}
	return unpacked
}

func TestCopyStaticFileReturnsPreferredDirectoryPath(testingContext *testing.T) {
	unpacked := writeUnpackedBinary(testingContext)
	preferred := filepath.Join(testingContext.TempDir(), "usr-bin")
	fallback := filepath.Join(testingContext.TempDir(), "usr-local-bin")
	for _, dir := range []string{preferred, fallback} {
		if err := os.Mkdir(dir, 0755); err != nil {
			testingContext.Fatal(err)
		}
	}
	installed, err := copyStaticFileToDirs(unpacked, "npc", []string{preferred, fallback})
	if err != nil {
		testingContext.Fatal(err)
	}
	if want := filepath.Join(preferred, "npc"); installed != want {
		testingContext.Fatalf("installed path %q, want %q", installed, want)
	}
	if _, err := os.Stat(filepath.Join(fallback, "npc")); !os.IsNotExist(err) {
		testingContext.Fatalf("fallback directory must stay untouched when the preferred one works: %v", err)
	}
	assertMode(testingContext, installed, 0755)
}

func TestCopyStaticFileReturnsFallbackPathWhenPreferredFails(testingContext *testing.T) {
	unpacked := writeUnpackedBinary(testingContext)
	preferred := filepath.Join(testingContext.TempDir(), "usr-bin")
	fallback := filepath.Join(testingContext.TempDir(), "usr-local-bin")
	// A directory named npc makes the open fail with EISDIR even when the tests run as root.
	if err := os.MkdirAll(filepath.Join(preferred, "npc"), 0755); err != nil {
		testingContext.Fatal(err)
	}
	if err := os.Mkdir(fallback, 0755); err != nil {
		testingContext.Fatal(err)
	}
	installed, err := copyStaticFileToDirs(unpacked, "npc", []string{preferred, fallback})
	if err != nil {
		testingContext.Fatal(err)
	}
	if want := filepath.Join(fallback, "npc"); installed != want {
		testingContext.Fatalf("installed path %q, want %q", installed, want)
	}
	info, err := os.Stat(installed)
	if err != nil || !info.Mode().IsRegular() {
		testingContext.Fatalf("fallback binary was not written: %v", err)
	}
}

func TestCopyStaticFileFailsWhenEveryDirectoryFails(testingContext *testing.T) {
	unpacked := writeUnpackedBinary(testingContext)
	root := testingContext.TempDir()
	var dirs []string
	for _, name := range []string{"a", "b"} {
		dirs = append(dirs, filepath.Join(root, name))
		if err := os.MkdirAll(filepath.Join(root, name, "npc"), 0755); err != nil {
			testingContext.Fatal(err)
		}
	}
	if installed, err := copyStaticFileToDirs(unpacked, "npc", dirs); err == nil || installed != "" {
		testingContext.Fatalf("want an error and no path, got %q, %v", installed, err)
	}
}

// The unit is rendered with stand-in cmd/cmdEscape helpers: the real ones live in the service library,
// and writing a real unit would need /etc/systemd and systemctl. Executable -> Path is the library's
// execPath(), which uses Config.Executable verbatim when it is set.
func TestSystemdUnitExecStartUsesInstalledBinary(testingContext *testing.T) {
	unpacked := writeUnpackedBinary(testingContext)
	binDir := filepath.Join(testingContext.TempDir(), "usr-bin")
	if err := os.Mkdir(binDir, 0755); err != nil {
		testingContext.Fatal(err)
	}
	installed, err := copyStaticFileToDirs(unpacked, "npc", []string{binDir})
	if err != nil {
		testingContext.Fatal(err)
	}
	unit, err := template.New("").Funcs(template.FuncMap{
		"cmd":       func(value string) string { return value },
		"cmdEscape": func(value string) string { return strings.Replace(value, " ", `\x20`, -1) },
	}).Parse(SystemdScript)
	if err != nil {
		testingContext.Fatal(err)
	}
	var rendered strings.Builder
	data := map[string]interface{}{
		"Path":        installed,
		"Description": "npc",
		"Arguments":   []string{"-server=127.0.0.1:8024", "-vkey=abc"},
	}
	if err := unit.Execute(&rendered, data); err != nil {
		testingContext.Fatal(err)
	}
	if !strings.Contains(rendered.String(), "\nExecStart="+installed+" -server=127.0.0.1:8024 -vkey=abc\n") {
		testingContext.Fatalf("ExecStart does not run the installed binary:\n%s", rendered.String())
	}
	if !strings.Contains(rendered.String(), "\nConditionFileIsExecutable="+installed+"\n") {
		testingContext.Fatalf("ConditionFileIsExecutable does not check the installed binary:\n%s", rendered.String())
	}
	if strings.Contains(rendered.String(), unpacked) {
		testingContext.Fatalf("unit still references the unpack directory:\n%s", rendered.String())
	}
}
