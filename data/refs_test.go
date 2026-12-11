package data_test

import (
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// yarnCommands are the dialogue commands apps/client/dialogue_panel.go dispatches; npc.yarn may only use these.
var yarnCommands = map[string]int{ // command -> argument count
	"open_npc_quests": 0, "jump": 1, "open_bag": 0, "open_forge": 0, "open_professions": 0, "open_quests": 0, "open_achievements": 0, "open_events": 0,
	"accept_daily_quests": 0, "accept_world_quests": 0, "open_map": 0, "open_shop": 0, "open_shop_sell": 0,
	"open_warehouse": 0, "open_talents": 0, "open_trainer": 0, "open_pets": 0, "npc_bless": 0, "enter_dungeon": 2,
}

func loadBundle(t *testing.T) *data.Bundle {
	t.Helper()
	b, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return b
}

func TestLootTablesReferenceRealItemsAndHaveSaneOdds(t *testing.T) {
	b := loadBundle(t)
	tables := map[string]bool{}
	for _, tbl := range b.LootDoc.Tables {
		if tables[tbl.Name] {
			t.Errorf("duplicate loot table %q", tbl.Name)
		}
		tables[tbl.Name] = true
	}
	for _, tbl := range b.LootDoc.Tables {
		if tbl.Rolls != nil && (tbl.Rolls.Min < 0 || tbl.Rolls.Max < tbl.Rolls.Min) {
			t.Errorf("loot table %q rolls %+v is not a valid range", tbl.Name, *tbl.Rolls)
		}
		for _, g := range tbl.Guaranteed {
			if g.Item != "" && !b.Items.Has(g.Item) {
				t.Errorf("loot table %q guarantees unknown item %q", tbl.Name, g.Item)
			}
			if g.Count != nil && (g.Count.Min < 1 || g.Count.Max < g.Count.Min) {
				t.Errorf("loot table %q guaranteed %q count %+v must be a positive range", tbl.Name, g.Item, *g.Count)
			}
		}
		total := 0.0
		for _, e := range tbl.Entries {
			switch {
			case e.Item != "" && !b.Items.Has(e.Item):
				t.Errorf("loot table %q entry references unknown item %q", tbl.Name, e.Item)
			case e.Table != "" && !tables[e.Table]:
				t.Errorf("loot table %q entry references unknown table %q", tbl.Name, e.Table)
			}
			if e.Weight <= 0 || math.IsNaN(e.Weight) || math.IsInf(e.Weight, 0) {
				t.Errorf("loot table %q entry %q/%q has weight %v, want a positive finite weight", tbl.Name, e.Item, e.Table, e.Weight)
			}
			if e.Count != nil && (e.Count.Min < 1 || e.Count.Max < e.Count.Min) {
				t.Errorf("loot table %q entry %q count %+v must be a positive range", tbl.Name, e.Item, *e.Count)
			}
			total += e.Weight
		}
		// Each pick chooses one entry with probability weight/total, so the per-pick drop chances always sum to exactly 1.
		if len(tbl.Entries) > 0 {
			sum := 0.0
			for _, e := range tbl.Entries {
				sum += e.Weight / total
			}
			if sum > 1+1e-9 {
				t.Errorf("loot table %q drop chances sum to %v > 1", tbl.Name, sum)
			}
		}
		for _, p := range tbl.Pity {
			found := false
			for _, e := range tbl.Entries {
				if (p.Item != "" && e.Item == p.Item) || (p.Table != "" && e.Table == p.Table) {
					found = true
				}
			}
			if !found {
				t.Errorf("loot table %q pity %q targets no entry of the table", tbl.Name, p.Name)
			}
			if p.GuaranteeAt < 0 || p.SoftFrom < 0 || (p.GuaranteeAt > 0 && p.SoftFrom >= p.GuaranteeAt) || (p.SoftFrom > 0) != (p.SoftStep > 0) {
				t.Errorf("loot table %q pity %q has inconsistent thresholds %+v", tbl.Name, p.Name, p)
			}
		}
	}
	for _, enc := range b.Encounters.Encounters {
		if !tables[enc.LootTable] {
			t.Errorf("encounter %q drops from unknown loot table %q", enc.ID, enc.LootTable)
		}
	}
	for _, name := range []string{"wild-mob-common", "wild-mob-caster", "wild-mob-elite"} {
		if !tables[name] {
			t.Errorf("wild monster loot table %q used by pkg/progression is missing", name)
		}
	}
}

func TestQuestsReferenceRealNPCsItemsAndPositiveRewards(t *testing.T) {
	b := loadBundle(t)
	npcNodes := map[string]bool{}
	for _, n := range world.TownNPCs {
		npcNodes[n.YarnNode] = true
	}
	for _, q := range b.Quests.Quests {
		meta, ok := data.QuestCatalogMeta[q.ID]
		if !ok {
			continue // reported by TestQuestCatalogFitsTheProtocolAndEveryTargetExists
		}
		if !npcNodes[meta.GiverNPC] {
			t.Errorf("quest %q is given by %q, which is not a Town NPC", q.ID, meta.GiverNPC)
		}
		if meta.FastTravelIdx >= len(world.FastTravelSpots) {
			t.Errorf("quest %q fast-travels to spot %d of %d", q.ID, meta.FastTravelIdx, len(world.FastTravelSpots))
		}
		if meta.RecommendedLv < 1 {
			t.Errorf("quest %q recommends level %d", q.ID, meta.RecommendedLv)
		}
		for _, rew := range q.Rewards {
			if rew.Amount < 0 {
				t.Errorf("quest %q reward %s %q has negative amount %d", q.ID, rew.Kind, rew.ID, rew.Amount)
			}
			if rew.Kind == "item" && !b.Items.Has(rew.ID) {
				t.Errorf("quest %q rewards unknown item %q", q.ID, rew.ID)
			}
		}
		for _, o := range q.Objectives {
			if o.Count < 0 {
				t.Errorf("quest %q objective %q needs a negative count", q.ID, o.ID)
			}
		}
	}
	for id := range data.QuestCatalogMeta {
		if b.Quests.Quest(id) == nil {
			t.Errorf("QuestCatalogMeta has %q, which is not in quests.yaml", id)
		}
	}
}

func TestShopTalentsAndSkillsReferenceRealEntries(t *testing.T) {
	b := loadBundle(t)
	seen := map[string]bool{}
	for _, se := range b.Shop.Items {
		if !b.Items.Has(se.Item) {
			t.Errorf("shop sells unknown item %q", se.Item)
		}
		if se.Price <= 0 {
			t.Errorf("shop item %q has price %d", se.Item, se.Price)
		}
		if seen[se.Item] {
			t.Errorf("shop lists %q twice", se.Item)
		}
		seen[se.Item] = true
	}

	abilities := map[string]time.Duration{}
	for _, a := range b.Abilities.Abilities {
		abilities[a.ID] = a.Cooldown
	}
	classes := map[string]bool{}
	for _, c := range b.Classes.Classes {
		classes[c.ID] = true
		for _, sk := range c.Skills {
			cooldown, ok := abilities[sk.ID]
			if !ok {
				t.Errorf("class %q skill %q has no ability", c.ID, sk.ID)
				continue
			}
			if cooldown <= 0 {
				t.Errorf("class %q skill %q has cooldown %v, want > 0", c.ID, sk.ID, cooldown)
			}
			if sk.ManaCost < 0 || sk.EnergyCost < 0 || sk.EnergyGain < 0 || sk.Range < 0 || sk.AoERadius < 0 {
				t.Errorf("class %q skill %q has a negative cost or range: %+v", c.ID, sk.ID, sk)
			}
		}
	}
	talentIDs := map[string]bool{}
	for _, td := range b.Talents.Talents {
		if !classes[td.Class] {
			t.Errorf("talent %q belongs to unknown class %q", td.ID, td.Class)
		}
		if talentIDs[td.ID] {
			t.Errorf("duplicate talent %q", td.ID)
		}
		talentIDs[td.ID] = true
		if td.MaxRank < 1 || td.Branch < 0 || td.Branch > 1 {
			t.Errorf("talent %q has maxRank %d branch %d", td.ID, td.MaxRank, td.Branch)
		}
		for _, v := range []float64{td.HealthBonus, td.ManaBonus, td.DamagePct, td.HealPct, td.CritChance, td.CooldownPct, td.ReactionPct} {
			if v < 0 {
				t.Errorf("talent %q has a negative bonus: %+v", td.ID, td)
				break
			}
		}
	}
	for _, c := range b.Classes.Classes {
		if len(b.TalentsForClass(c.ID)) == 0 {
			t.Errorf("class %q has no talents", c.ID)
		}
	}
}

func TestProfessionRecipesAndGatherNodesReferenceRealItems(t *testing.T) {
	b := loadBundle(t)
	ids := map[string]bool{}
	for _, r := range data.ProfessionRecipes {
		if r.ID == "" {
			t.Error("profession recipe without an ID")
			continue
		}
		if ids[r.ID] {
			t.Errorf("duplicate profession recipe %q", r.ID)
		}
		ids[r.ID] = true
		if r.Profession >= data.ProfessionCount {
			t.Errorf("recipe %q belongs to unknown profession %d", r.ID, r.Profession)
		}
		if !b.Items.Has(r.OutputItem) || r.OutputCount < 1 {
			t.Errorf("recipe %q outputs %d x %q", r.ID, r.OutputCount, r.OutputItem)
		}
		if r.GoldCost < 0 || r.SkillXP < 0 || len(r.Inputs) == 0 {
			t.Errorf("recipe %q has gold %d, skill XP %d, %d inputs", r.ID, r.GoldCost, r.SkillXP, len(r.Inputs))
		}
		for _, in := range r.Inputs {
			if !b.Items.Has(in.ItemID) || in.Count < 1 {
				t.Errorf("recipe %q needs %d x %q", r.ID, in.Count, in.ItemID)
			}
		}
	}
	for _, n := range world.GatherNodes {
		if !b.Items.Has(n.ItemID) || (n.BonusItem != "" && !b.Items.Has(n.BonusItem)) {
			t.Errorf("gather node %q yields unknown items %q / %q", n.ID, n.ItemID, n.BonusItem)
		}
		if n.MinQty < 1 || n.MaxQty < n.MinQty {
			t.Errorf("gather node %q yields %d..%d", n.ID, n.MinQty, n.MaxQty)
		}
	}
}

var yarnCommand = regexp.MustCompile(`<<\s*([a-z_]+)([^>]*)>>`)

func TestYarnDialogueReferencesRealNodesCommandsAndDungeons(t *testing.T) {
	b := loadBundle(t)
	raw, err := os.ReadFile("npc.yarn")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range world.TownNPCs {
		if !b.NPCDialogue.HasNode(n.YarnNode) {
			t.Errorf("Town NPC %q opens missing Yarn node %q", n.Name, n.YarnNode)
		}
	}
	wings := 0
	for _, enc := range b.Encounters.Encounters {
		if !enc.IsRaid {
			wings++
		}
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if title, ok := strings.CutPrefix(line, "title:"); ok {
			// An NPC's entry node is its Yarn node; its sub-nodes (menu, story) are named <entry>_<part>.
			entry, _, _ := strings.Cut(strings.TrimSpace(title), "_")
			if _, isNPC := world.FindNPCByYarnNode(entry); !isNPC {
				t.Errorf("Yarn node %q belongs to no Town NPC", strings.TrimSpace(title))
			}
		}
		for _, m := range yarnCommand.FindAllStringSubmatch(line, -1) {
			args := strings.Fields(m[2])
			want, ok := yarnCommands[m[1]]
			if !ok {
				t.Errorf("npc.yarn uses command <<%s>>, which the client does not handle", m[1])
				continue
			}
			if len(args) != want {
				t.Errorf("npc.yarn <<%s>> has %d arguments, want %d", m[1], len(args), want)
				continue
			}
			if m[1] == "enter_dungeon" {
				wing, errW := strconv.Atoi(args[0])
				diff, errD := strconv.Atoi(args[1])
				if errW != nil || errD != nil || wing < 0 || wing >= wings || diff < 0 || diff >= data.DifficultyCount {
					t.Errorf("npc.yarn <<enter_dungeon %s %s>> targets no dungeon wing/difficulty (%d wings, %d difficulties)", args[0], args[1], wings, data.DifficultyCount)
				}
			}
		}
	}
}
