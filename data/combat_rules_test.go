package data

import (
	"strings"
	"testing"
)

func TestCombatRulesLoadAndCrossReference(t *testing.T) {
	c, err := LoadCombatRules()
	if err != nil {
		t.Fatalf("LoadCombatRules: %v", err)
	}
	b, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, id := range RequiredStats {
		s, ok := c.Stat(id)
		if !ok || s.Formula == "" {
			t.Errorf("stat %s missing or undocumented", id)
		}
	}
	var primary, secondary int
	for _, s := range c.Stats {
		if s.Kind == "primary" {
			primary++
		} else {
			secondary++
		}
	}
	if primary < 3 || secondary < 3 {
		t.Errorf("primary %d / secondary %d stats, want at least 3 of each", primary, secondary)
	}
	if crit := c.MustStat("crit_chance"); crit.Cap == nil || *crit.Cap != 0.75 {
		t.Errorf("crit chance cap = %v, want the documented 0.75", crit.Cap)
	}
	classIDs := map[string]bool{}
	for _, cls := range b.Classes.Classes {
		classIDs[cls.ID] = true
	}
	for id := range c.ClassProfiles {
		if !classIDs[id] {
			t.Errorf("classProfiles names unknown class %q", id)
		}
	}
	for _, id := range c.Death.Resurrect.Classes {
		if !classIDs[id] {
			t.Errorf("resurrect class %q unknown", id)
		}
	}
	// Every timed effect declares its stack limit and reapply rule, so reapplying never piles up unlimited independent copies.
	for name, e := range b.Effects {
		if e.Steps > 0 && (e.Stacking == nil || e.Stacking.Limit < 1) {
			t.Errorf("timed effect %s has no stacking rule", name)
		}
	}
	// Bosses are CC-immune with documented exceptions only.
	if !c.CrowdControl.BossImmune || c.BossCCAllowed("stun") || c.BossCCAllowed("root") || c.BossCCAllowed("silence") || !c.BossCCAllowed("slow") || !c.BossCCAllowed("interrupt") {
		t.Error("boss crowd control immunity does not match the documented exception list (slow, interrupt)")
	}
	if f := c.CrowdControl.DiminishingReturns; len(f.Factors) != 3 || f.Factors[1] != 0.5 || f.Factors[2] != 0.25 || f.ImmunitySec != 15 {
		t.Errorf("diminishing returns = %+v, want 100/50/25%% then 15 s immunity", f)
	}
}

func TestCombatRulesEveryElementPairHasOneReaction(t *testing.T) {
	c := CombatRulesData()
	want := map[[2]string]string{
		{"ember", "frost"}: "steamburst",
		{"ember", "storm"}: "flashfire",
		{"frost", "storm"}: "brittlecharge",
		{"gale", "ember"}:  "galespread",
		{"gale", "frost"}:  "galespread",
		{"gale", "storm"}:  "galespread",
	}
	for pair, id := range want {
		for _, order := range [][2]string{pair, {pair[1], pair[0]}} {
			var got []string
			for _, r := range c.Reactions {
				if r.Matches(order[0], order[1]) {
					got = append(got, r.ID)
				}
			}
			if len(got) != 1 || got[0] != id {
				t.Errorf("%s on %s aura -> %v, want [%s]", order[1], order[0], got, id)
			}
		}
	}
	for _, el := range []string{"ember", "frost", "storm", "gale"} {
		for _, r := range c.Reactions {
			if r.Matches(el, el) {
				t.Errorf("%s + %s triggers %s; same-element hits must only refresh the aura", el, el, r.ID)
			}
		}
	}
}

func TestCombatRulesValidationRefusesBadTables(t *testing.T) {
	good := string(combatRulesRaw)
	for name, mutate := range map[string]func(string) string{
		"uncapped crit": func(s string) string {
			return strings.Replace(s, "    softCapRate: 0.5\n    cap: 0.75\n", "    softCapRate: 0.5\n", 1)
		},
		"unknown field":     func(s string) string { return strings.Replace(s, "version: 1\n", "version: 1\nbogus: 1\n", 1) },
		"short immunity":    func(s string) string { return strings.Replace(s, "immunitySec: 3.5", "immunitySec: 1", 1) },
		"unknown cc effect": func(s string) string { return strings.Replace(s, "effects: [cc-root]", "effects: [cc-missing]", 1) },
		"duplicate reaction": func(s string) string {
			return strings.Replace(s, "elements: [ember, storm]", "elements: [ember, frost]", 1)
		},
	} {
		bad := mutate(good)
		if bad == good {
			t.Fatalf("%s: mutation did not apply", name)
		}
		if _, err := parseCombatRules([]byte(bad)); err == nil {
			t.Errorf("%s: parseCombatRules accepted an invalid table", name)
		}
	}
}
