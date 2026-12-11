//go:build !js

package main

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// registerRemote registers an account on the remote server and waits for the server-select screen with a loaded room list.
func registerRemote(t *testing.T, state *clientApp, app *nsgotest.App, account string) {
	t.Helper()
	app.Press("id:launcher-start-btn")
	app.Advance(time.Second / 30)
	state.loginAccount.Set(account)
	state.loginPass.Set(account + "-password")
	app.Press("id:login-register-btn")
	waitApp(t, app, "registration and room browser", func() bool {
		rb := state.acct.realms.Get()
		return state.entryStage.Get() == entryServers && rb != nil && !rb.loading && !rb.local
	})
}

// createRemoteChar opens character select for the selected realm and creates name on the account service.
func createRemoteChar(t *testing.T, state *clientApp, app *nsgotest.App, name string) {
	t.Helper()
	app.Press("id:server-enter-btn")
	app.Advance(time.Second / 30)
	state.lobbyName.Set(name)
	if err := state.createLobbyCharacter(true); err != nil {
		t.Fatalf("createLobbyCharacter: %v", err)
	}
	waitApp(t, app, "remote character creation", func() bool {
		return len(state.savedChars.Get().items) == 1 && !state.lobbyCreating.Get()
	})
}

// Without a -room override the default remote realm entry is the open world: an empty join tag, which the server seats in a hub shard rather than a 5-player standalone room.
func TestDefaultRemoteRealmEntryIsTheOpenWorld(t *testing.T) {
	wsURL, authURL, _ := startAccountServer(t)
	state, app := startRemoteClientRoom(t, wsURL, authURL, "")
	registerRemote(t, state, app, "wanderer")

	e := state.selectedRealm()
	if e.tag != "" || e.name != openWorldName || !e.open {
		t.Fatalf("default realm entry = %+v, want the open world with an empty join tag", e)
	}
	if blocked, why := state.realmEnterBlocked(); blocked {
		t.Fatalf("the open world must be enterable before any shard exists: %s", why)
	}
	createRemoteChar(t, state, app, "漫游者")
	if room := state.lobbyRoom.Get(); room != "" {
		t.Fatalf("entering the open world must join with an empty room tag, got %q", room)
	}

	state.beginWorldLoading(true)
	app.Advance(time.Second / 30)
	app.Press("id:loading-enter-now")
	waitApp(t, app, "open-world join", func() bool {
		return state.session != nil && state.session.RoomID() != 0
	})
	roomID := state.session.RoomID()

	tr, err := netplay.DialWebSocket(wsURL, nil)
	if err != nil {
		t.Fatalf("DialWebSocket: %v", err)
	}
	rooms, _, err := client.ProbeRoomList(tr, 0, 3*time.Second)
	_ = tr.Close()
	if err != nil {
		t.Fatalf("ProbeRoomList: %v", err)
	}
	var kind uint8 = protocol.RoomKindCount
	for _, r := range rooms {
		if r.RoomID == roomID {
			kind = r.Kind
		}
	}
	if kind != protocol.RoomKindHub {
		t.Fatalf("the default entry seated the player in room %d of kind %d, want a hub shard (rooms %+v)", roomID, kind, rooms)
	}
}

// The open world row sums every hub shard, tagged rooms stay optional lobbies, private instances are hidden, and a -room override is listed first.
func TestRealmEntriesAggregateHubShards(t *testing.T) {
	wsURL, authURL, _ := startAccountServer(t)
	state, app := startRemoteClientRoom(t, wsURL, authURL, "")
	registerRemote(t, state, app, "counter")
	state.acct.realms.Set(&realmBrowser{rttMS: 5, rooms: []protocol.RoomSummary{
		{RoomID: 1, Members: 50, Capacity: 50, Kind: protocol.RoomKindHub},
		{RoomID: 2, Members: 7, Capacity: 50, Kind: protocol.RoomKindHub},
		{RoomID: 3, Tag: "guild-hall", Members: 2, Capacity: 5},
		{RoomID: 4, Tag: "room-4", Members: 3, Capacity: 40, Kind: protocol.RoomKindInstance},
	}})
	entries := state.realmEntries()
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want the open world and one lobby", entries)
	}
	world := entries[0]
	if world.tag != "" || world.members != 57 || world.capacity != 100 || world.isNew || world.full() {
		t.Fatalf("open world entry = %+v, want 57/100 over both shards and never full", world)
	}
	if entries[1].tag != "guild-hall" || entries[1].members != 2 {
		t.Fatalf("lobby entry = %+v", entries[1])
	}

	state.opts.room = "guild-hall"
	entries = state.realmEntries()
	if len(entries) != 2 || entries[0].tag != "guild-hall" || entries[0].isNew || entries[1].tag != "" {
		t.Fatalf("with a -room override the override comes first, then the open world: %+v", entries)
	}
}

// remoteReconnectFixture logs in, creates a character and leaves the client in the in-game reconnect state with an expired join token, as after a long session whose connection dropped.
func remoteReconnectFixture(t *testing.T, charRequests *atomic.Int64) (*clientApp, *nsgotest.App, string) {
	t.Helper()
	wsURL, authURL, _ := startAccountServerWith(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/characters") {
				charRequests.Add(1)
			}
			h.ServeHTTP(w, r)
		})
	})
	state, app := startRemoteClientRoom(t, wsURL, authURL, "")
	registerRemote(t, state, app, "voyager")
	const name = "归来者"
	createRemoteChar(t, state, app, name)

	canon := progression.CanonicalName(name)
	if state.acct.tokens[canon] == "" || state.acct.tokenExp[canon] == 0 {
		t.Fatalf("the account service must issue a join token with an expiry, got %q exp=%d", state.acct.tokens[canon], state.acct.tokenExp[canon])
	}
	state.acct.tokens[canon] = "stale"
	state.acct.tokenExp[canon] = time.Now().Add(-time.Hour).Unix()
	state.acct.fetchedAt = time.Time{}
	state.reconnect.url = wsURL
	state.reconnect.opts = client.Options{Name: name, Class: 1, AuthToken: "stale"}
	state.inLobby.Set(false)
	state.beginReconnect(time.Now())
	state.reconnect.nextAt = time.Time{}
	return state, app, canon
}

// A redial after the join token expired fetches a fresh token from the account service and rejoins with it.
func TestReconnectRequestsFreshJoinToken(t *testing.T) {
	var charRequests atomic.Int64
	state, app, canon := remoteReconnectFixture(t, &charRequests)
	before := charRequests.Load()
	waitApp(t, app, "rejoin with a refreshed token", func() bool {
		return state.session != nil && state.session.RoomID() != 0
	})
	if charRequests.Load() <= before {
		t.Fatal("the reconnect must request fresh join tokens from the account service")
	}
	if tok := state.acct.tokens[canon]; tok == "" || tok == "stale" || state.reconnect.opts.AuthToken != tok {
		t.Fatalf("redial used token %q, want the refreshed token %q", state.reconnect.opts.AuthToken, tok)
	}
}

// When the account session itself has expired the reconnect cannot get a token, so the player is sent to the login screen with an explanation instead of retrying.
func TestReconnectWithExpiredSessionRoutesToLogin(t *testing.T) {
	var charRequests atomic.Int64
	state, app, _ := remoteReconnectFixture(t, &charRequests)
	state.acct.session = "s1.expired.0.00"
	waitApp(t, app, "login screen", func() bool { return state.entryStage.Get() == entryLogin })
	if state.acct.session != "" {
		t.Fatal("an expired account session must be dropped")
	}
	if msg := state.acct.loginError.Get(); !strings.Contains(msg, "登录已失效") {
		t.Fatalf("login error = %q, want an explanation that the login expired", msg)
	}
	if state.session != nil || state.reconnect.active || !state.inLobby.Get() {
		t.Fatalf("the reconnect must stop: session=%v active=%v inLobby=%v", state.session != nil, state.reconnect.active, state.inLobby.Get())
	}
}
