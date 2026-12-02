package views_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"html/template"
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func renderClientScript(testingContext *testing.T, tlsEnabled bool) string {
	testingContext.Helper()
	view, err := template.ParseFiles("client/list.html")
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
	return clientPageScript(testingContext, document)
}

func clientPageScript(t *testing.T, document *html.Node) string {
	t.Helper()
	var script strings.Builder
	walkElements(document, func(element *html.Node) {
		if element.Data == "script" {
			if strings.Contains(attribute(element, "src"), "/static/js/client-command.js?") {
				content, err := os.ReadFile("../static/js/client-command.js")
				if err != nil {
					t.Fatal(err)
				}
				script.Write(content)
			}
			script.WriteString(elementText(element))
		}
	})
	return script.String()
}

func runJavaScript(testingContext *testing.T, source, harness string, result interface{}) {
	testingContext.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		testingContext.Skip("Node.js is required to execute frontend regression tests")
	}
	command := exec.Command(node, "-e", `const vm = require('node:vm'); const source = require('node:fs').readFileSync(0, 'utf8');`+harness)
	command.Env = append(os.Environ(), "NODE_OPTIONS=")
	command.Stdin = strings.NewReader(source)
	output, err := command.CombinedOutput()
	if err != nil {
		testingContext.Fatalf("JavaScript execution failed: %v\n%s", err, output)
	}
	if err := json.Unmarshal(output, result); err != nil {
		testingContext.Fatalf("invalid JavaScript result: %v\n%s", err, output)
	}
}

const clientCommandHarness = `
let tableOptions;
const sandbox = {
    $: () => ({bootstrapTable: options => { tableOptions = options; }}),
    npsPageSize: {get: () => 10, list: [10], save: () => {}},
    ClipboardJS: function () { this.on = () => {}; },
    btoa: value => Buffer.from(value, 'binary').toString('base64'),
    toastr: {success: () => {}, error: () => {}}
};
vm.runInNewContext(source, sandbox);
const markup = tableOptions.detailFormatter(0, {
    MaxConn: 10, NowConn: 1, Flow: {FlowLimit: 100}, RateLimit: 0, MaxTunnelNum: 5,
    WebUserName: '', WebPassword: '', Cnf: {U: '', P: ''}, ConfigConnAllow: true,
    IpWhite: '', IpWhitePass: '', IpWhiteList: '', BlackIpList: '', CreateTime: '',
    LastOnlineTime: '', ExpireTime: '', Remark: '测试客户端', VerifyKey: 'test&amp;vkey'
}, null);
let copied;
sandbox.copyCommand({
    previousElementSibling: {textContent: 'npc -vkey=<secret>&"', innerHTML: 'npc -vkey=&lt;secret&gt;&amp;&quot;'},
    setAttribute: (name, value) => { copied = value; }
});
process.stdout.write(JSON.stringify({markup, copied}));
`

func walkElements(node *html.Node, visit func(*html.Node)) {
	if node.Type == html.ElementNode {
		visit(node)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		walkElements(child, visit)
	}
}

func elementText(node *html.Node) string {
	var text strings.Builder
	if node.Type == html.TextNode {
		text.WriteString(node.Data)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		text.WriteString(elementText(child))
	}
	return text.String()
}

func attribute(node *html.Node, name string) string {
	for _, item := range node.Attr {
		if item.Key == name {
			return item.Val
		}
	}
	return ""
}

func TestClientCommandVisibilityAndTranslations(testingContext *testing.T) {
	for _, tlsEnabled := range []bool{false, true} {
		name := "tls-disabled"
		if tlsEnabled {
			name = "tls-enabled"
		}
		testingContext.Run(name, func(testingContext *testing.T) {
			var result struct{ Markup, Copied string }
			runJavaScript(testingContext, renderClientScript(testingContext, tlsEnabled), clientCommandHarness, &result)
			document, err := html.Parse(strings.NewReader(result.Markup))
			if err != nil {
				testingContext.Fatal(err)
			}
			commands := map[string]string{}
			var copyButtons []*html.Node
			walkElements(document, func(element *html.Node) {
				label := attribute(element, "langtag")
				if element.Data == "b" && strings.Contains(label, "command") {
					for sibling := element.NextSibling; sibling != nil; sibling = sibling.NextSibling {
						if sibling.Type == html.ElementNode {
							commands[label] = elementText(sibling)
							break
						}
					}
				}
				if element.Data == "button" && strings.Contains(" "+attribute(element, "class")+" ", " copy ") {
					copyButtons = append(copyButtons, element)
				}
			})
			for _, label := range []string{"word-tlsquicklycommand", "word-commandclient-tls"} {
				if _, present := commands[label]; present != tlsEnabled {
					testingContext.Errorf("%s present=%v, TLS enabled=%v", label, present, tlsEnabled)
				}
			}
			quickCommand, err := base64.StdEncoding.DecodeString(commands["word-quicklycommand"])
			if err != nil || string(quickCommand) != "nps:测试客户端|example.com:8024|test&vkey|false" {
				testingContext.Errorf("plain quick command: %q, %v", quickCommand, err)
			}
			if commands["word-commandclient"] != "npc -server=example.com:8024 -vkey=test&vkey -type=tcp" {
				testingContext.Errorf("plain command: %q", commands["word-commandclient"])
			}
			if tlsEnabled {
				tlsCommand, err := base64.StdEncoding.DecodeString(commands["word-tlsquicklycommand"])
				if err != nil || string(tlsCommand) != "nps:测试客户端|example.com:8025|test&vkey|true" {
					testingContext.Errorf("TLS quick command: %q, %v", tlsCommand, err)
				}
				if commands["word-commandclient-tls"] != "npc -server=example.com:8025 -vkey=test&vkey -tls_enable=true" {
					testingContext.Errorf("TLS command: %q", commands["word-commandclient-tls"])
				}
			}
			expectedButtons := 2
			if tlsEnabled {
				expectedButtons = 4
			}
			if len(copyButtons) != expectedButtons {
				testingContext.Errorf("copy buttons=%d, want %d", len(copyButtons), expectedButtons)
			}
			for _, button := range copyButtons {
				if attribute(button, "langtag") != "word-copy" {
					testingContext.Errorf("copy button has no word-copy language key: %q", elementText(button))
				}
			}
		})
	}
	contents, err := os.ReadFile("../static/page/languages.xml")
	if err != nil {
		testingContext.Fatal(err)
	}
	var dictionary struct {
		Labels []struct {
			ID      string `xml:"id,attr"`
			Chinese string `xml:"zh-CN"`
			English string `xml:"en-US"`
		} `xml:"lang"`
	}
	if err := xml.Unmarshal(contents, &dictionary); err != nil {
		testingContext.Fatal(err)
	}
	for _, label := range dictionary.Labels {
		if label.ID == "word-copy" && label.Chinese == "复制" && label.English == "Copy" {
			return
		}
	}
	testingContext.Error("word-copy must have Chinese and English translations in languages.xml")
}

func TestCopyCommandUsesVisibleText(testingContext *testing.T) {
	var result struct{ Markup, Copied string }
	runJavaScript(testingContext, renderClientScript(testingContext, false), clientCommandHarness, &result)
	if result.Copied != "npc -vkey=<secret>&\"" {
		testingContext.Errorf("copied %q instead of visible command text", result.Copied)
	}
}
