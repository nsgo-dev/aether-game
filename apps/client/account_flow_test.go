//go:build !js

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// startAccountServer runs an authenticated dedicated server (WebSocket game listener plus account API) sharing one store, like cmd/server does.
func startAccountServer(t *testing.T) (wsURL, authURL string, store *progression.MemoryStore) {
	t.Helper()
	return startAccountServerWith(t, nil)
}

// startAccountServerWith is startAccountServer with the account API handler wrapped by wrap (nil = unwrapped), so tests can observe account requests.
func startAccountServerWith(t *testing.T, wrap func(http.Handler) http.Handler) (wsURL, authURL string, store *progression.MemoryStore) {
	t.Helper()
	const secret = "client-flow-secret"
	store = progression.NewMemoryStore()
	ws, err := netplay.ListenWebSocket("127.0.0.1:0", 1, netplay.Auth{})
	if err != nil {
		t.Fatalf("ListenWebSocket: %v", err)
	}
	srv := server.New(ws, server.Config{
		RoomCapacity: 5,
		TickRate:     sim.DefaultTickRate,
		HostStep:     2 * time.Millisecond,
		StartInHub:   true,
		Store:        store,
		RequireAuth:  true,
		AuthVerify:   auth.JoinVerifier(secret, store, nil),
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	svc := &auth.Service{Secret: secret, Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost}
	handler := svc.Handler()
	if wrap != nil {
		handler = wrap(handler)
	}
	httpSrv := httptest.NewServer(handler)
	t.Cleanup(func() {
		httpSrv.Close()
		cancel()
		<-done
		_ = ws.Close()
	})
	return "ws://" + ws.Addr().String(), httpSrv.URL, store
}

func startRemoteClient(t *testing.T, wsURL, authURL string) (*clientApp, *nsgotest.App) {
	t.Helper()
	return startRemoteClientRoom(t, wsURL, authURL, "remote-room")
}

// startRemoteClientRoom starts the client against a remote server with room as the -room override ("" = no override).
func startRemoteClientRoom(t *testing.T, wsURL, authURL, room string) (*clientApp, *nsgotest.App) {
	t.Helper()
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			wsURL:           wsURL,
			authURL:         authURL,
			room:            room,
			name:            "旅行者",
			classIdx:        1,
			showLobby:       true,
			startAtLauncher: true,
			ephemeralSave:   true,
		})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())
	return state, app
}

func waitApp(t *testing.T, app *nsgotest.App, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		app.Advance(time.Second / 30)
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRemoteRegisterRosterRoomBrowserAndAuthenticatedJoin(t *testing.T) {
	wsURL, authURL, store := startAccountServer(t)
	state, app := startRemoteClient(t, wsURL, authURL)

	if state.loginAccount.Get() != "" || state.loginPass.Get() != "" {
		t.Fatal("the login form must not ship prefilled credentials")
	}
	app.Press("id:launcher-start-btn")
	app.Advance(time.Second / 30)
	if !app.Exists("id:login-server-input") {
		t.Fatal("the login screen must offer a server address field")
	}
	state.loginAccount.Set("pilot")
	state.loginPass.Set("pilot-password")
	app.Press("id:login-register-btn")
	waitApp(t, app, "registration and room browser", func() bool {
		rb := state.acct.realms.Get()
		return state.entryStage.Get() == entryServers && rb != nil && !rb.loading && !rb.local
	})
	if state.acct.session == "" || state.acct.account != "pilot" {
		t.Fatalf("expected an account session after registering, got account=%q", state.acct.account)
	}
	if saved, ok := state.acct.storage.GetItem(settingServerAddr); !ok || saved != wsURL {
		t.Fatalf("server address must be persisted in local settings, got %q ok=%v", saved, ok)
	}
	rb := state.acct.realms.Get()
	if rb.err != "" || rb.rttMS <= 0 {
		t.Fatalf("room browser must report a measured round trip: %+v", rb)
	}
	if e := state.selectedRealm(); e.tag != "remote-room" || !e.isNew {
		t.Fatalf("first entry must be the default room, still to be created: %+v", e)
	}
	if len(state.savedChars.Get().items) != 0 {
		t.Fatal("a new account starts with an empty server roster")
	}

	app.Press("id:server-enter-btn")
	app.Advance(time.Second / 30)
	if state.entryStage.Get() != entryChars || state.lobbyRoom.Get() != "remote-room" {
		t.Fatalf("enter must open character select for the chosen room, stage=%d room=%q", state.entryStage.Get(), state.lobbyRoom.Get())
	}

	state.lobbyName.Set("远航者")
	if err := state.createLobbyCharacter(true); err != nil {
		t.Fatalf("createLobbyCharacter: %v", err)
	}
	waitApp(t, app, "remote character creation", func() bool {
		return len(state.savedChars.Get().items) == 1 && !state.lobbyCreating.Get()
	})
	if owner, ok, _ := store.CharacterOwner("远航者"); !ok || owner != "pilot" {
		t.Fatalf("the character must be created on the server and bound to the account, owner=%q ok=%v", owner, ok)
	}
	if local, _ := state.localStore.List(); len(local) != 0 {
		t.Fatalf("remote characters must not be written to the local store: %+v", local)
	}

	state.beginWorldLoading(true)
	app.Advance(time.Second / 30)
	app.Press("id:loading-enter-now")
	waitApp(t, app, "authenticated join", func() bool {
		return state.session != nil && state.session.RoomID() != 0
	})
}

// joinRemoteWorld registers account/password, creates a character and enters the world through the entry flow, returning once the authenticated session has a room.
func joinRemoteWorld(t *testing.T, state *clientApp, app *nsgotest.App, account, password, character string) {
	t.Helper()
	app.Press("id:launcher-start-btn")
	app.Advance(time.Second / 30)
	state.loginAccount.Set(account)
	state.loginPass.Set(password)
	app.Press("id:login-register-btn")
	waitApp(t, app, "registration", func() bool {
		rb := state.acct.realms.Get()
		return state.entryStage.Get() == entryServers && rb != nil && !rb.loading && !rb.local
	})
	app.Press("id:server-enter-btn")
	app.Advance(time.Second / 30)
	state.lobbyName.Set(character)
	if err := state.createLobbyCharacter(true); err != nil {
		t.Fatalf("createLobbyCharacter: %v", err)
	}
	waitApp(t, app, "remote character creation", func() bool {
		return len(state.savedChars.Get().items) == 1 && !state.lobbyCreating.Get()
	})
	state.beginWorldLoading(true)
	app.Advance(time.Second / 30)
	app.Press("id:loading-enter-now")
	waitApp(t, app, "authenticated join", func() bool {
		return state.session != nil && state.session.RoomID() != 0 && !state.inLobby.Get()
	})
}

// The in-game security center changes the password through the account service: the form refuses short and mismatched passwords locally, a wrong current password is shown as such without dropping the session, and a successful change stores the new session (and join tokens) while the old session stops working.
func TestInGamePasswordChangeRotatesSessionAndRevokesOld(t *testing.T) {
	restoreGlobals(t)
	wsURL, authURL, _ := startAccountServer(t)
	state, app := startRemoteClient(t, wsURL, authURL)
	step := func() { app.Advance(time.Second / 30) }
	joinRemoteWorld(t, state, app, "pwpilot", "first-password", "密钥守卫")
	oldSession := state.acct.session
	if oldSession == "" {
		t.Fatal("expected an account session after login")
	}

	state.opsOpen.Set(true)
	step()
	app.Press("id:ops-tab-4")
	step()
	for _, id := range []string{"account-security", "account-pw-current", "account-pw-new", "account-pw-confirm", "account-pw-submit"} {
		if !app.Exists("id:" + id) {
			t.Fatalf("the account tab must show %s", id)
		}
	}
	pw := &state.acct.pw
	submit := func() {
		app.Press("id:account-pw-submit")
		step()
	}

	// Client-side rules: minimum length 8 and matching confirmation, in the player's language, without a request.
	pw.current.Set("first-password")
	pw.next.Set("short")
	pw.confirm.Set("short")
	step()
	if got := app.Find("id:account-pw-hint").Text; got != tr("authdetail.password-length") {
		t.Fatalf("live hint = %q, want the length rule", got)
	}
	submit()
	if pw.busy.Get() || pw.err.Get() != tr("authdetail.password-length") {
		t.Fatalf("a short password must be refused locally: busy=%v err=%q", pw.busy.Get(), pw.err.Get())
	}
	pw.next.Set("second-password")
	pw.confirm.Set("second-passw0rd")
	submit()
	if pw.busy.Get() || pw.err.Get() != tr("account.pw.mismatch") {
		t.Fatalf("mismatched passwords must be refused locally: busy=%v err=%q", pw.busy.Get(), pw.err.Get())
	}

	// A wrong current password comes back from the server as a form error; the player stays in the world with the old session.
	pw.current.Set("not-my-password")
	pw.confirm.Set("second-password")
	submit()
	waitApp(t, app, "wrong current password", func() bool { return !pw.busy.Get() && pw.err.Get() != "" })
	if pw.err.Get() != tr("account.pw.wrongcurrent") || !app.Exists("id:account-pw-error") {
		t.Fatalf("wrong current password error = %q", pw.err.Get())
	}
	if state.acct.session != oldSession || state.inLobby.Get() || state.entryStage.Get() == entryLogin {
		t.Fatal("a wrong current password must not end the session")
	}

	pw.current.Set("first-password")
	submit()
	waitApp(t, app, "password change", func() bool { return !pw.busy.Get() && pw.notice.Get() != "" })
	if pw.err.Get() != "" || state.acct.session == "" || state.acct.session == oldSession {
		t.Fatalf("a successful change must store a new session: err=%q", pw.err.Get())
	}
	if pw.current.Get() != "" || pw.next.Get() != "" || pw.confirm.Get() != "" {
		t.Fatal("the form must be cleared after a successful change")
	}
	if !app.Exists("id:account-pw-notice") {
		t.Fatal("the success notice must be visible")
	}
	if state.joinTokenFor("密钥守卫") == "" {
		t.Fatal("the change must hand out fresh join tokens")
	}

	api := auth.NewClient(authURL)
	ctx := context.Background()
	if _, err := api.Characters(ctx, oldSession); !sessionExpired(err) {
		t.Fatalf("the session from before the change must be revoked, got %v", err)
	}
	if chars, err := api.Characters(ctx, state.acct.session); err != nil || len(chars) != 1 {
		t.Fatalf("the new session must work: %d characters, %v", len(chars), err)
	}
	if _, err := api.Login(ctx, "pwpilot", "first-password"); err == nil {
		t.Fatal("the old password must stop working")
	}
	if _, err := api.Login(ctx, "pwpilot", "second-password"); err != nil {
		t.Fatalf("the new password must log in: %v", err)
	}
}

// On the embedded local realm there is no account, so the security tab says so instead of showing a form that cannot work.
func TestPasswordChangeExplainsLocalRealm(t *testing.T) {
	restoreGlobals(t)
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "pw-local-room", name: "LocalHero", classIdx: 0, ephemeralSave: true})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())
	waitApp(t, app, "local join", func() bool { return state.hasSnap })
	state.opsOpen.Set(true)
	app.Advance(time.Second / 30)
	app.Press("id:ops-tab-4")
	app.Advance(time.Second / 30)
	if !app.Exists("id:account-pw-unavailable") || app.Exists("id:account-pw-current") {
		t.Fatal("the local realm must explain that there is no password instead of showing the form")
	}
	state.submitPasswordChange()
	if state.acct.pw.err.Get() != tr("account.pw.noaccount") {
		t.Fatalf("submitting without an account = %q", state.acct.pw.err.Get())
	}
}

func TestPasswordChangeErrorRules(t *testing.T) {
	restoreGlobals(t)
	for _, tc := range []struct {
		name, current, next, confirm, want string
	}{
		{"missing current", "", "long-enough-1", "long-enough-1", "account.pw.needcurrent"},
		{"too short", "old-password", "short", "short", "authdetail.password-length"},
		{"mismatch", "old-password", "long-enough-1", "long-enough-2", "account.pw.mismatch"},
		{"unchanged", "old-password", "old-password", "old-password", "reason.auth.same_password"},
		{"valid", "old-password", "long-enough-1", "long-enough-1", ""},
	} {
		want := ""
		if tc.want != "" {
			want = tr(tc.want)
		}
		if got := passwordChangeError(tc.current, tc.next, tc.confirm); got != want {
			t.Errorf("%s: got %q, want %q", tc.name, got, want)
		}
	}
	withLocale(t, localeEn)
	if got := passwordChangeError("old-password", "long-enough-1", "long-enough-2"); got != "The new passwords do not match" {
		t.Errorf("English mismatch message = %q", got)
	}
}

func TestRemoteLoginErrorsAreShown(t *testing.T) {
	wsURL, authURL, _ := startAccountServer(t)
	state, app := startRemoteClient(t, wsURL, authURL)
	app.Press("id:launcher-start-btn")
	app.Advance(time.Second / 30)
	state.loginAccount.Set("ghost")
	state.loginPass.Set("not-registered")
	app.Press("id:login-submit-btn")
	waitApp(t, app, "login error", func() bool { return state.acct.loginError.Get() != "" })
	if state.entryStage.Get() != entryLogin {
		t.Fatalf("a failed login must stay on the login screen, stage=%d", state.entryStage.Get())
	}
	if !app.Exists("id:login-error") {
		t.Fatal("the login error must be visible")
	}

	state.lobbyWS.Set("ftp://nowhere")
	app.Press("id:login-submit-btn")
	app.Advance(time.Second / 30)
	if state.acct.loginError.Get() == "" || state.entryStage.Get() != entryLogin {
		t.Fatal("an invalid server address must be reported without leaving the login screen")
	}
}
