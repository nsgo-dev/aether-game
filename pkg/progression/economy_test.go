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

func TestEconomyExploitsClosedBagOverflowGuildFriendsArenaCosmeticsGachaAndAHRefund(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "AuditTester", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Gold = 5000
	p.EnsureEconomyInitialized()

	// 1. Bag overflow: clear starter stacks and fill all 48 slots with non-stacking gear (starter-blade).
	p.Bag.Clear()
	for range progression.BagSize {
		_, _ = p.Bag.Add("starter-blade", 1)
	}
	goldBefore := p.Gold
	if _, err := p.BuyShopIndex(0); err == nil {
		t.Fatal("BuyShopIndex must fail when bag is full")
	}
	if p.Gold != goldBefore {
		t.Fatalf("BuyShopIndex must not deduct gold on bag overflow: before=%d after=%d", goldBefore, p.Gold)
	}

	// Mail COD with full bag must fail and roll back COD gold!
	p.PushMail(progression.MailRecord{
		Sender:    "铁砧",
		Subject:   "COD 测试",
		ItemID:    "skyward-blade",
		ItemCount: 1,
		CODGold:   100,
	})
	if _, err := p.ClaimMail(0); err == nil {
		t.Fatal("ClaimMail must fail when bag is full")
	}
	if p.Gold != goldBefore || p.Economy.Mails[0].Claimed {
		t.Fatalf("ClaimMail must roll back COD gold and keep mail unclaimed: gold=%d claimed=%v", p.Gold, p.Economy.Mails[0].Claimed)
	}

	// Guild buy with full bag must not deduct Contrib!
	if _, err := p.JoinGuildPreset(0); err != nil {
		t.Fatalf("JoinGuildPreset: %v", err)
	}
	contribBefore := p.Guild.Contrib
	if _, _, err := p.GuildBuyShopItem(0); err == nil {
		t.Fatal("GuildBuyShopItem must fail when bag is full")
	}
	if p.Guild.Contrib != contribBefore {
		t.Fatalf("GuildBuyShopItem must not deduct contrib on bag overflow: before=%d after=%d", contribBefore, p.Guild.Contrib)
	}

	// 2. Guild leave + rejoin exploit: cannot check in twice in one day or farm starter contrib!
	if _, err := p.GuildCheckIn(); err != nil {
		t.Fatalf("first GuildCheckIn: %v", err)
	}
	if err := p.LeaveGuild(); err != nil {
		t.Fatalf("LeaveGuild: %v", err)
	}
	if _, err := p.JoinGuildPreset(1); err != nil {
		t.Fatalf("rejoin JoinGuildPreset: %v", err)
	}
	if p.Guild.Contrib != 0 {
		t.Fatalf("rejoining a guild must not re-grant starter contrib, got %d", p.Guild.Contrib)
	}
	if _, err := p.GuildCheckIn(); err == nil {
		t.Fatal("must not be able to GuildCheckIn twice in the same day via Leave/Join")
	}

	// 3. Friend remove/re-add exploit: AddFriend sets GiftPending=false and daily cap stops farming.
	added, err := p.AddFriend("FakeFriend01")
	if err != nil {
		t.Fatalf("AddFriend: %v", err)
	}
	if added.GiftPending {
		t.Fatal("AddFriend must not spawn a free GiftPending")
	}
	for i := range int(progression.MaxDailyFriendGifts) + 3 {
		name := "SpamFriend" + string(rune('A'+i))
		_, _ = p.AddFriend(name)
		_, sendErr := p.SendFriendGift(0)
		if i >= int(progression.MaxDailyFriendGifts) && sendErr == nil {
			t.Fatalf("expected SendFriendGift to hit daily cap at iteration %d", i)
		}
		_, _ = p.RemoveFriend(0)
	}

	// 4. Arena cooldown, BG daily cap, Homestead daily harvest cap.
	p.Gold = 1000
	_, _, h1, _ := p.ResolveArenaMatch(0)
	if h1 <= 0 {
		t.Fatalf("first arena match should reward honor, got %d", h1)
	}
	goldAfter1 := p.Gold
	_, _, h2, _ := p.ResolveArenaMatch(0)
	if h2 != 0 || p.Gold != goldAfter1 {
		t.Fatalf("immediate second arena match must be blocked by cooldown: h2=%d gold=%d->%d", h2, goldAfter1, p.Gold)
	}
	for range progression.MaxDailyBGRewards {
		p.ResolveBattleground()
	}
	goldAfterBGCap := p.Gold
	if hBG, gBG, _ := p.ResolveBattleground(); hBG != 0 || gBG != 0 || p.Gold != goldAfterBGCap {
		t.Fatalf("BG past daily cap must award 0: h=%d g=%d", hBG, gBG)
	}
	for range progression.MaxDailyHomesteadHarvests {
		p.HarvestHomestead()
	}
	if gH, sH, eH := p.HarvestHomestead(); gH != 0 || sH != 0 || eH != 0 {
		t.Fatalf("Homestead harvest past daily cap must award 0: g=%d s=%d e=%d", gH, sH, eH)
	}

	// 5. Server-authoritative Cosmetics Unlock & Gacha Wish!
	p.Economy.Crystals = 100
	if _, err := p.UnlockOutfit(4); err == nil {
		t.Fatal("UnlockOutfit(4) must fail with only 100 crystals (costs 600)")
	}
	if p.UnlockedOutfits&(1<<4) != 0 {
		t.Fatal("failed UnlockOutfit must not set unlocked bit")
	}
	p.Economy.Crystals = 600
	cost, err := p.UnlockOutfit(4)
	if err != nil || cost != 600 || p.Economy.Crystals != 0 || p.UnlockedOutfits&(1<<4) == 0 {
		t.Fatalf("UnlockOutfit(4) expected 600 deducted & unlocked: cost=%d cryst=%d mask=0x%x err=%v", cost, p.Economy.Crystals, p.UnlockedOutfits, err)
	}

	// Gacha 10-pull deducts 1600 crystals and grants real items (mailed since bag is full!).
	p.Economy.Crystals = 1600
	wres, err := p.PullWish(10)
	if err != nil || len(wres.Pulls) != 10 || p.Economy.Crystals != 0 || wres.MailedCount == 0 || len(p.Economy.Mails) == 0 || p.Economy.Mails[0].Sender != "星光祈愿" {
		t.Fatalf("PullWish(10) must deduct 1600 crystals and deliver real rewards: res=%+v cryst=%d err=%v", wres, p.Economy.Crystals, err)
	}

	// 6. Auction House bid refund on RefreshAuctionMarket.
	p.Gold = 5000
	rec, won, err := p.BidAuction(0)
	if err != nil || won {
		t.Fatalf("BidAuction(0): rec=%+v won=%v err=%v", rec, won, err)
	}
	// NPC listings restock once per UTC day, so pretend they were last seeded on an earlier day.
	p.Economy.AuctionSeedDay = "2000-01-01"
	if restocked, err := p.RefreshAuctionMarket(); err != nil || !restocked {
		t.Fatalf("RefreshAuctionMarket on a new UTC day: restocked=%v err=%v", restocked, err)
	}
	// The mailbox is full of unclaimed gacha attachments, so the refund waits in the overflow queue instead of evicting any of them.
	refunded := false
	for _, m := range append(append([]progression.MailRecord(nil), p.Economy.Mails...), p.Economy.MailOverflow...) {
		if m.Gold == rec.Bid && m.Sender == "拍卖行" {
			refunded = true
		}
	}
	if !refunded {
		t.Fatalf("expected escrowed AH bid %dG refunded via mail on refresh, mails=%+v overflow=%+v", rec.Bid, p.Economy.Mails, p.Economy.MailOverflow)
	}
}
