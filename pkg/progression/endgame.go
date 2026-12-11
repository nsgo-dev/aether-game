package progression

import (
	"errors"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
)

// The endgame starts at the level cap. Three independent repeatable tracks each award gear from the item-level ladder below, and each stops at a weekly limit:
//   - Mythic Ascent keystones (and every other 5-player dungeon run): a ladder piece per looted final boss, at most EndgameDungeonWeeklyCap per weekly cycle.
//   - The 10-player raid: a ladder piece per raid boss, locked per boss and difficulty for the week by the raid lockout (BossLootLocked).
//   - Weekly quests: a ladder piece per weekly quest turned in, and each weekly quest can only be done once per week.
// Before the cap none of this applies: bosses pay their normal loot tables only.

// EndgameTier is a rung of the endgame item-level ladder.
type EndgameTier uint8

// The four rungs of the item-level ladder, lowest first.
const (
	// EndgameTierNormal is Normal 5-player dungeons.
	EndgameTierNormal EndgameTier = iota
	// EndgameTierHeroic is Heroic and Mythic 5-player dungeons, Mythic Ascent keystones +2..+4 and weekly quests.
	EndgameTierHeroic
	// EndgameTierRaid is the Normal and Heroic raid and Mythic Ascent keystones +5..+9.
	EndgameTierRaid
	// EndgameTierMythic is the Mythic and Mythic Ascent raid and Mythic Ascent keystones +10 and above.
	EndgameTierMythic
	EndgameTierCount
)

// EndgameRung is one rung of the ladder: its name and the item-level band its gear comes from (inclusive), read against data/item_meta.yaml item levels.
type EndgameRung struct {
	Name     string
	MinLevel int
	MaxLevel int
}

// EndgameLadder is the item-level ladder, indexed by EndgameTier. Every band starts above the previous one.
var EndgameLadder = [EndgameTierCount]EndgameRung{
	{Name: "Normal dungeon", MinLevel: 30, MaxLevel: 49},
	{Name: "Heroic / Mythic dungeon", MinLevel: 50, MaxLevel: 69},
	{Name: "Raid / keystone 5-9", MinLevel: 70, MaxLevel: 84},
	{Name: "Mythic raid / keystone 10+", MinLevel: 85, MaxLevel: data.MaxItemLevel},
}

// EndgameDungeonWeeklyCap is how many ladder pieces 5-player dungeon runs (keystone runs included) pay per weekly cycle.
const EndgameDungeonWeeklyCap = 8

// HighKeystoneLevel and MidKeystoneLevel are the Mythic Ascent keystone levels whose runs pay the Mythic and Raid rungs.
const (
	MidKeystoneLevel  uint8 = 5
	HighKeystoneLevel uint8 = 10
)

// Endgame reward errors.
var (
	ErrEndgameNotAtCap     = errors.New("progression: endgame rewards start at the level cap")
	ErrEndgameWeeklyCap    = errors.New("progression: weekly endgame dungeon reward cap reached")
	ErrEndgameLockedOut    = errors.New("progression: boss already looted this lockout")
	ErrEndgameNoLadderGear = errors.New("progression: no ladder gear for this class")
)

// EndgameState is the persisted weekly endgame reward ledger.
type EndgameState struct {
	// Cycle is the weekly lockout cycle (InstanceState.LockoutCycle) the counters belong to.
	Cycle string `json:"cycle,omitempty"`
	// DungeonPieces counts the ladder pieces 5-player runs paid this cycle.
	DungeonPieces uint8 `json:"dungeonPieces,omitempty"`
}

// syncEndgameCycle starts a fresh ledger when the weekly lockout cycle moved on.
func (p *Profile) syncEndgameCycle() {
	if p.Endgame.Cycle != p.Instance.LockoutCycle {
		p.Endgame = EndgameState{Cycle: p.Instance.LockoutCycle}
	}
}

// EndgameDungeonPiecesLeft returns how many more ladder pieces 5-player runs pay this week.
func (p *Profile) EndgameDungeonPiecesLeft() int {
	p.syncEndgameCycle()
	return max(0, EndgameDungeonWeeklyCap-int(p.Endgame.DungeonPieces))
}

// DungeonEndgameTier returns the ladder rung a 5-player final boss pays on difficulty; keyLevel is the keystone level of a Mythic Ascent run.
func DungeonEndgameTier(difficulty, keyLevel uint8) EndgameTier {
	switch difficulty % data.DifficultyCount {
	case data.DiffHeroic, data.DiffMythic:
		return EndgameTierHeroic
	case data.DiffMythicPlus:
		switch {
		case keyLevel >= HighKeystoneLevel:
			return EndgameTierMythic
		case keyLevel >= MidKeystoneLevel:
			return EndgameTierRaid
		}
		return EndgameTierHeroic
	}
	return EndgameTierNormal
}

// RaidEndgameTier returns the ladder rung a raid boss pays on difficulty.
func RaidEndgameTier(difficulty uint8) EndgameTier {
	switch difficulty % data.DifficultyCount {
	case data.DiffMythic, data.DiffMythicPlus:
		return EndgameTierMythic
	}
	return EndgameTierRaid
}

// LadderCandidates lists the gear of rung tier the character's class can wear, sorted by item ID.
func (p *Profile) LadderCandidates(tier EndgameTier) []string {
	if tier >= EndgameTierCount {
		return nil
	}
	rung := EndgameLadder[tier]
	role := p.bundle.RoleForClass(p.Class)
	var out []string
	for _, def := range p.bundle.Items.Items() {
		if def.Equip == "" {
			continue
		}
		m, ok := p.bundle.ItemMeta(def.ID)
		if !ok || m.ItemLevel < rung.MinLevel || m.ItemLevel > rung.MaxLevel || !m.UsableBy(role) {
			continue
		}
		out = append(out, def.ID)
	}
	slices.Sort(out)
	return out
}

// grantLadderPiece picks a piece of rung tier, preferring one that raises the item level of the slot it fits, and grants it like boss loot (bag, then warehouse, then mail).
func (p *Profile) grantLadderPiece(tier EndgameTier, subject string) (string, error) {
	all := p.LadderCandidates(tier)
	if len(all) == 0 {
		return "", ErrEndgameNoLadderGear
	}
	var upgrades []string
	for _, id := range all {
		def, _ := p.bundle.Items.Item(id)
		m, _ := p.bundle.ItemMeta(id)
		if m.ItemLevel > p.equippedSlotItemLevel(def.Equip) {
			upgrades = append(upgrades, id)
		}
	}
	pool := all
	if len(upgrades) > 0 {
		pool = upgrades
	}
	id := pool[p.stream.Intn(len(pool))]
	p.grantItem(id, 1, "终局奖励", subject)
	return id, nil
}

// itemDisplayName returns the catalog name of itemID, or the ID itself.
func (p *Profile) itemDisplayName(itemID string) string {
	if def, ok := p.bundle.Items.Item(itemID); ok && def.Name != "" {
		return def.Name
	}
	return itemID
}

// equippedSlotItemLevel returns the item level of the item worn in the slot kind slot, 0 when it is empty.
func (p *Profile) equippedSlotItemLevel(slot string) int {
	id, ok := p.Equip.Equipped(slot)
	if !ok || id == "" {
		return 0
	}
	m, _ := p.bundle.ItemMeta(id)
	return m.ItemLevel
}

// AverageEquippedItemLevel returns the mean item level over the 18 equipment slots, counting empty slots as 0.
func (p *Profile) AverageEquippedItemLevel() float64 {
	total := 0
	for _, slot := range EquipmentSlotNames {
		total += p.equippedSlotItemLevel(slot)
	}
	return float64(total) / float64(len(EquipmentSlotNames))
}

// GrantDungeonEndgamePiece pays the ladder piece of a looted 5-player final boss at the level cap: the rung follows the difficulty and keystone level (DungeonEndgameTier), and at most EndgameDungeonWeeklyCap pieces are paid per weekly cycle. It returns the granted item.
func (p *Profile) GrantDungeonEndgamePiece(difficulty, keyLevel uint8) (string, error) {
	if !p.AtLevelCap() {
		return "", ErrEndgameNotAtCap
	}
	p.syncEndgameCycle()
	if p.Endgame.DungeonPieces >= EndgameDungeonWeeklyCap {
		return "", ErrEndgameWeeklyCap
	}
	id, err := p.grantLadderPiece(DungeonEndgameTier(difficulty, keyLevel), "地下城终局奖励补发")
	if err != nil {
		return "", err
	}
	p.Endgame.DungeonPieces++
	return id, nil
}

// GrantRaidEndgamePiece pays the ladder piece of a raid boss at the level cap. It must run before RecordInstanceClear locks the boss: a boss already looted in this lockout pays nothing (ErrEndgameLockedOut).
func (p *Profile) GrantRaidEndgamePiece(enc data.EncounterDef, difficulty uint8) (string, error) {
	if !p.AtLevelCap() {
		return "", ErrEndgameNotAtCap
	}
	if !enc.IsRaid {
		return "", errors.New("progression: not a raid boss")
	}
	if p.BossLootLocked(enc, difficulty) {
		return "", ErrEndgameLockedOut
	}
	return p.grantLadderPiece(RaidEndgameTier(difficulty), "团队副本终局奖励补发")
}

// grantWeeklyQuestEndgamePiece pays the ladder piece of a weekly quest turned in at the level cap (the Heroic rung). Each weekly quest is turned in once per week (WeeklyDoneIDs), which caps this track.
func (p *Profile) grantWeeklyQuestEndgamePiece() (string, bool) {
	if !p.AtLevelCap() {
		return "", false
	}
	id, err := p.grantLadderPiece(EndgameTierHeroic, "周常终局奖励补发")
	return id, err == nil
}
