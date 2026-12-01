package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func isolateGUIStorage(testHandle *testing.T) string {
	testHandle.Helper()
	homeDir := testHandle.TempDir()
	configDir := filepath.Join(homeDir, "config")
	testHandle.Setenv("HOME", homeDir)
	testHandle.Setenv("APPDATA", configDir)
	testHandle.Setenv("XDG_CONFIG_HOME", configDir)
	storagePath := getStoragePath()
	relativePath, err := filepath.Rel(homeDir, storagePath)
	if err != nil || strings.HasPrefix(relativePath, "..") {
		testHandle.Fatalf("storage escaped temporary directory: %q, %v", storagePath, err)
	}
	resetStoreCache()
	testHandle.Cleanup(resetStoreCache)
	return storagePath
}

func resetStoreCache() {
	storeCache.Lock()
	storeCache.loaded = false
	storeCache.store = PersistentStore{}
	storeCache.path = ""
	storeCache.Unlock()
}

func seedStore(testHandle *testing.T, store PersistentStore) {
	testHandle.Helper()
	if err := updatePersistentStore(func(current *PersistentStore) error {
		*current = store
		return nil
	}); err != nil {
		testHandle.Fatal(err)
	}
}

func TestPersistentStoreFormats(testHandle *testing.T) {
	testCases := []struct {
		name    string
		payload string
		want    PersistentStore
		wantErr bool
	}{
		{name: "object without shortcuts", payload: `{"settings":{"themeMode":"dark"}}`, want: PersistentStore{Shortcuts: []ShortClient{}, Settings: GuiSettings{ThemeMode: "dark"}}},
		{name: "legacy array", payload: `[{"name":"legacy","addr":"server","key":"secret","tls":true}]`, want: PersistentStore{Shortcuts: []ShortClient{{Name: "legacy", Addr: "server", Key: "secret", TLS: true}}}},
		{name: "null object", payload: `null`, want: PersistentStore{Shortcuts: []ShortClient{}}},
		{name: "malformed JSON", payload: `{`, wantErr: true},
		{name: "invalid shortcut field", payload: `{"shortcuts":"invalid"}`, wantErr: true},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			storagePath := isolateGUIStorage(testHandle)
			if err := os.MkdirAll(filepath.Dir(storagePath), 0o700); err != nil {
				testHandle.Fatal(err)
			}
			if err := os.WriteFile(storagePath, []byte(testCase.payload), 0o600); err != nil {
				testHandle.Fatal(err)
			}
			store, err := loadPersistentStore()
			if (err != nil) != testCase.wantErr {
				testHandle.Fatalf("unexpected load error: %v", err)
			}
			if !testCase.wantErr && !reflect.DeepEqual(store, testCase.want) {
				testHandle.Fatalf("unexpected store: %#v, want %#v", store, testCase.want)
			}
		})
	}
}

func TestShortcutsPreserveSettingsAndStates(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	store := PersistentStore{
		Shortcuts:    []ShortClient{{Name: "first", Addr: "server", Key: "secret"}},
		Settings:     GuiSettings{RememberClientState: true, LogDir: "/custom/logs", ThemeMode: "dark"},
		ClientStates: map[string]string{"server|secret": "connected"},
	}
	seedStore(testHandle, store)
	added := ShortClient{Name: "second", Addr: "other", Key: "key", TLS: true}
	addShortcut(added)
	want := store
	want.Shortcuts = append(want.Shortcuts, added)
	loaded, err := loadPersistentStore()
	if err != nil {
		testHandle.Fatal(err)
	}
	if !reflect.DeepEqual(loaded, want) {
		testHandle.Fatalf("shortcut save changed settings or states: %#v, want %#v", loaded, want)
	}
}

func TestGuiSettingsExistingFalseDefaults(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	app := &App{}
	settings, err := app.GetGuiSettings()
	if err != nil {
		testHandle.Fatal(err)
	}
	wantDefaults := GuiSettings{StartupEnabled: true, RememberClientState: true, LogDir: filepath.Join(filepath.Dir(storagePath), "logs"), ThemeMode: "auto"}
	if !reflect.DeepEqual(settings, wantDefaults) {
		testHandle.Fatalf("unexpected missing-file defaults: %#v", settings)
	}
	store := PersistentStore{Shortcuts: []ShortClient{}, Settings: GuiSettings{LogDir: "/custom/logs", ThemeMode: "dark"}}
	seedStore(testHandle, store)
	settings, err = app.GetGuiSettings()
	if err != nil {
		testHandle.Fatal(err)
	}
	want := store.Settings
	want.StartupEnabled = true
	want.RememberClientState = true
	if !reflect.DeepEqual(settings, want) {
		testHandle.Fatalf("unexpected existing false/false behavior: %#v, want %#v", settings, want)
	}
}

func TestGetShortcutsServesFromMemory(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	if err := os.MkdirAll(filepath.Dir(storagePath), 0o700); err != nil {
		testHandle.Fatal(err)
	}
	payload := `{"shortcuts":[{"name":"one","addr":"a:1","key":"k1"},{"name":"two","addr":"b:2","key":"k2"}]}`
	if err := os.WriteFile(storagePath, []byte(payload), 0o600); err != nil {
		testHandle.Fatal(err)
	}
	app := &App{}
	first, err := app.GetShortcuts()
	if err != nil || len(first) != 2 {
		testHandle.Fatalf("first read: %v, %v", first, err)
	}
	// The 2-second UI poll and the tray tooltip both call GetShortcuts; neither may touch the disk again.
	if err := os.WriteFile(storagePath, []byte(`[]`), 0o600); err != nil {
		testHandle.Fatal(err)
	}
	second, err := app.GetShortcuts()
	if err != nil || len(second) != 2 {
		testHandle.Fatalf("second read hit the disk: %v, %v", second, err)
	}
	if err := os.Remove(storagePath); err != nil {
		testHandle.Fatal(err)
	}
	if third, _ := app.GetShortcuts(); len(third) != 2 {
		testHandle.Fatalf("third read hit the disk: %v", third)
	}
}

func TestShortcutMutationsReachMemoryAndDisk(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	app := &App{}
	if list, _ := app.GetShortcuts(); len(list) != 0 {
		testHandle.Fatalf("unexpected shortcuts: %v", list)
	}
	addShortcut(ShortClient{Name: "one", Addr: "a:1", Key: "k1"})
	addShortcut(ShortClient{Name: "two", Addr: "b:2", Key: "k2"})
	if list, _ := app.GetShortcuts(); len(list) != 2 {
		testHandle.Fatalf("added shortcuts missing from memory: %v", list)
	}
	onDisk, err := os.ReadFile(storagePath)
	if err != nil || !strings.Contains(string(onDisk), `"k2"`) {
		testHandle.Fatalf("added shortcut not persisted: %s, %v", onDisk, err)
	}
	if err := app.RemoveShortcut("one", "a:1", "k1"); err != nil {
		testHandle.Fatal(err)
	}
	list, _ := app.GetShortcuts()
	if len(list) != 1 || list[0].Key != "k2" {
		testHandle.Fatalf("removed shortcut still listed: %v", list)
	}
	if onDisk, _ = os.ReadFile(storagePath); strings.Contains(string(onDisk), `"k1"`) {
		testHandle.Fatalf("removed shortcut still persisted: %s", onDisk)
	}
}

func TestReturnedShortcutsAreCopies(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	addShortcut(ShortClient{Name: "one", Addr: "a:1", Key: "k1"})
	app := &App{}
	list, _ := app.GetShortcuts()
	list[0].Name = "changed"
	if again, _ := app.GetShortcuts(); again[0].Name != "one" {
		testHandle.Fatal("callers can mutate the cached store")
	}
}

func TestSaveGuiSettingsDoesNotDeadlockOnDefaultLogDir(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	done := make(chan error, 1)
	go func() { done <- (&App{}).SaveGuiSettings(GuiSettings{ThemeMode: "dark"}) }()
	select {
	case err := <-done:
		if err != nil {
			testHandle.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		testHandle.Fatal("SaveGuiSettings did not return")
	}
	store, err := loadPersistentStore()
	if err != nil || store.Settings.LogDir != defaultLogDir() || store.Settings.ThemeMode != "dark" {
		testHandle.Fatalf("unexpected settings: %#v, %v", store.Settings, err)
	}
}
