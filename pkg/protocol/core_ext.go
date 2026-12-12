package protocol

import "encoding/binary"

// Core-loop extension tags (ExtRangeCoreLoop, 0x60..0x6F): leveling, talents, durability, consumable cooldowns and the weekly endgame ledger. Older clients skip the field.
const (
	// ExtTagCoreLoop (ProfileUpdate) carries the local character's CoreLoopView. Payload: AppendCoreLoop.
	ExtTagCoreLoop uint8 = ExtRangeCoreLoop + 0
	// ExtTagServerTime (Welcome) is the server clock at the moment the Welcome was sent, in Unix milliseconds UTC, so the client can show reset timers on the server's clock. Payload: AppendServerTime.
	ExtTagServerTime uint8 = ExtRangeCoreLoop + 1
)

// AppendServerTime appends the ExtTagServerTime payload: the server clock in Unix milliseconds as int64 little-endian.
func AppendServerTime(buf []byte, unixMilli int64) []byte {
	return binary.LittleEndian.AppendUint64(buf, uint64(unixMilli))
}

// DecodeServerTime parses an ExtTagServerTime payload, refusing one that is not exactly 8 bytes.
func DecodeServerTime(p []byte) (int64, bool) {
	if len(p) != 8 {
		return 0, false
	}
	return int64(binary.LittleEndian.Uint64(p)), true
}

// WelcomeServerTime returns the server clock carried by a Welcome's ExtTagServerTime field, in Unix milliseconds; ok is false for a Welcome from an older server without it.
func WelcomeServerTime(w Welcome) (unixMilli int64, ok bool) {
	raw, found := ExtGet(w.Ext, ExtTagServerTime)
	if !found {
		return 0, false
	}
	return DecodeServerTime(raw)
}

// Repair sub-actions of CmdShopAction. A repair is served by a repair NPC (data/stats.yaml durability.repairNPCs) within its range.
const (
	// ShopActRepairSlotBase + i repairs equipment slot i (0..EquipSlots-1).
	ShopActRepairSlotBase uint8 = 180
	// ShopActRepairAll repairs every equipment slot.
	ShopActRepairAll uint8 = 241
)

// DurabilityView is the durability of every equipment slot (Max 0 = the slot has no durability) and the gold price of repairing them all.
type DurabilityView struct {
	Cur        [EquipSlots]uint8
	Max        [EquipSlots]uint8
	RepairCost uint32
}

// ItemCooldownView is the remaining shared cooldown of one consumable category (data/stats.yaml consumables.categories).
type ItemCooldownView struct {
	Category     string
	RemainingDsc uint16 // tenths of a second
}

// CoreLoopView is the core-loop state of the local character.
type CoreLoopView struct {
	LevelCap           uint8
	TalentPointsEarned uint8
	TalentPointsSpent  uint8
	RespecCost         uint32 // gold price of refunding every talent point; 0 when none is spent
	Durability         DurabilityView
	// EndgameDungeonLeft is how many endgame ladder pieces 5-player dungeon runs still pay this week.
	EndgameDungeonLeft uint8
	Cooldowns          []ItemCooldownView
}

// coreLoopVersion is the first byte of an ExtTagCoreLoop payload.
const coreLoopVersion = 1

// MaxItemCooldowns caps CoreLoopView.Cooldowns; maxCooldownCategoryLen caps one category name.
const (
	MaxItemCooldowns       = 16
	maxCooldownCategoryLen = 32
)

// AppendCoreLoop appends the ExtTagCoreLoop payload: version uint8, LevelCap, TalentPointsEarned, TalentPointsSpent uint8, RespecCost uint32, Durability.Cur and Durability.Max (EquipSlots bytes each), Durability.RepairCost uint32, EndgameDungeonLeft uint8, then a cooldown count uint8 and per cooldown a name length uint8, the name and RemainingDsc uint16 (little-endian). Cooldowns past MaxItemCooldowns or with names longer than 32 bytes are dropped.
func AppendCoreLoop(buf []byte, v CoreLoopView) []byte {
	buf = append(buf, coreLoopVersion, v.LevelCap, v.TalentPointsEarned, v.TalentPointsSpent)
	buf = binary.LittleEndian.AppendUint32(buf, v.RespecCost)
	buf = append(buf, v.Durability.Cur[:]...)
	buf = append(buf, v.Durability.Max[:]...)
	buf = binary.LittleEndian.AppendUint32(buf, v.Durability.RepairCost)
	buf = append(buf, v.EndgameDungeonLeft)
	var cds []ItemCooldownView
	for _, c := range v.Cooldowns {
		if len(cds) == MaxItemCooldowns {
			break
		}
		if c.Category != "" && len(c.Category) <= maxCooldownCategoryLen {
			cds = append(cds, c)
		}
	}
	buf = append(buf, uint8(len(cds)))
	for _, c := range cds {
		buf = append(buf, uint8(len(c.Category)))
		buf = append(buf, c.Category...)
		buf = binary.LittleEndian.AppendUint16(buf, c.RemainingDsc)
	}
	return buf
}

// coreLoopFixedLen is the length of an ExtTagCoreLoop payload up to and including the cooldown count.
const coreLoopFixedLen = 4 + 4 + 2*EquipSlots + 4 + 1 + 1

// DecodeCoreLoop parses an ExtTagCoreLoop payload. It refuses an unknown version, a truncated payload, trailing bytes, more than MaxItemCooldowns cooldowns, empty or over-long category names, and a slot whose current durability exceeds its maximum.
func DecodeCoreLoop(payload []byte) (CoreLoopView, bool) {
	if len(payload) < coreLoopFixedLen || payload[0] != coreLoopVersion {
		return CoreLoopView{}, false
	}
	var v CoreLoopView
	v.LevelCap, v.TalentPointsEarned, v.TalentPointsSpent = payload[1], payload[2], payload[3]
	off := 4
	v.RespecCost = binary.LittleEndian.Uint32(payload[off:])
	off += 4
	copy(v.Durability.Cur[:], payload[off:off+EquipSlots])
	off += EquipSlots
	copy(v.Durability.Max[:], payload[off:off+EquipSlots])
	off += EquipSlots
	for i := range EquipSlots {
		if v.Durability.Cur[i] > v.Durability.Max[i] {
			return CoreLoopView{}, false
		}
	}
	v.Durability.RepairCost = binary.LittleEndian.Uint32(payload[off:])
	off += 4
	v.EndgameDungeonLeft = payload[off]
	off++
	n := int(payload[off])
	off++
	if n > MaxItemCooldowns {
		return CoreLoopView{}, false
	}
	if n > 0 {
		v.Cooldowns = make([]ItemCooldownView, 0, n)
	}
	for range n {
		if off >= len(payload) {
			return CoreLoopView{}, false
		}
		l := int(payload[off])
		off++
		if l == 0 || l > maxCooldownCategoryLen || off+l+2 > len(payload) {
			return CoreLoopView{}, false
		}
		name := string(payload[off : off+l])
		off += l
		v.Cooldowns = append(v.Cooldowns, ItemCooldownView{Category: name, RemainingDsc: binary.LittleEndian.Uint16(payload[off:])})
		off += 2
	}
	if off != len(payload) {
		return CoreLoopView{}, false
	}
	return v, true
}

// CoreLoopOf returns the CoreLoopView carried by a ProfileUpdate extension block.
func CoreLoopOf(ext []ExtField) (CoreLoopView, bool) {
	raw, ok := ExtGet(ext, ExtTagCoreLoop)
	if !ok {
		return CoreLoopView{}, false
	}
	return DecodeCoreLoop(raw)
}

// SlotLow reports whether slot i has durability and is at or under lowPct of its maximum.
func (d DurabilityView) SlotLow(i int, lowPct float64) bool {
	if i < 0 || i >= EquipSlots || d.Max[i] == 0 {
		return false
	}
	return float64(d.Cur[i]) <= float64(d.Max[i])*lowPct
}
