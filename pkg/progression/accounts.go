package progression

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Account is a login identity. Character names are bound to at most one account; a join token is only ever issued for characters the requesting account owns.
type Account struct {
	Name         string    // canonical account name (see CanonicalAccountName)
	PasswordHash string    // bcrypt hash
	CreatedAt    time.Time // creation time (UTC)
	Characters   []string  // canonical character names bound to the account, sorted
	// TokenGen is the account's session token generation. Every password change increments it, and session and join tokens signed for another generation are rejected, which revokes every token issued before the change.
	TokenGen int64
}

// CredentialStore is implemented by account stores that can change an account's password.
type CredentialStore interface {
	// ChangePasswordHash replaces the account's password hash and increments its TokenGen in one write, returning the new generation. It fails with ErrAccountNotFound for an unknown account.
	ChangePasswordHash(account, hash string) (int64, error)
}

// DeletedCharacter is a soft-deleted character: its save, kept until the deletion is purged so the owner (or an operator) can restore it.
type DeletedCharacter struct {
	Name      string          // display name of the character
	Account   string          // canonical account that deleted it
	DeletedAt time.Time       // when it was deleted (UTC)
	HasSave   bool            // false when the character never reached the store (Snapshot is empty)
	Snapshot  ProfileSnapshot // the save as it was at deletion
}

// CharacterDeletionRetention is how long a soft-deleted character can be restored before its save is purged.
const CharacterDeletionRetention = 7 * 24 * time.Hour

// PurgeAt is when d stops being restorable.
func (d DeletedCharacter) PurgeAt() time.Time { return d.DeletedAt.Add(CharacterDeletionRetention) }

// CharacterTrash keeps soft-deleted character saves.
type CharacterTrash interface {
	// TrashCharacter stores d, replacing an earlier record for the same canonical name.
	TrashCharacter(d DeletedCharacter) error
	// TrashedCharacter returns the record for a character name.
	TrashedCharacter(name string) (DeletedCharacter, bool, error)
	// TrashedCharacters lists the records an account deleted, oldest first.
	TrashedCharacters(account string) ([]DeletedCharacter, error)
	// TrashedBefore lists every record deleted strictly before t, oldest first.
	TrashedBefore(t time.Time) ([]DeletedCharacter, error)
	// RemoveTrashed drops the record for a character name; removing a missing record is not an error.
	RemoveTrashed(name string) error
}

// Sanction is a persisted ban (Kind 0) or chat mute (Kind 1) against a character name.
type Sanction struct {
	Target    string // display name as entered by the moderator; keyed by CanonicalName
	Kind      uint8  // 0 = ban, 1 = mute
	Reason    string
	CreatedAt time.Time
	ExpiresAt time.Time // zero means permanent
}

// Active reports whether s is still in force at now.
func (s Sanction) Active(now time.Time) bool {
	return s.ExpiresAt.IsZero() || now.Before(s.ExpiresAt)
}

var (
	// ErrAccountExists is returned by CreateAccount when the canonical account name is already registered.
	ErrAccountExists = errors.New("progression: account already exists")
	// ErrCharacterTaken is returned by BindCharacter when another account already owns the character name.
	ErrCharacterTaken = errors.New("progression: character name is owned by another account")
	// ErrAccountNotFound is returned when an operation names an account that does not exist.
	ErrAccountNotFound = errors.New("progression: account not found")
)

// AccountStore persists accounts and the character names they own.
type AccountStore interface {
	// CreateAccount registers acct, failing with ErrAccountExists when the canonical name is taken.
	CreateAccount(acct Account) error
	// LoadAccount returns the account and the characters it owns.
	LoadAccount(name string) (Account, bool, error)
	// BindCharacter makes account the owner of character. Binding a character the account already owns is a no-op; a character owned by someone else fails with ErrCharacterTaken.
	BindCharacter(account, character string, at time.Time) error
	// UnbindCharacter releases character if account owns it.
	UnbindCharacter(account, character string) error
	// CharacterOwner returns the canonical account name owning character.
	CharacterOwner(character string) (string, bool, error)
}

// SanctionStore persists bans and mutes so they survive a server restart.
type SanctionStore interface {
	SaveSanction(s Sanction) error
	DeleteSanction(target string, kind uint8) error
	ListSanctions() ([]Sanction, error)
}

// Pinger is implemented by stores that can report whether their backend is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// CanonicalAccountName is the key accounts are stored under: trimmed and lower-cased like character names.
func CanonicalAccountName(name string) string {
	return CanonicalName(name)
}

type memoryAccounts struct {
	accounts  map[string]Account
	owners    map[string]string // canonical character -> canonical account
	sanctions map[sanctionKey]Sanction
	trash     map[string]DeletedCharacter // canonical character -> soft-deleted save
}

type sanctionKey struct {
	target string
	kind   uint8
}

// ext lazily initializes the account and sanction maps; the caller holds m.mu for writing.
func (m *MemoryStore) extLocked() *memoryAccounts {
	if m.ext == nil {
		m.ext = &memoryAccounts{
			accounts:  make(map[string]Account),
			owners:    make(map[string]string),
			sanctions: make(map[sanctionKey]Sanction),
			trash:     make(map[string]DeletedCharacter),
		}
	}
	return m.ext
}

// ChangePasswordHash implements CredentialStore.
func (m *MemoryStore) ChangePasswordHash(account, hash string) (int64, error) {
	key := CanonicalAccountName(account)
	m.mu.Lock()
	defer m.mu.Unlock()
	ext := m.extLocked()
	acct, ok := ext.accounts[key]
	if !ok {
		return 0, ErrAccountNotFound
	}
	acct.PasswordHash = hash
	acct.TokenGen++
	ext.accounts[key] = acct
	return acct.TokenGen, nil
}

// TrashCharacter implements CharacterTrash.
func (m *MemoryStore) TrashCharacter(d DeletedCharacter) error {
	key := CanonicalName(d.Name)
	if key == "" {
		return errors.New("progression: empty character name")
	}
	d.Account = CanonicalAccountName(d.Account)
	d.DeletedAt = d.DeletedAt.UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.extLocked().trash[key] = d
	return nil
}

// TrashedCharacter implements CharacterTrash.
func (m *MemoryStore) TrashedCharacter(name string) (DeletedCharacter, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.extLocked().trash[CanonicalName(name)]
	return d, ok, nil
}

// TrashedCharacters implements CharacterTrash.
func (m *MemoryStore) TrashedCharacters(account string) ([]DeletedCharacter, error) {
	key := CanonicalAccountName(account)
	return m.trashWhere(func(d DeletedCharacter) bool { return d.Account == key }), nil
}

// TrashedBefore implements CharacterTrash.
func (m *MemoryStore) TrashedBefore(t time.Time) ([]DeletedCharacter, error) {
	return m.trashWhere(func(d DeletedCharacter) bool { return d.DeletedAt.Before(t) }), nil
}

func (m *MemoryStore) trashWhere(keep func(DeletedCharacter) bool) []DeletedCharacter {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []DeletedCharacter
	for _, d := range m.extLocked().trash {
		if keep(d) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b DeletedCharacter) int {
		if c := a.DeletedAt.Compare(b.DeletedAt); c != 0 {
			return c
		}
		return strings.Compare(CanonicalName(a.Name), CanonicalName(b.Name))
	})
	return out
}

// RemoveTrashed implements CharacterTrash.
func (m *MemoryStore) RemoveTrashed(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.extLocked().trash, CanonicalName(name))
	return nil
}

// CreateAccount implements AccountStore.
func (m *MemoryStore) CreateAccount(acct Account) error {
	key := CanonicalAccountName(acct.Name)
	if key == "" {
		return errors.New("progression: empty account name")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ext := m.extLocked()
	if _, ok := ext.accounts[key]; ok {
		return ErrAccountExists
	}
	acct.Name = key
	acct.Characters = nil
	ext.accounts[key] = acct
	return nil
}

// LoadAccount implements AccountStore.
func (m *MemoryStore) LoadAccount(name string) (Account, bool, error) {
	key := CanonicalAccountName(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	ext := m.extLocked()
	acct, ok := ext.accounts[key]
	if !ok {
		return Account{}, false, nil
	}
	acct.Characters = nil
	for char, owner := range ext.owners {
		if owner == key {
			acct.Characters = append(acct.Characters, char)
		}
	}
	slices.Sort(acct.Characters)
	return acct, true, nil
}

// BindCharacter implements AccountStore.
func (m *MemoryStore) BindCharacter(account, character string, _ time.Time) error {
	acctKey := CanonicalAccountName(account)
	charKey := CanonicalName(character)
	if charKey == "" {
		return errors.New("progression: empty character name")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ext := m.extLocked()
	if _, ok := ext.accounts[acctKey]; !ok {
		return ErrAccountNotFound
	}
	if owner, ok := ext.owners[charKey]; ok {
		if owner != acctKey {
			return ErrCharacterTaken
		}
		return nil
	}
	ext.owners[charKey] = acctKey
	return nil
}

// UnbindCharacter implements AccountStore.
func (m *MemoryStore) UnbindCharacter(account, character string) error {
	acctKey := CanonicalAccountName(account)
	charKey := CanonicalName(character)
	m.mu.Lock()
	defer m.mu.Unlock()
	ext := m.extLocked()
	if ext.owners[charKey] == acctKey {
		delete(ext.owners, charKey)
	}
	return nil
}

// CharacterOwner implements AccountStore.
func (m *MemoryStore) CharacterOwner(character string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	owner, ok := m.extLocked().owners[CanonicalName(character)]
	return owner, ok, nil
}

// SaveSanction implements SanctionStore.
func (m *MemoryStore) SaveSanction(s Sanction) error {
	key := sanctionKey{target: CanonicalName(s.Target), kind: s.Kind}
	if key.target == "" {
		return errors.New("progression: empty sanction target")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s.Target = strings.TrimSpace(s.Target)
	m.extLocked().sanctions[key] = s
	return nil
}

// DeleteSanction implements SanctionStore.
func (m *MemoryStore) DeleteSanction(target string, kind uint8) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.extLocked().sanctions, sanctionKey{target: CanonicalName(target), kind: kind})
	return nil
}

// ListSanctions implements SanctionStore, ordered by kind then canonical target.
func (m *MemoryStore) ListSanctions() ([]Sanction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Sanction, 0, len(m.extLocked().sanctions))
	for _, s := range m.ext.sanctions {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Sanction) int {
		if a.Kind != b.Kind {
			return int(a.Kind) - int(b.Kind)
		}
		return strings.Compare(CanonicalName(a.Target), CanonicalName(b.Target))
	})
	return out, nil
}

// Ping implements Pinger; an in-memory store is always reachable.
func (m *MemoryStore) Ping(context.Context) error { return nil }

var (
	_ AccountStore    = (*MemoryStore)(nil)
	_ SanctionStore   = (*MemoryStore)(nil)
	_ Pinger          = (*MemoryStore)(nil)
	_ CredentialStore = (*MemoryStore)(nil)
	_ CharacterTrash  = (*MemoryStore)(nil)
)
