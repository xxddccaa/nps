package common

import (
	"strings"
	"testing"
)

func TestRedactSecretsHandlesKeysFlagsAndProxyURLs(testingContext *testing.T) {
	for _, message := range []string{"key private-value failed", "-vkey=private-value -password another-secret", "proxy http://user:another-secret@example.com:8080", "web_password: another-secret"} {
		redacted := RedactSecrets(message, "private-value")
		if strings.Contains(redacted, "private-value") || strings.Contains(redacted, "another-secret") {
			testingContext.Errorf("secret remains in %q", redacted)
		}
	}
	if RedactSecrets("connection refused", "") != "connection refused" {
		testingContext.Error("empty secret corrupted log message")
	}
}
