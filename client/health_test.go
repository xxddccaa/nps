package client

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"ehang.io/nps/lib/file"
)

type healthResponseBody struct {
	io.Reader
	closed bool
}

func (body *healthResponseBody) Close() error { body.closed = true; return nil }

type healthTransport struct {
	status int
	bodies []*healthResponseBody
}

func (transport *healthTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	body := &healthResponseBody{Reader: strings.NewReader("health")}
	transport.bodies = append(transport.bodies, body)
	return &http.Response{StatusCode: transport.status, Body: body, Header: make(http.Header)}, nil
}

func TestHTTPHealthCheckClosesAllResponseBodies(testingContext *testing.T) {
	previousTransport := http.DefaultTransport
	defer func() { http.DefaultTransport = previousTransport }()
	for _, status := range []int{http.StatusOK, http.StatusServiceUnavailable} {
		transport := &healthTransport{status: status}
		http.DefaultTransport = transport
		check(&file.Health{HealthCheckType: "http", HealthCheckTarget: "first:80,second:80", HealthCheckTimeout: 1, HealthMaxFail: 10, HealthMap: make(map[string]int)})
		if len(transport.bodies) != 2 {
			testingContext.Fatal("health targets were not checked")
		}
		for _, body := range transport.bodies {
			if !body.closed {
				testingContext.Errorf("HTTP %d response body was not closed", status)
			}
		}
	}
}
