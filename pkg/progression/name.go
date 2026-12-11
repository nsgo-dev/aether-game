package progression

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// CanonicalName returns the single identity key for a character name: surrounding whitespace trimmed, lower-cased, and Unicode NFC-normalized. Every identity comparison (auth tokens, online name locks, bans, GM whitelist) and every Store key must use it, while the profile keeps the original display name.
func CanonicalName(name string) string {
	return norm.NFC.String(strings.ToLower(strings.TrimSpace(name)))
}
