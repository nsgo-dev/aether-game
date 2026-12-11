package main

import (
	"encoding/json"
	"testing"
)

// The web build has no config directory; UI settings and keybinds must round-trip through the key-value storage instead of being silently dropped.
func TestUIConfigRoundTripsThroughKVStorage(t *testing.T) {
	kv := &fakeKV{items: map[string]string{}}
	if _, ok := loadUIConfigKV(kv); ok {
		t.Fatal("empty storage reported a saved UI config")
	}
	want := persistedUIConfig{
		Addons:          map[string]bool{"dps_meter": false},
		Keybinds:        map[string]string{"bag": "i"},
		MinimapZoom:     1.3,
		ActionBarLocked: true,
	}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	storeUIConfigKV(kv, data)
	raw, ok := loadUIConfigKV(kv)
	if !ok {
		t.Fatalf("saved UI config not found under %q", uiConfigKVKey)
	}
	var got persistedUIConfig
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Keybinds["bag"] != "i" || got.Addons["dps_meter"] || got.MinimapZoom != 1.3 || !got.ActionBarLocked {
		t.Fatalf("UI config did not round-trip: %+v", got)
	}
}
