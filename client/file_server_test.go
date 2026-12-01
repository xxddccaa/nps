package client

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalFileServerRejectsEmptyRoot(testingContext *testing.T) {
	if _, err := newLocalFileHandler("", ""); err == nil {
		testingContext.Fatal("empty local_path exposed the working directory")
	}
}

func TestLocalFileServerRejectsRootReplacedBySymlink(testingContext *testing.T) {
	parent := testingContext.TempDir()
	root := filepath.Join(parent, "root")
	if err := os.Mkdir(root, 0700); err != nil {
		testingContext.Fatal(err)
	}
	handler, err := newLocalFileHandler(root, "")
	if err != nil {
		testingContext.Fatal(err)
	}
	outside := testingContext.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("private"), 0600); err != nil {
		testingContext.Fatal(err)
	}
	if err := os.Remove(root); err != nil {
		testingContext.Fatal(err)
	}
	if err := os.Symlink(outside, root); err != nil {
		testingContext.Skipf("symlinks unavailable: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/secret", nil))
	if response.Code == http.StatusOK {
		testingContext.Fatal("replacement root symlink exposes outside files")
	}
}

func TestLocalFileServerHidesPrivateFilesAndSymlinks(testingContext *testing.T) {
	root := testingContext.TempDir()
	outside := testingContext.TempDir()
	for path, contents := range map[string]string{filepath.Join(root, "readme.txt"): "public", filepath.Join(root, ".secret"): "private", filepath.Join(outside, "outside.txt"): "outside"} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			testingContext.Fatal(err)
		}
	}
	paths := []string{"/.secret"}
	if err := os.Symlink(filepath.Join(outside, "outside.txt"), filepath.Join(root, "linked.txt")); err == nil {
		paths = append(paths, "/linked.txt")
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked-dir")); err == nil {
		paths = append(paths, "/linked-dir/outside.txt")
	}
	if err := os.Symlink(filepath.Join(root, ".secret"), filepath.Join(root, "inside-link")); err == nil {
		paths = append(paths, "/inside-link")
	}
	handler, err := newLocalFileHandler(root, "")
	if err != nil {
		testingContext.Fatal(err)
	}
	for _, path := range paths {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code == http.StatusOK {
			testingContext.Errorf("private path %q is accessible: %s", path, response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readme.txt", nil))
	if response.Code != http.StatusOK || response.Body.String() != "public" {
		testingContext.Fatal("public file is not served")
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(response.Body.String(), ".secret") || strings.Contains(response.Body.String(), "linked") || strings.Contains(response.Body.String(), "inside-link") {
		testingContext.Fatal("directory listing exposes private entries")
	}
}
