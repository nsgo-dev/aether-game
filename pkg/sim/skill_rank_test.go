package sim

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func upgradeSkill(w *World, p *playerState, slot uint8) string {
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdUpgradeSkill, Arg: slot})
	return rendered(w.dirtyProfiles[p.peerID])
}

func fundSkills(p *playerState, gold, shards int) {
	p.profile.Gold = gold
	if have := p.profile.Bag.Count("aether-shard"); have > 0 {
		_ = p.profile.Bag.Remove("aether-shard", have)
	}
	if shards > 0 {
		p.profile.AddBagItemOrMail("aether-shard", shards, "test", "test")
	}
}

func TestSkillUpgradeCommandPaysTheCostTableAndStopsAtRankFive(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2)
	p := ps[0]
	fundSkills(p, 5000, 60)
	skill := p.classDef.Skills[0]
	wantCosts := [][2]int{{50, 1}, {95, 2}, {140, 3}, {185, 4}}
	for i, cost := range wantCosts {
		gold, shards := p.profile.SkillUpgradeCost(0)
		if gold != cost[0] || shards != cost[1] {
			t.Fatalf("rank %d upgrade cost %d gold/%d shards, want %v", i+1, gold, shards, cost)
		}
		g0, s0 := p.profile.Gold, p.profile.Bag.Count("aether-shard")
		notice := upgradeSkill(w, p, 0)
		if got := p.profile.SkillRank(skill.ID); got != i+2 {
			t.Fatalf("rank after upgrade %d = %d (notice %q)", i+1, got, notice)
		}
		if p.profile.Gold != g0-cost[0] || p.profile.Bag.Count("aether-shard") != s0-cost[1] {
			t.Fatalf("upgrade %d charged %d gold/%d shards, want %v", i+1, g0-p.profile.Gold, s0-p.profile.Bag.Count("aether-shard"), cost)
		}
	}
	g0, s0 := p.profile.Gold, p.profile.Bag.Count("aether-shard")
	notice := upgradeSkill(w, p, 0)
	if p.profile.SkillRank(skill.ID) != progression.MaxSkillRank || p.profile.Gold != g0 || p.profile.Bag.Count("aether-shard") != s0 {
		t.Fatal("a rank 5 skill must not upgrade or charge anything")
	}
	if !strings.Contains(notice, "已达最高等级") {
		t.Fatalf("max-rank notice %q", notice)
	}
	if ranks := p.profile.SkillRanksForActiveClass(); ranks[0] != progression.MaxSkillRank || ranks[1] != 1 {
		t.Fatalf("active class ranks %v", ranks)
	}
}

func TestSkillUpgradeRejectsMissingCurrencyAndBadSlotsWithoutPartialCharge(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
	p := ps[0]
	id := p.classDef.Skills[2].ID
	cases := []struct {
		name          string
		slot          uint8
		gold, shards  int
		noticeContain string
	}{
		{"one gold short", 2, 49, 5, "需要 50 金币"},
		{"no shards", 2, 500, 0, "1 以太碎片"},
		{"slot past the bar", 6, 500, 5, "不存在"},
		{"garbage slot", 255, 500, 5, "不存在"},
	}
	for _, c := range cases {
		fundSkills(p, c.gold, c.shards)
		notice := upgradeSkill(w, p, c.slot)
		if p.profile.Gold != c.gold || p.profile.Bag.Count("aether-shard") != c.shards {
			t.Fatalf("%s: charged to %d gold/%d shards", c.name, p.profile.Gold, p.profile.Bag.Count("aether-shard"))
		}
		if p.profile.SkillRank(id) != 1 {
			t.Fatalf("%s: rank changed to %d", c.name, p.profile.SkillRank(id))
		}
		if !strings.Contains(notice, c.noticeContain) {
			t.Fatalf("%s: notice %q, want it to mention %q", c.name, notice, c.noticeContain)
		}
	}
}

func TestSkillRankScalesRealDamageAndHealing(t *testing.T) {
	// Two worlds from the same seed roll identical variance and crits, so the only difference is the rank.
	hit := func(rank int) (dmg, heal float64) {
		w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2, 1)
		mage, priest := ps[0], ps[1]
		bolt, mend := mage.classDef.Skills[0], priest.classDef.Skills[1]
		mage.profile.SkillRanks[bolt.ID] = rank
		priest.profile.SkillRanks[mend.ID] = rank
		before := w.boss.sheet.Value("health")
		w.applyScaledDamage(mage, w.boss.sheet, bolt.Power, mage.skillRankMultiplier(bolt.ID), 1, true, false, 0)
		dmg = before - w.boss.sheet.Value("health")
		_ = mage.sheet.SetBase("health", 1)
		actual, over, _ := w.applyDirectHeal(priest, mage, mend.Heal, priest.skillRankMultiplier(mend.ID), mend.Label, 0)
		return dmg, float64(actual + over)
	}
	d1, h1 := hit(1)
	if d1 <= 0 || h1 <= 0 {
		t.Fatalf("rank 1 bolt %.0f heal %.0f", d1, h1)
	}
	for rank := 2; rank <= progression.MaxSkillRank; rank++ {
		d, h := hit(rank)
		want := 1 + 0.12*float64(rank-1)
		if math.Abs(d/d1-want) > 0.02 || math.Abs(h/h1-want) > 0.02 {
			t.Fatalf("rank %d: damage x%.3f heal x%.3f, want x%.2f", rank, d/d1, h/h1, want)
		}
	}
}

func TestSkillRanksPersistAcrossLogout(t *testing.T) {
	store := progression.NewMemoryStore()
	w := newSharedWorld(t, 933, store, NewLiveOpsHub())
	if err := w.AddPlayer(1, "秘法学徒", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[1]
	fundSkills(p, 1000, 20)
	upgradeSkill(w, p, 3)
	upgradeSkill(w, p, 3)
	id := p.classDef.Skills[3].ID
	if p.profile.SkillRank(id) != 3 {
		t.Fatalf("rank %d after two upgrades", p.profile.SkillRank(id))
	}
	w.RemovePlayer(1)

	w2 := newSharedWorld(t, 934, store, NewLiveOpsHub())
	if err := w2.AddPlayer(7, "秘法学徒", 2); err != nil {
		t.Fatalf("AddPlayer again: %v", err)
	}
	back := w2.players[7]
	if got := back.profile.SkillRank(id); got != 3 {
		t.Fatalf("rank after relog %d, want 3", got)
	}
	if back.skillRankMultiplier(id) != 1+0.12*2 {
		t.Fatalf("relogged rank multiplier %.2f", back.skillRankMultiplier(id))
	}
}
