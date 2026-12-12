//go:build !js

package progression

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

func (s *SQLStore) listPayloads(query string, each func(raw []byte) error) error {
	rows, err := s.db.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if err := each(raw); err != nil {
			return err
		}
	}
	return rows.Err()
}

// SaveGuild implements SocialStore.
func (s *SQLStore) SaveGuild(g GuildRecord) error {
	key := g.Key()
	if key == "" {
		return errors.New("progression: empty guild name")
	}
	raw, err := json.Marshal(g)
	if err != nil {
		return fmt.Errorf("progression: encode guild %q: %w", key, err)
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO guilds (name, updated_at, payload) VALUES (?, ?, ?)
ON CONFLICT(name) DO UPDATE SET updated_at = excluded.updated_at, payload = excluded.payload`), key, time.Now().UTC().UnixNano(), string(raw)); err != nil {
		return fmt.Errorf("progression: save guild %q: %w", key, err)
	}
	return nil
}

// DeleteGuild implements SocialStore.
func (s *SQLStore) DeleteGuild(name string) error {
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM guilds WHERE name = ?`), CanonicalName(name)); err != nil {
		return fmt.Errorf("progression: delete guild %q: %w", name, err)
	}
	return nil
}

// ListGuilds implements SocialStore.
func (s *SQLStore) ListGuilds() ([]GuildRecord, error) {
	var out []GuildRecord
	err := s.listPayloads(`SELECT payload FROM guilds ORDER BY name ASC`, func(raw []byte) error {
		var g GuildRecord
		if err := json.Unmarshal(raw, &g); err != nil {
			return err
		}
		if strings.TrimSpace(g.Name) != "" {
			out = append(out, g)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("progression: list guilds: %w", err)
	}
	return out, nil
}

// SaveAuction implements SocialStore.
func (s *SQLStore) SaveAuction(a AuctionListing) error {
	raw, err := json.Marshal(a)
	if err != nil {
		return fmt.Errorf("progression: encode auction %d: %w", a.ID, err)
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO auctions (id, seller, expires_at, payload) VALUES (?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET seller = excluded.seller, expires_at = excluded.expires_at, payload = excluded.payload`), int64(a.ID), CanonicalName(a.Seller), a.ExpiresAt, string(raw)); err != nil {
		return fmt.Errorf("progression: save auction %d: %w", a.ID, err)
	}
	return nil
}

// DeleteAuction implements SocialStore.
func (s *SQLStore) DeleteAuction(id uint32) error {
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM auctions WHERE id = ?`), int64(id)); err != nil {
		return fmt.Errorf("progression: delete auction %d: %w", id, err)
	}
	return nil
}

// ListAuctions implements SocialStore.
func (s *SQLStore) ListAuctions() ([]AuctionListing, error) {
	var out []AuctionListing
	err := s.listPayloads(`SELECT payload FROM auctions ORDER BY id ASC`, func(raw []byte) error {
		var a AuctionListing
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		out = append(out, a)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("progression: list auctions: %w", err)
	}
	return out, nil
}

// SaveAuctionLetter implements SocialStore.
func (s *SQLStore) SaveAuctionLetter(l AuctionLetter) error {
	raw, err := json.Marshal(l)
	if err != nil {
		return fmt.Errorf("progression: encode auction letter %d: %w", l.ID, err)
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO auction_letters (id, recipient, payload) VALUES (?, ?, ?)
ON CONFLICT(id) DO UPDATE SET recipient = excluded.recipient, payload = excluded.payload`), int64(l.ID), CanonicalName(l.Recipient), string(raw)); err != nil {
		return fmt.Errorf("progression: save auction letter %d: %w", l.ID, err)
	}
	return nil
}

// DeleteAuctionLetter implements SocialStore.
func (s *SQLStore) DeleteAuctionLetter(id uint64) error {
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM auction_letters WHERE id = ?`), int64(id)); err != nil {
		return fmt.Errorf("progression: delete auction letter %d: %w", id, err)
	}
	return nil
}

// ListAuctionLetters implements SocialStore.
func (s *SQLStore) ListAuctionLetters() ([]AuctionLetter, error) {
	var out []AuctionLetter
	err := s.listPayloads(`SELECT payload FROM auction_letters ORDER BY id ASC`, func(raw []byte) error {
		var l AuctionLetter
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		out = append(out, l)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("progression: list auction letters: %w", err)
	}
	return out, nil
}

// SaveFriendLink implements SocialStore.
func (s *SQLStore) SaveFriendLink(l FriendLink) error {
	from, to := l.FromKey(), l.ToKey()
	if from == "" || to == "" {
		return errors.New("progression: friend link needs two names")
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return fmt.Errorf("progression: encode friend link: %w", err)
	}
	accepted := 0
	if l.Accepted {
		accepted = 1
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO friend_links (from_name, to_name, accepted, created_at, payload) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(from_name, to_name) DO UPDATE SET accepted = excluded.accepted, payload = excluded.payload`), from, to, accepted, l.CreatedAt, string(raw)); err != nil {
		return fmt.Errorf("progression: save friend link %q->%q: %w", from, to, err)
	}
	return nil
}

// DeleteFriendLink implements SocialStore.
func (s *SQLStore) DeleteFriendLink(from, to string) error {
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM friend_links WHERE from_name = ? AND to_name = ?`), CanonicalName(from), CanonicalName(to)); err != nil {
		return fmt.Errorf("progression: delete friend link: %w", err)
	}
	return nil
}

// ListFriendLinks implements SocialStore.
func (s *SQLStore) ListFriendLinks() ([]FriendLink, error) {
	var out []FriendLink
	err := s.listPayloads(`SELECT payload FROM friend_links ORDER BY from_name ASC, to_name ASC`, func(raw []byte) error {
		var l FriendLink
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		out = append(out, l)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("progression: list friend links: %w", err)
	}
	return out, nil
}

// SaveSocialPending implements SocialStore.
func (s *SQLStore) SaveSocialPending(p SocialPending) error {
	if p.Kind == "" || p.Target == "" {
		return errors.New("progression: social pending row needs a kind and a target")
	}
	payload := p.Payload
	if len(payload) == 0 {
		payload = json.RawMessage("null")
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO social_pending (kind, target, created_at, payload) VALUES (?, ?, ?, ?)
ON CONFLICT(kind, target) DO UPDATE SET created_at = excluded.created_at, payload = excluded.payload`), p.Kind, p.Target, p.CreatedAt, string(payload)); err != nil {
		return fmt.Errorf("progression: save social pending %s/%q: %w", p.Kind, p.Target, err)
	}
	return nil
}

// DeleteSocialPending implements SocialStore.
func (s *SQLStore) DeleteSocialPending(kind, target string) error {
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM social_pending WHERE kind = ? AND target = ?`), kind, target); err != nil {
		return fmt.Errorf("progression: delete social pending %s/%q: %w", kind, target, err)
	}
	return nil
}

// ListSocialPending implements SocialStore.
func (s *SQLStore) ListSocialPending() ([]SocialPending, error) {
	rows, err := s.db.Query(`SELECT kind, target, created_at, payload FROM social_pending ORDER BY kind ASC, target ASC`)
	if err != nil {
		return nil, fmt.Errorf("progression: list social pending: %w", err)
	}
	defer rows.Close()
	var out []SocialPending
	for rows.Next() {
		var p SocialPending
		var raw []byte
		if err := rows.Scan(&p.Kind, &p.Target, &p.CreatedAt, &raw); err != nil {
			return nil, fmt.Errorf("progression: list social pending: %w", err)
		}
		p.Payload = json.RawMessage(raw)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("progression: list social pending: %w", err)
	}
	return out, nil
}

var _ SocialStore = (*SQLStore)(nil)

// NameKeyOwner implements NameKeyStore.
func (s *SQLStore) NameKeyOwner(key string) (string, bool, error) {
	var owner string
	err := s.db.QueryRow(s.dialect.rebind(`SELECT char_name FROM character_name_keys WHERE name_key = ?`), key).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("progression: name key %q: %w", key, err)
	}
	return owner, true, nil
}

// ClaimNameKey implements NameKeyStore.
func (s *SQLStore) ClaimNameKey(key, character string) error {
	if key == "" {
		return errors.New("progression: empty name key")
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO character_name_keys (name_key, char_name, created_at) VALUES (?, ?, ?)
ON CONFLICT(name_key) DO UPDATE SET char_name = excluded.char_name, created_at = excluded.created_at`), key, character, time.Now().UTC().UnixNano()); err != nil {
		return fmt.Errorf("progression: claim name key %q: %w", key, err)
	}
	return nil
}

// ReleaseNameKey implements NameKeyStore.
func (s *SQLStore) ReleaseNameKey(key, character string) error {
	owner, ok, err := s.NameKeyOwner(key)
	if err != nil || !ok || CanonicalName(owner) != CanonicalName(character) {
		return err
	}
	if _, err := s.db.Exec(s.dialect.rebind(`DELETE FROM character_name_keys WHERE name_key = ?`), key); err != nil {
		return fmt.Errorf("progression: release name key %q: %w", key, err)
	}
	return nil
}

var _ NameKeyStore = (*SQLStore)(nil)

// maxReportPage caps one ListReports page.
const maxReportPage = 10_000

// SaveReport implements ReportStore.
func (s *SQLStore) SaveReport(r ReportRecord) error {
	if r.ID == 0 {
		return errors.New("progression: report without an ID")
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("progression: encode report %d: %w", r.ID, err)
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO player_reports (id, created_at, reporter, target, status, payload) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET status = excluded.status, payload = excluded.payload`), int64(r.ID), r.CreatedAt.UTC().UnixNano(), CanonicalName(r.Reporter), CanonicalName(r.Target), r.Status, string(raw)); err != nil {
		return fmt.Errorf("progression: save report %d: %w", r.ID, err)
	}
	return nil
}

// ListReports implements ReportStore. The status filter runs in the query, before paging, so a filtered page is never emptied by reports of another status.
func (s *SQLStore) ListReports(status string, offset, limit int) ([]ReportRecord, int, error) {
	offset, limit = max(0, offset), min(max(1, limit), maxReportPage)
	where, args := "", []any{}
	if status != "" {
		where, args = ` WHERE status = ?`, append(args, status)
	}
	var total int
	if err := s.db.QueryRow(s.dialect.rebind(`SELECT COUNT(*) FROM player_reports`+where), args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("progression: count reports: %w", err)
	}
	rows, err := s.db.Query(s.dialect.rebind(`SELECT payload FROM player_reports`+where+` ORDER BY id DESC LIMIT ? OFFSET ?`), append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("progression: list reports: %w", err)
	}
	defer rows.Close()
	var out []ReportRecord
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, 0, fmt.Errorf("progression: list reports: %w", err)
		}
		var r ReportRecord
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, 0, fmt.Errorf("progression: decode report: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("progression: list reports: %w", err)
	}
	return out, total, nil
}

// LoadReport implements ReportStore.
func (s *SQLStore) LoadReport(id uint32) (ReportRecord, bool, error) {
	var raw []byte
	err := s.db.QueryRow(s.dialect.rebind(`SELECT payload FROM player_reports WHERE id = ?`), int64(id)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ReportRecord{}, false, nil
	}
	if err != nil {
		return ReportRecord{}, false, fmt.Errorf("progression: load report %d: %w", id, err)
	}
	var r ReportRecord
	if err := json.Unmarshal(raw, &r); err != nil {
		return ReportRecord{}, false, fmt.Errorf("progression: decode report %d: %w", id, err)
	}
	return r, true, nil
}

var _ ReportStore = (*SQLStore)(nil)

// LoadSetting implements SettingsStore.
func (s *SQLStore) LoadSetting(name string) ([]byte, bool, error) {
	var v string
	err := s.db.QueryRow(s.dialect.rebind(`SELECT value FROM server_settings WHERE name = ?`), name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("progression: load setting %q: %w", name, err)
	}
	return []byte(v), true, nil
}

// SaveSetting implements SettingsStore.
func (s *SQLStore) SaveSetting(name string, value []byte) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("progression: empty setting name")
	}
	if _, err := s.db.Exec(s.dialect.rebind(`INSERT INTO server_settings (name, updated_at, value) VALUES (?, ?, ?)
ON CONFLICT(name) DO UPDATE SET updated_at = excluded.updated_at, value = excluded.value`), name, time.Now().UTC().UnixNano(), string(value)); err != nil {
		return fmt.Errorf("progression: save setting %q: %w", name, err)
	}
	return nil
}

var _ SettingsStore = (*SQLStore)(nil)
