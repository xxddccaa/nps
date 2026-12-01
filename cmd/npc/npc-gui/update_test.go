package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"ehang.io/nps/lib/version"
)

type updateTestTransport func(*http.Request) (*http.Response, error)

func (transport updateTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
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
