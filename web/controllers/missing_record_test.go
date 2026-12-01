package controllers_test

import (
	"net/url"
	"testing"
)

func TestMissingRecordsReportFailure(t *testing.T) {
	for _, path := range []string{"/client/edit", "/client/del", "/client/changestatus", "/index/edit", "/index/copy", "/index/del", "/index/start", "/index/stop", "/index/edithost", "/index/delhost", "/index/hoststart", "/index/hoststop"} {
		t.Run(path, func(t *testing.T) {
			result := ajax(t, loginAdmin(t), path, url.Values{"id": {"999999999"}})
			if result.Status(t) != 0 {
				t.Fatalf("missing record reported success: %s", result.Body)
			}
		})
	}
}
