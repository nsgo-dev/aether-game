package protocol

import (
	"slices"
	"sync"
)

// Join rejection codes after the first four in protocol.go. Older clients treat unknown codes as JoinRejectGeneric and show the Reason text.
const (
	// JoinRejectBanned: the character or another character of its account is banned; Reason carries the ban reason.
	JoinRejectBanned uint8 = 4
	// JoinRejectAuthFailed: the join token or account credentials were refused.
	JoinRejectAuthFailed uint8 = 5
	// JoinRejectVersionMismatch: the Join packet did not decode, which means the client speaks a different protocol version than the server.
	JoinRejectVersionMismatch uint8 = 6
	// JoinRejectInvalidName: the character name is empty or invalid.
	JoinRejectInvalidName uint8 = 7
	// JoinRejectSessionInUse: the connection is already logged in with another character.
	JoinRejectSessionInUse uint8 = 8
	// JoinRejectSaveUnreadable: the character's save could not be read or failed validation, so the login was refused to protect it.
	JoinRejectSaveUnreadable uint8 = 9
	// JoinRejectKicked: an operator removed the character from the server; Reason carries the operator's reason.
	JoinRejectKicked uint8 = 10
	// JoinRejectCodeCount is one past the highest join rejection code.
	JoinRejectCodeCount uint8 = 11
)

// Reason code domains: every numeric reason the server sends belongs to one, and the client localizes "<domain>.<name>".
const (
	ReasonDomainCast          = "cast"
	ReasonDomainJoin          = "join"
	ReasonDomainInstanceQueue = "instancequeue"
)

// ReasonCode is one reason the server can send: its domain, wire value and stable name (the client's locale key suffix).
type ReasonCode struct {
	Domain string
	Code   uint8
	Name   string
}

// Key returns the locale key of the reason: "reason.<domain>.<name>".
func (r ReasonCode) Key() string { return "reason." + r.Domain + "." + r.Name }

var (
	reasonMu       sync.RWMutex
	reasonRegistry []ReasonCode
)

// RegisterReasonCodes adds the codes of one domain to the registry that ReasonCodes lists. Every file that defines reason constants registers them from an init function, so the client's localization test sees each one; registering a (domain, code) pair twice keeps the latest name.
func RegisterReasonCodes(domain string, names map[uint8]string) {
	reasonMu.Lock()
	defer reasonMu.Unlock()
	for code, name := range names {
		rc := ReasonCode{Domain: domain, Code: code, Name: name}
		if i := slices.IndexFunc(reasonRegistry, func(r ReasonCode) bool { return r.Domain == domain && r.Code == code }); i >= 0 {
			reasonRegistry[i] = rc
			continue
		}
		reasonRegistry = append(reasonRegistry, rc)
	}
}

// ReasonCodes returns every registered reason code sorted by domain and code.
func ReasonCodes() []ReasonCode {
	reasonMu.RLock()
	out := slices.Clone(reasonRegistry)
	reasonMu.RUnlock()
	slices.SortFunc(out, func(a, b ReasonCode) int {
		if a.Domain != b.Domain {
			if a.Domain < b.Domain {
				return -1
			}
			return 1
		}
		return int(a.Code) - int(b.Code)
	})
	return out
}

// LookupReason returns the registered reason of a domain and code.
func LookupReason(domain string, code uint8) (ReasonCode, bool) {
	reasonMu.RLock()
	defer reasonMu.RUnlock()
	for _, r := range reasonRegistry {
		if r.Domain == domain && r.Code == code {
			return r, true
		}
	}
	return ReasonCode{}, false
}

func init() {
	RegisterReasonCodes(ReasonDomainCast, map[uint8]string{
		CastFailGeneric:        "generic",
		CastFailOutOfRange:     "out-of-range",
		CastFailLineOfSight:    "line-of-sight",
		CastFailCooldown:       "cooldown",
		CastFailGlobalCooldown: "global-cooldown",
		CastFailNoMana:         "no-mana",
		CastFailNoEnergy:       "no-energy",
		CastFailDead:           "dead",
		CastFailStunned:        "stunned",
		CastFailSilenced:       "silenced",
		CastFailInvalidTarget:  "invalid-target",
		CastFailSafeZone:       "safe-zone",
		CastFailPotionCooldown: "potion-cooldown",
	})
	RegisterReasonCodes(ReasonDomainJoin, map[uint8]string{
		JoinRejectGeneric:         "generic",
		JoinRejectNameOnline:      "name-online",
		JoinRejectServerFull:      "server-full",
		JoinRejectRateLimited:     "rate-limited",
		JoinRejectBanned:          "banned",
		JoinRejectAuthFailed:      "auth-failed",
		JoinRejectVersionMismatch: "version-mismatch",
		JoinRejectInvalidName:     "invalid-name",
		JoinRejectSessionInUse:    "session-in-use",
		JoinRejectSaveUnreadable:  "save-unreadable",
		JoinRejectKicked:          "kicked",
		JoinRejectClientTooOld:    "client-too-old",
		JoinRejectClientTooNew:    "client-too-new",
		JoinRejectAFK:             "afk",
		JoinRejectCheatKick:       "cheat-kick",
	})
	RegisterReasonCodes(ReasonDomainInstanceQueue, map[uint8]string{
		InstanceQueueNone: "none",
		InstanceQueueFull: "full",
	})
}
