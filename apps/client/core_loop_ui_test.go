package main

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func coreLoopTestProfile(level uint16, v protocol.CoreLoopView) *protocol.ProfileUpdate {
	return &protocol.ProfileUpdate{Level: level, TalentPoints: v.TalentPointsEarned - v.TalentPointsSpent, Ext: protocol.ExtSet(nil, protocol.ExtTagCoreLoop, protocol.AppendCoreLoop(nil, v))}
}

func tooltipTexts(lines []tooltipCoreLine) string {
	var out []string
	for _, l := range lines {
		out = append(out, l.text)
	}
	return strings.Join(out, " | ")
}

// Equipped gear tooltips show the slot's durability with the low and broken warnings, and gear shows its level and role requirements.
func TestCoreLoopTooltipDurabilityAndRequirements(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	var v protocol.CoreLoopView
	v.Durability.Max[0], v.Durability.Cur[0] = 100, 100
	prof := coreLoopTestProfile(1, v)

	lines := coreLoopTooltipLines(bundle, prof, 0, "starter-blade", 0)
	if len(lines) == 0 || lines[0].text != tr("coreloop.durability", 100, 100) || lines[0].color != coreLineOK {
		t.Fatalf("healthy weapon lines = %q", tooltipTexts(lines))
	}
	v.Durability.Cur[0] = 20
	lines = coreLoopTooltipLines(bundle, coreLoopTestProfile(1, v), 0, "starter-blade", 0)
	if len(lines) < 2 || lines[0].color != coreLineWarn || lines[1].text != tr("coreloop.durabilityLow") {
		t.Fatalf("low durability lines = %q", tooltipTexts(lines))
	}
	v.Durability.Cur[0] = 0
	lines = coreLoopTooltipLines(bundle, coreLoopTestProfile(1, v), 0, "starter-blade", 0)
	if len(lines) < 2 || lines[1].text != tr("coreloop.broken") || lines[1].color != coreLineBad {
		t.Fatalf("broken lines = %q", tooltipTexts(lines))
	}
	// Bag items show no durability: it belongs to the equipment slot.
	if got := tooltipTexts(coreLoopTooltipLines(bundle, prof, 0, "starter-blade", -1)); strings.Contains(got, tr("coreloop.durability", 100, 100)) {
		t.Fatalf("an unequipped item must not show slot durability: %q", got)
	}

	m, _ := bundle.ItemMeta("knight-cuirass")
	lines = coreLoopTooltipLines(bundle, prof, 1, "knight-cuirass", -1)
	got := tooltipTexts(lines)
	if !strings.Contains(got, tr("coreloop.reqLevel", m.EquipLevel())) || !strings.Contains(got, tr("coreloop.wrongRole")) {
		t.Fatalf("a healer looking at level-gated tank plate must see both requirements: %q", got)
	}
	for _, l := range lines {
		if l.color != coreLineBad {
			t.Fatalf("unmet requirements must be red: %q", got)
		}
	}
	if got := tooltipTexts(coreLoopTooltipLines(bundle, coreLoopTestProfile(uint16(m.EquipLevel()), v), 0, "knight-cuirass", -1)); strings.Contains(got, tr("coreloop.wrongRole")) {
		t.Fatalf("a tank may wear tank plate: %q", got)
	}
}

// Consumable tooltips show their shared cooldown category, the revive and combat restrictions, and the running cooldown.
func TestCoreLoopTooltipConsumables(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	v := protocol.CoreLoopView{Cooldowns: []protocol.ItemCooldownView{{Category: "revive", RemainingDsc: 125}}}
	prof := coreLoopTestProfile(10, v)
	got := tooltipTexts(coreLoopTooltipLines(bundle, prof, 0, "ember-of-rekindling", -1))
	for _, want := range []string{tr("coreloop.reviveOnly"), tr("coreloop.cooldownLeft", 12.5), tr("coreloop.category.revive")} {
		if !strings.Contains(got, want) {
			t.Fatalf("revive item lines %q missing %q", got, want)
		}
	}
	if got := tooltipTexts(coreLoopTooltipLines(bundle, prof, 0, "cooked-skewers", -1)); !strings.Contains(got, tr("coreloop.inCombatBlocked")) {
		t.Fatalf("food lines %q must mention the combat restriction", got)
	}
	if lines := coreLoopTooltipLines(bundle, prof, 0, "aether-shard", -1); len(lines) != 0 {
		t.Fatalf("materials have no core-loop lines: %q", tooltipTexts(lines))
	}
}

// The talent panels show earned and spent points and the respec price from the server.
func TestTalentSummaryAndRespecLabel(t *testing.T) {
	v := protocol.CoreLoopView{TalentPointsEarned: 14, TalentPointsSpent: 9, RespecCost: 110}
	prof := coreLoopTestProfile(30, v)
	rules := data.CoreLoop().Talents
	if got, want := talentPointsSummary(prof), tr("coreloop.talentPoints", 5, 14, 9, rules.FirstPointLevel, rules.LevelsPerPoint); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	if got := talentRespecLabel(prof); got != tr("coreloop.respec", 110) || !strings.Contains(got, "110") {
		t.Fatalf("respec label = %q", got)
	}
	if got := talentRespecLabel(coreLoopTestProfile(30, protocol.CoreLoopView{})); got != tr("coreloop.respecNone") {
		t.Fatalf("respec label without spent points = %q", got)
	}
	if lookup, ok := lookupLocale("item", "ember-of-rekindling"); !ok || lookup == "" {
		t.Fatal("the revive item needs a localized name")
	}
}
