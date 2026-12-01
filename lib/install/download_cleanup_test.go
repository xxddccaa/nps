package install

import (
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestInterruptedUpdateCleansOnlyItsOwnedDirectory(testingContext *testing.T) {
	parent := testingContext.TempDir()
	previousTimeout := updateDownloadTimeout
	updateDownloadTimeout = 40 * time.Millisecond
	defer func() { updateDownloadTimeout = previousTimeout }()
	archive := updateArchive(testingContext, "npc", "new")
	withUpdateServer(testingContext, func(response http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/repos/xxddccaa/nps/releases/latest" {
			io.WriteString(response, `{"tag_name":"v0.26.40"}`)
			return
		}
		response.Write(archive[:12])
		response.(http.Flusher).Flush()
		<-request.Context().Done()
	})
	if _, err := downloadAndUnpack("client", parent); err == nil {
		testingContext.Fatal("stalled download did not time out")
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		testingContext.Fatalf("interrupted update leaked an extraction directory: %v, %v", entries, err)
	}
}
