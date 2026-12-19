package sim

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// CrossRealmTraderDef describes one persistent Sanctuary / Cross-Realm trade partner.
type CrossRealmTraderDef struct {
	Name      string
	Realm     string
	Specialty string
	OfferItem string
	AltItem   string
}

// CrossRealmTraders lists 4 active cross-realm trading partners always available
// alongside live human peers in the room.
var CrossRealmTraders = [4]CrossRealmTraderDef{
	{Name: "铁砧", Realm: "风鸣群岛", Specialty: "强化碎片与矿石", OfferItem: "aether-shard", AltItem: "gem-ruby"},
	{Name: "白芷", Realm: "翡翠圣域", Specialty: "秘境合剂与药水", OfferItem: "elixir-fury", AltItem: "health-potion"},
	{Name: "岚雀", Realm: "龙脊雪域", Specialty: "团本大餐与卷轴", OfferItem: "feast-starlight", AltItem: "scroll-haste"},
	{Name: "星璃", Realm: "星陨之巅", Specialty: "附魔宝石与护盾剂", OfferItem: "gem-topaz", AltItem: "elixir-aegis"},
}

type tradeSessionState struct {
	active bool
	// requested marks a trade request to partnerPeer that the partner has not accepted yet; the session is not active until then.
	requested     bool
	partnerIdx    int            // 0..3 = CrossRealmTraders, -1 = live room human peer
	partnerPeer   netplay.PeerID // non-zero when trading with another live human peer
	partnerName   string
	partnerRealm  string
	myGold        uint32
	partnerGold   uint32
	myLocked      bool
	partnerLocked bool
	myItems       []protocol.TradeItemView
	partnerItems  []protocol.TradeItemView
}

// refusalNotice turns an error from a refused request into the notice the player sees: an error that already carries a coded notice (protocol.NoticeError, protocol.ReasonError) is sent as is; any other error becomes the domain's refused reason code with the error text as its detail, so the client always shows a localized refusal and never drops it.
func refusalNotice(domain string, refused uint8, err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if protocol.IsCodedNotice(msg) {
		return msg
	}
	return protocol.ReasonNotice(domain, refused, msg)
}

func (w *World) handleEconomyAction(p *playerState, arg uint8, ref uint16, ext *[]protocol.ExtField) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	p.profile.EnsureEconomyInitialized()
	var notice string
	switch {
	case arg == protocol.EconActPrevAH:
		p.soc.ahPage--
		w.markProfileDirty(p.peerID, protocol.Noticef("拍卖行翻页"))
		return

	case arg == protocol.EconActSearchAH:
		q := protocol.DefaultAuctionQuery()
		if ext != nil {
			if raw, ok := protocol.ExtGet(*ext, protocol.ExtTagAuctionQuery); ok {
				parsed, err := protocol.DecodeAuctionQuery(raw)
				if err != nil {
					w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainAuction, protocol.AuctionFailBadQuery))
					return
				}
				q = parsed
			}
		}
		p.soc.ahPage = int(q.Page)
		q.Page = 0
		p.ahQuery = &q
		w.markProfileDirty(p.peerID, "")
		return

	case arg < protocol.EconActPostBagBase+progression.BagSize || arg == protocol.EconActRefreshAH:
		// Shared server-wide Auction House (see SocialHub): buyout, bid, cancel, status, post and paging.
		w.handleAuctionAction(p, arg)
		return

	case arg >= protocol.EconActPayCODMailBase && arg < protocol.EconActPayCODMailBase+16,
		arg >= protocol.EconActClaimMailBase && arg < protocol.EconActClaimMailBase+16:
		payCOD := arg < protocol.EconActClaimMailBase
		base := protocol.EconActClaimMailBase
		if payCOD {
			base = protocol.EconActPayCODMailBase
		}
		idx, ok := resolveMailRef(p.profile, int(arg-base), ref)
		if !ok {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainMail, protocol.MailFailGone))
			return
		}
		m, err := p.profile.PrepareClaimMail(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainMail, protocol.MailFailRefused, err))
			return
		}
		if m.CODGold > 0 && !payCOD {
			// A plain claim never spends gold: paying Cash-on-Delivery needs the explicit pay action.
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainMail, protocol.MailFailCODNeedsPay, m.CODGold))
			return
		}
		if m.CODGold > 0 && m.SenderName != "" && !w.mailRoutable(m.SenderName) {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainMail, protocol.MailFailCODUnroutable))
			return
		}
		claim, err := p.profile.ClaimMail(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainMail, protocol.MailFailRefused, err))
			return
		}
		notice = mailClaimNotice(m)
		if claim.CODPaid > 0 && claim.CODSender != "" {
			notice = w.forwardCODPayment(p, claim, notice)
		}

	case arg >= protocol.EconActDeleteMailBase && arg < protocol.EconActDeleteMailBase+16:
		idx, ok := resolveMailRef(p.profile, int(arg-protocol.EconActDeleteMailBase), ref)
		if !ok {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainMail, protocol.MailFailGone))
			return
		}
		m, _ := p.profile.MailAt(idx)
		if err := p.profile.DeleteMail(idx); err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainMail, protocol.MailFailRefused, err))
			return
		}
		notice = protocol.Noticef("已删除该封邮件")
		if m.IsUnpaidPlayerCOD() {
			// Refused COD: the item goes back to the sender. A sender whose character no longer exists forfeits it; any other failure mails it back to the refuser.
			ret := progression.CODReturnMail(m, p.name)
			back := w.returnToSelfOnFailure(p.name, ret, "付费取件退回失败")
			err := w.deliverMailWith(m.SenderName, ret, mailDelivery{sender: p, force: true, onOffline: back})
			switch {
			case err == nil:
				notice = protocol.Noticef("已拒收付费取件，物品已退回寄件人")
			case errors.Is(err, errMailRecipientNotFound):
				notice = protocol.Noticef("已拒收付费取件（寄件人已不存在）")
			default:
				if p.profile.PushMail(progression.MailRecord{Sender: "跨服驿站", Subject: "付费取件退回失败", Body: "寄件人暂时无法接收退回的物品（" + err.Error() + "），物品已返还给你。", Items: slices.Clone(ret.Items)}) != nil {
					for _, it := range ret.Items {
						p.profile.AddBagItemOrMail(it.ItemID, int(it.Count), "跨服驿站", "付费取件退回失败")
					}
				}
				notice = protocol.Noticef("寄件人暂时无法接收退回的物品，物品已返还到你的邮箱")
			}
		}

	case arg == protocol.EconActClaimAllMail:
		n, g, c, ic := p.profile.ClaimAllMails()
		if n == 0 {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainMail, protocol.MailFailNothingToClaim))
			return
		}
		notice = protocol.Noticef("已领取 %d 封邮件：+%d 金 · +%d 结晶 · %d 件物品", n, g, c, ic)

	case arg >= protocol.EconActSendQuickMail0 && arg < protocol.EconActSendQuickMail0+4:
		idx := int(arg - protocol.EconActSendQuickMail0)
		tr := CrossRealmTraders[idx%len(CrossRealmTraders)]
		recipient := tr.Name + "-" + tr.Realm
		giftQty, err := p.profile.SendTraderQuickMail(recipient, tr.OfferItem, w.now())
		if err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainMail, protocol.MailFailRefused, err))
			return
		}
		notice = protocol.Noticef("已向 %s 寄出 %d 金（邮资 %d 金），对方已寄回谢信", recipient, progression.QuickMailGold, progression.MailPostageGold)
		if giftQty > 0 {
			notice = protocol.Noticef("已向 %s 寄出 %d 金（邮资 %d 金），对方回赠 %s ×%d", recipient, progression.QuickMailGold, progression.MailPostageGold, tr.OfferItem, giftQty)
		}

	case arg >= protocol.EconActExchangeBase && arg < protocol.EconActExchangeBase+10:
		msg, err := p.profile.ExchangeCurrency(int(arg - protocol.EconActExchangeBase))
		if err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainVendor, protocol.VendorFailRefused, err))
			return
		}
		notice = protocol.Noticef("兑换完成：%s", msg)

	case arg == protocol.EconActSpendCrystals160:
		res, err := p.profile.PullWish(1)
		if err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainVendor, protocol.VendorFailRefused, err))
			return
		}
		recordWishResult(p, res)
		notice = protocol.Noticef("星光单抽获得 %d★【%s】（保底 %d/%d）", res.BestStars, res.BestName, res.Pity5, data.Gacha().HardPity5)

	case arg == protocol.EconActSpendCrystals1600:
		res, err := p.profile.PullWish(10)
		if err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainVendor, protocol.VendorFailRefused, err))
			return
		}
		recordWishResult(p, res)
		notice = protocol.Noticef("星光十连获得最高 %d★【%s】（保底 %d/%d）", res.BestStars, res.BestName, res.Pity5, data.Gacha().HardPity5)

	default:
		return
	}
	// Auction, mail/COD settlement and crystal spending move value between characters or burn premium currency, so they are written at once rather than on the next flush interval.
	w.persistProfileSoon(p)
	w.markProfileDirty(p.peerID, notice)
}

// resolveMailRef finds the mailbox letter a mail action targets: by its stable ID when the command carries one (refusing when that letter is gone), otherwise by the legacy list index.
func resolveMailRef(prof *progression.Profile, idx int, ref uint16) (int, bool) {
	if ref != 0 {
		i := prof.MailIndexByID(ref)
		return i, i >= 0
	}
	_, ok := prof.MailAt(idx)
	return idx, ok
}

// mailRoutable reports, without store I/O, whether a letter to name can be accepted for delivery: the character is live somewhere on this hub, or there is a store to find it offline.
func (w *World) mailRoutable(name string) bool {
	key := mailKey(progression.StripLocalRealm(name))
	if key == "" {
		return false
	}
	if w.saves != nil {
		return true
	}
	if w.humanByName(progression.StripLocalRealm(name)) != nil {
		return true
	}
	c := w.courier()
	c.mu.Lock()
	defer c.mu.Unlock()
	_, online := c.owners[key]
	return online
}

// forwardCODPayment sends the COD proceeds of claim (already taken from p) to the seller, written atomically with p's snapshot. When the proceeds cannot be delivered the gold comes back to p: right away for an immediate failure, by letter when an offline delivery fails later.
func (w *World) forwardCODPayment(p *playerState, claim progression.MailClaim, notice string) string {
	pay := progression.CODPaymentMail(claim.CODPaid, p.name)
	seller, gold, claimant := claim.CODSender, claim.CODPaid, p.name
	c, env := w.courier(), w.mailEnv()
	onOffline := func(err error) {
		if err != nil {
			refund := progression.CODRefundMail(gold, seller, err.Error())
			c.returnLetter(claimant, refund, env, w.lostReturnAlert(claimant, refund))
		}
	}
	if err := w.deliverMailWith(seller, pay, mailDelivery{sender: p, force: true, onOffline: onOffline}); err != nil {
		p.profile.RefundCOD(gold)
		return protocol.JoinNotices(notice, protocol.Noticef("货款无法送达寄件人，已退回 %d 金", gold))
	}
	return notice
}

// mailClaimNotice words a claimed letter from what it carried: the Cash-on-Delivery price paid, gold, crystals and the number of items.
func mailClaimNotice(m progression.MailRecord) string {
	items := 0
	for _, it := range m.Attachments() {
		items += int(it.Count)
	}
	if m.CODGold > 0 {
		return protocol.Noticef("付费取件成功（-%d 金）：+%d 金 · +%d 星辉结晶 · %d 件物品", m.CODGold, m.Gold, m.Crystals, items)
	}
	return protocol.Noticef("已领取邮件附件：+%d 金 · +%d 星辉结晶 · %d 件物品", m.Gold, m.Crystals, items)
}

// mailRefundOnFailure returns the callback that mails the postage, gold and item of sent back to sender when its offline delivery to recipient fails.
func (w *World) mailRefundOnFailure(sender, recipient string, sent progression.MailRecord) func(error) {
	c, env := w.courier(), w.mailEnv()
	return func(err error) {
		if err != nil {
			refund := progression.SentMailRefund(sent, recipient, err.Error())
			c.returnLetter(sender, refund, env, w.lostReturnAlert(sender, refund))
		}
	}
}

// returnToSelfOnFailure returns the callback that mails letter's item back to owner when its offline delivery fails for any reason but a recipient that no longer exists (which forfeits it).
func (w *World) returnToSelfOnFailure(owner string, letter progression.MailRecord, subject string) func(error) {
	c, env := w.courier(), w.mailEnv()
	return func(err error) {
		if err == nil || errors.Is(err, errMailRecipientNotFound) {
			return
		}
		back := progression.MailRecord{Sender: "跨服驿站", Subject: subject, Body: "收件人暂时无法接收（" + err.Error() + "），物品已返还给你。", Gold: letter.Gold, Items: slices.Clone(letter.Attachments())}
		c.returnLetter(owner, back, env, w.lostReturnAlert(owner, back))
	}
}

// lostReturnAlert returns the callback that records an operator alert when a returned letter (a refund or a returned item) to owner could not be delivered after every retry, so the lost value can be restored by hand instead of vanishing silently. It runs on the courier goroutine and touches only the thread-safe LiveOpsHub.
func (w *World) lostReturnAlert(owner string, m progression.MailRecord) func(error) {
	ops := w.ensureOpsHub()
	return func(err error) {
		items := make([]string, 0, len(m.Attachments()))
		for _, it := range m.Attachments() {
			items = append(items, fmt.Sprintf("%s ×%d", it.ItemID, it.Count))
		}
		ops.RecordAntiCheatAlert(fmt.Sprintf("[邮件] 无法退回给 %s 的邮件（%s：%d 金 · %d 结晶 · %s）：%v", owner, m.Subject, m.Gold, m.Crystals, strings.Join(items, "、"), err))
	}
}

// auctionQueryOf returns p's Auction House search (every listing, newest first, when the player has not searched).
func auctionQueryOf(p *playerState) protocol.AuctionQuery {
	if p.ahQuery == nil {
		return protocol.DefaultAuctionQuery()
	}
	return *p.ahQuery
}

// auctionSearchPage returns p's current Auction House page under p's search, and the page count; it records the number of matches for the ExtTagAuctionResult field.
func (w *World) auctionSearchPage(p *playerState) ([]AuctionEntry, int) {
	rows, pages, total := w.social().AuctionSearch(p.profile, auctionQueryOf(p), p.soc.ahPage, w.describeAuctionItem)
	p.ahTotal = total
	return rows, pages
}

// describeAuctionItem resolves the catalog metadata the Auction House filters and sorts on: name, equipment slot, category, rarity tier and item level (item_meta.yaml).
func (w *World) describeAuctionItem(itemID string) AuctionItemInfo {
	info := AuctionItemInfo{Name: itemID}
	def, ok := w.bundle.Items.Item(itemID)
	if !ok {
		return info
	}
	if def.Name != "" {
		info.Name = def.Name
	}
	info.Slot = def.Equip
	switch {
	case def.Equip != "":
		info.Category = protocol.AuctionSlotGear
	case def.HasTag("consumable"):
		info.Category = protocol.AuctionSlotConsumable
	default:
		info.Category = protocol.AuctionSlotMaterial
	}
	info.Rarity = progression.ItemRarityTier(w.bundle, itemID)
	if m, ok := w.bundle.ItemMeta(itemID); ok {
		info.Level = uint8(min(255, max(0, m.ItemLevel)))
	}
	return info
}

// appendEconomyExt adds the economy fields of p's profile update: the Auction House search result (ExtTagAuctionResult) describing the page in EconomyView.Auctions.
func (w *World) appendEconomyExt(p *playerState, ext []protocol.ExtField) []protocol.ExtField {
	if p == nil || p.profile == nil {
		return ext
	}
	if details := mailDetails(p.profile.Economy.Mails); len(details) > 0 {
		ext = protocol.ExtSet(ext, protocol.ExtTagMailDetail, protocol.AppendMailDetails(nil, details))
	}
	if p.soc.ahPages == 0 {
		return ext
	}
	q := auctionQueryOf(p)
	q.Page = uint16(max(0, p.soc.ahPage))
	res := protocol.AuctionResult{Query: q, Pages: uint16(min(p.soc.ahPages, math.MaxUint16)), Total: uint16(min(p.ahTotal, math.MaxUint16))}
	return protocol.ExtSet(ext, protocol.ExtTagAuctionResult, protocol.AppendAuctionResult(nil, res))
}

// mailDetails is the ExtTagMailDetail entry of every visible letter (the first protocol.MaxMailItems): its expiry, whether it returns to a player sender, and its attachments past the first.
func mailDetails(mails []progression.MailRecord) []protocol.MailDetail {
	n := min(len(mails), protocol.MaxMailItems)
	out := make([]protocol.MailDetail, 0, n)
	for _, m := range mails[:n] {
		d := protocol.MailDetail{ID: m.ID}
		if exp := m.ExpiresAt(); !exp.IsZero() {
			d.ExpiresAt = uint32(min(max(exp.Unix(), 0), math.MaxUint32))
		}
		if !m.IsSystemMail() && !m.Returned {
			d.Flags |= protocol.MailFlagPlayer
		}
		if m.Returned {
			d.Flags |= protocol.MailFlagReturned
		}
		if items := m.Attachments(); len(items) > 1 {
			for _, it := range items[1:] {
				d.Extra = append(d.Extra, protocol.MailItemView{ItemID: it.ItemID, Count: it.Count, Bound: it.Bound})
			}
		}
		out = append(out, d)
	}
	return out
}

func (w *World) itemDisplayName(itemID string) string {
	if def, ok := w.bundle.Items.Item(itemID); ok && def.Name != "" {
		return def.Name
	}
	return itemID
}

func (w *World) recomputeTraderCounterOffer(p *playerState) {
	if p == nil || p.trade == nil || !p.trade.active || p.trade.partnerIdx < 0 {
		return
	}
	tr := CrossRealmTraders[p.trade.partnerIdx%len(CrossRealmTraders)]
	// The trader buys the player's items at the merchant buy-back price and sells its own stock at the market value (twice the buy-back), with no minimum quantity or gold floor, so no gold -> item -> gold (or item -> gold -> item) round trip can ever gain value.
	totalVal := int(p.trade.myGold)
	for _, it := range p.trade.myItems {
		totalVal += progression.ItemSellPrice(w.bundle, it.ItemID) * int(it.Count)
	}
	p.trade.partnerItems = nil
	p.trade.partnerGold = 0
	if totalVal <= 0 {
		// Show a friendly default preview offer so the trade table is immediately clear.
		p.trade.partnerItems = []protocol.TradeItemView{{BagSlot: 0, ItemID: tr.OfferItem, Count: 2}}
		p.trade.partnerLocked = false
		return
	}
	if p.trade.myGold > 0 && len(p.trade.myItems) == 0 {
		// Player offers Gold -> Trader counter-offers specialty items of fair value!
		unitVal := p.profile.ItemMarketValue(tr.OfferItem, 1)
		qty := min(10, totalVal/unitVal)
		if qty <= 0 {
			// Not enough gold for even one unit: no counter-offer, so the trade cannot be locked.
			return
		}
		p.trade.partnerItems = []protocol.TradeItemView{{BagSlot: 0, ItemID: tr.OfferItem, Count: uint16(qty)}}
		leftover := totalVal - qty*unitVal
		if leftover >= p.profile.ItemMarketValue(tr.AltItem, 1) {
			p.trade.partnerItems = append(p.trade.partnerItems, protocol.TradeItemView{BagSlot: 1, ItemID: tr.AltItem, Count: 1})
		}
	} else {
		// Player offers Bag items (+ optional Gold) -> Trader pays the buy-back value, swapping part of it for 1 specialty item when it covers the item's market value.
		itemVal := p.profile.ItemMarketValue(tr.OfferItem, 1)
		if totalVal > itemVal+10 {
			p.trade.partnerItems = []protocol.TradeItemView{{BagSlot: 0, ItemID: tr.OfferItem, Count: 1}}
			p.trade.partnerGold = uint32(totalVal - itemVal)
		} else {
			p.trade.partnerGold = uint32(totalVal)
		}
	}
}

func (w *World) handleTradeAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	p.profile.EnsureEconomyInitialized()
	var notice string

	switch {
	case arg < 8: // TradeActOpenPartnerBase..+7
		idx := int(arg - protocol.TradeActOpenPartnerBase)
		if idx < len(CrossRealmTraders) {
			tr := CrossRealmTraders[idx]
			w.cancelPeerTrade(p)
			p.trade = &tradeSessionState{
				active:       true,
				partnerIdx:   idx,
				partnerName:  tr.Name,
				partnerRealm: tr.Realm,
			}
			w.recomputeTraderCounterOffer(p)
			notice = protocol.Noticef("已向 %s-%s 发起面对面交易", tr.Name, tr.Realm)
		} else {
			// Open live peer trade with another human in the same room.
			var target *playerState
			otherIdx := idx - len(CrossRealmTraders)
			seen := 0
			for _, id := range w.sortedPeerIDs() {
				other := w.players[id]
				if other == nil || other.isBot || other.peerID == p.peerID || other.profile == nil {
					continue
				}
				if seen == otherIdx {
					target = other
					break
				}
				seen++
			}
			if target == nil {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoPlayers))
				return
			}
			var ok bool
			if notice, ok = w.openPeerTrade(p, target); !ok {
				w.markProfileDirty(p.peerID, notice)
				return
			}
		}

	case arg >= protocol.TradeActAddBagSlotBase && arg < protocol.TradeActAddBagSlotBase+progression.BagSize:
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoSession))
			return
		}
		bagSlot := uint8(arg - protocol.TradeActAddBagSlotBase)
		st := p.profile.Bag.Slot(int(bagSlot))
		if st.Empty() {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailEmptySlot))
			return
		}
		if p.profile.BagBound[bagSlot] {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailBoundItem))
			return
		}
		for _, ex := range p.trade.myItems {
			if ex.BagSlot == bagSlot {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailAlreadyOffered))
				return
			}
		}
		if len(p.trade.myItems) >= protocol.MaxTradeItems {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailOfferFull, protocol.MaxTradeItems))
			return
		}
		p.trade.myItems = append(p.trade.myItems, protocol.TradeItemView{
			BagSlot: bagSlot,
			ItemID:  st.Item,
			Count:   uint16(st.Count),
		})
		p.trade.myLocked = false
		p.trade.partnerLocked = false
		w.syncLivePeerTrade(p)
		w.recomputeTraderCounterOffer(p)
		notice = protocol.Noticef("已放入交易栏：%s ×%d", st.Item, st.Count)

	case arg >= protocol.TradeActRemoveOfferBase && arg < protocol.TradeActRemoveOfferBase+protocol.MaxTradeItems:
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoTrade))
			return
		}
		slot := int(arg - protocol.TradeActRemoveOfferBase)
		if slot < 0 || slot >= len(p.trade.myItems) {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoOfferSlot))
			return
		}
		p.trade.myItems = append(p.trade.myItems[:slot], p.trade.myItems[slot+1:]...)
		p.trade.myLocked = false
		p.trade.partnerLocked = false
		w.syncLivePeerTrade(p)
		w.recomputeTraderCounterOffer(p)
		notice = protocol.Noticef("已从交易栏移除该物品")

	case arg == protocol.TradeActAddGold50 || arg == protocol.TradeActAddGold200:
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoSession))
			return
		}
		delta := uint32(50)
		if arg == protocol.TradeActAddGold200 {
			delta = 200
		}
		if int(p.trade.myGold+delta) > p.profile.Gold {
			if p.profile.Gold <= int(p.trade.myGold) {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoGold))
				return
			}
			p.trade.myGold = uint32(p.profile.Gold)
		} else {
			p.trade.myGold += delta
		}
		p.trade.myLocked = false
		p.trade.partnerLocked = false
		w.syncLivePeerTrade(p)
		w.recomputeTraderCounterOffer(p)
		notice = protocol.Noticef("当前交易栏金币：%d 金", p.trade.myGold)

	case arg == protocol.TradeActClearGold:
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoTrade))
			return
		}
		p.trade.myGold = 0
		p.trade.myLocked = false
		p.trade.partnerLocked = false
		w.syncLivePeerTrade(p)
		w.recomputeTraderCounterOffer(p)
		notice = protocol.Noticef("已清空交易栏金币")

	case arg == protocol.TradeActLock:
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoTrade))
			return
		}
		if p.trade.myGold == 0 && len(p.trade.myItems) == 0 && p.trade.partnerGold == 0 && len(p.trade.partnerItems) == 0 {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailEmptyOffer))
			return
		}
		if p.trade.partnerIdx >= 0 && !p.trade.myLocked && p.trade.partnerGold == 0 && len(p.trade.partnerItems) == 0 {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailTraderDeclines))
			return
		}
		p.trade.myLocked = !p.trade.myLocked
		if p.trade.partnerIdx >= 0 {
			if p.trade.myLocked && (p.trade.myGold > 0 || len(p.trade.myItems) > 0) {
				p.trade.partnerLocked = true
				notice = protocol.Noticef("双方已锁定筹码，点击「确认交易」完成交换")
			} else {
				p.trade.partnerLocked = false
				notice = protocol.Noticef("已解锁交易筹码")
			}
		} else {
			w.syncLivePeerTrade(p)
			if p.trade.myLocked {
				notice = protocol.Noticef("你已锁定交易筹码，等待对方锁定")
			} else {
				notice = protocol.Noticef("已解锁交易筹码")
			}
		}

	case arg == protocol.TradeActConfirm:
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoTrade))
			return
		}
		if !p.trade.myLocked || !p.trade.partnerLocked {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNotLocked))
			return
		}
		if err := w.executeAtomicTrade(p); err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainTrade, protocol.TradeFailGeneric, err))
			return
		}
		return

	case arg == protocol.TradeActCancel:
		if p.trade != nil && p.trade.requested {
			if other := w.players[p.trade.partnerPeer]; other != nil {
				w.markProfileDirty(other.peerID, protocol.Noticef("%s 撤回了交易请求", p.name))
			}
			p.trade = nil
			w.markProfileDirty(p.peerID, protocol.Noticef("已撤回交易请求"))
			return
		}
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailNoTrade))
			return
		}
		if p.trade.partnerPeer != 0 {
			if other := w.players[p.trade.partnerPeer]; other != nil && other.trade != nil && other.trade.partnerPeer == p.peerID {
				other.trade = nil
				w.markProfileDirty(other.peerID, protocol.Noticef("%s 取消了交易", p.name))
			}
		}
		p.trade = nil
		notice = protocol.Noticef("已取消交易")

	default:
		return
	}
	w.markProfileDirty(p.peerID, notice)
}

// openPeerTrade handles p opening a trade with another live player. Opening is a request: the target accepts by opening a trade with p in turn (the trade panel or /trade <name>), and only then do both sessions start. A target already trading with someone else is refused and keeps its session. It returns the notice for p and whether the request or the trade went through.
func (w *World) openPeerTrade(p, target *playerState) (string, bool) {
	if w.social().Blocked(p.name, target.name) {
		return protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailBlocked, target.name), false
	}
	if reason := w.peerTradeBlock(p, target); reason != "" {
		return reason, false
	}
	if t := target.trade; t != nil && t.active {
		if t.partnerPeer == p.peerID && p.trade != nil && p.trade.active && p.trade.partnerPeer == target.peerID {
			return protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailAlreadyTrading, target.name), false
		}
		return protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailPartnerBusy, target.name), false
	}
	if t := target.trade; t != nil && t.requested && t.partnerPeer == p.peerID {
		// target asked p first: p's open accepts that request and starts both sessions.
		w.cancelPeerTrade(p)
		p.trade = &tradeSessionState{active: true, partnerIdx: -1, partnerPeer: target.peerID, partnerName: target.name, partnerRealm: progression.LocalRealmName}
		target.trade = &tradeSessionState{active: true, partnerIdx: -1, partnerPeer: p.peerID, partnerName: p.name, partnerRealm: progression.LocalRealmName}
		w.markProfileDirty(target.peerID, protocol.Noticef("%s 接受了你的交易请求，交易开始", p.name))
		return protocol.Noticef("已接受玩家 %s 的交易请求，交易开始", target.name), true
	}
	w.cancelPeerTrade(p)
	p.trade = &tradeSessionState{requested: true, partnerIdx: -1, partnerPeer: target.peerID, partnerName: target.name, partnerRealm: progression.LocalRealmName}
	w.markProfileDirty(target.peerID, protocol.Noticef("%s 请求与你交易：输入 /trade %s 或在交易面板选择对方即可接受", p.name, p.name))
	return protocol.Noticef("已向玩家 %s 发送交易请求，等待对方接受", target.name), true
}

// tradeMaxDistance is how far apart (meters, in 3D) two players may stand while they trade; a trade request or an open trade between players farther apart is refused or cancelled.
const tradeMaxDistance = 10.0

// peerTradeBlock returns why p and other cannot trade right now as a trade reason notice, or "": a trade needs both players alive, out of combat and within tradeMaxDistance of each other.
func (w *World) peerTradeBlock(p, other *playerState) string {
	switch {
	case p.isDead():
		return protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailSelfDead)
	case other.isDead():
		return protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailPartnerDead, other.name)
	case p.combatTicks > 0:
		return protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailSelfCombat)
	case other.combatTicks > 0:
		return protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailPartnerCombat, other.name)
	}
	dx, dy, dz := float64(p.x-other.x), float64(p.y-other.y), float64(p.z-other.z)
	if math.Sqrt(dx*dx+dy*dy+dz*dz) > tradeMaxDistance {
		return protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailTooFar, other.name, int(tradeMaxDistance))
	}
	return ""
}

// stepPeerTrades cancels every live trade (and pending trade request) between players that can no longer trade: a partner that disconnected or left the room, died, entered combat or moved beyond tradeMaxDistance. Nothing changes hands before both sides confirm, so a cancel never moves gold or items. It runs once per world tick.
func (w *World) stepPeerTrades() {
	for _, p := range w.humanPlayers {
		t := p.trade
		if t == nil || t.partnerPeer == 0 || (!t.active && !t.requested) {
			continue
		}
		other := w.players[t.partnerPeer]
		if other == nil || other.isBot || other.profile == nil {
			p.trade = nil
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailCancelled, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailPartnerLeft)))
			continue
		}
		reason := w.peerTradeBlock(p, other)
		if reason == "" {
			continue
		}
		if ot := other.trade; ot != nil && ot.partnerPeer == p.peerID {
			other.trade = nil
			w.markProfileDirty(other.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailCancelled, w.peerTradeBlock(other, p)))
		}
		p.trade = nil
		w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailCancelled, reason))
	}
}

// cancelPeerTrade ends p's current live trade (telling the partner) before p starts another one.
func (w *World) cancelPeerTrade(p *playerState) {
	if p.trade == nil || !p.trade.active || p.trade.partnerPeer == 0 {
		return
	}
	if other := w.players[p.trade.partnerPeer]; other != nil && other.trade != nil && other.trade.partnerPeer == p.peerID {
		other.trade = nil
		w.markProfileDirty(other.peerID, protocol.Noticef("%s 取消了交易", p.name))
	}
	p.trade = nil
}

func (w *World) syncLivePeerTrade(p *playerState) {
	if p == nil || p.trade == nil || p.trade.partnerPeer == 0 {
		return
	}
	other := w.players[p.trade.partnerPeer]
	if other == nil || other.trade == nil || other.trade.partnerPeer != p.peerID {
		return
	}
	other.trade.partnerGold = p.trade.myGold
	other.trade.partnerLocked = p.trade.myLocked
	other.trade.partnerItems = append([]protocol.TradeItemView(nil), p.trade.myItems...)
	if !p.trade.myLocked {
		other.trade.myLocked = false
		p.trade.partnerLocked = false
	}
	w.markProfileDirty(other.peerID, "")
}

// tradeItemQty lists the item quantities of one side of a trade.
func tradeItemQty(items []protocol.TradeItemView) []progression.ItemQty {
	out := make([]progression.ItemQty, len(items))
	for i, it := range items {
		out[i] = progression.ItemQty{ItemID: it.ItemID, Qty: int(it.Count)}
	}
	return out
}

func (w *World) executeAtomicTrade(p *playerState) error {
	tr := p.trade
	// Validate player's gold & items still exist and are unbound.
	if p.profile.Gold < int(tr.myGold) {
		return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailNoGold)
	}
	for _, it := range tr.myItems {
		st := p.profile.Bag.Slot(int(it.BagSlot))
		if st.Empty() || st.Item != it.ItemID || st.Count < int(it.Count) || p.profile.BagBound[it.BagSlot] {
			return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailItemsChanged)
		}
	}

	// Case 1: Live human peer-to-peer atomic trade!
	if tr.partnerPeer != 0 {
		other := w.players[tr.partnerPeer]
		if other == nil || other.profile == nil || other.trade == nil || other.trade.partnerPeer != p.peerID {
			p.trade = nil
			return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailPartnerLeft)
		}
		if other.profile.Gold < int(other.trade.myGold) {
			return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailPartnerNoGold)
		}
		for _, it := range other.trade.myItems {
			st := other.profile.Bag.Slot(int(it.BagSlot))
			if st.Empty() || st.Item != it.ItemID || st.Count < int(it.Count) || other.profile.BagBound[it.BagSlot] {
				return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailPartnerItemsChanged)
			}
		}
		// A trade whose result would carry either side past MaxGold is refused, never capped: capping would destroy gold one side handed over.
		if !p.profile.GoldFits(int(tr.myGold), int(other.trade.myGold)) {
			return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailGoldCap, progression.MaxGold)
		}
		if !other.profile.GoldFits(int(other.trade.myGold), int(tr.myGold)) {
			return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailPartnerGoldCap, progression.MaxGold)
		}
		if reason := w.peerTradeBlock(p, other); reason != "" {
			return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailCancelled, reason)
		}
		// Each side's incoming items must fit its bag (counting the stacks it hands over) or its mail queue, or the swap is refused before anything moves.
		if !p.profile.CanDeliverItems(tradeItemQty(other.trade.myItems), len(tr.myItems)) {
			return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailNoRoom)
		}
		if !other.profile.CanDeliverItems(tradeItemQty(tr.myItems), len(other.trade.myItems)) {
			return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailPartnerNoRoom)
		}
		// Remove both sides' items & transfer Gold.
		for _, it := range tr.myItems {
			_, _ = p.profile.Bag.RemoveAt(int(it.BagSlot), int(it.Count))
		}
		for _, it := range other.trade.myItems {
			_, _ = other.profile.Bag.RemoveAt(int(it.BagSlot), int(it.Count))
		}
		p.profile.Gold = p.profile.Gold - int(tr.myGold) + int(other.trade.myGold)
		other.profile.Gold = other.profile.Gold - int(other.trade.myGold) + int(tr.myGold)
		for _, it := range other.trade.myItems {
			p.profile.AddBagItemOrMail(it.ItemID, int(it.Count), other.name, "玩家交易物品补发")
		}
		for _, it := range tr.myItems {
			other.profile.AddBagItemOrMail(it.ItemID, int(it.Count), p.name, "玩家交易物品补发")
		}
		pName, oName := p.name, other.name
		p.trade = nil
		other.trade = nil
		// Both sides move value to each other: queue them as one group so the store writes both or neither.
		w.persistProfilesAtomic(p, other)
		w.markProfileDirty(p.peerID, protocol.Noticef("与玩家 %s 的交易已完成！", oName))
		w.markProfileDirty(other.peerID, protocol.Noticef("与玩家 %s 的交易已完成！", pName))
		return nil
	}

	// Case 2: Cross-Realm Sanctuary Trader atomic trade!
	if !p.profile.GoldFits(int(tr.myGold), int(tr.partnerGold)) {
		return protocol.ReasonError(protocol.ReasonDomainTrade, protocol.TradeFailGoldCap, progression.MaxGold)
	}
	for _, it := range tr.myItems {
		_, _ = p.profile.Bag.RemoveAt(int(it.BagSlot), int(it.Count))
	}
	p.profile.Gold = p.profile.Gold - int(tr.myGold) + int(tr.partnerGold)
	items := 0
	for _, it := range tr.partnerItems {
		p.profile.AddBagItemOrMail(it.ItemID, int(it.Count), tr.partnerName+"-"+tr.partnerRealm, "交易物品补发")
		items += int(it.Count)
	}
	partnerFull := tr.partnerName + "-" + tr.partnerRealm
	p.trade = nil
	w.persistProfileSoon(p)
	w.markProfileDirty(p.peerID, protocol.Noticef("与 %s 交易完成！获得：+%d 金 · %d 件物品", partnerFull, tr.partnerGold, items))
	return nil
}

func (w *World) buildEconomyView(p *playerState) *protocol.EconomyView {
	if p == nil || p.profile == nil {
		return nil
	}
	p.profile.EnsureEconomyInitialized()
	ec := p.profile.Economy
	auctions := w.buildAuctionViews(p)
	mails := make([]protocol.MailView, 0, min(len(ec.Mails), protocol.MaxMailItems))
	for i := range min(len(ec.Mails), protocol.MaxMailItems) {
		m := ec.Mails[i]
		v := protocol.MailView{
			ID:       m.ID,
			Sender:   m.Sender,
			Date:     m.Date,
			Subject:  m.Subject,
			Body:     m.Body,
			Gold:     m.Gold,
			Crystals: m.Crystals,
			CODGold:  m.CODGold,
			Read:     m.Read,
			Claimed:  m.Claimed,
		}
		// The first attachment travels in the legacy fields older clients read; the rest go in ExtTagMailDetail.
		if items := m.Attachments(); len(items) > 0 {
			v.ItemID, v.ItemCount = items[0].ItemID, items[0].Count
		}
		mails = append(mails, v)
	}
	var tv *protocol.TradeView
	if p.trade != nil && p.trade.active {
		tv = &protocol.TradeView{
			PartnerName:   p.trade.partnerName,
			PartnerRealm:  p.trade.partnerRealm,
			MyGold:        p.trade.myGold,
			PartnerGold:   p.trade.partnerGold,
			MyLocked:      p.trade.myLocked,
			PartnerLocked: p.trade.partnerLocked,
			MyItems:       append([]protocol.TradeItemView(nil), p.trade.myItems...),
			PartnerItems:  append([]protocol.TradeItemView(nil), p.trade.partnerItems...),
		}
	}
	return &protocol.EconomyView{
		Crystals: uint32(max(0, ec.Crystals)),
		Valor:    uint32(max(0, ec.Valor)),
		Honor:    uint32(max(0, ec.Honor)),
		Auctions: auctions,
		Mails:    mails,
		Trade:    tv,
		Wish: &protocol.WishView{
			Seq:   p.wishSeq,
			Pity5: min(ec.WishPity5, protocol.MaxWishPity5),
			Pity4: min(ec.WishPity4, protocol.MaxWishPity4),
			Pulls: append([]protocol.WishPullView(nil), p.lastWish...),
		},
	}
}

// recordWishResult keeps the authoritative pull results for the profile view, so the client displays exactly what the server rolled.
func recordWishResult(p *playerState, res progression.WishResult) {
	pulls := make([]protocol.WishPullView, 0, min(len(res.Pulls), protocol.MaxWishPulls))
	for i := range min(len(res.Pulls), protocol.MaxWishPulls) {
		pl := res.Pulls[i]
		pulls = append(pulls, protocol.WishPullView{Stars: pl.Stars, ItemID: pl.ItemID, Qty: uint16(min(max(pl.Qty, 0), 0xffff))})
	}
	p.lastWish = pulls
	p.wishSeq++
}
