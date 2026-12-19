package progression_test

import (
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/random"
)

// enemyLootTables lists every loot table an enemy or boss rolls: encounter bosses, their vanguard and crystal adds, wing mini-bosses and trash packs, and overworld monsters.
func enemyLootTables(b *data.Bundle) []string {
	var out []string
	for _, enc := range b.Encounters.Encounters {
		out = append(out, enc.LootTable, enc.TrashLootTable)
		if enc.Wing != nil {
			for _, p := range enc.Wing.Packs {
				out = append(out, p.LootTable)
			}
			for _, mb := range enc.Wing.MiniBosses {
				out = append(out, mb.LootTable)
			}
		}
	}
	for _, tbl := range data.WildMobLootTables {
		out = append(out, tbl)
	}
	return out
}

func TestEveryEnemyLootTableResolvesToItems(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	for _, name := range enemyLootTables(b) {
		items := b.LootPreviewItems(name)
		if len(items) == 0 {
			t.Errorf("loot table %q yields no items", name)
		}
		for _, id := range items {
			if !b.Items.Has(id) {
				t.Errorf("loot table %q yields unknown item %q", name, id)
			}
		}
	}
	for _, name := range b.Encounters.BossLootTables() {
		for _, role := range data.ItemRoles {
			if got := b.PersonalLootTable(name, role); got != data.PersonalLootTableName(name, role) {
				t.Errorf("boss table %q has no personal %s copy (got %q)", name, role, got)
			}
		}
	}
}

// TestBossPersonalLootFiltersByRole rolls each boss table's personal copy for every class and asserts no drop is gear built for another role, while each role still sees its own role-specific gear.
func TestBossPersonalLootFiltersByRole(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	for ci := range b.Classes.Classes {
		p, err := progression.NewProfile(b, "PersonalLoot", uint8(ci))
		if err != nil {
			t.Fatalf("NewProfile: %v", err)
		}
		role := b.RoleForClass(uint8(ci))
		seen := map[string]bool{}
		for _, table := range b.Encounters.BossLootTables() {
			personal := p.PersonalLootTable(table)
			if personal != data.PersonalLootTableName(table, role) {
				t.Fatalf("class %d rolls %q for %q, want its %s copy", ci, personal, table, role)
			}
			for range 400 {
				drops, err := p.Loot.Roll(personal)
				if err != nil {
					t.Fatalf("Roll %s: %v", personal, err)
				}
				for _, d := range drops {
					seen[d.Item] = true
					if m, ok := b.ItemMeta(d.Item); ok && !m.UsableBy(role) {
						t.Fatalf("%s (%s) dropped %s, built for %v", personal, role, d.Item, m.Roles)
					}
				}
			}
		}
		// Role-specific gear does reach its role: shields for tanks, focus offhands for healers and damage dealers.
		want := map[string]string{data.RoleTank: "windwood-buckler", data.RoleHealer: "tideglass-orb", data.RoleDPS: "tideglass-orb"}[role]
		if !seen[want] {
			t.Errorf("%s never saw %s from boss loot", role, want)
		}
	}
}

// TestEpicPityPersistsAcrossRelog kills the Aether Spire boss 400 times, saving and restoring the character into a fresh profile after every kill, and asserts an epic-or-better item drops at least every data.EpicPityKills kills: the pity counter survives each relog.
func TestEpicPityPersistsAcrossRelog(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	store := progression.NewMemoryStore()
	p, err := progression.NewProfile(b, "PityRelog", 1)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	table := p.PersonalLootTable("boss-sentinel")
	sinceEpic, maxGap, epics := 0, 0, 0
	for kill := range 400 {
		res, err := p.OnBossDefeated("aether-sentinel", "boss-sentinel")
		if err != nil {
			t.Fatalf("kill %d: %v", kill, err)
		}
		sinceEpic++
		for _, d := range res.Drops {
			if def, ok := b.Items.Item(d.Item); ok && def.Equip != "" && data.ItemRarity(def) >= data.RarityEpic {
				sinceEpic = 0
				epics++
				break
			}
		}
		maxGap = max(maxGap, sinceEpic)
		misses, ok := p.Loot.Misses(table, "epic-guarantee")
		if !ok {
			t.Fatalf("%s has no epic-guarantee rule", table)
		}
		if err := store.Save(p.Snapshot()); err != nil {
			t.Fatalf("Save: %v", err)
		}
		snap, ok, err := store.Load("PityRelog")
		if err != nil || !ok {
			t.Fatalf("Load: ok=%v err=%v", ok, err)
		}
		next, err := progression.NewProfile(b, "PityRelog", 1)
		if err != nil {
			t.Fatalf("NewProfile: %v", err)
		}
		if err := next.Restore(snap); err != nil {
			t.Fatalf("Restore: %v", err)
		}
		if got, _ := next.Loot.Misses(table, "epic-guarantee"); got != misses {
			t.Fatalf("kill %d: pity counter %d after relog, want %d", kill, got, misses)
		}
		p = next
	}
	if maxGap >= data.EpicPityKills {
		t.Fatalf("went %d kills without an epic, pity guarantees one within %d", maxGap, data.EpicPityKills)
	}
	if epics < 400/data.EpicPityKills {
		t.Fatalf("%d epics in 400 kills, want >= %d", epics, 400/data.EpicPityKills)
	}
}

// pityEpicRate is the long-run share of picks that hit a pity target picked with base chance p and forced on pick guaranteeAt: one over the expected picks between hits.
func pityEpicRate(p float64, guaranteeAt int) float64 {
	var expected float64
	for k := range guaranteeAt {
		expected += math.Pow(1-p, float64(k))
	}
	return 1 / expected
}

// TestLootRatesMonteCarlo rolls each dungeon boss, mini-boss and trash table 10,000 times on a seeded stream and asserts every outcome's observed rate is within 2 percentage points of the rate its config implies: entry weights for trash, and for boss tables the weights with the epic hard pity applied.
func TestLootRatesMonteCarlo(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	const rolls = 10000
	const tol = 0.02
	byName := map[string]loot.Table{}
	for _, tbl := range b.LootDoc.Tables {
		byName[tbl.Name] = tbl
	}
	var bossTables, trashTables []string
	for _, enc := range b.Encounters.Encounters {
		if enc.Wing == nil {
			continue
		}
		bossTables = append(bossTables, enc.LootTable)
		for _, mb := range enc.Wing.MiniBosses {
			bossTables = append(bossTables, mb.LootTable)
		}
		for _, p := range enc.Wing.Packs {
			if !slices.Contains(trashTables, p.LootTable) {
				trashTables = append(trashTables, p.LootTable)
			}
		}
	}
	seed := uint64(0x5eed)
	for _, base := range bossTables {
		for _, role := range data.ItemRoles {
			name := data.PersonalLootTableName(base, role)
			tbl := byName[name]
			if tbl.Rolls == nil || tbl.Rolls.Min != 1 || tbl.Rolls.Max != 1 {
				t.Fatalf("%s: dungeon boss tables make exactly one pick per kill", name)
			}
			var rule *loot.Pity
			for i := range tbl.Pity {
				if tbl.Pity[i].Name == "epic-guarantee" {
					rule = &tbl.Pity[i]
				}
			}
			if rule == nil || rule.GuaranteeAt > data.EpicPityKills || rule.SoftFrom != 0 {
				t.Fatalf("%s: missing hard epic pity within %d", name, data.EpicPityKills)
			}
			epicItems := map[string]bool{}
			for _, id := range b.LootPreviewItems(rule.Table) {
				epicItems[id] = true
			}
			var total, epicW float64
			for _, e := range tbl.Entries {
				total += e.Weight
				if e.Table == rule.Table {
					epicW = e.Weight
				}
			}
			epicRate := pityEpicRate(epicW/total, rule.GuaranteeAt)
			want := map[string]float64{"epic": epicRate}
			for _, e := range tbl.Entries {
				if e.Item != "" {
					want[e.Item] += (1 - epicRate) * e.Weight / (total - epicW)
				}
			}
			seed++
			r := loot.NewRoller(b.Loot, random.NewStreams(seed).Stream("mc"))
			got := map[string]int{}
			for range rolls {
				drops, err := r.Roll(name)
				if err != nil {
					t.Fatalf("Roll %s: %v", name, err)
				}
				picks := drops[len(tbl.Guaranteed):]
				if len(picks) != 1 {
					t.Fatalf("%s: %d picks in one roll, want 1", name, len(picks))
				}
				if epicItems[picks[0].Item] {
					got["epic"]++
				} else {
					got[picks[0].Item]++
				}
			}
			for k, w := range want {
				if obs := float64(got[k]) / rolls; math.Abs(obs-w) > tol {
					t.Errorf("%s %s: observed %.4f, config %.4f", name, k, obs, w)
				}
			}
			for k := range got {
				if _, ok := want[k]; !ok {
					t.Errorf("%s yielded %s outside its config", name, k)
				}
			}
		}
	}
	for _, name := range trashTables {
		tbl := byName[name]
		chances := b.Loot.Chances(name)
		want := map[string]float64{}
		for i, e := range tbl.Entries {
			key := e.Item
			if e.Nothing {
				key = "nothing"
			}
			want[key] += chances[i]
		}
		seed++
		r := loot.NewRoller(b.Loot, random.NewStreams(seed).Stream("mc"))
		got := map[string]int{}
		for range rolls {
			drops, err := r.Roll(name)
			if err != nil {
				t.Fatalf("Roll %s: %v", name, err)
			}
			switch len(drops) {
			case 0:
				got["nothing"]++
			case 1:
				got[drops[0].Item]++
			default:
				t.Fatalf("%s: %d drops in one roll, want at most 1", name, len(drops))
			}
		}
		for k, w := range want {
			if obs := float64(got[k]) / rolls; math.Abs(obs-w) > tol {
				t.Errorf("%s %s: observed %.4f, config %.4f", name, k, obs, w)
			}
		}
	}
}
