package data

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Instance catalog layout constants shared by simulation, progression, and client UI.
const (
	FivePlayerWingCount = 3 // Wings 0..2: 5-Player Dungeons
	RaidWingStart       = 3 // Wings 3..5: 10-Player Raid ("星穹深渊圣殿")
	RaidBossCount       = 3
	TotalEncounterCount = FivePlayerWingCount + RaidBossCount
	DifficultyCount     = 4 // 0=Normal, 1=Heroic, 2=Mythic, 3=Mythic Ascent
)

// Difficulty tier identifiers. The wire and save value of each tier never changes; only the Go names do.
const (
	DiffNormal uint8 = 0
	DiffHeroic uint8 = 1
	DiffMythic uint8 = 2
	// DiffAscent is the Mythic Ascent tier: keystone runs with a timer and weekly affixes.
	DiffAscent uint8 = 3
)

// Mythic Ascent weekly affix bitmask flags.
const (
	AffixFrenzied uint8 = 1 << 0 // Frenzied (怒潮): boss phase 3 deals +30% damage
	AffixVolatile uint8 = 1 << 1 // Volatile (动荡): unstable orbs spawn from phase 2 and detonate on the party unless killed
	AffixHardened uint8 = 1 << 2 // Hardened (硬化): adds and crystals +35% health, the boss casts faster
	AffixTempest  uint8 = 1 << 3 // Tempest (风暴): every TempestPulseSec a storm gust hits every player for TempestPulsePct of max health
	// AffixCount is the number of distinct Mythic Ascent affixes in the weekly rotation.
	AffixCount = 4
)

// Former Go names of the tier and affix constants, kept only while files owned by other work streams (pkg/sim/world.go, apps/client/hud.go and the UI panels) still spell them; they are the same values. New code uses DiffAscent and the Affix* names above.
const (
	// Deprecated: use DiffAscent.
	DiffMythicPlus = DiffAscent
	// Deprecated: use AffixFrenzied.
	AffixEnrage = AffixFrenzied
	// Deprecated: use AffixVolatile.
	AffixExplosive = AffixVolatile
	// Deprecated: use AffixHardened.
	AffixFortified = AffixHardened
)

// Tempest affix tuning: the gust period in seconds and the share of each player's max health it deals (before difficulty scaling and damage taken).
const (
	TempestPulseSec = 15.0
	TempestPulsePct = 0.05
)

// AffixRotation is the weekly Mythic Ascent affix schedule. Week w (AffixWeekIndex) uses row w % len(AffixRotation): a keystone at +2 or higher gets the first affix, +5 adds the second and +9 the third. Every affix leads one week of the four-week cycle.
var AffixRotation = [AffixCount][3]uint8{
	{AffixFrenzied, AffixVolatile, AffixHardened},
	{AffixHardened, AffixTempest, AffixFrenzied},
	{AffixVolatile, AffixFrenzied, AffixTempest},
	{AffixTempest, AffixHardened, AffixVolatile},
}

// Keystone levels at which the second and third weekly affixes join the run.
const (
	AffixSecondKeyLevel uint8 = 5
	AffixThirdKeyLevel  uint8 = 9
)

// Weekly reset schedule shared by raid lockouts, the Mythic Ascent affix rotation and the weekly vaults: every week resets at LockoutResetWeekday LockoutResetHourUTC:00 UTC.
const (
	LockoutResetWeekday = time.Wednesday
	LockoutResetHourUTC = 4
)

// lockoutEpoch is a Monday 00:00 UTC; week indexes count whole reset weeks since the first reset after it.
var lockoutEpoch = time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)

// lockoutResetOffset is how far after Monday 00:00 UTC the weekly reset happens.
func lockoutResetOffset() time.Duration {
	days := (int(LockoutResetWeekday) + 6) % 7 // Monday = 0
	return time.Duration(days)*24*time.Hour + time.Duration(LockoutResetHourUTC)*time.Hour
}

// LockoutCycleKey names the weekly reset cycle containing now ("2026-W50"): the ISO week of now shifted back by the reset offset, so the key changes exactly at LockoutResetWeekday LockoutResetHourUTC:00 UTC. Keys of later cycles sort after earlier ones.
func LockoutCycleKey(now time.Time) string {
	year, week := now.UTC().Add(-lockoutResetOffset()).ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week)
}

// AffixWeekIndex is the number of whole weekly reset cycles between the epoch and now; it drives the Mythic Ascent affix rotation.
func AffixWeekIndex(now time.Time) int {
	d := now.UTC().Add(-lockoutResetOffset()).Sub(lockoutEpoch)
	if d < 0 {
		return 0
	}
	return int(d / (7 * 24 * time.Hour))
}

// NextLockoutReset returns the first weekly reset strictly after now.
func NextLockoutReset(now time.Time) time.Time {
	week := AffixWeekIndex(now)
	next := lockoutEpoch.Add(lockoutResetOffset()).Add(time.Duration(week+1) * 7 * 24 * time.Hour)
	for !next.After(now) {
		next = next.Add(7 * 24 * time.Hour)
	}
	return next
}

// PvP rating seasons: season n runs from PvPSeasonEpoch + n*PvPSeasonLengthDays days, and a new season resets every character's arena rating and season record.
const PvPSeasonLengthDays = 28

// PvPSeasonEpoch is the start of PvP season 1.
var PvPSeasonEpoch = time.Date(2026, time.January, 7, 4, 0, 0, 0, time.UTC)

// PvPSeasonID returns the 1-based PvP season number containing now (season 1 for any time before the epoch).
func PvPSeasonID(now time.Time) uint16 {
	d := now.UTC().Sub(PvPSeasonEpoch)
	if d < 0 {
		return 1
	}
	return uint16(d/(PvPSeasonLengthDays*24*time.Hour)) + 1
}

// PvPSeasonEnd returns when season id ends (the start of the next season).
func PvPSeasonEnd(id uint16) time.Time {
	return PvPSeasonEpoch.Add(time.Duration(max(1, int(id))) * PvPSeasonLengthDays * 24 * time.Hour)
}

// Raid encounter rules. Every raid boss carries coordination mechanics (soaks, interrupt chains, orbs to kill); each one the raid fails adds a Rift Fracture stack, and at RaidFractureLimit stacks the boss casts Rift Collapse, killing every raider, so ignoring a coordination mechanic wipes the pull. A wipe resets the stacks with the encounter. After the hard enrage timer a raid boss also pulses Annihilation every HardEnragePulseSec whose n-th pulse deals n times HardEnragePulsePct of every raider's max health (the fourth pulse is lethal), so a raid that cannot kill the boss in time always wipes.
const (
	RaidFractureLimit  = 3
	HardEnragePulseSec = 2.0
	HardEnragePulsePct = 0.25
)

// DifficultyDef describes tuning and presentation for one instance difficulty tier.
type DifficultyDef struct {
	ID         uint8
	Label      string
	ShortTag   string
	HPMult     float64
	DamageMult float64
	RewardMult float64
	EnrageMult float64
	Summary    string
	AccentRGB  uint32
}

// DifficultyCatalog lists all 4 authoritative dungeon & raid difficulty tiers.
var DifficultyCatalog = [DifficultyCount]DifficultyDef{
	{
		ID:         DiffNormal,
		Label:      "普通",
		ShortTag:   "1.0×",
		HPMult:     1.0,
		DamageMult: 1.0,
		RewardMult: 1.0,
		EnrageMult: 1.0,
		Summary:    "标准首领机制 · 适合开荒熟悉流程",
		AccentRGB:  0x15803d,
	},
	{
		ID:         DiffHeroic,
		Label:      "英雄",
		ShortTag:   "1.5×",
		HPMult:     1.5,
		DamageMult: 1.25,
		RewardMult: 1.55,
		EnrageMult: 0.88,
		Summary:    "解锁坦克破甲重击与冲击波 · 高额金币与碎片",
		AccentRGB:  0x1d4ed8,
	},
	{
		ID:         DiffMythic,
		Label:      "史诗",
		ShortTag:   "2.2×",
		HPMult:     2.2,
		DamageMult: 1.55,
		RewardMult: 2.25,
		EnrageMult: 0.78,
		Summary:    "三阶段首领机制 · 周期性易爆虚空珠与史诗掉落",
		AccentRGB:  0x7e22ce,
	},
	{
		ID:         DiffAscent,
		Label:      "史诗秘境",
		ShortTag:   "2.8×+",
		HPMult:     2.8,
		DamageMult: 1.85,
		RewardMult: 3.10,
		EnrageMult: 0.68,
		Summary:    "钥石层数 (+2~+15) · 每周轮换词缀（怒潮/动荡/硬化/风暴）",
		AccentRGB:  0xb45309,
	},
}

// DifficultyByID returns the DifficultyDef for diff (clamped to Normal).
func DifficultyByID(diff uint8) DifficultyDef {
	if int(diff) < len(DifficultyCatalog) {
		return DifficultyCatalog[diff]
	}
	return DifficultyCatalog[0]
}

// ActiveAffixesForRun computes the active affix bitmask for a difficulty and Mythic Ascent keystone level in rotation week (AffixWeekIndex of the server date).
func ActiveAffixesForRun(diff, keyLevel uint8, week int) uint8 {
	if diff != DiffAscent {
		return 0
	}
	if keyLevel < 2 {
		keyLevel = 2
	}
	row := AffixRotation[((week%AffixCount)+AffixCount)%AffixCount]
	mask := row[0]
	if keyLevel >= AffixSecondKeyLevel {
		mask |= row[1]
	}
	if keyLevel >= AffixThirdKeyLevel {
		mask |= row[2]
	}
	return mask
}

// AffixLabels formats active affix bits into concise Chinese pill labels.
func AffixLabels(mask uint8) []string {
	var out []string
	if mask&AffixFrenzied != 0 {
		out = append(out, "怒潮")
	}
	if mask&AffixVolatile != 0 {
		out = append(out, "动荡")
	}
	if mask&AffixHardened != 0 {
		out = append(out, "硬化")
	}
	if mask&AffixTempest != 0 {
		out = append(out, "风暴")
	}
	return out
}

// RaidBossMeta holds presentation and mechanic handbook info for each boss of
// the 10-player Raid "星穹深渊圣殿".
type RaidBossMeta struct {
	WingIdx       uint8
	BossIdx       uint8
	EncounterID   string
	Name          string
	Title         string
	RecommendedLv int
	Mechanics     []string
	Summary       string
}

// RaidName is the display title of the 10-player Raid instance.
const RaidName = "星穹深渊圣殿"

// RaidBosses lists the 3 sequential Raid bosses in progression order.
var RaidBosses = [RaidBossCount]RaidBossMeta{
	{
		WingIdx:       3,
		BossIdx:       0,
		EncounterID:   "raid-abyssal-warden",
		Name:          "深渊守门者·墨洛克",
		Title:         "一号首领 · 圣殿外庭",
		RecommendedLv: 5,
		Mechanics:     []string{"碎盾破甲（换坦）", "深渊晶柱护盾", "虚空箭（打断）"},
		Summary:       "主坦叠满 2 层破甲时副坦嘲讽换坦，P2 优先转火击破两座深渊晶柱。",
	},
	{
		WingIdx:       4,
		BossIdx:       1,
		EncounterID:   "raid-frostfire-twins",
		Name:          "霜焰双子·艾拉与索尔",
		Title:         "二号首领 · 冰火回廊",
		RecommendedLv: 7,
		Mechanics:     []string{"星阵分摊", "内圈安全冲击波", "霜蚀驱散", "晶柱转火"},
		Summary:       "团队集合分摊星阵陨石；释放星穹冲击波时全团贴近首领内圈规避击退。",
	},
	{
		WingIdx:       5,
		BossIdx:       2,
		EncounterID:   "raid-eclipse-emperor",
		Name:          "蚀星主宰·阿斯特拉",
		Title:         "终极首领 · 星穹王座",
		RecommendedLv: 9,
		Mechanics:     []string{"三阶段狂暴", "易爆虚空珠", "碎盾破甲", "全团分摊", "冲击波"},
		Summary:       "完整三阶段首领战：P3 阶段刷出易爆虚空珠并加速狂暴，务必打断审判并转火宝珠。",
	},
}

// Wing route minimums every 5-player wing must meet (validated by Load).
const (
	MinWingPacks  = 3
	MinWingBosses = 2
	// MinFinalBossMechanicKinds is how many distinct mechanic primitives a wing's final boss must cast on Normal, across its two phases.
	MinFinalBossMechanicKinds = 3
	// WingStageTimerSec is the Mythic Ascent timer allowance added per trash pack and mini-boss of a wing route on top of the final boss's enrage-based timer.
	WingStageTimerSec = 45.0
)

// WingStageKind tells a route stage's kind.
type WingStageKind uint8

const (
	// WingStagePack is a trash pack: every add of the pack must die.
	WingStagePack WingStageKind = iota
	// WingStageBoss is a boss: a mini-boss, or the wing's final boss as the last stage.
	WingStageBoss
)

// WingPackDef is one trash pack of a wing route: Count melee adds that chase their top-threat player and swing for Damage (before difficulty scaling) every few seconds.
type WingPackDef struct {
	ID      string  `yaml:"id"`
	Name    string  `yaml:"name"`
	Count   int     `yaml:"count"`
	HP      float64 `yaml:"hp"`
	Damage  float64 `yaml:"damage"`
	Level   uint8   `yaml:"level"`
	Kind    uint8   `yaml:"kind"`
	Element string  `yaml:"element"`
	XP      int     `yaml:"xp"`
	Gold    int     `yaml:"gold"`
	// LootTable is rolled for every eligible party member on each kill of one of the pack's adds.
	LootTable string `yaml:"lootTable"`
}

// WingBossDef is a mini-boss of a wing route, with its own boss tuning (bossDefaults merged with its `boss:` overrides).
type WingBossDef struct {
	ID        string
	Name      string
	MaxHP     float64
	LootTable string
	Boss      BossTuning
}

// WingStage is one step of a wing route. Index points into WingRoute.Packs for a pack, into WingRoute.MiniBosses for a mini-boss, and is -1 for the wing's final boss.
type WingStage struct {
	Kind  WingStageKind
	Index int
}

// Final reports whether s is the wing's final boss.
func (s WingStage) Final() bool { return s.Kind == WingStageBoss && s.Index < 0 }

// WingRoute is the ordered run through a 5-player wing.
type WingRoute struct {
	Packs      []WingPackDef
	MiniBosses []WingBossDef
	Stages     []WingStage
}

// PackCount is the number of trash pack stages on the route.
func (r *WingRoute) PackCount() int {
	n := 0
	for _, s := range r.Stages {
		if s.Kind == WingStagePack {
			n++
		}
	}
	return n
}

// BossCount is the number of boss stages on the route, the final boss included.
func (r *WingRoute) BossCount() int {
	return len(r.Stages) - r.PackCount()
}

// wingDoc mirrors one encounter's `wing:` block before mini-boss tuning is merged.
type wingDoc struct {
	Packs      []WingPackDef `yaml:"packs"`
	MiniBosses []struct {
		ID        string    `yaml:"id"`
		Name      string    `yaml:"name"`
		MaxHP     float64   `yaml:"maxHP"`
		LootTable string    `yaml:"lootTable"`
		BossNode  yaml.Node `yaml:"boss"`
	} `yaml:"miniBosses"`
	Route []string `yaml:"route"`
}

type wingFileDoc struct {
	BossDefaults yaml.Node `yaml:"bossDefaults"`
	Encounters   []struct {
		ID   string   `yaml:"id"`
		Wing *wingDoc `yaml:"wing"`
	} `yaml:"encounters"`
}

// attachWingRoutes parses the `wing:` block of every encounter in encounters.yaml into cat and validates each 5-player wing: at least MinWingPacks trash packs and MinWingBosses bosses, ending on the encounter's own boss, every pack and mini-boss naming a loot table in lootTables, and a final boss with two phases and at least MinFinalBossMechanicKinds distinct Normal mechanics.
func attachWingRoutes(raw []byte, cat *EncounterCatalog, lootTables map[string]struct{}) error {
	var doc wingFileDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("data: parse encounters.yaml wings: %w", err)
	}
	var defaults BossTuning
	if err := doc.BossDefaults.Decode(&defaults); err != nil {
		return fmt.Errorf("data: parse encounters.yaml bossDefaults: %w", err)
	}
	if len(doc.Encounters) != len(cat.Encounters) {
		return fmt.Errorf("data: encounters.yaml wings: %d encounters, want %d", len(doc.Encounters), len(cat.Encounters))
	}
	for i := range cat.Encounters {
		enc := &cat.Encounters[i]
		wd := doc.Encounters[i].Wing
		if enc.IsRaid {
			if wd != nil {
				return fmt.Errorf("data: raid encounter %q must not have a wing route", enc.ID)
			}
			continue
		}
		if wd == nil {
			return fmt.Errorf("data: 5-player encounter %q has no wing route", enc.ID)
		}
		route, err := buildWingRoute(enc, wd, defaults, lootTables)
		if err != nil {
			return fmt.Errorf("data: encounter %q wing: %w", enc.ID, err)
		}
		enc.Wing = route
	}
	return nil
}

func buildWingRoute(enc *EncounterDef, wd *wingDoc, defaults BossTuning, lootTables map[string]struct{}) (*WingRoute, error) {
	route := &WingRoute{Packs: wd.Packs}
	packIdx := make(map[string]int, len(wd.Packs))
	for i, p := range wd.Packs {
		if p.ID == "" || p.Name == "" {
			return nil, fmt.Errorf("pack %d needs id and name", i)
		}
		if _, dup := packIdx[p.ID]; dup {
			return nil, fmt.Errorf("duplicate pack %q", p.ID)
		}
		packIdx[p.ID] = i
		if p.Count < 2 || p.Count > 6 || !finitePositive(p.HP) || !finitePositive(p.Damage) || p.Level == 0 || p.XP <= 0 || p.Gold < 0 {
			return nil, fmt.Errorf("pack %q needs count 2..6, hp > 0, damage > 0, level > 0 and xp > 0", p.ID)
		}
		switch p.Element {
		case "ember", "frost", "storm", "gale":
		default:
			return nil, fmt.Errorf("pack %q has unknown element %q", p.ID, p.Element)
		}
		if _, ok := lootTables[p.LootTable]; !ok {
			return nil, fmt.Errorf("pack %q references unknown loot table %q", p.ID, p.LootTable)
		}
	}
	bossIdx := make(map[string]int, len(wd.MiniBosses))
	for i, mb := range wd.MiniBosses {
		if mb.ID == "" || mb.Name == "" || !finitePositive(mb.MaxHP) {
			return nil, fmt.Errorf("mini-boss %d needs id, name and maxHP > 0", i)
		}
		if _, dup := bossIdx[mb.ID]; dup || mb.ID == enc.BossID {
			return nil, fmt.Errorf("duplicate boss %q", mb.ID)
		}
		if _, ok := lootTables[mb.LootTable]; !ok {
			return nil, fmt.Errorf("mini-boss %q references unknown loot table %q", mb.ID, mb.LootTable)
		}
		tuning, err := mergeBossTuning(defaults, &mb.BossNode)
		if err != nil {
			return nil, fmt.Errorf("mini-boss %q: %w", mb.ID, err)
		}
		if err := validateBossTuning(&tuning); err != nil {
			return nil, fmt.Errorf("mini-boss %q: %w", mb.ID, err)
		}
		bossIdx[mb.ID] = i
		route.MiniBosses = append(route.MiniBosses, WingBossDef{ID: mb.ID, Name: mb.Name, MaxHP: mb.MaxHP, LootTable: mb.LootTable, Boss: tuning})
	}
	usedPacks := make(map[string]bool, len(wd.Packs))
	usedBosses := make(map[string]bool, len(wd.MiniBosses))
	for _, step := range wd.Route {
		kind, ref, ok := strings.Cut(step, ":")
		if !ok {
			return nil, fmt.Errorf("route stage %q must be pack:<id> or boss:<id>", step)
		}
		switch kind {
		case "pack":
			i, found := packIdx[ref]
			if !found || usedPacks[ref] {
				return nil, fmt.Errorf("route stage %q names an unknown or repeated pack", step)
			}
			usedPacks[ref] = true
			route.Stages = append(route.Stages, WingStage{Kind: WingStagePack, Index: i})
		case "boss":
			if ref == enc.BossID {
				route.Stages = append(route.Stages, WingStage{Kind: WingStageBoss, Index: -1})
				continue
			}
			i, found := bossIdx[ref]
			if !found || usedBosses[ref] {
				return nil, fmt.Errorf("route stage %q names an unknown or repeated boss", step)
			}
			usedBosses[ref] = true
			route.Stages = append(route.Stages, WingStage{Kind: WingStageBoss, Index: i})
		default:
			return nil, fmt.Errorf("route stage %q must be pack:<id> or boss:<id>", step)
		}
	}
	if len(usedPacks) != len(wd.Packs) || len(usedBosses) != len(wd.MiniBosses) {
		return nil, errors.New("every pack and mini-boss must appear on the route")
	}
	if n := len(route.Stages); n == 0 || !route.Stages[n-1].Final() {
		return nil, fmt.Errorf("route must end on boss:%s", enc.BossID)
	}
	for _, s := range route.Stages[:len(route.Stages)-1] {
		if s.Final() {
			return nil, fmt.Errorf("boss:%s must be the last stage only", enc.BossID)
		}
	}
	if route.PackCount() < MinWingPacks || route.BossCount() < MinWingBosses {
		return nil, fmt.Errorf("route has %d packs and %d bosses, want at least %d and %d", route.PackCount(), route.BossCount(), MinWingPacks, MinWingBosses)
	}
	if n := FinalBossNormalMechanicKinds(&enc.Boss); n < MinFinalBossMechanicKinds {
		return nil, fmt.Errorf("final boss casts %d distinct mechanic kinds on Normal, want at least %d", n, MinFinalBossMechanicKinds)
	}
	if len(enc.Boss.Rotation.Phase1) == 0 || len(enc.Boss.Rotation.Phase2) == 0 {
		return nil, errors.New("final boss needs a phase 1 and a phase 2 rotation")
	}
	return route, nil
}

// FinalBossNormalMechanicKinds counts the distinct mechanic primitives a boss casts on Normal across both rotation phases (hardOnly mechanics excluded).
func FinalBossNormalMechanicKinds(t *BossTuning) int {
	kinds := make(map[BossMechanicKind]bool)
	for _, id := range slices.Concat(t.Rotation.Phase1, t.Rotation.Phase2) {
		if m := t.Mechanic(id); m != nil && !m.HardOnly {
			kinds[m.Kind] = true
		}
	}
	return len(kinds)
}

// RoleMechanics returns the role-check mechanics a boss casts in either phase (the Heroic+ rotation, hardOnly mechanics included).
func RoleMechanics(t *BossTuning) []*BossMechanic {
	var out []*BossMechanic
	seen := make(map[string]bool)
	for _, id := range slices.Concat(t.Rotation.Phase1, t.Rotation.Phase2) {
		m := t.Mechanic(id)
		if m == nil || m.Role == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, m)
	}
	return out
}

// validateRoleMechanics checks every role-tagged mechanic (an interrupt role on an interrupt cast, a soak role on a stack with minSoakers, failPct in [MinRoleFailPct, 1]) and that every 5-player final boss and raid boss casts at least one.
func validateRoleMechanics(cat *EncounterCatalog) error {
	check := func(owner string, t *BossTuning) error {
		for i := range t.Mechanics {
			m := &t.Mechanics[i]
			if m.Role == "" {
				if m.FailPct != 0 {
					return fmt.Errorf("data: %s mechanic %q sets failPct without a role", owner, m.ID)
				}
				continue
			}
			switch m.Role {
			case MechRoleInterrupt:
				if m.Kind != MechInterrupt {
					return fmt.Errorf("data: %s mechanic %q: role interrupt needs kind interrupt", owner, m.ID)
				}
			case MechRoleSoak:
				if m.Kind != MechStack || m.MinSoakers <= 0 {
					return fmt.Errorf("data: %s mechanic %q: role soak needs a stack with minSoakers", owner, m.ID)
				}
			default:
				return fmt.Errorf("data: %s mechanic %q has unknown role %q", owner, m.ID, m.Role)
			}
			if !(m.FailPct >= MinRoleFailPct && m.FailPct <= 1) {
				return fmt.Errorf("data: %s mechanic %q failPct %.2f must be in [%.2f, 1]", owner, m.ID, m.FailPct, MinRoleFailPct)
			}
		}
		return nil
	}
	for i := range cat.Encounters {
		enc := &cat.Encounters[i]
		if err := check("encounter "+enc.ID, &enc.Boss); err != nil {
			return err
		}
		if len(RoleMechanics(&enc.Boss)) == 0 {
			return fmt.Errorf("data: encounter %q final boss has no role mechanic (interrupt or soak)", enc.ID)
		}
		if enc.Wing == nil {
			continue
		}
		for j := range enc.Wing.MiniBosses {
			if err := check("mini-boss "+enc.Wing.MiniBosses[j].ID, &enc.Wing.MiniBosses[j].Boss); err != nil {
				return err
			}
		}
	}
	return nil
}
