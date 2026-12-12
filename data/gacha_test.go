package data

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// TestGachaRulesEmbeddedAndWithinWire parses the embedded gacha.yaml and keeps its pity thresholds within what the WishView wire format can carry.
func TestGachaRulesEmbeddedAndWithinWire(t *testing.T) {
	r, err := ParseGachaRules(gachaYAML)
	if err != nil {
		t.Fatalf("gacha.yaml: %v", err)
	}
	if r != Gacha() {
		t.Fatalf("Gacha() must return the embedded rules")
	}
	if r.HardPity5 > protocol.MaxWishPity5 || r.HardPity4 > protocol.MaxWishPity4 {
		t.Fatalf("hard pity %d/%d exceeds the WishView bounds %d/%d", r.HardPity5, r.HardPity4, protocol.MaxWishPity5, protocol.MaxWishPity4)
	}
}

// TestGachaRulesRejectBrokenTables refuses rules that cannot be rolled honestly.
func TestGachaRulesRejectBrokenTables(t *testing.T) {
	good := Gacha()
	for name, mutate := range map[string]func(*GachaRules){
		"zero cost":         func(r *GachaRules) { r.CostPerPull = 0 },
		"rate above one":    func(r *GachaRules) { r.Base5 = 1.2 },
		"zero 4-star rate":  func(r *GachaRules) { r.Base4 = 0 },
		"rates sum to one":  func(r *GachaRules) { r.Base5, r.Base4 = 0.5, 0.5 },
		"soft after hard":   func(r *GachaRules) { r.SoftPity5Start = r.HardPity5 + 1 },
		"no hard pity":      func(r *GachaRules) { r.HardPity5 = 0 },
		"4-star after 5":    func(r *GachaRules) { r.HardPity4 = r.HardPity5 + 1 },
		"negative step":     func(r *GachaRules) { r.SoftPity5Step = -0.1 },
		"nan step":          func(r *GachaRules) { r.SoftPity5Step = math.NaN() },
		"unknown yaml type": nil,
	} {
		if mutate == nil {
			if _, err := ParseGachaRules([]byte("base5: [1]")); err == nil {
				t.Errorf("%s: malformed yaml must be refused", name)
			}
			continue
		}
		r := good
		mutate(&r)
		if err := r.Validate(); err == nil {
			t.Errorf("%s: %+v must be refused", name, r)
		}
	}
}

// TestGachaChanceAndRollFollowPity checks the soft and hard pity thresholds of Chance5 and Roll.
func TestGachaChanceAndRollFollowPity(t *testing.T) {
	r := Gacha()
	if got := r.Chance5(1); got != r.Base5 {
		t.Fatalf("first pull 5-star chance %v, want base %v", got, r.Base5)
	}
	if got := r.Chance5(r.SoftPity5Start - 1); got != r.Base5 {
		t.Fatalf("chance before soft pity %v, want base %v", got, r.Base5)
	}
	if got, want := r.Chance5(r.SoftPity5Start), r.Base5+r.SoftPity5Step; math.Abs(got-want) > 1e-12 {
		t.Fatalf("first soft-pity pull chance %v, want %v", got, want)
	}
	if r.Chance5(r.HardPity5) != 1 || r.Roll(0.999999, r.HardPity5, 1) != 5 {
		t.Fatalf("the hard-pity pull must be a 5-star")
	}
	if r.Roll(0.999999, 1, r.HardPity4) != 4 {
		t.Fatalf("the 4-star hard-pity pull must be at least a 4-star")
	}
	if r.Roll(0.999999, 1, 1) != 3 || r.Roll(0, 1, 1) != 5 || r.Roll(r.Base5, 1, 1) != 4 {
		t.Fatalf("Roll must split [0,1) into 5-star, 4-star and 3-star bands")
	}
}

// TestGachaMonteCarloMatchesEffectiveRates rolls 200k seeded pulls through the same Roll and pity bookkeeping PullWish uses and requires the observed 5-star and 4-star shares to sit within 2 percentage points of the rates EffectiveRates computes from gacha.yaml.
func TestGachaMonteCarloMatchesEffectiveRates(t *testing.T) {
	r := Gacha()
	want5, want4 := r.EffectiveRates()
	if want5 <= r.Base5 || want5 > 1/float64(r.HardPity5)*2 || want4 <= r.Base4 {
		t.Fatalf("implausible effective rates 5★ %.4f 4★ %.4f", want5, want4)
	}
	const pulls = 200_000
	rng := rand.New(rand.NewPCG(20261212, 7))
	var n5, n4, pity5, pity4 int
	for range pulls {
		pity5++
		pity4++
		switch r.Roll(rng.Float64(), pity5, pity4) {
		case 5:
			n5++
			pity5, pity4 = 0, 0
		case 4:
			n4++
			pity4 = 0
		}
		if pity5 >= r.HardPity5 || pity4 >= r.HardPity4 {
			t.Fatalf("pity passed its hard threshold: %d/%d", pity5, pity4)
		}
	}
	got5, got4 := float64(n5)/pulls, float64(n4)/pulls
	if math.Abs(got5-want5) > 0.02 || math.Abs(got4-want4) > 0.02 {
		t.Fatalf("observed 5★ %.4f 4★ %.4f, effective 5★ %.4f 4★ %.4f", got5, got4, want5, want4)
	}
	// 2pp is the published tolerance; a correct implementation lands far closer.
	if math.Abs(got5-want5) > 0.002 || math.Abs(got4-want4) > 0.005 {
		t.Fatalf("observed 5★ %.4f 4★ %.4f drift from effective 5★ %.4f 4★ %.4f", got5, got4, want5, want4)
	}
}
