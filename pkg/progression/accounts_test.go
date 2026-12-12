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

type opsStore interface {
	AccountStore
	CredentialStore
	CharacterTrash
	AuditStore
}

// opsStoreContract exercises password changes, soft-deleted characters and the audit log every backend must share.
func opsStoreContract(t *testing.T, s opsStore) {
	t.Helper()
	if err := s.CreateAccount(Account{Name: "Carol", PasswordHash: "h0"}); err != nil {
		t.Fatal(err)
	}
	for want := int64(1); want <= 2; want++ {
		gen, err := s.ChangePasswordHash("carol", "h"+string(rune('0'+want)))
		if err != nil || gen != want {
			t.Fatalf("ChangePasswordHash #%d = %d, %v", want, gen, err)
		}
	}
	acct, ok, _ := s.LoadAccount("carol")
	if !ok || acct.TokenGen != 2 || acct.PasswordHash != "h2" {
		t.Fatalf("account after two changes = %+v", acct)
	}
	if _, err := s.ChangePasswordHash("nobody", "x"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("unknown account must be ErrAccountNotFound, got %v", err)
	}

	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for i, name := range []string{"Second", "First"} {
		d := DeletedCharacter{Name: name, Account: "Carol", DeletedAt: t0.Add(time.Duration(1-i) * time.Hour), HasSave: true, Snapshot: ProfileSnapshot{Name: name, Level: 5 + i, Gold: 77}}
		if err := s.TrashCharacter(d); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.TrashCharacter(DeletedCharacter{Name: "Other", Account: "dave", DeletedAt: t0.Add(48 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	list, err := s.TrashedCharacters("CAROL")
	if err != nil || len(list) != 2 || list[0].Name != "First" || list[1].Name != "Second" || list[0].Snapshot.Level != 6 || list[0].Snapshot.Gold != 77 {
		t.Fatalf("TrashedCharacters = %+v, %v", list, err)
	}
	if got := list[0].PurgeAt(); !got.Equal(list[0].DeletedAt.Add(7 * 24 * time.Hour)) {
		t.Fatalf("PurgeAt = %v", got)
	}
	old, err := s.TrashedBefore(t0.Add(30 * time.Minute))
	if err != nil || len(old) != 1 || old[0].Name != "First" {
		t.Fatalf("TrashedBefore = %+v, %v", old, err)
	}
	if d, ok, err := s.TrashedCharacter("other"); err != nil || !ok || d.HasSave || d.Account != "dave" {
		t.Fatalf("TrashedCharacter(other) = %+v ok=%v err=%v", d, ok, err)
	}
	if err := s.RemoveTrashed("FIRST"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.TrashedCharacter("first"); ok {
		t.Fatal("RemoveTrashed must drop the record")
	}

	for i, action := range []string{"ban", "mute", "kick"} {
		e, err := s.AppendAudit(AuditEntry{Actor: "ops", Action: action, Target: "T", Params: []byte(`{"n":` + string(rune('0'+i)) + `}`)})
		if err != nil || e.ID != int64(i+1) {
			t.Fatalf("AppendAudit %s = %+v, %v", action, e, err)
		}
	}
	if _, err := s.AppendAudit(AuditEntry{Action: "x", Params: []byte(`{bad`)}); err == nil {
		t.Fatal("invalid params JSON must be refused")
	}
	page, total, err := s.ListAudit(1, 1)
	if err != nil || total != 3 || len(page) != 1 || page[0].Action != "mute" || string(page[0].Params) != `{"n":1}` || page[0].Actor != "ops" {
		t.Fatalf("ListAudit(1,1) = %+v total=%d err=%v", page, total, err)
	}
}

func TestMemoryStoreOpsContract(t *testing.T) {
	opsStoreContract(t, NewMemoryStore())
}

func TestSQLiteStoreOpsContract(t *testing.T) {
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	opsStoreContract(t, store)
}

// TestAppendAuditConcurrentIDsAreUnique appends audit rows from many goroutines at once: every append succeeds with its own id. On PostgreSQL the allocation is serialized by a table lock that SQLite does not need.
func TestAppendAuditConcurrentIDsAreUnique(t *testing.T) {
	if auditLockSQL(DialectPostgres) == "" || auditLockSQL(DialectSQLite) != "" {
		t.Fatal("PostgreSQL must lock admin_audit around MAX(id); SQLite's immediate transactions already serialize it")
	}
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const n = 24
	ids := make(chan int64, n)
	errs := make(chan error, n)
	for range n {
		go func() {
			e, err := store.AppendAudit(AuditEntry{Actor: "ops", Action: "ban", Target: "T"})
			if err != nil {
				errs <- err
				return
			}
			ids <- e.ID
		}()
	}
	seen := map[int64]bool{}
	for range n {
		select {
		case err := <-errs:
			t.Fatalf("concurrent AppendAudit: %v", err)
		case id := <-ids:
			if seen[id] {
				t.Fatalf("audit id %d handed out twice", id)
			}
			seen[id] = true
		}
	}
	if _, total, err := store.ListAudit(0, 1); err != nil || total != n {
		t.Fatalf("audit rows = %d, %v; want %d", total, err, n)
	}
}
