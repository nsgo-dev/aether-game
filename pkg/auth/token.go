// Package auth implements Aether's account chain: bcrypt password accounts stored in the progression store, HMAC session tokens for the account HTTP API, and the HMAC join tokens the game server checks on MsgJoin. A join token is bound to one canonical character name and is only issued for characters the logged-in account owns.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// DefaultTokenTTL is how long session and join tokens issued by the account service stay valid.
const DefaultTokenTTL = 12 * time.Hour

// SignJoinToken issues an HMAC-SHA256 MsgJoin token, "<exp>.<base64url account>.<hex hmac>", bound to the issuing account, the canonical character name and an expiry unix timestamp. The account is part of the token so the game server can re-check at join time that the account still owns the character: a token minted before the character was deleted and its name re-registered by someone else must not open the new owner's character.
func SignJoinToken(secret, account, name string, expUnix int64) string {
	acct := progression.CanonicalAccountName(account)
	norm := progression.CanonicalName(name)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "join:%s:%s:%d", base64.RawURLEncoding.EncodeToString([]byte(acct)), norm, expUnix)
	return fmt.Sprintf("%d.%s.%s", expUnix, base64.RawURLEncoding.EncodeToString([]byte(acct)), hex.EncodeToString(mac.Sum(nil)))
}

// VerifyJoinToken validates a MsgJoin token against the character name and now and returns the canonical account it was issued to. Callers holding an AccountStore must also check that this account still owns the character.
func VerifyJoinToken(secret, name, token string, now time.Time) (string, error) {
	if secret == "" {
		return "", errors.New("auth secret not configured")
	}
	token = strings.TrimSpace(token)
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("malformed auth token")
	}
	expUnix, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return "", errors.New("invalid token expiry")
	}
	if now.Unix() > expUnix {
		return "", errors.New("auth token expired")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", errors.New("malformed auth token")
	}
	acct := string(raw)
	expected := SignJoinToken(secret, acct, name, expUnix)
	if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
		return "", errors.New("invalid auth signature")
	}
	return acct, nil
}

// sessionKey derives a key separate from the join-token key, so a session token can never be replayed as a join token for a character whose name happens to match the session payload, or the other way around.
func sessionKey(secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("aether-account-session-v1"))
	return mac.Sum(nil)
}

const sessionPrefix = "s1"

// SignSessionToken issues an account session token for the account HTTP API: "s1.<base64url account>.<exp>.<hex hmac>".
func SignSessionToken(secret, account string, expUnix int64) string {
	acct := progression.CanonicalAccountName(account)
	mac := hmac.New(sha256.New, sessionKey(secret))
	_, _ = fmt.Fprintf(mac, "%s:%d", acct, expUnix)
	return fmt.Sprintf("%s.%s.%d.%s", sessionPrefix, base64.RawURLEncoding.EncodeToString([]byte(acct)), expUnix, hex.EncodeToString(mac.Sum(nil)))
}

// VerifySessionToken returns the canonical account name a valid, unexpired session token was issued for.
func VerifySessionToken(secret, token string, now time.Time) (string, error) {
	if secret == "" {
		return "", errors.New("auth secret not configured")
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 4 || parts[0] != sessionPrefix {
		return "", errors.New("malformed session token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(raw) == 0 {
		return "", errors.New("malformed session token")
	}
	expUnix, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return "", errors.New("invalid session expiry")
	}
	if now.Unix() > expUnix {
		return "", errors.New("session expired")
	}
	acct := string(raw)
	expected := SignSessionToken(secret, acct, expUnix)
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(token)), []byte(expected)) != 1 {
		return "", errors.New("invalid session signature")
	}
	return acct, nil
}

// Account and password limits. bcrypt only reads the first 72 bytes of a password, so longer ones are refused rather than silently truncated.
const (
	MinAccountLen  = 3
	MaxAccountLen  = 64
	MinPasswordLen = 8
	MaxPasswordLen = 72
)

// ValidationError is a user-facing input error; Message is shown to players as is.
type ValidationError struct {
	Code    string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// NormalizeAccountName canonicalizes and validates an account name: 3..64 bytes of lower-case letters, digits and . _ - @ +, so email addresses work as account names.
func NormalizeAccountName(raw string) (string, error) {
	name := progression.CanonicalAccountName(raw)
	if len(name) < MinAccountLen || len(name) > MaxAccountLen {
		return "", &ValidationError{Code: "invalid_account", Message: fmt.Sprintf("账号长度需为 %d-%d 个字符", MinAccountLen, MaxAccountLen)}
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-', r == '@', r == '+':
		default:
			return "", &ValidationError{Code: "invalid_account", Message: "账号只能包含字母、数字和 . _ - @ +"}
		}
	}
	return name, nil
}

// ValidatePassword enforces the password length limits.
func ValidatePassword(pw string) error {
	if len(pw) < MinPasswordLen || len(pw) > MaxPasswordLen {
		return &ValidationError{Code: "invalid_password", Message: fmt.Sprintf("密码长度需为 %d-%d 个字节", MinPasswordLen, MaxPasswordLen)}
	}
	return nil
}

// ValidateCharacterName trims and validates a character name: non-empty, at most protocol.MaxNameLen bytes so it survives the wire unclipped, valid UTF-8, and free of control characters.
func ValidateCharacterName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", &ValidationError{Code: "invalid_name", Message: "角色名不能为空"}
	}
	if len(name) > protocol.MaxNameLen || !utf8.ValidString(name) {
		return "", &ValidationError{Code: "invalid_name", Message: fmt.Sprintf("角色名过长（最多 %d 字节）", protocol.MaxNameLen)}
	}
	for _, r := range name {
		if unicode.IsControl(r) || (unicode.IsSpace(r) && r != ' ') {
			return "", &ValidationError{Code: "invalid_name", Message: "角色名包含非法字符"}
		}
	}
	return name, nil
}
