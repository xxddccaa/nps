package views_test

import (
	"bytes"
	stdhtml "html"
	"html/template"
	"path/filepath"
	"testing"

	"golang.org/x/net/html"
)

func parseEscapedView(testingContext *testing.T, path string) *template.Template {
	testingContext.Helper()
	view, err := template.New(filepath.Base(path)).Funcs(template.FuncMap{"unescape": stdhtml.UnescapeString}).ParseFiles(path)
	if err != nil {
		testingContext.Fatal(err)
	}
	return view
}

func renderedFormValues(testingContext *testing.T, view *template.Template, data map[string]interface{}) map[string]string {
	testingContext.Helper()
	var rendered bytes.Buffer
	if err := view.Execute(&rendered, data); err != nil {
		testingContext.Fatal(err)
	}
	document, err := html.Parse(&rendered)
	if err != nil {
		testingContext.Fatal(err)
	}
	values := make(map[string]string)
	walkElements(document, func(element *html.Node) {
		if element.Data != "input" && element.Data != "textarea" {
			return
		}
		name := attribute(element, "name")
		if name == "" {
			return
		}
		if element.Data == "input" {
			values[name] = attribute(element, "value")
		} else {
			values[name] = elementText(element)
		}
	})
	return values
}

func TestEditFormsUnescapeStoredValues(testingContext *testing.T) {
	raw := `A & B <tag> "quoted"`
	escaped := stdhtml.EscapeString(raw)
	base := map[string]interface{}{
		"isAdmin": true, "web_base_url": "/nps", "allow_flow_limit": true,
		"allow_rate_limit": true, "allow_connection_num_limit": true,
		"allow_tunnel_num_limit": true, "allow_user_login": true,
		"allow_user_change_username": true, "allow_local_proxy": true, "allow_multi_ip": true,
	}
	testCases := []struct {
		Name     string
		Path     string
		Data     map[string]interface{}
		Expected map[string]string
	}{
		{
			Name: "client", Path: "client/edit.html",
			Data: map[string]interface{}{
				"c": map[string]interface{}{
					"Id": 1, "Remark": escaped, "ExpireTime": "", "RateLimit": 0, "MaxConn": 0, "MaxTunnelNum": 0,
					"Cnf":  map[string]interface{}{"U": escaped, "P": escaped, "Crypt": false},
					"Flow": map[string]interface{}{"FlowLimit": 0}, "VerifyKey": escaped,
					"WebUserName": escaped, "WebPassword": escaped, "ConfigConnAllow": false,
					"IpWhite": false, "IpWhitePass": escaped,
				},
				"IpWhiteList": escaped, "BlackIpList": escaped,
			},
			Expected: map[string]string{"remark": raw, "u": raw, "p": raw, "vkey": raw, "web_username": raw, "web_password": raw, "ipwhitepass": raw, "ipwhitelist": raw, "blackiplist": raw},
		},
		{
			Name: "tunnel", Path: "index/edit.html",
			Data: map[string]interface{}{
				"t": map[string]interface{}{
					"Id": 1, "Remark": escaped, "ServerIp": escaped, "Port": 8024,
					"Target":    map[string]interface{}{"TargetStr": escaped, "LocalProxy": false},
					"LocalPath": escaped, "StripPre": escaped, "Password": escaped,
					"Mode": "tcp", "ProtoVersion": "1", "Client": map[string]interface{}{"Id": 1, "Remark": ""},
				},
			},
			Expected: map[string]string{"remark": raw, "server_ip": raw, "target": raw, "local_path": raw, "strip_pre": raw, "password": raw},
		},
		{
			Name: "host", Path: "index/hedit.html",
			Data: map[string]interface{}{
				"h": map[string]interface{}{
					"Id": 1, "Remark": escaped, "Host": escaped, "CertFilePath": escaped, "KeyFilePath": escaped,
					"Location": escaped, "Target": map[string]interface{}{"TargetStr": escaped, "LocalProxy": false},
					"HeaderChange": escaped, "HostChange": escaped, "Scheme": "all", "Client": map[string]interface{}{"Id": 1, "Remark": ""},
				},
			},
			Expected: map[string]string{"remark": raw, "host": raw, "cert_file_path": raw, "key_file_path": raw, "location": raw, "target": raw, "header": raw, "hostchange": raw},
		},
		{
			Name: "global", Path: "global/index.html",
			Data: map[string]interface{}{
				"serverUrl": escaped, "allowPorts": escaped, "globalBlackIpList": escaped,
			},
			Expected: map[string]string{"serverUrl": raw, "allowPorts": raw, "globalBlackIpList": raw},
		},
	}
	for _, testCase := range testCases {
		testingContext.Run(testCase.Name, func(testingContext *testing.T) {
			data := make(map[string]interface{}, len(base)+len(testCase.Data))
			for key, value := range base {
				data[key] = value
			}
			for key, value := range testCase.Data {
				data[key] = value
			}
			values := renderedFormValues(testingContext, parseEscapedView(testingContext, testCase.Path), data)
			for name, expected := range testCase.Expected {
				if values[name] != expected {
					testingContext.Errorf("%s=%q, want %q", name, values[name], expected)
				}
			}
		})
	}
}
