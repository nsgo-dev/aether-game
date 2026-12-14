package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
)

// TestGachaTextsComeFromDataRules renders the Starlight Wish rates and pity from the same data.GachaRules the server rolls with: changing the rules changes every number shown.
func TestGachaTextsComeFromDataRules(t *testing.T) {
	r := data.Gacha()
	eff5, eff4 := r.EffectiveRates()
	text := gachaRateText(r)
	for _, want := range []string{"5★ 基础概率 0.6%", "4★ 5.1%", fmt.Sprintf("第 %d 次起", r.SoftPity5Start), fmt.Sprintf("第 %d 次必出 5★", r.HardPity5), fmt.Sprintf("5★ %.2f%%", eff5*100), fmt.Sprintf("4★ %.2f%%", eff4*100)} {
		if !strings.Contains(text, want) {
			t.Fatalf("rate text %q is missing %q", text, want)
		}
	}

	custom := r
	custom.Base5, custom.Base4, custom.SoftPity5Start, custom.HardPity5, custom.HardPity4 = 0.01, 0.1, 50, 60, 8
	if err := custom.Validate(); err != nil {
		t.Fatalf("custom rules: %v", err)
	}
	text = gachaRateText(custom)
	if !strings.Contains(text, "5★ 基础概率 1%") || !strings.Contains(text, "4★ 10%") || !strings.Contains(text, "第 60 次必出 5★") {
		t.Fatalf("rate text must follow the rules: %q", text)
	}
	if got := gachaPityRuleText(custom); got != "每 8 次必出 4 星及以上 · 第 50 次起 5 星概率逐次提升" {
		t.Fatalf("pity rule text %q", got)
	}
	if got := gachaPityRemainingText(custom, 55); got != "距离 5 星保底还有 5 次" {
		t.Fatalf("pity remaining %q", got)
	}
	if got := gachaPityRemainingText(custom, 99); got != "距离 5 星保底还有 0 次" {
		t.Fatalf("pity remaining must not go negative: %q", got)
	}
}
