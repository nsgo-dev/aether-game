//go:build !js

package progression

import (
	"encoding/json"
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
	if snap.Gender != protocol.GenderMale || snap.Appearance != p1.Appearance {
		t.Fatalf("reloaded snapshot mismatch: %+v", snap)
	}

	if err := reopened.Delete("星落剑士"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, err := reopened.Load("星落剑士"); err != nil || ok {
		t.Fatalf("expected deleted character absent: ok=%v err=%v", ok, err)
	}
}

func TestSQLiteStoreCanonicalKeyAndLegacyMixedCaseFallback(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "aether.db"))
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	// Simulate a pre-canonical row keyed by the exact mixed-case display name.
	legacy, err := NewProfile(bundle, "Alice", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	legacy.Level = 7
	payload, err := json.Marshal(legacy.Snapshot())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := store.stmtSave.Exec("Alice", 0, 0, 7, time.Now().UnixNano(), string(payload)); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	snap, ok, err := store.Load("Alice")
	if err != nil || !ok || snap.Level != 7 {
		t.Fatalf("legacy exact-name save must still load: ok=%v err=%v snap=%+v", ok, err, snap)
	}
	if _, ok, _ := store.Load("alice"); ok {
		t.Fatal("legacy fallback is exact-name only; a different-case name must not reach it before migration")
	}

	// Saving migrates the row under the canonical key and removes the legacy key.
	if err := store.Save(legacy.Snapshot()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	var keys []string
	rows, err := store.db.Query(`SELECT name FROM characters ORDER BY name`)
	if err != nil {
		t.Fatalf("query keys: %v", err)
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatalf("scan: %v", err)
		}
		keys = append(keys, k)
	}
	_ = rows.Close()
	if len(keys) != 1 || keys[0] != "alice" {
		t.Fatalf("expected single canonical key [alice], got %v", keys)
	}
	for _, variant := range []string{"Alice", "ALICE", "  alice  "} {
		got, ok, err := store.Load(variant)
		if err != nil || !ok || got.Name != "Alice" || got.Level != 7 {
			t.Fatalf("Load(%q) after migration: ok=%v err=%v snap=%+v", variant, ok, err, got)
		}
	}
	if err := store.Delete("ALICE"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, _ := store.Load("Alice"); ok {
		t.Fatal("Delete must remove the canonical row")
	}
}

func TestMemoryStoreCanonicalKey(t *testing.T) {
	st := NewMemoryStore()
	if err := st.Save(ProfileSnapshot{Name: "Bob", Level: 3}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	for _, variant := range []string{"Bob", "bob", " BOB "} {
		if snap, ok, _ := st.Load(variant); !ok || snap.Name != "Bob" {
			t.Fatalf("Load(%q): ok=%v snap=%+v", variant, ok, snap)
		}
	}
	if list, _ := st.List(); len(list) != 1 {
		t.Fatalf("expected one entry, got %+v", list)
	}
	_ = st.Delete("BOB")
	if _, ok, _ := st.Load("Bob"); ok {
		t.Fatal("Delete must remove the canonical entry")
	}
}

func TestCanonicalName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  Alice ", "alice"},
		{"ALICE", "alice"},
		{"星澜", "星澜"},
		{"Café", "café"}, // NFD input composes to NFC
		{"café", "café"},
		{"\tÉlodie\n", "élodie"},
	}
	for _, c := range cases {
		if got := CanonicalName(c.in); got != c.want {
			t.Fatalf("CanonicalName(%q) = %q, want %q", c.in, got, c.want)
		}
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

func BenchmarkSQLStoreSaveLoad(b *testing.B) {
	bundle, err := data.Load()
	if err != nil {
		b.Fatalf("data.Load: %v", err)
	}
	store, err := OpenSQLiteStore(":memory:")
	if err != nil {
		b.Fatalf("OpenSQLiteStore: %v", err)
	}
	defer func() { _ = store.Close() }()
	prof, err := NewProfile(bundle, "基准测试角色", 0)
	if err != nil {
		b.Fatalf("NewProfile: %v", err)
	}
	snap := prof.Snapshot()
	if err := store.Save(snap); err != nil {
		b.Fatalf("Save: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := store.Save(snap); err != nil {
			b.Fatal(err)
		}
		if _, ok, err := store.Load("基准测试角色"); err != nil || !ok {
			b.Fatalf("Load: ok=%v err=%v", ok, err)
		}
	}
}
