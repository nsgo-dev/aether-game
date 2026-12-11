//go:build !js

package progression

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// accountStoreContract exercises the AccountStore and SanctionStore behavior every backend must share.
func accountStoreContract(t *testing.T, accounts AccountStore, sanctions SanctionStore) {
	t.Helper()
	now := time.Unix(1750000000, 0).UTC()
	if err := accounts.CreateAccount(Account{Name: " Alice ", PasswordHash: "hash-a", CreatedAt: now}); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if err := accounts.CreateAccount(Account{Name: "ALICE", PasswordHash: "hash-b"}); !errors.Is(err, ErrAccountExists) {
		t.Fatalf("duplicate canonical account: err = %v, want ErrAccountExists", err)
	}
	if err := accounts.BindCharacter("bob", "Hero", now); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("bind to unknown account: err = %v, want ErrAccountNotFound", err)
	}
	if err := accounts.CreateAccount(Account{Name: "bob", PasswordHash: "hash-c", CreatedAt: now}); err != nil {
		t.Fatalf("CreateAccount bob: %v", err)
	}
	if err := accounts.BindCharacter("alice", "Hero", now); err != nil {
		t.Fatalf("BindCharacter: %v", err)
	}
	if err := accounts.BindCharacter("alice", "hero", now); err != nil {
		t.Fatalf("re-binding an owned character must be a no-op: %v", err)
	}
	if err := accounts.BindCharacter("bob", " HERO ", now); !errors.Is(err, ErrCharacterTaken) {
		t.Fatalf("bind owned name to another account: err = %v, want ErrCharacterTaken", err)
	}
	if err := accounts.BindCharacter("alice", "星澜", now); err != nil {
		t.Fatalf("BindCharacter 星澜: %v", err)
	}
	acct, ok, err := accounts.LoadAccount("ALICE")
	if err != nil || !ok {
		t.Fatalf("LoadAccount: ok=%v err=%v", ok, err)
	}
	if acct.Name != "alice" || acct.PasswordHash != "hash-a" || !acct.CreatedAt.Equal(now) || len(acct.Characters) != 2 || acct.Characters[0] != "hero" {
		t.Fatalf("LoadAccount = %+v", acct)
	}
	if owner, ok, _ := accounts.CharacterOwner("Hero"); !ok || owner != "alice" {
		t.Fatalf("CharacterOwner = %q %v", owner, ok)
	}
	if err := accounts.UnbindCharacter("bob", "hero"); err != nil {
		t.Fatal(err)
	}
	if owner, _, _ := accounts.CharacterOwner("hero"); owner != "alice" {
		t.Fatal("a non-owner must not be able to unbind")
	}
	if err := accounts.UnbindCharacter("alice", "Hero"); err != nil {
		t.Fatal(err)
	}
	if err := accounts.BindCharacter("bob", "hero", now); err != nil {
		t.Fatalf("a released name must be bindable: %v", err)
	}

	expires := now.Add(30 * time.Minute)
	if err := sanctions.SaveSanction(Sanction{Target: " Cheater ", Kind: 0, Reason: "speed hack", CreatedAt: now, ExpiresAt: expires}); err != nil {
		t.Fatalf("SaveSanction: %v", err)
	}
	if err := sanctions.SaveSanction(Sanction{Target: "Spammer", Kind: 1, Reason: "spam", CreatedAt: now}); err != nil {
		t.Fatalf("SaveSanction mute: %v", err)
	}
	if err := sanctions.SaveSanction(Sanction{Target: "cheater", Kind: 0, Reason: "updated", CreatedAt: now, ExpiresAt: expires}); err != nil {
		t.Fatalf("SaveSanction upsert: %v", err)
	}
	list, err := sanctions.ListSanctions()
	if err != nil || len(list) != 2 {
		t.Fatalf("ListSanctions = %+v, %v", list, err)
	}
	if list[0].Kind != 0 || list[0].Reason != "updated" || !list[0].ExpiresAt.Equal(expires) || !list[1].ExpiresAt.IsZero() {
		t.Fatalf("ListSanctions = %+v", list)
	}
	if !list[1].Active(now.Add(1000*time.Hour)) || list[0].Active(expires) {
		t.Fatal("Active must treat zero expiry as permanent and expiry as exclusive")
	}
	if err := sanctions.DeleteSanction("CHEATER", 0); err != nil {
		t.Fatal(err)
	}
	if list, _ := sanctions.ListSanctions(); len(list) != 1 {
		t.Fatalf("after delete: %+v", list)
	}
}

func TestMemoryStoreAccountsAndSanctions(t *testing.T) {
	m := NewMemoryStore()
	accountStoreContract(t, m, m)
}

func TestSQLiteStoreAccountsAndSanctionsSurviveReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "aether.db")
	store, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	accountStoreContract(t, store, store)
	if err := store.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	acct, ok, err := reopened.LoadAccount("alice")
	if err != nil || !ok || len(acct.Characters) != 1 || acct.Characters[0] != "星澜" {
		t.Fatalf("account after reopen = %+v ok=%v err=%v", acct, ok, err)
	}
	if owner, ok, _ := reopened.CharacterOwner("hero"); !ok || owner != "bob" {
		t.Fatalf("ownership after reopen = %q %v", owner, ok)
	}
	list, err := reopened.ListSanctions()
	if err != nil || len(list) != 1 || list[0].Target != "Spammer" || list[0].Kind != 1 {
		t.Fatalf("sanctions after reopen = %+v, %v", list, err)
	}
}

func TestSQLiteStorePingFailsWhenClosed(t *testing.T) {
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	if err := store.Ping(context.Background()); err == nil {
		t.Fatal("Ping on a closed database must fail")
	}
}
