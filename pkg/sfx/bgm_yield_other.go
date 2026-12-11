//go:build !(js && wasm)

package sfx

// bgmYield is nil on native targets: the background render goroutine runs on its own OS thread, so tracks render in one shot.
var bgmYield func()
