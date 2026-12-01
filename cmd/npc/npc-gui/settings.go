package main

import (
	"fmt"
	"log/slog"
)

const (
	defaultStartupEnabled      = true
	defaultRememberClientState = true

	clientIntentRunning = "running"
	clientIntentStopped = "stopped"
)

// Replaceable so tests never touch the real registry, LaunchAgents or autostart directory.
var (
	startupEnable  = enableStartupImpl
	startupDisable = disableStartupImpl
	startupEnabled = isStartupEnabledImpl
)

// settingsSaved tells "the user chose both switches off" apart from "nothing was ever saved". Files
// written before SettingsSaved existed always carry a non-empty theme once the settings page saved,
// while shortcut-only writes left it empty.
func settingsSaved(store PersistentStore) bool {
	return store.SettingsSaved || store.Settings.ThemeMode != ""
}

func effectiveSettings(store PersistentStore) GuiSettings {
	settings := store.Settings
	if !settingsSaved(store) {
		settings = GuiSettings{StartupEnabled: defaultStartupEnabled, RememberClientState: defaultRememberClientState}
	}
	if settings.LogDir == "" {
		settings.LogDir = defaultLogDir()
	}
	if settings.ThemeMode == "" {
		settings.ThemeMode = "auto"
	}
	return settings
}

func normalizeThemeMode(mode string) string {
	switch mode {
	case "light", "dark":
		return mode
	}
	return "auto"
}

// syncStartupState makes the system autostart entry match the saved choice. On a first run nothing is
// saved yet, so the default is applied and then recorded; it is recorded only after the system
// accepted it, so a failure is retried on the next start instead of being remembered as done.
func syncStartupState() {
	store, err := loadPersistentStore()
	if err != nil {
		slog.Error("读取设置失败，跳过开机启动同步", "err", err)
		return
	}
	if storeWasRecovered() {
		slog.Warn("配置文件刚从损坏中恢复，跳过开机启动同步以免覆盖原有选择")
		return
	}
	settings := effectiveSettings(store)
	if settings.StartupEnabled != startupEnabled() {
		var applyErr error
		if settings.StartupEnabled {
			slog.Info("同步开机启动状态：启用")
			applyErr = startupEnable()
		} else {
			slog.Info("同步开机启动状态：禁用")
			applyErr = startupDisable()
		}
		if applyErr != nil {
			slog.Error("同步开机启动失败", "err", applyErr)
			return
		}
	}
	if settingsSaved(store) {
		return
	}
	if err := updatePersistentStore(func(current *PersistentStore) error {
		if !settingsSaved(*current) {
			current.Settings = settings
			current.SettingsSaved = true
		}
		return nil
	}); err != nil {
		slog.Error("记录默认设置失败", "err", err)
	}
}

func applyStartupChoice(enable bool) error {
	if enable {
		if err := startupEnable(); err != nil {
			return fmt.Errorf("启用开机启动失败: %v", err)
		}
		slog.Info("已启用开机启动")
		return nil
	}
	if err := startupDisable(); err != nil {
		return fmt.Errorf("禁用开机启动失败: %v", err)
	}
	slog.Info("已禁用开机启动")
	return nil
}

// recordClientIntent stores what the user asked for. The observed status is useless for restoring: a
// client that was still connecting, or momentarily down, when the program exited was still wanted.
func recordClientIntent(id string, running bool) {
	value := clientIntentStopped
	if running {
		value = clientIntentRunning
	}
	if err := updatePersistentStore(func(store *PersistentStore) error {
		if store.ClientStates == nil {
			store.ClientStates = make(map[string]string)
		}
		store.ClientStates[id] = value
		return nil
	}); err != nil {
		slog.Error("保存客户端状态失败", "err", err)
	}
}

// wantsRunning also accepts the observed statuses older versions stored ("connected", "connecting").
func wantsRunning(state string) bool {
	return state != "" && state != clientIntentStopped
}

func restoreClients() {
	store, err := loadPersistentStore()
	if err != nil {
		slog.Error("读取客户端状态失败，跳过恢复", "err", err)
		return
	}
	if !effectiveSettings(store).RememberClientState {
		return
	}
	for _, shortcut := range store.Shortcuts {
		id := shortcut.Addr + "|" + shortcut.Key
		if wantsRunning(store.ClientStates[id]) && startClientRun(id, shortcut.Addr, shortcut.Key, shortcut.TLS) {
			slog.Info("已恢复上次运行的客户端", "name", shortcut.Name, "addr", shortcut.Addr)
		}
	}
}
