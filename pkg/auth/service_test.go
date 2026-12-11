package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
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
