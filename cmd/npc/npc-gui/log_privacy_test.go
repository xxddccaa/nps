package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const privacyKey = "vkey-SECRET-12345"

func isolateLogs(testHandle *testing.T) string {
	testHandle.Helper()
	isolateGUIStorage(testHandle)
	closeAllLogStores()
	testHandle.Cleanup(closeAllLogStores)
	return getLogsPath()
}

func allFilesUnder(testHandle *testing.T, dir string) map[string]string {
	testHandle.Helper()
	files := map[string]string{}
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		files[path] = string(content)
		return nil
	})
	if err != nil {
		testHandle.Fatal(err)
	}
	return files
}

func TestClientLogFileNameIsHashOfAddressAndKey(testHandle *testing.T) {
	logs := isolateLogs(testHandle)
	id := "srv.example:8024|" + privacyKey
	sum := sha256.Sum256([]byte(id))
	want := filepath.Join(logs, "npc-client-"+hex.EncodeToString(sum[:8])+".log")
	if got := getClientLogFilePath(id); got != want {
		testHandle.Fatalf("log path = %s, want %s", got, want)
	}
	if strings.Contains(getClientLogFilePath(id), privacyKey) {
		testHandle.Fatal("key appears in the log file name")
	}
	if getClientLogFilePath("srv.example:8025|"+privacyKey) == getClientLogFilePath(id) {
		testHandle.Fatal("one key on two servers shares a log file")
	}
	if getClientLogFilePath("a|b|c") == getClientLogFilePath("a|b|d") {
		testHandle.Fatal("ids differing in the last segment collide")
	}
}

func TestClientLogsNeverContainTheKey(testHandle *testing.T) {
	logs := isolateLogs(testHandle)
	id := "srv.example:8024|" + privacyKey
	store := getClientLogStore(id)
	store.log("info", "启动 NPC 客户端: vkey=%s", privacyKey)
	store.log("error", "dial failed for %s on port 8024", privacyKey)
	store.log("info", "plain line")
	for _, entry := range store.snapshot() {
		if strings.Contains(entry.Message, privacyKey) {
			testHandle.Fatalf("key reached the in-memory log: %q", entry.Message)
		}
	}
	closeAllLogStores()
	for path, content := range allFilesUnder(testHandle, logs) {
		if strings.Contains(content, privacyKey) {
			testHandle.Fatalf("key reached %s: %s", path, content)
		}
	}
	reopened := getClientLogStore(id).snapshot()
	if len(reopened) != 3 || reopened[2].Message != "plain line" {
		testHandle.Fatalf("history not preserved: %#v", reopened)
	}
	for _, entry := range reopened {
		if entry.ClientId != id {
			testHandle.Fatalf("reloaded entry lost its client id: %#v", entry)
		}
	}
}

func TestShortKeysDoNotGarbleLogs(testHandle *testing.T) {
	isolateLogs(testHandle)
	store := getClientLogStore("srv:1|ab")
	store.log("info", "connect to server about abc")
	if got := store.snapshot()[0].Message; got != "connect to server about abc" {
		testHandle.Fatalf("short key rewrote ordinary text: %q", got)
	}
}

func TestExistingPlaintextLogsAreMigratedAndScrubbed(testHandle *testing.T) {
	logs := isolateLogs(testHandle)
	id := "srv.example:8024|" + privacyKey
	legacy := filepath.Join(logs, "npc-client-"+privacyKey+".log")
	line, _ := json.Marshal(ConnectionLog{Timestamp: "2026-01-01 10:00:00", Message: "启动 NPC 客户端: server=srv.example:8024, vkey=" + privacyKey + ", tls=false", Type: "info", ClientId: id})
	second, _ := json.Marshal(ConnectionLog{Timestamp: "2026-01-01 10:00:01", Message: "ok", Type: "info", ClientId: id})
	if err := os.WriteFile(legacy, append(append(line, '\n'), append(second, '\n')...), 0o644); err != nil {
		testHandle.Fatal(err)
	}
	if err := os.WriteFile(legacy+".1", append(line, '\n'), 0o644); err != nil {
		testHandle.Fatal(err)
	}

	snapshot := getClientLogStore(id).snapshot()
	if len(snapshot) != 2 || snapshot[1].Message != "ok" {
		testHandle.Fatalf("legacy history lost: %#v", snapshot)
	}
	for _, entry := range snapshot {
		if strings.Contains(entry.Message, privacyKey) {
			testHandle.Fatalf("legacy line not scrubbed in memory: %q", entry.Message)
		}
	}
	closeAllLogStores()
	for path, content := range allFilesUnder(testHandle, logs) {
		if strings.Contains(path, privacyKey) || strings.Contains(content, privacyKey) {
			testHandle.Fatalf("key still on disk in %s", path)
		}
	}
	if _, err := os.Stat(getClientLogFilePath(id) + ".1"); err != nil {
		testHandle.Fatalf("rotated history not migrated: %v", err)
	}
}

func TestLogFilesAreOwnerOnly(testHandle *testing.T) {
	logs := isolateLogs(testHandle)
	id := "srv:1|" + privacyKey
	getClientLogStore(id).log("info", "x")
	closeAllLogStores()
	path := getClientLogFilePath(id)
	info, err := os.Stat(path)
	if err != nil {
		testHandle.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 && filepath.Separator == '/' {
		testHandle.Fatalf("%s mode = %v", path, info.Mode().Perm())
	}
	_ = logs
}

func TestAppLogDoesNotRecordTheKey(testHandle *testing.T) {
	factory := &fakeFactory{offline: true}
	installFakeClients(testHandle, factory)
	var captured bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&captured, &slog.HandlerOptions{Level: slog.LevelDebug})))
	testHandle.Cleanup(func() { slog.SetDefault(original) })

	app := &App{}
	if _, err := app.AddShortcut(`{"name":"n","addr":"srv.example:8024","key":"` + privacyKey + `"}`); err != nil {
		testHandle.Fatal(err)
	}
	if err := app.ToggleClient("n", "srv.example:8024", privacyKey, false, true); err != nil {
		testHandle.Fatal(err)
	}
	if err := app.ToggleClient("n", "srv.example:8024", privacyKey, false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "client started", func() bool { return factory.count() == 1 })
	if err := app.ToggleClient("n", "srv.example:8024", privacyKey, false, false); err != nil {
		testHandle.Fatal(err)
	}
	if err := app.ToggleClient("n", "srv.example:8024", privacyKey, false, false); err != nil {
		testHandle.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if strings.Contains(captured.String(), privacyKey) {
		testHandle.Fatalf("application log records the key: %s", captured.String())
	}
	if captured.Len() == 0 {
		testHandle.Fatal("nothing captured, the test proves nothing")
	}
}

func TestStartLogLineHasNoKey(testHandle *testing.T) {
	factory := &fakeFactory{offline: true}
	installFakeClients(testHandle, factory)
	app := &App{}
	if _, err := app.AddShortcut(`{"name":"n","addr":"srv.example:8024","key":"` + privacyKey + `"}`); err != nil {
		testHandle.Fatal(err)
	}
	if err := app.ToggleClient("n", "srv.example:8024", privacyKey, false, true); err != nil {
		testHandle.Fatal(err)
	}
	eventually(testHandle, "start line logged", func() bool {
		return len(getClientLogStore("srv.example:8024|"+privacyKey).snapshot()) > 0
	})
	for _, entry := range getClientLogStore("srv.example:8024|" + privacyKey).snapshot() {
		if strings.Contains(entry.Message, privacyKey) {
			testHandle.Fatalf("key in log: %q", entry.Message)
		}
	}
}

func TestApplicationLogHistoryIsScrubbed(testHandle *testing.T) {
	logs := isolateLogs(testHandle)
	if err := addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: privacyKey}); err != nil {
		testHandle.Fatal(err)
	}
	appLog := filepath.Join(logs, "npc-gui.log")
	old := `{"level":"INFO","msg":"Starting NPC client","id":"srv:1|` + privacyKey + `"}` + "\n" + `{"level":"INFO","msg":"keep me"}` + "\n"
	if err := os.WriteFile(appLog, []byte(old), 0o644); err != nil {
		testHandle.Fatal(err)
	}
	if err := os.WriteFile(appLog+".1", []byte(old), 0o644); err != nil {
		testHandle.Fatal(err)
	}
	scrubAppLogs(appLog)
	for _, name := range []string{appLog, appLog + ".1"} {
		content, err := os.ReadFile(name)
		if err != nil || strings.Contains(string(content), privacyKey) || !strings.Contains(string(content), "keep me") {
			testHandle.Fatalf("%s after scrub: %q, %v", name, content, err)
		}
	}
	leftovers, _ := filepath.Glob(filepath.Join(logs, ".scrub-*"))
	if len(leftovers) != 0 {
		testHandle.Fatalf("temporary files left behind: %v", leftovers)
	}
}
