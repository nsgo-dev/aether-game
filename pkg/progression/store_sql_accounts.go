//go:build !js

package progression

import (
	"context"
	"database/sql"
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
	err := s.db.QueryRow(s.dialect.rebind(`SELECT name, password_hash, created_at FROM accounts WHERE name = ?`), key).Scan(&acct.Name, &acct.PasswordHash, &created)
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
	_ AccountStore  = (*SQLStore)(nil)
	_ SanctionStore = (*SQLStore)(nil)
	_ Pinger        = (*SQLStore)(nil)
)
