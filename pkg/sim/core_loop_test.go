package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Leveling time model, documented here and asserted below: a player turns in every quest whose recommended level it has reached (each daily and weekly quest once), at questMinutes per quest, and otherwise grinds the open-world camp that pays the most kill XP after the level-gap multiplier (scaledWildXP), among regular camps at most grindLevelsAbove its level, at killsPerHour kills. Dungeon boss XP, quest-objective kills and rested bonuses are left out, so the estimate is an upper bound on the time a quest-and-grind player needs.
const (
	questMinutes     = 10.0
	killsPerHour     = 45.0
	grindLevelsAbove = 3
)

// The level cap is reachable from quest XP plus bounded open-world kill XP in 8 to 40 hours under the model above.
func TestLevelCapReachableInModeledTime(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	levelCap := data.CoreLoop().Leveling.Cap
	questXP := func(id string) int {
		for _, q := range bundle.Quests.Quests {
			if q.ID != id {
				continue
			}
			xp := 0
			for _, r := range q.Rewards {
				if r.Kind == "xp" {
					xp += r.Quantity()
				}
			}
			return xp
		}
		return 0
	}
	done := map[string]bool{}
	level, xp := 1, 0
	hours, questTotal, killTotal := 0.0, 0, 0
	for level < levelCap {
		quest := ""
		for _, q := range bundle.Quests.Quests {
			if !done[q.ID] && data.MetaForQuest(q.ID).RecommendedLv <= level {
				quest = q.ID
				break
			}
		}
		if quest != "" {
			done[quest] = true
			gain := questXP(quest)
			xp += gain
			questTotal += gain
			hours += questMinutes / 60
		} else {
			best := 0
			for _, c := range world.MonsterCamps {
				if c.Kind >= 4 || int(c.Level) > level+grindLevelsAbove {
					continue
				}
				best = max(best, scaledWildXP(int(c.XP), int(c.Level), level))
			}
			if best == 0 {
				t.Fatalf("no camp pays XP at level %d", level)
			}
			xp += best
			killTotal += best
			hours += 1 / killsPerHour
		}
		for level < levelCap && xp >= data.CoreLoop().Leveling.XPToNextLevel(level) {
			xp -= data.CoreLoop().Leveling.XPToNextLevel(level)
			level++
		}
	}
	t.Logf("level %d in %.1f h: %d quest XP from %d quests + %d kill XP", levelCap, hours, questTotal, len(done), killTotal)
	if hours < 8 || hours > 40 {
		t.Fatalf("modeled time to the level cap = %.1f h, want 8..40", hours)
	}
	if questTotal+killTotal < data.CoreLoop().Leveling.TotalXPToCap() {
		t.Fatalf("XP sources %d do not cover the %d XP to the cap", questTotal+killTotal, data.CoreLoop().Leveling.TotalXPToCap())
	}
}

func newCoreLoopWorld(t *testing.T) (*World, *playerState) {
	t.Helper()
	const peer netplay.PeerID = 1
	w := newLeaderTestWorld(t, peer)
	_ = w.DrainProfileUpdates()
	return w, w.players[peer]
}

func bagCount(p *playerState, itemID string) int { return p.profile.Bag.Count(itemID) }

// useItem sends CmdUseBagSlot for the first bag stack of itemID.
func useItem(t *testing.T, w *World, p *playerState, itemID string) {
	t.Helper()
	for i := range p.profile.Bag.Len() {
		if st := p.profile.Bag.Slot(i); !st.Empty() && st.Item == itemID {
			w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(i)})
			return
		}
	}
	t.Fatalf("%s not in bag", itemID)
}

func stepSeconds(w *World, sec float64) {
	for range w.secToTicks(sec) {
		w.Step()
	}
}

// At least eight consumables (health and mana potions, food, elixirs and a revive item) are governed by shared category cooldowns; food and elixir buffs replace each other within their category, food is refused in combat and the revive item works only while dead.
func TestConsumableCategoriesCooldownsAndStacking(t *testing.T) {
	rules := data.CoreLoop().Consumables
	cats := map[string]int{}
	revive := false
	for _, def := range rules.Items {
		cats[def.Category]++
		revive = revive || def.Revive
	}
	if len(rules.Items) < 8 || cats["potion"] < 2 || cats["food"] == 0 || cats["elixir"] == 0 || !revive {
		t.Fatalf("consumable rules cover %d items by category %v (revive %v)", len(rules.Items), cats, revive)
	}

	w, p := newCoreLoopWorld(t)
	w.GrantForTest(p.peerID, 0, map[string]int{"health-potion": 2, "potion-purify": 2, "elixir-fury": 1, "elixir-aegis": 1, "cooked-skewers": 2, "feast-starlight": 1, "ember-of-rekindling": 2})

	// consumed uses one itemID from the bag and reports whether the server consumed it.
	consumed := func(itemID string) bool {
		before := bagCount(p, itemID)
		useItem(t, w, p, itemID)
		return bagCount(p, itemID) < before
	}

	// Shared potion cooldown: a health potion puts the purifying potion on cooldown too.
	_ = p.sheet.SetBase("health", p.maxHealth*0.4)
	if !consumed("health-potion") || p.potionCDTicks == 0 {
		t.Fatalf("health potion not used: cd %d", p.potionCDTicks)
	}
	if consumed("potion-purify") {
		t.Fatal("a potion on the shared potion cooldown must be refused")
	}
	stepSeconds(w, 11)
	if !consumed("potion-purify") {
		t.Fatal("after the shared cooldown the potion must work")
	}

	// Elixirs: the second replaces the first after the category cooldown.
	if !consumed("elixir-fury") || !effectActive(p.sheet, "elixir-fury-buff") || p.cr.itemCD["elixir"] == 0 {
		t.Fatal("elixir-fury must apply its buff and start the elixir cooldown")
	}
	if consumed("elixir-aegis") {
		t.Fatal("an elixir on the elixir cooldown must be refused")
	}
	stepSeconds(w, 4)
	if !consumed("elixir-aegis") || effectActive(p.sheet, "elixir-fury-buff") || !effectActive(p.sheet, "elixir-aegis-buff") {
		t.Fatal("a second elixir must replace the first one, not stack with it")
	}

	// Food: refused in combat; buffs of two foods do not stack.
	p.combatTicks = w.secToTicks(5)
	if consumed("cooked-skewers") {
		t.Fatal("food must be refused in combat")
	}
	p.combatTicks = 0
	if !consumed("cooked-skewers") || !effectActive(p.sheet, "cooked-skewers-buff") {
		t.Fatal("food out of combat must work")
	}
	stepSeconds(w, 6)
	if !consumed("feast-starlight") || effectActive(p.sheet, "cooked-skewers-buff") || !effectActive(p.sheet, "feast-starlight-buff") {
		t.Fatal("a second food buff must replace the first one")
	}
	if !effectActive(p.sheet, "elixir-aegis-buff") {
		t.Fatal("food must not remove an elixir buff of another category")
	}

	// Revive item: only while dead, then on its long shared cooldown.
	if consumed("ember-of-rekindling") {
		t.Fatal("the revive item must be refused while alive")
	}
	_ = p.sheet.SetBase("health", 0)
	w.Step()
	if consumed("health-potion") {
		t.Fatal("a dead player must not drink potions")
	}
	if !consumed("ember-of-rekindling") || p.isDead() {
		t.Fatalf("the revive item must revive a dead player: health %.0f", p.sheet.Value("health"))
	}
	if hp := p.sheet.Value("health"); math.Abs(hp-math.Round(p.maxHealth*0.35)) > 1 {
		t.Fatalf("revived with %.0f health, want 35%% of %.0f", hp, p.maxHealth)
	}
	_ = p.sheet.SetBase("health", 0)
	w.Step()
	if consumed("ember-of-rekindling") || !p.isDead() {
		t.Fatal("the revive item must be on its shared cooldown")
	}

	// The profile update carries the running category cooldowns.
	w.markProfileDirty(p.peerID, "")
	cl, ok := protocol.CoreLoopOf(w.DrainProfileUpdates()[p.peerID].Ext)
	found := false
	for _, c := range cl.Cooldowns {
		found = found || (c.Category == "revive" && c.RemainingDsc > 0)
	}
	if !ok || !found {
		t.Fatalf("core-loop extension cooldowns = %+v (ok %v)", cl.Cooldowns, ok)
	}
}

// Waypoint teleports go only to unlocked waypoints, never in combat or while dead, and cost gold.
func TestWaypointTeleportRules(t *testing.T) {
	w, p := newCoreLoopWorld(t)
	const target = 1
	wp := world.Waypoints[target]
	if wp.DefaultUnlocked || p.profile.UnlockedWaypoints[wp.ID] {
		t.Fatalf("waypoint %s must start locked", wp.ID)
	}
	teleport := func() { w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: target}) }
	at := func() bool { return math.Hypot(float64(p.x-wp.X), float64(p.z-wp.Z)) < 1 }

	p.profile.Gold = 100
	teleport()
	if at() || p.profile.Gold != 100 {
		t.Fatal("a locked waypoint must be refused")
	}
	p.profile.UnlockWaypoint(target)
	p.profile.Gold = 100
	p.combatTicks = w.secToTicks(3)
	teleport()
	if at() || p.profile.Gold != 100 {
		t.Fatal("a teleport in combat must be refused")
	}
	p.combatTicks = 0
	_ = p.sheet.SetBase("health", 0)
	teleport()
	if at() || p.profile.Gold != 100 {
		t.Fatal("a dead player must not teleport")
	}
	w.revivePlayer(p, 1)
	p.profile.Gold = WaypointTeleportGold - 1
	teleport()
	if at() || p.profile.Gold != WaypointTeleportGold-1 {
		t.Fatal("a teleport the player cannot afford must be refused")
	}
	p.profile.Gold = 100
	teleport()
	if !at() || p.profile.Gold != 100-WaypointTeleportGold {
		t.Fatalf("an unlocked teleport must move the player for %d gold: at %v gold %d", WaypointTeleportGold, at(), p.profile.Gold)
	}
}

// Every mount is at least 1.6x walking speed and the server's speed limit follows the mount; mounting is refused in combat and in instances, and taking damage dismounts.
func TestMountSpeedAndCombatRules(t *testing.T) {
	w, p := newCoreLoopWorld(t)
	for _, m := range progression.MountCatalog {
		p.mountedID = m.ID
		if mult := p.mountSpeedMultiplier(); mult < 1.6 {
			t.Fatalf("mount %s moves at %.2fx walking speed, want >= 1.6x", m.Key, mult)
		}
	}
	p.mountedID = 0
	walkLimit := w.maxHorizontalSpeed(p)
	p.mountedID = 1
	mountLimit := w.maxHorizontalSpeed(p)
	if mountLimit <= walkLimit {
		t.Fatalf("mounted speed limit %.2f must exceed walking %.2f", mountLimit, walkLimit)
	}
	// A client claiming twice the mounted speed is clamped to it.
	dt := float32(1) / float32(w.tickRate)
	fromX, fromZ := p.x, p.z
	p.x = fromX + 2*mountLimit*dt
	if !w.enforceSpeedLimit(p, fromX, fromZ, dt) || math.Abs(float64(p.x-fromX-mountLimit*dt)) > 1e-3 {
		t.Fatalf("an over-speed mounted step must be clamped to the mount limit: moved %.3f, limit %.3f", p.x-fromX, mountLimit*dt)
	}
	p.mountedID = 0

	mount := func() {
		w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdMountAction, Arg: protocol.MountActToggle})
	}
	p.combatTicks = w.secToTicks(3)
	mount()
	if p.mountedID != 0 {
		t.Fatal("mounting in combat must be refused")
	}
	p.combatTicks = 0
	mount()
	if p.mountedID == 0 {
		t.Fatal("mounting out of combat in the open world must work")
	}
	w.damagePlayerFrom(p, 5, p.x+1, p.z, "test")
	if p.mountedID != 0 {
		t.Fatal("taking damage must dismount")
	}

	iw, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
	iw.mountPlayer(ps[0], 1)
	if ps[0].mountedID != 0 {
		t.Fatal("mounting inside an instance must be refused")
	}
}

// Equipped gear wears from combat hits and death, broken gear loses its stats, and the repair is served only next to a repair NPC for gold scaled by item level and damage.
func TestDurabilityWearDeathBreakAndRepair(t *testing.T) {
	w, p := newCoreLoopWorld(t)
	rules := data.CoreLoop().Durability
	const weapon = 0
	for range rules.WearEveryHits {
		w.markInCombat(p)
	}
	if cur, _, _ := p.profile.SlotDurability(weapon); cur != rules.Max-1 {
		t.Fatalf("%d combat hits must wear one point, weapon at %d", rules.WearEveryHits, cur)
	}
	_ = p.sheet.SetBase("health", 0)
	w.Step()
	deathLoss := int(math.Ceil(float64(rules.Max) * rules.DeathLossPct))
	if cur, _, _ := p.profile.SlotDurability(weapon); cur != rules.Max-1-deathLoss {
		t.Fatalf("death must cost %d durability, weapon at %d", deathLoss, cur)
	}
	w.revivePlayer(p, 1)
	p.combatTicks = 0

	// Wear everything down to one point, then one more use breaks it: the next profile drain rebuilds the stats without it.
	for i := range p.profile.DurabilityLoss {
		if _, _, ok := p.profile.SlotDurability(i); ok {
			p.profile.DurabilityLoss[i] = uint8(rules.Max - 1)
		}
	}
	_ = w.DrainProfileUpdates()
	healthBefore := p.maxHealth
	p.cr.wearHits = rules.WearEveryHits - 1
	w.markInCombat(p)
	if !p.profile.SlotBroken(weapon) {
		t.Fatal("the weapon must break")
	}
	up := w.DrainProfileUpdates()[p.peerID]
	if p.maxHealth >= healthBefore {
		t.Fatalf("broken gear must stop granting health: %.0f -> %.0f", healthBefore, p.maxHealth)
	}
	cl, ok := protocol.CoreLoopOf(up.Ext)
	if !ok || cl.Durability.Max[weapon] != uint8(rules.Max) || cl.Durability.Cur[weapon] != 0 || !cl.Durability.SlotLow(weapon, rules.LowPct) {
		t.Fatalf("core-loop durability view = %+v (ok %v)", cl.Durability, ok)
	}

	// Repair: refused away from a repair NPC, paid next to one.
	var smith *townNPCState
	for _, n := range w.townNPCs {
		if n.def.ID == "forgemaster" {
			smith = n
		}
	}
	if smith == nil {
		t.Fatal("no forgemaster in town")
	}
	cost := p.profile.RepairAllCost()
	if cost <= 0 || cost != int(cl.Durability.RepairCost) {
		t.Fatalf("repair cost %d, view %d", cost, cl.Durability.RepairCost)
	}
	p.profile.Gold = cost + 50
	p.x, p.z = smith.x+float32(rules.RepairRange)+20, smith.z
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActRepairAll})
	if !p.profile.SlotBroken(weapon) || p.profile.Gold != cost+50 {
		t.Fatal("a repair away from the repair NPC must be refused")
	}
	p.x, p.z = smith.x+1, smith.z
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActRepairSlotBase + weapon})
	weaponCost := cost + 50 - p.profile.Gold
	if p.profile.SlotBroken(weapon) || weaponCost <= 0 || weaponCost >= cost {
		t.Fatalf("a single-slot repair must fix the weapon for part of the full price: paid %d of %d", weaponCost, cost)
	}
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdShopAction, Arg: protocol.ShopActRepairAll})
	if p.profile.RepairAllCost() != 0 || p.profile.Gold != 50 {
		t.Fatalf("repair all must fix the rest: gold %d left, %d still owed", p.profile.Gold, p.profile.RepairAllCost())
	}
	_ = w.DrainProfileUpdates()
	if p.maxHealth < healthBefore {
		t.Fatalf("repaired gear must grant its health again: %.0f < %.0f", p.maxHealth, healthBefore)
	}
}

// Talent commands spend only owned points, every point measurably changes combat output, and the respec charges its gold price.
func TestTalentCommandsAreServerAuthoritative(t *testing.T) {
	w, p := newCoreLoopWorld(t)
	invest := func(idx uint8) { w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdInvestTalent, Arg: idx}) }
	invest(0)
	if p.profile.TalentPointsSpent() != 0 {
		t.Fatal("a level 1 character owns no talent point")
	}
	w.SetLevelForTest(p.peerID, 5) // two points
	list := w.bundle.TalentsForClass(p.classDef.ID)
	dmgIdx := -1
	for i, td := range list {
		if td.DamagePct > 0 && dmgIdx < 0 {
			dmgIdx = i
		}
	}
	if dmgIdx < 0 {
		t.Fatal("expected a damage talent")
	}
	before := p.outgoingDamageFactor()
	invest(uint8(dmgIdx))
	if after := p.outgoingDamageFactor(); after <= before {
		t.Fatalf("a damage talent must raise outgoing damage: %.3f -> %.3f", before, after)
	}
	invest(uint8(dmgIdx))
	invest(uint8(dmgIdx))
	if p.profile.TalentPointsSpent() != 2 {
		t.Fatalf("spent %d points with 2 owned", p.profile.TalentPointsSpent())
	}

	cost := p.profile.TalentRespecCost()
	p.profile.Gold = cost - 1
	invest(255)
	if p.profile.TalentPointsSpent() != 2 {
		t.Fatal("an unaffordable respec must change nothing")
	}
	p.profile.Gold = cost
	invest(255)
	if p.profile.TalentPointsSpent() != 0 || p.profile.Gold != 0 || p.profile.AvailableTalentPoints() != 2 {
		t.Fatalf("respec: spent %d gold %d free %d", p.profile.TalentPointsSpent(), p.profile.Gold, p.profile.AvailableTalentPoints())
	}
	w.markProfileDirty(p.peerID, "")
	up := w.DrainProfileUpdates()[p.peerID]
	cl, ok := protocol.CoreLoopOf(up.Ext)
	if !ok || cl.TalentPointsEarned != 2 || cl.TalentPointsSpent != 0 || up.TalentPoints != 2 || int(cl.LevelCap) != progression.LevelCap() {
		t.Fatalf("talent view: %+v points %d", cl, up.TalentPoints)
	}
}

// Soulbound items cannot be offered in a trade, and the server refuses gear above the character's level or for another role.
func TestBoundTradeAndEquipRestrictions(t *testing.T) {
	w, p := newCoreLoopWorld(t)
	w.GrantForTest(p.peerID, 0, map[string]int{"aether-relic-blade": 1, "aether-shard": 3, "knight-cuirass": 1})
	slotOf := func(id string) uint8 {
		for i := range p.profile.Bag.Len() {
			if st := p.profile.Bag.Slot(i); !st.Empty() && st.Item == id {
				return uint8(i)
			}
		}
		t.Fatalf("%s not in bag", id)
		return 0
	}
	trade := func(arg uint8) { w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdTradeAction, Arg: arg}) }
	trade(protocol.TradeActOpenPartnerBase + 0)
	if p.trade == nil || !p.trade.active {
		t.Fatal("expected an open trade")
	}
	trade(protocol.TradeActAddBagSlotBase + slotOf("aether-relic-blade"))
	if len(p.trade.myItems) != 0 {
		t.Fatal("a soulbound item must not enter a trade")
	}
	trade(protocol.TradeActAddBagSlotBase + slotOf("aether-shard"))
	if len(p.trade.myItems) != 1 {
		t.Fatal("an unbound item must enter the trade")
	}
	trade(protocol.TradeActCancel)

	// knight-cuirass is level-gated tank plate; this world's player is the arcanist (dps).
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: slotOf("knight-cuirass")})
	if id, _ := p.profile.Equip.Equipped("armor"); id == "knight-cuirass" {
		t.Fatal("equipping above the character's level must be refused")
	}
	w.SetLevelForTest(p.peerID, progression.LevelCap())
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: slotOf("knight-cuirass")})
	if id, _ := p.profile.Equip.Equipped("armor"); id == "knight-cuirass" {
		t.Fatal("equipping another role's armor must be refused")
	}
	if notice := rendered(w.dirtyProfiles[p.peerID]); notice != "你的职业定位无法装备该物品" {
		t.Fatalf("role refusal notice = %q", notice)
	}
}
