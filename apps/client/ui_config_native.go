//go:build !js

package main

import (
	"os"
	"path/filepath"
)

func uiConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "aether-game", "ui_config.json")
}

// loadUIConfigRaw reads the UI layout/keybind config from the user config directory on native targets.
func (a *clientApp) loadUIConfigRaw() ([]byte, bool) {
	path := uiConfigPath()
	if path == "" {
		return nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return raw, true
}

func (a *clientApp) storeUIConfigRaw(data []byte) {
	path := uiConfigPath()
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, data, 0o644)
}
