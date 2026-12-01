package views_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func runAjaxSessionJavaScript(testingContext *testing.T, source, harness string, result interface{}) {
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

func TestAjaxSessionExpiryRedirectsWithoutSuppressingErrors(testingContext *testing.T) {
	source, err := os.ReadFile("../static/js/language.js")
	if err != nil {
		testingContext.Fatal(err)
	}
	cases := []struct {
		Name         string      `json:"name"`
		BaseURL      string      `json:"baseURL"`
		Status       int         `json:"status"`
		ResponseJSON interface{} `json:"responseJSON"`
		ResponseText string      `json:"responseText"`
		ExpectedURL  string      `json:"expectedURL"`
	}{
		{"explicit-login-url", "/nps", 401, map[string]interface{}{"status": 0, "login_url": "/custom/login?expired=1"}, "", "/custom/login?expired=1"},
		{"json-text-login-url", "/nps", 401, nil, `{"status":0,"login_url":"/custom/login"}`, "/custom/login"},
		{"prefix-fallback", "/nps", 401, map[string]interface{}{"status": 0}, "", "/nps/login/index"},
		{"root-fallback", "", 401, nil, "", "/login/index"},
		{"trailing-slash-fallback", "/nps/", 401, nil, "", "/nps/login/index"},
		{"invalid-json-fallback", "/nps", 401, nil, "not JSON", "/nps/login/index"},
		{"invalid-login-url-fallback", "/nps", 401, map[string]interface{}{"status": 0, "login_url": 123}, "", "/nps/login/index"},
		{"bad-request", "/nps", 400, map[string]interface{}{"status": 0, "login_url": "/custom/login"}, "", "/current/page"},
		{"forbidden", "/nps", 403, map[string]interface{}{"status": 0, "login_url": "/custom/login"}, "", "/current/page"},
		{"server-error", "/nps", 500, map[string]interface{}{"status": 0, "login_url": "/custom/login"}, "", "/current/page"},
		{"network-error", "/nps", 0, nil, "", "/current/page"},
		{"application-error", "/nps", 200, map[string]interface{}{"status": 0}, "", "/current/page"},
		{"successful-response", "/nps", 200, map[string]interface{}{"status": 1, "login_url": "/custom/login"}, "", "/current/page"},
	}
	encodedCases, err := json.Marshal(cases)
	if err != nil {
		testingContext.Fatal(err)
	}
	var results []struct {
		Name              string
		URL               string
		LocalErrors       int
		Completed         int
		OtherGlobalErrors int
		Suppressed        int
		Unchanged         bool
		SessionHandlers   int
	}
	runAjaxSessionJavaScript(testingContext, string(source), `
const handlers = [];
const document = {cookie: ''};
const element = {
    ready: () => {},
    ajaxError: handler => { handlers.push({name: 'ajaxError', handler}); return element; },
    on: (name, handler) => { handlers.push({name, handler}); return element; },
    off: name => {
        for (let index = handlers.length - 1; index >= 0; index--) {
            if (handlers[index].name === name || (!name.includes('.') && handlers[index].name.split('.')[0] === name)) {
                handlers.splice(index, 1);
            }
        }
        return element;
    }
};
const jquery = () => element;
jquery.fn = {};
const sandbox = {jQuery: jquery, $: jquery, document, window: {location: {href: '/current/page'}}};
element.on('ajaxError.external', event => { event.otherGlobalErrors++; });
vm.runInNewContext(source, sandbox);
vm.runInNewContext(source, sandbox);
const sessionHandlers = handlers.filter(registration => registration.name !== 'ajaxError.external').length;
const cases = `+string(encodedCases)+`;
const results = cases.map(testCase => {
    sandbox.window.nps = {web_base_url: testCase.baseURL};
    sandbox.window.location.href = '/current/page';
    const xhr = {status: testCase.status, responseJSON: testCase.responseJSON, responseText: testCase.responseText};
    const before = JSON.stringify(xhr);
    let localErrors = 0;
    let completed = 0;
    let suppressed = 0;
    let stopped = false;
    const event = {
        otherGlobalErrors: 0,
        preventDefault: () => { suppressed++; },
        stopPropagation: () => { suppressed++; },
        stopImmediatePropagation: () => { suppressed++; stopped = true; }
    };
    const errorCallback = () => { localErrors++; };
    const completeCallback = () => { completed++; };
    errorCallback(xhr);
    for (const registration of handlers) {
        if (stopped) break;
        if (registration.handler(event, xhr, {url: '/nps/client/list'}) === false) suppressed++;
    }
    completeCallback(xhr);
    return {
        name: testCase.name, url: sandbox.window.location.href, localErrors, completed,
        otherGlobalErrors: event.otherGlobalErrors, suppressed, unchanged: JSON.stringify(xhr) === before,
        sessionHandlers
    };
});
process.stdout.write(JSON.stringify(results));
`, &results)
	if len(results) != len(cases) {
		testingContext.Fatalf("got %d results, want %d", len(results), len(cases))
	}
	for index, result := range results {
		testingContext.Run(result.Name, func(testingContext *testing.T) {
			if result.URL != cases[index].ExpectedURL {
				testingContext.Errorf("location=%q, want %q", result.URL, cases[index].ExpectedURL)
			}
			if result.SessionHandlers != 1 {
				testingContext.Errorf("session AJAX error handlers=%d after repeated loading, want 1", result.SessionHandlers)
			}
			if result.LocalErrors != 1 || result.Completed != 1 || result.OtherGlobalErrors != 1 || result.Suppressed != 0 || !result.Unchanged {
				testingContext.Errorf("AJAX error processing was suppressed or mutated: %+v", result)
			}
		})
	}
}
