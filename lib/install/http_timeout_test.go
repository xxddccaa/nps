package install

import (
	"io"
	"net/http"
	"testing"
	"time"
)

func TestVersionMetadataActuallyUsesConfiguredTimeout(testingContext *testing.T) {
	previousTimeout := metadataClient.Timeout
	metadataClient.Timeout = 20 * time.Millisecond
	defer func() { metadataClient.Timeout = previousTimeout }()
	withUpdateServer(testingContext, func(response http.ResponseWriter, request *http.Request) {
		select {
		case <-time.After(100 * time.Millisecond):
			io.WriteString(response, `{"tag_name":"v0.26.40"}`)
		case <-request.Context().Done():
		}
	})
	if _, err := fetchLatestVersion(); err == nil {
		testingContext.Fatal("metadata request ignored its configured timeout")
	}
}
