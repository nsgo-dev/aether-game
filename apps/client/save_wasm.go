//go:build js

package main

import "github.com/nsgo-dev/aether-game/pkg/progression"

func localProgressionStore(appOptions) progression.Store {
	return progression.NewMemoryStore()
}
