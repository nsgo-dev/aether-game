//go:build !js

package progression

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

func unixNanoOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UTC().UnixNano()
}

func timeFromUnixNano(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(0, v).UTC()
}

// CreateAccount implements AccountStore.
func (s *SQLStore) CreateAccount(acct Account) error {
	key := CanonicalAccountName(acct.Name)
	if key == "" {
		return errors.New("progression: empty account name")
	}
	created := acct.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	res, err := s.db.Exec(s.dialect.rebind(`INSERT INTO accounts (name, password_hash, created_at) VALUES (?, ?, ?) ON CONFLICT(name) DO NOTHING`), key, acct.PasswordHash, created.UTC().UnixNano())
	if err != nil {
		return fmt.Errorf("progression: create account %q: %w", key, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("progression: create account %q: %w", key, err)
	}
	if n == 0 {
		return ErrAccountExists
	}
	return nil
}

// LoadAccount implements AccountStore.
func (s *SQLStore) LoadAccount(name string) (Account, bool, error) {
	key := CanonicalAccountName(name)
	var (
		acct    Account
		created int64
	)
	err := s.db.QueryRow(s.dialect.rebind(`SELECT name, password_hash, created_at, token_gen FROM accounts WHERE name = ?`), key).Scan(&acct.Name, &acct.PasswordHash, &created, &acct.TokenGen)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, false, nil
	}
	if err != nil {
		return Account{}, false, fmt.Errorf("progression: load account %q: %w", key, err)
	}
	acct.CreatedAt = timeFromUnixNano(created)
	rows, err := s.db.Query(s.dialect.rebind(`SELECT char_name FROM account_characters WHERE account = ? ORDER BY char_name ASC`), key)
	if err != nil {
		return Account{}, false, fmt.Errorf("progression: list characters of %q: %w", key, err)
	}
	defer rows.Close()
	for rows.Next() {
		var char string
		if err := rows.Scan(&char); err != nil {
			return Account{}, false, fmt.Errorf("progression: scan character of %q: %w", key, err)
		}
		acct.Characters = append(acct.Characters, char)
	}
	if err := rows.Err(); err != nil {
		return Account{}, false, fmt.Errorf("progression: list characters of %q: %w", key, err)
	}
	return acct, true, nil
}

// BindCharacter implements AccountStore. The character name is the primary key, so two accounts racing for one name cannot both win.
func (s *SQLStore) BindCharacter(account, character string, at time.Time) error {
	acctKey := CanonicalAccountName(account)
	charKey := CanonicalName(character)
	if charKey == "" {
		return errors.New("progression: empty character name")
	}
	var exists int
	err := s.db.QueryRow(s.dialect.rebind(`SELECT 1 FROM accounts WHERE name = ?`), acctKey).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAccountNotFound
	}
	if err != nil {
		return fmt.Errorf("progression: bind %q: %w", charKey, err)
	}
	if at.IsZero() {
		at = time.Now()
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO account_characters (char_name, account, created_at) VALUES (?, ?, ?) ON CONFLICT(char_name) DO NOTHING`), charKey, acctKey, at.UTC().UnixNano()); err != nil {
		return fmt.Errorf("progression: bind %q: %w", charKey, err)
	}
	owner, ok, err := s.CharacterOwner(charKey)
	if err != nil {
		return err
	}
	if !ok || owner != acctKey {
		return ErrCharacterTaken
	}
	return nil
}

// UnbindCharacter implements AccountStore.
func (s *SQLStore) UnbindCharacter(account, character string) error {
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM account_characters WHERE char_name = ? AND account = ?`), CanonicalName(character), CanonicalAccountName(account)); err != nil {
		return fmt.Errorf("progression: unbind %q: %w", character, err)
	}
	return nil
}

// CharacterOwner implements AccountStore.
func (s *SQLStore) CharacterOwner(character string) (string, bool, error) {
	var owner string
	err := s.db.QueryRow(s.dialect.rebind(`SELECT account FROM account_characters WHERE char_name = ?`), CanonicalName(character)).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("progression: owner of %q: %w", character, err)
	}
	return owner, true, nil
}

// ChangePasswordHash implements CredentialStore: the new hash and the incremented token generation are written by one UPDATE, so no session survives a password change half-applied.
func (s *SQLStore) ChangePasswordHash(account, hash string) (int64, error) {
	key := CanonicalAccountName(account)
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("progression: change password of %q: %w", key, err)
	}
	res, err := tx.Exec(s.dialect.rebind(`UPDATE accounts SET password_hash = ?, token_gen = token_gen + 1 WHERE name = ?`), hash, key)
	if err != nil {
		_ = tx.Rollback()
		return 0, fmt.Errorf("progression: change password of %q: %w", key, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		_ = tx.Rollback()
		if err != nil {
			return 0, fmt.Errorf("progression: change password of %q: %w", key, err)
		}
		return 0, ErrAccountNotFound
	}
	var gen int64
	if err := tx.QueryRow(s.dialect.rebind(`SELECT token_gen FROM accounts WHERE name = ?`), key).Scan(&gen); err != nil {
		_ = tx.Rollback()
		return 0, fmt.Errorf("progression: change password of %q: %w", key, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("progression: change password of %q: %w", key, err)
	}
	return gen, nil
}

// TrashCharacter implements CharacterTrash.
func (s *SQLStore) TrashCharacter(d DeletedCharacter) error {
	key := CanonicalName(d.Name)
	if key == "" {
		return errors.New("progression: empty character name")
	}
	payload := []byte("{}")
	if d.HasSave {
		raw, err := json.Marshal(&d.Snapshot)
		if err != nil {
			return fmt.Errorf("progression: encode deleted %q: %w", key, err)
		}
		payload = raw
	}
	hasSave := 0
	if d.HasSave {
		hasSave = 1
	}
	at := d.DeletedAt
	if at.IsZero() {
		at = time.Now()
	}
	_, err := s.db.Exec(s.dialect.rebind(`
INSERT INTO deleted_characters (char_name, account, display, deleted_at, has_save, payload)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(char_name) DO UPDATE SET
	account = excluded.account,
	display = excluded.display,
	deleted_at = excluded.deleted_at,
	has_save = excluded.has_save,
	payload = excluded.payload`), key, CanonicalAccountName(d.Account), strings.TrimSpace(d.Name), at.UTC().UnixNano(), hasSave, string(payload))
	if err != nil {
		return fmt.Errorf("progression: trash %q: %w", key, err)
	}
	return nil
}

const trashColumns = `display, account, deleted_at, has_save, payload`

func scanTrashed(scan func(dest ...any) error) (DeletedCharacter, error) {
	var (
		d       DeletedCharacter
		at      int64
		hasSave int
		payload string
	)
	if err := scan(&d.Name, &d.Account, &at, &hasSave, &payload); err != nil {
		return DeletedCharacter{}, err
	}
	d.DeletedAt = timeFromUnixNano(at)
	d.HasSave = hasSave != 0
	if d.HasSave {
		if err := json.Unmarshal([]byte(payload), &d.Snapshot); err != nil {
			return DeletedCharacter{}, fmt.Errorf("decode deleted %q: %w", d.Name, err)
		}
	}
	return d, nil
}

// TrashedCharacter implements CharacterTrash.
func (s *SQLStore) TrashedCharacter(name string) (DeletedCharacter, bool, error) {
	row := s.db.QueryRow(s.dialect.rebind(`SELECT `+trashColumns+` FROM deleted_characters WHERE char_name = ?`), CanonicalName(name))
	d, err := scanTrashed(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return DeletedCharacter{}, false, nil
	}
	if err != nil {
		return DeletedCharacter{}, false, fmt.Errorf("progression: load deleted %q: %w", name, err)
	}
	return d, true, nil
}

// TrashedCharacters implements CharacterTrash.
func (s *SQLStore) TrashedCharacters(account string) ([]DeletedCharacter, error) {
	return s.queryTrashed(`SELECT `+trashColumns+` FROM deleted_characters WHERE account = ? ORDER BY deleted_at ASC, char_name ASC`, CanonicalAccountName(account))
}

// TrashedBefore implements CharacterTrash.
func (s *SQLStore) TrashedBefore(t time.Time) ([]DeletedCharacter, error) {
	return s.queryTrashed(`SELECT `+trashColumns+` FROM deleted_characters WHERE deleted_at < ? ORDER BY deleted_at ASC, char_name ASC`, t.UTC().UnixNano())
}

func (s *SQLStore) queryTrashed(query string, arg any) ([]DeletedCharacter, error) {
	rows, err := s.db.Query(s.dialect.rebind(query), arg)
	if err != nil {
		return nil, fmt.Errorf("progression: list deleted characters: %w", err)
	}
	defer rows.Close()
	var out []DeletedCharacter
	for rows.Next() {
		d, err := scanTrashed(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("progression: list deleted characters: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("progression: list deleted characters: %w", err)
	}
	return out, nil
}

// RemoveTrashed implements CharacterTrash.
func (s *SQLStore) RemoveTrashed(name string) error {
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM deleted_characters WHERE char_name = ?`), CanonicalName(name)); err != nil {
		return fmt.Errorf("progression: remove deleted %q: %w", name, err)
	}
	return nil
}

// auditLockSQL returns the statement that serializes audit id allocation for dialect, or "" when the transaction already does. SQLite opens write transactions with _txlock=immediate, which takes the database write lock before MAX(id) is read. PostgreSQL's default READ COMMITTED lets two transactions read the same MAX(id), so the table is locked in a mode that conflicts with itself (other appends wait) but not with readers.
func auditLockSQL(d SQLDialect) string {
	if d == DialectPostgres {
		return `LOCK TABLE admin_audit IN SHARE ROW EXCLUSIVE MODE`
	}
	return ""
}

// AppendAudit implements AuditStore. The id is allocated inside the insert transaction under auditLockSQL, so concurrent appends never share one.
func (s *SQLStore) AppendAudit(e AuditEntry) (AuditEntry, error) {
	e, err := normalizeAudit(e)
	if err != nil {
		return AuditEntry{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return AuditEntry{}, fmt.Errorf("progression: append audit: %w", err)
	}
	if lock := auditLockSQL(s.dialect); lock != "" {
		if _, err := tx.Exec(lock); err != nil {
			_ = tx.Rollback()
			return AuditEntry{}, fmt.Errorf("progression: append audit: lock: %w", err)
		}
	}
	var maxID sql.NullInt64
	if err := tx.QueryRow(`SELECT MAX(id) FROM admin_audit`).Scan(&maxID); err != nil {
		_ = tx.Rollback()
		return AuditEntry{}, fmt.Errorf("progression: append audit: %w", err)
	}
	e.ID = maxID.Int64 + 1
	if _, err := tx.Exec(s.dialect.rebind(`INSERT INTO admin_audit (id, created_at, actor, remote, action, target, params) VALUES (?, ?, ?, ?, ?, ?, ?)`),
		e.ID, e.CreatedAt.UnixNano(), e.Actor, e.Remote, e.Action, e.Target, string(e.Params)); err != nil {
		_ = tx.Rollback()
		return AuditEntry{}, fmt.Errorf("progression: append audit: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return AuditEntry{}, fmt.Errorf("progression: append audit: %w", err)
	}
	return e, nil
}

// ListAudit implements AuditStore.
func (s *SQLStore) ListAudit(offset, limit int) ([]AuditEntry, int, error) {
	offset, limit = clampPage(offset, limit)
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM admin_audit`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("progression: count audit: %w", err)
	}
	rows, err := s.db.Query(s.dialect.rebind(`SELECT id, created_at, actor, remote, action, target, params FROM admin_audit ORDER BY id DESC LIMIT ? OFFSET ?`), limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("progression: list audit: %w", err)
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var (
			e      AuditEntry
			at     int64
			params string
		)
		if err := rows.Scan(&e.ID, &at, &e.Actor, &e.Remote, &e.Action, &e.Target, &params); err != nil {
			return nil, 0, fmt.Errorf("progression: scan audit: %w", err)
		}
		e.CreatedAt = timeFromUnixNano(at)
		e.Params = json.RawMessage(params)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("progression: list audit: %w", err)
	}
	return out, total, nil
}

// SaveSanction implements SanctionStore.
func (s *SQLStore) SaveSanction(sn Sanction) error {
	key := CanonicalName(sn.Target)
	if key == "" {
		return errors.New("progression: empty sanction target")
	}
	created := sn.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	_, err := s.db.Exec(s.dialect.rebind(`
INSERT INTO sanctions (target, kind, display, reason, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(target, kind) DO UPDATE SET
	display = excluded.display,
	reason = excluded.reason,
	created_at = excluded.created_at,
	expires_at = excluded.expires_at`), key, int(sn.Kind), strings.TrimSpace(sn.Target), sn.Reason, created.UTC().UnixNano(), unixNanoOrZero(sn.ExpiresAt))
	if err != nil {
		return fmt.Errorf("progression: save sanction %q: %w", key, err)
	}
	return nil
}

// DeleteSanction implements SanctionStore.
func (s *SQLStore) DeleteSanction(target string, kind uint8) error {
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM sanctions WHERE target = ? AND kind = ?`), CanonicalName(target), int(kind)); err != nil {
		return fmt.Errorf("progression: delete sanction %q: %w", target, err)
	}
	return nil
}

// ListSanctions implements SanctionStore.
func (s *SQLStore) ListSanctions() ([]Sanction, error) {
	rows, err := s.db.Query(`SELECT display, kind, reason, created_at, expires_at FROM sanctions ORDER BY kind ASC, target ASC`)
	if err != nil {
		return nil, fmt.Errorf("progression: list sanctions: %w", err)
	}
	defer rows.Close()
	var out []Sanction
	for rows.Next() {
		var (
			sn               Sanction
			kind             int
			created, expires int64
		)
		if err := rows.Scan(&sn.Target, &kind, &sn.Reason, &created, &expires); err != nil {
			return nil, fmt.Errorf("progression: scan sanction: %w", err)
		}
		sn.Kind = uint8(kind)
		sn.CreatedAt = timeFromUnixNano(created)
		sn.ExpiresAt = timeFromUnixNano(expires)
		out = append(out, sn)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("progression: list sanctions: %w", err)
	}
	return out, nil
}

// Ping implements Pinger by round-tripping a trivial query, which also catches a database that accepts connections but cannot serve reads.
func (s *SQLStore) Ping(ctx context.Context) error {
	var one int
	if err := s.db.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
		return fmt.Errorf("progression: ping %s: %w", s.dialect, err)
	}
	return nil
}

var (
	_ AccountStore    = (*SQLStore)(nil)
	_ SanctionStore   = (*SQLStore)(nil)
	_ Pinger          = (*SQLStore)(nil)
	_ CredentialStore = (*SQLStore)(nil)
	_ CharacterTrash  = (*SQLStore)(nil)
	_ AuditStore      = (*SQLStore)(nil)
)
