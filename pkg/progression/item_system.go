package progression

import (
	"fmt"
	"sort"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/nsgo-game/pkg/inventory"
	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

const (
	// BankSize is the capacity of a character's personal Warehouse / Bank (8x6 grid).
	BankSize = 48

	// Item binding rules matching classic MMO BoP / BoE / Account-Bound semantics.
	BindNone     uint8 = 0 // 可交易 / 无绑定
	BindOnPickup uint8 = 1 // 拾取绑定 (BoP)
	BindOnEquip  uint8 = 2 // 装备后绑定 (BoE)
	BindAccount  uint8 = 3 // 账号绑定 (BoA)
)

// ItemBindKind returns the binding rule item_meta.yaml gives itemID (data.Bundle.ItemBindRule).
func ItemBindKind(bundle *data.Bundle, itemID string) uint8 {
	if bundle == nil || itemID == "" {
		return BindNone
	}
	if _, ok := bundle.Items.Item(itemID); !ok {
		return BindNone
	}
	switch bundle.ItemBindRule(itemID) {
	case data.BindPickup:
		return BindOnPickup
	case data.BindEquip:
		return BindOnEquip
	case data.BindAccount:
		return BindAccount
	}
	return BindNone
}

// ItemBindLabel returns the localized Chinese binding status string for UI tooltips and badges.
func ItemBindLabel(kind uint8, soulbound bool) string {
	if soulbound {
		return "已灵魂绑定"
	}
	switch kind {
	case BindOnPickup:
		return "拾取绑定"
	case BindOnEquip:
		return "装备后绑定"
	case BindAccount:
		return "账号绑定"
	default:
		return "可交易"
	}
}

// ItemRarityTier returns a 0..4 rarity tier (common..legendary) for loot drops and UI beams.
func ItemRarityTier(bundle *data.Bundle, itemID string) uint8 {
	if bundle == nil {
		return 0
	}
	def, ok := bundle.Items.Item(itemID)
	if !ok {
		return 0
	}
	return uint8(rarityRank(def))
}

// ItemFlagsForSlot packs soulbound bit (bit 0) and canonical BindKind (bits 1..2) into uint8.
func (p *Profile) ItemFlagsForSlot(itemID string, soulbound bool) uint8 {
	kind := ItemBindKind(p.bundle, itemID)
	var flags uint8
	if soulbound || kind == BindOnPickup || kind == BindAccount {
		flags |= 1 << 0
	}
	flags |= (kind & 0x03) << 1
	return flags
}

// UnpackItemFlags extracts soulbound and BindKind from BagItemView.Flags.
func UnpackItemFlags(flags uint8) (soulbound bool, kind uint8) {
	return flags&1 != 0, (flags >> 1) & 0x03
}

// effectiveSoulbound reports the bind state a new copy of itemID takes: BoP items are always soulbound, and account-bound items too, since this game has no transfer between an account's characters (they can never be traded, mailed or auctioned).
func (p *Profile) effectiveSoulbound(itemID string, soulbound bool) bool {
	kind := ItemBindKind(p.bundle, itemID)
	return soulbound || kind == BindOnPickup || kind == BindAccount
}

// boundRoom returns how many more of itemID with the given soulbound state dst can hold. Only stacks that share that exact bind state count, so a bound copy never merges into a tradable stack and vice versa.
func (p *Profile) boundRoom(dst *inventory.Container, bound *[BagSize]bool, itemID string, soulbound bool) int {
	if dst == nil {
		return 0
	}
	def, ok := p.bundle.Items.Item(itemID)
	if !ok {
		return 0
	}
	soulbound = p.effectiveSoulbound(itemID, soulbound)
	maxStack := def.EffectiveMaxStack()
	n := 0
	for i := range dst.Len() {
		st := dst.Slot(i)
		switch {
		case st.Empty():
			n += maxStack
		case st.Item == itemID && bound[i] == soulbound && st.Count < maxStack:
			n += maxStack - st.Count
		}
	}
	return n
}

// placeInSlot puts n of itemID into dst slot i (empty, or holding the same item with room) through a one-slot scratch container, because inventory.Container.Add cannot target a slot or skip stacks (https://github.com/nsgo-dev/nsgo-game/issues/3910).
func (p *Profile) placeInSlot(dst *inventory.Container, i int, itemID string, n int) error {
	scratch, err := inventory.NewContainer(p.bundle.Items, 1)
	if err != nil {
		return err
	}
	if err := scratch.AddAll(itemID, n); err != nil {
		return err
	}
	return scratch.SplitTo(0, dst, i, n)
}

// addIntoContainer inserts up to count of itemID into dst while tracking per-slot soulbound state. It only tops up stacks with the identical bind state, then fills empty slots, so bound and unbound copies never share a stack. It returns how many fit.
func (p *Profile) addIntoContainer(dst *inventory.Container, bound *[BagSize]bool, itemID string, count int, soulbound bool) (added int, err error) {
	if dst == nil || count <= 0 {
		return 0, nil
	}
	def, ok := p.bundle.Items.Item(itemID)
	if !ok {
		return 0, fmt.Errorf("progression: unknown item %q", itemID)
	}
	soulbound = p.effectiveSoulbound(itemID, soulbound)
	maxStack := def.EffectiveMaxStack()
	rem := count
	if maxStack > 1 {
		for i := range dst.Len() {
			if rem <= 0 {
				break
			}
			st := dst.Slot(i)
			if st.Empty() || st.Item != itemID || bound[i] != soulbound || st.Count >= maxStack {
				continue
			}
			n := min(rem, maxStack-st.Count)
			if err := p.placeInSlot(dst, i, itemID, n); err != nil {
				return count - rem, err
			}
			rem -= n
		}
	}
	for i := range dst.Len() {
		if rem <= 0 {
			break
		}
		if !dst.Slot(i).Empty() {
			continue
		}
		n := min(rem, maxStack)
		if err := p.placeInSlot(dst, i, itemID, n); err != nil {
			return count - rem, err
		}
		bound[i] = soulbound
		rem -= n
	}
	return count - rem, nil
}

// AddItemWithBind adds count of itemID to Bag (preserving BoP / forceBound binding).
// Any overflow when Bag is full is automatically stored in Warehouse (Bank).
func (p *Profile) AddItemWithBind(itemID string, count int, forceBound bool) (addedBag, addedBank int, err error) {
	if count <= 0 {
		return 0, 0, nil
	}
	soulbound := forceBound || ItemBindKind(p.bundle, itemID) == BindOnPickup
	addedBag, err = p.addIntoContainer(p.Bag, &p.BagBound, itemID, count, soulbound)
	if err != nil {
		return 0, 0, err
	}
	rem := count - addedBag
	if rem > 0 && p.Bank != nil {
		addedBank, err = p.addIntoContainer(p.Bank, &p.BankBound, itemID, rem, soulbound)
		if err != nil {
			return addedBag, 0, err
		}
	}
	return addedBag, addedBank, nil
}

// splitContainerSlot splits the stack at slotIdx in half into the first empty slot of c.
func (p *Profile) splitContainerSlot(c *inventory.Container, bound *[BagSize]bool, slotIdx int) (dstSlot int, splitCount int, err error) {
	if c == nil || slotIdx < 0 || slotIdx >= c.Len() {
		return -1, 0, fmt.Errorf("progression: invalid slot %d", slotIdx)
	}
	st := c.Slot(slotIdx)
	if st.Empty() {
		return -1, 0, fmt.Errorf("progression: slot %d is empty", slotIdx)
	}
	if st.Count < 2 {
		return -1, 0, fmt.Errorf("progression: stack count %d cannot be split", st.Count)
	}
	emptyIdx := -1
	for i := range c.Len() {
		if c.Slot(i).Empty() {
			emptyIdx = i
			break
		}
	}
	if emptyIdx < 0 {
		return -1, 0, fmt.Errorf("progression: no empty slot available for split")
	}
	half := st.Count / 2
	if err := c.Split(slotIdx, emptyIdx, half); err != nil {
		return -1, 0, err
	}
	bound[emptyIdx] = bound[slotIdx]
	return emptyIdx, half, nil
}

// SplitBagSlot splits a stackable bag item at bagSlot in half into the first empty bag slot.
func (p *Profile) SplitBagSlot(bagSlot int) (dstSlot int, splitCount int, err error) {
	return p.splitContainerSlot(p.Bag, &p.BagBound, bagSlot)
}

// SplitBankSlot splits a stackable warehouse item at bankSlot in half into the first empty bank slot.
func (p *Profile) SplitBankSlot(bankSlot int) (dstSlot int, splitCount int, err error) {
	return p.splitContainerSlot(p.Bank, &p.BankBound, bankSlot)
}

// transferSlot moves an item stack from src[srcSlot] into dst (auto-stacking and preserving bound flags).
func (p *Profile) transferSlot(src *inventory.Container, srcBound *[BagSize]bool, srcSlot int, dst *inventory.Container, dstBound *[BagSize]bool) (itemName string, moved int, err error) {
	if src == nil || dst == nil || srcSlot < 0 || srcSlot >= src.Len() {
		return "", 0, fmt.Errorf("progression: invalid transfer slot %d", srcSlot)
	}
	st := src.Slot(srcSlot)
	if st.Empty() {
		return "", 0, fmt.Errorf("progression: source slot %d is empty", srcSlot)
	}
	def, ok := p.bundle.Items.Item(st.Item)
	if !ok {
		return "", 0, fmt.Errorf("progression: unknown item %q", st.Item)
	}
	wasBound := p.effectiveSoulbound(st.Item, srcBound[srcSlot])
	// Move only what fits into stacks of the same bind state (or empty slots); the rest stays in the source slot.
	n := min(st.Count, p.boundRoom(dst, dstBound, st.Item, wasBound))
	if n == 0 {
		return def.Name, 0, fmt.Errorf("progression: destination container is full")
	}
	if _, err := src.RemoveAt(srcSlot, n); err != nil {
		return "", 0, err
	}
	moved, err = p.addIntoContainer(dst, dstBound, st.Item, n, wasBound)
	if err != nil || moved != n {
		return "", moved, fmt.Errorf("progression: transfer placed %d of %d %s: %v", moved, n, st.Item, err)
	}
	if src.Slot(srcSlot).Empty() {
		srcBound[srcSlot] = false
	}
	return def.Name, moved, nil
}

// DepositBagSlotToBank transfers the stack at bagSlot from Bag into Warehouse.
func (p *Profile) DepositBagSlotToBank(bagSlot int) (string, int, error) {
	return p.transferSlot(p.Bag, &p.BagBound, bagSlot, p.Bank, &p.BankBound)
}

// WithdrawBankSlotToBag transfers the stack at bankSlot from Warehouse back into Bag.
func (p *Profile) WithdrawBankSlotToBag(bankSlot int) (string, int, error) {
	return p.transferSlot(p.Bank, &p.BankBound, bankSlot, p.Bag, &p.BagBound)
}

// DepositAllMaterialsToBank moves all material & gem stacks from Bag into Warehouse.
func (p *Profile) DepositAllMaterialsToBank() (stacksMoved int, itemsMoved int) {
	if p.Bag == nil || p.Bank == nil {
		return 0, 0
	}
	for i := range p.Bag.Len() {
		st := p.Bag.Slot(i)
		if st.Empty() {
			continue
		}
		def, ok := p.bundle.Items.Item(st.Item)
		if !ok || (!def.HasTag("material") && !def.HasTag("gem")) {
			continue
		}
		if _, moved, err := p.DepositBagSlotToBank(i); err == nil && moved > 0 {
			stacksMoved++
			itemsMoved += moved
		}
	}
	return stacksMoved, itemsMoved
}

// DepositGoldToBank moves up to amount Gold from character pocket into Warehouse Vault.
func (p *Profile) DepositGoldToBank(amount int) (int, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("progression: invalid gold deposit %d", amount)
	}
	if p.Gold <= 0 {
		return 0, fmt.Errorf("progression: no gold to deposit")
	}
	amount = min(amount, p.Gold, MaxGold-p.BankGold)
	if amount <= 0 {
		return 0, fmt.Errorf("progression: warehouse vault is full")
	}
	p.Gold -= amount
	p.BankGold += amount
	return amount, nil
}

// WithdrawGoldFromBank moves up to amount Gold from Warehouse Vault back to character pocket.
func (p *Profile) WithdrawGoldFromBank(amount int) (int, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("progression: invalid gold withdraw %d", amount)
	}
	if p.BankGold <= 0 {
		return 0, fmt.Errorf("progression: warehouse vault is empty")
	}
	amount = min(amount, p.BankGold, MaxGold-p.Gold)
	if amount <= 0 {
		return 0, fmt.Errorf("progression: carried gold is at the %d cap", MaxGold)
	}
	p.BankGold -= amount
	p.Gold += amount
	return amount, nil
}

// DiscardBagSlot destroys the item stack in bagSlot.
func (p *Profile) DiscardBagSlot(bagSlot int) (string, int, error) {
	if p.Bag == nil || bagSlot < 0 || bagSlot >= p.Bag.Len() {
		return "", 0, fmt.Errorf("progression: invalid bag slot %d", bagSlot)
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return "", 0, fmt.Errorf("progression: bag slot %d is empty", bagSlot)
	}
	name := st.Item
	if def, ok := p.bundle.Items.Item(st.Item); ok && def.Name != "" {
		name = def.Name
	}
	if _, err := p.Bag.RemoveAt(bagSlot, st.Count); err != nil {
		return "", 0, err
	}
	p.BagBound[bagSlot] = false
	return name, st.Count, nil
}

// sortContainer compacts matching stacks (keeping bound vs unbound separate) and sorts by
// category -> rarity desc -> item score desc -> slot order, updating boundFlags in place.
func (p *Profile) sortContainer(c *inventory.Container, boundFlags *[BagSize]bool) {
	if c == nil || p.bundle == nil {
		return
	}
	type stackKey struct {
		itemID string
		bound  bool
	}
	type entry struct {
		itemID string
		count  int
		bound  bool
		group  int // 0=consumable, 1=material/gem, 2=gear
		rarity int
		score  float64
		slot   int
	}
	merged := make(map[stackKey]int)
	var singles []entry
	for i := range c.Len() {
		st := c.Slot(i)
		if st.Empty() {
			continue
		}
		def, ok := p.bundle.Items.Item(st.Item)
		if !ok {
			continue
		}
		isBound := boundFlags[i] || ItemBindKind(p.bundle, st.Item) == BindOnPickup
		if def.MaxStack > 1 {
			merged[stackKey{itemID: st.Item, bound: isBound}] += st.Count
		} else {
			singles = append(singles, entry{
				itemID: st.Item,
				count:  st.Count,
				bound:  isBound,
				group:  2,
				rarity: rarityRank(def),
				score:  p.itemScore(def),
				slot:   equipSlotOrder(def.Equip),
			})
		}
	}
	var all []entry
	for key, cnt := range merged {
		def, _ := p.bundle.Items.Item(key.itemID)
		grp := 1
		if def.HasTag("consumable") {
			grp = 0
		}
		maxSt := max(1, def.MaxStack)
		for cnt > 0 {
			chunk := min(cnt, maxSt)
			all = append(all, entry{
				itemID: key.itemID,
				count:  chunk,
				bound:  key.bound,
				group:  grp,
				rarity: rarityRank(def),
				score:  p.itemScore(def),
				slot:   equipSlotOrder(def.Equip),
			})
			cnt -= chunk
		}
	}
	all = append(all, singles...)
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.group != b.group {
			return a.group < b.group
		}
		if a.group == 2 {
			if a.rarity != b.rarity {
				return a.rarity > b.rarity
			}
			if a.score != b.score {
				return a.score > b.score
			}
			if a.slot != b.slot {
				return a.slot < b.slot
			}
		}
		if a.itemID != b.itemID {
			return a.itemID < b.itemID
		}
		return a.bound && !b.bound
	})

	fresh, err := inventory.NewContainer(p.bundle.Items, c.Len())
	if err != nil {
		return
	}
	var nextBound [BagSize]bool
	slots := make([]inventory.SlotState, 0, len(all))
	idx := 0
	for _, e := range all {
		if idx >= c.Len() {
			break
		}
		slots = append(slots, inventory.SlotState{Slot: idx, Item: e.itemID, Count: e.count})
		nextBound[idx] = e.bound
		idx++
	}
	_ = fresh.Restore(inventory.ContainerState{Slots: slots})
	_ = c.Restore(fresh.Snapshot())
	*boundFlags = nextBound
}

// SortBank compacts stackable items and sorts Warehouse slots predictably.
func (p *Profile) SortBank() {
	p.sortContainer(p.Bank, &p.BankBound)
}

// RollOverworldDrops rolls real item drops for a defeated overworld monster kind
// (1=Slime, 2=RuinStalker, 3=VoidCaster, 4=WorldElite).
func (p *Profile) RollOverworldDrops(mobKind uint8) []loot.Drop {
	if p.Loot == nil {
		return nil
	}
	table, ok := data.WildMobLootTables[mobKind]
	if !ok {
		table = data.WildMobLootTables[1]
	}
	drops, err := p.Loot.Roll(table)
	if err != nil {
		return nil
	}
	return drops
}

// PersonalLootTable is the copy of boss loot table the character rolls: the one filtered to their class role (personal loot), or table itself when it is not a boss table.
func (p *Profile) PersonalLootTable(table string) string {
	return p.bundle.PersonalLootTable(table, p.bundle.RoleForClass(p.Class))
}

// RollTrashLoot rolls a dungeon trash table once for this character and delivers the drops (Bag, then Warehouse, then Mailbox), advancing collect quests. It returns the drops.
func (p *Profile) RollTrashLoot(table string) ([]loot.Drop, error) {
	return p.RollTrashLootWith(table, nil)
}

// RollTrashLootWith is RollTrashLoot where offer may take a drop away from this character (a party need/greed roll): a drop offer accepts (returns true for) is not delivered here. nil offers nothing. It returns every drop rolled.
func (p *Profile) RollTrashLootWith(table string, offer func(itemID string, count int) bool) ([]loot.Drop, error) {
	if p.Loot == nil {
		return nil, fmt.Errorf("progression: no loot roller")
	}
	drops, err := p.Loot.Roll(table)
	if err != nil {
		return nil, fmt.Errorf("progression: roll loot %q: %w", table, err)
	}
	for _, d := range drops {
		if offer != nil && offer(d.Item, d.Count) {
			continue
		}
		p.grantItem(d.Item, d.Count, "副本战利品", "小怪战利品补发")
		p.Quests.Handle(quest.Collected{Item: d.Item, Amount: d.Count}.Event())
	}
	p.Achievements.Stats.TotalKills++
	return drops, nil
}

// GrantRolledLoot delivers count of itemID this character won in a party loot roll (Bag, then Warehouse, then Mailbox, so it is never lost), advancing collect quests.
func (p *Profile) GrantRolledLoot(itemID string, count int) {
	p.grantItem(itemID, count, "队伍拾取", "需求/贪婪战利品补发")
	p.Quests.Handle(quest.Collected{Item: itemID, Amount: count}.Event())
}

// OnMiniBossDefeated pays a wing mini-boss kill: one roll of its personal loot table, bonus shards by difficulty, Gold, XP and quest progress. Unlike a final boss it does not count as a dungeon clear.
func (p *Profile) OnMiniBossDefeated(bossID, lootTable string, difficulty uint8) (RewardSummary, error) {
	p.pendingCompleted = nil
	p.pendingXP = 0
	drops, err := p.Loot.Roll(p.PersonalLootTable(lootTable))
	if err != nil {
		return RewardSummary{}, fmt.Errorf("progression: roll loot %q: %w", lootTable, err)
	}
	if bonus := int(difficulty) * 2; bonus > 0 {
		drops = append(drops, loot.Drop{Item: "aether-shard", Count: bonus})
	}
	for _, d := range drops {
		p.grantItem(d.Item, d.Count, "副本战利品", "首领战利品补发")
		p.Quests.Handle(quest.Collected{Item: d.Item, Amount: d.Count}.Event())
	}
	p.Quests.Handle(quest.Defeated{Enemy: bossID, Amount: 1}.Event())
	gold := 45 + int(difficulty)*35
	p.creditGold(gold)
	p.Achievements.Stats.TotalKills++
	p.Achievements.Stats.BossKills++
	p.Achievements.Stats.TotalGoldEarned += uint64(max(0, gold))
	p.AddSeasonXP(60)
	xp := 50 + int(difficulty)*25 + p.pendingXP
	leveled := p.AddXP(xp)
	return RewardSummary{
		Drops:           drops,
		CompletedQuests: append([]string(nil), p.pendingCompleted...),
		GoldGained:      gold,
		XPGained:        xp,
		LeveledUp:       leveled,
	}, nil
}
