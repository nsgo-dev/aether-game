package protocol

import (
	"encoding/binary"
	"errors"
	"math"
)

// Extension tags of the wave 3 economy range (ExtRangeEconomy, 0x70..0x7F).
const (
	// ExtTagInputAck (Snapshot) acknowledges, per human player of the room, the sequence number of the newest Input the server applied before taking the snapshot and the horizontal speed that input moved the player at, so a client reconciles its predicted position (pkg/client). Payload: AppendInputAcks.
	ExtTagInputAck uint8 = ExtRangeEconomy + 0
	// ExtTagAuctionQuery (Command, CmdEconomyAction with EconActSearchAH) carries an Auction House search. Payload: AppendAuctionQuery.
	ExtTagAuctionQuery uint8 = ExtRangeEconomy + 1
	// ExtTagAuctionResult (ProfileUpdate) describes the Auction House page in EconomyView.Auctions: the search it answers, the page shown, the page count and how many listings matched. Payload: AppendAuctionResult.
	ExtTagAuctionResult uint8 = ExtRangeEconomy + 2
	// ExtTagMailDetail (ProfileUpdate) carries, per letter of EconomyView.Mails, its expiry, whether it returns to a player sender, and the item attachments past the first (the first stays in MailView.ItemID/ItemCount for older clients). Payload: AppendMailDetails.
	ExtTagMailDetail uint8 = ExtRangeEconomy + 3
)

// ---- mail attachments and expiry ----

// MaxMailAttachments is the most item stacks one letter carries.
const MaxMailAttachments = 6

// MailDetail flags.
const (
	// MailFlagPlayer marks a letter from a player: it goes back to the sender if it expires unclaimed.
	MailFlagPlayer uint8 = 1 << 0
	// MailFlagReturned marks a letter that already came back to its sender; it is deleted when it expires.
	MailFlagReturned uint8 = 1 << 1
)

// MailItemView is one item stack attached to a letter.
type MailItemView struct {
	ItemID string
	Count  uint16
	Bound  bool
}

// MailDetail is the ExtTagMailDetail entry of the letter with MailView.ID == ID. ExpiresAt is the expiry in Unix seconds on the server clock (0 = none); Extra lists the item attachments after the first one.
type MailDetail struct {
	ID        uint16
	ExpiresAt uint32
	Flags     uint8
	Extra     []MailItemView
}

var errMailDetailPayload = errors.New("protocol: malformed mail detail payload")

// AppendMailDetails appends the ExtTagMailDetail payload to buf: count uint8 (at most MaxMailItems), then per letter ID uint16, ExpiresAt uint32, Flags uint8, an extra-attachment count uint8 (at most MaxMailAttachments-1) and per attachment the item id (uint8 length + bytes), Count uint16 and a bound byte (little-endian). Entries and attachments past the limits are dropped.
func AppendMailDetails(buf []byte, details []MailDetail) []byte {
	n := min(len(details), MaxMailItems)
	buf = append(buf, uint8(n))
	for _, d := range details[:n] {
		buf = binary.LittleEndian.AppendUint16(buf, d.ID)
		buf = binary.LittleEndian.AppendUint32(buf, d.ExpiresAt)
		buf = append(buf, d.Flags)
		extra := d.Extra[:min(len(d.Extra), MaxMailAttachments-1)]
		buf = append(buf, uint8(len(extra)))
		for _, it := range extra {
			buf = appendString(buf, clampStr(it.ItemID, MaxItemIDLen))
			buf = binary.LittleEndian.AppendUint16(buf, it.Count)
			bound := uint8(0)
			if it.Bound {
				bound = 1
			}
			buf = append(buf, bound)
		}
	}
	return buf
}

// DecodeMailDetails parses an ExtTagMailDetail payload, refusing a truncated, oversized or trailing-garbage one.
func DecodeMailDetails(p []byte) ([]MailDetail, error) {
	r := reader{b: p}
	n, err := r.readU8()
	if err != nil || int(n) > MaxMailItems {
		return nil, errMailDetailPayload
	}
	out := make([]MailDetail, 0, n)
	for range n {
		var d MailDetail
		if d.ID, err = r.readU16(); err != nil {
			return nil, errMailDetailPayload
		}
		if d.ExpiresAt, err = r.readU32(); err != nil {
			return nil, errMailDetailPayload
		}
		if d.Flags, err = r.readU8(); err != nil {
			return nil, errMailDetailPayload
		}
		extra, err := r.readU8()
		if err != nil || int(extra) > MaxMailAttachments-1 {
			return nil, errMailDetailPayload
		}
		for range extra {
			var it MailItemView
			if it.ItemID, err = r.readBoundedString(MaxItemIDLen); err != nil {
				return nil, errMailDetailPayload
			}
			if it.Count, err = r.readU16(); err != nil {
				return nil, errMailDetailPayload
			}
			b, err := r.readU8()
			if err != nil || b > 1 {
				return nil, errMailDetailPayload
			}
			it.Bound = b == 1
			d.Extra = append(d.Extra, it)
		}
		out = append(out, d)
	}
	if r.remaining() != 0 {
		return nil, errMailDetailPayload
	}
	return out, nil
}

// MailAttachments returns every item attachment of m: the legacy first one (MailView.ItemID/ItemCount) followed by d.Extra. d may be the zero MailDetail when the server sent none.
func MailAttachments(m MailView, d MailDetail) []MailItemView {
	var out []MailItemView
	if m.ItemID != "" && m.ItemCount > 0 {
		out = append(out, MailItemView{ItemID: m.ItemID, Count: m.ItemCount})
	}
	return append(out, d.Extra...)
}

// ---- input acknowledgements ----

// MaxInputAcks caps the entries of one ExtTagInputAck payload (10 bytes each). It covers a full default hub shard (50 players); in a larger room the players past it (in PeerID order) get no acknowledgement that tick and their clients keep showing the authoritative position.
const MaxInputAcks = 64

// InputAck is one player's entry of an ExtTagInputAck payload. Speed is the horizontal speed (m/s) the server moved the player at while applying input Seq; it travels in centimeters per second, so it is quantized to 0.01 m/s and capped at 655.35 m/s.
type InputAck struct {
	PeerID uint32
	Seq    uint32
	Speed  float32
}

var errInputAckPayload = errors.New("protocol: malformed input ack payload")

// AppendInputAcks appends the ExtTagInputAck payload for acks to buf: count uint8, then per entry PeerID uint32, Seq uint32 and Speed uint16 (cm/s), little-endian. Entries past MaxInputAcks are dropped.
func AppendInputAcks(buf []byte, acks []InputAck) []byte {
	n := min(len(acks), MaxInputAcks)
	buf = append(buf, uint8(n))
	for _, a := range acks[:n] {
		buf = binary.LittleEndian.AppendUint32(buf, a.PeerID)
		buf = binary.LittleEndian.AppendUint32(buf, a.Seq)
		buf = binary.LittleEndian.AppendUint16(buf, speedCentis(a.Speed))
	}
	return buf
}

func speedCentis(v float32) uint16 {
	if !isFinite(v) || v <= 0 {
		return 0
	}
	return uint16(min(math.MaxUint16, math.Round(float64(v)*100)))
}

// DecodeInputAcks parses an ExtTagInputAck payload, refusing a truncated or oversized one.
func DecodeInputAcks(p []byte) ([]InputAck, error) {
	if len(p) < 1 {
		return nil, errInputAckPayload
	}
	n := int(p[0])
	if n > MaxInputAcks || len(p) != 1+10*n {
		return nil, errInputAckPayload
	}
	out := make([]InputAck, n)
	for i := range n {
		e := p[1+10*i:]
		out[i] = InputAck{
			PeerID: binary.LittleEndian.Uint32(e),
			Seq:    binary.LittleEndian.Uint32(e[4:]),
			Speed:  float32(binary.LittleEndian.Uint16(e[8:])) / 100,
		}
	}
	return out, nil
}

// InputAckFor returns the entry of peer in an ExtTagInputAck payload without allocating. A malformed payload reports no entry.
func InputAckFor(p []byte, peer uint32) (InputAck, bool) {
	if len(p) < 1 {
		return InputAck{}, false
	}
	n := int(p[0])
	if n > MaxInputAcks || len(p) != 1+10*n {
		return InputAck{}, false
	}
	for i := range n {
		e := p[1+10*i:]
		if binary.LittleEndian.Uint32(e) == peer {
			return InputAck{PeerID: peer, Seq: binary.LittleEndian.Uint32(e[4:]), Speed: float32(binary.LittleEndian.Uint16(e[8:])) / 100}, true
		}
	}
	return InputAck{}, false
}

// InputAckFilter trims the ExtTagInputAck field of a room snapshot to one observer's entry, since a client only reconciles its own inputs. The zero value is ready to use and reuses its buffers between calls.
type InputAckFilter struct {
	ext []ExtField
	buf []byte
}

// ForObserver returns ext with its ExtTagInputAck field reduced to peer's entry; the field is dropped when peer has none. ext is not modified; the result is valid until the next call. Without the field, or with a malformed one, ext is returned as is.
func (f *InputAckFilter) ForObserver(ext []ExtField, peer uint32) []ExtField {
	payload, ok := ExtGet(ext, ExtTagInputAck)
	if !ok {
		return ext
	}
	if n := len(payload); n < 1 || n != 1+10*int(payload[0]) || int(payload[0]) > MaxInputAcks {
		return ext
	}
	f.ext = f.ext[:0]
	for _, fld := range ext {
		if fld.Tag != ExtTagInputAck {
			f.ext = append(f.ext, fld)
		}
	}
	if a, ok := InputAckFor(payload, peer); ok {
		f.buf = append(f.buf[:0], 1)
		f.buf = binary.LittleEndian.AppendUint32(f.buf, a.PeerID)
		f.buf = binary.LittleEndian.AppendUint32(f.buf, a.Seq)
		f.buf = binary.LittleEndian.AppendUint16(f.buf, speedCentis(a.Speed))
		f.ext = append(f.ext, ExtField{Tag: ExtTagInputAck, Data: f.buf})
	}
	return f.ext
}

// ---- auction house search ----

// Auction House sort orders (AuctionQuery.Sort).
const (
	AuctionSortNewest    uint8 = 0 // newest listing first (the default)
	AuctionSortPriceAsc  uint8 = 1 // cheapest buyout first
	AuctionSortPriceDesc uint8 = 2 // most expensive buyout first
	AuctionSortName      uint8 = 3 // item name A..Z, then newest
	AuctionSortLevelDesc uint8 = 4 // highest item level first
	AuctionSortTimeLeft  uint8 = 5 // ending soonest first
	AuctionSortCount     uint8 = 6
)

// AuctionRarityAny is the AuctionQuery.Rarity that matches every rarity; 0..4 select common..legendary.
const AuctionRarityAny uint8 = 0xFF

// Auction House category filters (AuctionQuery.Slot) beyond the equipment slot names of items.yaml (weapon, chest, ...): "" matches everything.
const (
	AuctionSlotGear       = "gear"       // any equippable item
	AuctionSlotConsumable = "consumable" // potions, food, scrolls
	AuctionSlotMaterial   = "material"   // crafting materials and gems
)

// Bounds of an AuctionQuery on the wire.
const (
	MaxAuctionQueryName = 48 // bytes of UTF-8
	MaxAuctionQuerySlot = 16
	MaxAuctionQueryIDs  = 16
)

// AuctionQuery is one Auction House search. A listing matches the name filter when Name is a case-insensitive substring of the item's catalog name or id, or when its item id is one of IDs (the client resolves a name typed in its own language to the ids whose localized names contain it, since localization lives in the client); with Name and IDs both empty every name matches. Slot selects an equipment slot name or an AuctionSlot* category; Rarity is 0..4 or AuctionRarityAny; MinLevel and MaxLevel bound the item level (0 = unbounded; items without an item level count as level 0); Sort is an AuctionSort* order; Page is 0-based.
type AuctionQuery struct {
	Name     string
	IDs      []string
	Slot     string
	Rarity   uint8
	MinLevel uint8
	MaxLevel uint8
	Sort     uint8
	Page     uint16
}

// Equal reports whether q and o are the same search.
func (q AuctionQuery) Equal(o AuctionQuery) bool {
	if q.Name != o.Name || q.Slot != o.Slot || q.Rarity != o.Rarity || q.MinLevel != o.MinLevel || q.MaxLevel != o.MaxLevel || q.Sort != o.Sort || q.Page != o.Page || len(q.IDs) != len(o.IDs) {
		return false
	}
	for i := range q.IDs {
		if q.IDs[i] != o.IDs[i] {
			return false
		}
	}
	return true
}

// DefaultAuctionQuery is the search a player starts with: every listing, newest first, first page.
func DefaultAuctionQuery() AuctionQuery {
	return AuctionQuery{Rarity: AuctionRarityAny}
}

// Normalize returns q with out-of-range fields reset: an unknown sort order becomes AuctionSortNewest, a rarity above 4 becomes AuctionRarityAny, swapped level bounds are put in order and the strings are cut to their wire bounds.
func (q AuctionQuery) Normalize() AuctionQuery {
	q.Name = clampStr(q.Name, MaxAuctionQueryName)
	q.Slot = clampStr(q.Slot, MaxAuctionQuerySlot)
	if len(q.IDs) > MaxAuctionQueryIDs {
		q.IDs = q.IDs[:MaxAuctionQueryIDs]
	}
	if q.Sort >= AuctionSortCount {
		q.Sort = AuctionSortNewest
	}
	if q.Rarity > 4 {
		q.Rarity = AuctionRarityAny
	}
	if q.MinLevel > 0 && q.MaxLevel > 0 && q.MinLevel > q.MaxLevel {
		q.MinLevel, q.MaxLevel = q.MaxLevel, q.MinLevel
	}
	return q
}

var errAuctionQueryPayload = errors.New("protocol: malformed auction query payload")

// AppendAuctionQuery appends the ExtTagAuctionQuery payload for q to buf: Name and Slot as uint8 length + UTF-8 bytes, then Rarity, MinLevel, MaxLevel, Sort (uint8 each), Page (uint16 little-endian), and IDs as a uint8 count (at most MaxAuctionQueryIDs) followed by uint8 length + bytes per id.
func AppendAuctionQuery(buf []byte, q AuctionQuery) []byte {
	buf = appendString(buf, clampStr(q.Name, MaxAuctionQueryName))
	buf = appendString(buf, clampStr(q.Slot, MaxAuctionQuerySlot))
	buf = append(buf, q.Rarity, q.MinLevel, q.MaxLevel, q.Sort)
	buf = binary.LittleEndian.AppendUint16(buf, q.Page)
	ids := q.IDs[:min(len(q.IDs), MaxAuctionQueryIDs)]
	buf = append(buf, uint8(len(ids)))
	for _, id := range ids {
		buf = appendString(buf, clampStr(id, MaxItemIDLen))
	}
	return buf
}

// DecodeAuctionQuery parses an ExtTagAuctionQuery payload, refusing a truncated, oversized, non-UTF-8 or overlong one. The result is normalized (AuctionQuery.Normalize).
func DecodeAuctionQuery(p []byte) (AuctionQuery, error) {
	q, rest, err := readAuctionQuery(p)
	if err != nil || len(rest) != 0 {
		return AuctionQuery{}, errAuctionQueryPayload
	}
	return q, nil
}

func readAuctionQuery(p []byte) (AuctionQuery, []byte, error) {
	r := reader{b: p}
	var q AuctionQuery
	var err error
	if q.Name, err = r.readBoundedString(MaxAuctionQueryName); err != nil {
		return AuctionQuery{}, nil, errAuctionQueryPayload
	}
	if q.Slot, err = r.readBoundedString(MaxAuctionQuerySlot); err != nil {
		return AuctionQuery{}, nil, errAuctionQueryPayload
	}
	if r.remaining() < 7 {
		return AuctionQuery{}, nil, errAuctionQueryPayload
	}
	q.Rarity, _ = r.readU8()
	q.MinLevel, _ = r.readU8()
	q.MaxLevel, _ = r.readU8()
	q.Sort, _ = r.readU8()
	q.Page, _ = r.readU16()
	n, _ := r.readU8()
	if n > MaxAuctionQueryIDs {
		return AuctionQuery{}, nil, errAuctionQueryPayload
	}
	for range n {
		id, err := r.readBoundedString(MaxItemIDLen)
		if err != nil {
			return AuctionQuery{}, nil, errAuctionQueryPayload
		}
		q.IDs = append(q.IDs, id)
	}
	return q.Normalize(), p[r.pos:], nil
}

// AuctionResult describes the Auction House page a ProfileUpdate carries: the search it answers (with the page actually shown), the page count and the number of matching listings.
type AuctionResult struct {
	Query AuctionQuery
	Pages uint16
	Total uint16
}

// AppendAuctionResult appends the ExtTagAuctionResult payload for v to buf: the AppendAuctionQuery encoding of Query, then Pages and Total (uint16 little-endian each).
func AppendAuctionResult(buf []byte, v AuctionResult) []byte {
	buf = AppendAuctionQuery(buf, v.Query)
	buf = binary.LittleEndian.AppendUint16(buf, v.Pages)
	return binary.LittleEndian.AppendUint16(buf, v.Total)
}

// DecodeAuctionResult parses an ExtTagAuctionResult payload, refusing a truncated or malformed one.
func DecodeAuctionResult(p []byte) (AuctionResult, error) {
	q, rest, err := readAuctionQuery(p)
	if err != nil || len(rest) != 4 {
		return AuctionResult{}, errAuctionQueryPayload
	}
	return AuctionResult{Query: q, Pages: binary.LittleEndian.Uint16(rest), Total: binary.LittleEndian.Uint16(rest[2:])}, nil
}
