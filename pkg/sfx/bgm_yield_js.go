//go:build js && wasm

package sfx

import (
	"runtime"
	"time"
)

// bgmYield runs between bars while a BGM track renders. js/wasm has a single thread shared with the browser event loop, so a background goroutine that synthesizes a whole ~90 s track in one go freezes rendering and input for hundreds of milliseconds. runtime.Gosched alone only switches to other runnable goroutines and never returns control to JavaScript (the runtime enters beforeIdle only when no goroutine is runnable, see runtime/lock_js.go), so the short sleep parks this goroutine on a timer and lets the browser run a frame before the next bar.
var bgmYield = func() {
	runtime.Gosched()
	time.Sleep(time.Millisecond)
}
