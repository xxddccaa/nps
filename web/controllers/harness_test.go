package controllers_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ehang.io/nps/bridge"
	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/file"
	"ehang.io/nps/server"
	"ehang.io/nps/web"
	"ehang.io/nps/web/routers"
	"github.com/astaxie/beego"
	"github.com/astaxie/beego/logs"
)

const (
	adminUser = "admin"
	adminPass = "admin-test-pass"
)

var testServer *httptest.Server

const testConf = `appname = nps
runmode = pro
web_username=admin
web_password=admin-test-pass
web_port=18081
web_ip=127.0.0.1
web_base_url=
auth_key=test-auth-key
auth_crypt_key=1234567812345678
public_vkey=
bridge_port=18024
http_proxy_port=
https_proxy_port=
allow_user_login=true
allow_user_register=false
allow_user_change_username=false
open_captcha=false
allow_ports=
`

// TestMain boots the real beego router once against a throwaway config
// directory; beego and the file DB are process-wide singletons.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nps-web-test")
	if err != nil {
		panic(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "conf"), 0700); err != nil {
		panic(err)
	}
	confPath := filepath.Join(dir, "conf", "nps.conf")
	if err := os.WriteFile(confPath, []byte(testConf), 0600); err != nil {
		panic(err)
	}
	common.ConfPath = dir
	if err := beego.LoadAppConfig("ini", confPath); err != nil {
		panic(err)
	}
	logs.SetLevel(logs.LevelEmergency)
	beego.BConfig.Log.AccessLogs = false
	beego.BConfig.WebConfig.Session.SessionOn = true
	web.InitBeegoAssets()
	routers.Init()
	beego.InitBeforeHTTPRun()
	server.Bridge = bridge.NewTunnel(18024, "tcp", &sync.Map{}, 60)
	testServer = httptest.NewServer(beego.BeeApp.Handlers)
	code := m.Run()
	testServer.Close()
	os.RemoveAll(dir)
	os.Exit(code)
}

// newBrowser returns a client with its own cookie jar that does not follow
// redirects, so tests can assert on login redirects.
func newBrowser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

type response struct {
	Code     int
	Body     string
	Location string
	Header   http.Header
}

func (r response) JSON(t *testing.T) map[string]interface{} {
	t.Helper()
	var v map[string]interface{}
	if err := json.Unmarshal([]byte(r.Body), &v); err != nil {
		t.Fatalf("response is not a JSON object (code %d): %.300s", r.Code, r.Body)
	}
	return v
}

// Status returns the "status" field of an AjaxOk/AjaxErr reply.
func (r response) Status(t *testing.T) int {
	t.Helper()
	s, _ := r.JSON(t)["status"].(float64)
	return int(s)
}

func do(t *testing.T, c *http.Client, method, path string, form url.Values, headers map[string]string) response {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, testServer.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return response{Code: resp.StatusCode, Body: string(b), Location: resp.Header.Get("Location"), Header: resp.Header.Clone()}
}

func get(t *testing.T, c *http.Client, path string) response {
	t.Helper()
	return do(t, c, http.MethodGet, path, nil, nil)
}

// ajax posts a form the way the admin UI's jQuery calls do.
func ajax(t *testing.T, c *http.Client, path string, form url.Values) response {
	t.Helper()
	return do(t, c, http.MethodPost, path, form, map[string]string{
		"X-Requested-With": "XMLHttpRequest",
		"Origin":           testServer.URL,
		"Referer":          testServer.URL + "/",
	})
}

func login(t *testing.T, user, pass string) *http.Client {
	t.Helper()
	c := newBrowser(t)
	r := ajax(t, c, "/login/verify", url.Values{"username": {user}, "password": {pass}})
	if r.Status(t) != 1 {
		t.Fatalf("login %q failed: %s", user, r.Body)
	}
	return c
}

func loginAdmin(t *testing.T) *http.Client {
	t.Helper()
	return login(t, adminUser, adminPass)
}

// newClient stores a client directly in the DB and removes it after the test.
func newClient(t *testing.T, vkey, webUser, webPass string) *file.Client {
	t.Helper()
	c := &file.Client{
		VerifyKey:   vkey,
		Status:      true,
		Remark:      "test-" + vkey,
		WebUserName: webUser,
		WebPassword: webPass,
		Cnf:         &file.Config{},
		Flow:        &file.Flow{},
	}
	if err := file.GetDb().NewClient(c); err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { _ = file.GetDb().DelClient(c.Id) })
	return c
}
