package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigBOMAndValuesContainingEquals(testingContext *testing.T) {
	path := filepath.Join(testingContext.TempDir(), "npc.conf")
	contents := "\ufeff[common]\nserver_addr=127.0.0.1:8024\nvkey=abc==\nbasic_password=a=b=c\n[web]\nhost=example.com\nheader_Cookie=session=abc==\n"
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		testingContext.Fatal(err)
	}
	configuration, err := NewConfig(path)
	if err != nil || configuration == nil || configuration.CommonConfig == nil {
		testingContext.Fatalf("BOM config rejected: %v", err)
	}
	if configuration.CommonConfig.VKey != "abc==" || configuration.CommonConfig.Client.Cnf.P != "a=b=c" || len(configuration.Hosts) != 1 || !strings.Contains(configuration.Hosts[0].HeaderChange, "session=abc==") {
		testingContext.Fatalf("values were truncated: %+v", configuration)
	}
	if strings.HasPrefix(configuration.content, "\ufeff") {
		testingContext.Fatal("BOM was not removed")
	}
}

func TestConfigMissingCommonAndReadFailureReturnErrors(testingContext *testing.T) {
	path := filepath.Join(testingContext.TempDir(), "npc.conf")
	for _, contents := range []string{"", "[tunnel]\nmode=tcp\nport=9000\n"} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			testingContext.Fatal(err)
		}
		configuration, err := NewConfig(path)
		if err == nil || configuration != nil {
			testingContext.Errorf("missing [common] did not return a nil config and error: %+v, %v", configuration, err)
		}
	}
	configuration, err := NewConfig(filepath.Join(testingContext.TempDir(), "missing"))
	if err == nil || configuration != nil {
		testingContext.Errorf("read failure did not return a nil config and error: %+v, %v", configuration, err)
	}
}

func TestConfigurationParsersPreserveEquals(testingContext *testing.T) {
	if configuration := dealCommon("vkey=a=b\n"); configuration.VKey != "a=b" {
		testingContext.Error("common value truncated")
	}
	if host := dealHost("host=example.com\nheader_Cookie=a=b\n"); !strings.Contains(host.HeaderChange, "a=b") {
		testingContext.Error("header value truncated")
	}
	if health := dealHealth("health_http_url=/check?token=a=b\n"); health.HttpHealthUrl != "/check?token=a=b" {
		testingContext.Error("health URL truncated")
	}
}

func TestConfigSectionKindIsDecidedByHostKey(testingContext *testing.T) {
	type expectation struct {
		host   bool
		target string
		port   string
		name   string
	}
	cases := []struct {
		name     string
		section  string
		expected expectation
	}{
		{"ip target", "mode=tcp\nserver_port=10022\ntarget_addr=127.0.0.1:22\n", expectation{false, "127.0.0.1:22", "10022", ""}},
		{"localhost target", "mode=tcp\nserver_port=10022\ntarget_addr=localhost:22\n", expectation{false, "localhost:22", "10022", ""}},
		{"udp localhost target", "mode=udp\nserver_port=10053\ntarget_addr=localhost:53\n", expectation{false, "localhost:53", "10053", ""}},
		{"comment mentions host", "# forward to the host machine\nmode=tcp\nserver_port=10022\ntarget_addr=127.0.0.1:22\n", expectation{false, "127.0.0.1:22", "10022", ""}},
		{"commented out host key", "#host=example.com\nmode=tcp\nserver_port=10022\ntarget_addr=127.0.0.1:22\n", expectation{false, "127.0.0.1:22", "10022", ""}},
		{"value contains host", "mode=tcp\nserver_port=10022\npassword=ghost\ntarget_addr=127.0.0.1:22\n", expectation{false, "127.0.0.1:22", "10022", ""}},
		{"header value contains host", "mode=tcp\nserver_port=10022\nheader_X-Origin=host\ntarget_addr=127.0.0.1:22\n", expectation{false, "127.0.0.1:22", "10022", ""}},
		{"real host section", "host=example.com\ntarget_addr=127.0.0.1:8080\n", expectation{true, "127.0.0.1:8080", "", "example.com"}},
		{"host section with localhost target", "host=example.com\ntarget_addr=localhost:8080\n", expectation{true, "localhost:8080", "", "example.com"}},
		{"host key with spaces around equals", "host = example.com\ntarget_addr=127.0.0.1:8080\n", expectation{true, "127.0.0.1:8080", "", "example.com"}},
		{"host key after comment mentioning host", "# the host rule\nhost=example.com\ntarget_addr=127.0.0.1:8080\n", expectation{true, "127.0.0.1:8080", "", "example.com"}},
		{"host key with CRLF", "host=example.com\r\ntarget_addr=127.0.0.1:8080\r\n", expectation{true, "127.0.0.1:8080", "", "example.com"}},
	}
	for _, testCase := range cases {
		testingContext.Run(testCase.name, func(testingContext *testing.T) {
			path := filepath.Join(testingContext.TempDir(), "npc.conf")
			contents := "[common]\nserver_addr=127.0.0.1:8024\nvkey=abc\n[section]\n" + testCase.section
			if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
				testingContext.Fatal(err)
			}
			configuration, err := NewConfig(path)
			if err != nil {
				testingContext.Fatal(err)
			}
			if testCase.expected.host {
				if len(configuration.Hosts) != 1 || len(configuration.Tasks) != 0 {
					testingContext.Fatalf("want one host and no tunnel, got %d hosts and %d tunnels", len(configuration.Hosts), len(configuration.Tasks))
				}
				host := configuration.Hosts[0]
				if strings.TrimSpace(host.Host) != testCase.expected.name || strings.TrimSpace(host.Target.TargetStr) != testCase.expected.target {
					testingContext.Fatalf("unexpected host fields: host=%q target=%q", host.Host, host.Target.TargetStr)
				}
				return
			}
			if len(configuration.Tasks) != 1 || len(configuration.Hosts) != 0 {
				testingContext.Fatalf("want one tunnel and no host, got %d tunnels and %d hosts", len(configuration.Tasks), len(configuration.Hosts))
			}
			task := configuration.Tasks[0]
			if task.Ports != testCase.expected.port || task.Target.TargetStr != testCase.expected.target {
				testingContext.Fatalf("unexpected tunnel fields: port=%q target=%q", task.Ports, task.Target.TargetStr)
			}
		})
	}
}
