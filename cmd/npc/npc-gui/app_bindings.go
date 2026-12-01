package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"ehang.io/nps/lib/version"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type App struct {
	app    *application.App
	window *application.WebviewWindow
	tray   *application.SystemTray
}

// ShortClient 与前端结构对应
type ShortClient struct {
	Name    string `json:"name"`
	Addr    string `json:"addr"`
	Key     string `json:"key"`
	TLS     bool   `json:"tls"`
	Running bool   `json:"running"` // 兼容旧版本，实际用Status
	Error   string `json:"error"`   // 连接错误信息
	Status  string `json:"status"`  // 连接状态: stopped, connecting, connected, auth_failed, network_failed
}

// ConnectionLog 连接日志项
type ConnectionLog struct {
	Timestamp string `json:"timestamp"`
	Message   string `json:"message"`
	Type      string `json:"type"` // "info", "error", "warning", "success"
	ClientId  string `json:"clientId"`
	// Seq is unique and increasing per client, and never restarts while the process runs. The timestamp
	// has one-second resolution, so it cannot tell two identical lines apart.
	Seq int64 `json:"seq"`
}

func NewApp(app *application.App, window *application.WebviewWindow) *App {
	return &App{app: app, window: window}
}

func (a *App) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	// 初始化日志系统：应用日志走 slog，客户端日志走内存缓冲 + JSON 文件
	initAppLogger()

	go cleanupUpdateBackup()

	// Synchronous so the settings page never reads the autostart state before it was reconciled.
	syncStartupState()
	go restoreClients()

	a.startTray()
	return nil
}

func (a *App) ServiceShutdown() error {
	setQuitting()
	stopAllClients()
	closeAllLogStores()
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
	return nil
}

func defaultLogDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "npc", "logs")
}

func getLogsPath() string {
	// 尝试从配置中读取用户设置的日志目录
	if store, err := loadPersistentStore(); err == nil && store.Settings.LogDir != "" {
		_ = os.MkdirAll(store.Settings.LogDir, 0o700)
		return store.Settings.LogDir
	}
	logsDir := defaultLogDir()
	_ = os.MkdirAll(logsDir, 0o700)
	return logsDir
}

// GetGuiSettings 返回生效的设置；开机启动开关以系统实际状态为准
func (a *App) GetGuiSettings() (GuiSettings, error) {
	store, err := loadPersistentStore()
	if err != nil {
		store = PersistentStore{}
	}
	settings := effectiveSettings(store)
	settings.StartupEnabled = startupEnabled()
	return settings, nil
}

// SaveGuiSettings 保存设置。开机启动变更先应用到系统，失败时保存系统的真实状态并返回错误。
func (a *App) SaveGuiSettings(s GuiSettings) error {
	s.ThemeMode = normalizeThemeMode(s.ThemeMode)
	var startupErr error
	if actual := startupEnabled(); s.StartupEnabled != actual {
		if startupErr = applyStartupChoice(s.StartupEnabled); startupErr != nil {
			slog.Error("应用开机启动设置失败", "err", startupErr)
			s.StartupEnabled = actual
		}
	}
	if err := updatePersistentStore(func(store *PersistentStore) error {
		previousLogDir := store.Settings.LogDir
		store.Settings = s
		if store.Settings.LogDir == "" {
			store.Settings.LogDir = previousLogDir
		}
		if store.Settings.LogDir == "" {
			store.Settings.LogDir = defaultLogDir()
		}
		store.SettingsSaved = true
		return nil
	}); err != nil {
		return err
	}
	return startupErr
}

// GetDefaultLogDir 获取默认日志目录路径
func (a *App) GetDefaultLogDir() string {
	return defaultLogDir()
}

// SelectDirectory 打开目录选择对话框
func (a *App) SelectDirectory() (string, error) {
	slog.Info("SelectDirectory 被调用")

	// 获取当前设置的日志目录作为默认目录
	defaultDir := ""
	store, err := loadPersistentStore()
	if err == nil && store.Settings.LogDir != "" {
		defaultDir = store.Settings.LogDir
	}

	slog.Info("默认目录", "dir", defaultDir)

	// 打开目录选择对话框
	dialog := a.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		CanChooseDirectories: true,
		CanChooseFiles:       false,
		Title:                "选择日志目录",
		Directory:            defaultDir,
	})
	selectedDir, err := dialog.PromptForSingleSelection()

	if err != nil {
		slog.Error("打开目录选择对话框失败", "err", err)
		return "", err
	}

	slog.Info("用户选择的目录", "dir", selectedDir)
	return selectedDir, nil
}

// GetAppVersion 返回来自 lib/version 的版本号
func (a *App) GetAppVersion() string {
	return version.VERSION
}

// insertShortcut checks for a duplicate and inserts inside one critical section; the client id is
// addr|key, so two entries with the same pair would share one running client.
func insertShortcut(sc ShortClient) (warning string, err error) {
	err = updatePersistentStore(func(store *PersistentStore) error {
		for _, existing := range store.Shortcuts {
			if existing.Addr == sc.Addr && existing.Key == sc.Key {
				return errDuplicateShortcut
			}
		}
		warning = sameKeyWarning(store.Shortcuts, sc, -1)
		store.Shortcuts = append(store.Shortcuts, sc)
		return nil
	})
	return warning, err
}

func addShortcut(sc ShortClient) error {
	_, err := insertShortcut(sc)
	return err
}

// AddShortcut 添加手工填写的客户端（参数为 ShortClient 的 JSON），校验与查重都在后端完成
func (a *App) AddShortcut(arg string) (AddShortcutResult, error) {
	var input ShortClient
	if err := json.Unmarshal([]byte(arg), &input); err != nil {
		return AddShortcutResult{}, errors.New("客户端信息格式错误")
	}
	sc, err := normalizeShortcut(input)
	if err != nil {
		return AddShortcutResult{}, err
	}
	warning, err := insertShortcut(sc)
	if err != nil {
		return AddShortcutResult{}, err
	}
	return AddShortcutResult{Shortcut: sc, Warning: warning}, nil
}

// AddShortcutFromBase64 添加快捷启动命令对应的客户端，兼容原文 nps:、标准/URL 安全、有无填充的 Base64
func (a *App) AddShortcutFromBase64(s string) (AddShortcutResult, error) {
	sc, err := parseQuickCommand(s)
	if err != nil {
		return AddShortcutResult{}, err
	}
	warning, err := insertShortcut(sc)
	if err != nil {
		return AddShortcutResult{}, err
	}
	return AddShortcutResult{Shortcut: sc, Warning: warning}, nil
}

// UpdateShortcut 编辑已有客户端，oldAddr/oldKey 定位原条目；地址、密钥或 TLS 变化时重启正在运行的客户端
func (a *App) UpdateShortcut(oldAddr, oldKey, arg string) (AddShortcutResult, error) {
	var input ShortClient
	if err := json.Unmarshal([]byte(arg), &input); err != nil {
		return AddShortcutResult{}, errors.New("客户端信息格式错误")
	}
	next, err := normalizeShortcut(input)
	if err != nil {
		return AddShortcutResult{}, err
	}
	oldID := oldAddr + "|" + oldKey
	var previous ShortClient
	var warning string
	err = updatePersistentStore(func(store *PersistentStore) error {
		index := -1
		for i, existing := range store.Shortcuts {
			if existing.Addr == oldAddr && existing.Key == oldKey {
				index = i
			} else if existing.Addr == next.Addr && existing.Key == next.Key {
				return errDuplicateShortcut
			}
		}
		if index < 0 {
			return errors.New("要编辑的客户端不存在，可能已被删除")
		}
		previous = store.Shortcuts[index]
		warning = sameKeyWarning(store.Shortcuts, next, index)
		store.Shortcuts[index] = next
		if oldID != clientID(next) {
			if state, ok := store.ClientStates[oldID]; ok {
				delete(store.ClientStates, oldID)
				store.ClientStates[clientID(next)] = state
			}
		}
		return nil
	})
	if err != nil {
		return AddShortcutResult{}, err
	}
	if oldID != clientID(next) || previous.TLS != next.TLS {
		if stopClientRun(oldID) {
			startClientRun(clientID(next), next.Addr, next.Key, next.TLS)
		}
	}
	return AddShortcutResult{Shortcut: next, Warning: warning}, nil
}

// TakeStoreNotice 返回一次性的存储恢复提示（配置文件损坏并已备份时非空）
func (a *App) TakeStoreNotice() string {
	return takeStoreNotice()
}

func (a *App) GetShortcuts() ([]ShortClient, error) {
	store, err := loadPersistentStore()
	if err != nil {
		return nil, err
	}
	res := store.Shortcuts

	for i := range res {
		res[i].Running = false
		res[i].Status = statusStopped
		res[i].Error = ""
		if run := lookupClientRun(res[i].Addr + "|" + res[i].Key); run != nil {
			res[i].Status, res[i].Error = run.snapshot()
			res[i].Running = res[i].Status == statusConnected
		}
	}
	return res, nil
}

func (a *App) RemoveShortcut(name, addr, key string) error {
	stopClientRun(addr + "|" + key)
	return updatePersistentStore(func(store *PersistentStore) error {
		for i, it := range store.Shortcuts {
			if it.Name == name && it.Addr == addr && it.Key == key {
				store.Shortcuts = append(store.Shortcuts[:i], store.Shortcuts[i+1:]...)
				delete(store.ClientStates, addr+"|"+key)
				break
			}
		}
		return nil
	})
}

func (a *App) ToggleClient(name, addr, key string, tls bool, runningState bool) error {
	id := addr + "|" + key
	slog.Info("ToggleClient called", "name", name, "addr", addr, "tls", tls, "runningState", runningState)
	recordClientIntent(id, runningState)
	if runningState {
		if startClientRun(id, addr, key, tls) {
			slog.Info("Starting NPC client", "addr", addr)
		} else {
			slog.Info("Client already running", "addr", addr)
		}
	} else if stopClientRun(id) {
		slog.Info("Stopping NPC client", "addr", addr)
	} else {
		slog.Info("Client not running, nothing to stop", "addr", addr)
	}
	return nil
}

// GetConnectionLogs 获取指定客户端的连接日志（直接读内存缓冲，无需解析文件）
func (a *App) GetConnectionLogs(clientId string) ([]ConnectionLog, error) {
	return getClientLogStore(clientId).snapshot(), nil
}

// ClearConnectionLogs 清空指定客户端的连接日志（内存缓冲、日志文件及其轮转文件）
func (a *App) ClearConnectionLogs(clientId string) error {
	return getClientLogStore(clientId).clear()
}

// openDirectory is replaceable so tests do not launch a file manager.
var openDirectory = func(a *App, dir string) error {
	if a == nil || a.app == nil {
		return errors.New("应用尚未就绪")
	}
	return a.app.Browser.OpenFile(dir)
}

// OpenLogDirectory 用系统文件管理器打开日志目录
func (a *App) OpenLogDirectory() error {
	dir := getLogsPath()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("打开日志目录失败: %v", err)
	}
	if err := openDirectory(a, dir); err != nil {
		return fmt.Errorf("打开日志目录失败: %v", err)
	}
	return nil
}

// getExecutablePath 获取当前可执行文件的完整路径
func getExecutablePath() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	// 解析符号链接，获取真实路径
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return "", err
	}
	return exePath, nil
}
