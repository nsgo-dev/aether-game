//go:build !js

package progression

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestSQLiteStoreCRUDOrderingAndReopen(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	dbPath := filepath.Join(t.TempDir(), "aether.db")

	store, err := OpenSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	if store.Dialect() != DialectSQLite {
		t.Fatalf("dialect = %q, want sqlite", store.Dialect())
	}

	p1, err := NewProfile(bundle, "星落剑士", 0)
	if err != nil {
		t.Fatalf("NewProfile p1: %v", err)
	}
	p1.Gender = protocol.GenderMale
	p1.Appearance = protocol.Appearance{HairStyle: 2, HairColor: 4, EyeColor: 1, EyeStyle: 3, EyeSize: 3, SkinTone: 1, OutfitColor: 3, BodyScale: 4}
	p1.Level = 5
	if err := store.Save(p1.Snapshot()); err != nil {
		t.Fatalf("Save p1: %v", err)
	}

	time.Sleep(2 * time.Millisecond)

	p2, err := NewProfile(bundle, "晨星牧师", 1)
	if err != nil {
		t.Fatalf("NewProfile p2: %v", err)
	}
	p2.Gender = protocol.GenderFemale
	p2.Appearance = protocol.Appearance{HairStyle: 3, HairColor: 6, EyeColor: 2, EyeStyle: 1, EyeSize: 4, SkinTone: 0, OutfitColor: 5, BodyScale: 1}
	if err := store.Save(p2.Snapshot()); err != nil {
		t.Fatalf("Save p2: %v", err)
	}

	// List must be newest-first (p2 then p1).
	list, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 || list[0].Name != "晨星牧师" || list[1].Name != "星落剑士" {
		t.Fatalf("unexpected list order: %+v", list)
	}

	// Upsert p1 with new level and appearance -> p1 becomes newest.
	time.Sleep(2 * time.Millisecond)
	p1.Level = 8
	p1.Appearance.HairColor = 7
	if err := store.Save(p1.Snapshot()); err != nil {
		t.Fatalf("Upsert p1: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Reopen DB from disk and verify full persistence.
	reopened, err := OpenStore("sqlite://" + dbPath)
	if err != nil {
		t.Fatalf("OpenStore reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	list2, err := reopened.List()
	if err != nil {
		t.Fatalf("List after reopen: %v", err)
	}
	if len(list2) != 2 || list2[0].Name != "星落剑士" || list2[0].Level != 8 || list2[0].Appearance.HairColor != 7 {
		t.Fatalf("unexpected reopened list: %+v", list2)
	}

	snap, ok, err := reopened.Load("星落剑士")
	if err != nil || !ok {
		t.Fatalf("Load after reopen: ok=%v err=%v", ok, err)
	}
	if snap.Gender != protocol.GenderMale || !snap.HasAppearance || snap.Appearance != p1.Appearance {
		t.Fatalf("reloaded snapshot mismatch: %+v", snap)
	}

	if err := reopened.Delete("星落剑士"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, err := reopened.Load("星落剑士"); err != nil || ok {
		t.Fatalf("expected deleted character absent: ok=%v err=%v", ok, err)
	}
}

func TestSQLStoreImportLegacyJSONDirIdempotent(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	dir := t.TempDir()

	// Seed a legacy FileStore JSON character.
	fs, err := NewFileStore(dir)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	legacy, err := NewProfile(bundle, "旧档旅人", 2)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	legacy.Level = 3
	legacy.Gender = protocol.GenderMale
	legacy.Appearance = protocol.Appearance{HairStyle: 1, HairColor: 5, EyeColor: 2, EyeStyle: 2, EyeSize: 2, SkinTone: 1, OutfitColor: 2, BodyScale: 3}
	if err := fs.Save(legacy.Snapshot()); err != nil {
		t.Fatalf("legacy Save: %v", err)
	}

	store, err := OpenSQLiteStore(filepath.Join(dir, "aether.db"))
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	n, err := store.ImportLegacyJSONDir(dir)
	if err != nil || n != 1 {
		t.Fatalf("ImportLegacyJSONDir first run: n=%d err=%v", n, err)
	}

	// Update in SQLite, then run import again -> must NOT overwrite SQLite record.
	snap, ok, err := store.Load("旧档旅人")
	if err != nil || !ok || snap.Level != 3 || snap.Appearance != legacy.Appearance {
		t.Fatalf("imported snapshot mismatch: ok=%v err=%v snap=%+v", ok, err, snap)
	}
	snap.Level = 9
	if err := store.Save(snap); err != nil {
		t.Fatalf("Save updated: %v", err)
	}

	n2, err := store.ImportLegacyJSONDir(dir)
	if err != nil || n2 != 0 {
		t.Fatalf("ImportLegacyJSONDir second run: n=%d err=%v", n2, err)
	}
	after, ok, err := store.Load("旧档旅人")
	if err != nil || !ok || after.Level != 9 {
		t.Fatalf("expected SQLite level 9 preserved, got ok=%v err=%v lvl=%d", ok, err, after.Level)
	}
}

func TestSQLDialectPostgresRebindAndDSN(t *testing.T) {
	q := "INSERT INTO characters (name, level) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET level = ?"
	got := DialectPostgres.rebind(q)
	want := "INSERT INTO characters (name, level) VALUES ($1, $2) ON CONFLICT(name) DO UPDATE SET level = $3"
	if got != want {
		t.Fatalf("rebind = %q, want %q", got, want)
	}
	if DialectSQLite.rebind(q) != q {
		t.Fatalf("sqlite rebind must keep ? placeholders unchanged")
	}

	_, err := OpenStore("postgres://user:pass@localhost:5432/aether?sslmode=disable")
	if err == nil || !strings.Contains(err.Error(), "postgres driver not registered") {
		t.Fatalf("expected clear postgres driver hint error, got %v", err)
	}
}
