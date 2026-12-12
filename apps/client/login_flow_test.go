//go:build !js

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
)

// motdMux serves GET /auth/motd from hub next to the account API, the way cmd/server's account listener does, and counts the requests per locale.
func motdMux(hub *sim.LiveOpsHub, hits map[string]*atomic.Int32) func(http.Handler) http.Handler {
	return func(account http.Handler) http.Handler {
		mux := http.NewServeMux()
		mux.Handle("/", account)
		mux.HandleFunc("/auth/motd", func(w http.ResponseWriter, r *http.Request) {
			locale := protocol.NormalizeLocale(r.URL.Query().Get("locale"))
			if c := hits[locale]; c != nil {
				c.Add(1)
			}
			m := hub.MOTD()
			text, notes := m.Localized(locale)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(auth.MOTDResponse{Locale: locale, Text: text, Notes: notes, Version: m.Version, UpdatedAt: m.UpdatedAt, ProtocolVersion: protocol.ProtocolVersion})
		})
		return mux
	}
}

// The login screen shows the server's message of the day and version notes in the current language, fetched again on every visit, so an operator's live edit (POST /admin/motd sets the hub's MOTD) appears the next time a player opens it.
func TestLoginScreenShowsServerMOTDAndFollowsUpdates(t *testing.T) {
	restoreGlobals(t)
	hub := sim.NewLiveOpsHub()
	if _, err := hub.SetMOTD(sim.MOTD{
		Text:    map[string]string{protocol.LocaleZH: "今晚 22:00 维护一小时", protocol.LocaleEN: "Maintenance tonight at 22:00 for one hour"},
		Notes:   map[string]string{protocol.LocaleZH: "新增寒霜圣殿困难难度", protocol.LocaleEN: "Frostspire Sanctum gains a Heroic mode"},
		Version: "0.2.1",
	}, "test"); err != nil {
		t.Fatalf("SetMOTD: %v", err)
	}
	hits := map[string]*atomic.Int32{protocol.LocaleZH: {}, protocol.LocaleEN: {}}
	wsURL, authURL, _ := startAccountServerWith(t, motdMux(hub, hits))
	state, app := startRemoteClient(t, wsURL, authURL)
	step := func() { app.Advance(time.Second / 30) }
	newsText := func() string {
		if v := app.Find("id:login-news-text"); v != nil {
			return v.Text
		}
		return ""
	}

	app.Press("id:launcher-start-btn")
	waitApp(t, app, "the Chinese message of the day", func() bool { return newsText() == "今晚 22:00 维护一小时" })
	if got := app.Find("id:login-news-notes").Text; got != "版本说明 0.2.1：新增寒霜圣殿困难难度" {
		t.Fatalf("Chinese release notes = %q", got)
	}
	if hits[protocol.LocaleZH].Load() != 1 {
		t.Fatalf("opening the login screen must fetch the zh-CN message once, got %d", hits[protocol.LocaleZH].Load())
	}

	// An operator edits the message live; the open screen keeps what it fetched, and the next visit shows the new text.
	if _, err := hub.SetMOTD(sim.MOTD{
		Text:  map[string]string{protocol.LocaleZH: "维护已延后到 23:00", protocol.LocaleEN: "Maintenance moved to 23:00"},
		Notes: map[string]string{},
	}, "gm"); err != nil {
		t.Fatalf("SetMOTD: %v", err)
	}
	app.Press("id:login-back-launcher")
	step()
	app.Press("id:launcher-start-btn")
	waitApp(t, app, "the updated message", func() bool { return newsText() == "维护已延后到 23:00" })
	if app.Exists("id:login-news-notes") {
		t.Fatal("cleared version notes must not leave a stale notes line")
	}

	// Switching to English refetches in English.
	if !state.setLocale(localeEn) {
		t.Fatal("English locale must be registered")
	}
	waitApp(t, app, "the English message", func() bool { return newsText() == "Maintenance moved to 23:00" })
	if hits[protocol.LocaleEN].Load() == 0 {
		t.Fatal("the English message must be requested with locale=en")
	}

	// The megaphone button refreshes in place.
	if _, err := hub.SetMOTD(sim.MOTD{Text: map[string]string{protocol.LocaleEN: "Servers are back up"}}, "gm"); err != nil {
		t.Fatalf("SetMOTD: %v", err)
	}
	app.Press("id:login-notice-btn")
	waitApp(t, app, "the refreshed message", func() bool { return newsText() == "Servers are back up" })
}

// The embedded local realm shows the message its own server sends on join (sim.DefaultMOTD), in the current language.
func TestLoginScreenShowsLocalRealmMOTD(t *testing.T) {
	restoreGlobals(t)
	state, app := startRemoteClient(t, "", "")
	app.Press("id:launcher-start-btn")
	app.Advance(time.Second / 30)
	want, _ := sim.DefaultMOTD().Localized(protocol.LocaleZH)
	if v := app.Find("id:login-news-text"); v == nil || v.Text != want {
		t.Fatalf("local realm news = %v, want %q", v, want)
	}
	state.setLocale(localeEn)
	app.Advance(time.Second / 30)
	want, _ = sim.DefaultMOTD().Localized(protocol.LocaleEN)
	if v := app.Find("id:login-news-text"); v == nil || v.Text != want {
		t.Fatalf("local realm English news = %v, want %q", v, want)
	}
}

// The whole entry flow against a real account server, driven through the UI: inline validation of a bad login, registration, creating two characters with appearance options, the roster showing class, level and zone, and deleting one with a confirming second press.
func TestLoginRegisterCreateSelectAndDeleteFlow(t *testing.T) {
	restoreGlobals(t)
	wsURL, authURL, store := startAccountServer(t)
	state, app := startRemoteClient(t, wsURL, authURL)
	step := func() { app.Advance(time.Second / 30) }

	app.Press("id:launcher-start-btn")
	step()

	// Inline validation: the rules of the account service show under the fields as the player types, and a bad form never reaches the server.
	state.loginAccount.Set("ab")
	state.loginPass.Set("short")
	step()
	if got := app.Find("id:login-account-hint").Text; got != tr("authdetail.account-length") {
		t.Fatalf("account hint = %q", got)
	}
	if got := app.Find("id:login-pass-hint").Text; got != tr("authdetail.password-length") {
		t.Fatalf("password hint = %q", got)
	}
	app.Press("id:login-register-btn")
	step()
	if state.acct.busy.Get() || state.acct.session != "" || state.acct.loginError.Get() == "" {
		t.Fatalf("an invalid form must be refused locally: busy=%v session=%q err=%q", state.acct.busy.Get(), state.acct.session, state.acct.loginError.Get())
	}

	// A server-side error (wrong password for an unknown account) is shown in the player's language.
	state.loginAccount.Set("flowpilot")
	state.loginPass.Set("flow-password")
	step()
	if app.Exists("id:login-account-hint") || app.Exists("id:login-pass-hint") {
		t.Fatal("valid fields must clear the inline hints")
	}
	app.Press("id:login-submit-btn")
	waitApp(t, app, "the server's login error", func() bool { return !state.acct.busy.Get() && state.acct.loginError.Get() != "" })
	if got := state.acct.loginError.Get(); got != tr("reason.auth.invalid_credentials") {
		t.Fatalf("server error = %q", got)
	}

	app.Press("id:login-register-btn")
	waitApp(t, app, "registration and room browser", func() bool {
		rb := state.acct.realms.Get()
		return state.entryStage.Get() == entryServers && state.acct.session != "" && rb != nil && !rb.loading && !rb.local
	})
	app.Press("id:server-enter-btn")
	step()
	if state.entryStage.Get() != entryChars || !state.lobbyCreating.Get() {
		t.Fatalf("a new account must land on character creation, stage=%d creating=%v", state.entryStage.Get(), state.lobbyCreating.Get())
	}

	// Creation: class with its role description, four appearance options and the live preview's appearance signal.
	app.Press("id:lobby-class-1")
	step()
	if state.lobbyClass.Get() != 1 || !strings.Contains(app.Find("id:lobby-class-name").Text, zhClass(state.bundle.ClassByIndex(1))) {
		t.Fatal("picking a class tile must select it and show its name")
	}
	before := state.lobbyAppearance.Get()
	app.Press("id:create-hair-3")
	step()
	app.Press("id:create-eye-2")
	step()
	app.Press("id:lobby-gender-1")
	step()
	if state.lobbyAppearance.Get() == before || state.lobbyGender.Get() != 1 {
		t.Fatal("hair, eye and gender picks must change the previewed appearance")
	}
	state.lobbyName.Set("晨星客")
	app.Press("id:lobby-save-char")
	waitApp(t, app, "the first character", func() bool {
		return state.lobbyError.Get() != "" || (len(state.savedChars.Get().items) == 1 && !state.lobbyCreating.Get())
	})
	if e := state.lobbyError.Get(); e != "" {
		t.Fatalf("saving the first character: %s", e)
	}

	app.Press("id:lobby-new-char")
	step()
	app.Press("id:lobby-class-0")
	step()
	state.lobbyName.Set("暮影客")
	app.Press("id:lobby-save-char")
	waitApp(t, app, "the second character", func() bool { return len(state.savedChars.Get().items) == 2 && !state.lobbyCreating.Get() })

	// The roster lists class, level and zone from the saved profiles.
	for i, it := range state.savedChars.Get().items {
		cls := app.Find("id:lobby-saved-" + string(rune('0'+i)) + "-class").Text
		if !strings.Contains(cls, zhClass(state.bundle.ClassByIndex(it.Class))) || !strings.Contains(cls, zhRole(state.bundle.ClassByIndex(it.Class).Role)) {
			t.Fatalf("row %d class line %q", i, cls)
		}
		if zone := app.Find("id:lobby-saved-" + string(rune('0'+i)) + "-zone").Text; zone != rosterZoneText(it.LastZone) || zone == "" {
			t.Fatalf("row %d zone %q", i, zone)
		}
	}
	app.Press("id:lobby-saved-0")
	step()
	if got := app.Find("id:lobby-hero-level").Text; got != "Lv.1" {
		t.Fatalf("hero level = %q", got)
	}

	// Delete needs a confirming second press.
	victim := strings.TrimSpace(state.lobbyName.Get())
	app.Press("id:lobby-delete-char")
	step()
	if len(state.savedChars.Get().items) != 2 || !strings.Contains(app.Find("id:lobby-delete-char-label").Text, victim) {
		t.Fatal("the first delete press must only arm the confirmation")
	}
	app.Press("id:lobby-delete-char")
	waitApp(t, app, "the deletion", func() bool { return len(state.savedChars.Get().items) == 1 })
	// The roster is refetched from the server after a delete (a soft delete keeps the name reserved for restoring), so it is the server's view.
	for _, it := range state.savedChars.Get().items {
		if it.Name == victim {
			t.Fatalf("%s must be gone from the server roster", victim)
		}
	}
	if owner, _, _ := store.CharacterOwner(victim); owner == "flowpilot" {
		t.Fatalf("%s must be released from the live account on the server, owner=%q", victim, owner)
	}
}
