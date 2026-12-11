package main

// uiConfigKVKey is the storage key of the UI layout/keybind config on targets without a filesystem (the web build).
const uiConfigKVKey = "aether.ui.v1"

type uiConfigKV interface {
	GetItem(key string) (string, bool)
	SetItem(key, value string) error
}

func loadUIConfigKV(kv uiConfigKV) ([]byte, bool) {
	raw, ok := kv.GetItem(uiConfigKVKey)
	if !ok || raw == "" {
		return nil, false
	}
	return []byte(raw), true
}

func storeUIConfigKV(kv uiConfigKV, data []byte) {
	_ = kv.SetItem(uiConfigKVKey, string(data))
}
