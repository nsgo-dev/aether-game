package protocol

import (
	"encoding/binary"
	"strings"
)

// Ops and social extension tags (ExtRangeOpsSocial, 0x80..0x8F): the protocol version handshake, the client locale and the player report command.
const (
	// ExtTagClientVersion (Join) is the wire protocol version the client speaks. Payload: AppendClientVersion. A Join without it comes from a client built before the handshake existed and counts as ProtocolVersionLegacy.
	ExtTagClientVersion uint8 = ExtRangeOpsSocial + 0
	// ExtTagClientLocale (Join) is the client's display locale ("zh-CN" or "en"), so server-side texts sent at login (the message of the day and the version notes) arrive in the player's language. Payload: the locale string, at most MaxLocaleLen bytes.
	ExtTagClientLocale uint8 = ExtRangeOpsSocial + 1
	// ExtTagSnapshotAckOnInput (Welcome) is an empty field advertising support for the optional snapshot tick on MsgInput.
	ExtTagSnapshotAckOnInput uint8 = ExtRangeOpsSocial + 2
	// ExtTagInputRepeatOnInput (Welcome) is an empty field advertising support for the repeated predecessor input tacked onto MsgInput (EncodeInputRepeat).
	ExtTagInputRepeatOnInput uint8 = ExtRangeOpsSocial + 3
)

// Protocol versions announced through ExtTagClientVersion.
const (
	// ProtocolVersionLegacy is the version of a client that sends no ExtTagClientVersion field: every such build already decodes the optional trailers and extension blocks, so it stays compatible.
	ProtocolVersionLegacy uint16 = 2
	// ProtocolVersion is the version this build of the protocol package speaks.
	ProtocolVersion uint16 = 3
	// MinProtocolVersion is the oldest client version a server accepts by default (servers may raise it to force an update).
	MinProtocolVersion uint16 = ProtocolVersionLegacy
)

// Join rejection reason codes added by the ops work stream (MsgJoinReject.Code). They sit in 0x80..0x8F so they never collide with the codes of protocol.go; clients map each one to a localized message and treat unknown codes as JoinRejectGeneric.
const (
	// JoinRejectClientTooOld: the client's protocol version is below the server's minimum; the player must update the client.
	JoinRejectClientTooOld uint8 = 0x80
	// JoinRejectClientTooNew: the client speaks a newer protocol than the server; the player must wait for the server update (or use a matching client).
	JoinRejectClientTooNew uint8 = 0x81
	// JoinRejectAFK: the character was disconnected after being away from keyboard too long; its progress was saved.
	JoinRejectAFK uint8 = 0x82
	// JoinRejectCheatKick: repeated anti-cheat violations removed the character for a short lockout.
	JoinRejectCheatKick uint8 = 0x83
)

// OpsJoinRejectCodes lists every join reject code above, for clients that must localize each one.
var OpsJoinRejectCodes = []uint8{JoinRejectClientTooOld, JoinRejectClientTooNew, JoinRejectAFK, JoinRejectCheatKick}

// AntiCheatFlagTeleport marks a single-tick position jump far beyond what the server's movement physics allow (OpsSystemView.AntiCheatFlags), next to the bits defined in protocol.go.
const AntiCheatFlagTeleport uint8 = 1 << 4

// Player report categories (SocialOpReport, SocialCmd.A).
const (
	ReportCategoryChat     uint8 = 0 // abusive or spam chat
	ReportCategoryCheating uint8 = 1 // cheating, botting or exploits
	ReportCategoryName     uint8 = 2 // offensive character name
)

// ReportCategoryCount is the number of report categories.
const ReportCategoryCount = 3

// ReportCategoryKey returns the stable English key of a report category ("chat", "cheating", "name"), or "" for an unknown one.
func ReportCategoryKey(c uint8) string {
	switch c {
	case ReportCategoryChat:
		return "chat"
	case ReportCategoryCheating:
		return "cheating"
	case ReportCategoryName:
		return "name"
	}
	return ""
}

// ParseReportCategory maps a category key (or a common alias) to its value.
func ParseReportCategory(s string) (uint8, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "chat", "spam", "abuse":
		return ReportCategoryChat, true
	case "cheating", "cheat", "hack", "bot":
		return ReportCategoryCheating, true
	case "name":
		return ReportCategoryName, true
	}
	return 0, false
}

// SocialOpReport (SocialCmd.Op) reports player Name: A = ReportCategory*, Text = optional note (at most MaxReportNote bytes). It rides the name-addressed social command like the other social ops.
const SocialOpReport uint8 = 0x80

// MaxReportNote bounds a report's free-text note in bytes.
const MaxReportNote = 200

// MaxLocaleLen bounds the ExtTagClientLocale payload.
const MaxLocaleLen = 16

// Client locales understood by the server.
const (
	LocaleZH = "zh-CN"
	LocaleEN = "en"
)

// NormalizeLocale maps a locale tag to LocaleEN or LocaleZH (the default).
func NormalizeLocale(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "en" || strings.HasPrefix(s, "en-") || strings.HasPrefix(s, "en_") {
		return LocaleEN
	}
	return LocaleZH
}

// AppendClientVersion appends the ExtTagClientVersion payload: version uint16 little-endian.
func AppendClientVersion(buf []byte, version uint16) []byte {
	return binary.LittleEndian.AppendUint16(buf, version)
}

// JoinClientVersion returns the protocol version a Join announces: ProtocolVersionLegacy when it carries no (or a malformed) ExtTagClientVersion field.
func JoinClientVersion(j Join) uint16 {
	raw, ok := ExtGet(j.Ext, ExtTagClientVersion)
	if !ok || len(raw) != 2 {
		return ProtocolVersionLegacy
	}
	return binary.LittleEndian.Uint16(raw)
}

// JoinLocale returns the client locale a Join announces, normalized; LocaleZH when absent.
func JoinLocale(j Join) string {
	raw, ok := ExtGet(j.Ext, ExtTagClientLocale)
	if !ok || len(raw) > MaxLocaleLen {
		return LocaleZH
	}
	return NormalizeLocale(string(raw))
}

// ClientJoinExt returns the extension fields this build's client attaches to every Join: its protocol version and, when set, its display locale.
func ClientJoinExt(locale string) []ExtField {
	ext := []ExtField{{Tag: ExtTagClientVersion, Data: AppendClientVersion(nil, ProtocolVersion)}}
	if locale = strings.TrimSpace(locale); locale != "" {
		ext = append(ext, ExtField{Tag: ExtTagClientLocale, Data: []byte(clampStr(NormalizeLocale(locale), MaxLocaleLen))})
	}
	return ext
}

// VersionCheck classifies a client protocol version against the accepted range [minVersion, ProtocolVersion] (minVersion 0 means MinProtocolVersion). It reports ok for an accepted version, otherwise the JoinReject code to send.
func VersionCheck(version, minVersion uint16) (code uint8, ok bool) {
	if minVersion == 0 {
		minVersion = MinProtocolVersion
	}
	switch {
	case version < minVersion:
		return JoinRejectClientTooOld, false
	case version > ProtocolVersion:
		return JoinRejectClientTooNew, false
	}
	return 0, true
}
