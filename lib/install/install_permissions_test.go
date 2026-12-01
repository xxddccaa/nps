package install

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func skipWithoutUnixModes(testingContext *testing.T) {
	testingContext.Helper()
	if runtime.GOOS == "windows" {
		testingContext.Skip("POSIX permission bits are not enforced on Windows")
	}
}

func assertMode(testingContext *testing.T, path string, want os.FileMode) {
	testingContext.Helper()
	info, err := os.Stat(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		testingContext.Errorf("%s mode %o, want %o", path, got, want)
	}
}

func writeConfigTree(testingContext *testing.T) string {
	testingContext.Helper()
	source := filepath.Join(testingContext.TempDir(), "conf")
	if err := os.MkdirAll(filepath.Join(source, "nested"), 0755); err != nil {
		testingContext.Fatal(err)
	}
	for _, name := range []string{"nps.conf", "nested/extra.json"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte("web_password=secret\n"), 0644); err != nil {
			testingContext.Fatal(err)
		}
	}
	return source
}

func TestCopyDirCreatesPrivateFiles(testingContext *testing.T) {
	skipWithoutUnixModes(testingContext)
	source := writeConfigTree(testingContext)
	destination := filepath.Join(testingContext.TempDir(), "conf")
	if err := os.Mkdir(destination, 0700); err != nil {
		testingContext.Fatal(err)
	}
	if err := CopyDir(source, destination); err != nil {
		testingContext.Fatal(err)
	}
	assertMode(testingContext, filepath.Join(destination, "nps.conf"), 0600)
	assertMode(testingContext, filepath.Join(destination, "nested", "extra.json"), 0600)
	assertMode(testingContext, filepath.Join(destination, "nested"), 0700)
}

func TestCopyDirTightensExistingLooseFile(testingContext *testing.T) {
	skipWithoutUnixModes(testingContext)
	source := writeConfigTree(testingContext)
	destination := filepath.Join(testingContext.TempDir(), "conf")
	if err := os.Mkdir(destination, 0700); err != nil {
		testingContext.Fatal(err)
	}
	loose := filepath.Join(destination, "nps.conf")
	if err := os.WriteFile(loose, []byte("old"), 0666); err != nil {
		testingContext.Fatal(err)
	}
	os.Chmod(loose, 0666)
	if err := CopyDir(source, destination); err != nil {
		testingContext.Fatal(err)
	}
	assertMode(testingContext, loose, 0600)
}

func TestInstallConfigIsPrivate(testingContext *testing.T) {
	skipWithoutUnixModes(testingContext)
	source := writeConfigTree(testingContext)
	destination := filepath.Join(testingContext.TempDir(), "etc-nps", "conf")
	if err := installConfig(source, destination); err != nil {
		testingContext.Fatal(err)
	}
	assertMode(testingContext, destination, 0700)
	assertMode(testingContext, filepath.Join(destination, "nps.conf"), 0600)
}

func TestPrepareLogFileCreatesGroupReadableFile(testingContext *testing.T) {
	skipWithoutUnixModes(testingContext)
	path := filepath.Join(testingContext.TempDir(), "nps.log")
	if err := prepareLogFile(path); err != nil {
		testingContext.Fatal(err)
	}
	assertMode(testingContext, path, 0640)
}

func TestPrepareLogFileTightensWithoutTruncating(testingContext *testing.T) {
	skipWithoutUnixModes(testingContext)
	path := filepath.Join(testingContext.TempDir(), "nps.log")
	if err := os.WriteFile(path, []byte("history\n"), 0666); err != nil {
		testingContext.Fatal(err)
	}
	os.Chmod(path, 0777)
	if err := prepareLogFile(path); err != nil {
		testingContext.Fatal(err)
	}
	assertMode(testingContext, path, 0640)
	contents, _ := os.ReadFile(path)
	if string(contents) != "history\n" {
		testingContext.Fatalf("existing log was modified: %q", contents)
	}
}
