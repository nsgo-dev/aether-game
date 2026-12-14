package protocol

import (
	"slices"
	"strconv"
	"strings"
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
	ReasonDomainTrade         = "trade"
	ReasonDomainAuction       = "auction"
	ReasonDomainMail          = "mail"
	ReasonDomainLootRoll      = "lootroll"
	ReasonDomainInspect       = "inspect"
	ReasonDomainParty         = "party"
	ReasonDomainGuild         = "guild"
	ReasonDomainVendor        = "vendor"
	ReasonDomainCraft         = "craft"
)

// Trade refusals (face-to-face trades with players and with the realm traders). Codes with arguments name them in their comment; the client fills them into the localized text in order.
const (
	TradeFailGeneric             uint8 = 0
	TradeFailNoPlayers           uint8 = 1  // nobody else in the room to trade with
	TradeFailNoSession           uint8 = 2  // no trade partner chosen yet
	TradeFailBoundItem           uint8 = 3  // soulbound items cannot be traded
	TradeFailAlreadyOffered      uint8 = 4  // that bag slot is already in the trade window
	TradeFailOfferFull           uint8 = 5  // args: max items
	TradeFailNoGold              uint8 = 6  // not enough gold to add more
	TradeFailEmptyOffer          uint8 = 7  // nothing offered on either side
	TradeFailTraderDeclines      uint8 = 8  // the realm trader has nothing to give for that offer
	TradeFailNotLocked           uint8 = 9  // both sides must lock before confirming
	TradeFailEmptySlot           uint8 = 10 // the chosen bag slot is empty
	TradeFailBlocked             uint8 = 11 // args: partner; one side blocked the other
	TradeFailPartnerBusy         uint8 = 12 // args: partner; trading with someone else
	TradeFailAlreadyTrading      uint8 = 13 // args: partner
	TradeFailSelfDead            uint8 = 14
	TradeFailPartnerDead         uint8 = 15 // args: partner
	TradeFailSelfCombat          uint8 = 16
	TradeFailPartnerCombat       uint8 = 17 // args: partner
	TradeFailTooFar              uint8 = 18 // args: partner, meters
	TradeFailPartnerLeft         uint8 = 19
	TradeFailItemsChanged        uint8 = 20 // an offered item left the bag
	TradeFailPartnerNoGold       uint8 = 21
	TradeFailPartnerItemsChanged uint8 = 22
	TradeFailGoldCap             uint8 = 23 // args: gold cap
	TradeFailPartnerGoldCap      uint8 = 24 // args: gold cap
	TradeFailNoRoom              uint8 = 25 // neither bag nor mailbox can take the partner's items
	TradeFailPartnerNoRoom       uint8 = 26
	TradeFailCancelled           uint8 = 27 // args: the reason (a nested reason notice)
	TradeFailNoTrade             uint8 = 28 // no trade is open to change
	TradeFailNoOfferSlot         uint8 = 29 // that trade-window slot holds nothing
)

// Auction House refusals.
const (
	AuctionFailGeneric       uint8 = 0
	AuctionFailBadListing    uint8 = 1 // the row index names no listing
	AuctionFailGone          uint8 = 2 // sold or withdrawn
	AuctionFailVendorSoldOut uint8 = 3
	AuctionFailOwnListing    uint8 = 4 // cannot buy or bid on one's own listing
	AuctionFailVendorBid     uint8 = 5 // vendor stock is buyout only
	AuctionFailNotSeller     uint8 = 6 // only the seller can withdraw
	AuctionFailHasBids       uint8 = 7 // a listing with bids cannot be withdrawn
	AuctionFailSellerLimit   uint8 = 8 // args: max listings
	AuctionFailEmptySlot     uint8 = 9
	AuctionFailBadQuery      uint8 = 10
	AuctionFailNoGold        uint8 = 11 // args: cost, gold held
	AuctionFailRefused       uint8 = 12 // args: server detail text (zh-CN only)
	AuctionFailMailboxFull   uint8 = 13 // the bought item could not be mailed
)

// Mail refusals.
const (
	MailFailGeneric        uint8 = 0
	MailFailGone           uint8 = 1 // the letter no longer exists
	MailFailCODNeedsPay    uint8 = 2 // args: COD gold; a plain claim never pays COD
	MailFailCODUnroutable  uint8 = 3 // the COD payment cannot reach its sender
	MailFailNothingToClaim uint8 = 4
	MailFailRefused        uint8 = 5 // args: server detail text (zh-CN only)
	MailFailNoRecipient    uint8 = 6 // no such character
)

// Loot roll refusals.
const (
	LootRollFailGeneric   uint8 = 0
	LootRollFailBadChoice uint8 = 1
	LootRollFailEnded     uint8 = 2
	LootRollFailNotMember uint8 = 3
	LootRollFailAnswered  uint8 = 4
	LootRollFailNeedClass uint8 = 5 // need only on gear the class can use
)

// Party refusals.
const (
	PartyFailGeneric       uint8 = 0
	PartyFailNotLeader     uint8 = 1
	PartyFailFull          uint8 = 2
	PartyFailRefused       uint8 = 3 // args: server detail text (zh-CN only)
	PartyFailInviteSelf    uint8 = 4
	PartyFailNoInvite      uint8 = 5
	PartyFailInviteExpired uint8 = 6
	PartyFailNotInParty    uint8 = 7
)

// Guild refusals.
const (
	GuildFailGeneric     uint8 = 0
	GuildFailNotFound    uint8 = 1
	GuildFailNotMember   uint8 = 2
	GuildFailRank        uint8 = 3
	GuildFailRefused     uint8 = 4 // args: server detail text (zh-CN only)
	GuildFailBankEmpty   uint8 = 5
	GuildFailBankFull    uint8 = 6
	GuildFailWithdrawCap uint8 = 7
)

// Vendor (shop) refusals.
const (
	VendorFailGeneric uint8 = 0
	VendorFailNoGold  uint8 = 1
	VendorFailBagFull uint8 = 2
	VendorFailRefused uint8 = 3 // args: server detail text (zh-CN only)
	VendorFailUnknown uint8 = 4 // no such item for sale
)

// Crafting refusals (forge, enhance, enchant, sockets, professions).
const (
	CraftFailGeneric   uint8 = 0
	CraftFailShards    uint8 = 1 // args: shards needed
	CraftFailMaterials uint8 = 2 // gold or shards short
	CraftFailRefused   uint8 = 3 // args: server detail text (zh-CN only)
	CraftFailNoGem     uint8 = 4
	CraftFailNoSocket  uint8 = 5
)

// reasonCodePrefix starts the code of a reason notice: "r.<domain>.<code>".
const reasonCodePrefix = "r."

// ReasonNotice builds a coded notice for a reason code, so a refusal sent through ProfileUpdate.LastNotice or a system chat line reaches the player as the localized reason text. Arguments fill the verbs of that text in order; a coded notice argument is nested.
func ReasonNotice(domain string, code uint8, args ...any) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = noticeArg("%v", a)
	}
	return encodeNotice(reasonCodePrefix+domain+"."+strconv.Itoa(int(code)), parts, MaxNoticeLen)
}

// ReasonError returns an error whose message is ReasonNotice(domain, code, args...).
func ReasonError(domain string, code uint8, args ...any) error {
	return &noticeError{msg: ReasonNotice(domain, code, args...)}
}

// ParseReasonCode splits the code of a reason notice part ("r.trade.5") into its registered reason; ok is false for other codes.
func ParseReasonCode(code string) (ReasonCode, bool) {
	rest, ok := strings.CutPrefix(code, reasonCodePrefix)
	if !ok {
		return ReasonCode{}, false
	}
	domain, num, ok := strings.Cut(rest, ".")
	if !ok {
		return ReasonCode{}, false
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 0 || n > 255 {
		return ReasonCode{}, false
	}
	return LookupReason(domain, uint8(n))
}

// ReasonOf returns the reason of a reason notice (its first part), for tests and server logs.
func ReasonOf(notice string) (ReasonCode, bool) {
	return ParseReasonCode(NoticeCodeOf(notice))
}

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
	RegisterReasonCodes(ReasonDomainTrade, map[uint8]string{
		TradeFailGeneric:             "generic",
		TradeFailNoPlayers:           "no-players",
		TradeFailNoSession:           "no-session",
		TradeFailBoundItem:           "bound-item",
		TradeFailAlreadyOffered:      "already-offered",
		TradeFailOfferFull:           "offer-full",
		TradeFailNoGold:              "no-gold",
		TradeFailEmptyOffer:          "empty-offer",
		TradeFailTraderDeclines:      "trader-declines",
		TradeFailNotLocked:           "not-locked",
		TradeFailEmptySlot:           "empty-slot",
		TradeFailBlocked:             "blocked",
		TradeFailPartnerBusy:         "partner-busy",
		TradeFailAlreadyTrading:      "already-trading",
		TradeFailSelfDead:            "self-dead",
		TradeFailPartnerDead:         "partner-dead",
		TradeFailSelfCombat:          "self-combat",
		TradeFailPartnerCombat:       "partner-combat",
		TradeFailTooFar:              "too-far",
		TradeFailPartnerLeft:         "partner-left",
		TradeFailItemsChanged:        "items-changed",
		TradeFailPartnerNoGold:       "partner-no-gold",
		TradeFailPartnerItemsChanged: "partner-items-changed",
		TradeFailGoldCap:             "gold-cap",
		TradeFailPartnerGoldCap:      "partner-gold-cap",
		TradeFailNoRoom:              "no-room",
		TradeFailPartnerNoRoom:       "partner-no-room",
		TradeFailCancelled:           "cancelled",
		TradeFailNoTrade:             "no-trade",
		TradeFailNoOfferSlot:         "no-offer-slot",
	})
	RegisterReasonCodes(ReasonDomainAuction, map[uint8]string{
		AuctionFailGeneric:       "generic",
		AuctionFailBadListing:    "bad-listing",
		AuctionFailGone:          "gone",
		AuctionFailVendorSoldOut: "vendor-sold-out",
		AuctionFailOwnListing:    "own-listing",
		AuctionFailVendorBid:     "vendor-bid",
		AuctionFailNotSeller:     "not-seller",
		AuctionFailHasBids:       "has-bids",
		AuctionFailSellerLimit:   "seller-limit",
		AuctionFailEmptySlot:     "empty-slot",
		AuctionFailBadQuery:      "bad-query",
		AuctionFailNoGold:        "no-gold",
		AuctionFailRefused:       "refused",
		AuctionFailMailboxFull:   "mailbox-full",
	})
	RegisterReasonCodes(ReasonDomainMail, map[uint8]string{
		MailFailGeneric:        "generic",
		MailFailGone:           "gone",
		MailFailCODNeedsPay:    "cod-needs-pay",
		MailFailCODUnroutable:  "cod-unroutable",
		MailFailNothingToClaim: "nothing-to-claim",
		MailFailRefused:        "refused",
		MailFailNoRecipient:    "no-recipient",
	})
	RegisterReasonCodes(ReasonDomainLootRoll, map[uint8]string{
		LootRollFailGeneric:   "generic",
		LootRollFailBadChoice: "bad-choice",
		LootRollFailEnded:     "ended",
		LootRollFailNotMember: "not-member",
		LootRollFailAnswered:  "answered",
		LootRollFailNeedClass: "need-class",
	})
	RegisterReasonCodes(ReasonDomainInspect, map[uint8]string{
		InspectOK:         "ok",
		InspectOutOfRange: "out-of-range",
		InspectNotFound:   "not-found",
		InspectSelf:       "self",
		InspectNotAPlayer: "not-a-player",
	})
	RegisterReasonCodes(ReasonDomainParty, map[uint8]string{
		PartyFailGeneric:       "generic",
		PartyFailNotLeader:     "not-leader",
		PartyFailFull:          "full",
		PartyFailRefused:       "refused",
		PartyFailInviteSelf:    "invite-self",
		PartyFailNoInvite:      "no-invite",
		PartyFailInviteExpired: "invite-expired",
		PartyFailNotInParty:    "not-in-party",
	})
	RegisterReasonCodes(ReasonDomainGuild, map[uint8]string{
		GuildFailGeneric:     "generic",
		GuildFailNotFound:    "not-found",
		GuildFailNotMember:   "not-member",
		GuildFailRank:        "rank",
		GuildFailRefused:     "refused",
		GuildFailBankEmpty:   "bank-empty",
		GuildFailBankFull:    "bank-full",
		GuildFailWithdrawCap: "withdraw-cap",
	})
	RegisterReasonCodes(ReasonDomainVendor, map[uint8]string{
		VendorFailGeneric: "generic",
		VendorFailNoGold:  "no-gold",
		VendorFailBagFull: "bag-full",
		VendorFailRefused: "refused",
		VendorFailUnknown: "unknown",
	})
	RegisterReasonCodes(ReasonDomainCraft, map[uint8]string{
		CraftFailGeneric:   "generic",
		CraftFailShards:    "shards",
		CraftFailMaterials: "materials",
		CraftFailRefused:   "refused",
		CraftFailNoGem:     "no-gem",
		CraftFailNoSocket:  "no-socket",
	})
}
