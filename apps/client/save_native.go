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
	dir := opts.saveDir
	if dir == "" {
		if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
			dir = filepath.Join(cfg, "aether-game", "saves")
		}
	}
	if dir == "" {
		return progression.NewMemoryStore()
	}
	store, err := progression.NewFileStore(dir)
	if err != nil {
		return progression.NewMemoryStore()
	}
	return store
}
