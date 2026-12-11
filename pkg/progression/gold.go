package progression

// MaxGold caps a character's carried Gold and its Warehouse Vault Gold. It keeps every balance far inside int32 and uint32 (mail attachments, protocol fields), so no credit, transfer or corrupted save can overflow an integer or wrap into a negative balance.
const MaxGold = 2_000_000_000

// creditGold adds amount to the carried Gold, capping the balance at MaxGold, and returns the Gold actually credited. Non-positive amounts credit nothing. Every Gold reward and refund in this package goes through it.
func (p *Profile) creditGold(amount int) int {
	if amount <= 0 {
		return 0
	}
	room := MaxGold - p.Gold
	if room <= 0 {
		return 0
	}
	amount = min(amount, room)
	p.Gold += amount
	return amount
}

// CreditGold is creditGold for callers outside this package (the simulation's loot, pet, raid bonus and GM credits): it adds amount to the carried Gold capped at MaxGold and returns the Gold actually credited, so a credit never pushes a save past the cap that Restore enforces.
func (p *Profile) CreditGold(amount int) int {
	return p.creditGold(amount)
}

// GoldFits reports whether the carried Gold after paying spend and receiving gain stays within [0, MaxGold], for exchanges (player and trader trades) that must be refused rather than capped.
func (p *Profile) GoldFits(spend, gain int) bool {
	after := p.Gold - spend + gain
	return after >= 0 && after <= MaxGold
}

// clampGold bounds a restored balance to [0, MaxGold].
func clampGold(v int) int {
	return min(max(v, 0), MaxGold)
}
