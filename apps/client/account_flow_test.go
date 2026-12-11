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
