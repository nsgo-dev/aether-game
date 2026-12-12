package data

import (
	"fmt"
	"regexp"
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

// TestSkillTooltipsQuoteReactionDamage keeps skill descriptions honest about elemental reactions: a "<reaction>（额外 +N% 伤害）" mention must quote the reaction's damageMult from combat_rules.yaml, and no description may promise an "N×" reaction multiplier.
func TestSkillTooltipsQuoteReactionDamage(t *testing.T) {
	b, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{"steamburst": "蒸爆", "flashfire": "闪燃", "brittlecharge": "脆雷", "galespread": "风散"}
	quoted := 0
	for _, r := range CombatRulesData().Reactions {
		name, ok := names[r.ID]
		if !ok {
			t.Fatalf("reaction %s has no tooltip name in this test", r.ID)
		}
		multRe := regexp.MustCompile(`\d+(\.\d+)?\s*[×x]\s*` + name)
		bonusRe := regexp.MustCompile(name + `（额外 \+(\d+)% 伤害）`)
		for _, c := range b.Classes.Classes {
			for _, sk := range c.Skills {
				if multRe.MatchString(sk.Description) {
					t.Errorf("%s/%s promises a multiplier for %s: %q", c.ID, sk.ID, name, sk.Description)
				}
				for _, m := range bonusRe.FindAllStringSubmatch(sk.Description, -1) {
					quoted++
					if want := fmt.Sprintf("%.0f", r.DamageMult*100); m[1] != want {
						t.Errorf("%s/%s quotes %s at +%s%%, combat_rules.yaml says +%s%%", c.ID, sk.ID, name, m[1], want)
					}
				}
			}
		}
	}
	if quoted == 0 {
		t.Fatal("no skill quotes a reaction bonus; the Counterspell tooltip should")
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
