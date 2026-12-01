package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
	shortcutsMu.Lock()
	originalShortcuts := shortcuts
	shortcuts = nil
	shortcutsMu.Unlock()
	testHandle.Cleanup(func() {
		shortcutsMu.Lock()
		shortcuts = originalShortcuts
		shortcutsMu.Unlock()
	})
	return storagePath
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
	shortcutsMu.Lock()
	savePersistentStoreLocked(store)
	shortcutsMu.Unlock()
	loadShortcuts()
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
	shortcutsMu.Lock()
	savePersistentStoreLocked(store)
	shortcutsMu.Unlock()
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
