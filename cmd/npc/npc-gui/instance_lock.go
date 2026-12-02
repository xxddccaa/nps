package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const instanceLockName = "npc_gui.lock"

var errInstanceRunning = errors.New("another instance holds the lock")

// instanceLockPath sits next to the store file: the lock protects that file, so it must resolve to
// the same directory the store does.
func instanceLockPath() string {
	return filepath.Join(filepath.Dir(getStoragePath()), instanceLockName)
}

// lockOrExit keeps a second GUI process from starting on platforms without Wails single-instance. Each
// process caches the whole store and rewrites the file from that cache, so two writers would erase each
// other's changes. Any failure other than contention is not fatal: refusing to start over a lock file
// problem would be worse than the small risk of a second writer.
func lockOrExit() {
	err := acquireInstanceLock(instanceLockPath())
	switch {
	case err == nil:
	case errors.Is(err, errInstanceRunning):
		fmt.Fprintln(os.Stderr, "NPS 客户端已在运行（配置目录已被另一个实例占用），本次启动已退出。")
		os.Exit(0)
	default:
		fmt.Fprintln(os.Stderr, "无法创建实例锁，将不加锁继续启动:", err)
	}
}
