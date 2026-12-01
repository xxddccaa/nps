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
	"sync"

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

var (
	shortcuts   []ShortClient
	shortcutsMu sync.Mutex
)

func NewApp(app *application.App, window *application.WebviewWindow) *App {
	return &App{app: app, window: window}
}

func (a *App) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	// 初始化日志系统：应用日志走 slog，客户端日志走内存缓冲 + JSON 文件
	initAppLogger()

	go cleanupUpdateBackup()

	// 同步开机启动状态：检查配置与实际注册表是否一致
	go func() {
		store, err := loadPersistentStore()
		if err == nil {
			actualEnabled := isStartupEnabled()
			if store.Settings.StartupEnabled && !actualEnabled {
				// 配置说启用，但实际未启用，则启用之
				slog.Info("同步开机启动状态：启用")
				if err := enableStartup(); err != nil {
					slog.Error("同步开机启动失败", "err", err)
				}
			} else if !store.Settings.StartupEnabled && actualEnabled {
				// 配置说禁用，但实际已启用，则禁用之
				slog.Info("同步开机启动状态：禁用")
				if err := disableStartup(); err != nil {
					slog.Error("同步开机启动失败", "err", err)
				}
			}
		}
	}()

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

func getLogsPath() string {
	// 尝试从配置中读取用户设置的日志目录
	store, err := loadPersistentStore()
	if err == nil && store.Settings.LogDir != "" {
		// 确保目录存在
		_ = os.MkdirAll(store.Settings.LogDir, 0o755)
		return store.Settings.LogDir
	}

	// 如果没有配置或读取失败，使用默认路径
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	cfgDir := filepath.Join(dir, "npc")
	_ = os.MkdirAll(cfgDir, 0o755)
	logsDir := filepath.Join(cfgDir, "logs")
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

// 持久化文件结构（向后兼容旧的仅数组格式）
type GuiSettings struct {
	StartupEnabled      bool   `json:"startupEnabled"`
	RememberClientState bool   `json:"rememberClientState"`
	LogDir              string `json:"logDir"`
	ThemeMode           string `json:"themeMode"` // "auto", "light", "dark"
}

type PersistentStore struct {
	Shortcuts    []ShortClient     `json:"shortcuts"`
	Settings     GuiSettings       `json:"settings,omitempty"`
	ClientStates map[string]string `json:"clientStates,omitempty"`
}

func getStoragePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	cfgDir := filepath.Join(dir, "npc")
	_ = os.MkdirAll(cfgDir, 0o755)
	return filepath.Join(cfgDir, "npc_data.json")
}

// 读取持久化 store，向后兼容：如果是数组则解析为 shortcuts
func loadPersistentStore() (PersistentStore, error) {
	p := getStoragePath()
	b, err := os.ReadFile(p)
	if err != nil {
		return PersistentStore{}, err
	}

	// 尝试解析为对象结构
	var store PersistentStore
	if err := json.Unmarshal(b, &store); err == nil {
		// 如果文件是对象但没有 shortcuts 字段，ensure empty slice
		if store.Shortcuts == nil {
			store.Shortcuts = []ShortClient{}
		}
		return store, nil
	}

	// 兼容旧格式：直接是 ShortClient 数组
	var arr []ShortClient
	if err := json.Unmarshal(b, &arr); err == nil {
		return PersistentStore{Shortcuts: arr}, nil
	}

	return PersistentStore{}, errors.New("invalid storage format")
}

// 保存整个 store，保持 settings 与 clientStates
func savePersistentStoreLocked(store PersistentStore) {
	p := getStoragePath()
	if data, err := json.MarshalIndent(store, "", "  "); err == nil {
		_ = os.WriteFile(p, data, 0o644)
	}
}

func loadShortcuts() {
	shortcutsMu.Lock()
	defer shortcutsMu.Unlock()
	p := getStoragePath()
	b, err := os.ReadFile(p)
	if err != nil {
		shortcuts = []ShortClient{}
		return
	}

	// 先尝试解析为对象格式
	var store PersistentStore
	if err := json.Unmarshal(b, &store); err == nil {
		shortcuts = store.Shortcuts
		if shortcuts == nil {
			shortcuts = []ShortClient{}
		}
		return
	}

	// 兼容旧格式：直接是 ShortClient 数组
	var s []ShortClient
	if err := json.Unmarshal(b, &s); err != nil {
		shortcuts = []ShortClient{}
		return
	}
	shortcuts = s
}

func saveShortcuts() {
	shortcutsMu.Lock()
	defer shortcutsMu.Unlock()
	saveShortcutsLocked()
}

func saveShortcutsLocked() {
	p := getStoragePath()

	var store PersistentStore
	// 尝试读取已有 store 以保留 settings/clientStates
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &store) // ignore errors, we'll overwrite shortcuts
	}
	store.Shortcuts = shortcuts
	savePersistentStoreLocked(store)
}

// 以下为对 settings 与 clientStates 的访问方法（供前端调用）
func (a *App) GetGuiSettings() (GuiSettings, error) {
	store, err := loadPersistentStore()
	if err != nil {
		// 返回默认值
		return GuiSettings{StartupEnabled: true, RememberClientState: true, LogDir: getLogsPath(), ThemeMode: "auto"}, nil
	}
	// 合并默认值
	s := store.Settings
	// 如果 LogDir 为空，使用默认路径
	if s.LogDir == "" {
		s.LogDir = getLogsPath()
	}
	// 如果 ThemeMode 为空，使用默认值 "auto"
	if s.ThemeMode == "" {
		s.ThemeMode = "auto"
	}
	// 检测是否为首次使用（配置为空），如果是则使用默认值 true
	// 注意：这里无法区分用户主动设置为 false 还是从未设置过，所以采用保守策略
	// 只有当配置文件存在但 Settings 字段完全为空时才认为是首次使用
	isFirstTime := !s.StartupEnabled && !s.RememberClientState
	if isFirstTime {
		// 首次使用，设置为默认值 true
		s.StartupEnabled = true
		s.RememberClientState = true
	}
	return s, nil
}

func (a *App) SaveGuiSettings(s GuiSettings) error {
	shortcutsMu.Lock()
	defer shortcutsMu.Unlock()
	store, _ := loadPersistentStore()

	// 保存之前检查开机启动设置是否有变化
	oldStartupEnabled := store.Settings.StartupEnabled

	store.Settings = s
	// 如果 LogDir 为空，填充默认
	if store.Settings.LogDir == "" {
		store.Settings.LogDir = getLogsPath()
	}
	savePersistentStoreLocked(store)

	// 如果开机启动设置发生变化，应用到系统
	if oldStartupEnabled != s.StartupEnabled {
		if s.StartupEnabled {
			if err := enableStartup(); err != nil {
				slog.Error("启用开机启动失败", "err", err)
				return fmt.Errorf("启用开机启动失败: %v", err)
			}
			slog.Info("已启用开机启动")
		} else {
			if err := disableStartup(); err != nil {
				slog.Error("禁用开机启动失败", "err", err)
				return fmt.Errorf("禁用开机启动失败: %v", err)
			}
			slog.Info("已禁用开机启动")
		}
	}

	return nil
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
	shortcutsMu.Lock()
	defer shortcutsMu.Unlock()
	store, _ := loadPersistentStore()
	store.ClientStates = m
	savePersistentStoreLocked(store)
	return nil
}

// GetDefaultLogDir 获取默认日志目录路径
func (a *App) GetDefaultLogDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	cfgDir := filepath.Join(dir, "npc")
	logsDir := filepath.Join(cfgDir, "logs")
	return logsDir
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
	shortcutsMu.Lock()
	shortcuts = append(shortcuts, sc)
	shortcutsMu.Unlock()
	saveShortcuts()
}

func findShortcutIndex(name, addr, key string) int {
	shortcutsMu.Lock()
	defer shortcutsMu.Unlock()
	for i, it := range shortcuts {
		if it.Name == name && it.Addr == addr && it.Key == key {
			return i
		}
	}
	return -1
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
	shortcutsMu.Lock()
	for _, existing := range shortcuts {
		if existing.Addr == sc.Addr && existing.Key == sc.Key {
			shortcutsMu.Unlock()
			return errors.New("该客户端已被添加")
		}
	}
	shortcutsMu.Unlock()

	addShortcut(sc)
	return nil
}

func (a *App) GetShortcuts() ([]ShortClient, error) {
	loadShortcuts()
	shortcutsMu.Lock()
	res := make([]ShortClient, len(shortcuts))
	copy(res, shortcuts)
	shortcutsMu.Unlock()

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

	// remove from slice
	shortcutsMu.Lock()
	defer shortcutsMu.Unlock()
	idx := -1
	for i, it := range shortcuts {
		if it.Name == name && it.Addr == addr && it.Key == key {
			idx = i
			break
		}
	}
	if idx == -1 {
		return nil
	}
	shortcuts = append(shortcuts[:idx], shortcuts[idx+1:]...)
	saveShortcutsLocked()
	return nil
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

// enableStartup 启用开机启动（跨平台）
func enableStartup() error {
	return enableStartupImpl()
}

// disableStartup 禁用开机启动（跨平台）
func disableStartup() error {
	return disableStartupImpl()
}

// isStartupEnabled 检查是否已启用开机启动（跨平台）
func isStartupEnabled() bool {
	return isStartupEnabledImpl()
}
