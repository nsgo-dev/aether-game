package progression

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"golang.org/x/text/unicode/norm"
)

// CanonicalName returns the single identity key for a character name: surrounding whitespace trimmed, lower-cased, and Unicode NFC-normalized. Every identity comparison (auth tokens, online name locks, bans, GM whitelist) and every Store key must use it, while the profile keeps the original display name.
func CanonicalName(name string) string {
	return norm.NFC.String(strings.ToLower(strings.TrimSpace(name)))
}

// Name rules shared by characters and guilds.
const (
	// MinNameRunes and MaxNameRunes bound new character and guild names, in characters.
	MinNameRunes = 3
	MaxNameRunes = 16
	// MinGuildTagRunes and MaxGuildTagRunes bound guild tags.
	MinGuildTagRunes = 2
	MaxGuildTagRunes = 4
)

// NameError is a name the filter refused; Code is a stable machine-readable reason.
type NameError struct {
	Code    string
	Message string
}

func (e *NameError) Error() string { return e.Message }

// Name refusal codes.
const (
	NameErrLength    = "name_length"
	NameErrScript    = "name_script"
	NameErrReserved  = "name_reserved"
	NameErrProfanity = "name_profanity"
)

// ErrNameTaken is returned when a name's confusable skeleton already belongs to another character or guild.
var ErrNameTaken = errors.New("progression: name already taken")

// NameKey is the uniqueness key of a character or guild name: the confusable skeleton from data/filter.yaml, so names that differ only by case, full-width forms, separators or look-alike characters ("Alice", "ALICE", "AIice", "Ａｌｉｃｅ") are the same name.
func NameKey(name string) string {
	return data.Filter().Skeleton(strings.TrimSpace(name))
}

// allowedNameRune is the allowed script set: CJK ideographs, Hiragana, Katakana, ASCII Latin letters and ASCII digits.
func allowedNameRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	case unicode.Is(unicode.Han, r), unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
		return r != '・' // the Katakana middle dot is punctuation
	}
	return false
}

// validateName applies the shared rules: NFKC normalized and trimmed, MinNameRunes..MaxNameRunes characters, only allowed script characters (plus single inner spaces when spaces is set), at least one letter, not reserved and free of filtered words. It returns the normalized name.
func validateName(raw, what string, spaces bool) (string, error) {
	name := strings.TrimSpace(norm.NFKC.String(raw))
	n := utf8.RuneCountInString(name)
	if n < MinNameRunes || n > MaxNameRunes {
		return "", &NameError{Code: NameErrLength, Message: fmt.Sprintf("%s长度需为 %d-%d 个字符", what, MinNameRunes, MaxNameRunes)}
	}
	letter := false
	prevSpace := false
	for _, r := range name {
		if r == ' ' && spaces {
			if prevSpace {
				return "", &NameError{Code: NameErrScript, Message: what + "不能包含连续空格"}
			}
			prevSpace = true
			continue
		}
		prevSpace = false
		if !allowedNameRune(r) {
			return "", &NameError{Code: NameErrScript, Message: what + "只能使用中文、日文假名、英文字母和数字"}
		}
		if !(r >= '0' && r <= '9') {
			letter = true
		}
	}
	if !letter {
		return "", &NameError{Code: NameErrScript, Message: what + "不能全为数字"}
	}
	f := data.Filter()
	if f.Reserved(name) {
		return "", &NameError{Code: NameErrReserved, Message: fmt.Sprintf("「%s」为保留名称", name)}
	}
	if f.NameHasProfanity(name) {
		return "", &NameError{Code: NameErrProfanity, Message: what + "包含不当用语"}
	}
	return name, nil
}

// ValidateCharacterName checks a new character name: 3 to 16 characters from the allowed script set (CJK, kana, Latin letters, digits), not a reserved name (GM, Admin, NPC names...) and free of filtered words. It returns the normalized name to store.
func ValidateCharacterName(raw string) (string, error) {
	name, err := validateName(raw, "角色名", false)
	if err != nil {
		return "", err
	}
	if len(name) > protocol.MaxNameLen {
		// The wire carries character names in at most protocol.MaxNameLen bytes (10 CJK characters).
		return "", &NameError{Code: NameErrLength, Message: fmt.Sprintf("角色名过长（最多 %d 字节，约 %d 个汉字）", protocol.MaxNameLen, protocol.MaxNameLen/3)}
	}
	return name, nil
}

// ValidateGuildName checks a new guild name like ValidateCharacterName, additionally allowing single spaces between words. It returns the normalized name.
func ValidateGuildName(raw string) (string, error) {
	return validateName(raw, "公会名", true)
}

// ValidateGuildTag checks a guild tag: 2 to 4 allowed characters, filtered like names. An empty tag defaults to the first two characters of name.
func ValidateGuildTag(raw, name string) (string, error) {
	tag := strings.TrimSpace(norm.NFKC.String(raw))
	if tag == "" {
		runes := []rune(strings.ReplaceAll(name, " ", ""))
		tag = string(runes[:min(2, len(runes))])
	}
	n := utf8.RuneCountInString(tag)
	if n < MinGuildTagRunes || n > MaxGuildTagRunes {
		return "", &NameError{Code: NameErrLength, Message: fmt.Sprintf("公会标签长度需为 %d-%d 个字符", MinGuildTagRunes, MaxGuildTagRunes)}
	}
	for _, r := range tag {
		if !allowedNameRune(r) {
			return "", &NameError{Code: NameErrScript, Message: "公会标签只能使用中文、日文假名、英文字母和数字"}
		}
	}
	f := data.Filter()
	if f.NameHasProfanity(tag) || f.Reserved(tag) {
		return "", &NameError{Code: NameErrProfanity, Message: "公会标签包含不当用语或保留名称"}
	}
	return tag, nil
}

// MaskChat masks filtered words in a chat line (see data.WordFilter.Mask).
func MaskChat(text string) string {
	out, _ := data.Filter().Mask(text)
	return out
}

// NameKeyStore is the uniqueness index of character names by NameKey. Stores that implement it let character creation refuse a name that only differs from an existing one by case or look-alike characters.
type NameKeyStore interface {
	// NameKeyOwner returns the character name holding key.
	NameKeyOwner(key string) (character string, ok bool, err error)
	// ClaimNameKey records character as the holder of key, replacing any earlier holder.
	ClaimNameKey(key, character string) error
	// ReleaseNameKey drops key when character holds it.
	ReleaseNameKey(key, character string) error
}

// NameKeyOwner implements NameKeyStore.
func (m *MemoryStore) NameKeyOwner(key string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.socialLocked().nameKeys[key]
	return c, ok, nil
}

// ClaimNameKey implements NameKeyStore.
func (m *MemoryStore) ClaimNameKey(key, character string) error {
	if key == "" {
		return errors.New("progression: empty name key")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.socialLocked().nameKeys[key] = character
	return nil
}

// ReleaseNameKey implements NameKeyStore.
func (m *MemoryStore) ReleaseNameKey(key, character string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.socialLocked()
	if c, ok := s.nameKeys[key]; ok && CanonicalName(c) == CanonicalName(character) {
		delete(s.nameKeys, key)
	}
	return nil
}

var _ NameKeyStore = (*MemoryStore)(nil)
