package views_test

import (
	"bytes"
	"encoding/base64"
	"html/template"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func renderClientAdd(testingContext *testing.T, tlsEnabled bool) (string, *html.Node) {
	testingContext.Helper()
	view, err := template.ParseFiles("client/add.html")
	if err != nil {
		testingContext.Fatal(err)
	}
	var rendered bytes.Buffer
	if err := view.Execute(&rendered, map[string]interface{}{
		"isAdmin": true, "web_base_url": "/nps", "ip": "example.com", "p": "8024",
		"tls_enable": tlsEnabled, "tls_p": "8025", "win": "npc", "bridgeType": "tcp",
	}); err != nil {
		testingContext.Fatal(err)
	}
	document, err := html.Parse(&rendered)
	if err != nil {
		testingContext.Fatal(err)
	}
	return rendered.String(), document
}

func TestClientAddTemplateProvidesCommandModal(testingContext *testing.T) {
	rendered, document := renderClientAdd(testingContext, true)
	var hasModal, hasCommands, hasCallback bool
	walkElements(document, func(element *html.Node) {
		switch attribute(element, "id") {
		case "client-added-modal":
			hasModal = true
		case "client-added-commands":
			hasCommands = true
		}
		for _, item := range element.Attr {
			if item.Key == "onclick" && strings.Contains(item.Val, "showAddedClient") {
				hasCallback = true
			}
		}
	})
	if !hasModal || !hasCommands || !hasCallback {
		testingContext.Fatalf("missing added-client UI: modal=%v commands=%v callback=%v\n%s", hasModal, hasCommands, hasCallback, rendered)
	}
}

func TestAddedClientUsesReturnedIdAndStoredCredentials(testingContext *testing.T) {
	for _, tlsEnabled := range []bool{false, true} {
		name := "tls-disabled"
		if tlsEnabled {
			name = "tls-enabled"
		}
		testingContext.Run(name, func(testingContext *testing.T) {
			_, document := renderClientAdd(testingContext, tlsEnabled)
			var script strings.Builder
			walkElements(document, func(element *html.Node) {
				if element.Data == "script" && attribute(element, "src") == "" {
					script.WriteString(elementText(element))
				}
			})
			var result struct {
				Requests int
				Method   string
				URL      string
				ID       int
				Handled  bool
				Shown    bool
				Commands []string
			}
			runJavaScript(testingContext, script.String(), `
const requests = [];
const commands = [];
const container = {appendChild: node => commands.push(node.textContent)};
const document = {
    activeElement: null,
    getElementById: id => id === 'client-added-commands' ? container : null,
    createElement: () => ({
        children: [], className: '', textContent: '', style: {},
        appendChild(child) { this.children.push(child); this.textContent += child.textContent; },
        setAttribute() {}, addEventListener() {}
    })
};
const modal = {modal: () => { shown = true; }};
let shown = false;
const jquery = selector => {
    if (selector === document) return {ready: () => {}, change: () => {}};
    if (selector === '#client-added-modal') return modal;
    return {show() {}, hide() {}, change() {}, on() {}};
};
jquery.ajax = options => { requests.push(options); };
const sandbox = {
    $: jquery, document,
    window: {nps: {web_base_url: '/nps'}},
    toastr: {success() {}, error() {}},
    ClipboardJS: function () { this.on = () => {}; },
    btoa: value => Buffer.from(value, 'binary').toString('base64'),
    setLang() {}
};
vm.runInNewContext(source, sandbox);
const handled = sandbox.showAddedClient({status: 1, id: 42});
const request = requests[0];
if (request) {
    request.success({code: 1, data: {
        Id: 42, Remark: '测试客户端', VerifyKey: 'stored-vkey'
    }});
}
process.stdout.write(JSON.stringify({
    requests: requests.length, method: request && request.type, url: request && request.url,
    id: request && request.data && request.data.id, handled, shown, commands
}));
`, &result)
			if result.Requests != 1 || result.Method != "POST" || result.URL != "/nps/client/get" || result.ID != 42 || result.Handled || !result.Shown {
				testingContext.Fatalf("invalid added-client flow: %+v", result)
			}
			joined := strings.Join(result.Commands, "\n")
			if !strings.Contains(joined, "npc -server=example.com:8024 -vkey=stored-vkey -type=tcp") {
				testingContext.Errorf("commands %q do not contain the npc command", joined)
			}
			var quickCommand string
			for _, command := range result.Commands {
				if decoded, err := base64.StdEncoding.DecodeString(command); err == nil && strings.HasPrefix(string(decoded), "nps:") {
					quickCommand = string(decoded)
					break
				}
			}
			if quickCommand != "nps:测试客户端|example.com:8024|stored-vkey|false" {
				testingContext.Errorf("quick command=%q", quickCommand)
			}
			hasTLS := strings.Contains(joined, "-tls_enable=true")
			if hasTLS != tlsEnabled {
				testingContext.Errorf("TLS command present=%v, enabled=%v", hasTLS, tlsEnabled)
			}
		})
	}
}
