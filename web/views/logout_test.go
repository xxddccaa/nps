package views_test

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestLogoutUsesSameOriginPost(testingContext *testing.T) {
	view, err := template.ParseFiles("public/layout.html")
	if err != nil {
		testingContext.Fatal(err)
	}
	var rendered bytes.Buffer
	if err := view.Execute(&rendered, map[string]interface{}{
		"isAdmin": true, "menu": "client", "web_base_url": "/nps", "version": "test",
		"LayoutContent": template.HTML(""),
	}); err != nil {
		testingContext.Fatal(err)
	}
	document, err := html.Parse(&rendered)
	if err != nil {
		testingContext.Fatal(err)
	}
	readAttribute := func(element *html.Node, name string) string {
		for _, item := range element.Attr {
			if item.Key == name {
				return item.Val
			}
		}
		return ""
	}
	var script strings.Builder
	var hasButton bool
	var visit func(*html.Node)
	visit = func(element *html.Node) {
		if element.Type == html.ElementNode {
			if element.Data == "a" && readAttribute(element, "href") == "/nps/login/out" {
				testingContext.Error("logout still navigates to a GET endpoint")
			}
			if element.Data == "button" && readAttribute(element, "id") == "nps-logout" && readAttribute(element, "type") == "button" {
				hasButton = true
			}
			if element.Data == "script" && readAttribute(element, "src") == "" {
				for child := element.FirstChild; child != nil; child = child.NextSibling {
					if child.Type == html.TextNode {
						script.WriteString(child.Data)
					}
				}
			}
		}
		for child := element.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(document)
	if !hasButton {
		testingContext.Error("logout must be a non-navigation button")
	}
	var results []struct {
		Name, Method, URL, Location string
		Requests, Errors            int
		During, After               bool
	}
	runAjaxSessionJavaScript(testingContext, script.String(), `
const cases = [
    {name: 'explicit-login-url', response: {login_url: '/custom/login'}, expected: '/custom/login'},
    {name: 'redirected-html', response: '<html>Login</html>', expected: '/nps/login/index'},
    {name: 'server-error', failure: true, expected: '/current/page'}
];
const results = cases.map(testCase => {
    let click;
    let errors = 0;
    const requests = [];
    const button = {disabled: false};
    const element = {
        on: (name, handler) => { click = handler; },
        prop: (name, value) => {
            if (value === undefined) return button[name];
            button[name] = value;
            return element;
        }
    };
    const jquery = () => element;
    jquery.ajax = options => { requests.push(options); };
    const sandbox = {$: jquery, window: {location: {href: '/current/page'}},
        toastr: {error: () => { errors++; }}, langreply: message => message};
    vm.runInNewContext(source, sandbox);
    if (click) { click.call(button); click.call(button); }
    const during = button.disabled;
    const request = requests[0];
    if (request) {
        if (testCase.failure) request.error({status: 500, responseJSON: {msg: 'Logout failed'}});
        else request.success(testCase.response);
        request.complete();
    }
    return {name: testCase.name, method: request && request.type, url: request && request.url,
        location: sandbox.window.location.href, requests: requests.length, errors,
        during, after: button.disabled};
});
process.stdout.write(JSON.stringify(results));
`, &results)
	for _, result := range results {
		testingContext.Run(result.Name, func(testingContext *testing.T) {
			if result.Method != "POST" || result.URL != "/nps/login/out" || result.Requests != 1 || !result.During || result.After {
				testingContext.Errorf("invalid logout request/button lifecycle: %+v", result)
			}
			expectedURL := "/nps/login/index"
			if result.Name == "explicit-login-url" {
				expectedURL = "/custom/login"
			}
			if result.Name == "server-error" {
				expectedURL = "/current/page"
				if result.Errors != 1 {
					testingContext.Errorf("logout failure notifications=%d, want 1", result.Errors)
				}
			}
			if result.Location != expectedURL {
				testingContext.Errorf("location=%q, want %q", result.Location, expectedURL)
			}
		})
	}
}
