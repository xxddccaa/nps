package common

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivateFileDoesNotFollowSymlink(testingContext *testing.T) {
	directory := testingContext.TempDir()
	victim := filepath.Join(directory, "victim")
	if err := os.WriteFile(victim, []byte("unchanged"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	destination := filepath.Join(directory, "key")
	if err := os.Symlink(victim, destination); err != nil {
		testingContext.Skipf("symlinks unavailable: %v", err)
	}
	if err := WritePrivateFile(destination, []byte("new-key")); err != nil {
		testingContext.Fatal(err)
	}
	contents, err := os.ReadFile(victim)
	if err != nil || string(contents) != "unchanged" {
		testingContext.Fatal("private write followed a planted symlink")
	}
	info, err := os.Lstat(destination)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		testingContext.Fatal("destination is still a symlink")
	}
}

func TestPrivateFileReplacesPermissionsAndContents(testingContext *testing.T) {
	path := filepath.Join(testingContext.TempDir(), "key")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		testingContext.Fatal(err)
	}
	if err := WritePrivateFile(path, []byte("new")); err != nil {
		testingContext.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		testingContext.Fatalf("private file mode = %o", info.Mode().Perm())
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "new" {
		testingContext.Fatal("private file was not replaced")
	}
}

func TestNpcVkeyLivesBesideApplication(testingContext *testing.T) {
	if GetNpcVkeyPath() != filepath.Join(GetAppPath(), "npc_vkey.txt") {
		testingContext.Fatal("vkey is stored in the shared temporary directory")
	}
}
