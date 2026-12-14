package data

import (
	_ "embed"
	"fmt"
	"math"
	"sync"

	"go.yaml.in/yaml/v3"
)

//go:embed gacha.yaml
var gachaYAML []byte

// GachaRules are the Starlight Wish rates and pity thresholds from gacha.yaml. The server rolls with them and the client displays them, so both always agree.
type GachaRules struct {
	CostPerPull    int     `yaml:"costPerPull"`
	Base5          float64 `yaml:"base5"`
	Base4          float64 `yaml:"base4"`
	SoftPity5Start int     `yaml:"softPity5Start"`
	SoftPity5Step  float64 `yaml:"softPity5Step"`
	HardPity5      int     `yaml:"hardPity5"`
	HardPity4      int     `yaml:"hardPity4"`
}

// ParseGachaRules decodes and validates Starlight Wish rules.
func ParseGachaRules(src []byte) (GachaRules, error) {
	var r GachaRules
	if err := yaml.Unmarshal(src, &r); err != nil {
		return GachaRules{}, fmt.Errorf("data: gacha.yaml: %w", err)
	}
	if err := r.Validate(); err != nil {
		return GachaRules{}, err
	}
	return r, nil
}

// Validate reports rules that could not be rolled honestly: rates outside [0, 1], pity thresholds out of order, or a non-positive cost.
func (r GachaRules) Validate() error {
	switch {
	case r.CostPerPull <= 0:
		return fmt.Errorf("data: gacha costPerPull %d must be positive", r.CostPerPull)
	case !(r.Base5 > 0 && r.Base5 < 1), !(r.Base4 > 0 && r.Base4 < 1), r.Base5+r.Base4 >= 1:
		return fmt.Errorf("data: gacha base rates 5★ %v and 4★ %v must be in (0, 1) and sum below 1", r.Base5, r.Base4)
	case !(r.SoftPity5Step >= 0 && r.SoftPity5Step <= 1):
		return fmt.Errorf("data: gacha softPity5Step %v must be in [0, 1]", r.SoftPity5Step)
	case r.HardPity5 < 1 || r.HardPity5 > 255:
		return fmt.Errorf("data: gacha hardPity5 %d must be in 1..255", r.HardPity5)
	case r.SoftPity5Start < 1 || r.SoftPity5Start > r.HardPity5:
		return fmt.Errorf("data: gacha softPity5Start %d must be in 1..hardPity5", r.SoftPity5Start)
	case r.HardPity4 < 1 || r.HardPity4 > r.HardPity5:
		return fmt.Errorf("data: gacha hardPity4 %d must be in 1..hardPity5", r.HardPity4)
	}
	return nil
}

var gachaRules = sync.OnceValues(func() (GachaRules, error) { return ParseGachaRules(gachaYAML) })

// Gacha returns the embedded Starlight Wish rules. The embedded file is validated by the package tests, so an error here means a broken build and panics.
func Gacha() GachaRules {
	r, err := gachaRules()
	if err != nil {
		panic(err)
	}
	return r
}

// Chance5 returns the 5-star chance of the pity5-th pull since the last 5-star (pity5 counts from 1), soft pity included.
func (r GachaRules) Chance5(pity5 int) float64 {
	if pity5 >= r.HardPity5 {
		return 1
	}
	p := r.Base5
	if pity5 >= r.SoftPity5Start {
		p += float64(pity5-r.SoftPity5Start+1) * r.SoftPity5Step
	}
	return min(p, 1)
}

// Roll resolves one pull from the uniform draw u in [0, 1), given the pity counters already advanced for this pull (pity5 pulls since the last 5-star, pity4 since the last 4-star or better). It returns 5, 4 or 3 stars. PullWish and the Monte Carlo test both roll through it.
func (r GachaRules) Roll(u float64, pity5, pity4 int) int {
	p5 := r.Chance5(pity5)
	switch {
	case u < p5:
		return 5
	case u < p5+r.Base4 || pity4 >= r.HardPity4:
		return 4
	}
	return 3
}

// EffectiveRates returns the long-run share of 5-star and 4-star rewards per pull once soft and hard pity are included, computed exactly from the rules. A 5-star resets both counters, so the pulls between two 5-stars form independent cycles: the 5-star rate is 1 / E[cycle length] and the 4-star rate is E[4-stars per cycle] / E[cycle length].
func (r GachaRules) EffectiveRates() (rate5, rate4 float64) {
	// dist[b] is the probability that the cycle is still running with pity4 == b before the next pull.
	dist := make([]float64, r.HardPity4+1)
	dist[0] = 1
	var expectedLen, expected4 float64
	for a := 1; a <= r.HardPity5; a++ {
		alive := 0.0
		for _, v := range dist {
			alive += v
		}
		if alive == 0 {
			break
		}
		expectedLen += alive
		p5 := r.Chance5(a)
		next := make([]float64, len(dist))
		for b, v := range dist {
			if v == 0 {
				continue
			}
			b4 := min(b+1, r.HardPity4)
			p4 := math.Min(p5+r.Base4, 1) - p5
			if b4 >= r.HardPity4 {
				p4 = 1 - p5
			}
			expected4 += v * p4
			next[0] += v * p4
			next[b4] += v * (1 - p5 - p4)
		}
		dist = next
	}
	return 1 / expectedLen, expected4 / expectedLen
}
