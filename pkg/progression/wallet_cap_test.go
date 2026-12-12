package progression

import (
	"math"
	"strings"
	"testing"
	"time"
)

// mailedCurrency sums the Gold and Crystals attachments waiting in the Mailbox and its overflow queue.
func mailedCurrency(p *Profile) (gold, crystals int) {
	for _, list := range [][]MailRecord{p.Economy.Mails, p.Economy.MailOverflow} {
		for _, m := range list {
			if !m.Claimed {
				gold += int(m.Gold)
				crystals += int(m.Crystals)
			}
		}
	}
	return gold, crystals
}

// TestCreditCapsEveryCurrency credits each wallet currency at its cap, just below it and with math.MaxInt: the balance never passes the cap or wraps, and credited + refused always equals the request.
func TestCreditCapsEveryCurrency(t *testing.T) {
	for c := range CurrencyCount {
		t.Run(CurrencyName(c), func(t *testing.T) {
			limit := CurrencyCap(c)
			for _, tc := range []struct {
				name           string
				start, amount  int
				wantCredit     int
				wantBalanceEnd int
			}{
				{"at-cap", limit, 50, 0, limit},
				{"near-cap", limit - 7, 50, 7, limit},
				{"max-int", 0, math.MaxInt, limit, limit},
				{"max-int-near-cap", limit - 1, math.MaxInt, 1, limit},
				{"fits", 0, 50, 50, 50},
				{"negative", 10, -50, 0, 10},
			} {
				p := newHardeningProfile(t, "Wallet")
				p.EnsureEconomyInitialized()
				p.EnsureEventsInitialized()
				*p.balance(c) = tc.start
				credited, refused := p.Credit(c, tc.amount)
				if credited != tc.wantCredit || p.Balance(c) != tc.wantBalanceEnd {
					t.Fatalf("%s: credited %d balance %d, want %d and %d", tc.name, credited, p.Balance(c), tc.wantCredit, tc.wantBalanceEnd)
				}
				if tc.amount > 0 && credited+refused != tc.amount {
					t.Fatalf("%s: credited %d + refused %d != %d", tc.name, credited, refused, tc.amount)
				}
				if fits := p.CreditFits(c, 1); fits != (tc.wantBalanceEnd < limit) {
					t.Fatalf("%s: CreditFits(1)=%v at balance %d", tc.name, fits, tc.wantBalanceEnd)
				}
			}
		})
	}
}

// TestCreditCurrencyMailsGoldAndCrystalOverflow keeps Gold and Crystals the cap refuses by mailing them, and queues a notice for the player.
func TestCreditCurrencyMailsGoldAndCrystalOverflow(t *testing.T) {
	p := newHardeningProfile(t, "Hoarder")
	p.EnsureEconomyInitialized()
	gold0, crystals0 := mailedCurrency(p)
	p.Gold = MaxGold - 10
	if got := p.creditCurrency(CurrencyGold, 110); got != 10 || p.Gold != MaxGold {
		t.Fatalf("gold credited %d, balance %d", got, p.Gold)
	}
	p.Economy.Crystals = MaxCrystals - 5
	if got := p.creditCurrency(CurrencyCrystals, 70_005); got != 5 || p.Economy.Crystals != MaxCrystals {
		t.Fatalf("crystals credited %d, balance %d", got, p.Economy.Crystals)
	}
	gold, crystals := mailedCurrency(p)
	if gold-gold0 != 100 || crystals-crystals0 != 70_000 {
		t.Fatalf("overflow must be mailed in full: gold %d crystals %d", gold, crystals)
	}
	notices := p.TakeCapNotices()
	if len(notices) != 2 || !strings.Contains(notices[0], "邮箱") || !strings.Contains(notices[1], "邮箱") {
		t.Fatalf("each overflow must queue a mail notice: %q", notices)
	}
	if p.TakeCapNotices() != nil {
		t.Fatalf("TakeCapNotices must clear the queue")
	}
	if len(p.TakeLostGrants()) != 0 {
		t.Fatalf("mailed overflow is not a lost grant")
	}
}

// TestCreditCurrencyRefusesPointCurrencyOverflow refuses Valor, Honor and Festival Token credits past the cap with a notice instead of mailing or wrapping them.
func TestCreditCurrencyRefusesPointCurrencyOverflow(t *testing.T) {
	for _, c := range []Currency{CurrencyValor, CurrencyHonor, CurrencyFestivalTokens} {
		p := newHardeningProfile(t, "Points")
		p.EnsureEconomyInitialized()
		p.EnsureEventsInitialized()
		*p.balance(c) = CurrencyCap(c) - 3
		g0, cr0 := mailedCurrency(p)
		if got := p.creditCurrency(c, math.MaxInt); got != 3 || p.Balance(c) != CurrencyCap(c) {
			t.Fatalf("%s credited %d, balance %d", CurrencyName(c), got, p.Balance(c))
		}
		if g, cr := mailedCurrency(p); g != g0 || cr != cr0 {
			t.Fatalf("%s overflow must not be mailed", CurrencyName(c))
		}
		notices := p.TakeCapNotices()
		if len(notices) != 1 || !strings.Contains(notices[0], CurrencyName(c)) || !strings.Contains(notices[0], "未能入账") {
			t.Fatalf("%s refusal notice: %q", CurrencyName(c), notices)
		}
	}
}

// TestCreditCurrencyFullMailQueueReportsLoss reports overflow that cannot be mailed (the mail queue is full) through lostGrants.
func TestCreditCurrencyFullMailQueueReportsLoss(t *testing.T) {
	p := newHardeningProfile(t, "Full")
	p.EnsureEconomyInitialized()
	for p.CanQueueMail(1) {
		if err := p.PushMail(MailRecord{Sender: "系统", Subject: "filler", Gold: 1}); err != nil {
			t.Fatalf("PushMail: %v", err)
		}
	}
	p.Economy.Crystals = MaxCrystals
	if got := p.creditCurrency(CurrencyCrystals, 500); got != 0 {
		t.Fatalf("credited %d at the cap", got)
	}
	lost := p.TakeLostGrants()
	if len(lost) != 1 || !strings.Contains(lost[0], "500") {
		t.Fatalf("undeliverable overflow must be reported as lost: %q", lost)
	}
}

// TestGrantDungeonCurrenciesCapsValorAndHonor returns only what was credited once Valor and Honor are at their caps.
func TestGrantDungeonCurrenciesCapsValorAndHonor(t *testing.T) {
	p := newHardeningProfile(t, "Raider")
	p.EnsureEconomyInitialized()
	p.Economy.Valor, p.Economy.Honor = MaxValor, MaxHonor-1
	valor, honor := p.GrantDungeonCurrencies(0, false)
	if valor != 0 || honor != 1 || p.Economy.Valor != MaxValor || p.Economy.Honor != MaxHonor {
		t.Fatalf("granted valor %d honor %d, balances %d %d", valor, honor, p.Economy.Valor, p.Economy.Honor)
	}
	if n := len(p.TakeCapNotices()); n != 2 {
		t.Fatalf("both refusals must queue a notice, got %d", n)
	}
}

// TestFestivalCreditsRespectTokenAndCrystalCaps routes festival check-in rewards through the capped credit path.
func TestFestivalCreditsRespectTokenAndCrystalCaps(t *testing.T) {
	p := newHardeningProfile(t, "Festive")
	p.EnsureEconomyInitialized()
	p.EnsureEventsInitialized()
	p.Events.FestivalTokens = MaxFestivalTokens
	p.Economy.Crystals = MaxCrystals
	for i := range FestivalCheckInRewards {
		p.Events.CheckInDays = uint8(i)
		p.Events.CheckInDate = ""
		if _, err := p.ClaimFestivalCheckIn(time.Now()); err != nil {
			t.Fatalf("check-in day %d: %v", i+1, err)
		}
		if p.Events.FestivalTokens > MaxFestivalTokens || p.Economy.Crystals > MaxCrystals {
			t.Fatalf("day %d pushed a balance past its cap: tokens %d crystals %d", i+1, p.Events.FestivalTokens, p.Economy.Crystals)
		}
	}
}

// TestRealmRewardsRespectWalletCaps routes the realm credits (PvP honor, the weekly leaderboard and Codex study crystals) through the capped credit path: balances stop at the cap, crystal overflow is mailed, and a capped honor reward says so instead of claiming the daily bounty is spent.
func TestRealmRewardsRespectWalletCaps(t *testing.T) {
	p := newHardeningProfile(t, "Champion")
	p.EnsureEconomyInitialized()

	p.Economy.Honor = MaxHonor - 4
	_, honor, summary := p.RecordPvPResultAt(time.Now(), PvPBattleground, true, 1200, "测试对手")
	if honor != 4 || p.Economy.Honor != MaxHonor || !strings.Contains(summary, "荣誉 +4") {
		t.Fatalf("near-cap honor: gain %d balance %d summary %q", honor, p.Economy.Honor, summary)
	}
	_, honor, summary = p.RecordPvPResultAt(time.Now(), PvPBattleground, true, 1200, "测试对手")
	if honor != 0 || p.Economy.Honor != MaxHonor || !strings.Contains(summary, "荣誉已达上限") || strings.Contains(summary, "赏金次数已用完") {
		t.Fatalf("at-cap honor: gain %d balance %d summary %q", honor, p.Economy.Honor, summary)
	}
	p.TakeCapNotices()

	_, cr0 := mailedCurrency(p)
	p.Economy.Crystals = MaxCrystals - 10
	crystals, _, err := p.ClaimWeeklyLeaderboardReward(50)
	if err != nil {
		t.Fatalf("ClaimWeeklyLeaderboardReward: %v", err)
	}
	if _, cr := mailedCurrency(p); p.Economy.Crystals != MaxCrystals || cr-cr0 != crystals-10 {
		t.Fatalf("leaderboard crystals: balance %d, mailed %d of %d", p.Economy.Crystals, cr-cr0, crystals)
	}

	idx := -1
	for i, e := range CodexCatalog {
		if e.RewardCry > 0 {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("no Codex entry rewards crystals")
	}
	if _, err := p.StudyCodexEntry(idx); err != nil {
		t.Fatalf("StudyCodexEntry: %v", err)
	}
	if p.Economy.Crystals != MaxCrystals {
		t.Fatalf("Codex study pushed crystals to %d past the cap", p.Economy.Crystals)
	}
	if len(p.TakeCapNotices()) != 2 {
		t.Fatal("both crystal overflows must queue a notice")
	}
}

// TestRestoreClampsWalletCurrencies bounds corrupted Crystals, Valor, Honor and Festival Token balances on Restore and reports each correction.
func TestRestoreClampsWalletCurrencies(t *testing.T) {
	src := newHardeningProfile(t, "Corrupt")
	src.EnsureEconomyInitialized()
	src.EnsureEventsInitialized()
	snap := src.Snapshot()
	snap.Economy.Crystals = math.MaxInt
	snap.Economy.Valor = -4
	snap.Economy.Honor = MaxHonor + 1
	snap.Events.FestivalTokens = MaxFestivalTokens + 9
	p := newHardeningProfile(t, "Corrupt")
	if err := p.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p.Economy.Crystals != MaxCrystals || p.Economy.Valor != 0 || p.Economy.Honor != MaxHonor || p.Events.FestivalTokens != MaxFestivalTokens {
		t.Fatalf("balances not clamped: %d %d %d %d", p.Economy.Crystals, p.Economy.Valor, p.Economy.Honor, p.Events.FestivalTokens)
	}
	fields := map[string]bool{}
	for _, c := range p.RestoreChanges {
		if c.Container == RestoreChangeNumeric {
			fields[c.Slot] = true
		}
	}
	for _, f := range []string{"crystals", "valor", "honor", "festivalTokens"} {
		if !fields[f] {
			t.Fatalf("clamp of %s must be reported: %+v", f, p.RestoreChanges)
		}
	}
}
