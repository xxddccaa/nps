package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ehang.io/nps/lib/common"
)

// minRedactableKeyLen keeps a very short key from rewriting ordinary words ("a" would blank every
// letter a); such a key is still caught by the vkey=... pattern in common.RedactSecrets.
const minRedactableKeyLen = 4

// secretOfClientID returns the key part of an "addr|key" client id.
func secretOfClientID(clientID string) string {
	if _, key, ok := strings.Cut(clientID, "|"); ok {
		return key
	}
	return ""
}

func redactLogMessage(message, key string) string {
	if len(key) < minRedactableKeyLen {
		return common.RedactSecrets(message)
	}
	return common.RedactSecrets(message, key)
}

// clientLogFileName hashes the id so the file name is stable per addr|key yet reveals neither.
func clientLogFileName(clientID string) string {
	sum := sha256.Sum256([]byte(clientID))
	return "npc-client-" + hex.EncodeToString(sum[:8]) + ".log"
}

// getClientLogFilePath 获取客户端的独立日志文件路径
func getClientLogFilePath(clientID string) string {
	return filepath.Join(getLogsPath(), clientLogFileName(clientID))
}

// legacyClientLogFilePath is where earlier versions wrote: the key itself was the file name.
func legacyClientLogFilePath(clientID string) string {
	key := clientID
	if strings.Contains(key, "|") {
		parts := strings.Split(key, "|")
		key = parts[len(parts)-1]
	}
	key = strings.NewReplacer(":", "-", "\\", "-", "/", "-").Replace(key)
	return filepath.Join(getLogsPath(), fmt.Sprintf("npc-client-%s.log", key))
}

// migrateLegacyClientLogs moves history from the key-named files to the hashed name so it survives
// the rename. A destination that already exists is never overwritten.
func migrateLegacyClientLogs(clientID, target string) {
	legacy := legacyClientLogFilePath(clientID)
	if legacy == target {
		return
	}
	for _, suffix := range []string{"", ".1", ".2", ".3"} {
		if _, err := os.Stat(legacy + suffix); err != nil {
			continue
		}
		if _, err := os.Stat(target + suffix); err == nil {
			continue
		}
		_ = os.Rename(legacy+suffix, target+suffix)
	}
}

// rewriteLogLines replaces a file with transform applied to each line, only when something changed.
// The swap goes through a private temporary file so a crash never leaves a half-written log.
func rewriteLogLines(path string, transform func(line string) string) {
	original, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(original), "\n")
	changed := false
	for index, line := range lines {
		if line == "" {
			continue
		}
		if next := transform(line); next != line {
			lines[index] = next
			changed = true
		}
	}
	if !changed {
		return
	}
	staging, err := os.CreateTemp(filepath.Dir(path), ".scrub-*.tmp")
	if err != nil {
		return
	}
	_, writeErr := staging.WriteString(strings.Join(lines, "\n"))
	closeErr := staging.Close()
	if writeErr != nil || closeErr != nil || os.Rename(staging.Name(), path) != nil {
		_ = os.Remove(staging.Name())
	}
}

// scrubClientLogs removes the key (and the persisted client id that embeds it) from a client's log
// file and its rotated copies, which earlier versions wrote in clear text.
func scrubClientLogs(path, key string) {
	for _, suffix := range []string{"", ".1", ".2", ".3"} {
		rewriteLogLines(path+suffix, func(line string) string {
			var entry ConnectionLog
			if json.Unmarshal([]byte(line), &entry) != nil {
				return redactLogMessage(line, key)
			}
			entry.Message = redactLogMessage(entry.Message, key)
			entry.ClientId = ""
			out, err := json.Marshal(entry)
			if err != nil {
				return line
			}
			return string(out)
		})
	}
}

// scrubAppLogs removes every known key from the application log, whose older lines carried the
// full client id.
func scrubAppLogs(path string) {
	store, err := loadPersistentStore()
	if err != nil {
		return
	}
	var keys []string
	for _, shortcut := range store.Shortcuts {
		if len(shortcut.Key) >= minRedactableKeyLen {
			keys = append(keys, shortcut.Key)
		}
	}
	if len(keys) == 0 {
		return
	}
	for _, suffix := range []string{"", ".1", ".2", ".3"} {
		rewriteLogLines(path+suffix, func(line string) string { return common.RedactSecrets(line, keys...) })
	}
}
