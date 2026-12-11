//go:build !js

package progression

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// Every pooled connection must carry WAL and the busy timeout, not just the first one, or a second connection fails writes with SQLITE_BUSY under contention.
func TestSQLiteStorePoolConfiguresEveryConnectionAndHandlesConcurrency(t *testing.T) {
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	// Hold all pool connections at once so each check runs on a distinct connection.
	var held []func()
	for i := range sqliteMaxOpenConns {
		conn, err := store.db.Conn(ctx)
		if err != nil {
			t.Fatalf("Conn %d: %v", i, err)
		}
		held = append(held, func() { _ = conn.Close() })
		var mode string
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
			t.Fatalf("connection %d journal_mode = %q err=%v, want wal", i, mode, err)
		}
		var timeout int
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 5000 {
			t.Fatalf("connection %d busy_timeout = %d err=%v, want 5000", i, timeout, err)
		}
	}
	for _, release := range held {
		release()
	}

	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				name := fmt.Sprintf("并发角色%d", (g+i)%4)
				if err := store.Save(ProfileSnapshot{Version: SnapshotVersion, Name: name, Level: 1 + i, Gold: g}); err != nil {
					errs <- err
					return
				}
				if _, _, err := store.Load(name); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Save/Load failed: %v", err)
	}
	list, err := store.List()
	if err != nil || len(list) != 4 {
		t.Fatalf("List = %d profiles err=%v, want 4", len(list), err)
	}
}
