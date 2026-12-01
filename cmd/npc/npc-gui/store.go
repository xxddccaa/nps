package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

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
	// SettingsSaved is set once the settings were applied or chosen, so a stored all-false
	// settings block is no longer mistaken for "never configured".
	SettingsSaved bool `json:"settingsSaved,omitempty"`
}

var (
	errInvalidStoreFormat = errors.New("invalid storage format")
	errDuplicateShortcut  = errors.New("该客户端已被添加")
)

// storeCache keeps the parsed file in memory: the UI poll and the tray tooltip read the shortcut list
// every few seconds, and none of that may touch the disk. The file is only read once per path.
var storeCache struct {
	sync.Mutex
	path   string
	loaded bool
	store  PersistentStore

	// recovered marks a store that was reset because its file was corrupt. Nothing may treat it as a
	// first run, which would silently re-apply defaults over choices that are lost, not unset.
	recovered bool
	notice    string
}

func getStoragePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "npc", "npc_data.json")
}

func clonePersistentStore(store PersistentStore) PersistentStore {
	out := store
	out.Shortcuts = append([]ShortClient{}, store.Shortcuts...)
	if store.ClientStates != nil {
		out.ClientStates = make(map[string]string, len(store.ClientStates))
		for key, value := range store.ClientStates {
			out.ClientStates[key] = value
		}
	}
	return out
}

// readStoreFile parses the store file, accepting the legacy format that was a bare shortcut array.
// Content that parses as neither yields errInvalidStoreFormat; I/O failures are returned as they are.
func readStoreFile(path string) (PersistentStore, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return PersistentStore{}, err
	}
	var store PersistentStore
	if err := json.Unmarshal(b, &store); err == nil {
		if store.Shortcuts == nil {
			store.Shortcuts = []ShortClient{}
		}
		return store, nil
	}
	var arr []ShortClient
	if err := json.Unmarshal(b, &arr); err == nil {
		return PersistentStore{Shortcuts: arr}, nil
	}
	return PersistentStore{}, errInvalidStoreFormat
}

// writeStoreFile never modifies the live file: a crash or a full disk mid-write must leave either the
// complete old content or the complete new content, because this file holds every saved vkey.
func writeStoreFile(path string, store PersistentStore) error {
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	staging, err := os.CreateTemp(dir, ".npc_data-*.tmp")
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = staging.Close()
			_ = os.Remove(staging.Name())
		}
	}()
	if _, err := staging.Write(data); err != nil {
		return err
	}
	if err := staging.Sync(); err != nil {
		return err
	}
	if err := staging.Close(); err != nil {
		return err
	}
	if err := os.Rename(staging.Name(), path); err != nil {
		return err
	}
	committed = true
	return nil
}

func removeStaleStoreTemps(path string) {
	stale, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".npc_data-*.tmp"))
	for _, name := range stale {
		_ = os.Remove(name)
	}
}

// quarantineCorruptStore moves an unparsable file aside instead of letting the next save overwrite it.
func quarantineCorruptStore(path string) (string, error) {
	backup := fmt.Sprintf("%s.corrupt-%s", path, time.Now().Format("20060102-150405.000"))
	if err := os.Rename(path, backup); err != nil {
		return "", err
	}
	_ = os.Chmod(backup, 0o600)
	return backup, nil
}

func ensureStoreLoadedLocked() error {
	path := getStoragePath()
	if storeCache.loaded && storeCache.path == path {
		return nil
	}
	removeStaleStoreTemps(path)
	store, err := readStoreFile(path)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		store = PersistentStore{Shortcuts: []ShortClient{}}
	case errors.Is(err, errInvalidStoreFormat):
		backup, backupErr := quarantineCorruptStore(path)
		if backupErr != nil {
			return fmt.Errorf("客户端配置文件已损坏，且无法备份，请手动处理 %s: %v", path, backupErr)
		}
		message := fmt.Sprintf("客户端配置文件已损坏，原文件已备份为 %s，客户端列表已重置为空", backup)
		storeCache.path, storeCache.loaded = path, true
		storeCache.store = PersistentStore{Shortcuts: []ShortClient{}}
		storeCache.recovered, storeCache.notice = true, message
		return errors.New(message)
	default:
		return fmt.Errorf("读取客户端配置文件失败: %v", err)
	}
	storeCache.path, storeCache.store, storeCache.loaded = path, store, true
	return nil
}

// takeStoreNotice hands the recovery message to the UI exactly once. The tray polls the shortcut list
// too, so the notice cannot ride on that call without being swallowed there.
func takeStoreNotice() string {
	storeCache.Lock()
	defer storeCache.Unlock()
	notice := storeCache.notice
	storeCache.notice = ""
	return notice
}

func storeWasRecovered() bool {
	storeCache.Lock()
	defer storeCache.Unlock()
	return storeCache.recovered
}

// loadPersistentStore returns a private copy of the cached store.
func loadPersistentStore() (PersistentStore, error) {
	storeCache.Lock()
	defer storeCache.Unlock()
	if err := ensureStoreLoadedLocked(); err != nil {
		return PersistentStore{}, err
	}
	return clonePersistentStore(storeCache.store), nil
}

// updatePersistentStore runs read, change, write and publish under one lock, so concurrent adds,
// removes and duplicate checks cannot interleave. The copy is published only after the file was
// written, so a failed write leaves memory and disk in agreement.
func updatePersistentStore(fn func(*PersistentStore) error) error {
	storeCache.Lock()
	defer storeCache.Unlock()
	if err := ensureStoreLoadedLocked(); err != nil {
		return err
	}
	next := clonePersistentStore(storeCache.store)
	if err := fn(&next); err != nil {
		return err
	}
	if err := writeStoreFile(storeCache.path, next); err != nil {
		return err
	}
	storeCache.store = next
	return nil
}
