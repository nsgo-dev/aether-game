package progression

import (
	"fmt"
	"math"
)

// MaxGold caps a character's carried Gold and its Warehouse Vault Gold. It keeps every balance far inside int32 and uint32 (mail attachments, protocol fields), so no credit, transfer or corrupted save can overflow an integer or wrap into a negative balance.
const MaxGold = 2_000_000_000

// Caps of the other wallet currencies. Each fits the uint32 wire fields with room to spare; balances above a cap are refused (or mailed) rather than wrapped.
const (
	MaxCrystals       = 999_999_999
	MaxValor          = 999_999
	MaxHonor          = 999_999
	MaxFestivalTokens = 999_999
)

// Currency names one capped wallet balance of a Profile.
type Currency uint8

const (
	CurrencyGold Currency = iota
	CurrencyCrystals
	CurrencyValor
	CurrencyHonor
	CurrencyFestivalTokens
	CurrencyCount
)

// CurrencyCap returns the highest balance c may hold.
func CurrencyCap(c Currency) int {
	switch c {
	case CurrencyGold:
		return MaxGold
	case CurrencyCrystals:
		return MaxCrystals
	case CurrencyValor:
		return MaxValor
	case CurrencyHonor:
		return MaxHonor
	case CurrencyFestivalTokens:
		return MaxFestivalTokens
	}
	return 0
}

// CurrencyName returns the in-game Chinese name of c, used in refusal notices.
func CurrencyName(c Currency) string {
	switch c {
	case CurrencyGold:
		return "金币"
	case CurrencyCrystals:
		return "星辉结晶"
	case CurrencyValor:
		return "勇气点数"
	case CurrencyHonor:
		return "荣誉徽章"
	case CurrencyFestivalTokens:
		return "庆典代币"
	}
	return "货币"
}

// currencyByKind maps the currency kind strings used by data catalogs ("gold", "crystals", "valor", "honor", "tokens") to a Currency.
func currencyByKind(kind string) (Currency, bool) {
	switch kind {
	case "gold":
		return CurrencyGold, true
	case "crystals":
		return CurrencyCrystals, true
	case "valor":
		return CurrencyValor, true
	case "honor":
		return CurrencyHonor, true
	case "tokens":
		return CurrencyFestivalTokens, true
	}
	return 0, false
}

// balance returns a pointer to the stored balance of c (nil for an unknown currency).
func (p *Profile) balance(c Currency) *int {
	switch c {
	case CurrencyGold:
		return &p.Gold
	case CurrencyCrystals:
		return &p.Economy.Crystals
	case CurrencyValor:
		return &p.Economy.Valor
	case CurrencyHonor:
		return &p.Economy.Honor
	case CurrencyFestivalTokens:
		return &p.Events.FestivalTokens
	}
	return nil
}

// Balance returns the current balance of c.
func (p *Profile) Balance(c Currency) int {
	if b := p.balance(c); b != nil {
		return *b
	}
	return 0
}

// Credit adds amount of c, capped at CurrencyCap(c), and returns how much was credited and how much the cap refused (credited + refused == amount for a positive amount). It never overflows: the room left under the cap is computed before adding, so even math.MaxInt credits only the room. Non-positive amounts credit and refuse nothing.
func (p *Profile) Credit(c Currency, amount int) (credited, refused int) {
	b := p.balance(c)
	if b == nil || amount <= 0 {
		return 0, 0
	}
	room := max(CurrencyCap(c)-*b, 0)
	credited = min(amount, room)
	*b += credited
	return credited, amount - credited
}

// CreditFits reports whether amount of c can be credited in full.
func (p *Profile) CreditFits(c Currency, amount int) bool {
	if amount <= 0 {
		return true
	}
	return amount <= CurrencyCap(c)-p.Balance(c)
}

// creditCurrency is the reward path of every wallet credit: it credits amount of c under the cap and returns what was credited. What the cap refuses is not lost silently: Gold and Crystals go to the Mailbox (claimable once the balance has room again), the other currencies are refused, and either way a notice is queued for TakeCapNotices.
func (p *Profile) creditCurrency(c Currency, amount int) int {
	credited, refused := p.Credit(c, amount)
	if refused > 0 {
		p.overflowCurrency(c, refused)
	}
	return credited
}

// overflowCurrency mails the refused part of a Gold or Crystals credit and records a notice; for other currencies it only records the refusal. A full mail queue reports the remainder through lostGrants like any undeliverable reward.
func (p *Profile) overflowCurrency(c Currency, refused int) {
	name, limit := CurrencyName(c), CurrencyCap(c)
	var perLetter int
	switch c {
	case CurrencyGold:
		perLetter = MaxGold
	case CurrencyCrystals:
		perLetter = math.MaxUint16
	default:
		p.capNotices = append(p.capNotices, fmt.Sprintf("%s已达上限 %d，%d 未能入账", name, limit, refused))
		return
	}
	for left := refused; left > 0; {
		n := min(left, perLetter)
		m := MailRecord{Sender: "圣殿驿站", Subject: name + "超出上限补发", Body: fmt.Sprintf("%s已达上限 %d，超出的部分已寄出，腾出空间后即可领取。", name, limit)}
		if c == CurrencyGold {
			m.Gold = uint32(n)
		} else {
			m.Crystals = uint16(n)
		}
		if err := p.PushMail(m); err != nil {
			p.lostGrants = append(p.lostGrants, fmt.Sprintf("%s超出上限：%d", name, left))
			return
		}
		left -= n
	}
	p.capNotices = append(p.capNotices, fmt.Sprintf("%s已达上限 %d，超出的 %d 已转入邮箱", name, limit, refused))
}

// TakeCapNotices returns and clears the notices of credits a wallet cap mailed away or refused since the last call.
func (p *Profile) TakeCapNotices() []string {
	n := p.capNotices
	p.capNotices = nil
	return n
}

// creditGold adds amount to the carried Gold, capping the balance at MaxGold and mailing the excess (creditCurrency), and returns the Gold actually credited. Non-positive amounts credit nothing. Every Gold reward and refund in this package goes through it.
func (p *Profile) creditGold(amount int) int {
	return p.creditCurrency(CurrencyGold, amount)
}

// CreditGold is creditGold for callers outside this package (the simulation's loot, pet, raid bonus and GM credits): it adds amount to the carried Gold capped at MaxGold, mails the excess, and returns the Gold actually credited, so a credit never pushes a save past the cap that Restore enforces.
func (p *Profile) CreditGold(amount int) int {
	return p.creditGold(amount)
}

// CreditCurrency is creditCurrency for callers outside this package.
func (p *Profile) CreditCurrency(c Currency, amount int) int {
	return p.creditCurrency(c, amount)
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

// clampCurrency bounds a restored balance of c to [0, CurrencyCap(c)].
func clampCurrency(c Currency, v int) int {
	return min(max(v, 0), CurrencyCap(c))
}
