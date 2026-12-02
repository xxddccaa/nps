package proxy

import (
	"bufio"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/file"
)

type failingBridge struct{}

func TestIpWhitelistAcceptsOriginalPassword(t *testing.T) {
	const domain = "password.errpage.test"
	const password = `pw&<>"'+#&amp;`
	storeHost(t, -7003, domain, true)
	host, err := file.GetDb().GetHostById(-7003)
	if err != nil {
		t.Fatal(err)
	}
	host.Client.IpWhitePass = html.EscapeString(password)
	t.Cleanup(func() {
		file.GetDb().JsonDb.Clients.Delete(host.Client.Id)
		if host.Client.Rate != nil {
			host.Client.Rate.Stop()
		}
	})
	server := NewHttp(nil, nil, 0, 0, false, 0)
	response := serveHttp(t, server, "POST /authIp?pass="+url.QueryEscape(password)+" HTTP/1.1\r\nHost: "+domain+"\r\n\r\n")
	if !strings.Contains(response, `"success":true`) {
		t.Fatalf("whitelist response = %q", response)
	}
}

func (failingBridge) SendLinkInfo(int, *conn.Link, *file.Tunnel) (net.Conn, error) {
	return nil, errors.New("client offline")
}

func serveHttp(t *testing.T, s *httpServer, raw string) string {
	t.Helper()
	r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	cli, srv := net.Pipe()
	defer cli.Close()
	go s.handleHttp(conn.NewConn(srv), r, bufio.NewReader(srv))
	_ = cli.SetReadDeadline(time.Now().Add(3 * time.Second))
	b, _ := io.ReadAll(cli)
	return string(b)
}

func storeHost(t *testing.T, id int, host string, ipWhite bool) {
	t.Helper()
	cl := file.NewClient("errpage"+host, true, true)
	cl.Id = id
	cl.IpWhite = ipWhite
	cl.IpWhitePass = "right-pass"
	h := &file.Host{Id: id, Host: host, Location: "/", Client: cl, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:1"}}
	file.GetDb().JsonDb.Hosts.Store(id, h)
	t.Cleanup(func() { file.GetDb().JsonDb.Hosts.Delete(id) })
}

// The IP-whitelist pages used to overwrite the server-wide errorContent, so
// after one /authIp request every host's error page showed that JSON (with the
// last visitor's IP for the auth page), always under a 404 status.
func TestIpWhitelistPagesDoNotLeakIntoOtherHosts(t *testing.T) {
	storeHost(t, -7001, "auth.errpage.test", true)
	storeHost(t, -7002, "plain.errpage.test", false)
	s := NewHttp(nil, nil, 0, 0, false, 0)
	s.bridge = failingBridge{}
	s.errorContent = []byte("nps 404")

	auth := serveHttp(t, s, "GET /authIp?pass=wrong HTTP/1.1\r\nHost: auth.errpage.test\r\n\r\n")
	if !strings.HasPrefix(auth, "HTTP/1.1 200") || !strings.Contains(auth, `"success":false`) {
		t.Fatalf("authIp response = %q", auth)
	}
	page := serveHttp(t, s, "GET / HTTP/1.1\r\nHost: auth.errpage.test\r\n\r\n")
	if !strings.HasPrefix(page, "HTTP/1.1 401") {
		t.Fatalf("auth page status = %.40q", page)
	}

	plain := serveHttp(t, s, "GET / HTTP/1.1\r\nHost: plain.errpage.test\r\n\r\n")
	if !strings.Contains(plain, "nps 404") || strings.Contains(plain, "success") || strings.Contains(plain, "<html") {
		t.Fatalf("other host's error page changed: %q", plain)
	}
}
