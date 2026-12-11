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

// clampGold bounds a restored balance to [0, MaxGold].
func clampGold(v int) int {
	return min(max(v, 0), MaxGold)
}
