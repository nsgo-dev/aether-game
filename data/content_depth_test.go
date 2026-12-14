package data_test

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// questProgressTokens are the synthetic quest targets that pkg/progression emits besides real item, camp, and boss IDs.
var (
	questDefeatTokens  = map[string]bool{"any-wild-mob": true, "any-dungeon-boss": true, "windrise-elite": true}
	questCollectTokens = map[string]bool{"trainer-session": true, "shop-purchase": true, "overworld-chest": true, "overworld-explore": true, "skyseed": true, "gear-refine": true, "social-act": true}
	questReachTargets  = map[string]bool{"spire-dungeon": true}
)

func TestQuestCatalogFitsTheProtocolAndEveryTargetExists(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Quests past protocol.MaxQuests ride the ExtTagQuestProgress extension field, which addresses up to MaxQuestCatalog catalog entries.
	if n := len(b.Quests.Quests); n > protocol.MaxQuestCatalog {
		t.Fatalf("%d quests exceed protocol.MaxQuestCatalog (%d); ProfileUpdate would silently drop the tail", n, protocol.MaxQuestCatalog)
	}
	bosses := map[string]bool{}
	for _, enc := range b.Encounters.Encounters {
		bosses[enc.BossID] = true
	}
	camps := map[string]bool{}
	for _, c := range world.MonsterCamps {
		camps[c.ID] = true
	}
	for _, q := range b.Quests.Quests {
		if _, ok := data.QuestCatalogMeta[q.ID]; !ok {
			t.Errorf("quest %q has no QuestCatalogMeta entry (it would default to an auto-claimed main quest)", q.ID)
		}
		for _, req := range q.Requires {
			if b.Quests.Quest(req) == nil {
				t.Errorf("quest %q requires unknown quest %q", q.ID, req)
			}
		}
		for _, o := range q.Objectives {
			ok := false
			switch o.Kind {
			case "defeat":
				ok = bosses[o.Target] || camps[o.Target] || questDefeatTokens[o.Target]
			case "collect":
				ok = b.Items.Has(o.Target) || questCollectTokens[o.Target]
			case "talk":
				ok = b.NPCDialogue.HasNode(o.Target)
			case "reach":
				_, _, located := world.QuestLocation(o.Target)
				ok = questReachTargets[o.Target] || located
			}
			if !ok {
				t.Errorf("quest %q objective %q: %s target %q is never emitted by the game", q.ID, o.ID, o.Kind, o.Target)
			}
		}
	}
}

func TestQuestsCoverEveryBiomeAndEveryBoss(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	targets := map[string]bool{}
	for _, q := range b.Quests.Quests {
		for _, o := range q.Objectives {
			if o.Kind == "defeat" {
				targets[o.Target] = true
			}
		}
	}
	for _, enc := range b.Encounters.Encounters {
		if !targets[enc.BossID] {
			t.Errorf("no quest asks the player to defeat %s (%s)", enc.BossID, enc.ID)
		}
	}
	// Windrise Plains is covered by the any-wild-mob / windrise-elite bounties; the other three biomes each need quests that name their own camps.
	if !targets["windrise-elite"] {
		t.Error("no Windrise Plains elite bounty")
	}
	for biome, prefix := range map[string]string{"Dragonfrost Peaks": "mob-frost", "Amber Canyon": "mob-amber", "Emerald Wetlands": "mob-wet"} {
		n := 0
		for id := range targets {
			if strings.HasPrefix(id, prefix) {
				n++
			}
		}
		if n < 2 {
			t.Errorf("%s: %d quest objectives name its camps, want >= 2", biome, n)
		}
	}
	// The continental expedition is a chain: each leg requires the previous one.
	chain := []string{"side-frost-expedition", "side-amber-sentinels", "side-wetland-temple"}
	for i, id := range chain {
		q := b.Quests.Quest(id)
		if q == nil {
			t.Fatalf("missing expedition quest %q", id)
		}
		if i > 0 && (len(q.Requires) != 1 || q.Requires[0] != chain[i-1]) {
			t.Errorf("%s requires %v, want [%s]", id, q.Requires, chain[i-1])
		}
	}
	if q := b.Quests.Quest("weekly-abyssal-sanctum"); q == nil || !q.Repeatable || data.MetaForQuest(q.ID).Category != data.QuestCatWeekly {
		t.Error("weekly-abyssal-sanctum must exist as a repeatable weekly quest")
	}
}

func TestBossesHavePhaseVarietyBuiltFromEveryMechanicKind(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defaults := map[string]bool{"solar-nova": true, "void-bolt": true, "convergence": true, "tank-buster": true, "shockwave": true}
	kinds := map[data.BossMechanicKind]bool{}
	bespoke := 0
	for i, enc := range b.Encounters.Encounters {
		bt := b.BossTuningByIndex(uint8(i))
		used := map[string]bool{}
		inP1 := map[string]bool{}
		for _, id := range bt.Rotation.Phase1 {
			used[id] = true
			inP1[id] = true
		}
		newInP2 := 0
		for _, id := range bt.Rotation.Phase2 {
			used[id] = true
			if !inP1[id] {
				newInP2++
			}
		}
		for id := range used {
			m := bt.Mechanic(id)
			if m == nil {
				t.Fatalf("%s rotation references missing mechanic %q", enc.ID, id)
			}
			kinds[m.Kind] = true
			if !defaults[id] {
				bespoke++
			}
		}
		if newInP2 == 0 {
			t.Errorf("%s: phase 2 adds no mechanic that phase 1 lacks", enc.ID)
		}
		// The Aether Sentinel is the tutorial boss and keeps its five-mechanic kit; every later boss has a deeper rotation.
		if want := 7; enc.ID != "aether-spire" && len(used) < want {
			t.Errorf("%s uses %d distinct mechanics, want >= %d", enc.ID, len(used), want)
		}
	}
	for _, k := range []data.BossMechanicKind{data.MechNova, data.MechInterrupt, data.MechStack, data.MechTankBuster, data.MechDonut, data.MechOrbs, data.MechAdds} {
		if !kinds[k] {
			t.Errorf("no boss rotation uses mechanic kind %q", k)
		}
	}
	if bespoke < 16 {
		t.Errorf("%d encounter-specific mechanics in rotations, want >= 16", bespoke)
	}
}

func TestBossLootTablesHaveDepth(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]int{
		"boss-sentinel":     17,
		"boss-glacial":      15,
		"boss-astral":       13,
		"boss-raid-warden":  10,
		"boss-raid-twins":   9,
		"boss-raid-eclipse": 10,
	}
	tables := map[string]int{}
	for _, tbl := range b.LootDoc.Tables {
		tables[tbl.Name] = len(tbl.Entries)
		for _, e := range tbl.Entries {
			if e.Item != "" && !b.Items.Has(e.Item) {
				t.Errorf("loot table %s references unknown item %q", tbl.Name, e.Item)
			}
		}
	}
	// Boss gear sits in nested epic / legendary sub-tables (the epic pity target), so depth counts every distinct item a boss table can yield.
	for _, enc := range b.Encounters.Encounters {
		if _, ok := tables[enc.LootTable]; !ok {
			t.Fatalf("%s loot table %q missing", enc.ID, enc.LootTable)
		}
		if n := len(b.LootPreviewItems(enc.LootTable)); n < want[enc.LootTable] {
			t.Errorf("%s: %d distinct items, want >= %d", enc.LootTable, n, want[enc.LootTable])
		}
	}
	// Profile.CraftFirstAvailable treats the last affordable recipe as the highest tier, so the book must stay sorted by shard cost.
	prevCost := 0
	for _, r := range b.Recipes.Recipes() {
		for _, out := range r.Outputs {
			if !b.Items.Has(out.Item) {
				t.Errorf("recipe %s outputs unknown item %q", r.ID, out.Item)
			}
		}
		cost := 0
		for _, in := range r.Inputs {
			if in.Item == "aether-shard" {
				cost += in.Count
			}
		}
		if cost < prevCost {
			t.Errorf("recipe %s costs %d shards, below the previous recipe's %d; keep recipes.yaml in ascending tier order", r.ID, cost, prevCost)
		}
		prevCost = cost
	}
}
