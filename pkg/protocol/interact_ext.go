package protocol

import (
	"encoding/binary"
	"errors"
)

// Player interaction extension tags (ExtRangeSocial, after the social tags in social_ext.go): emotes nearby players see, inspecting another player, and party need/greed loot rolls. Older clients and servers skip them.
const (
	// ExtTagEmotes (Snapshot) lists the emote every player in the snapshot is playing. The server trims it per observer to the players that observer receives, so an emote only reaches players in its area of interest. Payload: AppendEmotes.
	ExtTagEmotes uint8 = ExtRangeSocial + 7
	// ExtTagInspectRequest (Command, CmdInspect) names the player to inspect by PeerID. Payload: AppendInspectRequest.
	ExtTagInspectRequest uint8 = ExtRangeSocial + 8
	// ExtTagInspectResult (ProfileUpdate) answers the latest CmdInspect: the target's gear, level and talents, or why it was refused. Payload: AppendInspectResult.
	ExtTagInspectResult uint8 = ExtRangeSocial + 9
	// ExtTagLootRolls (ProfileUpdate) lists the open need/greed rolls the player may still answer and the latest results. Payload: AppendLootRolls.
	ExtTagLootRolls uint8 = ExtRangeSocial + 10
)

// ---- emotes ----

// Emote IDs (EmoteState.Emote). 0 is no emote.
const (
	EmoteNone uint8 = iota
	EmoteWave
	EmoteBow
	EmoteDance
	EmoteCheer
	EmoteLaugh
	EmoteSit
	EmotePoint
	EmoteClap
	EmoteSalute
	EmoteCry
	EmoteThank
	EmoteKneel
	EmoteCount // one past the last emote ID
)

// EmoteState is one player's entry of an ExtTagEmotes payload: the emote it plays and how long it has been playing, in tenths of a second, so a client that sees it late starts the animation at the right point.
type EmoteState struct {
	PeerID     uint32
	Emote      uint8
	ElapsedDsc uint16
}

// MaxEmoteStates caps the entries of one ExtTagEmotes payload (7 bytes each): a full snapshot of players.
const MaxEmoteStates = MaxPlayers

var errEmotePayload = errors.New("protocol: malformed emote payload")

// AppendEmotes appends the ExtTagEmotes payload to buf: count uint8, then per entry PeerID uint32, Emote uint8 and ElapsedDsc uint16 (little-endian). Entries past MaxEmoteStates are dropped.
func AppendEmotes(buf []byte, states []EmoteState) []byte {
	n := min(len(states), MaxEmoteStates)
	buf = append(buf, uint8(n))
	for _, s := range states[:n] {
		buf = binary.LittleEndian.AppendUint32(buf, s.PeerID)
		buf = append(buf, s.Emote)
		buf = binary.LittleEndian.AppendUint16(buf, s.ElapsedDsc)
	}
	return buf
}

// DecodeEmotes parses an ExtTagEmotes payload, refusing a truncated, oversized or unknown-emote one.
func DecodeEmotes(p []byte) ([]EmoteState, error) {
	if len(p) < 1 {
		return nil, errEmotePayload
	}
	n := int(p[0])
	if n > MaxEmoteStates || len(p) != 1+7*n {
		return nil, errEmotePayload
	}
	out := make([]EmoteState, n)
	for i := range n {
		e := p[1+7*i:]
		out[i] = EmoteState{PeerID: binary.LittleEndian.Uint32(e), Emote: e[4], ElapsedDsc: binary.LittleEndian.Uint16(e[5:])}
		if out[i].Emote == EmoteNone || out[i].Emote >= EmoteCount {
			return nil, errEmotePayload
		}
	}
	return out, nil
}

// EmoteFilter trims a room snapshot's ExtTagEmotes field to the players one observer receives, reusing its buffers between calls. It is not safe for concurrent use.
type EmoteFilter struct {
	ext []ExtField
	buf []byte
}

// ForObserver returns ext with its ExtTagEmotes field reduced to the entries whose PeerID is in players (the players in the observer's view); the field is dropped when none remain. ext is not modified; the result is valid until the next call. Without the field, or with a malformed one, ext is returned as is.
func (f *EmoteFilter) ForObserver(ext []ExtField, players []PlayerSnapshot) []ExtField {
	payload, ok := ExtGet(ext, ExtTagEmotes)
	if !ok || len(payload) < 1 {
		return ext
	}
	n := int(payload[0])
	if n > MaxEmoteStates || len(payload) != 1+7*n {
		return ext
	}
	f.buf = append(f.buf[:0], 0)
	kept := 0
	for i := range n {
		entry := payload[1+7*i : 1+7*i+7]
		id := binary.LittleEndian.Uint32(entry)
		for j := range players {
			if uint32(players[j].PeerID) == id {
				f.buf = append(f.buf, entry...)
				kept++
				break
			}
		}
	}
	f.buf[0] = uint8(kept)
	f.ext = f.ext[:0]
	for _, fld := range ext {
		if fld.Tag != ExtTagEmotes {
			f.ext = append(f.ext, fld)
		}
	}
	if kept > 0 {
		f.ext = append(f.ext, ExtField{Tag: ExtTagEmotes, Data: f.buf})
	}
	return f.ext
}

// EmoteOf returns the emote peer plays according to a snapshot's ExtTagEmotes field; ok is false when it plays none or the field is absent or malformed.
func EmoteOf(ext []ExtField, peer uint32) (EmoteState, bool) {
	payload, ok := ExtGet(ext, ExtTagEmotes)
	if !ok {
		return EmoteState{}, false
	}
	states, err := DecodeEmotes(payload)
	if err != nil {
		return EmoteState{}, false
	}
	for _, s := range states {
		if s.PeerID == peer {
			return s, true
		}
	}
	return EmoteState{}, false
}

// ---- inspect ----

// InspectRange is how close (in meters, same room) a player must be to inspect another.
const InspectRange = 30.0

// Inspect result codes (InspectResult.Status).
const (
	InspectOK          uint8 = 0
	InspectOutOfRange  uint8 = 1 // the target is farther than InspectRange
	InspectNotFound    uint8 = 2 // no such player in the room (left, or another room)
	InspectSelf        uint8 = 3 // a player cannot inspect itself
	InspectNotAPlayer  uint8 = 4 // the target is an AI companion or monster
	InspectStatusCount uint8 = 5
)

// InspectGear is one equipment slot of an inspected player: the item equipped (empty for none) and its +0..+10 enhancement.
type InspectGear struct {
	ItemID  string
	Enhance uint8
}

// InspectResult is the ExtTagInspectResult payload. With Status InspectOK it carries the target's name, class, level, item level, every equipment slot and the talent ranks of its active class; otherwise only PeerID and Status.
type InspectResult struct {
	PeerID      uint32
	Status      uint8
	Name        string
	Class       uint8
	Level       uint8
	ItemLevel   uint16
	Gear        [EquipSlots]InspectGear
	TalentRanks [6]uint8
}

var errInspectPayload = errors.New("protocol: malformed inspect payload")

// AppendInspectRequest appends the ExtTagInspectRequest payload: the target PeerID as uint32 little-endian.
func AppendInspectRequest(buf []byte, target uint32) []byte {
	return binary.LittleEndian.AppendUint32(buf, target)
}

// DecodeInspectRequest parses an ExtTagInspectRequest payload.
func DecodeInspectRequest(p []byte) (uint32, error) {
	if len(p) != 4 {
		return 0, errInspectPayload
	}
	return binary.LittleEndian.Uint32(p), nil
}

// AppendInspectResult appends the ExtTagInspectResult payload: PeerID uint32 and Status uint8, then for InspectOK the name (uint8 length + bytes), Class, Level uint8, ItemLevel uint16, per equipment slot the item id (uint8 length + bytes) and Enhance uint8, and the six talent ranks.
func AppendInspectResult(buf []byte, r InspectResult) []byte {
	buf = binary.LittleEndian.AppendUint32(buf, r.PeerID)
	buf = append(buf, r.Status)
	if r.Status != InspectOK {
		return buf
	}
	buf = appendString(buf, clampStr(r.Name, MaxNameLen))
	buf = append(buf, r.Class, r.Level)
	buf = binary.LittleEndian.AppendUint16(buf, r.ItemLevel)
	for _, g := range r.Gear {
		buf = appendString(buf, clampStr(g.ItemID, MaxItemIDLen))
		buf = append(buf, g.Enhance)
	}
	return append(buf, r.TalentRanks[:]...)
}

// DecodeInspectResult parses an ExtTagInspectResult payload, refusing a truncated, oversized or trailing-garbage one.
func DecodeInspectResult(p []byte) (InspectResult, error) {
	r := reader{b: p}
	var out InspectResult
	var err error
	if out.PeerID, err = r.readU32(); err != nil {
		return InspectResult{}, errInspectPayload
	}
	if out.Status, err = r.readU8(); err != nil || out.Status >= InspectStatusCount {
		return InspectResult{}, errInspectPayload
	}
	if out.Status == InspectOK {
		if out.Name, err = r.readBoundedString(MaxNameLen); err != nil {
			return InspectResult{}, errInspectPayload
		}
		if out.Class, err = r.readU8(); err != nil {
			return InspectResult{}, errInspectPayload
		}
		if out.Level, err = r.readU8(); err != nil {
			return InspectResult{}, errInspectPayload
		}
		if out.ItemLevel, err = r.readU16(); err != nil {
			return InspectResult{}, errInspectPayload
		}
		for i := range out.Gear {
			if out.Gear[i].ItemID, err = r.readBoundedString(MaxItemIDLen); err != nil {
				return InspectResult{}, errInspectPayload
			}
			if out.Gear[i].Enhance, err = r.readU8(); err != nil {
				return InspectResult{}, errInspectPayload
			}
		}
		for i := range out.TalentRanks {
			if out.TalentRanks[i], err = r.readU8(); err != nil {
				return InspectResult{}, errInspectPayload
			}
		}
	}
	if r.remaining() != 0 {
		return InspectResult{}, errInspectPayload
	}
	return out, nil
}

// ---- need/greed loot rolls ----

// Loot roll choices (CmdLootRoll Arg, LootRollView.MyChoice, LootRollResult.Choice).
const (
	LootChoiceNone  uint8 = 0 // not answered yet
	LootChoiceNeed  uint8 = 1
	LootChoiceGreed uint8 = 2
	LootChoicePass  uint8 = 3
	LootChoiceCount uint8 = 4
)

// LootRollTimeoutSec is how long party members have to answer a need/greed roll; an unanswered member passes.
const LootRollTimeoutSec = 60

// MaxLootRollViews caps the open rolls and MaxLootRollResults the recent results in one ExtTagLootRolls payload.
const (
	MaxLootRollViews   = 8
	MaxLootRollResults = 4
)

// LootRollView is one open need/greed roll the player may answer. CanNeed is false when the item is not usable by the player's class, so only greed or pass are allowed. SecondsLeft counts down to the timeout on the server clock.
type LootRollView struct {
	ID          uint16
	ItemID      string
	Count       uint16
	CanNeed     bool
	MyChoice    uint8
	SecondsLeft uint8
}

// LootRollResult is the outcome of a finished roll: the winner (empty when everyone passed), the winning choice and d100 roll.
type LootRollResult struct {
	ID     uint16
	ItemID string
	Count  uint16
	Winner string
	Choice uint8
	Roll   uint8
}

// LootRolls is the ExtTagLootRolls payload.
type LootRolls struct {
	Open    []LootRollView
	Results []LootRollResult
}

var errLootRollPayload = errors.New("protocol: malformed loot roll payload")

// AppendLootRolls appends the ExtTagLootRolls payload: an open count uint8 and per roll ID uint16, item id (uint8 length + bytes), Count uint16, flags uint8 (bit 0 CanNeed), MyChoice uint8, SecondsLeft uint8; then a result count uint8 and per result ID uint16, item id, Count uint16, winner name (uint8 length + bytes), Choice uint8 and Roll uint8 (little-endian). Entries past the limits are dropped.
func AppendLootRolls(buf []byte, v LootRolls) []byte {
	open := v.Open[:min(len(v.Open), MaxLootRollViews)]
	buf = append(buf, uint8(len(open)))
	for _, o := range open {
		buf = binary.LittleEndian.AppendUint16(buf, o.ID)
		buf = appendString(buf, clampStr(o.ItemID, MaxItemIDLen))
		buf = binary.LittleEndian.AppendUint16(buf, o.Count)
		flags := uint8(0)
		if o.CanNeed {
			flags = 1
		}
		buf = append(buf, flags, o.MyChoice, o.SecondsLeft)
	}
	res := v.Results[:min(len(v.Results), MaxLootRollResults)]
	buf = append(buf, uint8(len(res)))
	for _, r := range res {
		buf = binary.LittleEndian.AppendUint16(buf, r.ID)
		buf = appendString(buf, clampStr(r.ItemID, MaxItemIDLen))
		buf = binary.LittleEndian.AppendUint16(buf, r.Count)
		buf = appendString(buf, clampStr(r.Winner, MaxNameLen))
		buf = append(buf, r.Choice, r.Roll)
	}
	return buf
}

// DecodeLootRolls parses an ExtTagLootRolls payload, refusing a truncated, oversized or trailing-garbage one.
func DecodeLootRolls(p []byte) (LootRolls, error) {
	r := reader{b: p}
	var out LootRolls
	n, err := r.readU8()
	if err != nil || n > MaxLootRollViews {
		return LootRolls{}, errLootRollPayload
	}
	for range n {
		var o LootRollView
		if o.ID, err = r.readU16(); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		if o.ItemID, err = r.readBoundedString(MaxItemIDLen); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		if o.Count, err = r.readU16(); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		flags, err := r.readU8()
		if err != nil || flags > 1 {
			return LootRolls{}, errLootRollPayload
		}
		o.CanNeed = flags == 1
		if o.MyChoice, err = r.readU8(); err != nil || o.MyChoice >= LootChoiceCount {
			return LootRolls{}, errLootRollPayload
		}
		if o.SecondsLeft, err = r.readU8(); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		out.Open = append(out.Open, o)
	}
	m, err := r.readU8()
	if err != nil || m > MaxLootRollResults {
		return LootRolls{}, errLootRollPayload
	}
	for range m {
		var res LootRollResult
		if res.ID, err = r.readU16(); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		if res.ItemID, err = r.readBoundedString(MaxItemIDLen); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		if res.Count, err = r.readU16(); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		if res.Winner, err = r.readBoundedString(MaxNameLen); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		if res.Choice, err = r.readU8(); err != nil || res.Choice >= LootChoiceCount {
			return LootRolls{}, errLootRollPayload
		}
		if res.Roll, err = r.readU8(); err != nil {
			return LootRolls{}, errLootRollPayload
		}
		out.Results = append(out.Results, res)
	}
	if r.remaining() != 0 {
		return LootRolls{}, errLootRollPayload
	}
	return out, nil
}
