//go:build js

package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/nsgo/core"
)

// localProgressionStore keeps browser saves in the app's core.Storage, which NSGo backs with the page's localStorage. When the browser refuses storage (private mode, an opaque-origin frame, a corrupt entry) it falls back to memory and returns a warning the lobby keeps on screen.
func localProgressionStore(cx *core.Scope, opts appOptions) (progression.Store, string) {
	if opts.ephemeralSave {
		return progression.NewMemoryStore(), ""
	}
	storage := cx.Storage()
	if err := storage.Err(); err != nil {
		return progression.NewMemoryStore(), fmt.Sprintf("浏览器存储不可用（%v），角色进度仅保存在内存中，关闭页面后将丢失", err)
	}
	// Untracked so loading the saves does not subscribe the app's root to every later storage write.
	var store *kvProfileStore
	var err error
	cx.Untrack(func() { store, err = newKVProfileStore(storage, cx.Post) })
	if err != nil {
		return store, err.Error()
	}
	return store, ""
}
