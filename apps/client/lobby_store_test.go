package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// faultyLobbyStore wraps a MemoryStore and injects Load / List / Delete failures while recording Save calls.
type faultyLobbyStore struct {
	*progression.MemoryStore
	loadErr   error
	listErr   error
	deleteErr error
	saves     int
}

func (s *faultyLobbyStore) Load(name string) (progression.ProfileSnapshot, bool, error) {
	if s.loadErr != nil {
		return progression.ProfileSnapshot{}, false, s.loadErr
	}
	return s.MemoryStore.Load(name)
}

func (s *faultyLobbyStore) Save(snap progression.ProfileSnapshot) error {
	s.saves++
	return s.MemoryStore.Save(snap)
}

func (s *faultyLobbyStore) List() ([]progression.ProfileSnapshot, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.MemoryStore.List()
}

func (s *faultyLobbyStore) Delete(name string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	return s.MemoryStore.Delete(name)
}

func startLobbyWithStore(t *testing.T) *clientApp {
	t.Helper()
	var state *clientApp
	_ = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{
			room:          "lobby-store-fault",
			showLobby:     true,
			ephemeralSave: true,
		})
		return node
	}, nsgotest.Size(900, 600), nsgotest.NoGPU())
	return state
}

func TestCreateLobbyCharacterBlocksOnLoadError(t *testing.T) {
	state := startLobbyWithStore(t)
	store := &faultyLobbyStore{MemoryStore: progression.NewMemoryStore(), loadErr: errors.New("database is locked")}
	state.localStore = store
	state.lobbyName.Set("Veteran")
	state.lobbyCreating.Set(true)

	err := state.createLobbyCharacter(false)
	if err == nil {
		t.Fatal("createLobbyCharacter succeeded although Load failed; it would overwrite an existing character")
	}
	if store.saves != 0 {
		t.Fatalf("Save called %d times after a Load error, want 0", store.saves)
	}
	if msg := state.lobbyError.Get(); !strings.Contains(msg, "database is locked") {
		t.Fatalf("lobbyError = %q, want the Load error surfaced", msg)
	}
}

func TestCreateLobbyCharacterSavesWhenLoadSucceeds(t *testing.T) {
	state := startLobbyWithStore(t)
	store := &faultyLobbyStore{MemoryStore: progression.NewMemoryStore()}
	state.localStore = store
	state.lobbyName.Set("Newcomer")
	state.lobbyCreating.Set(true)

	if err := state.createLobbyCharacter(false); err != nil {
		t.Fatalf("createLobbyCharacter: %v", err)
	}
	if store.saves != 1 {
		t.Fatalf("Save called %d times, want 1", store.saves)
	}
	if err := state.createLobbyCharacter(false); err == nil {
		t.Fatal("second create with the same name succeeded, want already-exists error")
	}
	if store.saves != 1 {
		t.Fatalf("Save called %d times after duplicate create, want 1", store.saves)
	}
}

func TestDeleteAndRefreshSurfaceStoreErrors(t *testing.T) {
	state := startLobbyWithStore(t)
	store := &faultyLobbyStore{MemoryStore: progression.NewMemoryStore()}
	state.localStore = store
	state.lobbyName.Set("Keeper")
	state.lobbyCreating.Set(true)
	if err := state.createLobbyCharacter(false); err != nil {
		t.Fatalf("createLobbyCharacter: %v", err)
	}

	store.deleteErr = errors.New("read-only file system")
	state.lobbyName.Set("Keeper")
	state.deleteCurrentSavedCharacter()
	if msg := state.lobbyError.Get(); !strings.Contains(msg, "read-only file system") {
		t.Fatalf("lobbyError after failed delete = %q, want the Delete error", msg)
	}
	if _, ok, _ := store.MemoryStore.Load("Keeper"); !ok {
		t.Fatal("character missing after failed delete")
	}

	store.deleteErr = nil
	store.listErr = errors.New("disk I/O error")
	before := state.savedChars.Get().items
	if err := state.refreshSavedCharacters(); err == nil {
		t.Fatal("refreshSavedCharacters returned nil on List error")
	}
	if msg := state.lobbyError.Get(); !strings.Contains(msg, "disk I/O error") {
		t.Fatalf("lobbyError after failed list = %q, want the List error", msg)
	}
	if got := state.savedChars.Get().items; len(got) != len(before) {
		t.Fatalf("roster replaced on List error: got %d entries, want %d", len(got), len(before))
	}
}
