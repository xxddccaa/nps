package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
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

// storeCache keeps the parsed file in memory: the UI poll and the tray tooltip read the shortcut list
// every few seconds, and none of that may touch the disk. The file is only read once per path.
var storeCache struct {
	sync.Mutex
	path   string
	loaded bool
	store  PersistentStore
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
	return PersistentStore{}, errors.New("invalid storage format")
}

func writeStoreFile(path string, store PersistentStore) error {
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func ensureStoreLoadedLocked() error {
	path := getStoragePath()
	if storeCache.loaded && storeCache.path == path {
		return nil
	}
	store, err := readStoreFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		store, err = PersistentStore{Shortcuts: []ShortClient{}}, nil
	}
	if err != nil {
		return err
	}
	storeCache.path, storeCache.store, storeCache.loaded = path, store, true
	return nil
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

// updatePersistentStore applies fn to a copy and publishes it only after the file was written, so a
// failed write leaves memory and disk in agreement.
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
