package sim

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// MOTD is the server's message of the day and the notes of the running version, each per locale (protocol.LocaleZH, protocol.LocaleEN). It is shown on the login screen (account API) and sent as system chat lines when a character enters the world.
type MOTD struct {
	Text  map[string]string `json:"text"`
	Notes map[string]string `json:"notes"`
	// Version labels the release the notes describe (for example "3.2.0").
	Version   string    `json:"version,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
	UpdatedBy string    `json:"updatedBy,omitempty"`
}

// MOTD limits.
const (
	// MaxMOTDText bounds one locale's message in bytes; it is sent as one chat line, so it must fit protocol.MaxChatLen.
	MaxMOTDText = protocol.MaxChatLen
	// MaxMOTDNotes bounds one locale's version notes in bytes (also one chat line).
	MaxMOTDNotes = protocol.MaxChatLen
	// MaxMOTDVersion bounds the version label.
	MaxMOTDVersion = 32
)

// motdSettingName is the SettingsStore key of the persisted MOTD.
const motdSettingName = "motd"

// MOTDSender is the chat sender of the login message lines.
const MOTDSender = "服务器公告"

// DefaultMOTD is the message a server shows before an operator sets one.
func DefaultMOTD() MOTD {
	return MOTD{
		Text: map[string]string{
			protocol.LocaleZH: "欢迎来到以太大陆！请遵守社区规范；可在社交面板的玩家行或用 /report 举报违规玩家。",
			protocol.LocaleEN: "Welcome to Aether! Please follow the community rules; report a player from their row in the Social panel or with /report.",
		},
		Notes: map[string]string{},
	}
}

// Localized returns the message and version notes for locale, falling back to the other locale when one is missing.
func (m MOTD) Localized(locale string) (text, notes string) {
	locale = protocol.NormalizeLocale(locale)
	other := protocol.LocaleEN
	if locale == protocol.LocaleEN {
		other = protocol.LocaleZH
	}
	pick := func(set map[string]string) string {
		if v := strings.TrimSpace(set[locale]); v != "" {
			return v
		}
		return strings.TrimSpace(set[other])
	}
	return pick(m.Text), pick(m.Notes)
}

// ChatLines returns the system chat lines a character entering the world with locale receives: the message, then the version notes when there are any.
func (m MOTD) ChatLines(locale string) []protocol.ChatMessage {
	text, notes := m.Localized(locale)
	var out []protocol.ChatMessage
	if text != "" {
		out = append(out, protocol.ChatMessage{Sender: MOTDSender, Text: text, System: true})
	}
	if notes != "" {
		label := "版本说明"
		if protocol.NormalizeLocale(locale) == protocol.LocaleEN {
			label = "Release notes"
		}
		if m.Version != "" {
			label += " " + m.Version
		}
		out = append(out, protocol.ChatMessage{Sender: MOTDSender, Text: clampUTF8(label+"："+notes, protocol.MaxChatLen), System: true})
	}
	return out
}

// Validate normalizes m's locale keys and checks every field's size; it refuses unknown locales and a message without any text.
func (m *MOTD) Validate() error {
	norm := func(field string, in map[string]string, limit int) (map[string]string, error) {
		out := make(map[string]string, len(in))
		for k, v := range in {
			key := strings.TrimSpace(k)
			if key != protocol.LocaleZH && key != protocol.LocaleEN {
				return nil, fmt.Errorf("%s: unknown locale %q (use %q or %q)", field, k, protocol.LocaleZH, protocol.LocaleEN)
			}
			v = strings.TrimSpace(v)
			if !utf8.ValidString(v) || len(v) > limit {
				return nil, fmt.Errorf("%s.%s must be valid UTF-8 of at most %d bytes", field, key, limit)
			}
			if v != "" {
				out[key] = v
			}
		}
		return out, nil
	}
	var err error
	if m.Text, err = norm("text", m.Text, MaxMOTDText); err != nil {
		return err
	}
	if m.Notes, err = norm("notes", m.Notes, MaxMOTDNotes); err != nil {
		return err
	}
	m.Version = strings.TrimSpace(m.Version)
	if len(m.Version) > MaxMOTDVersion || !utf8.ValidString(m.Version) {
		return fmt.Errorf("version must be at most %d bytes", MaxMOTDVersion)
	}
	if len(m.Text) == 0 {
		return errors.New("text needs a message in at least one locale")
	}
	return nil
}

// ParseMOTD decodes a MOTD from JSON (the -motd-file format: {"text":{"zh-CN":"…","en":"…"},"notes":{…},"version":"…"}) and validates it.
func ParseMOTD(raw []byte) (MOTD, error) {
	var m MOTD
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return MOTD{}, fmt.Errorf("motd: %w", err)
	}
	if err := m.Validate(); err != nil {
		return MOTD{}, fmt.Errorf("motd: %w", err)
	}
	return m, nil
}

func cloneMOTD(m MOTD) MOTD {
	out := m
	out.Text = make(map[string]string, len(m.Text))
	for k, v := range m.Text {
		out.Text[k] = v
	}
	out.Notes = make(map[string]string, len(m.Notes))
	for k, v := range m.Notes {
		out.Notes[k] = v
	}
	return out
}

// MOTD returns the message of the day in force.
func (h *LiveOpsHub) MOTD() MOTD {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.motd.Text == nil {
		return DefaultMOTD()
	}
	return cloneMOTD(h.motd)
}

// SetMOTD validates m, stamps it with the time and actor, persists it to the attached settings store (synchronously, so an operator learns about a failed write) and makes it the message every later login receives; no restart is needed.
func (h *LiveOpsHub) SetMOTD(m MOTD, actor string) (MOTD, error) {
	if err := m.Validate(); err != nil {
		return MOTD{}, err
	}
	m = cloneMOTD(m)
	h.mu.Lock()
	m.UpdatedAt = h.clock().UTC()
	m.UpdatedBy = strings.TrimSpace(actor)
	store := h.settings
	h.mu.Unlock()
	if store != nil {
		raw, err := json.Marshal(m)
		if err != nil {
			return MOTD{}, err
		}
		if err := store.SaveSetting(motdSettingName, raw); err != nil {
			return MOTD{}, fmt.Errorf("persist motd: %w", err)
		}
	}
	h.mu.Lock()
	h.motd = m
	h.mu.Unlock()
	return cloneMOTD(m), nil
}

// AttachSettingsStore loads the persisted MOTD (if any) from store and persists every later SetMOTD there.
func (h *LiveOpsHub) AttachSettingsStore(store progression.SettingsStore) error {
	if store == nil {
		return nil
	}
	raw, found, err := store.LoadSetting(motdSettingName)
	if err != nil {
		return fmt.Errorf("load motd: %w", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.settings = store
	if !found {
		return nil
	}
	var m MOTD
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("decode stored motd: %w", err)
	}
	if err := m.Validate(); err != nil {
		return fmt.Errorf("stored motd: %w", err)
	}
	h.motd = m
	return nil
}
