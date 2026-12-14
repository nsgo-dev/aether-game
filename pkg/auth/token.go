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

// MaxTokenTTL caps the lifetime of every session and join token: Service clamps a longer TokenTTL, and verification rejects a token whose expiry lies further than this in the future.
const MaxTokenTTL = 30 * 24 * time.Hour

// ErrTokenRevoked is returned when a token was signed for an older account token generation, that is before the account's last password change.
var ErrTokenRevoked = errors.New("token revoked by a password change")

func tooFarAhead(expUnix int64, now time.Time) bool {
	return expUnix-now.Unix() > int64(MaxTokenTTL/time.Second)
}

// SignJoinToken issues a join token for token generation 0 (an account that never changed its password); see SignJoinTokenGen.
func SignJoinToken(secret, account, name string, expUnix int64) string {
	return SignJoinTokenGen(secret, account, name, 0, expUnix)
}

// SignJoinTokenGen issues an HMAC-SHA256 MsgJoin token bound to the issuing account, the canonical character name, the account's token generation and an expiry unix timestamp: "<exp>.<base64url account>.<hex hmac>" for generation 0, "<exp>.<base64url account>.g<gen>.<hex hmac>" otherwise. The account is part of the token so the game server can re-check at join time that the account still owns the character (a token minted before the character was deleted and its name re-registered by someone else must not open the new owner's character), and the generation lets it reject tokens issued before a password change.
func SignJoinTokenGen(secret, account, name string, gen, expUnix int64) string {
	acct := progression.CanonicalAccountName(account)
	norm := progression.CanonicalName(name)
	enc := base64.RawURLEncoding.EncodeToString([]byte(acct))
	mac := hmac.New(sha256.New, []byte(secret))
	if gen == 0 {
		_, _ = fmt.Fprintf(mac, "join:%s:%s:%d", enc, norm, expUnix)
		return fmt.Sprintf("%d.%s.%s", expUnix, enc, hex.EncodeToString(mac.Sum(nil)))
	}
	_, _ = fmt.Fprintf(mac, "join:%s:%s:%d:g%d", enc, norm, expUnix, gen)
	return fmt.Sprintf("%d.%s.g%d.%s", expUnix, enc, gen, hex.EncodeToString(mac.Sum(nil)))
}

// VerifyJoinToken validates a MsgJoin token against the character name and now and returns the canonical account it was issued to. Callers holding an AccountStore must also check that this account still owns the character and that the token's generation is current (JoinVerifier does both).
func VerifyJoinToken(secret, name, token string, now time.Time) (string, error) {
	acct, _, err := VerifyJoinTokenGen(secret, name, token, now)
	return acct, err
}

// VerifyJoinTokenGen is VerifyJoinToken that also returns the account token generation the token was signed for.
func VerifyJoinTokenGen(secret, name, token string, now time.Time) (string, int64, error) {
	if secret == "" {
		return "", 0, errors.New("auth secret not configured")
	}
	token = strings.TrimSpace(token)
	parts := strings.Split(token, ".")
	var gen int64
	switch len(parts) {
	case 3:
	case 4:
		g, ok := strings.CutPrefix(parts[2], "g")
		v, err := strconv.ParseInt(g, 10, 64)
		if !ok || err != nil || v <= 0 {
			return "", 0, errors.New("malformed auth token")
		}
		gen = v
	default:
		return "", 0, errors.New("malformed auth token")
	}
	expUnix, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return "", 0, errors.New("invalid token expiry")
	}
	if now.Unix() > expUnix {
		return "", 0, errors.New("auth token expired")
	}
	if tooFarAhead(expUnix, now) {
		return "", 0, errors.New("auth token lifetime exceeds the maximum")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", 0, errors.New("malformed auth token")
	}
	acct := string(raw)
	expected := SignJoinTokenGen(secret, acct, name, gen, expUnix)
	if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
		return "", 0, errors.New("invalid auth signature")
	}
	return acct, gen, nil
}

// sessionKey derives a key separate from the join-token key, so a session token can never be replayed as a join token for a character whose name happens to match the session payload, or the other way around.
func sessionKey(secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("aether-account-session-v1"))
	return mac.Sum(nil)
}

const (
	sessionPrefix    = "s1" // generation 0
	sessionGenPrefix = "s2" // generation > 0
)

// SignSessionToken issues a session token for token generation 0; see SignSessionTokenGen.
func SignSessionToken(secret, account string, expUnix int64) string {
	return SignSessionTokenGen(secret, account, 0, expUnix)
}

// SignSessionTokenGen issues an account session token for the account HTTP API, bound to the account's token generation: "s1.<base64url account>.<exp>.<hex hmac>" for generation 0 and "s2.<base64url account>.<exp>.<gen>.<hex hmac>" otherwise. A password change increments the generation, so every older session stops verifying.
func SignSessionTokenGen(secret, account string, gen, expUnix int64) string {
	acct := progression.CanonicalAccountName(account)
	enc := base64.RawURLEncoding.EncodeToString([]byte(acct))
	mac := hmac.New(sha256.New, sessionKey(secret))
	if gen == 0 {
		_, _ = fmt.Fprintf(mac, "%s:%d", acct, expUnix)
		return fmt.Sprintf("%s.%s.%d.%s", sessionPrefix, enc, expUnix, hex.EncodeToString(mac.Sum(nil)))
	}
	_, _ = fmt.Fprintf(mac, "%s:%d:g%d", acct, expUnix, gen)
	return fmt.Sprintf("%s.%s.%d.%d.%s", sessionGenPrefix, enc, expUnix, gen, hex.EncodeToString(mac.Sum(nil)))
}

// VerifySessionToken returns the canonical account name a valid, unexpired session token was issued for. It does not check the token generation; Service does that against the account store.
func VerifySessionToken(secret, token string, now time.Time) (string, error) {
	acct, _, err := VerifySessionTokenGen(secret, token, now)
	return acct, err
}

// VerifySessionTokenGen is VerifySessionToken that also returns the token generation the session was signed for.
func VerifySessionTokenGen(secret, token string, now time.Time) (string, int64, error) {
	if secret == "" {
		return "", 0, errors.New("auth secret not configured")
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	var gen int64
	switch {
	case len(parts) == 4 && parts[0] == sessionPrefix:
	case len(parts) == 5 && parts[0] == sessionGenPrefix:
		v, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil || v <= 0 {
			return "", 0, errors.New("malformed session token")
		}
		gen = v
	default:
		return "", 0, errors.New("malformed session token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(raw) == 0 {
		return "", 0, errors.New("malformed session token")
	}
	expUnix, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return "", 0, errors.New("invalid session expiry")
	}
	if now.Unix() > expUnix {
		return "", 0, errors.New("session expired")
	}
	if tooFarAhead(expUnix, now) {
		return "", 0, errors.New("session lifetime exceeds the maximum")
	}
	acct := string(raw)
	expected := SignSessionTokenGen(secret, acct, gen, expUnix)
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(token)), []byte(expected)) != 1 {
		return "", 0, errors.New("invalid session signature")
	}
	return acct, gen, nil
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
	// Detail is the Detail* rule the input broke, empty when the error comes from elsewhere.
	Detail string
}

func (e *ValidationError) Error() string { return e.Message }

// NormalizeAccountName canonicalizes and validates an account name: 3..64 bytes of lower-case letters, digits and . _ - @ +, so email addresses work as account names.
func NormalizeAccountName(raw string) (string, error) {
	name := progression.CanonicalAccountName(raw)
	if len(name) < MinAccountLen || len(name) > MaxAccountLen {
		return "", &ValidationError{Code: "invalid_account", Message: fmt.Sprintf("账号长度需为 %d-%d 个字符", MinAccountLen, MaxAccountLen), Detail: DetailAccountLength}
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-', r == '@', r == '+':
		default:
			return "", &ValidationError{Code: "invalid_account", Message: "账号只能包含字母、数字和 . _ - @ +", Detail: DetailAccountCharset}
		}
	}
	return name, nil
}

// ValidatePassword enforces the password length limits.
func ValidatePassword(pw string) error {
	if len(pw) < MinPasswordLen || len(pw) > MaxPasswordLen {
		return &ValidationError{Code: "invalid_password", Message: fmt.Sprintf("密码长度需为 %d-%d 个字节", MinPasswordLen, MaxPasswordLen), Detail: DetailPasswordLength}
	}
	return nil
}

// ValidateCharacterName trims and validates a character name: non-empty, at most protocol.MaxNameLen bytes so it survives the wire unclipped, valid UTF-8, and free of control characters.
func ValidateCharacterName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", &ValidationError{Code: "invalid_name", Message: "角色名不能为空", Detail: DetailNameEmpty}
	}
	if len(name) > protocol.MaxNameLen || !utf8.ValidString(name) {
		return "", &ValidationError{Code: "invalid_name", Message: fmt.Sprintf("角色名过长（最多 %d 字节）", protocol.MaxNameLen), Detail: DetailNameTooLong}
	}
	for _, r := range name {
		if unicode.IsControl(r) || (unicode.IsSpace(r) && r != ' ') {
			return "", &ValidationError{Code: "invalid_name", Message: "角色名包含非法字符", Detail: DetailNameCharset}
		}
	}
	return name, nil
}
