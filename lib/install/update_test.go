package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func updateArchive(testingContext *testing.T, name, content string) []byte {
	testingContext.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(compressed)
	if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(content))}); err != nil {
		testingContext.Fatal(err)
	}
	if _, err := archive.Write([]byte(content)); err != nil {
		testingContext.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		testingContext.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		testingContext.Fatal(err)
	}
	return buffer.Bytes()
}

func TestUpdateUsesOwnedDirectoryAndPreservesParent(testingContext *testing.T) {
	parent := filepath.Join(testingContext.TempDir(), "conf-package")
	if err := os.Mkdir(parent, 0700); err != nil {
		testingContext.Fatal(err)
	}
	keep := filepath.Join(parent, "keep")
	if err := os.WriteFile(keep, []byte("keep"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	archive := updateArchive(testingContext, "npc", "new")
	withUpdateServer(testingContext, func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/repos/xxddccaa/nps/releases/latest" {
			io.WriteString(response, `{"tag_name":"v0.26.40"}`)
		} else {
			response.Write(archive)
		}
	})
	root, err := downloadAndUnpack("client", parent)
	if err != nil {
		testingContext.Fatal(err)
	}
	if filepath.Dir(root) != parent || root == parent {
		testingContext.Errorf("update does not own a fresh child directory: %q", root)
	}
	if _, err := os.Stat(keep); err != nil {
		testingContext.Error("update deleted unrelated parent data")
	}
	if _, err := os.Stat(filepath.Join(root, "npc")); err != nil {
		testingContext.Errorf("extracted binary missing: %v", err)
	}
}

func TestUpdateRejectsTraversalArchive(testingContext *testing.T) {
	parent := testingContext.TempDir()
	root := filepath.Join(parent, "download")
	if err := os.Mkdir(root, 0700); err != nil {
		testingContext.Fatal(err)
	}
	victim := filepath.Join(parent, "victim")
	if err := os.WriteFile(victim, []byte("unchanged"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	archive := updateArchive(testingContext, "../victim", "replaced")
	withUpdateServer(testingContext, func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/repos/xxddccaa/nps/releases/latest" {
			io.WriteString(response, `{"tag_name":"v0.26.40"}`)
		} else {
			response.Write(archive)
		}
	})
	if _, err := downloadAndUnpack("client", root); err == nil {
		testingContext.Error("traversal archive accepted")
	}
	contents, _ := os.ReadFile(victim)
	if string(contents) != "unchanged" {
		testingContext.Error("archive overwrote data outside the extraction directory")
	}
}

func TestPackageReplacementDoesNotDeleteSourceDirectory(testingContext *testing.T) {
	root, destination := testingContext.TempDir(), testingContext.TempDir()
	name := "npc"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(root, name), []byte("new"), 0755); err != nil {
		testingContext.Fatal(err)
	}
	keep := filepath.Join(root, "keep")
	if err := os.WriteFile(keep, []byte("keep"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	if err := replaceBinFromPackage(root, destination, "npc"); err != nil {
		testingContext.Fatal(err)
	}
	if _, err := os.Stat(keep); err != nil {
		testingContext.Fatal("binary replacement deleted an unowned source directory")
	}
}

func TestExecutableReplacementStagesCopyAndPreservesSource(testingContext *testing.T) {
	root := testingContext.TempDir()
	source, destination := filepath.Join(root, "new"), filepath.Join(root, "running")
	if err := os.WriteFile(source, []byte("new"), 0755); err != nil {
		testingContext.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("old"), 0755); err != nil {
		testingContext.Fatal(err)
	}
	if err := replaceExecutable(source, destination); err != nil {
		testingContext.Fatal(err)
	}
	if _, err := os.Stat(source); err != nil {
		testingContext.Error("replacement moved the source instead of staging a copy")
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Stat(destination + ".old"); !os.IsNotExist(err) {
			testingContext.Error("Unix replacement unnecessarily moved the running file aside")
		}
	}
	contents, _ := os.ReadFile(destination)
	if string(contents) != "new" {
		testingContext.Fatal("replacement contents are incorrect")
	}
}

func TestUpdateReplacesRenamedExecutable(testingContext *testing.T) {
	root, destination := testingContext.TempDir(), testingContext.TempDir()
	name := "npc"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(root, name), []byte("new"), 0755); err != nil {
		testingContext.Fatal(err)
	}
	executable := filepath.Join(destination, "renamed-npc")
	if err := os.WriteFile(executable, []byte("old"), 0755); err != nil {
		testingContext.Fatal(err)
	}
	previousResolver, previousArguments := currentExecutable, os.Args
	defer func() { currentExecutable, os.Args = previousResolver, previousArguments }()
	currentExecutable = func() (string, error) { return executable, nil }
	os.Args = []string{executable}
	if err := replaceCurrentExecutable(root, "npc"); err != nil {
		testingContext.Fatal(err)
	}
	contents, _ := os.ReadFile(executable)
	if string(contents) != "new" {
		testingContext.Fatal("update targeted the stock filename instead of the running executable")
	}
}
