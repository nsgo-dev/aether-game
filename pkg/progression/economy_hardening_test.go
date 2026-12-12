package progression

import (
	"encoding/json"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func newHardeningProfile(t *testing.T, name string) *Profile {
	t.Helper()
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := NewProfile(b, name, 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	return p
}

// fillBagWithGear fills every bag slot with non-stacking unbound gear.
func fillBagWithGear(t *testing.T, p *Profile) {
	t.Helper()
	p.Bag.Clear()
	p.BagBound = [BagSize]bool{}
	for range BagSize {
		if _, err := p.Bag.Add("zenith-blade", 1); err != nil {
			t.Fatalf("fill bag: %v", err)
		}
	}
}

func attachmentCount(mails []MailRecord) (gold uint32, items int) {
	for _, m := range mails {
		if m.Claimed {
			continue
		}
		gold += m.Gold
		items += m.AttachedItemCount()
	}
	return gold, items
}

func TestPushMailNeverDropsUnclaimedAttachments(t *testing.T) {
	p := newHardeningProfile(t, "MailOverflow")
	p.Economy.Mails = nil
	total := protocol.MaxMailItems + 4
	for i := range total {
		p.PushMail(MailRecord{Sender: "拍卖行", Subject: "竞价退还", Gold: uint32(10 + i)})
	}
	if len(p.Economy.Mails) != protocol.MaxMailItems || len(p.Economy.MailOverflow) != 4 {
		t.Fatalf("expected %d visible + 4 queued letters, got %d + %d", protocol.MaxMailItems, len(p.Economy.Mails), len(p.Economy.MailOverflow))
	}
	gold, _ := attachmentCount(p.Economy.Mails)
	queuedGold, _ := attachmentCount(p.Economy.MailOverflow)
	want := uint32(0)
	for i := range total {
		want += uint32(10 + i)
	}
	if gold+queuedGold != want {
		t.Fatalf("attachment gold lost on overflow: have %d want %d", gold+queuedGold, want)
	}
	if p.CanReceivePlayerMail() {
		t.Fatal("player mail must be refused while the mailbox and overflow queue are full")
	}

	// Overflow survives a JSON save/load round trip.
	raw, err := json.Marshal(p.Snapshot())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var snap ProfileSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	restored := newHardeningProfile(t, "MailOverflow")
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(restored.Economy.MailOverflow) != 4 {
		t.Fatalf("overflow queue not persisted: %d", len(restored.Economy.MailOverflow))
	}

	// Claiming a letter makes it evictable, so one queued letter moves in. Deleting a letter that still carries attachments is refused (it used to destroy them) and frees nothing.
	goldBefore := p.Gold
	if _, err := p.ClaimMail(0); err != nil {
		t.Fatalf("ClaimMail: %v", err)
	}
	if p.Gold <= goldBefore || len(p.Economy.MailOverflow) != 3 || len(p.Economy.Mails) != protocol.MaxMailItems {
		t.Fatalf("claim should refill one slot: gold %d->%d visible=%d queued=%d", goldBefore, p.Gold, len(p.Economy.Mails), len(p.Economy.MailOverflow))
	}
	if err := p.DeleteMail(len(p.Economy.Mails) - 1); err == nil {
		t.Fatal("DeleteMail must refuse a letter with unclaimed attachments")
	}
	if len(p.Economy.MailOverflow) != 3 || len(p.Economy.Mails) != protocol.MaxMailItems {
		t.Fatalf("a refused delete must not change the mailbox, visible=%d queued=%d", len(p.Economy.Mails), len(p.Economy.MailOverflow))
	}
	claimed, _, _, _ := p.ClaimAllMails()
	if claimed == 0 || len(p.Economy.MailOverflow) != 0 {
		t.Fatalf("ClaimAllMails should drain the overflow queue: claimed=%d queued=%d", claimed, len(p.Economy.MailOverflow))
	}
}

func TestClaimMailReportsCODPayoutAndDeleteReturnsItem(t *testing.T) {
	p := newHardeningProfile(t, "CODBuyer")
	p.Economy.Mails = nil
	p.Gold = 500
	p.PushMail(MailRecord{Sender: "Seller-晨曦港", SenderName: "Seller", Subject: "COD", ItemID: "health-potion", ItemCount: 3, CODGold: 120})
	m, ok := p.MailAt(0)
	if !ok || !m.IsUnpaidPlayerCOD() {
		t.Fatalf("expected unpaid player COD letter, got %+v", m)
	}
	ret := CODReturnMail(m, p.Name)
	if a := ret.Attachments(); len(a) != 1 || a[0].ItemID != "health-potion" || a[0].Count != 3 || ret.CODGold != 0 || ret.SenderName != "" {
		t.Fatalf("unexpected COD return letter %+v", ret)
	}
	potions := p.Bag.Count("health-potion")
	claim, err := p.ClaimMail(0)
	if err != nil {
		t.Fatalf("ClaimMail: %v", err)
	}
	if claim.CODPaid != 120 || claim.CODSender != "Seller" || p.Gold != 380 || p.Bag.Count("health-potion") != potions+3 {
		t.Fatalf("unexpected COD claim %+v gold=%d potions=%d", claim, p.Gold, p.Bag.Count("health-potion"))
	}
	if pay := CODPaymentMail(claim.CODPaid, p.Name); pay.Gold != 120 || pay.ItemID != "" {
		t.Fatalf("unexpected COD payment letter %+v", pay)
	}
}

func TestSendMailRejectsSelfAndRefundRestoresSender(t *testing.T) {
	p := newHardeningProfile(t, "Mailer")
	if _, err := p.SendMail("mailer", 10, -1, 0); err == nil {
		t.Fatal("mail to self must be rejected")
	}
	p.Gold = 200
	slot := -1
	for i := range BagSize {
		if st := p.Bag.Slot(i); !st.Empty() && st.Item == "health-potion" && !p.BagBound[i] {
			slot = i
			break
		}
	}
	if slot < 0 {
		t.Fatal("starter bag lacks health-potion")
	}
	potions := p.Bag.Count("health-potion")
	sent, err := p.SendMail("Friend", 30, slot, 0)
	if err != nil {
		t.Fatalf("SendMail: %v", err)
	}
	if sent.SenderName != "Mailer" || p.Gold != 200-30-MailPostageGold || p.Bag.Count("health-potion") != 0 {
		t.Fatalf("unexpected send state %+v gold=%d", sent, p.Gold)
	}
	p.RefundSentMail(sent)
	if p.Gold != 200 || p.Bag.Count("health-potion") != potions {
		t.Fatalf("refund must restore gold and item: gold=%d potions=%d", p.Gold, p.Bag.Count("health-potion"))
	}
}

func boundCountInBag(p *Profile, itemID string) (bound, unbound int) {
	for i := range BagSize {
		if st := p.Bag.Slot(i); !st.Empty() && st.Item == itemID {
			if p.BagBound[i] {
				bound += st.Count
			} else {
				unbound += st.Count
			}
		}
	}
	return bound, unbound
}

func TestBoPRewardsStaySoulboundThroughBagAndMail(t *testing.T) {
	p := newHardeningProfile(t, "BindKeeper")
	p.Economy.Mails = nil
	if err := p.AddBagItemStrict("aether-relic-blade", 1); err != nil {
		t.Fatalf("AddBagItemStrict: %v", err)
	}
	if b, u := boundCountInBag(p, "aether-relic-blade"); b != 1 || u != 0 {
		t.Fatalf("strict add must soulbind BoP legendary: bound=%d unbound=%d", b, u)
	}

	fillBagWithGear(t, p)
	if !p.AddBagItemOrMail("aether-relic-blade", 1, "星光祈愿", "补发") {
		t.Fatal("expected legendary to be mailed when the bag is full")
	}
	if len(p.Economy.Mails) != 1 || len(p.Economy.Mails[0].Attachments()) != 1 || !p.Economy.Mails[0].Attachments()[0].Bound {
		t.Fatalf("mailed BoP item must carry the bound flag, got %+v", p.Economy.Mails)
	}
	if _, err := p.Bag.RemoveAt(0, 1); err != nil {
		t.Fatalf("free a bag slot: %v", err)
	}
	if _, err := p.ClaimMail(0); err != nil {
		t.Fatalf("ClaimMail: %v", err)
	}
	if b, u := boundCountInBag(p, "aether-relic-blade"); b != 1 || u != 0 {
		t.Fatalf("claimed BoP item must stay soulbound: bound=%d unbound=%d", b, u)
	}
}

func TestAddBagItemOrMailSplitsLargeStacks(t *testing.T) {
	p := newHardeningProfile(t, "BigStack")
	p.Economy.Mails = nil
	fillBagWithGear(t, p)
	p.AddBagItemOrMail("aether-shard", maxMailItemCount+100, "测试", "碎片补发")
	_, items := attachmentCount(append(append([]MailRecord(nil), p.Economy.Mails...), p.Economy.MailOverflow...))
	if items != maxMailItemCount+100 || len(p.Economy.Mails) != 2 {
		t.Fatalf("expected the full quantity split across 2 letters, got %d items in %d letters", items, len(p.Economy.Mails))
	}
}

func TestRewardsOverflowToMailWhenBagAndBankFull(t *testing.T) {
	p := newHardeningProfile(t, "RewardOverflow")
	p.Economy.Mails = nil
	fillBagWithGear(t, p)
	p.Bank.Clear()
	for range BankSize {
		_, _ = p.Bank.Add("zenith-blade", 1)
	}
	p.Instance.WeeklyClears = DungeonVaultTarget
	if _, _, _, _, err := p.ClaimDungeonWeeklyVault(); err != nil {
		t.Fatalf("ClaimDungeonWeeklyVault: %v", err)
	}
	_, items := attachmentCount(p.Economy.Mails)
	if items != DungeonVaultShards+1 {
		t.Fatalf("vault rewards must be mailed when bag and bank are full, mailed %d items", items)
	}

	p.Economy.Mails = nil
	p.DailyRandomClaimed = false
	if _, _, shards, _ := p.GrantRandomDungeonBonus(0, false); shards > 0 {
		if _, items := attachmentCount(p.Economy.Mails); items != shards {
			t.Fatalf("random dungeon shards must be mailed when bag full: shards=%d mailed=%d", shards, items)
		}
	}
}

func TestWishRNGIsSeparateFromLootStreamAndInjectable(t *testing.T) {
	orig := wishSeedSource
	t.Cleanup(func() { wishSeedSource = orig })

	// Default source: the seed does not derive from the character name.
	a := newHardeningProfile(t, "SameName")
	b := newHardeningProfile(t, "SameName")
	a.Economy.Crystals, b.Economy.Crystals = 160, 160
	lootBefore := a.stream.State()
	if _, err := a.PullWish(1); err != nil {
		t.Fatalf("PullWish: %v", err)
	}
	if _, err := b.PullWish(1); err != nil {
		t.Fatalf("PullWish: %v", err)
	}
	if a.stream.State() != lootBefore {
		t.Fatal("wishes must not consume the name-seeded loot stream")
	}
	if a.wishStream.Seed() == b.wishStream.Seed() {
		t.Fatal("two characters with the same name must not share a wish RNG seed")
	}

	// Injected seed: deterministic pulls for tests.
	wishSeedSource = func() uint64 { return 42 }
	c := newHardeningProfile(t, "Alpha")
	d := newHardeningProfile(t, "Beta")
	c.Economy.Crystals, d.Economy.Crystals = 1600, 1600
	rc, err := c.PullWish(10)
	if err != nil {
		t.Fatalf("PullWish: %v", err)
	}
	rd, err := d.PullWish(10)
	if err != nil {
		t.Fatalf("PullWish: %v", err)
	}
	for i := range rc.Pulls {
		if rc.Pulls[i] != rd.Pulls[i] {
			t.Fatalf("injected seed must make pulls deterministic: %+v vs %+v", rc.Pulls, rd.Pulls)
		}
	}
}
