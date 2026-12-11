//go:build !js

package progression

import (
	"bytes"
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
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var sqlJSONBufPool = sync.Pool{
	New: func() any {
		b := new(bytes.Buffer)
		b.Grow(4096)
		return b
	},
}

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
	db         *sql.DB
	dialect    SQLDialect
	ownsDB     bool
	stmtLoad   *sql.Stmt
	stmtSave   *sql.Stmt
	stmtList   *sql.Stmt
	stmtDelete *sql.Stmt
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

	if isMemory {
		// Every connection to ":memory:" opens its own empty database, so an in-memory store must stay on one connection.
		db, err := sql.Open("sqlite", path)
		if err != nil {
			return nil, fmt.Errorf("progression: open sqlite %s: %w", path, err)
		}
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		for _, p := range []string{"PRAGMA busy_timeout = 5000;", "PRAGMA foreign_keys = ON;"} {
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

	db, err := sql.Open("sqlite", sqliteFileDSN(path))
	if err != nil {
		return nil, fmt.Errorf("progression: open sqlite %s: %w", path, err)
	}
	// WAL lets readers (logins, the account API, admin listings) run while the profile writer commits. Writers still serialize inside SQLite; busy_timeout makes them wait instead of failing with SQLITE_BUSY, and _txlock=immediate takes the write lock at BEGIN so two transactions can never deadlock upgrading read locks. The pragmas travel in the DSN so every pooled connection gets them, not just the first.
	db.SetMaxOpenConns(sqliteMaxOpenConns)
	db.SetMaxIdleConns(sqliteMaxOpenConns)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("progression: open sqlite %s: %w", path, err)
	}

	store, err := newSQLStore(db, DialectSQLite, true)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// sqliteMaxOpenConns bounds the pool of a file-backed SQLite store: enough for concurrent readers next to the single writer, small enough that waiting writers stay cheap.
const sqliteMaxOpenConns = 4

// sqliteFileDSN appends the per-connection pragmas (WAL, busy timeout, foreign keys, synchronous=NORMAL, cache sizing) and immediate write transactions to a file path, keeping any query the caller already supplied.
func sqliteFileDSN(path string) string {
	params := "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-16000)&_txlock=immediate"
	if strings.Contains(path, "?") {
		return path + "&" + params
	}
	return path + "?" + params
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
	var err error
	if s.stmtLoad, err = db.Prepare(dialect.rebind(`SELECT payload FROM characters WHERE name = ?`)); err != nil {
		return nil, fmt.Errorf("progression: prepare load: %w", err)
	}
	if s.stmtSave, err = db.Prepare(dialect.rebind(`
INSERT INTO characters (name, class_idx, gender, level, updated_at, payload)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET
	class_idx = excluded.class_idx,
	gender = excluded.gender,
	level = excluded.level,
	updated_at = excluded.updated_at,
	payload = excluded.payload`)); err != nil {
		_ = s.stmtLoad.Close()
		return nil, fmt.Errorf("progression: prepare save: %w", err)
	}
	if s.stmtList, err = db.Prepare(`SELECT payload FROM characters ORDER BY updated_at DESC, name ASC`); err != nil {
		_ = s.stmtLoad.Close()
		_ = s.stmtSave.Close()
		return nil, fmt.Errorf("progression: prepare list: %w", err)
	}
	if s.stmtDelete, err = db.Prepare(dialect.rebind(`DELETE FROM characters WHERE name = ?`)); err != nil {
		_ = s.stmtLoad.Close()
		_ = s.stmtSave.Close()
		_ = s.stmtList.Close()
		return nil, fmt.Errorf("progression: prepare delete: %w", err)
	}
	return s, nil
}

// Dialect returns the active SQLDialect (DialectSQLite or DialectPostgres).
func (s *SQLStore) Dialect() SQLDialect { return s.dialect }

// Close releases prepared statements and the underlying *sql.DB if this store opened it.
func (s *SQLStore) Close() error {
	for _, st := range []*sql.Stmt{s.stmtLoad, s.stmtSave, s.stmtList, s.stmtDelete} {
		if st != nil {
			_ = st.Close()
		}
	}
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
		// Versions 20+ hold the account and live-ops schema; they are numbered apart from the character schema so parallel schema work cannot reuse a version number, which would make the second migration silently skip.
		{
			version: 20,
			stmts: []string{
				`CREATE TABLE IF NOT EXISTS accounts (
					name TEXT PRIMARY KEY,
					password_hash TEXT NOT NULL,
					created_at BIGINT NOT NULL
				)`,
				`CREATE TABLE IF NOT EXISTS account_characters (
					char_name TEXT PRIMARY KEY,
					account TEXT NOT NULL,
					created_at BIGINT NOT NULL
				)`,
				`CREATE INDEX IF NOT EXISTS idx_account_characters_account ON account_characters (account)`,
			},
		},
		{
			version: 21,
			stmts: []string{
				`CREATE TABLE IF NOT EXISTS sanctions (
					target TEXT NOT NULL,
					kind INTEGER NOT NULL,
					display TEXT NOT NULL,
					reason TEXT NOT NULL,
					created_at BIGINT NOT NULL,
					expires_at BIGINT NOT NULL,
					PRIMARY KEY (target, kind)
				)`,
			},
		},
		// Versions 30+ hold the server-shared social registries (guilds, Auction House, friend links).
		{
			version: 30,
			stmts: []string{
				`CREATE TABLE IF NOT EXISTS guilds (
					name TEXT PRIMARY KEY,
					updated_at BIGINT NOT NULL,
					payload TEXT NOT NULL
				)`,
				`CREATE TABLE IF NOT EXISTS auctions (
					id BIGINT PRIMARY KEY,
					seller TEXT NOT NULL,
					expires_at BIGINT NOT NULL,
					payload TEXT NOT NULL
				)`,
				`CREATE INDEX IF NOT EXISTS idx_auctions_expires_at ON auctions (expires_at)`,
				`CREATE TABLE IF NOT EXISTS friend_links (
					from_name TEXT NOT NULL,
					to_name TEXT NOT NULL,
					accepted INTEGER NOT NULL DEFAULT 0,
					created_at BIGINT NOT NULL,
					payload TEXT NOT NULL,
					PRIMARY KEY (from_name, to_name)
				)`,
				`CREATE INDEX IF NOT EXISTS idx_friend_links_to ON friend_links (to_name)`,
			},
		},
		{
			version: 31,
			stmts: []string{
				`CREATE TABLE IF NOT EXISTS auction_letters (
					id BIGINT PRIMARY KEY,
					recipient TEXT NOT NULL,
					payload TEXT NOT NULL
				)`,
			},
		},
		{
			version: 32,
			stmts: []string{
				`CREATE TABLE IF NOT EXISTS social_pending (
					kind TEXT NOT NULL,
					target TEXT NOT NULL,
					created_at BIGINT NOT NULL,
					payload TEXT NOT NULL,
					PRIMARY KEY (kind, target)
				)`,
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

// Load returns the saved ProfileSnapshot for CanonicalName(name), falling back to the exact name for rows saved before canonical keys.
func (s *SQLStore) Load(name string) (ProfileSnapshot, bool, error) {
	var raw []byte
	key := CanonicalName(name)
	err := s.stmtLoad.QueryRow(key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) && name != key {
		err = s.stmtLoad.QueryRow(name).Scan(&raw)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ProfileSnapshot{}, false, nil
	}
	if err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: load %q: %w", name, err)
	}
	var snap ProfileSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return ProfileSnapshot{}, false, fmt.Errorf("progression: decode %q: %w", name, err)
	}
	return snap, true, nil
}

// Save upserts snap under CanonicalName(snap.Name) and, in the same transaction, removes a legacy row keyed by the exact display name.
func (s *SQLStore) Save(snap ProfileSnapshot) error {
	if strings.TrimSpace(snap.Name) == "" {
		return errors.New("progression: cannot save profile with empty name")
	}
	buf := sqlJSONBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	enc := json.NewEncoder(buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(&snap); err != nil {
		sqlJSONBufPool.Put(buf)
		return fmt.Errorf("progression: encode %q: %w", snap.Name, err)
	}
	raw := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	lvl := max(1, snap.Level)
	err := s.saveRow(snap.Name, CanonicalName(snap.Name), int(snap.Class), int(snap.Gender%2), lvl, string(raw))
	if buf.Cap() <= 1<<20 {
		sqlJSONBufPool.Put(buf)
	}
	if err != nil {
		return fmt.Errorf("progression: save %q: %w", snap.Name, err)
	}
	return nil
}

// SaveBatch upserts every snapshot in one transaction (moving legacy exact-name rows like Save), so either all of them are stored or, when any statement fails, none.
func (s *SQLStore) SaveBatch(snaps []ProfileSnapshot) error {
	type row struct {
		display, key       string
		class, gender, lvl int
		payload            string
	}
	rows := make([]row, 0, len(snaps))
	for i := range snaps {
		snap := &snaps[i]
		if strings.TrimSpace(snap.Name) == "" {
			return errors.New("progression: cannot save profile with empty name")
		}
		raw, err := json.Marshal(snap)
		if err != nil {
			return fmt.Errorf("progression: encode %q: %w", snap.Name, err)
		}
		rows = append(rows, row{display: snap.Name, key: CanonicalName(snap.Name), class: int(snap.Class), gender: int(snap.Gender % 2), lvl: max(1, snap.Level), payload: string(raw)})
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("progression: save batch: %w", err)
	}
	now := time.Now().UTC().UnixNano()
	save, del := tx.Stmt(s.stmtSave), tx.Stmt(s.stmtDelete)
	for _, r := range rows {
		if _, err := save.Exec(r.key, r.class, r.gender, r.lvl, now, r.payload); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("progression: save %q: %w", r.display, err)
		}
		if r.display != r.key {
			if _, err := del.Exec(r.display); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("progression: save %q: %w", r.display, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("progression: save batch: %w", err)
	}
	return nil
}

func (s *SQLStore) saveRow(display, key string, class, gender, level int, payload string) error {
	now := time.Now().UTC().UnixNano()
	if display == key {
		_, err := s.stmtSave.Exec(key, class, gender, level, now, payload)
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Stmt(s.stmtSave).Exec(key, class, gender, level, now, payload); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Stmt(s.stmtDelete).Exec(display); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// List returns all saved character snapshots ordered by most recently saved first.
func (s *SQLStore) List() ([]ProfileSnapshot, error) {
	rows, err := s.stmtList.Query()
	if err != nil {
		return nil, fmt.Errorf("progression: list characters: %w", err)
	}
	defer rows.Close()

	var out []ProfileSnapshot
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("progression: scan character: %w", err)
		}
		var snap ProfileSnapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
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

// Delete removes both the canonical and the legacy exact-name row for name.
func (s *SQLStore) Delete(name string) error {
	if _, err := s.stmtDelete.Exec(CanonicalName(name)); err != nil {
		return fmt.Errorf("progression: delete %q: %w", name, err)
	}
	if _, err := s.stmtDelete.Exec(name); err != nil {
		return fmt.Errorf("progression: delete %q: %w", name, err)
	}
	return nil
}

var (
	_ Store      = (*SQLStore)(nil)
	_ BatchStore = (*SQLStore)(nil)
)
