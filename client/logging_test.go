package client

import (
	"fmt"
	"strings"
	"testing"
)

type captureClientLogger struct{ messages []string }

func (logger *captureClientLogger) Info(format string, values ...interface{}) {
	logger.messages = append(logger.messages, fmt.Sprintf(format, values...))
}
func (logger *captureClientLogger) Error(format string, values ...interface{}) {
	logger.Info(format, values...)
}
func (logger *captureClientLogger) Warn(format string, values ...interface{}) {
	logger.Info(format, values...)
}
func (logger *captureClientLogger) Trace(format string, values ...interface{}) {
	logger.Info(format, values...)
}

func TestEveryClientLogLevelRedactsSecrets(testingContext *testing.T) {
	logger := &captureClientLogger{}
	instance := NewRPClient("example.com:8024", "private-value", "tcp", "", nil, 0)
	instance.SetLogger(logger)
	for _, write := range []func(string, ...interface{}){instance.logInfo, instance.logError, instance.logWarn, instance.logTrace} {
		write("key %s, proxy %s", "private-value", "http://user:another-secret@example.com:8080")
	}
	for _, message := range logger.messages {
		if strings.Contains(message, "private-value") || strings.Contains(message, "another-secret") {
			testingContext.Errorf("client log contains credentials: %q", message)
		}
	}
}
