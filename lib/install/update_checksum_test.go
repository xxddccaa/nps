package install

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func clientAssetName(testingContext *testing.T) string {
	testingContext.Helper()
	name, err := releaseAssetName(runtime.GOOS, runtime.GOARCH, buildGOARM(), "client")
	if err != nil {
		testingContext.Skip(err)
	}
	return name
}

func checksumLine(name string, data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]) + "  " + name + "\n"
}

// serveRelease answers the latest-version query, the checksum list and the
// archive. A nil sums means the release has no SHA256SUMS asset at all.
func serveRelease(testingContext *testing.T, archive []byte, sums *string) {
	testingContext.Helper()
	withUpdateServer(testingContext, func(response http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/repos/xxddccaa/nps/releases/latest":
			io.WriteString(response, `{"tag_name":"v0.26.40"}`)
		case strings.HasSuffix(request.URL.Path, "/SHA256SUMS"):
			if sums == nil {
				http.NotFound(response, request)
				return
			}
			io.WriteString(response, *sums)
		default:
			response.Write(archive)
		}
	})
}

func assertNothingLeft(testingContext *testing.T, parent string) {
	testingContext.Helper()
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		testingContext.Fatalf("rejected update left files behind: %v, %v", entries, err)
	}
}

func TestUpdateAcceptsMatchingChecksum(testingContext *testing.T) {
	parent := testingContext.TempDir()
	archive := updateArchive(testingContext, "npc", "new")
	sums := "0000  other.tar.gz\n" + checksumLine(clientAssetName(testingContext), archive)
	serveRelease(testingContext, archive, &sums)
	root, err := downloadAndUnpack("client", parent)
	if err != nil {
		testingContext.Fatal(err)
	}
	contents, err := os.ReadFile(filepath.Join(root, "npc"))
	if err != nil || string(contents) != "new" {
		testingContext.Fatalf("unpacked %q, %v", contents, err)
	}
	entries, _ := os.ReadDir(parent)
	if len(entries) != 1 {
		testingContext.Fatalf("download staging file was not removed: %v", entries)
	}
}

func TestUpdateRejectsChecksumMismatch(testingContext *testing.T) {
	parent := testingContext.TempDir()
	archive := updateArchive(testingContext, "npc", "tampered")
	sums := checksumLine(clientAssetName(testingContext), updateArchive(testingContext, "npc", "genuine"))
	serveRelease(testingContext, archive, &sums)
	if _, err := downloadAndUnpack("client", parent); err == nil {
		testingContext.Fatal("archive that does not match SHA256SUMS was accepted")
	}
	assertNothingLeft(testingContext, parent)
}

func TestUpdateRejectsMissingChecksumFile(testingContext *testing.T) {
	parent := testingContext.TempDir()
	serveRelease(testingContext, updateArchive(testingContext, "npc", "new"), nil)
	if _, err := downloadAndUnpack("client", parent); err == nil {
		testingContext.Fatal("update without SHA256SUMS was accepted")
	}
	assertNothingLeft(testingContext, parent)
}

func TestUpdateRejectsMissingChecksumEntry(testingContext *testing.T) {
	parent := testingContext.TempDir()
	archive := updateArchive(testingContext, "npc", "new")
	sums := checksumLine("linux_amd64_server.tar.gz", archive)
	if clientAssetName(testingContext) == "linux_amd64_server.tar.gz" {
		testingContext.Skip("asset name collision")
	}
	serveRelease(testingContext, archive, &sums)
	if _, err := downloadAndUnpack("client", parent); err == nil {
		testingContext.Fatal("update whose asset is absent from SHA256SUMS was accepted")
	}
	assertNothingLeft(testingContext, parent)
}

func TestParseChecksumList(testingContext *testing.T) {
	good := strings.Repeat("ab", 32)
	other := strings.Repeat("cd", 32)
	for _, testCase := range []struct {
		name, list string
		want       string
		wantErr    bool
	}{
		{"text mode", good + "  a.tar.gz\n", good, false},
		{"binary mode marker", good + " *a.tar.gz\n", good, false},
		{"crlf line endings", other + "  b\r\n" + good + "  a.tar.gz\r\n", good, false},
		{"uppercase digest", strings.ToUpper(good) + "  a.tar.gz\n", good, false},
		{"same digest repeated", good + "  a.tar.gz\n" + good + "  a.tar.gz\n", good, false},
		{"conflicting digests", good + "  a.tar.gz\n" + other + "  a.tar.gz\n", "", true},
		{"asset missing", other + "  b.tar.gz\n", "", true},
		{"prefix of another name is not a match", good + "  xa.tar.gz\n", "", true},
		{"path-qualified name is not a match", good + "  dist/a.tar.gz\n", "", true},
		{"short digest", "abcd  a.tar.gz\n", "", true},
		{"non-hex digest", strings.Repeat("zz", 32) + "  a.tar.gz\n", "", true},
		{"empty list", "", "", true},
	} {
		testingContext.Run(testCase.name, func(testingContext *testing.T) {
			digest, err := parseChecksumList(strings.NewReader(testCase.list), "a.tar.gz")
			if testCase.wantErr {
				if err == nil {
					testingContext.Fatalf("accepted: %x", digest)
				}
				return
			}
			if err != nil || hex.EncodeToString(digest) != testCase.want {
				testingContext.Fatalf("got %x, %v", digest, err)
			}
		})
	}
}

func TestParseChecksumListRejectsOversizedInput(testingContext *testing.T) {
	good := strings.Repeat("ab", 32)
	huge := strings.Repeat("# padding\n", int(maxChecksumListBytes/10)+10) + good + "  a.tar.gz\n"
	if _, err := parseChecksumList(strings.NewReader(huge), "a.tar.gz"); err == nil {
		testingContext.Fatal("oversized checksum list accepted")
	}
}
