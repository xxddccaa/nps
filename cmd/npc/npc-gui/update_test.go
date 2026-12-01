package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ehang.io/nps/lib/version"
)

type updateTestTransport func(*http.Request) (*http.Response, error)

func (transport updateTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

type guiTestZipEntry struct {
	name string
	mode os.FileMode
	data string
}

func makeGUIUpdateZip(testHandle *testing.T, entries []guiTestZipEntry) []byte {
	testHandle.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Store}
		header.SetMode(entry.mode)
		output, err := writer.CreateHeader(header)
		if err != nil {
			testHandle.Fatal(err)
		}
		if _, err := io.WriteString(output, entry.data); err != nil {
			testHandle.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		testHandle.Fatal(err)
	}
	return buffer.Bytes()
}

func TestGUIArchiveIntegrityAndIsolation(testHandle *testing.T) {
	archive := makeGUIUpdateZip(testHandle, []guiTestZipEntry{{name: "npc-gui" + guiExeExt(), data: "new executable"}})
	digest := fmt.Sprintf("%x", sha256.Sum256(archive))
	assetName := guiAssetName()
	validSums := digest + "  " + assetName + "\n"
	testCases := []struct {
		name      string
		sums      string
		missing   bool
		httpError string
		timeout   string
		wantErr   bool
	}{
		{name: "verified archive", sums: validSums},
		{name: "binary marker", sums: digest + " *" + assetName + "\r\n"},
		{name: "missing manifest asset", missing: true, wantErr: true},
		{name: "missing exact filename", sums: digest + "  ./" + assetName + "\n", wantErr: true},
		{name: "invalid digest", sums: "invalid  " + assetName + "\n", wantErr: true},
		{name: "extra columns", sums: validSums[:len(validSums)-1] + " extra\n", wantErr: true},
		{name: "conflicting duplicate", sums: validSums + strings.Repeat("0", 64) + "  " + assetName + "\n", wantErr: true},
		{name: "digest mismatch", sums: strings.Repeat("0", 64) + "  " + assetName + "\n", wantErr: true},
		{name: "manifest HTTP error", sums: validSums, httpError: "SHA256SUMS", wantErr: true},
		{name: "manifest timeout", sums: validSums, timeout: "SHA256SUMS", wantErr: true},
		{name: "archive HTTP error", sums: validSums, httpError: assetName, wantErr: true},
		{name: "archive timeout", sums: validSums, timeout: assetName, wantErr: true},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			tempRoot := testHandle.TempDir()
			for _, variable := range []string{"TMPDIR", "TMP", "TEMP"} {
				testHandle.Setenv(variable, tempRoot)
			}
			executable := filepath.Join(tempRoot, "renamed-client")
			if err := os.WriteFile(executable, []byte("original"), 0o755); err != nil {
				testHandle.Fatal(err)
			}
			existingDir := filepath.Join(tempRoot, "npc-gui-update")
			if err := os.Mkdir(existingDir, 0o700); err != nil {
				testHandle.Fatal(err)
			}
			sentinel := filepath.Join(existingDir, "user-file")
			if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
				testHandle.Fatal(err)
			}
			release := &ghRelease{Assets: []ghAsset{{Name: assetName, BrowserDownloadURL: "https://example.test/release/" + assetName}}}
			if !testCase.missing {
				release.Assets = append(release.Assets, ghAsset{Name: "SHA256SUMS", BrowserDownloadURL: "https://example.test/release/SHA256SUMS"})
			}
			originalTransport := http.DefaultTransport
			http.DefaultTransport = updateTestTransport(func(request *http.Request) (*http.Response, error) {
				name := filepath.Base(request.URL.Path)
				if name == testCase.timeout {
					return nil, context.DeadlineExceeded
				}
				status := http.StatusOK
				if name == testCase.httpError {
					status = http.StatusServiceUnavailable
				}
				payload := archive
				if name == "SHA256SUMS" {
					payload = []byte(testCase.sums)
				} else if name != assetName {
					testHandle.Fatalf("unexpected download: %s", request.URL)
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})
			testHandle.Cleanup(func() { http.DefaultTransport = originalTransport })
			err := installGUIRelease(release, executable)
			if (err != nil) != testCase.wantErr {
				testHandle.Fatalf("install error = %v, want error %v", err, testCase.wantErr)
			}
			contents, readErr := os.ReadFile(executable)
			if readErr != nil {
				testHandle.Fatal(readErr)
			}
			want := "new executable"
			if testCase.wantErr {
				want = "original"
				if _, err := os.Stat(executable + ".old"); !os.IsNotExist(err) {
					testHandle.Fatalf("failed download entered replacement: %v", err)
				}
			}
			if string(contents) != want {
				testHandle.Fatalf("executable = %q, want %q", contents, want)
			}
			if contents, err := os.ReadFile(sentinel); err != nil || string(contents) != "keep" {
				testHandle.Fatalf("existing temporary files changed: %q, %v", contents, err)
			}
			leftovers, err := filepath.Glob(filepath.Join(tempRoot, "npc-gui-update-*"))
			if err != nil || len(leftovers) != 0 {
				testHandle.Fatalf("private update directories leaked: %v, %v", leftovers, err)
			}
		})
	}
}

func TestGUIZipSafetyAndSelection(testHandle *testing.T) {
	name := "npc-gui" + guiExeExt()
	otherPlatform := "npc-gui.exe"
	if guiExeExt() == ".exe" {
		otherPlatform = "npc-gui"
	}
	testCases := []struct {
		name    string
		entries []guiTestZipEntry
		wantErr bool
	}{
		{name: "nested executable", entries: []guiTestZipEntry{{name: "app/Contents/MacOS/" + name, data: "new executable"}}},
		{name: "ignore renamed destination", entries: []guiTestZipEntry{{name: "renamed-client", data: "wrong"}, {name: name, data: "new executable"}}},
		{name: "traversal", entries: []guiTestZipEntry{{name: "../" + name}}, wantErr: true},
		{name: "backslash traversal", entries: []guiTestZipEntry{{name: "..\\" + name}}, wantErr: true},
		{name: "absolute path", entries: []guiTestZipEntry{{name: "/" + name}}, wantErr: true},
		{name: "drive path", entries: []guiTestZipEntry{{name: "C:/" + name}}, wantErr: true},
		{name: "unsafe unrelated entry", entries: []guiTestZipEntry{{name: name}, {name: "../other"}}, wantErr: true},
		{name: "directory executable", entries: []guiTestZipEntry{{name: name + "/", mode: os.ModeDir}}, wantErr: true},
		{name: "symlink executable", entries: []guiTestZipEntry{{name: name, mode: os.ModeSymlink, data: "other"}}, wantErr: true},
		{name: "wrong platform", entries: []guiTestZipEntry{{name: otherPlatform}}, wantErr: true},
		{name: "renamed executable only", entries: []guiTestZipEntry{{name: "renamed-client"}}, wantErr: true},
		{name: "duplicate executable", entries: []guiTestZipEntry{{name: "one/" + name}, {name: "two/" + name}}, wantErr: true},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			root := testHandle.TempDir()
			archive := filepath.Join(root, "bundle.zip")
			executable := filepath.Join(root, "renamed-client")
			if err := os.WriteFile(archive, makeGUIUpdateZip(testHandle, testCase.entries), 0o600); err != nil {
				testHandle.Fatal(err)
			}
			if err := os.WriteFile(executable, []byte("original"), 0o755); err != nil {
				testHandle.Fatal(err)
			}
			err := replaceFromZip(archive, executable, root)
			if (err != nil) != testCase.wantErr {
				testHandle.Fatalf("ZIP error = %v, want error %v", err, testCase.wantErr)
			}
			want := "new executable"
			if testCase.wantErr {
				want = "original"
			}
			contents, err := os.ReadFile(executable)
			if err != nil || string(contents) != want {
				testHandle.Fatalf("selected executable = %q, want %q: %v", contents, want, err)
			}
		})
	}
}

func mockGUIRelease(testHandle *testing.T, release ghRelease) {
	testHandle.Helper()
	payload, err := json.Marshal(release)
	if err != nil {
		testHandle.Fatal(err)
	}
	originalTransport := http.DefaultTransport
	http.DefaultTransport = updateTestTransport(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Host != "api.github.com" {
			testHandle.Fatalf("unexpected release request: %s %s", request.Method, request.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(payload))}, nil
	})
	testHandle.Cleanup(func() { http.DefaultTransport = originalTransport })
}

func TestGUIUpdaterRepository(testHandle *testing.T) {
	if updateRepo != version.Repository {
		testHandle.Fatalf("updater repository = %q, want %q", updateRepo, version.Repository)
	}
	if updateAPIURL != "https://api.github.com/repos/"+version.Repository+"/releases/latest" {
		testHandle.Fatalf("unexpected release API: %s", updateAPIURL)
	}
	if updateDownBase != "https://github.com/"+version.Repository+"/releases/download" {
		testHandle.Fatalf("unexpected release download base: %s", updateDownBase)
	}
}

func TestGUIUpdaterVersionAndPlatform(testHandle *testing.T) {
	testCases := []struct {
		name       string
		latest     string
		assetName  string
		download   string
		wantUpdate bool
	}{
		{name: "new minor", latest: "0.27.0", assetName: guiAssetName(), download: "https://example.test/gui.zip", wantUpdate: true},
		{name: "large minor", latest: "0.100.0", assetName: guiAssetName(), download: "https://example.test/gui.zip", wantUpdate: true},
		{name: "older minor with large patch", latest: "0.9.100", assetName: guiAssetName(), download: "https://example.test/gui.zip"},
		{name: "new prerelease", latest: "0.27.0-rc1", assetName: guiAssetName(), download: "https://example.test/gui.zip", wantUpdate: true},
		{name: "same version", latest: version.VERSION, assetName: guiAssetName(), download: "https://example.test/gui.zip"},
		{name: "missing platform asset", latest: "0.26.40", assetName: "unrelated.zip", download: "https://example.test/unrelated.zip"},
		{name: "empty asset URL", latest: "0.26.40", assetName: guiAssetName()},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			mockGUIRelease(testHandle, ghRelease{
				TagName: "v" + testCase.latest, Body: "release notes", PublishedAt: "2026-12-01T00:00:00Z",
				Assets: []ghAsset{{Name: testCase.assetName, BrowserDownloadURL: testCase.download}},
			})
			info, err := (&App{}).CheckForUpdate()
			if err != nil {
				testHandle.Fatal(err)
			}
			if info.UpdateAvailable != testCase.wantUpdate {
				testHandle.Fatalf("update available = %v, want %v for %s -> %s", info.UpdateAvailable, testCase.wantUpdate, info.CurrentVersion, info.LatestVersion)
			}
			if info.CurrentVersion != version.VERSION || info.LatestVersion != testCase.latest || info.ReleaseNotes != "release notes" {
				testHandle.Fatalf("unexpected release info: %#v", info)
			}
		})
	}
}

func TestRemoveUpdateBackup(testHandle *testing.T) {
	root := testHandle.TempDir()
	executable := filepath.Join(root, "npc-gui.exe")
	backup := executable + ".old"
	neighbour := filepath.Join(root, "other.old")
	for _, name := range []string{executable, backup, neighbour} {
		if err := os.WriteFile(name, []byte("data"), 0o600); err != nil {
			testHandle.Fatal(err)
		}
	}
	if err := removeUpdateBackup(executable, 1, 0); err != nil {
		testHandle.Fatal(err)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		testHandle.Fatalf("backup of the running executable was kept: %v", err)
	}
	for _, name := range []string{executable, neighbour} {
		if _, err := os.Stat(name); err != nil {
			testHandle.Fatalf("unrelated file removed: %v", err)
		}
	}
	if err := removeUpdateBackup(executable, 1, 0); err != nil {
		testHandle.Fatalf("missing backup must not be an error: %v", err)
	}
}

func TestRemoveUpdateBackupRetriesWhileLocked(testHandle *testing.T) {
	root := testHandle.TempDir()
	executable := filepath.Join(root, "npc-gui.exe")
	backup := executable + ".old"
	// A non-empty directory cannot be removed, which stands in for the sharing violation
	// Windows reports while the previous process is still exiting.
	if err := os.MkdirAll(backup, 0o700); err != nil {
		testHandle.Fatal(err)
	}
	blocker := filepath.Join(backup, "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		testHandle.Fatal(err)
	}
	if err := removeUpdateBackup(executable, 2, time.Millisecond); err == nil {
		testHandle.Fatal("permanently locked backup must be reported")
	}
	go func() {
		time.Sleep(30 * time.Millisecond)
		_ = os.Remove(blocker)
	}()
	if err := removeUpdateBackup(executable, 100, 10*time.Millisecond); err != nil {
		testHandle.Fatalf("backup not removed after the lock cleared: %v", err)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		testHandle.Fatalf("backup still present: %v", err)
	}
}

func TestGUIAssetNameMatchesReleaseScript(testHandle *testing.T) {
	// The release packaging script publishes exactly this name; renaming either side breaks updates.
	if got := guiAssetNameFor("windows", "amd64"); got != "npc-gui-windows-amd64.zip" {
		testHandle.Fatalf("Windows asset name = %q", got)
	}
	if got := guiAssetName(); got != guiAssetNameFor(runtime.GOOS, runtime.GOARCH) {
		testHandle.Fatalf("running platform asset name = %q", got)
	}
}
