package progression

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Migration is one numbered, named step of the SQL store schema. SQLStore applies every registered migration it has not applied yet in ascending version order, each in its own transaction together with its schema_migrations row, so a failed step leaves the database at the previous version.
//
// Reserved version ranges (keep parallel schema work from colliding; a reused number would make the second migration silently skip):
//   - 1-32: the original character, account, sanction and social schema
//   - 33-39 and 60-69: dedicated server operations (accounts, soft delete, admin audit, backups)
//   - 40-49: w2-social
//   - 50-54: w2-dungeons-ops
//   - 55-59: w2-quests-story
//   - 70-79: w3-ops-social
//   - 80-89: w3-economy
//   - 90-94: w3-core-loop
//   - 95-99: w3-client-ux
type Migration struct {
	Version int
	Name    string
	Stmts   []string
}

var (
	migrationsMu sync.Mutex
	migrations   = map[int]Migration{}
)

// RegisterMigration adds a schema migration to the registry. Call it from an init function; it panics on a non-positive or duplicate version, an empty name, or no statements, because each of those is a programming error that would corrupt the schema history of every database the binary opens. Statements must be portable between SQLite and PostgreSQL.
func RegisterMigration(version int, name string, stmts ...string) {
	if version <= 0 {
		panic(fmt.Sprintf("progression: migration version %d must be positive", version))
	}
	if strings.TrimSpace(name) == "" {
		panic(fmt.Sprintf("progression: migration %d has no name", version))
	}
	if len(stmts) == 0 {
		panic(fmt.Sprintf("progression: migration %d (%s) has no statements", version, name))
	}
	migrationsMu.Lock()
	defer migrationsMu.Unlock()
	if prev, ok := migrations[version]; ok {
		panic(fmt.Sprintf("progression: duplicate migration version %d (%q and %q)", version, prev.Name, name))
	}
	migrations[version] = Migration{Version: version, Name: name, Stmts: slices.Clone(stmts)}
}

// Migrations returns every registered migration in ascending version order.
func Migrations() []Migration {
	migrationsMu.Lock()
	defer migrationsMu.Unlock()
	out := make([]Migration, 0, len(migrations))
	for _, m := range migrations {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b Migration) int { return a.Version - b.Version })
	return out
}

// LatestSchemaVersion is the highest registered migration version: the schema version this binary writes. A database whose schema_migrations holds a higher version was written by a newer binary and is refused.
func LatestSchemaVersion() int {
	migrationsMu.Lock()
	defer migrationsMu.Unlock()
	latest := 0
	for v := range migrations {
		latest = max(latest, v)
	}
	return latest
}

func init() {
	RegisterMigration(1, "characters",
		`CREATE TABLE IF NOT EXISTS characters (
			name TEXT PRIMARY KEY,
			class_idx INTEGER NOT NULL,
			gender INTEGER NOT NULL DEFAULT 0,
			level INTEGER NOT NULL DEFAULT 1,
			updated_at BIGINT NOT NULL,
			payload TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_characters_updated_at ON characters (updated_at DESC)`,
	)
	// Versions 20+ hold the account and live-ops schema.
	RegisterMigration(20, "accounts",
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
	)
	RegisterMigration(21, "sanctions",
		`CREATE TABLE IF NOT EXISTS sanctions (
			target TEXT NOT NULL,
			kind INTEGER NOT NULL,
			display TEXT NOT NULL,
			reason TEXT NOT NULL,
			created_at BIGINT NOT NULL,
			expires_at BIGINT NOT NULL,
			PRIMARY KEY (target, kind)
		)`,
	)
	// Versions 30+ hold the server-shared social registries (guilds, Auction House, friend links).
	RegisterMigration(30, "social registries",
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
	)
	RegisterMigration(31, "auction letters",
		`CREATE TABLE IF NOT EXISTS auction_letters (
			id BIGINT PRIMARY KEY,
			recipient TEXT NOT NULL,
			payload TEXT NOT NULL
		)`,
	)
	RegisterMigration(32, "social pending",
		`CREATE TABLE IF NOT EXISTS social_pending (
			kind TEXT NOT NULL,
			target TEXT NOT NULL,
			created_at BIGINT NOT NULL,
			payload TEXT NOT NULL,
			PRIMARY KEY (kind, target)
		)`,
	)
	// Session revocation: every password change bumps the account's token generation, and tokens signed for an older generation stop verifying.
	RegisterMigration(33, "account token generation",
		`ALTER TABLE accounts ADD COLUMN token_gen BIGINT NOT NULL DEFAULT 0`,
	)
	// Soft-deleted characters: the save moves here on deletion and can be restored until it is purged (see CharacterTrash).
	RegisterMigration(34, "deleted characters",
		`CREATE TABLE IF NOT EXISTS deleted_characters (
			char_name TEXT PRIMARY KEY,
			account TEXT NOT NULL,
			display TEXT NOT NULL,
			deleted_at BIGINT NOT NULL,
			has_save INTEGER NOT NULL DEFAULT 0,
			payload TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_deleted_characters_account ON deleted_characters (account)`,
		`CREATE INDEX IF NOT EXISTS idx_deleted_characters_deleted_at ON deleted_characters (deleted_at)`,
	)
	// Append-only log of state-changing admin actions (see AuditStore).
	RegisterMigration(35, "admin audit log",
		`CREATE TABLE IF NOT EXISTS admin_audit (
			id BIGINT PRIMARY KEY,
			created_at BIGINT NOT NULL,
			actor TEXT NOT NULL,
			remote TEXT NOT NULL,
			action TEXT NOT NULL,
			target TEXT NOT NULL,
			params TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_admin_audit_created_at ON admin_audit (created_at)`,
	)
}
