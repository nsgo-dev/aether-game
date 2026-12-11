//go:build !js

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/nsgo/core"
)

// localProgressionStore opens the local save database. When it has to fall back (the -db DSN fails, or no save directory or SQLite file can be opened), it still returns a usable store plus a warning the lobby keeps on screen, so the player knows where progress goes.
func localProgressionStore(_ *core.Scope, opts appOptions) (progression.Store, string) {
	if opts.ephemeralSave {
		return progression.NewMemoryStore(), ""
	}
	var dsnWarning string
	if opts.dbDSN != "" {
		store, err := progression.OpenStore(opts.dbDSN)
		if err == nil {
			return store, ""
		}
		dsnWarning = fmt.Sprintf("无法打开指定的存档数据库（%v）", err)
	}
	dir := opts.saveDir
	if dir == "" {
		if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
			dir = filepath.Join(cfg, "aether-game", "saves")
		}
	}
	if dir == "" {
		return progression.NewMemoryStore(), joinSaveWarnings(dsnWarning, "找不到存档目录，角色进度仅保存在内存中，退出游戏后将丢失")
	}
	dbPath := filepath.Join(dir, "aether.db")
	store, err := progression.OpenSQLiteStore(dbPath)
	if err != nil {
		return progression.NewMemoryStore(), joinSaveWarnings(dsnWarning, fmt.Sprintf("无法打开本地存档（%v），角色进度仅保存在内存中，退出游戏后将丢失", err))
	}
	if dsnWarning != "" {
		return store, dsnWarning + "，已改用默认存档 " + dbPath
	}
	return store, ""
}

func joinSaveWarnings(first, second string) string {
	if first == "" {
		return second
	}
	return first + "；" + second
}
