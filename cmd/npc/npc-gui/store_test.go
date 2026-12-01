package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func writeRawStore(testHandle *testing.T, storagePath, payload string, mode os.FileMode) {
	testHandle.Helper()
	if err := os.MkdirAll(filepath.Dir(storagePath), 0o700); err != nil {
		testHandle.Fatal(err)
	}
	if err := os.WriteFile(storagePath, []byte(payload), mode); err != nil {
		testHandle.Fatal(err)
	}
}

func TestStoreWriteReplacesFileAtomicallyAndLeavesNoTemporaryFiles(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	writeRawStore(testHandle, storagePath, `{"shortcuts":[{"name":"old","addr":"a:1","key":"k"}]}`, 0o600)
	oldHandle, err := os.Open(storagePath)
	if err != nil {
		testHandle.Fatal(err)
	}
	defer oldHandle.Close()

	if err := addShortcut(ShortClient{Name: "new", Addr: "b:2", Key: "k"}); err != nil {
		testHandle.Fatal(err)
	}
	// A reader that opened the file before the update still sees the complete previous content, which
	// only holds when the new content was written elsewhere and swapped in.
	previous := make([]byte, 4096)
	count, _ := oldHandle.Read(previous)
	if !strings.Contains(string(previous[:count]), `"old"`) || strings.Contains(string(previous[:count]), `"new"`) {
		testHandle.Fatalf("file was rewritten in place: %q", previous[:count])
	}
	current, err := os.ReadFile(storagePath)
	if err != nil || !strings.Contains(string(current), `"new"`) || !strings.Contains(string(current), `"old"`) {
		testHandle.Fatalf("updated file incomplete: %q, %v", current, err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(storagePath), ".npc_data-*"))
	if len(leftovers) != 0 {
		testHandle.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestFailedWriteKeepsMemoryAndFileUntouched(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	writeRawStore(testHandle, storagePath, `{"shortcuts":[{"name":"kept","addr":"a:1","key":"k"}]}`, 0o600)
	if _, err := loadPersistentStore(); err != nil {
		testHandle.Fatal(err)
	}
	// Replacing the file by a non-empty directory makes the final rename fail.
	if err := os.Remove(storagePath); err != nil {
		testHandle.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(storagePath, "blocker"), 0o700); err != nil {
		testHandle.Fatal(err)
	}
	if err := addShortcut(ShortClient{Name: "lost", Addr: "b:2", Key: "k"}); err == nil {
		testHandle.Fatal("write failure was not reported")
	}
	store, err := loadPersistentStore()
	if err != nil || len(store.Shortcuts) != 1 || store.Shortcuts[0].Name != "kept" {
		testHandle.Fatalf("memory diverged from disk after failed write: %#v, %v", store.Shortcuts, err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(storagePath), ".npc_data-*"))
	if len(leftovers) != 0 {
		testHandle.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestStoreFilesArePrivate(testHandle *testing.T) {
	if runtime.GOOS == "windows" {
		testHandle.Skip("POSIX permission bits do not apply")
	}
	storagePath := isolateGUIStorage(testHandle)
	writeRawStore(testHandle, storagePath, `{"shortcuts":[]}`, 0o644)
	if err := os.Chmod(storagePath, 0o644); err != nil {
		testHandle.Fatal(err)
	}
	if err := addShortcut(ShortClient{Name: "n", Addr: "a:1", Key: "secret"}); err != nil {
		testHandle.Fatal(err)
	}
	info, err := os.Stat(storagePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		testHandle.Fatalf("store mode = %v, %v", info.Mode().Perm(), err)
	}
}

func TestNewStoreDirectoryIsPrivate(testHandle *testing.T) {
	if runtime.GOOS == "windows" {
		testHandle.Skip("POSIX permission bits do not apply")
	}
	storagePath := isolateGUIStorage(testHandle)
	if err := addShortcut(ShortClient{Name: "n", Addr: "a:1", Key: "secret"}); err != nil {
		testHandle.Fatal(err)
	}
	info, err := os.Stat(filepath.Dir(storagePath))
	if err != nil || info.Mode().Perm() != 0o700 {
		testHandle.Fatalf("config directory mode = %v, %v", info.Mode().Perm(), err)
	}
}

func TestCorruptStoreIsBackedUpNotCleared(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	corrupt := `{"shortcuts":[{"name":"precious","addr":"a:1","key":"secret"}`
	writeRawStore(testHandle, storagePath, corrupt, 0o600)

	_, err := loadPersistentStore()
	if err == nil || !strings.Contains(err.Error(), "损坏") {
		testHandle.Fatalf("corruption not reported in Chinese: %v", err)
	}
	backups, _ := filepath.Glob(storagePath + ".corrupt-*")
	if len(backups) != 1 {
		testHandle.Fatalf("expected one backup, found %v", backups)
	}
	if !strings.Contains(err.Error(), backups[0]) {
		testHandle.Fatalf("error does not name the backup: %v", err)
	}
	saved, readErr := os.ReadFile(backups[0])
	if readErr != nil || string(saved) != corrupt {
		testHandle.Fatalf("backup content changed: %q, %v", saved, readErr)
	}
	if notice := takeStoreNotice(); notice == "" || !strings.Contains(notice, backups[0]) {
		testHandle.Fatalf("UI notice missing: %q", notice)
	}
	if notice := takeStoreNotice(); notice != "" {
		testHandle.Fatalf("notice repeated: %q", notice)
	}

	if err := addShortcut(ShortClient{Name: "fresh", Addr: "b:2", Key: "k"}); err != nil {
		testHandle.Fatalf("store unusable after recovery: %v", err)
	}
	if again, _ := filepath.Glob(storagePath + ".corrupt-*"); len(again) != 1 {
		testHandle.Fatalf("recovery created extra backups: %v", again)
	}
	store, err := loadPersistentStore()
	if err != nil || len(store.Shortcuts) != 1 || store.Shortcuts[0].Name != "fresh" {
		testHandle.Fatalf("unexpected store after recovery: %#v, %v", store.Shortcuts, err)
	}
}

func TestUnreadableStoreIsNeitherBackedUpNorOverwritten(testHandle *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		testHandle.Skip("permission denial cannot be simulated here")
	}
	storagePath := isolateGUIStorage(testHandle)
	payload := `{"shortcuts":[{"name":"mine","addr":"a:1","key":"k"}]}`
	writeRawStore(testHandle, storagePath, payload, 0o600)
	if err := os.Chmod(storagePath, 0); err != nil {
		testHandle.Fatal(err)
	}
	testHandle.Cleanup(func() { _ = os.Chmod(storagePath, 0o600) })

	if _, err := loadPersistentStore(); err == nil {
		testHandle.Fatal("unreadable store reported as empty")
	}
	if err := addShortcut(ShortClient{Name: "x", Addr: "b:2", Key: "k"}); err == nil {
		testHandle.Fatal("write went ahead although the store could not be read")
	}
	_ = os.Chmod(storagePath, 0o600)
	if saved, _ := os.ReadFile(storagePath); string(saved) != payload {
		testHandle.Fatalf("store modified: %q", saved)
	}
	if backups, _ := filepath.Glob(storagePath + ".corrupt-*"); len(backups) != 0 {
		testHandle.Fatalf("readable-but-locked store treated as corrupt: %v", backups)
	}
}

func TestStaleTemporaryFilesAreRemovedOnLoad(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	writeRawStore(testHandle, storagePath, `{"shortcuts":[]}`, 0o600)
	stale := filepath.Join(filepath.Dir(storagePath), ".npc_data-123.tmp")
	if err := os.WriteFile(stale, []byte("half"), 0o600); err != nil {
		testHandle.Fatal(err)
	}
	if _, err := loadPersistentStore(); err != nil {
		testHandle.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		testHandle.Fatalf("stale temporary file kept: %v", err)
	}
}

func TestConcurrentAddsOfOneShortcutStoreExactlyOne(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	var group sync.WaitGroup
	var mu sync.Mutex
	var duplicates, successes int
	for worker := 0; worker < 32; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			err := addShortcut(ShortClient{Name: "same", Addr: "a:1", Key: "k"})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			} else if errors.Is(err, errDuplicateShortcut) {
				duplicates++
			} else {
				testHandle.Errorf("unexpected error: %v", err)
			}
		}()
	}
	group.Wait()
	store, _ := loadPersistentStore()
	if successes != 1 || duplicates != 31 || len(store.Shortcuts) != 1 {
		testHandle.Fatalf("successes=%d duplicates=%d stored=%d", successes, duplicates, len(store.Shortcuts))
	}
}

func TestConcurrentMutationsLoseNothingAndMatchDisk(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	app := &App{}
	var group sync.WaitGroup
	for worker := 0; worker < 24; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			addr := fmt.Sprintf("h%d:1", worker)
			if err := addShortcut(ShortClient{Name: addr, Addr: addr, Key: "k"}); err != nil {
				testHandle.Errorf("add %s: %v", addr, err)
			}
			if worker%2 == 0 {
				if err := app.RemoveShortcut(addr, addr, "k"); err != nil {
					testHandle.Errorf("remove %s: %v", addr, err)
				}
			}
		}()
	}
	group.Wait()
	inMemory, _ := loadPersistentStore()
	onDisk, err := readStoreFile(storagePath)
	if err != nil {
		testHandle.Fatal(err)
	}
	if len(inMemory.Shortcuts) != 12 || len(onDisk.Shortcuts) != 12 {
		testHandle.Fatalf("memory has %d, disk has %d, want 12 each", len(inMemory.Shortcuts), len(onDisk.Shortcuts))
	}
}

func TestStartupSyncSkipsWhenStoreWasRecovered(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	fake := installStartupFake(testHandle, false)
	writeRawStore(testHandle, storagePath, `{garbage`, 0o600)
	// Whoever loads first consumes the error; the sync must still know not to treat the empty store as new.
	_, _ = loadPersistentStore()
	syncStartupState()
	if fake.enableCalls != 0 || fake.disableCalls != 0 {
		testHandle.Fatalf("a recovered store was treated as a first run: %d enables", fake.enableCalls)
	}
}
