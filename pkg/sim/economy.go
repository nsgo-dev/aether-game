package sim

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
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
	{Name: "莫娜", Realm: "星陨之巅", Specialty: "附魔宝石与护盾剂", OfferItem: "gem-topaz", AltItem: "elixir-aegis"},
}

type tradeSessionState struct {
	active        bool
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

func (w *World) handleEconomyAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	p.profile.EnsureEconomyInitialized()
	var notice string
	switch {
	case arg < 16: // EconActBuyoutBase..+15
		rec, err := p.profile.BuyoutAuction(int(arg - protocol.EconActBuyoutBase))
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("一口价成交：%s ×%d（-%d 金，物品已寄至邮箱）", w.itemDisplayName(rec.ItemID), rec.Count, rec.Buyout)

	case arg >= protocol.EconActBidBase && arg < protocol.EconActBidBase+16:
		rec, won, err := p.profile.BidAuction(int(arg - protocol.EconActBidBase))
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		if won {
			notice = fmt.Sprintf("竞价达成一口价：%s ×%d 已寄至邮箱", w.itemDisplayName(rec.ItemID), rec.Count)
		} else {
			notice = fmt.Sprintf("出价领先：%s 当前竞价 %d 金", w.itemDisplayName(rec.ItemID), rec.Bid)
		}

	case arg >= protocol.EconActCancelAHBase && arg < protocol.EconActCancelAHBase+16:
		rec, err := p.profile.CancelAuction(int(arg - protocol.EconActCancelAHBase))
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("已下架 %s ×%d，原物品已退回邮箱", w.itemDisplayName(rec.ItemID), rec.Count)

	case arg >= protocol.EconActSettleAHBase && arg < protocol.EconActSettleAHBase+16:
		rec, netGold, err := p.profile.SettlePlayerAuction(int(arg - protocol.EconActSettleAHBase))
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("拍卖行收购商成交：%s ×%d 售出，实得 %d 金已寄至邮箱", w.itemDisplayName(rec.ItemID), rec.Count, netGold)

	case arg >= protocol.EconActPostBagBase && arg < protocol.EconActPostBagBase+progression.BagSize:
		bagSlot := int(arg - protocol.EconActPostBagBase)
		rec, err := p.profile.PostAuctionFromBag(bagSlot)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("上架拍卖行：%s ×%d（一口价 %d 金）", w.itemDisplayName(rec.ItemID), rec.Count, rec.Buyout)

	case arg >= protocol.EconActClaimMailBase && arg < protocol.EconActClaimMailBase+16:
		idx := int(arg - protocol.EconActClaimMailBase)
		m, err := p.profile.PrepareClaimMail(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		// Forward COD proceeds to the sending player first; the claim below cannot fail after PrepareClaimMail succeeded.
		if m.CODGold > 0 && m.SenderName != "" {
			if err := w.deliverMail(m.SenderName, progression.CODPaymentMail(m.CODGold, p.name), false); err != nil {
				w.markProfileDirty(p.peerID, "付费取件失败：货款无法送达寄件人（"+err.Error()+"）")
				return
			}
		}
		claim, err := p.profile.ClaimMail(idx)
		if err != nil {
			w.ensureOpsHub().RecordAntiCheatAlert(fmt.Sprintf("[邮件系统] %s 付费取件结算后领取失败: %v", p.name, err))
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = claim.Notice

	case arg >= protocol.EconActDeleteMailBase && arg < protocol.EconActDeleteMailBase+16:
		idx := int(arg - protocol.EconActDeleteMailBase)
		returned := false
		if m, ok := p.profile.MailAt(idx); ok && m.IsUnpaidPlayerCOD() {
			// Refused COD: the item goes back to the sender. A sender whose character no longer exists forfeits it.
			err := w.deliverMail(m.SenderName, progression.CODReturnMail(m, p.name), false)
			if err != nil && !errors.Is(err, errMailRecipientNotFound) {
				w.markProfileDirty(p.peerID, "退回付费取件失败："+err.Error())
				return
			}
			returned = err == nil
		}
		if err := p.profile.DeleteMail(idx); err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = "已删除该封邮件"
		if returned {
			notice = "已拒收付费取件，物品已退回寄件人"
		}

	case arg == protocol.EconActClaimAllMail:
		n, g, c, ic := p.profile.ClaimAllMails()
		if n == 0 {
			w.markProfileDirty(p.peerID, "暂无可一键领取的非付费附件邮件")
			return
		}
		notice = fmt.Sprintf("已领取 %d 封邮件：+%d 金 · +%d 结晶 · %d 件物品", n, g, c, ic)

	case arg >= protocol.EconActSendQuickMail0 && arg < protocol.EconActSendQuickMail0+4:
		idx := int(arg - protocol.EconActSendQuickMail0)
		tr := CrossRealmTraders[idx%len(CrossRealmTraders)]
		recipient := tr.Name + "-" + tr.Realm
		giftQty, err := p.profile.SendTraderQuickMail(recipient, tr.OfferItem, time.Now())
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("已向 %s 寄出 %d 金（邮资 %d 金），对方已寄回谢信", recipient, progression.QuickMailGold, progression.MailPostageGold)
		if giftQty > 0 {
			notice = fmt.Sprintf("已向 %s 寄出 %d 金（邮资 %d 金），对方回赠 %s ×%d", recipient, progression.QuickMailGold, progression.MailPostageGold, w.itemDisplayName(tr.OfferItem), giftQty)
		}

	case arg >= protocol.EconActExchangeBase && arg < protocol.EconActExchangeBase+10:
		msg, err := p.profile.ExchangeCurrency(int(arg - protocol.EconActExchangeBase))
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = msg

	case arg == protocol.EconActSpendCrystals160:
		res, err := p.profile.PullWish(1)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		recordWishResult(p, res)
		notice = fmt.Sprintf("星光单抽获得 %d★【%s】（保底 %d/90）", res.BestStars, res.BestName, res.Pity5)

	case arg == protocol.EconActSpendCrystals1600:
		res, err := p.profile.PullWish(10)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		recordWishResult(p, res)
		notice = fmt.Sprintf("星光十连获得最高 %d★【%s】（保底 %d/90）", res.BestStars, res.BestName, res.Pity5)

	case arg == protocol.EconActRefreshAH:
		restocked, err := p.profile.RefreshAuctionMarket()
		if err != nil {
			w.markProfileDirty(p.peerID, "刷新拍卖行失败："+err.Error())
			return
		}
		notice = "已刷新拍卖行：NPC 货架今日已补货"
		if !restocked {
			notice = "拍卖行 NPC 货架每日 UTC 0 点补货一次，今日已售出的拍品不会再补"
		}

	default:
		return
	}
	// Auction, mail/COD settlement and crystal spending move value between characters or burn premium currency, so they are written at once rather than on the next flush interval.
	w.persistProfileSoon(p)
	w.markProfileDirty(p.peerID, notice)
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
	totalVal := int(p.trade.myGold)
	for _, it := range p.trade.myItems {
		totalVal += p.profile.ItemMarketValue(it.ItemID, int(it.Count))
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
		unitVal := max(15, p.profile.ItemMarketValue(tr.OfferItem, 1))
		qty := max(1, min(10, totalVal/unitVal))
		p.trade.partnerItems = []protocol.TradeItemView{{BagSlot: 0, ItemID: tr.OfferItem, Count: uint16(qty)}}
		leftover := totalVal - qty*unitVal
		if leftover >= 12 {
			p.trade.partnerItems = append(p.trade.partnerItems, protocol.TradeItemView{BagSlot: 1, ItemID: tr.AltItem, Count: 1})
		}
	} else {
		// Player offers Bag items (+ optional Gold) -> Trader offers fair Gold + 1 specialty item!
		itemVal := max(12, p.profile.ItemMarketValue(tr.OfferItem, 1))
		if totalVal > itemVal+10 {
			p.trade.partnerItems = []protocol.TradeItemView{{BagSlot: 0, ItemID: tr.OfferItem, Count: 1}}
			p.trade.partnerGold = uint32(max(10, totalVal-itemVal))
		} else {
			p.trade.partnerGold = uint32(max(15, totalVal))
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
			p.trade = &tradeSessionState{
				active:       true,
				partnerIdx:   idx,
				partnerName:  tr.Name,
				partnerRealm: tr.Realm,
			}
			w.recomputeTraderCounterOffer(p)
			notice = fmt.Sprintf("已向 %s-%s 发起面对面交易", tr.Name, tr.Realm)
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
				w.markProfileDirty(p.peerID, "当前房间没有其他在线玩家可交易")
				return
			}
			p.trade = &tradeSessionState{
				active:       true,
				partnerIdx:   -1,
				partnerPeer:  target.peerID,
				partnerName:  target.name,
				partnerRealm: progression.LocalRealmName,
			}
			target.trade = &tradeSessionState{
				active:       true,
				partnerIdx:   -1,
				partnerPeer:  p.peerID,
				partnerName:  p.name,
				partnerRealm: progression.LocalRealmName,
			}
			w.markProfileDirty(target.peerID, fmt.Sprintf("%s 向你发起了玩家交易", p.name))
			notice = fmt.Sprintf("已向玩家 %s 发起面对面交易", target.name)
		}

	case arg >= protocol.TradeActAddBagSlotBase && arg < protocol.TradeActAddBagSlotBase+progression.BagSize:
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, "请先选择交易对象")
			return
		}
		bagSlot := uint8(arg - protocol.TradeActAddBagSlotBase)
		st := p.profile.Bag.Slot(int(bagSlot))
		if st.Empty() {
			return
		}
		if p.profile.BagBound[bagSlot] {
			w.markProfileDirty(p.peerID, "已绑定物品无法交易")
			return
		}
		for _, ex := range p.trade.myItems {
			if ex.BagSlot == bagSlot {
				w.markProfileDirty(p.peerID, "该物品已在交易栏中")
				return
			}
		}
		if len(p.trade.myItems) >= protocol.MaxTradeItems {
			w.markProfileDirty(p.peerID, "交易栏最多放置 4 件物品")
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
		notice = fmt.Sprintf("已放入交易栏：%s ×%d", w.itemDisplayName(st.Item), st.Count)

	case arg >= protocol.TradeActRemoveOfferBase && arg < protocol.TradeActRemoveOfferBase+protocol.MaxTradeItems:
		if p.trade == nil || !p.trade.active {
			return
		}
		slot := int(arg - protocol.TradeActRemoveOfferBase)
		if slot < 0 || slot >= len(p.trade.myItems) {
			return
		}
		p.trade.myItems = append(p.trade.myItems[:slot], p.trade.myItems[slot+1:]...)
		p.trade.myLocked = false
		p.trade.partnerLocked = false
		w.syncLivePeerTrade(p)
		w.recomputeTraderCounterOffer(p)
		notice = "已从交易栏移除该物品"

	case arg == protocol.TradeActAddGold50 || arg == protocol.TradeActAddGold200:
		if p.trade == nil || !p.trade.active {
			w.markProfileDirty(p.peerID, "请先选择交易对象")
			return
		}
		delta := uint32(50)
		if arg == protocol.TradeActAddGold200 {
			delta = 200
		}
		if int(p.trade.myGold+delta) > p.profile.Gold {
			if p.profile.Gold <= int(p.trade.myGold) {
				w.markProfileDirty(p.peerID, "金币不足，无法继续追加交易金币")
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
		notice = fmt.Sprintf("当前交易栏金币：%d 金", p.trade.myGold)

	case arg == protocol.TradeActClearGold:
		if p.trade == nil || !p.trade.active {
			return
		}
		p.trade.myGold = 0
		p.trade.myLocked = false
		p.trade.partnerLocked = false
		w.syncLivePeerTrade(p)
		w.recomputeTraderCounterOffer(p)
		notice = "已清空交易栏金币"

	case arg == protocol.TradeActLock:
		if p.trade == nil || !p.trade.active {
			return
		}
		if p.trade.myGold == 0 && len(p.trade.myItems) == 0 && p.trade.partnerGold == 0 && len(p.trade.partnerItems) == 0 {
			w.markProfileDirty(p.peerID, "请先放入交易物品或金币")
			return
		}
		p.trade.myLocked = !p.trade.myLocked
		if p.trade.partnerIdx >= 0 {
			if p.trade.myLocked && (p.trade.myGold > 0 || len(p.trade.myItems) > 0) {
				p.trade.partnerLocked = true
				notice = "双方已锁定筹码，点击「确认交易」完成交换"
			} else {
				p.trade.partnerLocked = false
				notice = "已解锁交易筹码"
			}
		} else {
			w.syncLivePeerTrade(p)
			if p.trade.myLocked {
				notice = "你已锁定交易筹码，等待对方锁定"
			} else {
				notice = "已解锁交易筹码"
			}
		}

	case arg == protocol.TradeActConfirm:
		if p.trade == nil || !p.trade.active {
			return
		}
		if !p.trade.myLocked || !p.trade.partnerLocked {
			w.markProfileDirty(p.peerID, "需双方均锁定筹码后才能确认交易")
			return
		}
		if err := w.executeAtomicTrade(p); err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		return

	case arg == protocol.TradeActCancel:
		if p.trade == nil || !p.trade.active {
			return
		}
		if p.trade.partnerPeer != 0 {
			if other := w.players[p.trade.partnerPeer]; other != nil && other.trade != nil && other.trade.partnerPeer == p.peerID {
				other.trade = nil
				w.markProfileDirty(other.peerID, fmt.Sprintf("%s 取消了交易", p.name))
			}
		}
		p.trade = nil
		notice = "已取消交易"

	default:
		return
	}
	w.markProfileDirty(p.peerID, notice)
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

func (w *World) executeAtomicTrade(p *playerState) error {
	tr := p.trade
	// Validate player's gold & items still exist and are unbound.
	if p.profile.Gold < int(tr.myGold) {
		return fmt.Errorf("金币不足，交易已中止")
	}
	for _, it := range tr.myItems {
		st := p.profile.Bag.Slot(int(it.BagSlot))
		if st.Empty() || st.Item != it.ItemID || st.Count < int(it.Count) || p.profile.BagBound[it.BagSlot] {
			return fmt.Errorf("交易物品状态已变化，请重新放入")
		}
	}

	// Case 1: Live human peer-to-peer atomic trade!
	if tr.partnerPeer != 0 {
		other := w.players[tr.partnerPeer]
		if other == nil || other.profile == nil || other.trade == nil || other.trade.partnerPeer != p.peerID {
			p.trade = nil
			return fmt.Errorf("对方已离开，交易取消")
		}
		if other.profile.Gold < int(other.trade.myGold) {
			return fmt.Errorf("对方金币不足，交易已中止")
		}
		for _, it := range other.trade.myItems {
			st := other.profile.Bag.Slot(int(it.BagSlot))
			if st.Empty() || st.Item != it.ItemID || st.Count < int(it.Count) || other.profile.BagBound[it.BagSlot] {
				return fmt.Errorf("对方交易物品状态已变化，交易已中止")
			}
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
		w.persistProfileSoon(p)
		w.persistProfileSoon(other)
		w.markProfileDirty(p.peerID, fmt.Sprintf("与玩家 %s 的交易已完成！", oName))
		w.markProfileDirty(other.peerID, fmt.Sprintf("与玩家 %s 的交易已完成！", pName))
		return nil
	}

	// Case 2: Cross-Realm Sanctuary Trader atomic trade!
	for _, it := range tr.myItems {
		_, _ = p.profile.Bag.RemoveAt(int(it.BagSlot), int(it.Count))
	}
	p.profile.Gold = p.profile.Gold - int(tr.myGold) + int(tr.partnerGold)
	var gained []string
	if tr.partnerGold > 0 {
		gained = append(gained, fmt.Sprintf("+%d 金", tr.partnerGold))
	}
	for _, it := range tr.partnerItems {
		p.profile.AddBagItemOrMail(it.ItemID, int(it.Count), tr.partnerName+"-"+tr.partnerRealm, "交易物品补发")
		gained = append(gained, fmt.Sprintf("%s ×%d", w.itemDisplayName(it.ItemID), it.Count))
	}
	partnerFull := tr.partnerName + "-" + tr.partnerRealm
	p.trade = nil
	w.persistProfileSoon(p)
	w.markProfileDirty(p.peerID, fmt.Sprintf("与 %s 交易完成！获得：%s", partnerFull, strings.Join(gained, " · ")))
	return nil
}

func (w *World) buildEconomyView(p *playerState) *protocol.EconomyView {
	if p == nil || p.profile == nil {
		return nil
	}
	p.profile.EnsureEconomyInitialized()
	ec := p.profile.Economy
	auctions := make([]protocol.AuctionListingView, 0, min(len(ec.Auctions), protocol.MaxAuctionListings))
	for i := range min(len(ec.Auctions), protocol.MaxAuctionListings) {
		a := ec.Auctions[i]
		auctions = append(auctions, protocol.AuctionListingView{
			ID:            a.ID,
			ItemID:        a.ItemID,
			Count:         a.Count,
			Seller:        a.Seller,
			Realm:         a.Realm,
			Bid:           a.Bid,
			Buyout:        a.Buyout,
			HighestBidder: a.HighestBidder,
			HoursLeft:     a.HoursLeft,
			IsMine:        a.IsMine,
		})
	}
	mails := make([]protocol.MailView, 0, min(len(ec.Mails), protocol.MaxMailItems))
	for i := range min(len(ec.Mails), protocol.MaxMailItems) {
		m := ec.Mails[i]
		mails = append(mails, protocol.MailView{
			ID:        m.ID,
			Sender:    m.Sender,
			Date:      m.Date,
			Subject:   m.Subject,
			Body:      m.Body,
			Gold:      m.Gold,
			Crystals:  m.Crystals,
			ItemID:    m.ItemID,
			ItemCount: m.ItemCount,
			CODGold:   m.CODGold,
			Read:      m.Read,
			Claimed:   m.Claimed,
		})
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
			Pity5: min(ec.WishPity5, 90),
			Pity4: min(ec.WishPity4, 10),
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
