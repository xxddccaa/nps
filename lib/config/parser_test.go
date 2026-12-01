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
