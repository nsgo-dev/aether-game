//go:build !js

package progression

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// openAtSchemaVersion creates a SQLite database at path holding exactly the registered migrations up to version v, as a binary of that schema version would have left it.
func openAtSchemaVersion(t *testing.T, path string, v int) *SQLStore {
	t.Helper()
	db, err := sql.Open("sqlite", sqliteFileDSN(path))
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	s := &SQLStore{db: db, dialect: DialectSQLite, ownsDB: true}
	ctx := context.Background()
	if err := s.ensureMigrationsTable(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.migrateTo(ctx, v); err != nil {
		t.Fatalf("migrate to %d: %v", v, err)
	}
	if got, err := s.SchemaVersion(ctx); err != nil || got != v {
		t.Fatalf("schema version = %d, %v; want %d", got, err, v)
	}
	return s
}

// A database created by every past schema version, holding representative rows for the tables that version had, opens with the current binary, migrates to the latest version and keeps its data.
func TestSQLiteStoreMigratesEveryPastSchemaVersion(t *testing.T) {
	migs := Migrations()
	if len(migs) == 0 || migs[len(migs)-1].Version != LatestSchemaVersion() {
		t.Fatalf("registry out of order: %+v", migs)
	}
	for i := 1; i < len(migs); i++ {
		if migs[i].Version <= migs[i-1].Version {
			t.Fatalf("migrations not strictly ordered at %d", migs[i].Version)
		}
	}
	created := time.Unix(1_750_000_000, 0).UTC()
	for _, m := range migs {
		v := m.Version
		t.Run(fmt.Sprintf("v%d", v), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "aether.db")
			old := openAtSchemaVersion(t, path, v)
			payload, _ := json.Marshal(ProfileSnapshot{Name: "Hero", Level: 7, Gold: 1234})
			if _, err := old.db.Exec(`INSERT INTO characters (name, class_idx, gender, level, updated_at, payload) VALUES (?, ?, ?, ?, ?, ?)`, "hero", 1, 0, 7, created.UnixNano(), string(payload)); err != nil {
				t.Fatalf("insert character: %v", err)
			}
			if v >= 20 {
				if err := old.CreateAccount(Account{Name: "alice", PasswordHash: "$2a$10$hash", CreatedAt: created}); err != nil {
					t.Fatal(err)
				}
				if err := old.BindCharacter("alice", "Hero", created); err != nil {
					t.Fatal(err)
				}
			}
			if v >= 21 {
				if err := old.SaveSanction(Sanction{Target: "Spammer", Kind: 1, Reason: "spam", CreatedAt: created}); err != nil {
					t.Fatal(err)
				}
			}
			if v >= 30 {
				if err := old.SaveGuild(GuildRecord{Name: "长风", Tag: "CF", Level: 2}); err != nil {
					t.Fatal(err)
				}
			}
			if v >= 31 {
				if err := old.SaveAuctionLetter(AuctionLetter{ID: 9, Recipient: "Hero", Mail: MailRecord{Subject: "sold", Gold: 50}}); err != nil {
					t.Fatal(err)
				}
			}
			if v >= 32 {
				if err := old.SaveSocialPending(SocialPending{Kind: SocialPendingInbox, Target: "hero", Payload: json.RawMessage(`[]`), CreatedAt: 4}); err != nil {
					t.Fatal(err)
				}
			}
			if v >= 34 {
				if err := old.TrashCharacter(DeletedCharacter{Name: "Old", Account: "alice", DeletedAt: created, HasSave: true, Snapshot: ProfileSnapshot{Name: "Old", Level: 3}}); err != nil {
					t.Fatal(err)
				}
			}
			if v >= 35 {
				if _, err := old.AppendAudit(AuditEntry{Action: "ban", Target: "Spammer", CreatedAt: created}); err != nil {
					t.Fatal(err)
				}
			}
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}

			cur, err := OpenSQLiteStore(path)
			if err != nil {
				t.Fatalf("current binary cannot open a v%d database: %v", v, err)
			}
			defer cur.Close()
			if got, err := cur.SchemaVersion(context.Background()); err != nil || got != LatestSchemaVersion() {
				t.Fatalf("migrated schema version = %d, %v; want %d", got, err, LatestSchemaVersion())
			}
			snap, ok, err := cur.Load("Hero")
			if err != nil || !ok || snap.Level != 7 || snap.Gold != 1234 {
				t.Fatalf("character after migration = %+v ok=%v err=%v", snap, ok, err)
			}
			if v < 20 {
				return
			}
			acct, ok, err := cur.LoadAccount("alice")
			if err != nil || !ok || acct.TokenGen != 0 || len(acct.Characters) != 1 || acct.Characters[0] != "hero" {
				t.Fatalf("account after migration = %+v ok=%v err=%v", acct, ok, err)
			}
			if gen, err := cur.ChangePasswordHash("alice", "$2a$10$new"); err != nil || gen != 1 {
				t.Fatalf("password change on a migrated account = %d, %v", gen, err)
			}
			if v >= 21 {
				if list, err := cur.ListSanctions(); err != nil || len(list) != 1 || list[0].Target != "Spammer" {
					t.Fatalf("sanctions after migration = %+v, %v", list, err)
				}
			}
			if v >= 30 {
				if gs, err := cur.ListGuilds(); err != nil || len(gs) != 1 || gs[0].Tag != "CF" {
					t.Fatalf("guilds after migration = %+v, %v", gs, err)
				}
			}
			if v >= 31 {
				if ls, err := cur.ListAuctionLetters(); err != nil || len(ls) != 1 || ls[0].Mail.Gold != 50 {
					t.Fatalf("letters after migration = %+v, %v", ls, err)
				}
			}
			if v >= 32 {
				if ps, err := cur.ListSocialPending(); err != nil || len(ps) != 1 {
					t.Fatalf("pending after migration = %+v, %v", ps, err)
				}
			}
			if v >= 34 {
				if d, ok, err := cur.TrashedCharacter("old"); err != nil || !ok || d.Snapshot.Level != 3 {
					t.Fatalf("deleted character after migration = %+v ok=%v err=%v", d, ok, err)
				}
			}
			if v >= 35 {
				if es, total, err := cur.ListAudit(0, 10); err != nil || total != 1 || es[0].Action != "ban" {
					t.Fatalf("audit after migration = %+v total=%d err=%v", es, total, err)
				}
			}
		})
	}
}

// A database written by a newer binary (a schema version this one does not know) is refused at startup instead of being used with a schema the code does not understand.
func TestSQLiteStoreRefusesNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aether.db")
	s, err := OpenSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, LatestSchemaVersion()+1, time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := OpenSQLiteStore(path); !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("a newer database must be refused with ErrSchemaTooNew, got %v", err)
	}
}

func TestRegisterMigrationRejectsDuplicatesAndBadInput(t *testing.T) {
	before := len(Migrations())
	for name, fn := range map[string]func(){
		"duplicate":     func() { RegisterMigration(1, "again", "SELECT 1") },
		"zero":          func() { RegisterMigration(0, "zero", "SELECT 1") },
		"no name":       func() { RegisterMigration(10_000, " ", "SELECT 1") },
		"no statements": func() { RegisterMigration(10_001, "empty") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: RegisterMigration must panic", name)
				}
			}()
			fn()
		}()
	}
	if after := len(Migrations()); after != before {
		t.Fatalf("a refused registration changed the registry: %d -> %d", before, after)
	}
}

// A backup taken while other goroutines keep saving characters is a consistent database: it opens as a fresh store, every character decodes, characters nobody touched match exactly, and the busy ones hold one of the values that was written.
func TestSQLiteBackupUnderWriteLoad(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenSQLiteStore(filepath.Join(dir, "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := range 20 {
		if err := store.Save(ProfileSnapshot{Name: fmt.Sprintf("Stable%02d", i), Level: 10 + i, Gold: 100 * i}); err != nil {
			t.Fatal(err)
		}
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for n := 1; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				if err := store.Save(ProfileSnapshot{Name: fmt.Sprintf("Busy%d", w), Level: n, Gold: n * 7}); err != nil {
					t.Errorf("save under load: %v", err)
					return
				}
			}
		})
	}
	time.Sleep(20 * time.Millisecond)
	path, err := store.BackupToDir(context.Background(), filepath.Join(dir, "backups"), 2, time.Now())
	close(stop)
	wg.Wait()
	if err != nil {
		t.Fatalf("backup under load: %v", err)
	}

	restored, err := OpenSQLiteStore(path)
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	defer restored.Close()
	all, err := restored.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 20 {
		t.Fatalf("backup lost characters: %d", len(all))
	}
	for i := range 20 {
		want, _, _ := store.Load(fmt.Sprintf("Stable%02d", i))
		got, ok, err := restored.Load(fmt.Sprintf("Stable%02d", i))
		if err != nil || !ok || got.Level != want.Level || got.Gold != want.Gold {
			t.Fatalf("Stable%02d in backup = %+v ok=%v err=%v, want %+v", i, got, ok, err, want)
		}
	}
	for w := range 4 {
		got, ok, err := restored.Load(fmt.Sprintf("Busy%d", w))
		if err != nil {
			t.Fatal(err)
		}
		if ok && got.Gold != got.Level*7 {
			t.Fatalf("Busy%d in backup is torn: %+v", w, got)
		}
	}
	// ReadBackupCharacter reads one character without migrating or writing the file.
	got, ok, err := ReadBackupCharacter(context.Background(), path, "stable03")
	if err != nil || !ok || got.Level != 13 {
		t.Fatalf("ReadBackupCharacter = %+v ok=%v err=%v", got, ok, err)
	}
}

func TestBackupRetentionIgnoresUnrelatedFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	latest := BackupFileName(now)
	old := BackupFileName(now.Add(-time.Hour))
	other := []string{"aether-prod.db", "aether-20260230T000000.000000000Z.db", latest + ".tmp-manual"}
	for _, name := range append(other, latest, old) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-2*time.Hour), now.Add(-2*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err := RemoveStaleBackupTemps(dir, now); err != nil {
		t.Fatal(err)
	}
	if err := PruneBackups(dir, 1); err != nil {
		t.Fatal(err)
	}
	for _, name := range append(other, latest) {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("retention removed %s: %v", name, err)
		}
	}
	list, err := ListBackups(dir)
	if err != nil || len(list) != 1 || list[0].Name != latest {
		t.Fatalf("retained backups: %v, err=%v", list, err)
	}
}

func TestBackupToDirKeepsTheNewestN(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenSQLiteStore(filepath.Join(dir, "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	backups := filepath.Join(dir, "backups")
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var paths []string
	for i := range 5 {
		p, err := store.BackupToDir(context.Background(), backups, 3, base.Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, filepath.Base(p))
	}
	list, err := ListBackups(backups)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Name != paths[2] || list[2].Name != paths[4] {
		t.Fatalf("kept backups = %+v, want the newest three of %v", list, paths)
	}
	if err := store.BackupTo(context.Background(), filepath.Join(backups, paths[4])); err == nil {
		t.Fatal("BackupTo must not overwrite an existing backup")
	}
	if IsBackupFileName("../aether.db") || !IsBackupFileName(paths[0]) {
		t.Fatal("IsBackupFileName must accept only plain backup file names")
	}
	pg := &SQLStore{dialect: DialectPostgres}
	if err := pg.BackupTo(context.Background(), filepath.Join(dir, "pg.db")); !errors.Is(err, ErrBackupUnsupported) {
		t.Fatalf("a PostgreSQL store must report ErrBackupUnsupported, got %v", err)
	}
}

// TestBackupToDirRemovesStaleTempFiles cleans up the temp file a backup killed mid-write leaves behind, while a temp file that is still being written (recently modified) and unrelated files stay.
func TestBackupToDirRemovesStaleTempFiles(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenSQLiteStore(filepath.Join(dir, "aether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	backups := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backups, 0o750); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	stale := filepath.Join(backups, BackupFileName(now.Add(-2*time.Hour))+".tmp-123")
	live := filepath.Join(backups, BackupFileName(now.Add(-time.Minute))+".tmp-456")
	other := filepath.Join(backups, "notes.tmp-1")
	for _, p := range []string{stale, live, other} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(stale, now.Add(-2*time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(live, now.Add(-time.Minute), now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(other, now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BackupToDir(context.Background(), backups, 3, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a stale backup temp file must be removed: %v", err)
	}
	for _, p := range []string{live, other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s must stay: %v", filepath.Base(p), err)
		}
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
