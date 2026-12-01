package common

import (
	"regexp"
	"strings"
)

var credentialPattern = regexp.MustCompile(`(?i)((?:vkey|password|web_password|basic_password)\s*[:=]\s*|--?(?:vkey|password)\s+)(?:"[^"]*"|'[^']*'|[^\s,;]+)`)
var proxyUserPattern = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/@\s]+@`)

func RedactSecrets(message string, secrets ...string) string {
	message = credentialPattern.ReplaceAllString(message, "${1}***")
	message = proxyUserPattern.ReplaceAllString(message, "${1}***@")
	for _, secret := range secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "***")
		}
	}
	return message
}
