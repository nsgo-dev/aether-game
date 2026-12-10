//go:build !js

package main

import (
	"os"
	"path/filepath"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func localProgressionStore(opts appOptions) progression.Store {
	if opts.ephemeralSave {
		return progression.NewMemoryStore()
	}
	if opts.dbDSN != "" {
		store, err := progression.OpenStore(opts.dbDSN)
		if err == nil {
			return store
		}
	}
	dir := opts.saveDir
	if dir == "" {
		if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
			dir = filepath.Join(cfg, "aether-game", "saves")
		}
	}
	if dir == "" {
		return progression.NewMemoryStore()
	}
	dbPath := filepath.Join(dir, "aether.db")
	store, err := progression.OpenSQLiteStore(dbPath)
	if err != nil {
		return progression.NewMemoryStore()
	}
	return store
}
