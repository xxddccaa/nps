package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogEntriesCarryUniqueIncreasingSequence(testHandle *testing.T) {
	isolateLogs(testHandle)
	store := getClientLogStore("srv:1|key-for-seq")
	// Same text within the same second must stay distinguishable for the UI.
	for i := 0; i < 5; i++ {
		store.log("error", "连接服务器失败，将自动重连")
	}
	entries := store.snapshot()
	if len(entries) != 5 {
		testHandle.Fatalf("entries = %d", len(entries))
	}
	for i := 1; i < len(entries); i++ {
		if entries[i].Seq <= entries[i-1].Seq {
			testHandle.Fatalf("sequence not increasing: %d then %d", entries[i-1].Seq, entries[i].Seq)
		}
	}
	if entries[0].Seq <= 0 {
		testHandle.Fatalf("sequence starts at %d", entries[0].Seq)
	}
}

func TestSequenceContinuesAfterReloadAndClear(testHandle *testing.T) {
	isolateLogs(testHandle)
	id := "srv:1|key-for-reload"
	store := getClientLogStore(id)
	store.log("info", "one")
	store.log("info", "two")
	closeAllLogStores()

	reloaded := getClientLogStore(id)
	reloaded.log("info", "three")
	entries := reloaded.snapshot()
	seen := map[int64]bool{}
	for _, entry := range entries {
		if seen[entry.Seq] {
			testHandle.Fatalf("duplicate sequence %d after reload: %#v", entry.Seq, entries)
		}
		seen[entry.Seq] = true
	}
	if len(entries) != 3 || entries[2].Message != "three" {
		testHandle.Fatalf("unexpected entries: %#v", entries)
	}
	last := entries[2].Seq
	if err := reloaded.clear(); err != nil {
		testHandle.Fatal(err)
	}
	reloaded.log("info", "after clear")
	if after := reloaded.snapshot(); len(after) != 1 || after[0].Seq <= last {
		testHandle.Fatalf("sequence restarted after clear (a stale UI copy would hide new lines): %#v", after)
	}
}

func TestClearRemovesRotatedFiles(testHandle *testing.T) {
	logs := isolateLogs(testHandle)
	id := "srv:1|key-for-clear"
	store := getClientLogStore(id)
	store.log("info", "current")
	path := getClientLogFilePath(id)
	for _, suffix := range []string{".1", ".2", ".3"} {
		if err := os.WriteFile(path+suffix, []byte(`{"message":"rotated"}`+"\n"), 0o600); err != nil {
			testHandle.Fatal(err)
		}
	}
	other := filepath.Join(logs, "npc-client-ffffffffffffffff.log.1")
	if err := os.WriteFile(other, []byte("someone else\n"), 0o600); err != nil {
		testHandle.Fatal(err)
	}

	if err := store.clear(); err != nil {
		testHandle.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		testHandle.Fatalf("current file not emptied: %v, %v", info, err)
	}
	for _, suffix := range []string{".1", ".2", ".3"} {
		if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
			testHandle.Fatalf("rotated file %s survived clear: %v", suffix, err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		testHandle.Fatalf("clear touched another client's rotated file: %v", err)
	}
	store.log("info", "fresh")
	if entries := store.snapshot(); len(entries) != 1 {
		testHandle.Fatalf("store unusable after clear: %#v", entries)
	}
	closeAllLogStores()
	if reloaded := getClientLogStore(id).snapshot(); len(reloaded) != 1 || reloaded[0].Message != "fresh" {
		testHandle.Fatalf("cleared history came back after restart: %#v", reloaded)
	}
}

func TestOpenLogDirectory(testHandle *testing.T) {
	logs := isolateLogs(testHandle)
	original := openDirectory
	testHandle.Cleanup(func() { openDirectory = original })

	var opened string
	openDirectory = func(_ *App, dir string) error {
		opened = dir
		return nil
	}
	if err := (&App{}).OpenLogDirectory(); err != nil {
		testHandle.Fatal(err)
	}
	if opened != logs {
		testHandle.Fatalf("opened %q, want %q", opened, logs)
	}

	// The directory may have been removed since startup; opening must recreate it, not fail.
	if err := os.RemoveAll(logs); err != nil {
		testHandle.Fatal(err)
	}
	opened = ""
	if err := (&App{}).OpenLogDirectory(); err != nil {
		testHandle.Fatal(err)
	}
	if info, err := os.Stat(opened); err != nil || !info.IsDir() {
		testHandle.Fatalf("directory not recreated: %v", err)
	}

	openDirectory = func(*App, string) error { return errors.New("no file manager") }
	err := (&App{}).OpenLogDirectory()
	if err == nil || !strings.Contains(err.Error(), "打开日志目录失败") || !strings.Contains(err.Error(), "no file manager") {
		testHandle.Fatalf("failure not reported in Chinese with the cause: %v", err)
	}
}
