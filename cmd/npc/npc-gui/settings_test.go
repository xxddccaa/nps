package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"ehang.io/nps/client"
)

type startupFake struct {
	mu                        sync.Mutex
	on                        bool
	enableErr, disableErr     error
	enableCalls, disableCalls int
}

func installStartupFake(testHandle *testing.T, initial bool) *startupFake {
	testHandle.Helper()
	fake := &startupFake{on: initial}
	originalEnable, originalDisable, originalEnabled := startupEnable, startupDisable, startupEnabled
	startupEnable = func() error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		fake.enableCalls++
		if fake.enableErr != nil {
			return fake.enableErr
		}
		fake.on = true
		return nil
	}
	startupDisable = func() error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		fake.disableCalls++
		if fake.disableErr != nil {
			return fake.disableErr
		}
		fake.on = false
		return nil
	}
	startupEnabled = func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.on
	}
	testHandle.Cleanup(func() {
		startupEnable, startupDisable, startupEnabled = originalEnable, originalDisable, originalEnabled
	})
	return fake
}

func TestBothSwitchesCanBeSavedOff(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	installStartupFake(testHandle, false)
	app := &App{}
	want := GuiSettings{StartupEnabled: false, RememberClientState: false, LogDir: defaultLogDir(), ThemeMode: "dark"}
	if err := app.SaveGuiSettings(want); err != nil {
		testHandle.Fatal(err)
	}
	got, err := app.GetGuiSettings()
	if err != nil {
		testHandle.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		testHandle.Fatalf("saved settings changed on reload: %#v, want %#v", got, want)
	}
}

func TestLegacyFilesStillDistinguishSavedFromNeverSaved(testHandle *testing.T) {
	testCases := []struct {
		name    string
		payload string
		want    GuiSettings
	}{
		{name: "never saved, shortcuts only", payload: `{"shortcuts":[],"settings":{"startupEnabled":false,"rememberClientState":false,"logDir":"","themeMode":""}}`,
			want: GuiSettings{StartupEnabled: true, RememberClientState: true, LogDir: "", ThemeMode: "auto"}},
		{name: "saved by an older version with both off", payload: `{"shortcuts":[],"settings":{"startupEnabled":false,"rememberClientState":false,"logDir":"/logs","themeMode":"light"}}`,
			want: GuiSettings{StartupEnabled: false, RememberClientState: false, LogDir: "/logs", ThemeMode: "light"}},
		{name: "legacy bare array", payload: `[]`, want: GuiSettings{StartupEnabled: true, RememberClientState: true, ThemeMode: "auto"}},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			storagePath := isolateGUIStorage(testHandle)
			// The system state follows the saved choice, so the fake mirrors it to keep the overlay neutral.
			installStartupFake(testHandle, testCase.want.StartupEnabled)
			if err := os.MkdirAll(filepath.Dir(storagePath), 0o700); err != nil {
				testHandle.Fatal(err)
			}
			if err := os.WriteFile(storagePath, []byte(testCase.payload), 0o600); err != nil {
				testHandle.Fatal(err)
			}
			got, err := (&App{}).GetGuiSettings()
			if err != nil {
				testHandle.Fatal(err)
			}
			if testCase.want.LogDir == "" {
				testCase.want.LogDir = defaultLogDir()
			}
			if !reflect.DeepEqual(got, testCase.want) {
				testHandle.Fatalf("settings = %#v, want %#v", got, testCase.want)
			}
		})
	}
}

func TestFirstRunRegistersDefaultStartupAndRecordsIt(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	fake := installStartupFake(testHandle, false)
	syncStartupState()
	if !fake.on {
		testHandle.Fatal("the default startup choice was shown as on but never applied to the system")
	}
	settings, err := (&App{}).GetGuiSettings()
	if err != nil || !settings.StartupEnabled {
		testHandle.Fatalf("settings after first run: %#v, %v", settings, err)
	}
	store, err := loadPersistentStore()
	if err != nil || !store.SettingsSaved || !store.Settings.StartupEnabled || !store.Settings.RememberClientState {
		testHandle.Fatalf("defaults were not recorded: %#v, %v", store, err)
	}
	syncStartupState()
	if fake.enableCalls != 1 || fake.disableCalls != 0 {
		testHandle.Fatalf("sync is not idempotent: %d enables, %d disables", fake.enableCalls, fake.disableCalls)
	}
}

func TestFirstRunFailureIsRetriedNextStart(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	fake := installStartupFake(testHandle, false)
	fake.enableErr = errors.New("registry denied")
	syncStartupState()
	if store, _ := loadPersistentStore(); store.SettingsSaved {
		testHandle.Fatal("defaults recorded although the system was not changed")
	}
	settings, _ := (&App{}).GetGuiSettings()
	if settings.StartupEnabled {
		testHandle.Fatal("settings claim startup is on while the system says off")
	}
	fake.enableErr = nil
	syncStartupState()
	if !fake.on {
		testHandle.Fatal("startup not applied on the next start")
	}
}

func TestStartupSyncFollowsSavedChoice(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	fake := installStartupFake(testHandle, true)
	seedStore(testHandle, PersistentStore{Shortcuts: []ShortClient{}, SettingsSaved: true,
		Settings: GuiSettings{StartupEnabled: false, RememberClientState: true, ThemeMode: "auto"}})
	syncStartupState()
	if fake.on || fake.disableCalls != 1 {
		testHandle.Fatalf("saved off was not applied: on=%v disables=%d", fake.on, fake.disableCalls)
	}
}

func TestStartupSyncLeavesSystemAloneWhenSettingsUnreadable(testHandle *testing.T) {
	storagePath := isolateGUIStorage(testHandle)
	fake := installStartupFake(testHandle, true)
	if err := os.MkdirAll(filepath.Dir(storagePath), 0o700); err != nil {
		testHandle.Fatal(err)
	}
	if err := os.WriteFile(storagePath, []byte(`{broken`), 0o600); err != nil {
		testHandle.Fatal(err)
	}
	syncStartupState()
	if fake.enableCalls != 0 || fake.disableCalls != 0 || !fake.on {
		testHandle.Fatalf("system changed on unreadable settings: %d enables, %d disables", fake.enableCalls, fake.disableCalls)
	}
}

func TestSaveGuiSettingsAppliesStartupChanges(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	fake := installStartupFake(testHandle, false)
	app := &App{}
	settings := GuiSettings{StartupEnabled: true, RememberClientState: true, ThemeMode: "auto"}
	if err := app.SaveGuiSettings(settings); err != nil {
		testHandle.Fatal(err)
	}
	if !fake.on || fake.enableCalls != 1 {
		testHandle.Fatalf("enable not applied: on=%v calls=%d", fake.on, fake.enableCalls)
	}
	if err := app.SaveGuiSettings(settings); err != nil || fake.enableCalls != 1 {
		testHandle.Fatalf("unchanged choice touched the system again: %v, %d calls", err, fake.enableCalls)
	}
	settings.StartupEnabled = false
	if err := app.SaveGuiSettings(settings); err != nil {
		testHandle.Fatal(err)
	}
	if fake.on || fake.disableCalls != 1 {
		testHandle.Fatalf("disable not applied: on=%v calls=%d", fake.on, fake.disableCalls)
	}
}

func TestSaveGuiSettingsRepairsMissingSystemEntry(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	fake := installStartupFake(testHandle, false)
	seedStore(testHandle, PersistentStore{Shortcuts: []ShortClient{}, SettingsSaved: true,
		Settings: GuiSettings{StartupEnabled: true, RememberClientState: true, ThemeMode: "auto"}})
	if err := (&App{}).SaveGuiSettings(GuiSettings{StartupEnabled: true, RememberClientState: true, ThemeMode: "auto"}); err != nil {
		testHandle.Fatal(err)
	}
	if !fake.on {
		testHandle.Fatal("saved choice and system disagree after save")
	}
}

func TestSaveGuiSettingsStartupFailureReportsTruth(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	fake := installStartupFake(testHandle, false)
	fake.enableErr = errors.New("registry denied")
	app := &App{}
	err := app.SaveGuiSettings(GuiSettings{StartupEnabled: true, RememberClientState: false, ThemeMode: "light"})
	if err == nil {
		testHandle.Fatal("failure to change startup was not reported")
	}
	got, _ := app.GetGuiSettings()
	if got.StartupEnabled {
		testHandle.Fatal("settings claim startup is on although enabling failed")
	}
	if got.ThemeMode != "light" || got.RememberClientState {
		testHandle.Fatalf("other fields were lost with the failed startup change: %#v", got)
	}
}

func TestSaveGuiSettingsNormalizesThemeAndKeepsClientStates(testHandle *testing.T) {
	isolateGUIStorage(testHandle)
	installStartupFake(testHandle, false)
	seedStore(testHandle, PersistentStore{Shortcuts: []ShortClient{{Name: "n", Addr: "a:1", Key: "k"}},
		ClientStates: map[string]string{"a:1|k": clientIntentRunning}})
	if err := (&App{}).SaveGuiSettings(GuiSettings{ThemeMode: "neon"}); err != nil {
		testHandle.Fatal(err)
	}
	store, err := loadPersistentStore()
	if err != nil {
		testHandle.Fatal(err)
	}
	if store.Settings.ThemeMode != "auto" || store.ClientStates["a:1|k"] != clientIntentRunning || len(store.Shortcuts) != 1 {
		testHandle.Fatalf("unexpected store after save: %#v", store)
	}
}

func TestToggleRecordsUserIntentNotObservedStatus(testHandle *testing.T) {
	factory := &fakeFactory{offline: true}
	installFakeClients(testHandle, factory)
	app := &App{}
	addShortcut(ShortClient{Name: "n", Addr: "srv:1", Key: "k"})
	intent := func() string {
		store, err := loadPersistentStore()
		if err != nil {
			testHandle.Fatal(err)
		}
		return store.ClientStates["srv:1|k"]
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	// The client never connects, yet the user asked for it to run.
	if got := intent(); got != clientIntentRunning {
		testHandle.Fatalf("intent after start = %q", got)
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, false); err != nil {
		testHandle.Fatal(err)
	}
	if got := intent(); got != clientIntentStopped {
		testHandle.Fatalf("intent after stop = %q", got)
	}
	if err := app.ToggleClient("n", "srv:1", "k", false, true); err != nil {
		testHandle.Fatal(err)
	}
	if err := app.RemoveShortcut("n", "srv:1", "k"); err != nil {
		testHandle.Fatal(err)
	}
	if got := intent(); got != "" {
		testHandle.Fatalf("intent of a removed client kept: %q", got)
	}
}

func TestRestoreClientsFollowsIntentWhenRememberingIsOn(testHandle *testing.T) {
	testCases := []struct {
		name     string
		remember bool
		want     []string
	}{
		{name: "remember on", remember: true, want: []string{"a:1", "c:3", "d:4"}},
		{name: "remember off", remember: false, want: nil},
	}
	for _, testCase := range testCases {
		testHandle.Run(testCase.name, func(testHandle *testing.T) {
			var mu sync.Mutex
			var started []string
			factory := &fakeFactory{offline: true}
			installFakeClients(testHandle, factory)
			newRPCClient = func(server, vkey string, tlsEnable bool, logger client.Logger) rpcClient {
				mu.Lock()
				started = append(started, server)
				mu.Unlock()
				return factory.build(server, vkey, tlsEnable, logger)
			}
			seedStore(testHandle, PersistentStore{
				SettingsSaved: true,
				Settings:      GuiSettings{RememberClientState: testCase.remember, ThemeMode: "auto"},
				Shortcuts: []ShortClient{
					{Name: "A", Addr: "a:1", Key: "k"}, {Name: "B", Addr: "b:2", Key: "k"},
					{Name: "C", Addr: "c:3", Key: "k"}, {Name: "D", Addr: "d:4", Key: "k"}, {Name: "E", Addr: "e:5", Key: "k"},
				},
				ClientStates: map[string]string{
					"a:1|k": clientIntentRunning, "b:2|k": clientIntentStopped,
					"c:3|k": "connected", "d:4|k": "connecting",
				},
			})
			restoreClients()
			time.Sleep(150 * time.Millisecond)
			mu.Lock()
			defer mu.Unlock()
			if !sameElements(started, testCase.want) {
				testHandle.Fatalf("restored %v, want %v", started, testCase.want)
			}
		})
	}
}

func sameElements(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]int{}
	for _, item := range got {
		seen[item]++
	}
	for _, item := range want {
		seen[item]--
	}
	for _, count := range seen {
		if count != 0 {
			return false
		}
	}
	return true
}
