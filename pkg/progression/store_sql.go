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
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// SQLDialect controls SQL placeholder formatting and backend-specific setup so
// the same SQLStore runs unchanged on SQLite today and PostgreSQL later.
type SQLDialect string

const (
	DialectSQLite   SQLDialect = "sqlite"
	DialectPostgres SQLDialect = "postgres"
)

func (d SQLDialect) rebind(query string) string {
	if d != DialectPostgres {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	arg := 1
	for i := 0; i < len(query); i++ {
		if query[i] == '?' {
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(arg))
			arg++
			continue
		}
		b.WriteByte(query[i])
	}
	return b.String()
}

// SQLStore persists character ProfileSnapshots in a relational database via
// database/sql. Indexed metadata columns (name, class_idx, gender, level,
// updated_at) sit alongside the full JSON payload for schema-safe evolution.
type SQLStore struct {
	db      *sql.DB
	dialect SQLDialect
	ownsDB  bool
}

// OpenStore opens a SQLStore from a DSN or filesystem path:
//   - "postgres://..." / "postgresql://..." -> PostgreSQL (requires a registered pgx/postgres driver)
//   - "sqlite://..." or plain file path / ":memory:" -> pure-Go SQLite (WAL enabled)
func OpenStore(dsn string) (*SQLStore, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, errors.New("progression: empty database DSN")
	}
	lower := strings.ToLower(dsn)
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		driver := registeredPostgresDriver()
		if driver == "" {
			return nil, errors.New(`progression: postgres driver not registered (import _ "github.com/jackc/pgx/v5/stdlib" to enable PostgreSQL)`)
		}
		db, err := sql.Open(driver, dsn)
		if err != nil {
			return nil, fmt.Errorf("progression: open postgres: %w", err)
		}
		if err := db.Ping(); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("progression: ping postgres: %w", err)
		}
		store, err := newSQLStore(db, DialectPostgres, true)
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		return store, nil
	}
	if strings.HasPrefix(lower, "sqlite://") {
		dsn = dsn[len("sqlite://"):]
	}
	return OpenSQLiteStore(dsn)
}

func registeredPostgresDriver() string {
	drivers := sql.Drivers()
	for _, candidate := range []string{"pgx", "postgres"} {
		if slices.Contains(drivers, candidate) {
			return candidate
		}
	}
	return ""
}

// OpenSQLiteStore opens (or creates) a pure-Go SQLite database at path with WAL
// journaling and busy timeout configured, then applies schema migrations.
func OpenSQLiteStore(path string) (*SQLStore, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("progression: empty sqlite path")
	}
	isMemory := path == ":memory:" || strings.HasPrefix(path, "file::memory:")
	if !isMemory {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("progression: mkdir %s: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("progression: open sqlite %s: %w", path, err)
	}
	// Single-connection pool prevents SQLITE_BUSY write contention across goroutines.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	pragmas := []string{
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
	}
	if !isMemory {
		pragmas = append(pragmas,
			"PRAGMA journal_mode = WAL;",
			"PRAGMA synchronous = NORMAL;",
		)
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("progression: sqlite %s: %w", p, err)
		}
	}

	store, err := newSQLStore(db, DialectSQLite, true)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// NewSQLStore wraps an existing *sql.DB (SQLite or PostgreSQL) and runs schema
// migrations. Callers retain ownership of db when using NewSQLStore directly.
func NewSQLStore(db *sql.DB, dialect SQLDialect) (*SQLStore, error) {
	if db == nil {
		return nil, errors.New("progression: nil *sql.DB")
	}
	if dialect == "" {
		dialect = DialectSQLite
	}
	return newSQLStore(db, dialect, false)
}

func newSQLStore(db *sql.DB, dialect SQLDialect, ownsDB bool) (*SQLStore, error) {
	s := &SQLStore{
		db:      db,
		dialect: dialect,
		ownsDB:  ownsDB,
	}
	if err := s.migrate(context.Background()); err != nil {
		return nil, err
	}
	return s, nil
}

// Dialect returns the active SQLDialect (DialectSQLite or DialectPostgres).
func (s *SQLStore) Dialect() SQLDialect { return s.dialect }

// Close releases the underlying *sql.DB if this store opened it.
func (s *SQLStore) Close() error {
	if s.ownsDB && s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *SQLStore) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	applied_at BIGINT NOT NULL
)`); err != nil {
		return fmt.Errorf("progression: create schema_migrations: %w", err)
	}

	type migration struct {
		version int
		stmts   []string
	}
	migrations := []migration{
		{
			version: 1,
			stmts: []string{
				`CREATE TABLE IF NOT EXISTS characters (
					name TEXT PRIMARY KEY,
					class_idx INTEGER NOT NULL,
					gender INTEGER NOT NULL DEFAULT 0,
					level INTEGER NOT NULL DEFAULT 1,
					updated_at BIGINT NOT NULL,
					payload TEXT NOT NULL
				)`,
				`CREATE INDEX IF NOT EXISTS idx_characters_updated_at ON characters (updated_at DESC)`,
			},
		},
	}

	checkSQL := s.dialect.rebind(`SELECT version FROM schema_migrations WHERE version = ?`)
	recordSQL := s.dialect.rebind(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`)

	for _, m := range migrations {
		var existing int
		err := s.db.QueryRowContext(ctx, checkSQL, m.version).Scan(&existing)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("progression: check migration %d: %w", m.version, err)
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("progression: begin migration %d: %w", m.version, err)
		}
		for _, stmt := range m.stmts {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("progression: migration %d failed: %w", m.version, err)
			}
		}
		if _, err := tx.ExecContext(ctx, recordSQL, m.version, time.Now().UTC().UnixNano()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("progression: record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("progression: commit migration %d: %w", m.version, err)
		}
	}
	return nil
}

// Load returns the saved ProfileSnapshot for name, if present.
func (s *SQLStore) Load(name string) (ProfileSnapshot, bool, error) {
	query := s.dialect.rebind(`SELECT payload FROM characters WHERE name = ?`)
	var raw string
	err := s.db.QueryRow(query, name).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ProfileSnapshot{}, false, nil
	}
	if err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: load %q: %w", name, err)
	}
	var snap ProfileSnapshot
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: decode %q: %w", name, err)
	}
	return snap, true, nil
}

// Save upserts snap into the characters table.
func (s *SQLStore) Save(snap ProfileSnapshot) error {
	if strings.TrimSpace(snap.Name) == "" {
		return errors.New("progression: cannot save profile with empty name")
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("progression: encode %q: %w", snap.Name, err)
	}
	lvl := max(1, snap.Level)
	query := s.dialect.rebind(`
INSERT INTO characters (name, class_idx, gender, level, updated_at, payload)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET
	class_idx = excluded.class_idx,
	gender = excluded.gender,
	level = excluded.level,
	updated_at = excluded.updated_at,
	payload = excluded.payload`)
	if _, err := s.db.Exec(query, snap.Name, int(snap.Class), int(snap.Gender%2), lvl, time.Now().UTC().UnixNano(), string(raw)); err != nil {
		return fmt.Errorf("progression: save %q: %w", snap.Name, err)
	}
	return nil
}

// List returns all saved character snapshots ordered by most recently saved first.
func (s *SQLStore) List() ([]ProfileSnapshot, error) {
	rows, err := s.db.Query(`SELECT payload FROM characters ORDER BY updated_at DESC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("progression: list characters: %w", err)
	}
	defer rows.Close()

	var out []ProfileSnapshot
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("progression: scan character: %w", err)
		}
		var snap ProfileSnapshot
		if err := json.Unmarshal([]byte(raw), &snap); err != nil {
			continue
		}
		if snap.Name != "" {
			out = append(out, snap)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("progression: iterate characters: %w", err)
	}
	return out, nil
}

// Delete removes name from the characters table.
func (s *SQLStore) Delete(name string) error {
	query := s.dialect.rebind(`DELETE FROM characters WHERE name = ?`)
	if _, err := s.db.Exec(query, name); err != nil {
		return fmt.Errorf("progression: delete %q: %w", name, err)
	}
	return nil
}

// ImportLegacyJSONDir imports any legacy FileStore *.json character saves from
// dir into SQLStore without overwriting characters already stored in SQL.
func (s *SQLStore) ImportLegacyJSONDir(dir string) (int, error) {
	if strings.TrimSpace(dir) == "" {
		return 0, nil
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return 0, nil
	}
	fs, err := NewFileStore(dir)
	if err != nil {
		return 0, err
	}
	legacy, err := fs.List()
	if err != nil {
		return 0, err
	}
	imported := 0
	// Insert oldest-first so the newest legacy character gets the latest updated_at.
	for i := len(legacy) - 1; i >= 0; i-- {
		snap := legacy[i]
		if _, exists, err := s.Load(snap.Name); err != nil {
			return imported, err
		} else if exists {
			continue
		}
		if err := s.Save(snap); err != nil {
			return imported, err
		}
		imported++
	}
	return imported, nil
}

var _ Store = (*SQLStore)(nil)
