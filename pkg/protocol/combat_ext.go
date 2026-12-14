package protocol

import (
	"encoding/binary"
	"math"
)

// Cast failure reason codes. The server sends one in CombatEvent.Value of every EventCastFail (Label keeps a Chinese fallback for clients that predate the codes); the client shows the localized reason.
const (
	CastFailGeneric        uint8 = 0  // no specific code; show Label
	CastFailOutOfRange     uint8 = 1  // target farther than the skill's range
	CastFailLineOfSight    uint8 = 2  // terrain blocks the line between caster and target
	CastFailCooldown       uint8 = 3  // the skill is on cooldown
	CastFailGlobalCooldown uint8 = 4  // the global cooldown is still running
	CastFailNoMana         uint8 = 5  // not enough mana
	CastFailNoEnergy       uint8 = 6  // not enough elemental energy for a burst
	CastFailDead           uint8 = 7  // the caster is dead
	CastFailStunned        uint8 = 8  // the caster is stunned
	CastFailSilenced       uint8 = 9  // the caster is silenced
	CastFailInvalidTarget  uint8 = 10 // no valid target (none selected, dead, friendly, or not attackable)
	CastFailSafeZone       uint8 = 11 // attacks are not allowed inside the Sanctuary Town safe zone
	CastFailPotionCooldown uint8 = 12 // the shared potion cooldown is running
	// CastFailReasonCount is one past the highest reason code.
	CastFailReasonCount uint8 = 13
)

// Combat log event kinds (CombatEvent.Kind), after EventAchievement. Older clients ignore kinds they do not know. Player peer IDs and enemy entity IDs overlap (the dungeon boss is entity 1), so each kind fixes which one TargetID is.
const (
	// EventDeath: the player TargetID (peer) died; Label names the killing blow.
	EventDeath uint8 = 20
	// EventKill: the enemy TargetID (entity) died; SourcePeer is the killing player when known.
	EventKill uint8 = 21
	// EventBuffApplied: the effect Label (stats.yaml name) started on the player TargetID (peer) from SourcePeer (0 = the world or an enemy); Value is its duration in seconds.
	EventBuffApplied uint8 = 22
	// EventDebuffApplied: the effect Label started on the enemy TargetID (entity) from SourcePeer; Value is its duration in seconds.
	EventDebuffApplied uint8 = 23
	// CombatEventKindCount is one past the highest combat event kind.
	CombatEventKindCount uint8 = 24
)

// EventDodge labels. A dodge or an immunity normally lands on a player (TargetID is a peer); CCImmuneLabelBoss marks the boss (TargetID is BossEntityID) shrugging off crowd control.
const (
	DodgeLabel          = "Dodge"    // the player evaded the hit (dash i-frames or a dodge roll)
	CCImmuneLabelPlayer = "Immune"   // the player is immune (respawn protection or PvP diminishing returns immunity)
	CCImmuneLabelBoss   = "CCImmune" // the boss ignored crowd control outside its exception list
)

// Combat rules commands. Command kinds 0xC0..0xC7 are reserved for the combat rules work stream.
const (
	// CmdCombatAction carries a CombatAct* sub-action in Arg.
	CmdCombatAction uint8 = 0xC0
)

// Sub-actions of CmdCombatAction.
const (
	// CombatActRelease releases a dead player's spirit: open-world deaths respawn at the nearest unlocked waypoint (or the town graveyard), dungeon deaths at the instance entrance.
	CombatActRelease uint8 = 0
	// CombatActResurrect casts Radiant Resurrection (healer classes) on the selected dead ally, or the nearest dead group member in range.
	CombatActResurrect uint8 = 1
)

// ShopActVendorBuyBase (CmdShopAction) buys offer Arg-ShopActVendorBuyBase (0..31) of the vendor whose index+1 is Command.Ref; it is how currency (Honor, Valor) offers are bought. Gold items keep CmdBuyItem / ShopActBuy5Base with their shop.yaml index.
const ShopActVendorBuyBase uint8 = 200

// MaxVendorOffers caps the offers one vendor lists.
const MaxVendorOffers = 32

// Combat rules buff kinds (BuffView.Kind).
const (
	BuffRespawnShield uint8 = 60  // 复生庇护：复活后短暂免疫伤害，攻击即解除
	BuffWeakened      uint8 = 176 // 虚弱：死亡代价，伤害与治疗 -25%
	BuffStunned       uint8 = 177 // 昏迷：无法移动与施法
	BuffRooted        uint8 = 178 // 定身：无法移动
	BuffSilenced      uint8 = 179 // 沉默：无法施放技能
)

// Combat rules extension tags (0x30..0x3F).
const (
	// ExtTagCombatStats (ProfileUpdate) carries the server-computed character stats shown on the character panel. Payload: AppendCombatStats.
	ExtTagCombatStats uint8 = ExtRangeCombatRules + 0
	// ExtTagDeathState (ProfileUpdate) carries the local player's death state: seconds until auto-release and the resurrection cooldown. Payload: AppendDeathState.
	ExtTagDeathState uint8 = ExtRangeCombatRules + 1
)

// CombatStatsView is the server-computed stat sheet of a character (pkg/progression/stats.go formulas).
type CombatStatsView struct {
	Attack           float32 // attack rating (100 = x1.00 damage)
	Healing          float32 // healing rating (100 = x1.00 healing)
	MaxHealth        float32
	Defense          float32 // defense rating
	Mitigation       float32 // incoming damage reduction from defense, 0..1
	CritChance       float32 // 0..1
	CritDamage       float32 // crit damage multiplier
	Haste            float32 // cooldown reduction, 0..1
	ElementalMastery float32 // reaction damage multiplier
	Dodge            float32 // 0..1
}

const combatStatsFields = 10

func (v CombatStatsView) fields() [combatStatsFields]float32 {
	return [combatStatsFields]float32{v.Attack, v.Healing, v.MaxHealth, v.Defense, v.Mitigation, v.CritChance, v.CritDamage, v.Haste, v.ElementalMastery, v.Dodge}
}

// AppendCombatStats appends the ExtTagCombatStats payload: count uint8, then count little-endian float32 values in CombatStatsView field order. Newer servers may append fields; decoders read the ones they know.
func AppendCombatStats(buf []byte, v CombatStatsView) []byte {
	f := v.fields()
	buf = append(buf, combatStatsFields)
	for _, x := range f {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(x))
	}
	return buf
}

// DecodeCombatStats parses an ExtTagCombatStats payload. It refuses a truncated payload, fewer fields than this build knows, and non-finite values.
func DecodeCombatStats(payload []byte) (CombatStatsView, bool) {
	if len(payload) < 1 {
		return CombatStatsView{}, false
	}
	n := int(payload[0])
	if n < combatStatsFields || len(payload) != 1+4*n {
		return CombatStatsView{}, false
	}
	var f [combatStatsFields]float32
	for i := range f {
		x := math.Float32frombits(binary.LittleEndian.Uint32(payload[1+4*i:]))
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return CombatStatsView{}, false
		}
		f[i] = x
	}
	return CombatStatsView{f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[8], f[9]}, true
}

// DeathStateView reports a dead player's release timer and the local healer's resurrection cooldown.
type DeathStateView struct {
	Dead           bool
	AutoReleaseSec uint16 // seconds until the automatic release; 0 when alive
	ResurrectCDSec uint16 // seconds until Radiant Resurrection is ready again; 0 when ready or not a healer
}

// AppendDeathState appends the ExtTagDeathState payload: flags uint8 (bit 0 dead), auto-release seconds uint16, resurrection cooldown seconds uint16.
func AppendDeathState(buf []byte, v DeathStateView) []byte {
	var flags uint8
	if v.Dead {
		flags |= 1
	}
	buf = append(buf, flags)
	buf = binary.LittleEndian.AppendUint16(buf, v.AutoReleaseSec)
	return binary.LittleEndian.AppendUint16(buf, v.ResurrectCDSec)
}

// DecodeDeathState parses an ExtTagDeathState payload.
func DecodeDeathState(payload []byte) (DeathStateView, bool) {
	if len(payload) != 5 || payload[0]&^1 != 0 {
		return DeathStateView{}, false
	}
	return DeathStateView{
		Dead:           payload[0]&1 != 0,
		AutoReleaseSec: binary.LittleEndian.Uint16(payload[1:]),
		ResurrectCDSec: binary.LittleEndian.Uint16(payload[3:]),
	}, true
}
