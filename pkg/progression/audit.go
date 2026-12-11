package progression

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// AuditEntry is one state-changing admin action.
type AuditEntry struct {
	ID        int64           `json:"id"`
	CreatedAt time.Time       `json:"createdAt"`
	Actor     string          `json:"actor"`  // operator name (X-Admin-Actor) or "admin"
	Remote    string          `json:"remote"` // client address of the request
	Action    string          `json:"action"` // route-level action name, such as "ban" or "character.restore"
	Target    string          `json:"target"` // character, account or file the action applied to ("" for server-wide actions)
	Params    json.RawMessage `json:"params"` // the validated request parameters as JSON
}

// AuditStore is an append-only admin audit log: entries can be appended and listed, never edited or deleted.
type AuditStore interface {
	// AppendAudit stores e (assigning ID, and CreatedAt when zero) and returns the stored entry.
	AppendAudit(e AuditEntry) (AuditEntry, error)
	// ListAudit returns up to limit entries newest first, skipping offset, plus the total entry count.
	ListAudit(offset, limit int) ([]AuditEntry, int, error)
}

// MaxAuditPage caps the entries one ListAudit call returns.
const MaxAuditPage = 500

func normalizeAudit(e AuditEntry) (AuditEntry, error) {
	e.Action = strings.TrimSpace(e.Action)
	if e.Action == "" {
		return AuditEntry{}, errors.New("progression: audit entry without action")
	}
	e.Actor = strings.TrimSpace(e.Actor)
	if e.Actor == "" {
		e.Actor = "admin"
	}
	if len(e.Params) == 0 {
		e.Params = json.RawMessage("{}")
	}
	if !json.Valid(e.Params) {
		return AuditEntry{}, errors.New("progression: audit params are not valid JSON")
	}
	e.Params = append(json.RawMessage(nil), e.Params...)
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	e.CreatedAt = e.CreatedAt.UTC()
	return e, nil
}

func clampPage(offset, limit int) (int, int) {
	return max(0, offset), min(max(1, limit), MaxAuditPage)
}

// AppendAudit implements AuditStore.
func (m *MemoryStore) AppendAudit(e AuditEntry) (AuditEntry, error) {
	e, err := normalizeAudit(e)
	if err != nil {
		return AuditEntry{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e.ID = int64(len(m.auditLog)) + 1
	m.auditLog = append(m.auditLog, e)
	return e, nil
}

// ListAudit implements AuditStore.
func (m *MemoryStore) ListAudit(offset, limit int) ([]AuditEntry, int, error) {
	offset, limit = clampPage(offset, limit)
	m.mu.RLock()
	defer m.mu.RUnlock()
	total := len(m.auditLog)
	var out []AuditEntry
	for i := total - 1 - offset; i >= 0 && len(out) < limit; i-- {
		out = append(out, m.auditLog[i])
	}
	return out, total, nil
}

var _ AuditStore = (*MemoryStore)(nil)
