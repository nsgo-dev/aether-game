package progression

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/bits"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

const (
	// MinKeystoneLevel and MaxKeystoneLevel bound Mythic Ascent keystone levels.
	MinKeystoneLevel uint8 = 2
	MaxKeystoneLevel uint8 = 15

	// Weekly Raid 3/3 full-clear Vault rewards.
	RaidVaultGold   = 600
	RaidVaultXP     = 500
	RaidVaultShards = 12
	RaidVaultGem    = "gem-diamond"

	// Weekly 5-Player Dungeon Progress Vault threshold & rewards.
	DungeonVaultTarget = 3
	DungeonVaultGold   = 360
	DungeonVaultXP     = 320
	DungeonVaultShards = 8
	DungeonVaultGem    = "gem-amethyst"

	// RaidLockoutResetCost is the gold charged for a paid weekly raid lockout reset.
	RaidLockoutResetCost = 500
	// MaxRaidResetsPerWeek caps paid raid lockout resets per weekly lockout cycle.
	MaxRaidResetsPerWeek uint8 = 1
	// LockedBossTokenShards is the small token (Aether Shards) granted for a boss kill that is already looted this lockout.
	LockedBossTokenShards = 1
)

// InstanceState holds one character's persisted 5-player Mythic Ascent keystone, 10-player Raid weekly boss defeat lockouts, Mythic dungeon loot lockouts, and Weekly Instance Vault claims.
type InstanceState struct {
	LockoutCycle        string    `json:"lockoutCycle,omitempty"`
	LockoutID           uint32    `json:"lockoutID,omitempty"`
	RaidBossMask        [4]uint8  `json:"raidBossMask,omitempty"`
	RaidClears          [4]uint16 `json:"raidClears,omitempty"`
	SelectedKeyLevel    uint8     `json:"selectedKeyLevel,omitempty"` // level the owned keystone is run at (MinKeystoneLevel..KeystoneLevel); 0 without a keystone
	BestKeyLevel        uint8     `json:"bestKeyLevel,omitempty"`     // highest keystone level completed in time
	WeeklyClears        uint8     `json:"weeklyClears,omitempty"`
	RaidChestClaimed    bool      `json:"raidChestClaimed,omitempty"`
	DungeonVaultClaimed bool      `json:"dungeonVaultClaimed,omitempty"`
	KeystoneLevel       uint8     `json:"keystoneLevel,omitempty"`   // owned Mythic Ascent keystone level; 0 = no keystone
	KeystoneWing        uint8     `json:"keystoneWing,omitempty"`    // 5-player wing (0..FivePlayerWingCount-1) the owned keystone opens
	DungeonLockMask     uint8     `json:"dungeonLockMask,omitempty"` // weekly Mythic 5-player loot lockout, one bit per wing
	RaidResetsUsed      uint8     `json:"raidResetsUsed,omitempty"`  // paid raid lockout resets used in this weekly cycle
}

func computeLockoutID(name, weekKey string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name + ":" + weekKey))
	return 10000 + (h.Sum32() % 89999)
}

func (p *Profile) initInstanceState(now time.Time) {
	wk := data.LockoutCycleKey(now)
	if p.Instance.LockoutCycle == "" {
		p.Instance.LockoutCycle = wk
	}
	if p.Instance.LockoutID == 0 {
		p.Instance.LockoutID = computeLockoutID(p.Name, p.Instance.LockoutCycle)
	}
	p.normalizeKeystone()
}

// normalizeKeystone keeps the owned keystone and its selected run level consistent. Saves from before owned keystones carry a freely chosen SelectedKeyLevel and no KeystoneLevel; that selection is dropped because it was never earned.
func (p *Profile) normalizeKeystone() {
	in := &p.Instance
	if in.KeystoneLevel == 0 {
		in.SelectedKeyLevel = 0
		in.KeystoneWing = 0
		return
	}
	in.KeystoneLevel = min(max(in.KeystoneLevel, MinKeystoneLevel), MaxKeystoneLevel)
	in.KeystoneWing %= data.FivePlayerWingCount
	if in.SelectedKeyLevel < MinKeystoneLevel || in.SelectedKeyLevel > in.KeystoneLevel {
		in.SelectedKeyLevel = in.KeystoneLevel
	}
}

// EnsureInstanceCycle resets weekly Raid lockouts and Weekly Vault claims when now has passed the configured weekly reset (data.LockoutResetWeekday at data.LockoutResetHourUTC UTC) after the cycle the lockouts were recorded in. Cycles only move forward: a clock that reads an earlier cycle than the saved one (a restart with a skewed clock, a profile loaded with the wall clock while the simulation runs on an injected one) keeps the saved lockouts instead of handing out a fresh week.
func (p *Profile) EnsureInstanceCycle(now time.Time) bool {
	wk := data.LockoutCycleKey(now)
	if p.Instance.LockoutCycle == "" {
		p.initInstanceState(now)
		return false
	}
	if wk <= p.Instance.LockoutCycle {
		p.initInstanceState(now)
		return false
	}
	p.Instance.LockoutCycle = wk
	p.Instance.LockoutID = computeLockoutID(p.Name, wk)
	p.Instance.RaidBossMask = [4]uint8{}
	p.Instance.WeeklyClears = 0
	p.Instance.RaidChestClaimed = false
	p.Instance.DungeonVaultClaimed = false
	p.Instance.DungeonLockMask = 0
	p.Instance.RaidResetsUsed = 0
	p.normalizeKeystone()
	return true
}

// HasKeystone reports whether the character owns a Mythic Ascent keystone.
func (p *Profile) HasKeystone() bool { return p.Instance.KeystoneLevel >= MinKeystoneLevel }

// Keystone returns the owned keystone level and the 5-player wing it opens; ok is false without a keystone.
func (p *Profile) Keystone() (level, wing uint8, ok bool) {
	if !p.HasKeystone() {
		return 0, 0, false
	}
	return p.Instance.KeystoneLevel, p.Instance.KeystoneWing % data.FivePlayerWingCount, true
}

// GrantKeystone replaces the owned keystone with one of level (clamped to +2..+15) for 5-player wing, and selects it at full level.
func (p *Profile) GrantKeystone(level, wing uint8) {
	p.Instance.KeystoneLevel = min(max(level, MinKeystoneLevel), MaxKeystoneLevel)
	p.Instance.KeystoneWing = wing % data.FivePlayerWingCount
	p.Instance.SelectedKeyLevel = p.Instance.KeystoneLevel
}

// SetKeystoneLevel selects the level the owned keystone is run at: anything from +2 up to the owned level. Without a keystone nothing changes and 0 is returned.
func (p *Profile) SetKeystoneLevel(level uint8) uint8 {
	if !p.HasKeystone() {
		p.Instance.SelectedKeyLevel = 0
		return 0
	}
	p.Instance.SelectedKeyLevel = min(max(level, MinKeystoneLevel), p.Instance.KeystoneLevel)
	return p.Instance.SelectedKeyLevel
}

// ActiveKeystoneLevel returns the level the owned keystone will be run at, or 0 without a keystone.
func (p *Profile) ActiveKeystoneLevel() uint8 {
	if !p.HasKeystone() {
		return 0
	}
	if p.Instance.SelectedKeyLevel < MinKeystoneLevel || p.Instance.SelectedKeyLevel > p.Instance.KeystoneLevel {
		return p.Instance.KeystoneLevel
	}
	return p.Instance.SelectedKeyLevel
}

// KeystoneUpgradeLevels returns how many levels a keystone run that took elapsedSec of a limitSec timer upgrades by: +3 within 60% of the timer, +2 within 80%, +1 in time, and 0 when the timer ran out.
func KeystoneUpgradeLevels(elapsedSec, limitSec float64) uint8 {
	if limitSec <= 0 || elapsedSec > limitSec {
		return 0
	}
	switch {
	case elapsedSec <= limitSec*0.6:
		return 3
	case elapsedSec <= limitSec*0.8:
		return 2
	default:
		return 1
	}
}

// Keystone reward scaling: every level above the +2 minimum adds KeystoneGoldPerLevel gold and one aether shard per KeystoneLevelsPerShard levels on top of the Mythic Ascent boss reward; an over-time run pays half of that bonus.
const (
	KeystoneGoldPerLevel   = 30
	KeystoneLevelsPerShard = 2
)

// KeystoneRewardBonus returns the extra gold and aether shards a finished keystone run at level pays each participant.
func KeystoneRewardBonus(level uint8, timed bool) (gold, shards int) {
	above := int(min(max(level, MinKeystoneLevel), MaxKeystoneLevel) - MinKeystoneLevel)
	gold = above * KeystoneGoldPerLevel
	shards = above / KeystoneLevelsPerShard
	if !timed {
		gold /= 2
		shards /= 2
	}
	return gold, shards
}

// GrantKeystoneRewardBonus credits KeystoneRewardBonus for a run at level to the profile and returns what was granted.
func (p *Profile) GrantKeystoneRewardBonus(level uint8, timed bool) (gold, shards int) {
	gold, shards = KeystoneRewardBonus(level, timed)
	gold = p.CreditGold(gold)
	if shards > 0 {
		p.AddBagItemOrMail("aether-shard", shards, "秘境钥石", "钥石层数奖励补发")
	}
	return gold, shards
}

// CompleteKeystone settles the owner's keystone after its run at runLevel finished: upgrade > 0 raises the key by that many levels from runLevel (capped at +15) and records the timed level, upgrade == 0 (over time) depletes it one level from runLevel (floored at +2). Either way the key moves to nextWing. Returns the new keystone level.
func (p *Profile) CompleteKeystone(runLevel, upgrade, nextWing uint8) uint8 {
	runLevel = min(max(runLevel, MinKeystoneLevel), MaxKeystoneLevel)
	next := runLevel
	if upgrade > 0 {
		next = min(MaxKeystoneLevel, runLevel+upgrade)
		if runLevel > p.Instance.BestKeyLevel {
			p.Instance.BestKeyLevel = runLevel
		}
	} else if next > MinKeystoneLevel {
		next--
	}
	p.GrantKeystone(next, nextWing)
	return next
}

// DepleteKeystone lowers the owned keystone one level below runLevel (floored at +2) after its run was abandoned. The key keeps its wing. Returns the new level, or 0 without a keystone.
func (p *Profile) DepleteKeystone(runLevel uint8) uint8 {
	if !p.HasKeystone() {
		return 0
	}
	next := min(max(runLevel, MinKeystoneLevel), p.Instance.KeystoneLevel)
	if next > MinKeystoneLevel {
		next--
	}
	p.GrantKeystone(next, p.Instance.KeystoneWing)
	return next
}

// encounterWing returns the encounter index of enc in the bundle catalog.
func (p *Profile) encounterWing(enc data.EncounterDef) (uint8, bool) {
	if p.bundle == nil {
		return 0, false
	}
	for i, e := range p.bundle.Encounters.Encounters {
		if e.ID == enc.ID {
			return uint8(i), true
		}
	}
	return 0, false
}

// BossLootLocked reports whether this character already looted enc on difficulty in the current weekly lockout. Raid bosses lock on every difficulty; 5-player wings lock on Mythic only (Normal and Heroic dungeons are unlimited, Mythic Ascent is gated by owned keystones instead).
func (p *Profile) BossLootLocked(enc data.EncounterDef, difficulty uint8) bool {
	d := difficulty % data.DifficultyCount
	if enc.IsRaid {
		return p.Instance.RaidBossMask[d]&(1<<uint(enc.RaidBossIdx%data.RaidBossCount)) != 0
	}
	if d != data.DiffMythic {
		return false
	}
	wing, ok := p.encounterWing(enc)
	return ok && wing < data.FivePlayerWingCount && p.Instance.DungeonLockMask&(1<<wing) != 0
}

// OnLockedBossDefeated credits a boss kill that this character has already looted this lockout: quest progress still counts, but instead of loot, gold and currencies it grants only a small Aether Shard token.
func (p *Profile) OnLockedBossDefeated(bossID string) RewardSummary {
	p.pendingCompleted = nil
	p.pendingXP = 0
	drops := []loot.Drop{{Item: "aether-shard", Count: LockedBossTokenShards}}
	p.grantItem("aether-shard", LockedBossTokenShards, "副本战利品", "锁定首领纪念碎片补发")
	p.Quests.Handle(quest.Collected{Item: "aether-shard", Amount: LockedBossTokenShards}.Event())
	p.Quests.Handle(quest.Defeated{Enemy: bossID, Amount: 1}.Event())
	p.Quests.Handle(quest.Defeated{Enemy: "any-dungeon-boss", Amount: 1}.Event())
	xp := p.pendingXP
	leveled := false
	if xp > 0 {
		leveled = p.AddXP(xp)
	}
	return RewardSummary{
		Drops:           drops,
		CompletedQuests: append([]string(nil), p.pendingCompleted...),
		XPGained:        xp,
		LeveledUp:       leveled,
	}
}

// RecordInstanceClear records a looted 5-player Dungeon or 10-player Raid boss victory, updating personal speedrun records, weekly Raid boss and Mythic dungeon lockouts, the Mythic Ascent best timed level, and weekly Dungeon Vault progress. timedKeyLevel is the keystone level of a Mythic Ascent run finished in time, 0 otherwise. Callers must skip this for kills that BossLootLocked reports, so repeat kills never advance weekly progress.
func (p *Profile) RecordInstanceClear(enc data.EncounterDef, difficulty uint8, timedKeyLevel uint8, clearSec float32) (newBest bool, raidBossNew bool) {
	d := difficulty % data.DifficultyCount
	newBest = p.RecordDungeonClear(enc.ID, d, clearSec)
	if p.Instance.WeeklyClears < 99 {
		p.Instance.WeeklyClears++
	}
	if enc.IsRaid {
		bossBit := uint8(1 << uint(enc.RaidBossIdx%data.RaidBossCount))
		if p.Instance.RaidBossMask[d]&bossBit == 0 {
			raidBossNew = true
			p.Instance.RaidBossMask[d] |= bossBit
		}
		if p.Instance.RaidClears[d] < 65535 {
			p.Instance.RaidClears[d]++
		}
	} else if d == data.DiffMythic {
		if wing, ok := p.encounterWing(enc); ok && wing < data.FivePlayerWingCount {
			p.Instance.DungeonLockMask |= 1 << wing
		}
	}
	if d == data.DiffAscent && timedKeyLevel >= MinKeystoneLevel && timedKeyLevel > p.Instance.BestKeyLevel {
		p.Instance.BestKeyLevel = min(timedKeyLevel, MaxKeystoneLevel)
	}
	return newBest, raidBossNew
}

// NextUndefeatedRaidBoss returns the first undefeated Raid boss index (0..2) for diff,
// or 0 if all 3 bosses are already defeated in the current lockout.
func (p *Profile) NextUndefeatedRaidBoss(diff uint8) uint8 {
	mask := p.Instance.RaidBossMask[diff%data.DifficultyCount]
	for b := uint8(0); b < data.RaidBossCount; b++ {
		if mask&(1<<b) == 0 {
			return b
		}
	}
	return 0
}

// RaidDefeatedCount returns how many of the 3 Raid bosses are defeated on diff in this lockout.
func (p *Profile) RaidDefeatedCount(diff uint8) int {
	return bits.OnesCount8(p.Instance.RaidBossMask[diff%data.DifficultyCount] & 0x07)
}

// AnyDifficultyRaidFullCleared reports whether all 3 Raid bosses (0b111) have been defeated on any difficulty.
func (p *Profile) AnyDifficultyRaidFullCleared() bool {
	for _, mask := range p.Instance.RaidBossMask {
		if mask&0x07 == 0x07 {
			return true
		}
	}
	return false
}

// ResetRaidLockout is a paid reset of the current 10-player Raid boss lockout across all difficulties: it costs RaidLockoutResetCost gold, is limited to MaxRaidResetsPerWeek per weekly cycle, and issues a fresh lockout ID. The weekly Raid Vault claim is not reset.
func (p *Profile) ResetRaidLockout() (uint32, error) {
	if p.Instance.RaidBossMask == [4]uint8{} {
		return 0, fmt.Errorf("progression: raid lockout has no defeated bosses to reset")
	}
	if p.Instance.RaidResetsUsed >= MaxRaidResetsPerWeek {
		return 0, fmt.Errorf("progression: raid lockout already reset %d/%d times this week", p.Instance.RaidResetsUsed, MaxRaidResetsPerWeek)
	}
	if p.Gold < RaidLockoutResetCost {
		return 0, fmt.Errorf("progression: raid lockout reset costs %d gold, have %d", RaidLockoutResetCost, p.Gold)
	}
	p.Gold -= RaidLockoutResetCost
	p.Instance.RaidResetsUsed++
	p.Instance.RaidBossMask = [4]uint8{}
	p.Instance.LockoutID++
	if p.Instance.LockoutID < 10000 {
		p.Instance.LockoutID = computeLockoutID(p.Name, p.Instance.LockoutCycle) + 1
	}
	return p.Instance.LockoutID, nil
}

// ClaimRaidWeeklyChest awards the 3/3 Weekly Raid Full-Clear Vault once per weekly lockout.
func (p *Profile) ClaimRaidWeeklyChest() (gold, xp, shards int, leveled bool, err error) {
	if !p.AnyDifficultyRaidFullCleared() {
		return 0, 0, 0, false, fmt.Errorf("progression: defeat all 3 raid bosses to unlock weekly raid vault")
	}
	if p.Instance.RaidChestClaimed {
		return 0, 0, 0, false, fmt.Errorf("progression: weekly raid vault already claimed")
	}
	p.Instance.RaidChestClaimed = true
	p.creditGold(RaidVaultGold)
	p.grantItem("aether-shard", RaidVaultShards, "团队宝库", "团队周宝库奖励补发")
	p.grantItem(RaidVaultGem, 1, "团队宝库", "团队周宝库奖励补发")
	leveled = p.AddXP(RaidVaultXP)
	return RaidVaultGold, RaidVaultXP, RaidVaultShards, leveled, nil
}

// ClaimDungeonWeeklyVault awards the Weekly 5-Player Dungeon Progress Vault after 3+ weekly clears.
func (p *Profile) ClaimDungeonWeeklyVault() (gold, xp, shards int, leveled bool, err error) {
	if p.Instance.WeeklyClears < DungeonVaultTarget {
		return 0, 0, 0, false, fmt.Errorf("progression: complete %d/%d weekly instances first", p.Instance.WeeklyClears, DungeonVaultTarget)
	}
	if p.Instance.DungeonVaultClaimed {
		return 0, 0, 0, false, fmt.Errorf("progression: weekly dungeon vault already claimed")
	}
	p.Instance.DungeonVaultClaimed = true
	p.creditGold(DungeonVaultGold)
	p.grantItem("aether-shard", DungeonVaultShards, "地下城宝库", "地下城周宝库奖励补发")
	p.grantItem(DungeonVaultGem, 1, "地下城宝库", "地下城周宝库奖励补发")
	leveled = p.AddXP(DungeonVaultXP)
	return DungeonVaultGold, DungeonVaultXP, DungeonVaultShards, leveled, nil
}

// BuildInstanceProgressView packs M+ dungeon records, weekly Raid lockouts,
// and weekly vault statuses for protocol.ProfileUpdate.
func (p *Profile) BuildInstanceProgressView(encounters []data.EncounterDef) *protocol.InstanceProgressView {
	out := &protocol.InstanceProgressView{
		RaidBossMask:        p.Instance.RaidBossMask,
		RaidClears:          p.Instance.RaidClears,
		RaidLockoutID:       p.Instance.LockoutID,
		SelectedKeyLevel:    p.ActiveKeystoneLevel(),
		BestKeyLevel:        p.Instance.BestKeyLevel,
		WeeklyClears:        p.Instance.WeeklyClears,
		RaidChestClaimed:    p.Instance.RaidChestClaimed,
		DungeonVaultClaimed: p.Instance.DungeonVaultClaimed,
		OwnedKeyLevel:       p.Instance.KeystoneLevel,
		KeystoneWing:        p.Instance.KeystoneWing,
		DungeonLockMask:     p.Instance.DungeonLockMask,
		RaidResetsUsed:      p.Instance.RaidResetsUsed,
	}
	if !p.HasKeystone() {
		out.OwnedKeyLevel = 0
		out.KeystoneWing = 0
	}
	for w := range min(3, len(encounters)) {
		key := fmt.Sprintf("%s:%d", encounters[w].ID, data.DiffAscent)
		if c := p.DungeonClears[key]; c > 0 {
			out.WingClearsMPlus[w] = uint16(min(c, 65535))
		}
		if b := p.DungeonBestSec[key]; b > 0 {
			sec := int(math.Round(float64(b)))
			if sec < 1 {
				sec = 1
			}
			out.WingBestMPlus[w] = uint16(min(sec, 65535))
		}
	}
	return out
}
