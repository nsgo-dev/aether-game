package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestEconomyCurrenciesAndExchange(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if p.Economy.Crystals != progression.DefaultStartCrystals || p.Economy.Valor != progression.DefaultStartValor || p.Economy.Honor != progression.DefaultStartHonor {
		t.Fatalf("unexpected initial currencies: %+v", p.Economy)
	}

	// Dungeon & Raid currency awards.
	v, h := p.GrantDungeonCurrencies(data.DiffHeroic, true)
	if v <= 75 || h <= 45 {
		t.Fatalf("expected scaled Raid Heroic currencies, got valor=%d honor=%d", v, h)
	}

	// Offer 0: 50 Valor -> +120 Gold.
	goldBefore := p.Gold
	valorBefore := p.Economy.Valor
	if _, err := p.ExchangeCurrency(0); err != nil {
		t.Fatalf("ExchangeCurrency(0): %v", err)
	}
	if p.Gold != goldBefore+120 || p.Economy.Valor != valorBefore-50 {
		t.Fatalf("unexpected post-exchange balances: gold=%d valor=%d", p.Gold, p.Economy.Valor)
	}

	// Offer 1: 40 Valor -> aether-shard x6.
	shardsBefore := p.Bag.Count("aether-shard")
	if _, err := p.ExchangeCurrency(1); err != nil {
		t.Fatalf("ExchangeCurrency(1): %v", err)
	}
	if p.Bag.Count("aether-shard") != shardsBefore+6 {
		t.Fatalf("expected +6 aether-shard, got %d -> %d", shardsBefore, p.Bag.Count("aether-shard"))
	}

	// Offer 2: 35 Honor -> elixir-fury x2 + health-potion x3.
	furyBefore := p.Bag.Count("elixir-fury")
	if _, err := p.ExchangeCurrency(2); err != nil {
		t.Fatalf("ExchangeCurrency(2): %v", err)
	}
	if p.Bag.Count("elixir-fury") != furyBefore+2 {
		t.Fatalf("expected +2 elixir-fury, got %d -> %d", furyBefore, p.Bag.Count("elixir-fury"))
	}

	// Offer 3 & 4: Crystals <-> Gold.
	if _, err := p.ExchangeCurrency(3); err != nil {
		t.Fatalf("ExchangeCurrency(3): %v", err)
	}
	if _, err := p.ExchangeCurrency(4); err != nil {
		t.Fatalf("ExchangeCurrency(4): %v", err)
	}
}

func TestEconomyAuctionHouseBuyoutBidPostCancelAndSettle(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 1000

	// 1. Buyout listing 5 (health-potion x5, buyout 40G) -> deducts 40G & delivers item to Mail[0].
	rec, err := p.BuyoutAuction(5)
	if err != nil {
		t.Fatalf("BuyoutAuction: %v", err)
	}
	if p.Gold != 1000-int(rec.Buyout) {
		t.Fatalf("expected Gold=%d, got %d", 1000-int(rec.Buyout), p.Gold)
	}
	if len(p.Economy.Mails) == 0 || p.Economy.Mails[0].ItemID != rec.ItemID || p.Economy.Mails[0].ItemCount != rec.Count {
		t.Fatalf("expected buyout item delivered to Mail[0], got %+v", p.Economy.Mails[0])
	}
	potBefore := p.Bag.Count(rec.ItemID)
	if _, err := p.ClaimMail(0); err != nil {
		t.Fatalf("ClaimMail buyout item: %v", err)
	}
	if p.Bag.Count(rec.ItemID) != potBefore+int(rec.Count) {
		t.Fatalf("expected claimed buyout item in bag: %d -> %d", potBefore, p.Bag.Count(rec.ItemID))
	}

	// 2. Bid on listing 0 -> raises bid and records HighestBidder.
	bidBefore := p.Economy.Auctions[0].Bid
	updated, won, err := p.BidAuction(0)
	if err != nil || won {
		t.Fatalf("BidAuction: won=%v err=%v", won, err)
	}
	if updated.Bid <= bidBefore || updated.HighestBidder != p.Name {
		t.Fatalf("expected raised bid & HighestBidder=%s, got %+v", p.Name, updated)
	}

	// 3. Post unbound bag item -> Cancel returns via Mail!
	slot := -1
	for i := range progression.BagSize {
		if st := p.Bag.Slot(i); !st.Empty() && !p.BagBound[i] {
			slot = i
			break
		}
	}
	if slot < 0 {
		t.Fatal("expected at least one unbound starter bag item")
	}
	postedItem := p.Bag.Slot(slot).Item
	posted, err := p.PostAuctionFromBag(slot)
	if err != nil {
		t.Fatalf("PostAuctionFromBag: %v", err)
	}
	if !posted.IsMine || posted.ItemID != postedItem || !p.Bag.Slot(slot).Empty() {
		t.Fatalf("unexpected posted auction: %+v", posted)
	}
	if _, err := p.CancelAuction(0); err != nil {
		t.Fatalf("CancelAuction: %v", err)
	}
	if p.Economy.Mails[0].ItemID != postedItem {
		t.Fatalf("expected cancelled item returned in Mail[0], got %+v", p.Economy.Mails[0])
	}
	if _, err := p.ClaimMail(0); err != nil {
		t.Fatalf("ClaimMail cancelled item: %v", err)
	}

	// 4. Re-post & Settle sale -> pays net Gold (after 5% fee) to Mail!
	for i := range progression.BagSize {
		if st := p.Bag.Slot(i); !st.Empty() && st.Item == postedItem {
			slot = i
			break
		}
	}
	if _, err := p.PostAuctionFromBag(slot); err != nil {
		t.Fatalf("PostAuctionFromBag #2: %v", err)
	}
	_, netGold, err := p.SettlePlayerAuction(0)
	if err != nil || netGold <= 0 {
		t.Fatalf("SettlePlayerAuction: net=%d err=%v", netGold, err)
	}
	if int(p.Economy.Mails[0].Gold) != netGold {
		t.Fatalf("expected net gold %d in Mail[0], got %+v", netGold, p.Economy.Mails[0])
	}
}

func TestEconomyMailCODClaimAllSendAndSnapshotRestore(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// Starter inbox has Mail 0 (+300 Crystals), Mail 1 (+240 Gold), Mail 4 (COD 50G -> aether-shard x4).
	claimed, g, c, _ := p.ClaimAllMails()
	if claimed != 2 || g != 240 || c != 300 {
		t.Fatalf("ClaimAllMails should claim non-COD mails only: claimed=%d g=%d c=%d", claimed, g, c)
	}
	// COD mail (index 4) must still be unclaimed!
	if p.Economy.Mails[4].Claimed || p.Economy.Mails[4].CODGold != 50 {
		t.Fatalf("expected COD mail 4 to remain unclaimed, got %+v", p.Economy.Mails[4])
	}

	// Claim COD mail 4: deducts 50G and puts aether-shard x4 into bag.
	goldBeforeCOD := p.Gold
	shardsBeforeCOD := p.Bag.Count("aether-shard")
	if _, err := p.ClaimMail(4); err != nil {
		t.Fatalf("ClaimMail COD: %v", err)
	}
	if p.Gold != goldBeforeCOD-50 || p.Bag.Count("aether-shard") != shardsBeforeCOD+4 {
		t.Fatalf("unexpected post-COD state: gold=%d shards=%d", p.Gold, p.Bag.Count("aether-shard"))
	}

	// Send mail with 20G -> deducts 25G (5G postage + 20G).
	goldBeforeSend := p.Gold
	sent, err := p.SendMail("铁砧-风鸣群岛", 20, -1, 0)
	if err != nil {
		t.Fatalf("SendMail: %v", err)
	}
	if p.Gold != goldBeforeSend-25 || sent.Gold != 20 {
		t.Fatalf("unexpected SendMail state: gold=%d sent=%+v", p.Gold, sent)
	}

	// Snapshot -> Restore preserves full EconomyState.
	snap := p.Snapshot()
	p2, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile #2: %v", err)
	}
	if err := p2.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p2.Economy.Crystals != p.Economy.Crystals || p2.Economy.Valor != p.Economy.Valor || len(p2.Economy.Mails) != len(p.Economy.Mails) {
		t.Fatalf("EconomyState snapshot round-trip mismatch: got=%+v want=%+v", p2.Economy, p.Economy)
	}
}
