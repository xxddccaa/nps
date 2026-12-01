package views_test

import (
	"os"
	"strings"
	"testing"
)

func TestListAddressesMatchProtocolAndPort(testingContext *testing.T) {
	source, err := os.ReadFile("../static/js/language.js")
	if err != nil {
		testingContext.Fatal(err)
	}
	var results map[string]string
	runAjaxSessionJavaScript(testingContext, string(source), `
const element = {off: () => element, on: () => element, ready: () => {}};
const jquery = () => element;
jquery.fn = {};
const sandbox = {$: jquery, jQuery: jquery, document: {}, window: {}};
vm.runInNewContext(source, sandbox);
const results = {};
for (const mode of ['tcp', 'udp', 'socks5', 'httpProxy', 'file', 'secret', 'p2p']) {
    results[mode] = sandbox.npsTunnelAddress({Mode: mode, Port: 8080}, '::1');
}
results.http = sandbox.npsHostAddress({Host: 'example.com', Scheme: 'http'}, '8080', '8443');
results.https = sandbox.npsHostAddress({Host: 'example.com', Scheme: 'https'}, '80', '443');
results.all = sandbox.npsHostAddress({Host: 'example.com', Scheme: 'all'}, '80', '8443');
results.wildcard = sandbox.npsHostAddress({Host: '*.example.com', Scheme: 'https'}, '80', '443');
results.unsafe = sandbox.npsTunnelAddress({Mode: 'file', Port: 80}, "host' onclick='bad");
process.stdout.write(JSON.stringify(results));
`, &results)
	for _, mode := range []string{"tcp", "udp", "socks5", "httpProxy"} {
		if results[mode] != "[::1]:8080" {
			testingContext.Errorf("%s should be a plain endpoint: %q", mode, results[mode])
		}
	}
	for _, mode := range []string{"secret", "p2p"} {
		if strings.Contains(results[mode], "href") {
			testingContext.Errorf("%s has no public listening address", mode)
		}
	}
	for key, expected := range map[string]string{"file": "http://[::1]:8080", "http": "http://example.com:8080", "https": "https://example.com", "all": "https://example.com:8443"} {
		if !strings.Contains(results[key], expected) {
			testingContext.Errorf("%s missing %q: %q", key, expected, results[key])
		}
	}
	if strings.Contains(results["https"], ":443") || strings.Contains(results["wildcard"], "href") || strings.Contains(results["unsafe"], "' onclick='") {
		testingContext.Fatalf("invalid address formatting: %+v", results)
	}
}

func TestAddressColumnsUseProtocolFormatters(testingContext *testing.T) {
	for path, formatter := range map[string]string{"index/list.html": "npsTunnelAddress(row", "index/hlist.html": "npsHostAddress(row"} {
		contents, err := os.ReadFile(path)
		if err != nil {
			testingContext.Fatal(err)
		}
		if !strings.Contains(string(contents), formatter) {
			testingContext.Errorf("%s does not use protocol-aware addresses", path)
		}
	}
}
