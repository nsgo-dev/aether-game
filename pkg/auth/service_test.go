package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// TestServiceDeleteRunsOnCharacterDeletedHook fires OnCharacterDeleted once the save is gone, and never for a refused deletion.
func TestServiceDeleteRunsOnCharacterDeletedHook(t *testing.T) {
	store := progression.NewMemoryStore()
	var mu sync.Mutex
	var deleted []string
	online := true
	svc := &auth.Service{
		Secret: "svc-secret", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost,
		IsOnline: func(string) bool { mu.Lock(); defer mu.Unlock(); return online },
		OnCharacterDeleted: func(name string) {
			mu.Lock()
			defer mu.Unlock()
			if _, ok, _ := store.Load(name); ok {
				t.Errorf("hook ran before the save of %q was deleted", name)
			}
			deleted = append(deleted, name)
		},
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	api := auth.NewClient(srv.URL)
	ctx := context.Background()
	login, err := api.Register(ctx, "hooked", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Leader"}); err != nil {
		t.Fatal(err)
	}
	if err := api.DeleteCharacter(ctx, login.Session, "Leader"); err == nil {
		t.Fatal("deleting an online character must be refused")
	} else if apiErr, ok := err.(*auth.APIError); ok && apiErr.Status != http.StatusConflict {
		t.Fatalf("unexpected refusal: %v", err)
	}
	mu.Lock()
	if len(deleted) != 0 {
		t.Fatalf("a refused deletion must not fire the hook: %v", deleted)
	}
	online = false
	mu.Unlock()
	if err := api.DeleteCharacter(ctx, login.Session, "Leader"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(deleted) != 1 || deleted[0] != "Leader" {
		t.Fatalf("hook calls = %v, want [Leader]", deleted)
	}
}

// TestDeleteAndRestoreHoldTheMailPause checks that deleting and restoring a character each hold PauseMail while the save moves, so the game server's background mail cannot write the old save back or drop a letter in between.
func TestDeleteAndRestoreHoldTheMailPause(t *testing.T) {
	store := progression.NewMemoryStore()
	var mu sync.Mutex
	var events []string
	svc := &auth.Service{
		Secret: "svc-secret", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost,
		PauseMail: func(name string) func() {
			mu.Lock()
			defer mu.Unlock()
			_, saved, _ := store.Load(name)
			_, trashed, _ := store.TrashedCharacter(name)
			events = append(events, fmt.Sprintf("pause %s saved=%v trashed=%v", name, saved, trashed))
			return func() {
				mu.Lock()
				defer mu.Unlock()
				_, saved, _ := store.Load(name)
				_, trashed, _ := store.TrashedCharacter(name)
				events = append(events, fmt.Sprintf("resume %s saved=%v trashed=%v", name, saved, trashed))
			}
		},
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	api := auth.NewClient(srv.URL)
	ctx := context.Background()
	login, err := api.Register(ctx, "paused", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: "Courier"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(progression.ProfileSnapshot{Name: "Courier", Level: 3}); err != nil {
		t.Fatal(err)
	}
	if err := api.DeleteCharacter(ctx, login.Session, "Courier"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := api.RestoreCharacter(ctx, login.Session, "Courier"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{
		"pause Courier saved=true trashed=false",
		"resume Courier saved=false trashed=true",
		"pause Courier saved=false trashed=true",
		"resume Courier saved=true trashed=false",
	}
	if !slices.Equal(events, want) {
		t.Fatalf("mail pause events = %q, want %q", events, want)
	}
}

// Character creation applies the server name filter: length and script, reserved and profane names, and names that only differ from an existing one by case or look-alike characters.
func TestCreateCharacterEnforcesTheNameFilter(t *testing.T) {
	store := progression.NewMemoryStore()
	svc := &auth.Service{Secret: "names-secret", Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	api := auth.NewClient(srv.URL)
	ctx := context.Background()
	first, err := api.Register(ctx, "namer-one", "password1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := api.Register(ctx, "namer-two", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateCharacter(ctx, first.Session, auth.CreateCharacterRequest{Name: "Rowan"}); err != nil {
		t.Fatalf("a valid name: %v", err)
	}
	for _, c := range []struct{ name, code string }{
		{"Ro", progression.NameErrLength},
		{"Seventeen_Letters", progression.NameErrLength},
		{"Ro wan", progression.NameErrScript},
		{"Ro" + string(rune(0x200B)) + "wan", progression.NameErrScript},
		{"GM", progression.NameErrLength},
		{"Admin", progression.NameErrReserved},
		{"G_M_Tom", progression.NameErrScript},
		{"GMTom", progression.NameErrReserved},
		{"官方客服", progression.NameErrReserved},
		{"ShitLord", progression.NameErrProfanity},
		{"大傻逼", progression.NameErrProfanity},
	} {
		_, err := api.CreateCharacter(ctx, second.Session, auth.CreateCharacterRequest{Name: c.name})
		apiErr, ok := err.(*auth.APIError)
		if !ok || apiErr.Status != http.StatusBadRequest || apiErr.Code != c.code {
			t.Errorf("CreateCharacter(%q) = %v, want %s", c.name, err, c.code)
		}
	}
	for _, dup := range []string{"ROWAN", "rowan", "R0wan", "Ｒｏｗａｎ", "Rovvan"} {
		_, err := api.CreateCharacter(ctx, second.Session, auth.CreateCharacterRequest{Name: dup})
		apiErr, ok := err.(*auth.APIError)
		if !ok || apiErr.Status != http.StatusConflict || apiErr.Code != "name_taken" {
			t.Errorf("CreateCharacter(%q) = %v, want name_taken", dup, err)
		}
	}
	if _, err := api.CreateCharacter(ctx, second.Session, auth.CreateCharacterRequest{Name: "Rowen"}); err != nil {
		t.Fatalf("a genuinely different name must be allowed: %v", err)
	}
}
