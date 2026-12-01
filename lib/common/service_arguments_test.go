package common

import (
	"flag"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceArgumentsMoveCredentialsOutOfCommandLine(testingContext *testing.T) {
	arguments, secrets, err := ServiceArguments([]string{"install", "-server=example.com:8024", "--vkey=secret-one", "-password", "secret-two", "-proxy=http://user:secret-three@example.com", "-tls_enable=false", "-debug=true"}, "/private/npc-service.json")
	if err != nil {
		testingContext.Fatal(err)
	}
	joined := strings.Join(arguments, " ")
	for _, secret := range []string{"secret-one", "secret-two", "secret-three"} {
		if strings.Contains(joined, secret) {
			testingContext.Errorf("service command exposes %q", secret)
		}
	}
	if secrets["vkey"] != "secret-one" || secrets["password"] != "secret-two" || secrets["proxy"] != "http://user:secret-three@example.com" {
		testingContext.Fatalf("credentials not preserved: %+v", secrets)
	}
	if !strings.Contains(joined, "-service_config=/private/npc-service.json") || !strings.Contains(joined, "-server=example.com:8024") || !strings.Contains(joined, "-tls_enable=false") || strings.Contains(joined, "debug=true") {
		testingContext.Fatalf("wrong service arguments: %+v", arguments)
	}
}

func TestServiceSecretsPreserveExplicitFlagsAndRejectUnknownFields(testingContext *testing.T) {
	flags := flag.NewFlagSet("npc", flag.ContinueOnError)
	key := flags.String("vkey", "", "")
	password := flags.String("password", "", "")
	flags.String("proxy", "", "")
	if err := flags.Set("vkey", "explicit"); err != nil {
		testingContext.Fatal(err)
	}
	path := filepath.Join(testingContext.TempDir(), "secrets.json")
	if err := WritePrivateFile(path, []byte(`{"vkey":"stored", "password":"private"}`)); err != nil {
		testingContext.Fatal(err)
	}
	if err := ApplyServiceSecrets(path, flags); err != nil {
		testingContext.Fatal(err)
	}
	if *key != "explicit" || *password != "private" {
		testingContext.Fatal("service credentials were lost or replaced explicit flags")
	}
	if err := WritePrivateFile(path, []byte(`{"config":"untrusted"}`)); err != nil {
		testingContext.Fatal(err)
	}
	if err := ApplyServiceSecrets(path, flags); err == nil {
		testingContext.Fatal("unknown service credential field accepted")
	}
}

func TestServiceArgumentsRejectMissingCredentialValue(testingContext *testing.T) {
	if _, _, err := ServiceArguments([]string{"install", "-vkey"}, "/private/secrets.json"); err == nil {
		testingContext.Fatal("missing credential value was accepted")
	}
}
