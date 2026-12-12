package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestChatInputShowsFloodMuteCountdown floods the in-process server's chat: the server mutes the player and sends the mute in the profile update (ExtTagChatState), and the chat box shows the countdown above the input.
func TestChatInputShowsFloodMuteCountdown(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			name:          "Chatterbox",
			room:          "chat-hint-room",
			classIdx:      0,
			startInHub:    true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())
	waitFor := func(cond func() bool, msg string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			app.Advance(time.Second / 30)
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", msg)
	}
	waitFor(func() bool {
		return state.hasSnap && state.profileSig.Get() != nil && state.profileSig.Get().Level >= 1
	}, "the first profile")
	if app.Exists("id:chat-input-hint") {
		t.Fatal("no hint before any mute or whisper")
	}
	// Say lines count against the flood limit (5 per 5 s); the sixth mutes.
	for i := range 8 {
		if err := state.session.SendChat("hello " + strings.Repeat("!", i)); err != nil {
			t.Fatal(err)
		}
		app.Advance(time.Second / 30)
	}
	waitFor(func() bool {
		return app.Exists("id:chat-input-hint") && strings.Contains(app.Find("id:chat-input-hint").Text, "禁言")
	}, "the flood-mute countdown above the chat input")
	if st, ok := state.extChatState(); !ok || st.MutedSec == 0 {
		t.Fatalf("the profile must carry the mute (ExtTagChatState): %+v %v", st, ok)
	}
	if state.chatMuteUntil.IsZero() {
		t.Fatal("the mute deadline must be recorded when the update arrives")
	}
	// The countdown runs out on the client clock even without another update.
	state.chatMuteUntil = time.Unix(state.serverSec.Get(), 0)
	state.serverSec.Set(state.serverSec.Get() + 1)
	app.Advance(time.Second / 30)
	if app.Exists("id:chat-input-hint") && strings.Contains(app.Find("id:chat-input-hint").Text, "禁言") {
		t.Fatalf("an expired mute must leave the hint: %q", app.Find("id:chat-input-hint").Text)
	}
}
