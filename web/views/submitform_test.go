package views_test

import (
	"bytes"
	stdhtml "html"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestSubmitFormFeedbackAndNavigation(testingContext *testing.T) {
	source, err := os.ReadFile("../static/js/language.js")
	if err != nil {
		testingContext.Fatal(err)
	}
	var results []struct {
		Name, Location, Search                  string
		Requests, RetryRequests, Success, Error int
		Alerts, Reloads, Refreshes, Page        int
		During, After, Loading                  bool
	}
	runAjaxSessionJavaScript(testingContext, string(source), `
const cases = [
    {name: 'add', action: 'add', url: '/nps/client/add', returnURL: '/nps/client/list'},
    {name: 'client-add-callback', action: 'add', url: '/nps/client/add', returnURL: '/nps/client/list', callback: true, response: {status: 1, msg: 'Saved', id: 42}},
    {name: 'legacy-edit', action: 'edit', url: '/nps/client/edit'},
    {name: 'tunnel-edit', action: 'edit', url: '/nps/index/edit', returnURL: '/nps/index/tcp'},
    {name: 'global', action: 'global', url: '/nps/global/save'},
    {name: 'start', action: 'start'}, {name: 'stop', action: 'stop'},
    {name: 'delete', action: 'delete'}, {name: 'copy', action: 'copy'},
    {name: 'application-error', action: 'add', response: {status: 0, msg: 'Rejected'}},
    {name: 'http-error', action: 'add', failure: 500},
    {name: 'network-error', action: 'add', failure: 0},
    {name: 'unauthorized', action: 'add', failure: 401}
];
const results = cases.map(testCase => {
    const requests = [];
    const button = {};
    const state = {disabled: false, busy: false, spinner: false};
    const tableState = {page: 4, search: 'needle'};
    let success = 0, error = 0, alerts = 0, reloads = 0, refreshes = 0;
    const location = {href: '/current/page', reload: () => { reloads++; }};
    const document = {activeElement: button, location, referrer: 'https://untrusted.example/' };
    const control = {
        length: 1,
        filter: () => control,
        prop: (name, value) => { if (value === undefined) return state[name]; state[name] = value; return control; },
        addClass: () => control, removeClass: () => control,
        attr: () => { state.busy = true; return control; },
        removeAttr: () => { state.busy = false; return control; },
        prepend: () => { state.spinner = true; return control; },
        find: () => ({remove: () => { state.spinner = false; }})
    };
    const table = {length: 1, bootstrapTable: method => { if (method === 'refresh') refreshes++; }};
    const element = {off: () => element, on: () => element, ready: () => {}};
    const jquery = selector => selector === document ? element : selector === '#table' ? table : control;
    jquery.fn = {};
    jquery.ajax = options => { requests.push(options); };
    jquery.type = value => typeof value;
    const sandbox = {$: jquery, jQuery: jquery, document,
        window: {location, nps: {web_base_url: '/nps'}},
        alert: () => { alerts++; }, confirm: () => true,
        toastr: {success: () => { success++; }, error: () => { error++; }} };
    vm.runInNewContext(source, sandbox);
    sandbox.validateRequiredFields = () => true;
    const submit = () => testCase.name === 'legacy-edit'
        ? sandbox.submitform(testCase.action, testCase.url, {id: 7})
        : sandbox.submitform(testCase.action, testCase.url || '/nps/index/stop', {id: 7}, testCase.returnURL, button,
            testCase.callback ? () => false : undefined);
    submit(); submit();
    const initialRequests = requests.length;
    const during = state.disabled && state.busy;
    const loading = state.spinner;
    const request = requests[0];
    if (request) {
        if (testCase.failure !== undefined) {
            if (request.error) request.error({status: testCase.failure, responseJSON: {msg: 'Request failed'}});
        } else request.success(testCase.response || {status: 1, msg: 'Saved'});
        request.complete();
    }
    const after = state.disabled || state.busy || state.spinner;
    submit();
    if (requests[1]) requests[1].complete();
    return {name: testCase.name, location: location.href, requests: initialRequests,
        retryRequests: requests.length, during, loading, after, success, error, alerts, reloads,
        refreshes, page: tableState.page, search: tableState.search};
});
process.stdout.write(JSON.stringify(results));
`, &results)
	for _, result := range results {
		testingContext.Run(result.Name, func(testingContext *testing.T) {
			if result.Requests != 1 || result.RetryRequests != 2 || !result.During || !result.Loading || result.After {
				testingContext.Errorf("invalid submission lifecycle: %+v", result)
			}
			if result.Alerts != 0 || result.Reloads != 0 {
				testingContext.Errorf("blocking alerts=%d, whole-page reloads=%d", result.Alerts, result.Reloads)
			}
			expectedURL := "/current/page"
			expectedSuccess, expectedError, expectedRefresh := 1, 0, 0
			switch result.Name {
			case "add", "legacy-edit":
				expectedURL = "/nps/client/list"
			case "tunnel-edit":
				expectedURL = "/nps/index/tcp"
			case "start", "stop", "delete", "copy":
				expectedRefresh = 1
			case "application-error", "http-error", "network-error":
				expectedSuccess, expectedError = 0, 1
			case "unauthorized":
				expectedSuccess = 0
			}
			if result.Location != expectedURL || result.Success != expectedSuccess || result.Error != expectedError || result.Refreshes != expectedRefresh {
				testingContext.Errorf("unexpected feedback/navigation: %+v", result)
			}
			if result.Page != 4 || result.Search != "needle" {
				testingContext.Errorf("list state was lost: %+v", result)
			}
		})
	}
}

func TestFormTemplatesProvideReturnURLAndButton(testingContext *testing.T) {
	for _, testCase := range []struct{ Path, ReturnURL string }{
		{"client/add.html", "/nps/client/list"}, {"client/edit.html", "/nps/client/list"},
		{"index/add.html", "/nps/index/tcp"}, {"index/edit.html", "/nps/index/tcp"},
		{"index/hadd.html", "/nps/index/hostlist"}, {"index/hedit.html", "/nps/index/hostlist"},
		{"global/index.html", ""},
	} {
		testingContext.Run(testCase.Path, func(testingContext *testing.T) {
			view, err := template.New(filepath.Base(testCase.Path)).Funcs(template.FuncMap{"unescape": stdhtml.UnescapeString}).ParseFiles(testCase.Path)
			if err != nil {
				testingContext.Fatal(err)
			}
			var rendered bytes.Buffer
			if err := view.Execute(&rendered, map[string]interface{}{
				"web_base_url": "/nps", "isAdmin": true, "type": "tcp", "client_id": "1",
				"c":         map[string]interface{}{"Id": 1, "Remark": "", "VerifyKey": "", "WebUserName": "", "WebPassword": "", "IpWhitePass": "", "Cnf": map[string]interface{}{"U": "", "P": ""}, "Flow": map[string]interface{}{}},
				"t":         map[string]interface{}{"Id": 7, "Mode": "tcp", "Remark": "", "ServerIp": "", "LocalPath": "", "StripPre": "", "Password": "", "Target": map[string]interface{}{"TargetStr": "", "LocalProxy": false}, "Client": map[string]interface{}{"Id": 1, "Remark": ""}},
				"h":         map[string]interface{}{"Id": 7, "Remark": "", "Host": "", "CertFilePath": "", "KeyFilePath": "", "Location": "", "HeaderChange": "", "HostChange": "", "Target": map[string]interface{}{"TargetStr": ""}, "Client": map[string]interface{}{"Id": 1, "Remark": ""}},
				"serverUrl": "", "allowPorts": "", "globalBlackIpList": "", "IpWhiteList": "", "BlackIpList": "",
			}); err != nil {
				testingContext.Fatal(err)
			}
			document, err := html.Parse(&rendered)
			if err != nil {
				testingContext.Fatal(err)
			}
			var handler string
			var visit func(*html.Node)
			visit = func(element *html.Node) {
				for _, item := range element.Attr {
					if item.Key == "onclick" && strings.HasPrefix(strings.TrimSpace(item.Val), "submitform(") {
						handler = item.Val
					}
				}
				for child := element.FirstChild; child != nil; child = child.NextSibling {
					visit(child)
				}
			}
			visit(document)
			if handler == "" {
				testingContext.Fatal("template has no submitform handler")
			}
			var result struct {
				ReturnURL string
				Button    bool
			}
			runAjaxSessionJavaScript(testingContext, handler, `
const button = {};
let result;
const sandbox = {button, showAddedClient: () => false, $: selector => ({serializeArray: () => [], val: () => 'tcp'}),
    submitform: (...args) => { result = {returnURL: args[3] || '', button: args[4] === button}; }};
vm.runInNewContext('(function () {' + source + '}).call(button)', sandbox);
process.stdout.write(JSON.stringify(result));
`, &result)
			if result.ReturnURL != testCase.ReturnURL || !result.Button {
				testingContext.Errorf("returnURL=%q, button=%v; want %q and true", result.ReturnURL, result.Button, testCase.ReturnURL)
			}
		})
	}
}
