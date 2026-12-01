package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"ehang.io/nps/lib/version"
)

func readBuildFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBuildMetadataVersionsMatchLibVersion(t *testing.T) {
	want := version.VERSION

	regexpChecks := []struct {
		path, pattern, wantValue string
	}{
		{"build/config.yml", `(?m)^  version: "([^"]+)"`, want},
		{"build/windows/wails.exe.manifest", `name="com\.nps\.client" version="([^"]+)"`, want},
		{"build/windows/nsis/wails_tools.nsh", `!define INFO_PRODUCTVERSION "([^"]+)"`, want},
		{"build/linux/nfpm/nfpm.yaml", `(?m)^version: "([^"]+)"`, want},
		{"build/darwin/Info.plist", `<key>CFBundleVersion</key>\s*<string>([^<]+)</string>`, want},
		{"build/darwin/Info.plist", `<key>CFBundleShortVersionString</key>\s*<string>([^<]+)</string>`, want},
		{"build/darwin/Info.dev.plist", `<key>CFBundleVersion</key>\s*<string>([^<]+)</string>`, want},
		{"build/darwin/Info.dev.plist", `<key>CFBundleShortVersionString</key>\s*<string>([^<]+)</string>`, want},
		// MSIX requires a four-part version, the Wails template appends ".0" to the product version.
		{"build/windows/msix/app_manifest.xml", `Version="([^"]+)"\s+ProcessorArchitecture`, want + ".0"},
		{"build/windows/msix/template.xml", `PackageInformation[^>]*?Version="([^"]+)"`, want + ".0"},
	}
	for _, check := range regexpChecks {
		matches := regexp.MustCompile(check.pattern).FindStringSubmatch(readBuildFile(t, check.path))
		if matches == nil {
			t.Errorf("%s: pattern %q not found", check.path, check.pattern)
			continue
		}
		if matches[1] != check.wantValue {
			t.Errorf("%s: version %q, want %q (lib/version)", check.path, matches[1], check.wantValue)
		}
	}

	var info struct {
		Fixed struct {
			FileVersion string `json:"file_version"`
		} `json:"fixed"`
		Info map[string]struct {
			ProductVersion string
		} `json:"info"`
	}
	if err := json.Unmarshal([]byte(readBuildFile(t, "build/windows/info.json")), &info); err != nil {
		t.Fatal(err)
	}
	if info.Fixed.FileVersion != want {
		t.Errorf("info.json file_version %q, want %q", info.Fixed.FileVersion, want)
	}
	if info.Info["0000"].ProductVersion != want {
		t.Errorf("info.json ProductVersion %q, want %q", info.Info["0000"].ProductVersion, want)
	}

	if comment := readBuildFile(t, "build/windows/nsis/project.nsi"); !strings.Contains(comment, `# Default "`+want+`"`) {
		t.Errorf("project.nsi default-version comment does not mention %q", want)
	}
}
