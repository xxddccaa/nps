package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ehang.io/nps/lib/version"
)

func TestReleaseAssetName(t *testing.T) {
	for _, tc := range []struct{ os, arch, arm, want string }{
		{"linux", "amd64", "", "linux_amd64_client.tar.gz"},
		{"linux", "arm", "5", "linux_arm_v5_client.tar.gz"},
		{"linux", "arm", "6", "linux_arm_v6_client.tar.gz"},
		{"linux", "arm", "7", "linux_arm_v7_client.tar.gz"},
		{"freebsd", "arm", "7", "freebsd_arm_client.tar.gz"},
		{"windows", "386", "", "windows_386_client.tar.gz"},
		{"darwin", "arm64", "", "darwin_arm64_client.tar.gz"},
		{"linux", "mips64le", "", "linux_mips64le_client.tar.gz"},
	} {
		got, err := releaseAssetName(tc.os, tc.arch, tc.arm, "client")
		if err != nil || got != tc.want {
			t.Fatalf("%+v: %q %v", tc, got, err)
		}
	}
	if _, err := releaseAssetName("linux", "arm", "", "client"); err == nil {
		t.Fatal("missing ARM version accepted")
	}
	if _, err := releaseAssetName("linux", "amd64", "", "unknown"); err == nil {
		t.Fatal("unknown binary accepted")
	}
}

type rewriteTransport struct {
	base *url.URL
	t    *testing.T
}

func (r rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.Contains(req.URL.Path, "/"+version.Repository+"/") {
		r.t.Errorf("wrong update repository: %s", req.URL)
	}
	clone := req.Clone(req.Context())
	u := *req.URL
	u.Scheme, u.Host = r.base.Scheme, r.base.Host
	clone.URL = &u
	return http.DefaultTransport.RoundTrip(clone)
}

func withUpdateServer(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	old := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: rewriteTransport{u, t}}
	t.Cleanup(func() { http.DefaultClient = old })
}

func TestReleaseDownloadFromOwnRepository(t *testing.T) {
	asset, _ := releaseAssetName(runtime.GOOS, runtime.GOARCH, buildGOARM(), "client")
	executable := "npc"
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	var packed bytes.Buffer
	gz := gzip.NewWriter(&packed)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: executable, Mode: 0755, Size: 4})
	tw.Write([]byte("test"))
	tw.Close()
	gz.Close()
	withUpdateServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/xxddccaa/nps/releases/latest":
			io.WriteString(w, `{"tag_name":"v0.26.39"}`)
		case "/xxddccaa/nps/releases/download/v0.26.39/SHA256SUMS":
			io.WriteString(w, checksumLine(asset, packed.Bytes()))
		case "/xxddccaa/nps/releases/download/v0.26.39/" + asset:
			w.Write(packed.Bytes())
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	if v, err := fetchLatestVersion(); err != nil || v != "v0.26.39" {
		t.Fatalf("version: %q %v", v, err)
	}
	dir, err := downloadAndUnpack("client", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, executable))
	if err != nil || string(b) != "test" {
		t.Fatalf("download: %q %v", b, err)
	}
}

func TestReleaseErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"missing", "", 404}, {"malformed", "{", 200}, {"empty", `{}`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withUpdateServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) })
			if _, err := fetchLatestVersion(); err == nil {
				t.Fatal("expected version error")
			}
			if _, err := downloadAndUnpack("client", t.TempDir()); err == nil {
				t.Fatal("expected download error")
			}
		})
	}
}
