package server_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
)

// TestWelcomeCarriesInjectedServerTime joins a server whose clock (Config.Now) runs a day ahead of the wall clock: the Welcome announces that clock, so a client shows reset and expiry timers on server time.
func TestWelcomeCarriesInjectedServerTime(t *testing.T) {
	shifted := time.Now().Add(24 * time.Hour)
	_, lb := startTestServer(t, server.Config{Now: func() time.Time { return shifted }})
	w, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "clock", "守时者")
	if rej != nil {
		t.Fatalf("join rejected: %+v", rej)
	}
	ms, ok := protocol.WelcomeServerTime(w)
	if !ok {
		t.Fatal("the Welcome must carry the server time")
	}
	if got := time.UnixMilli(ms); !got.Equal(shifted.Truncate(time.Millisecond)) {
		t.Fatalf("server time = %v, want the injected clock %v", got, shifted)
	}
}
