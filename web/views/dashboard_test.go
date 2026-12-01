package views_test

import (
	"bytes"
	"html/template"
	"os"
	"strings"
	"testing"
)

func TestDashboardShowsAdvertisedServerAddress(testingContext *testing.T) {
	view, err := template.ParseFiles("index/index.html")
	if err != nil {
		testingContext.Fatal(err)
	}
	var rendered bytes.Buffer
	if err := view.Execute(&rendered, map[string]interface{}{"ip": "nps.example.com", "data": map[string]interface{}{"serverIp": "127.0.0.1"}}); err != nil {
		testingContext.Fatal(err)
	}
	if !strings.Contains(rendered.String(), "nps.example.com") || strings.Contains(rendered.String(), "127.0.0.1") || !strings.Contains(rendered.String(), `langtag="word-serverip"`) {
		testingContext.Fatal("dashboard uses the P2P address instead of the advertised server address")
	}
}

func TestLayoutLinksUseConfiguredRepository(testingContext *testing.T) {
	contents, err := os.ReadFile("public/layout.html")
	if err != nil {
		testingContext.Fatal(err)
	}
	if !strings.Contains(string(contents), `href="{{.repository_url}}"`) || strings.Contains(string(contents), "github.com/yisier/nps") || strings.Contains(string(contents), `href="https://ehang.io/nps"`) {
		testingContext.Fatal("layout links are not configured for this repository")
	}
	controller, err := os.ReadFile("../controllers/base.go")
	if err != nil {
		testingContext.Fatal(err)
	}
	if !strings.Contains(string(controller), `s.Data["repository_url"] = "https://github.com/" + version.Repository`) {
		testingContext.Fatal("controller does not supply the canonical repository link")
	}
}
