package progression

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/data"
)

// LevelCap returns the character level cap defined by the leveling section of data/stats.yaml.
func LevelCap() int { return data.CoreLoop().Leveling.Cap }

// AtLevelCap reports whether the character has reached the level cap.
func (p *Profile) AtLevelCap() bool { return p.Level >= LevelCap() }

// NextLevelXP returns the XP needed to advance past the current level (data/stats.yaml leveling.xpToNext), or 0 at the level cap.
func (p *Profile) NextLevelXP() int {
	return data.CoreLoop().Leveling.XPToNextLevel(p.Level)
}

// AddXP grants experience points and advances Level as needed. XP stops at the level cap: a character at the cap keeps 0 XP and any XP it earns is discarded, so XP never accumulates without bound. It reports whether the character gained a level.
func (p *Profile) AddXP(amount int) bool {
	if amount <= 0 {
		return false
	}
	if p.AtLevelCap() {
		p.Level = LevelCap()
		p.XP = 0
		return false
	}
	p.XP += amount
	leveled := false
	for !p.AtLevelCap() && p.XP >= p.NextLevelXP() {
		p.XP -= p.NextLevelXP()
		p.Level++
		leveled = true
	}
	if p.AtLevelCap() {
		p.XP = 0
	}
	return leveled
}

// TalentPointsEarned returns the talent points the character's level grants (talents.yaml points).
func (p *Profile) TalentPointsEarned() int {
	return data.CoreLoop().Talents.PointsAtLevel(p.Level)
}

// TalentPointsSpent returns the talent points invested in the active class's tree.
func (p *Profile) TalentPointsSpent() int {
	cls := p.bundle.ClassByIndex(p.Class)
	spent := 0
	for _, td := range p.bundle.TalentsForClass(cls.ID) {
		spent += p.Talents[td.ID]
	}
	return spent
}

// AvailableTalentPoints returns unspent talent points for the character's active class.
func (p *Profile) AvailableTalentPoints() int {
	return max(0, p.TalentPointsEarned()-p.TalentPointsSpent())
}

// TalentRespecCost returns the gold price of refunding every talent point of the active class (talents.yaml points.respecBaseGold + respecGoldPerPoint x spent), 0 when nothing is spent.
func (p *Profile) TalentRespecCost() int {
	return data.CoreLoop().Talents.RespecCost(p.TalentPointsSpent())
}

// RespecTalents refunds every talent point of the active class for TalentRespecCost gold. It fails, changing nothing, when no point is spent or the gold is short. It returns the gold paid and the points refunded.
func (p *Profile) RespecTalents() (cost, refunded int, err error) {
	refunded = p.TalentPointsSpent()
	if refunded == 0 {
		return 0, 0, fmt.Errorf("progression: no talent points to refund")
	}
	cost = p.TalentRespecCost()
	if p.Gold < cost {
		return cost, 0, fmt.Errorf("progression: talent respec needs %d gold", cost)
	}
	p.Gold -= cost
	p.ResetTalents()
	return cost, refunded, nil
}
