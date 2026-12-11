//go:build !js

package progression

import (
	"path/filepath"
	"testing"
)

func TestSQLiteSaveBatchRollsBackWhenSecondRowFails(t *testing.T) {
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	defer store.Close()
	if err := store.Save(ProfileSnapshot{Name: "ayla", Gold: 100}); err != nil {
		t.Fatalf("seed ayla: %v", err)
	}
	if err := store.Save(ProfileSnapshot{Name: "bram", Gold: 0}); err != nil {
		t.Fatalf("seed bram: %v", err)
	}
	// Inject a database failure on the second row of the batch.
	for _, ddl := range []string{
		`CREATE TRIGGER fail_bram_insert BEFORE INSERT ON characters WHEN NEW.name = 'bram' BEGIN SELECT RAISE(ABORT, 'injected failure'); END`,
		`CREATE TRIGGER fail_bram_update BEFORE UPDATE ON characters WHEN NEW.name = 'bram' BEGIN SELECT RAISE(ABORT, 'injected failure'); END`,
	} {
		if _, err := store.db.Exec(ddl); err != nil {
			t.Fatalf("create trigger: %v", err)
		}
	}
	if err := store.SaveBatch([]ProfileSnapshot{{Name: "ayla", Gold: 40}, {Name: "bram", Gold: 60}}); err == nil {
		t.Fatal("SaveBatch must fail when the second row fails")
	}
	if goldOf(t, store, "ayla") != 100 || goldOf(t, store, "bram") != 0 {
		t.Fatal("a failed batch must leave both characters unchanged")
	}
	for _, ddl := range []string{`DROP TRIGGER fail_bram_insert`, `DROP TRIGGER fail_bram_update`} {
		if _, err := store.db.Exec(ddl); err != nil {
			t.Fatalf("drop trigger: %v", err)
		}
	}
	if err := store.SaveBatch([]ProfileSnapshot{{Name: "ayla", Gold: 40}, {Name: "Bram", Gold: 60}}); err != nil {
		t.Fatalf("SaveBatch: %v", err)
	}
	if goldOf(t, store, "ayla") != 40 || goldOf(t, store, "bram") != 60 {
		t.Fatal("a successful batch must store both characters")
	}
}
