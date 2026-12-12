package progression_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func coreLoopProfile(t *testing.T, class uint8) (*data.Bundle, *progression.Profile) {
	t.Helper()
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Looper", class)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	return bundle, p
}

// The level cap lives in data/stats.yaml, the XP to the next level rises every level, and XP earned at the cap is discarded.
func TestLevelCapAndRisingXPCurve(t *testing.T) {
	rules := data.CoreLoop().Leveling
	if rules.Cap < 30 || progression.LevelCap() != rules.Cap {
		t.Fatalf("level cap = %d (rules %d), want >= 30 from data", progression.LevelCap(), rules.Cap)
	}
	_, p := coreLoopProfile(t, 0)
	prev := 0
	for lvl := 1; lvl < rules.Cap; lvl++ {
		p.Level = lvl
		need := p.NextLevelXP()
		if need <= prev {
			t.Fatalf("XP to level %d = %d, not above level %d's %d", lvl+1, need, lvl, prev)
		}
		prev = need
	}
	p.Level, p.XP = 1, 0
	if !p.AddXP(rules.TotalXPToCap() + 5000) {
		t.Fatal("enough XP for the cap must level up")
	}
	if p.Level != rules.Cap || p.XP != 0 || !p.AtLevelCap() || p.NextLevelXP() != 0 {
		t.Fatalf("after overflowing XP: level %d xp %d next %d, want cap %d with 0 XP", p.Level, p.XP, p.NextLevelXP(), rules.Cap)
	}
	if p.AddXP(1000) || p.Level != rules.Cap || p.XP != 0 {
		t.Fatalf("XP at the cap must be discarded: level %d xp %d", p.Level, p.XP)
	}
	snap := p.Snapshot()
	snap.Level, snap.XP = rules.Cap+40, 999
	if err := p.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p.Level != rules.Cap || p.XP != 0 {
		t.Fatalf("a restored level above the cap clamps to it with no XP: level %d xp %d", p.Level, p.XP)
	}
}

// Every 5-level band from 1 to the cap offers at least three quests.
func TestEveryFiveLevelBandHasQuests(t *testing.T) {
	bundle, _ := coreLoopProfile(t, 0)
	levelCap := progression.LevelCap()
	for lo := 1; lo <= levelCap; lo += 5 {
		hi := min(levelCap, lo+4)
		n := 0
		for _, q := range bundle.Quests.Quests {
			if lv := data.MetaForQuest(q.ID).RecommendedLv; lv >= lo && lv <= hi {
				n++
			}
		}
		if n < 3 {
			t.Fatalf("levels %d-%d have %d quests, want >= 3", lo, hi, n)
		}
	}
}

// Talent points come by level up to the cap, every class tree has more ranks than the cap grants, and the respec refunds every point for its documented gold price.
func TestTalentPointsByLevelAndPaidRespec(t *testing.T) {
	bundle, p := coreLoopProfile(t, 0)
	rules := data.CoreLoop().Talents
	for _, tc := range []struct{ level, want int }{{1, 0}, {2, 0}, {3, 1}, {4, 1}, {5, 2}, {progression.LevelCap(), rules.PointsAtLevel(progression.LevelCap())}} {
		p.Level = tc.level
		if got := p.TalentPointsEarned(); got != tc.want {
			t.Fatalf("level %d earns %d talent points, want %d", tc.level, got, tc.want)
		}
	}
	capPoints := rules.PointsAtLevel(progression.LevelCap())
	for ci := range uint8(3) {
		cls := bundle.ClassByIndex(ci)
		list := bundle.TalentsForClass(cls.ID)
		ranks := 0
		branches := map[int]bool{}
		for _, td := range list {
			ranks += td.MaxRank
			branches[td.Branch] = true
		}
		if len(list) < 6 || len(branches) < 2 {
			t.Fatalf("%s has %d talents in %d branches, want >= 6 in >= 2", cls.ID, len(list), len(branches))
		}
		if capPoints >= ranks {
			t.Fatalf("%s: %d points at the cap must be fewer than its %d talent ranks", cls.ID, capPoints, ranks)
		}
	}

	p.Level = progression.LevelCap()
	for range capPoints {
		spent := false
		for idx := range 6 {
			if _, err := p.InvestTalent(idx); err == nil {
				spent = true
				break
			}
		}
		if !spent {
			t.Fatal("could not spend an earned talent point")
		}
	}
	if p.AvailableTalentPoints() != 0 {
		t.Fatalf("all %d points spent, %d left", capPoints, p.AvailableTalentPoints())
	}
	for idx := range 6 {
		if _, err := p.InvestTalent(idx); err == nil {
			t.Fatalf("talent %d accepted a point the character does not own", idx)
		}
	}
	wantCost := rules.RespecBaseGold + rules.RespecGoldPerPoint*capPoints
	if got := p.TalentRespecCost(); got != wantCost {
		t.Fatalf("respec cost = %d, want %d", got, wantCost)
	}
	p.Gold = wantCost - 1
	if _, _, err := p.RespecTalents(); err == nil || p.TalentPointsSpent() != capPoints {
		t.Fatal("a respec the character cannot afford must change nothing")
	}
	p.Gold = wantCost + 7
	cost, refunded, err := p.RespecTalents()
	if err != nil || cost != wantCost || refunded != capPoints || p.Gold != 7 || p.AvailableTalentPoints() != capPoints || p.TalentPointsSpent() != 0 {
		t.Fatalf("respec: cost %d refunded %d err %v gold %d free %d", cost, refunded, err, p.Gold, p.AvailableTalentPoints())
	}
	if _, _, err := p.RespecTalents(); err == nil {
		t.Fatal("a respec with nothing spent must fail")
	}
}

// Every talent of every class changes the character's combat stats by exactly its data/talents.yaml effect per rank.
func TestEveryTalentHasMeasurableEffect(t *testing.T) {
	bundle, _ := coreLoopProfile(t, 0)
	for ci := range uint8(3) {
		cls := bundle.ClassByIndex(ci)
		for idx, td := range bundle.TalentsForClass(cls.ID) {
			_, p := coreLoopProfile(t, ci)
			p.Level = progression.LevelCap()
			before := p.StatBonuses()
			if _, err := p.InvestTalent(idx); err != nil {
				t.Fatalf("%s: InvestTalent: %v", td.ID, err)
			}
			after := p.StatBonuses()
			deltas := []struct {
				name      string
				got, want float64
			}{
				{"health", after.MaxHealth - before.MaxHealth, td.HealthBonus},
				{"mana", after.MaxMana - before.MaxMana, td.ManaBonus},
				{"damage", after.DamagePct - before.DamagePct, td.DamagePct},
				{"heal", after.HealPct - before.HealPct, td.HealPct},
				{"crit", after.CritChance - before.CritChance, td.CritChance},
				{"cooldown", after.CooldownPct - before.CooldownPct, td.CooldownPct},
				{"reaction", after.ReactionPct - before.ReactionPct, td.ReactionPct},
			}
			measured := false
			for _, d := range deltas {
				if math.Abs(d.got-d.want) > 1e-9 {
					t.Fatalf("%s: %s changed by %v, want %v", td.ID, d.name, d.got, d.want)
				}
				measured = measured || d.want != 0
			}
			if !measured {
				t.Fatalf("%s has no measurable effect", td.ID)
			}
		}
	}
}

// Gear above the character's level or built for another role is refused; every class starts wearing its whole starter kit.
func TestEquipRequiresLevelAndRole(t *testing.T) {
	bundle, _ := coreLoopProfile(t, 0)
	for ci := range uint8(3) {
		_, p := coreLoopProfile(t, ci)
		worn := 0
		for _, slot := range progression.EquipmentSlotNames {
			if _, ok := p.Equip.Equipped(slot); ok {
				worn++
			}
		}
		if worn != 17 {
			t.Fatalf("class %d starts wearing %d starter items, want 17", ci, worn)
		}
	}

	_, tank := coreLoopProfile(t, 0)
	m, ok := bundle.ItemMeta("knight-cuirass")
	if !ok || m.EquipLevel() <= 1 || !m.UsableBy("tank") || m.UsableBy("healer") {
		t.Fatalf("knight-cuirass meta = %+v, want level-gated tank plate", m)
	}
	if _, _, err := tank.AddItemWithBind("knight-cuirass", 1, false); err != nil {
		t.Fatalf("AddItemWithBind: %v", err)
	}
	slot := bagSlotOf(t, tank, "knight-cuirass")
	if _, err := tank.EquipBagSlot(slot); !errors.Is(err, progression.ErrEquipLevel) {
		t.Fatalf("equipping level %d gear at level 1: err %v, want ErrEquipLevel", m.EquipLevel(), err)
	}
	tank.Level = m.EquipLevel()
	if _, err := tank.EquipBagSlot(slot); err != nil {
		t.Fatalf("equipping at the required level: %v", err)
	}

	_, healer := coreLoopProfile(t, 1)
	healer.Level = progression.LevelCap()
	if _, _, err := healer.AddItemWithBind("knight-cuirass", 1, false); err != nil {
		t.Fatalf("AddItemWithBind: %v", err)
	}
	if _, err := healer.EquipBagSlot(bagSlotOf(t, healer, "knight-cuirass")); !errors.Is(err, progression.ErrEquipRole) {
		t.Fatalf("a healer equipping tank plate: err %v, want ErrEquipRole", err)
	}
}

func bagSlotOf(t *testing.T, p *progression.Profile, itemID string) int {
	t.Helper()
	for i := range p.Bag.Len() {
		if st := p.Bag.Slot(i); !st.Empty() && st.Item == itemID {
			return i
		}
	}
	t.Fatalf("%s not in bag", itemID)
	return -1
}

// Bind on pickup and account-bound items are soulbound on receipt and cannot be mailed or auctioned; bind on equip items stay tradable until worn.
func TestBoundItemsCannotBeMailedOrAuctioned(t *testing.T) {
	bundle, p := coreLoopProfile(t, 0)
	for id, want := range map[string]uint8{
		"aether-relic-blade": progression.BindOnPickup,
		"knight-cuirass":     progression.BindOnEquip,
		"crystal-hearth":     progression.BindAccount,
		"aether-shard":       progression.BindNone,
	} {
		if got := progression.ItemBindKind(bundle, id); got != want {
			t.Fatalf("%s bind kind = %d, want %d", id, got, want)
		}
	}
	p.Gold = 1000
	p.EnsureEconomyInitialized()
	for _, id := range []string{"aether-relic-blade", "crystal-hearth"} {
		if _, _, err := p.AddItemWithBind(id, 1, false); err != nil {
			t.Fatalf("AddItemWithBind %s: %v", id, err)
		}
		slot := -1
		for i := range p.Bag.Len() {
			if st := p.Bag.Slot(i); !st.Empty() && st.Item == id && p.BagBound[i] {
				slot = i
			}
		}
		if slot < 0 {
			t.Fatalf("%s must be soulbound on receipt", id)
		}
		if _, err := p.SendMail("Recipient", 0, slot, 0); err == nil || !strings.Contains(err.Error(), "绑定") {
			t.Fatalf("mailing soulbound %s: err %v, want a binding refusal", id, err)
		}
		if _, _, _, err := p.EscrowBagItemForAuction(slot, 100); err == nil || !strings.Contains(err.Error(), "绑定") {
			t.Fatalf("auctioning soulbound %s: err %v, want a binding refusal", id, err)
		}
		if st := p.Bag.Slot(slot); st.Item != id {
			t.Fatalf("a refused mail or auction must keep %s in the bag", id)
		}
	}
	if _, _, err := p.AddItemWithBind("knight-cuirass", 1, false); err != nil {
		t.Fatalf("AddItemWithBind: %v", err)
	}
	if p.BagBound[bagSlotOf(t, p, "knight-cuirass")] {
		t.Fatal("a bind on equip item must stay unbound in the bag")
	}
}

// TestRepairPriceSurvivesUnequipping wears a high item level weapon down, then takes it off: the slot's repair price stays at the weapon's item level (it does not drop to the empty slot's level 1), survives a save, and resets after the repair.
func TestRepairPriceSurvivesUnequipping(t *testing.T) {
	bundle, p := coreLoopProfile(t, 0)
	p.Level = progression.LevelCap()
	weapon := 0 // EquipmentSlotNames[0] == "weapon"
	best, bestIlvl := "", 0
	for _, def := range bundle.Items.Items() {
		m, ok := bundle.ItemMeta(def.ID)
		if def.Equip != "weapon" || !ok || m.ItemLevel <= bestIlvl || p.CanEquip(def.ID) != nil {
			continue
		}
		best, bestIlvl = def.ID, m.ItemLevel
	}
	if bestIlvl < 20 {
		t.Fatalf("no high item level weapon the Vanguard can wear (best %q at %d)", best, bestIlvl)
	}
	if err := p.AddBagItemStrict(best, 1); err != nil {
		t.Fatal(err)
	}
	slot := -1
	for i := range p.Bag.Len() {
		if st := p.Bag.Slot(i); !st.Empty() && st.Item == best {
			slot = i
		}
	}
	if _, err := p.EquipBagSlot(slot); err != nil {
		t.Fatalf("equip %s: %v", best, err)
	}
	for range 40 {
		p.WearFromUse()
	}
	worn := p.SlotRepairCost(weapon)
	if worn < 40*bestIlvl/100 {
		t.Fatalf("repair price of the worn ilvl-%d weapon = %d", bestIlvl, worn)
	}
	if _, err := p.UnequipSlot(weapon); err != nil {
		t.Fatal(err)
	}
	if got := p.SlotRepairCost(weapon); got != worn {
		t.Fatalf("unequipping the weapon changed the slot's repair price %d -> %d", worn, got)
	}
	snap := p.Snapshot()
	_, restored := coreLoopProfile(t, 0)
	if err := restored.Restore(snap); err != nil {
		t.Fatal(err)
	}
	if got := restored.SlotRepairCost(weapon); got != worn {
		t.Fatalf("the repair price must survive a save: %d -> %d", worn, got)
	}
	p.Gold = worn
	if cost, err := p.RepairSlot(weapon); err != nil || cost != worn {
		t.Fatalf("RepairSlot = %d %v, want %d", cost, err, worn)
	}
	if p.DurabilityIlvl[weapon] != 0 {
		t.Fatal("a repair must reset the slot's recorded item level")
	}
}

// Death and use wear equipped durable gear, broken gear grants no stats, and repairs cost gold scaled by item level and missing durability.
func TestDurabilityLossBreakAndRepairCost(t *testing.T) {
	bundle, p := coreLoopProfile(t, 0)
	rules := data.CoreLoop().Durability
	weapon := 0 // EquipmentSlotNames[0] == "weapon"
	if cur, maxDur, ok := p.SlotDurability(weapon); !ok || cur != rules.Max || maxDur != rules.Max {
		t.Fatalf("a fresh weapon slot has %d/%d durability (durable %v), want full %d", cur, maxDur, ok, rules.Max)
	}
	p.ApplyDeathDurabilityLoss()
	deathLoss := int(math.Ceil(float64(rules.Max) * rules.DeathLossPct))
	if cur, _, _ := p.SlotDurability(weapon); cur != rules.Max-deathLoss {
		t.Fatalf("after a death the weapon has %d durability, want %d", cur, rules.Max-deathLoss)
	}
	neck := 4 // jewelry never wears
	if _, _, ok := p.SlotDurability(neck); ok {
		t.Fatal("the neck slot must not have durability")
	}
	p.WearFromUse()
	if cur, _, _ := p.SlotDurability(weapon); cur != rules.Max-deathLoss-1 {
		t.Fatalf("use must wear one point, weapon at %d", cur)
	}

	// Repair cost: ceil(missing x item level x rate), so it scales with both the damage and the item level.
	weaponID, _ := p.Equip.Equipped("weapon")
	wm, _ := bundle.ItemMeta(weaponID)
	missing := deathLoss + 1
	want := max(1, int(math.Ceil(float64(missing)*float64(wm.ItemLevel)*rules.RepairGoldPerPointIlvl)))
	if got := p.SlotRepairCost(weapon); got != want {
		t.Fatalf("weapon repair cost = %d, want %d", got, want)
	}
	p.WearFromUse()
	if more := p.SlotRepairCost(weapon); more < want {
		t.Fatalf("more damage must not cost less to repair: %d < %d", more, want)
	}
	if p.LowDurabilitySlots() != nil {
		t.Fatal("lightly worn gear must not warn")
	}

	bonuses := p.StatBonuses()
	var broke []int
	for range rules.Max {
		broke = append(broke, p.WearFromUse()...)
	}
	if len(broke) == 0 || !p.SlotBroken(weapon) || len(p.LowDurabilitySlots()) == 0 {
		t.Fatalf("wearing out the gear must break it: broke %v", broke)
	}
	brokenBonuses := p.StatBonuses()
	if brokenBonuses.PowerBonus >= bonuses.PowerBonus || brokenBonuses.MaxHealth >= bonuses.MaxHealth {
		t.Fatalf("broken gear must grant no stats: power %.0f -> %.0f, health %.0f -> %.0f", bonuses.PowerBonus, brokenBonuses.PowerBonus, bonuses.MaxHealth, brokenBonuses.MaxHealth)
	}

	// Persisted across a save.
	snap := p.Snapshot()
	_, restored := coreLoopProfile(t, 0)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !restored.SlotBroken(weapon) {
		t.Fatal("durability must survive a save and restore")
	}

	total := p.RepairAllCost()
	p.Gold = total - 1
	if _, err := p.RepairAll(); !errors.Is(err, progression.ErrRepairGold) || !p.SlotBroken(weapon) {
		t.Fatalf("an unaffordable repair must change nothing: %v", err)
	}
	p.Gold = total
	if cost, err := p.RepairAll(); err != nil || cost != total || p.Gold != 0 || p.SlotBroken(weapon) {
		t.Fatalf("RepairAll: cost %d err %v gold %d", cost, err, p.Gold)
	}
	if got := p.StatBonuses(); math.Abs(got.PowerBonus-bonuses.PowerBonus) > 1e-9 {
		t.Fatalf("repaired gear must grant its stats again: power %.0f, want %.0f", got.PowerBonus, bonuses.PowerBonus)
	}
	if _, err := p.RepairAll(); !errors.Is(err, progression.ErrNothingToRepair) {
		t.Fatalf("repairing intact gear: %v", err)
	}
	v := p.DurabilityView()
	if v.Max[weapon] != uint8(rules.Max) || v.Cur[weapon] != uint8(rules.Max) || v.Max[neck] != 0 || v.RepairCost != 0 {
		t.Fatalf("durability view = %+v", v)
	}
}

// The item-level ladder has four rungs, each above the previous one, and every class has gear on each rung.
func TestEndgameLadderRungsAscend(t *testing.T) {
	for i := 1; i < int(progression.EndgameTierCount); i++ {
		if progression.EndgameLadder[i].MinLevel <= progression.EndgameLadder[i-1].MaxLevel {
			t.Fatalf("rung %d starts at %d, not above rung %d's %d", i, progression.EndgameLadder[i].MinLevel, i-1, progression.EndgameLadder[i-1].MaxLevel)
		}
	}
	for ci := range uint8(3) {
		_, p := coreLoopProfile(t, ci)
		for tier := range progression.EndgameTierCount {
			if len(p.LadderCandidates(tier)) == 0 {
				t.Fatalf("class %d has no gear on rung %d", ci, tier)
			}
		}
	}
	if progression.DungeonEndgameTier(data.DiffNormal, 0) != progression.EndgameTierNormal ||
		progression.DungeonEndgameTier(data.DiffHeroic, 0) != progression.EndgameTierHeroic ||
		progression.DungeonEndgameTier(data.DiffAscent, progression.MidKeystoneLevel) != progression.EndgameTierRaid ||
		progression.DungeonEndgameTier(data.DiffAscent, progression.HighKeystoneLevel) != progression.EndgameTierMythic ||
		progression.RaidEndgameTier(data.DiffNormal) != progression.EndgameTierRaid ||
		progression.RaidEndgameTier(data.DiffMythic) != progression.EndgameTierMythic {
		t.Fatal("difficulty to ladder rung mapping is wrong")
	}
}

func ladderTierOf(t *testing.T, bundle *data.Bundle, itemID string) progression.EndgameTier {
	t.Helper()
	m, ok := bundle.ItemMeta(itemID)
	if !ok {
		t.Fatalf("%s has no item meta", itemID)
	}
	for tier, r := range progression.EndgameLadder {
		if m.ItemLevel >= r.MinLevel && m.ItemLevel <= r.MaxLevel {
			return progression.EndgameTier(tier)
		}
	}
	t.Fatalf("%s item level %d is on no rung", itemID, m.ItemLevel)
	return 0
}

// Track 1, 5-player dungeons and keystones: a ladder piece per looted final boss at the cap, up to the weekly cap, reset by the weekly cycle.
func TestEndgameDungeonTrackWeeklyCap(t *testing.T) {
	bundle, p := coreLoopProfile(t, 2)
	if _, err := p.GrantDungeonEndgamePiece(data.DiffNormal, 0); !errors.Is(err, progression.ErrEndgameNotAtCap) {
		t.Fatalf("below the cap: %v", err)
	}
	p.Level = progression.LevelCap()
	now := time.Now().UTC()
	p.EnsureInstanceCycle(now)
	for i := range progression.EndgameDungeonWeeklyCap {
		diff, key := data.DiffNormal, uint8(0)
		if i%2 == 1 {
			diff, key = data.DiffAscent, progression.HighKeystoneLevel
		}
		id, err := p.GrantDungeonEndgamePiece(diff, key)
		if err != nil {
			t.Fatalf("piece %d: %v", i, err)
		}
		if got, want := ladderTierOf(t, bundle, id), progression.DungeonEndgameTier(diff, key); got != want {
			t.Fatalf("piece %s is on rung %d, want %d", id, got, want)
		}
	}
	if _, err := p.GrantDungeonEndgamePiece(data.DiffNormal, 0); !errors.Is(err, progression.ErrEndgameWeeklyCap) || p.EndgameDungeonPiecesLeft() != 0 {
		t.Fatalf("past the weekly cap: %v", err)
	}
	if !p.EnsureInstanceCycle(now.Add(8 * 24 * time.Hour)) {
		t.Fatal("expected a new weekly cycle")
	}
	if p.EndgameDungeonPiecesLeft() != progression.EndgameDungeonWeeklyCap {
		t.Fatalf("the weekly cycle must reset the dungeon track, %d left", p.EndgameDungeonPiecesLeft())
	}
	if _, err := p.GrantDungeonEndgamePiece(data.DiffNormal, 0); err != nil {
		t.Fatalf("new week: %v", err)
	}
}

// Track 2, the raid: a ladder piece per raid boss, locked for the week once looted.
func TestEndgameRaidTrackLockout(t *testing.T) {
	bundle, p := coreLoopProfile(t, 0)
	p.Level = progression.LevelCap()
	p.EnsureInstanceCycle(time.Now().UTC())
	raid := bundle.EncounterByIndex(data.RaidWingStart)
	if !raid.IsRaid {
		t.Fatal("expected a raid encounter")
	}
	if _, err := p.GrantRaidEndgamePiece(bundle.EncounterByIndex(0), data.DiffNormal); err == nil {
		t.Fatal("a 5-player boss is not a raid boss")
	}
	id, err := p.GrantRaidEndgamePiece(raid, data.DiffMythic)
	if err != nil || ladderTierOf(t, bundle, id) != progression.EndgameTierMythic {
		t.Fatalf("Mythic raid piece %s: %v", id, err)
	}
	p.RecordInstanceClear(raid, data.DiffMythic, 0, 120)
	if _, err := p.GrantRaidEndgamePiece(raid, data.DiffMythic); !errors.Is(err, progression.ErrEndgameLockedOut) {
		t.Fatalf("a locked raid boss: %v", err)
	}
	if id, err := p.GrantRaidEndgamePiece(raid, data.DiffNormal); err != nil || ladderTierOf(t, bundle, id) != progression.EndgameTierRaid {
		t.Fatalf("the lockout is per difficulty: %s %v", id, err)
	}
}

// Track 3, weekly quests: each weekly quest turned in at the cap pays a Heroic ladder piece, once per week.
func TestEndgameWeeklyQuestTrack(t *testing.T) {
	_, p := coreLoopProfile(t, 1)
	p.Level = progression.LevelCap()
	before := countLadderItems(p, progression.EndgameTierHeroic)
	if p.AcceptAllByCategory(data.QuestCatWeekly, nil) == 0 {
		t.Fatal("no weekly quest accepted")
	}
	for range 3 {
		if _, err := p.OnBossDefeated("glacial-sovereign", "boss-sentinel"); err != nil {
			t.Fatalf("OnBossDefeated: %v", err)
		}
	}
	idx := p.QuestIndexByID("weekly-dungeon-master")
	if p.QuestStateOf("weekly-dungeon-master") != protocol.QuestStateReadyClaim {
		t.Fatal("weekly-dungeon-master not ready")
	}
	if _, _, _, items, _, err := p.ClaimQuest(idx); err != nil || len(items) == 0 {
		t.Fatalf("ClaimQuest: items %v err %v", items, err)
	}
	if got := countLadderItems(p, progression.EndgameTierHeroic); got != before+1 {
		t.Fatalf("the weekly quest must pay one Heroic ladder piece: %d -> %d", before, got)
	}
	if _, err := p.AcceptQuest(idx); err == nil {
		t.Fatal("a weekly quest is done once per week")
	}
}

// countLadderItems counts the items of rung tier the character holds in bag and warehouse.
func countLadderItems(p *progression.Profile, tier progression.EndgameTier) int {
	ids := map[string]bool{}
	for _, id := range p.LadderCandidates(tier) {
		ids[id] = true
	}
	n := 0
	for i := range p.Bag.Len() {
		if st := p.Bag.Slot(i); !st.Empty() && ids[st.Item] {
			n += st.Count
		}
	}
	if p.Bank != nil {
		for i := range p.Bank.Len() {
			if st := p.Bank.Slot(i); !st.Empty() && ids[st.Item] {
				n += st.Count
			}
		}
	}
	return n
}
