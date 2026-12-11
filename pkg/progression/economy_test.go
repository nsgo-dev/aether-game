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

func TestEconomyMailCODClaimAllSendAndSnapshotRestore(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(b, "星澜", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}

	// The starter inbox only holds the real system compensation letter (+300 Crystals); the fake NPC player letters (gold gift, COD offer) are gone. A COD letter from a real player arrives through the mail courier.
	if len(p.Economy.Mails) != 1 || p.Economy.Mails[0].Crystals != 300 {
		t.Fatalf("starter inbox = %+v, want only the system compensation letter", p.Economy.Mails)
	}
	p.Gold = 1000
	if err := p.PushMail(progression.MailRecord{Sender: "铁砧", Subject: "COD 出售", ItemID: "aether-shard", ItemCount: 4, CODGold: 50}); err != nil {
		t.Fatalf("PushMail COD: %v", err)
	}
	claimed, g, c, _ := p.ClaimAllMails()
	if claimed != 1 || g != 0 || c != 300 {
		t.Fatalf("ClaimAllMails should claim non-COD mails only: claimed=%d g=%d c=%d", claimed, g, c)
	}
	codIdx := -1
	for i, m := range p.Economy.Mails {
		if m.CODGold == 50 {
			codIdx = i
		}
	}
	if codIdx < 0 || p.Economy.Mails[codIdx].Claimed {
		t.Fatalf("expected COD mail to remain unclaimed, got %+v", p.Economy.Mails)
	}

	// Claim the COD mail: deducts 50G and puts aether-shard x4 into bag.
	goldBeforeCOD := p.Gold
	shardsBeforeCOD := p.Bag.Count("aether-shard")
	if _, err := p.ClaimMail(codIdx); err != nil {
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

	// Guild buy with full bag must not deduct Contrib! Guild membership is mirrored from the shared server guild registry.
	guildA := &progression.GuildRecord{Name: "风语者", Tag: "WIND", Level: 1, Members: []progression.GuildMember{{Name: "AuditTester", Rank: progression.GuildRankMember}}}
	p.ApplyGuildRecord(guildA, progression.GuildRankMember)
	contribBefore := p.Guild.Contrib
	if _, _, err := p.GuildBuyShopItem(0); err == nil {
		t.Fatal("GuildBuyShopItem must fail when bag is full")
	}
	if p.Guild.Contrib != contribBefore {
		t.Fatalf("GuildBuyShopItem must not deduct contrib on bag overflow: before=%d after=%d", contribBefore, p.Guild.Contrib)
	}

	// 2. Guild leave + rejoin exploit: cannot check in twice in one day or farm starter contrib!
	if err := p.GuildCheckIn(); err != nil {
		t.Fatalf("first GuildCheckIn: %v", err)
	}
	p.ApplyGuildRecord(nil, 0)
	guildB := &progression.GuildRecord{Name: "霜誓", Tag: "FROST", Level: 1, Members: []progression.GuildMember{{Name: "AuditTester", Rank: progression.GuildRankMember}}}
	p.ApplyGuildRecord(guildB, progression.GuildRankMember)
	if p.Guild.Contrib != 0 {
		t.Fatalf("rejoining a guild must not re-grant starter contrib, got %d", p.Guild.Contrib)
	}
	if err := p.GuildCheckIn(); err == nil {
		t.Fatal("must not be able to GuildCheckIn twice in the same day via Leave/Join")
	}

	// 3. Friend remove/re-add exploit: a newly synced real friend has no free GiftPending, and the daily send cap stops farming through unfriend/refriend churn.
	p.SyncFriends([]string{"RealFriend01"}, nil, nil)
	if p.Friends[0].GiftPending {
		t.Fatal("a new friend must not spawn a free GiftPending")
	}
	for i := range int(progression.MaxDailyFriendGifts) + 3 {
		name := "SpamFriend" + string(rune('A'+i))
		p.SyncFriends([]string{name}, nil, nil)
		_, sendErr := p.SendFriendGift(0)
		if i >= int(progression.MaxDailyFriendGifts) && sendErr == nil {
			t.Fatalf("expected SendFriendGift to hit daily cap at iteration %d", i)
		}
		p.SyncFriends(nil, nil, nil)
	}
	// A gift can only be claimed when the server registry reports one pending from that real friend.
	p.SyncFriends([]string{"RealFriend01"}, nil, nil)
	if _, _, _, _, err := p.ClaimFriendGift(0); err == nil {
		t.Fatal("ClaimFriendGift must fail without a gift pending in the registry")
	}

	// 4. PvP reward daily caps (results come from fights the simulation played out), Homestead daily harvest cap.
	p.Gold = 1000
	for range progression.MaxDailyArenaRewards {
		p.RecordPvPResult(progression.PvPArena, true, 1000, "对手")
	}
	goldAfterArenaCap := p.Gold
	if _, h, _ := p.RecordPvPResult(progression.PvPArena, true, 1000, "对手"); h != 0 || p.Gold != goldAfterArenaCap {
		t.Fatalf("arena past daily cap must award no honor or gold: h=%d gold=%d->%d", h, goldAfterArenaCap, p.Gold)
	}
	for range progression.MaxDailyBGRewards {
		p.RecordPvPResult(progression.PvPBattleground, true, 1000, "对手")
	}
	goldAfterBGCap := p.Gold
	if _, hBG, _ := p.RecordPvPResult(progression.PvPBattleground, true, 1000, "对手"); hBG != 0 || p.Gold != goldAfterBGCap {
		t.Fatalf("BG past daily cap must award 0: h=%d gold=%d->%d", hBG, goldAfterBGCap, p.Gold)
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
}
