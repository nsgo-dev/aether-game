package progression

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/bits"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

const (
	// MinKeystoneLevel and MaxKeystoneLevel bound Mythic+ Keystone difficulty tiers.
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
)

// InstanceState holds one character's persisted 5-player M+ Keystone tier,
// 10-player Raid weekly boss defeat lockouts, and Weekly Instance Vault claims.
type InstanceState struct {
	LockoutCycle        string    `json:"lockoutCycle,omitempty"`
	LockoutID           uint32    `json:"lockoutID,omitempty"`
	RaidBossMask        [4]uint8  `json:"raidBossMask,omitempty"`
	RaidClears          [4]uint16 `json:"raidClears,omitempty"`
	SelectedKeyLevel    uint8     `json:"selectedKeyLevel,omitempty"`
	BestKeyLevel        uint8     `json:"bestKeyLevel,omitempty"`
	WeeklyClears        uint8     `json:"weeklyClears,omitempty"`
	RaidChestClaimed    bool      `json:"raidChestClaimed,omitempty"`
	DungeonVaultClaimed bool      `json:"dungeonVaultClaimed,omitempty"`
}

func computeLockoutID(name, weekKey string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name + ":" + weekKey))
	return 10000 + (h.Sum32() % 89999)
}

func (p *Profile) initInstanceState(now time.Time) {
	wk := WeeklyCycleKey(now)
	if p.Instance.LockoutCycle == "" {
		p.Instance.LockoutCycle = wk
	}
	if p.Instance.LockoutID == 0 {
		p.Instance.LockoutID = computeLockoutID(p.Name, p.Instance.LockoutCycle)
	}
	if p.Instance.SelectedKeyLevel < MinKeystoneLevel || p.Instance.SelectedKeyLevel > MaxKeystoneLevel {
		p.Instance.SelectedKeyLevel = MinKeystoneLevel
	}
}

// EnsureInstanceCycle resets weekly Raid lockouts and Weekly Vault claims when the UTC ISO week advances.
func (p *Profile) EnsureInstanceCycle(now time.Time) bool {
	wk := WeeklyCycleKey(now)
	if p.Instance.LockoutCycle == "" {
		p.initInstanceState(now)
		return false
	}
	if p.Instance.LockoutCycle == wk {
		p.initInstanceState(now)
		return false
	}
	p.Instance.LockoutCycle = wk
	p.Instance.LockoutID = computeLockoutID(p.Name, wk)
	p.Instance.RaidBossMask = [4]uint8{}
	p.Instance.WeeklyClears = 0
	p.Instance.RaidChestClaimed = false
	p.Instance.DungeonVaultClaimed = false
	if p.Instance.SelectedKeyLevel < MinKeystoneLevel {
		p.Instance.SelectedKeyLevel = MinKeystoneLevel
	}
	return true
}

// SetKeystoneLevel selects the active Mythic+ Keystone level (clamped to +2..+15).
func (p *Profile) SetKeystoneLevel(level uint8) uint8 {
	if level < MinKeystoneLevel {
		level = MinKeystoneLevel
	}
	if level > MaxKeystoneLevel {
		level = MaxKeystoneLevel
	}
	p.Instance.SelectedKeyLevel = level
	return level
}

// ActiveKeystoneLevel returns the character's current M+ Keystone level (2..15).
func (p *Profile) ActiveKeystoneLevel() uint8 {
	if p.Instance.SelectedKeyLevel < MinKeystoneLevel || p.Instance.SelectedKeyLevel > MaxKeystoneLevel {
		return MinKeystoneLevel
	}
	return p.Instance.SelectedKeyLevel
}

// RecordInstanceClear records a 5-player Dungeon or 10-player Raid boss victory,
// updating personal speedrun records, weekly Raid boss lockouts, Mythic+ keystones,
// and weekly Dungeon Vault progress.
func (p *Profile) RecordInstanceClear(enc data.EncounterDef, difficulty uint8, keyLevel uint8, clearSec float32) (newBest bool, raidBossNew bool) {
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
	}
	if d == data.DiffMythicPlus {
		if keyLevel < MinKeystoneLevel {
			keyLevel = p.ActiveKeystoneLevel()
		}
		if keyLevel > p.Instance.BestKeyLevel {
			p.Instance.BestKeyLevel = keyLevel
		}
		if keyLevel >= p.Instance.SelectedKeyLevel && p.Instance.SelectedKeyLevel < MaxKeystoneLevel {
			p.Instance.SelectedKeyLevel++
		}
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

// ResetRaidLockout clears the current 10-player Raid boss defeat progress across
// all difficulties and issues a fresh lockout ID for replay.
func (p *Profile) ResetRaidLockout() uint32 {
	p.Instance.RaidBossMask = [4]uint8{}
	p.Instance.LockoutID++
	if p.Instance.LockoutID < 10000 {
		p.Instance.LockoutID = computeLockoutID(p.Name, p.Instance.LockoutCycle) + 1
	}
	return p.Instance.LockoutID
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
	p.Gold += RaidVaultGold
	_, _, _ = p.AddItemWithBind("aether-shard", RaidVaultShards, false)
	_, _, _ = p.AddItemWithBind(RaidVaultGem, 1, false)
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
	p.Gold += DungeonVaultGold
	_, _, _ = p.AddItemWithBind("aether-shard", DungeonVaultShards, false)
	_, _, _ = p.AddItemWithBind(DungeonVaultGem, 1, false)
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
	}
	for w := range min(3, len(encounters)) {
		key := fmt.Sprintf("%s:%d", encounters[w].ID, data.DiffMythicPlus)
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
