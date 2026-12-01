package main

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func quickCommandOf(payload string) map[string]string {
	raw := []byte(payload)
	return map[string]string{
		"plain":        payload,
		"std":          base64.StdEncoding.EncodeToString(raw),
		"std unpadded": base64.RawStdEncoding.EncodeToString(raw),
		"url":          base64.URLEncoding.EncodeToString(raw),
		"url unpadded": base64.RawURLEncoding.EncodeToString(raw),
	}
}

func TestQuickCommandAcceptsEveryEncodingTheServerAndUsersProduce(testHandle *testing.T) {
	// Payload lengths 0,1,2 mod 3 cover all padding cases; the Chinese name and "?>" make URL-safe
	// and standard alphabets differ.
	names := []string{"测试客户端", "a", "ab", "abc?>>"}
	for _, name := range names {
		payload := "nps:" + name + "|example.com:8024|test-vkey|false"
		for form, command := range quickCommandOf(payload) {
			testHandle.Run(name+"/"+form, func(testHandle *testing.T) {
				for _, variant := range []string{command, "  " + command + "\n"} {
					got, err := parseQuickCommand(variant)
					if err != nil {
						testHandle.Fatalf("%q: %v", variant, err)
					}
					want := ShortClient{Name: name, Addr: "example.com:8024", Key: "test-vkey"}
					if got != want {
						testHandle.Fatalf("got %#v, want %#v", got, want)
					}
				}
			})
		}
	}
}

func TestQuickCommandSurvivesLineWrapping(testHandle *testing.T) {
	command := base64.StdEncoding.EncodeToString([]byte("nps:long|example.com:8024|0123456789abcdef0123456789abcdef|true"))
	wrapped := command[:20] + "\r\n" + command[20:40] + "\n  " + command[40:]
	got, err := parseQuickCommand(wrapped)
	if err != nil || !got.TLS || got.Key != "0123456789abcdef0123456789abcdef" {
		testHandle.Fatalf("wrapped command: %#v, %v", got, err)
	}
}

func TestQuickCommandFieldHandling(testHandle *testing.T) {
	testCases := []struct {
		name    string
		payload string
		want    ShortClient
		wantErr string
	}{
		{name: "tls true", payload: "nps:n|h:1|k|true", want: ShortClient{Name: "n", Addr: "h:1", Key: "k", TLS: true}},
		{name: "tls flag is case and space tolerant", payload: "nps:n|h:1|k| TRUE ", want: ShortClient{Name: "n", Addr: "h:1", Key: "k", TLS: true}},
		{name: "empty name falls back to address", payload: "nps:|h:1|k|false", want: ShortClient{Name: "h:1", Addr: "h:1", Key: "k"}},
		{name: "name containing the delimiter", payload: "nps:a|b|h:1|k|false", want: ShortClient{Name: "a|b", Addr: "h:1", Key: "k"}},
		{name: "fields are trimmed", payload: "nps: n | h:1 | k |false", want: ShortClient{Name: "n", Addr: "h:1", Key: "k"}},
		{name: "too few fields", payload: "nps:n|h:1|k", wantErr: "字段"},
		{name: "unknown tls flag", payload: "nps:n|h:1|k|yes", wantErr: "TLS"},
		{name: "address without port", payload: "nps:n|example.com|k|false", wantErr: "端口"},
		{name: "address with path", payload: "nps:n|http://h:80|k|false", wantErr: "地址"},
		{name: "empty key", payload: "nps:n|h:1||false", wantErr: "密钥"},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			got, err := parseQuickCommand(testCase.payload)
			if testCase.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
					testHandle.Fatalf("error = %v, want one mentioning %q", err, testCase.wantErr)
				}
				return
			}
			if err != nil || got != testCase.want {
				testHandle.Fatalf("got %#v, %v, want %#v", got, err, testCase.want)
			}
		})
	}
}

func TestQuickCommandErrorsAreChineseAndSpecific(testHandle *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "   ", want: "请输入快捷启动命令"},
		{name: "not base64", input: "not base64!", want: "Base64"},
		{name: "decodes to something else", input: base64.StdEncoding.EncodeToString([]byte("npc -server=h:1 -vkey=k")), want: "nps:"},
		{name: "binary payload", input: base64.StdEncoding.EncodeToString([]byte{0xff, 0xfe, 0x00, 0x01}), want: "nps:"},
		{name: "delimiter text without prefix", input: "server:8024|secret", want: "Base64"},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			_, err := parseQuickCommand(testCase.input)
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				testHandle.Fatalf("error = %v, want one mentioning %q", err, testCase.want)
			}
			for _, r := range err.Error() {
				if r > 0x4e00 {
					return
				}
			}
			testHandle.Fatalf("error is not in Chinese: %v", err)
		})
	}
}

func TestServerAddressValidation(testHandle *testing.T) {
	valid := []string{"127.0.0.1:8024", "example.com:1", "nps.example.com:65535", "my_host-1:8024", "[::1]:8024", "[2001:db8::1]:443", "localhost:80", "服务器.中国:8024"}
	for _, addr := range valid {
		if got, err := validateServerAddr(addr); err != nil || got != addr {
			testHandle.Errorf("%q rejected: %q, %v", addr, got, err)
		}
	}
	if got, err := validateServerAddr("  host:8024\t"); err != nil || got != "host:8024" {
		testHandle.Errorf("surrounding whitespace not trimmed: %q, %v", got, err)
	}
	invalid := map[string]string{
		"":                                  "地址",
		"host":                              "端口",
		"host:":                             "端口",
		":8024":                             "主机",
		"host:0":                            "端口",
		"host:65536":                        "端口",
		"host:-1":                           "端口",
		"host:80a":                          "端口",
		"host:http":                         "端口",
		"ho st:80":                          "地址",
		"host:80|x":                         "地址",
		"http://host:80":                    "地址",
		"host:80/path":                      "端口",
		"::1:8024":                          "地址",
		"[::1:8024":                         "地址",
		"-bad.example:80":                   "主机",
		"bad..example:80":                   "主机",
		"bad!host.x:80":                     "主机",
		strings.Repeat("a", 64) + ".com:80": "主机",
	}
	for addr, want := range invalid {
		_, err := validateServerAddr(addr)
		if err == nil || !strings.Contains(err.Error(), want) {
			testHandle.Errorf("%q: error = %v, want one mentioning %q", addr, err, want)
		}
	}
}

func TestManualShortcutValidation(testHandle *testing.T) {
	good := ShortClient{Name: " 办公室 ", Addr: " h.example:8024 ", Key: " secret ", TLS: true, Status: "connected", Error: "x"}
	got, err := normalizeShortcut(good)
	want := ShortClient{Name: "办公室", Addr: "h.example:8024", Key: "secret", TLS: true}
	if err != nil || got != want {
		testHandle.Fatalf("got %#v, %v, want %#v", got, err, want)
	}
	testCases := []struct {
		name  string
		input ShortClient
		want  string
	}{
		{name: "empty name", input: ShortClient{Name: "  ", Addr: "h:1", Key: "k"}, want: "名称"},
		{name: "bad address", input: ShortClient{Name: "n", Addr: "h", Key: "k"}, want: "端口"},
		{name: "empty key", input: ShortClient{Name: "n", Addr: "h:1", Key: " "}, want: "密钥"},
		{name: "key with delimiter", input: ShortClient{Name: "n", Addr: "h:1", Key: "a|b"}, want: "密钥"},
	}
	for _, testCase := range testCases {
		if _, err := normalizeShortcut(testCase.input); err == nil || !strings.Contains(err.Error(), testCase.want) {
			testHandle.Errorf("%s: error = %v, want one mentioning %q", testCase.name, err, testCase.want)
		}
	}
}

func TestAddShortcutBindingsValidateAndCheckDuplicatesInBackend(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	app := &App{}
	if _, err := app.AddShortcut(`{"name":"","addr":"h:1","key":"k"}`); err == nil || !strings.Contains(err.Error(), "名称") {
		testHandle.Fatalf("empty name accepted: %v", err)
	}
	if _, err := app.AddShortcut(`{"name":"n","addr":"not an address","key":"k"}`); err == nil {
		testHandle.Fatal("bad address accepted")
	}
	if _, err := app.AddShortcut(`{broken`); err == nil {
		testHandle.Fatal("malformed JSON accepted")
	}
	result, err := app.AddShortcut(`{"name":" n ","addr":"h:1","key":"k","tls":true}`)
	if err != nil || result.Shortcut != (ShortClient{Name: "n", Addr: "h:1", Key: "k", TLS: true}) || result.Warning != "" {
		testHandle.Fatalf("add result: %#v, %v", result, err)
	}
	if _, err := app.AddShortcut(`{"name":"other","addr":"h:1","key":"k"}`); err == nil || !strings.Contains(err.Error(), "已被添加") {
		testHandle.Fatalf("duplicate by addr and key accepted: %v", err)
	}
	command := base64.StdEncoding.EncodeToString([]byte("nps:third|h:1|k|false"))
	if _, err := app.AddShortcutFromBase64(command); err == nil || !strings.Contains(err.Error(), "已被添加") {
		testHandle.Fatalf("duplicate through quick command accepted: %v", err)
	}
	if list, _ := app.GetShortcuts(); len(list) != 1 {
		testHandle.Fatalf("rejected adds changed the list: %v", list)
	}
}

func TestSameKeyOnAnotherAddressWarnsButAdds(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	app := &App{}
	if _, err := app.AddShortcut(`{"name":"主站","addr":"a.example:8024","key":"shared"}`); err != nil {
		testHandle.Fatal(err)
	}
	result, err := app.AddShortcut(`{"name":"备用","addr":"b.example:8024","key":"shared"}`)
	if err != nil {
		testHandle.Fatal(err)
	}
	if !strings.Contains(result.Warning, "主站") || !strings.Contains(result.Warning, "a.example:8024") {
		testHandle.Fatalf("warning does not name the other client: %q", result.Warning)
	}
	if strings.Contains(result.Warning, "shared") {
		testHandle.Fatalf("warning leaks the key: %q", result.Warning)
	}
	command := base64.StdEncoding.EncodeToString([]byte("nps:third|c.example:8024|shared|false"))
	viaCommand, err := app.AddShortcutFromBase64(command)
	if err != nil || viaCommand.Warning == "" {
		testHandle.Fatalf("quick command path did not warn: %#v, %v", viaCommand, err)
	}
	other, err := app.AddShortcut(`{"name":"别的","addr":"d.example:8024","key":"unrelated"}`)
	if err != nil || other.Warning != "" {
		testHandle.Fatalf("unrelated key warned: %#v, %v", other, err)
	}
	if list, _ := app.GetShortcuts(); len(list) != 4 {
		testHandle.Fatalf("shortcuts = %d, want 4", len(list))
	}
}

func TestUpdateShortcut(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	app := &App{}
	for _, payload := range []string{
		`{"name":"一","addr":"a:1","key":"k1"}`, `{"name":"二","addr":"b:2","key":"k2"}`, `{"name":"三","addr":"c:3","key":"k3"}`,
	} {
		if _, err := app.AddShortcut(payload); err != nil {
			testHandle.Fatal(err)
		}
	}
	keys := func() []string {
		list, _ := app.GetShortcuts()
		var out []string
		for _, item := range list {
			out = append(out, item.Name+"@"+item.Addr+"|"+item.Key)
		}
		return out
	}

	if _, err := app.UpdateShortcut("b:2", "k2", `{"name":"二改","addr":"b:2","key":"k2","tls":true}`); err != nil {
		testHandle.Fatal(err)
	}
	if got := keys(); got[1] != "二改@b:2|k2" {
		testHandle.Fatalf("rename lost position or content: %v", got)
	}
	if list, _ := app.GetShortcuts(); !list[1].TLS {
		testHandle.Fatal("TLS change not saved")
	}

	if _, err := app.UpdateShortcut("b:2", "k2", `{"name":"x","addr":"c:3","key":"k3"}`); err == nil || !strings.Contains(err.Error(), "已被添加") {
		testHandle.Fatalf("edit onto another client's identity accepted: %v", err)
	}
	if _, err := app.UpdateShortcut("b:2", "k2", `{"name":"","addr":"b:2","key":"k2"}`); err == nil {
		testHandle.Fatal("empty name accepted on edit")
	}
	if _, err := app.UpdateShortcut("zz:9", "nope", `{"name":"x","addr":"y:1","key":"k"}`); err == nil || !strings.Contains(err.Error(), "不存在") {
		testHandle.Fatalf("editing a missing client: %v", err)
	}
	if got := keys(); len(got) != 3 || got[1] != "二改@b:2|k2" {
		testHandle.Fatalf("failed edits changed the list: %v", got)
	}

	if _, err := app.UpdateShortcut("b:2", "k2", `{"name":"二改","addr":"b2.example:2222","key":"k2new"}`); err != nil {
		testHandle.Fatal(err)
	}
	if got := keys(); got[1] != "二改@b2.example:2222|k2new" {
		testHandle.Fatalf("identity change not applied in place: %v", got)
	}
}

func TestUpdateShortcutRestartsRunningClientAndMovesItsState(testHandle *testing.T) {
	factory := &fakeFactory{}
	installFakeClients(testHandle, factory)
	app := &App{}
	if _, err := app.AddShortcut(`{"name":"n","addr":"a:1","key":"k"}`); err != nil {
		testHandle.Fatal(err)
	}
	if _, err := app.AddShortcut(`{"name":"idle","addr":"i:1","key":"ik"}`); err != nil {
		testHandle.Fatal(err)
	}
	if err := app.ToggleClient("n", "a:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "connected", func() bool { return statusOf(testHandle, "a:1", "k") == "connected" })
	first := factory.get(0)

	// A rename alone must not drop the connection.
	if _, err := app.UpdateShortcut("a:1", "k", `{"name":"renamed","addr":"a:1","key":"k"}`); err != nil {
		testHandle.Fatal(err)
	}
	if first.isClosed() {
		testHandle.Fatal("renaming restarted the client")
	}

	if _, err := app.UpdateShortcut("a:1", "k", `{"name":"renamed","addr":"a2:1","key":"k"}`); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "old run closed", first.isClosed)
	eventually(testHandle, "new identity connected", func() bool { return statusOf(testHandle, "a2:1", "k") == "connected" })
	store, _ := loadPersistentStore()
	if _, stale := store.ClientStates["a:1|k"]; stale {
		testHandle.Fatalf("remembered state kept under the old identity: %v", store.ClientStates)
	}
	if store.ClientStates["a2:1|k"] != clientIntentRunning {
		testHandle.Fatalf("remembered state not moved: %v", store.ClientStates)
	}

	// Editing a stopped client must not start it.
	if _, err := app.UpdateShortcut("i:1", "ik", `{"name":"idle","addr":"i:2","key":"ik"}`); err != nil {
		testHandle.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if status := statusOf(testHandle, "i:2", "ik"); status != "stopped" {
		testHandle.Fatalf("edit started a stopped client: %s", status)
	}
}
