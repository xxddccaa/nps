package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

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
		_ = os.MkdirAll(store.Settings.LogDir, 0o755)
		return store.Settings.LogDir
	}
	logsDir := defaultLogDir()
	_ = os.MkdirAll(logsDir, 0o755)
	return logsDir
}

// getClientLogFilePath 获取客户端的独立日志文件路径
func getClientLogFilePath(vkey string) string {
	logsDir := getLogsPath()
	// 如果传入的是包含 addr|vkey 的 id，则提取最后一段作为 vkey
	if strings.Contains(vkey, "|") {
		parts := strings.Split(vkey, "|")
		vkey = parts[len(parts)-1]
	}
	// 进一步替换可能在 vkey 中出现的不适合作为文件名的字符
	vkey = strings.ReplaceAll(vkey, ":", "-")
	vkey = strings.ReplaceAll(vkey, "\\", "-")
	vkey = strings.ReplaceAll(vkey, "/", "-")
	return filepath.Join(logsDir, fmt.Sprintf("npc-client-%s.log", vkey))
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

func (a *App) GetClientStates() (map[string]string, error) {
	store, err := loadPersistentStore()
	if err != nil {
		return map[string]string{}, nil
	}
	if store.ClientStates == nil {
		return map[string]string{}, nil
	}
	return store.ClientStates, nil
}

func (a *App) SaveClientStates(m map[string]string) error {
	_ = updatePersistentStore(func(store *PersistentStore) error {
		store.ClientStates = m
		return nil
	})
	return nil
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

func addShortcut(sc ShortClient) {
	_ = updatePersistentStore(func(store *PersistentStore) error {
		store.Shortcuts = append(store.Shortcuts, sc)
		return nil
	})
}

func (a *App) AddShortcut(arg string) error {
	// accept a JSON string from frontend
	var sc ShortClient
	if err := json.Unmarshal([]byte(arg), &sc); err != nil {
		return err
	}
	addShortcut(sc)
	return nil
}

func (a *App) AddShortcutFromBase64(s string) error {
	if s == "" {
		return errors.New("无效的启动命令")
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	payload := string(b)
	if !strings.HasPrefix(payload, "nps:") {
		return errors.New("无效的启动命令")
	}
	payload = payload[len("nps:"):]
	parts := strings.Split(payload, "|")
	if len(parts) != 4 {
		return errors.New("无效的启动命令")
	}
	tls := false
	if parts[3] == "true" {
		tls = true
	}
	sc := ShortClient{Name: parts[0], Addr: parts[1], Key: parts[2], TLS: tls}

	// Check if shortcut already exists
	if store, err := loadPersistentStore(); err == nil {
		for _, existing := range store.Shortcuts {
			if existing.Addr == sc.Addr && existing.Key == sc.Key {
				return errors.New("该客户端已被添加")
			}
		}
	}

	addShortcut(sc)
	return nil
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
				break
			}
		}
		return nil
	})
}

func (a *App) ToggleClient(name, addr, key string, tls bool, runningState bool) error {
	id := addr + "|" + key
	slog.Info("ToggleClient called", "name", name, "addr", addr, "tls", tls, "runningState", runningState)
	if runningState {
		if startClientRun(id, addr, key, tls) {
			slog.Info("Starting NPC client", "id", id)
		} else {
			slog.Info("Client already running", "id", id)
		}
	} else if stopClientRun(id) {
		slog.Info("Stopping NPC client", "id", id)
	} else {
		slog.Info("Client not running, nothing to stop", "id", id)
	}
	return nil
}

// GetConnectionLogs 获取指定客户端的连接日志（直接读内存缓冲，无需解析文件）
func (a *App) GetConnectionLogs(clientId string) ([]ConnectionLog, error) {
	return getClientLogStore(clientId).snapshot(), nil
}

// ClearConnectionLogs 清空指定客户端的连接日志（内存缓冲与日志文件）
func (a *App) ClearConnectionLogs(clientId string) error {
	return getClientLogStore(clientId).clear()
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
