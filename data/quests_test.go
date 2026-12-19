package data_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

// questObjectiveBiome resolves the overworld biome an objective sends the player to, from the location of its camp, waypoint, wind current, chest, gather node or NPC.
func questObjectiveBiome(o quest.Objective) (world.BiomeID, bool) {
	x, z, ok := world.QuestLocation(o.Target)
	if !ok {
		return 0, false
	}
	return world.BiomeAt(x, z).ID, true
}

func isTownNPCNode(node string) bool {
	_, ok := world.FindNPCByYarnNode(node)
	return ok
}

func TestEveryQuestHasAGiverAndATurnInNPC(t *testing.T) {
	b := loadBundle(t)
	autoStart, withGiver := 0, 0
	for _, q := range b.Quests.Quests {
		meta := data.MetaForQuest(q.ID)
		if q.AutoStart {
			autoStart++
		}
		if meta.AutoClaim {
			t.Errorf("quest %q pays its rewards without a turn-in", q.ID)
		}
		if !isTownNPCNode(meta.TurnInNPC) {
			t.Errorf("quest %q turns in to %q, which is no NPC in pkg/world", q.ID, meta.TurnInNPC)
		}
		switch {
		case isTownNPCNode(meta.GiverNPC):
			withGiver++
		case !q.AutoStart:
			t.Errorf("quest %q has no giver NPC (%q) and does not start automatically", q.ID, meta.GiverNPC)
		}
	}
	if autoStart > 2 {
		t.Errorf("%d autoStart quests, want at most 2 intro quests", autoStart)
	}
	if want := len(b.Quests.Quests) - autoStart; withGiver < want {
		t.Errorf("%d quests have a giver NPC, want >= %d", withGiver, want)
	}
	if data.MaxActiveQuests < 20 {
		t.Errorf("MaxActiveQuests = %d, want >= 20", data.MaxActiveQuests)
	}
}

func TestMainStoryIsOneAcyclicChainAcrossTheContinent(t *testing.T) {
	b := loadBundle(t)
	main := map[string]quest.Quest{}
	for _, q := range b.Quests.Quests {
		if data.MetaForQuest(q.ID).Category == data.QuestCatMain {
			main[q.ID] = q
		}
	}
	if len(main) < 12 {
		t.Fatalf("main story has %d quests, want >= 12", len(main))
	}
	// Each step requires exactly the previous step; one root requires nothing.
	next := map[string]string{}
	root := ""
	for id, q := range main {
		switch len(q.Requires) {
		case 0:
			if root != "" {
				t.Fatalf("main story has two roots: %q and %q", root, id)
			}
			root = id
		case 1:
			prev := q.Requires[0]
			if _, ok := main[prev]; !ok {
				t.Fatalf("main quest %q requires %q, which is not a main quest", id, prev)
			}
			if other, dup := next[prev]; dup {
				t.Fatalf("main story branches after %q: %q and %q", prev, other, id)
			}
			next[prev] = id
		default:
			t.Fatalf("main quest %q requires %v, want one predecessor", id, q.Requires)
		}
	}
	if root == "" {
		t.Fatal("main story has no root quest")
	}
	bosses := map[string]data.EncounterDef{}
	for _, enc := range b.Encounters.Encounters {
		bosses[enc.BossID] = enc
	}
	var chain []string
	seen := map[string]bool{}
	for id := root; id != ""; id = next[id] {
		if seen[id] {
			t.Fatalf("main story loops back to %q", id)
		}
		seen[id] = true
		chain = append(chain, id)
	}
	if len(chain) != len(main) {
		t.Fatalf("walking the chain from %q visits %d of %d main quests", root, len(chain), len(main))
	}

	biomes := map[world.BiomeID]bool{}
	wings := map[string]bool{}
	for _, id := range chain {
		q := main[id]
		meta := data.MetaForQuest(id)
		if !isTownNPCNode(meta.GiverNPC) || !isTownNPCNode(meta.TurnInNPC) {
			t.Errorf("main quest %q: giver %q / turn-in %q must be NPCs in pkg/world", id, meta.GiverNPC, meta.TurnInNPC)
		}
		for _, o := range q.Objectives {
			if biome, ok := questObjectiveBiome(o); ok {
				biomes[biome] = true
			}
			resolved := false
			switch o.Kind {
			case quest.KindDefeat:
				if enc, ok := bosses[o.Target]; ok {
					resolved = true
					if !enc.IsRaid {
						wings[enc.ID] = true
					}
				} else {
					_, _, resolved = world.QuestLocation(o.Target)
				}
			case quest.KindReach:
				_, _, resolved = world.QuestLocation(o.Target)
				resolved = resolved || questReachTargets[o.Target]
			case quest.KindTalk:
				resolved = isTownNPCNode(o.Target)
			case quest.KindCollect:
				resolved = b.Items.Has(o.Target)
			}
			if !resolved {
				t.Errorf("main quest %q objective %q: %s target %q resolves to no world location, mob, item or encounter", id, o.ID, o.Kind, o.Target)
			}
		}
	}
	if len(biomes) != 4 {
		t.Errorf("main story visits %d biomes, want all 4", len(biomes))
	}
	if len(wings) < 2 {
		t.Errorf("main story sends the player into %d dungeon wings, want >= 2", len(wings))
	}
	last := main[chain[len(chain)-1]]
	final := false
	for _, o := range last.Objectives {
		if enc, ok := bosses[o.Target]; ok && o.Kind == quest.KindDefeat && enc.IsRaid {
			final = true
		}
	}
	if !final {
		t.Errorf("main story ends with %q, which defeats no raid boss", last.ID)
	}
}

func TestQuestVolumeVarietyAndLevelBands(t *testing.T) {
	b := loadBundle(t)
	quests := b.Quests.Quests
	if len(quests) < 45 {
		t.Fatalf("%d quests, want >= 45", len(quests))
	}
	bosses := map[string]bool{"any-dungeon-boss": true}
	for _, enc := range b.Encounters.Encounters {
		bosses[enc.BossID] = true
	}
	gatherItems := map[string]bool{}
	for _, n := range world.GatherNodes {
		gatherItems[n.ItemID] = true
	}
	perBiome := map[world.BiomeID]int{}
	kinds := map[string]int{}
	var bands [6]int
	daily, weekly := 0, 0
	for _, q := range quests {
		meta := data.MetaForQuest(q.ID)
		switch meta.Category {
		case data.QuestCatDaily:
			if !q.Repeatable {
				t.Errorf("daily quest %q is not repeatable", q.ID)
			}
			daily++
		case data.QuestCatWeekly:
			if !q.Repeatable {
				t.Errorf("weekly quest %q is not repeatable", q.ID)
			}
			weekly++
		}
		if meta.RecommendedLv < 1 || meta.RecommendedLv > 30 {
			t.Errorf("quest %q recommends level %d, want 1..30", q.ID, meta.RecommendedLv)
		} else {
			bands[(meta.RecommendedLv-1)/5]++
		}
		inBiome := map[world.BiomeID]bool{}
		has := map[string]bool{}
		for _, o := range q.Objectives {
			if biome, ok := questObjectiveBiome(o); ok {
				inBiome[biome] = true
			}
			switch o.Kind {
			case quest.KindDefeat:
				if bosses[o.Target] {
					has["dungeon-boss"] = true
				} else {
					has["defeat"] = true
				}
			case quest.KindCollect:
				if gatherItems[o.Target] {
					has["gather"] = true
				} else if b.Items.Has(o.Target) {
					has["drop"] = true
				}
			case quest.KindReach:
				has["reach"] = true
			case quest.KindTalk:
				has["talk"] = true
			}
		}
		for biome := range inBiome {
			perBiome[biome]++
		}
		for k := range has {
			kinds[k]++
		}
	}
	for _, biome := range world.Biomes {
		if perBiome[biome.ID] < 8 {
			t.Errorf("%s has %d quests, want >= 8", biome.Name, perBiome[biome.ID])
		}
	}
	for _, k := range []string{"defeat", "drop", "gather", "reach", "talk", "dungeon-boss"} {
		if kinds[k] < 3 {
			t.Errorf("objective kind %q is used by %d quests, want >= 3", k, kinds[k])
		}
	}
	if daily < 6 || weekly < 3 {
		t.Errorf("%d daily / %d weekly quests, want >= 6 / >= 3", daily, weekly)
	}
	for i, n := range bands {
		if n < 3 {
			t.Errorf("level band %d-%d has %d quests, want >= 3", i*5+1, i*5+5, n)
		}
	}
}
