package main

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const (
	bagCols     = 8
	bagRows     = 6
	bagCellSize = 52
	bagCellGap  = 4
	bagGridW    = bagCols*bagCellSize + (bagCols-1)*bagCellGap // 444
	// The equipment column beside the grid: 3x6 cells of the bag cell size, as tall as the 6-row grid.
	bagEquipCols = 3
	bagEquipW    = bagEquipCols*bagCellSize + (bagEquipCols-1)*bagCellGap // 164
	bagEquipGap  = 10
	// bagContentW is the grid and the equipment column side by side; the window adds a 1.6 border and 12 padding on each side.
	bagContentW = bagGridW + bagEquipGap + bagEquipW // 618
	bagWinWidth = bagContentW + 2*(1.6+12)           // 645.2
)

// bagEquipLayout orders the 18 equipment slots in the bag's 3-column equipment column, head to feet, then jewellery and weapons.
var bagEquipLayout = [protocol.EquipSlots]int{3, 4, 5, 6, 1, 7, 8, 9, 10, 11, 12, 13, 14, 15, 2, 16, 0, 17}

// bagEquipShort is the short empty-cell label of each equipment slot index.
var bagEquipShort = [protocol.EquipSlots]string{"主手", "胸甲", "饰品", "头部", "项链", "肩部", "披风", "衬衣", "战袍", "护腕", "手套", "腰带", "腿部", "鞋子", "戒指", "戒指", "饰品", "副手"}

// bagDragKind says where a drag inside the bag window started.
type bagDragKind uint8

const (
	bagDragNone bagDragKind = iota
	bagDragBag
	bagDragEquip
)

type bagDragSource struct {
	kind bagDragKind
	slot int
}

// bagConfirmKind is a destructive bag action waiting for the player's confirmation.
type bagConfirmKind uint8

const (
	bagConfirmNone bagConfirmKind = iota
	bagConfirmSalvage
	bagConfirmDiscard
	bagConfirmSalvageJunk
)

type bagConfirm struct {
	kind   bagConfirmKind
	slot   int
	itemID string
}

// bagUX is the bag window's transient interaction state: the drag in flight, the last drop's feedback and the destroy confirmation. Inventory contents come only from the server profile; nothing here changes them locally.
type bagUX struct {
	drag      *core.Signal[bagDragSource]
	note      *core.Signal[string]
	confirm   *core.Signal[bagConfirm]
	bagRefs   [progression.BagSize]core.Ref
	equipRefs [protocol.EquipSlots]core.Ref
	gridRef   core.Ref
}

func newBagUX(cx *core.Scope) *bagUX {
	return &bagUX{
		drag:    core.NewSignal(cx, bagDragSource{}),
		note:    core.NewSignal(cx, ""),
		confirm: core.NewSignal(cx, bagConfirm{}),
	}
}

// itemIsEpicOrAbove reports whether destroying itemID needs a confirmation (4★ epic and 5★ legendary).
func (a *clientApp) itemIsEpicOrAbove(itemID string) bool {
	def, ok := a.bundle.Items.Item(itemID)
	return ok && (def.HasTag("epic") || def.HasTag("legendary"))
}

// bagDropCommand maps a drag that ended at page point at to the server command it requests. ok is false when the drop does nothing; note then explains a refused drop (empty for a drop outside any target).
func (a *clientApp) bagDropCommand(ux *bagUX, src bagDragSource, at core.Point) (cmd protocol.Command, ok bool, note string) {
	prof := a.profileSig.Get()
	if prof == nil {
		return protocol.Command{}, false, ""
	}
	inside := func(r *core.Ref) bool {
		b, placed := r.Bounds()
		return placed && b.Contains(at)
	}
	switch src.kind {
	case bagDragBag:
		bi, has := bagItemAt(prof, src.slot)
		if !has {
			return protocol.Command{}, false, ""
		}
		for i := range ux.equipRefs {
			if !inside(&ux.equipRefs[i]) {
				continue
			}
			def, exists := a.bundle.Items.Item(bi.ItemID)
			if !exists || def.Equip == "" {
				return protocol.Command{}, false, fmt.Sprintf("%s 不是装备", zhItemByID(a.bundle, bi.ItemID))
			}
			if def.Equip != progression.EquipmentSlotNames[i] {
				return protocol.Command{}, false, fmt.Sprintf("%s 只能穿戴在%s", zhItemByID(a.bundle, bi.ItemID), zhEquipSlotLabel(def.Equip))
			}
			return protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: uint8(src.slot)}, true, ""
		}
	case bagDragEquip:
		if src.slot < 0 || src.slot >= protocol.EquipSlots || prof.Equipped[src.slot] == "" {
			return protocol.Command{}, false, ""
		}
		if inside(&ux.gridRef) {
			return protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: uint8(src.slot)}, true, ""
		}
	}
	return protocol.Command{}, false, ""
}

// bagPan follows a drag that starts on a bag or equipment cell and sends the resulting equip or unequip command when it is dropped on a target.
func (a *clientApp) bagPan(ux *bagUX, src bagDragSource) func(core.PanEvent) {
	return func(ev core.PanEvent) {
		switch ev.Phase {
		case core.GestureBegan:
			prof := a.profileSig.Get()
			switch src.kind {
			case bagDragBag:
				if _, has := bagItemAt(prof, src.slot); !has {
					return
				}
			case bagDragEquip:
				if prof == nil || prof.Equipped[src.slot] == "" {
					return
				}
			}
			ux.note.Set("")
			ux.drag.Set(src)
		case core.GestureEnded:
			if ux.drag.Get() != src {
				return
			}
			ux.drag.Set(bagDragSource{})
			cmd, ok, note := a.bagDropCommand(ux, src, ev.PagePosition)
			ux.note.Set(note)
			if ok && a.session != nil {
				_ = a.session.SendCommand(cmd)
			}
		case core.GestureCancelled:
			if ux.drag.Get() == src {
				ux.drag.Set(bagDragSource{})
			}
		}
	}
}

// requestDestroy sends a salvage, discard or junk-salvage command, first asking for confirmation when it would destroy epic or legendary items.
func (a *clientApp) requestDestroy(ux *bagUX, kind bagConfirmKind, slot int) {
	prof := a.profileSig.Get()
	if prof == nil {
		return
	}
	switch kind {
	case bagConfirmSalvage, bagConfirmDiscard:
		bi, has := bagItemAt(prof, slot)
		if !has {
			return
		}
		if a.itemIsEpicOrAbove(bi.ItemID) {
			ux.confirm.Set(bagConfirm{kind: kind, slot: slot, itemID: bi.ItemID})
			return
		}
	case bagConfirmSalvageJunk:
		if len(a.epicGearInBag(prof)) > 0 {
			ux.confirm.Set(bagConfirm{kind: kind})
			return
		}
	default:
		return
	}
	a.sendDestroy(kind, slot)
}

// confirmDestroy runs the pending confirmation, refusing it when the confirmed bag slot no longer holds the item the player saw.
func (a *clientApp) confirmDestroy(ux *bagUX) {
	c := ux.confirm.Get()
	ux.confirm.Set(bagConfirm{})
	if c.kind == bagConfirmSalvage || c.kind == bagConfirmDiscard {
		bi, has := bagItemAt(a.profileSig.Get(), c.slot)
		if !has || bi.ItemID != c.itemID {
			ux.note.Set("物品已变化，操作已取消")
			return
		}
	}
	a.sendDestroy(c.kind, c.slot)
}

func (a *clientApp) sendDestroy(kind bagConfirmKind, slot int) {
	if a.session == nil {
		return
	}
	switch kind {
	case bagConfirmSalvage:
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSalvageBagSlot, Arg: uint8(slot)})
	case bagConfirmDiscard:
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDiscardBagBase + uint8(slot)})
	case bagConfirmSalvageJunk:
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSalvageJunk})
	}
}

// epicGearInBag lists the epic or legendary gear in the bag, which a junk salvage may break down.
func (a *clientApp) epicGearInBag(prof *protocol.ProfileUpdate) []string {
	if prof == nil {
		return nil
	}
	var out []string
	for _, b := range prof.Bag {
		if b.ItemID == "" || b.Count == 0 {
			continue
		}
		if def, ok := a.bundle.Items.Item(b.ItemID); ok && def.Equip != "" && a.itemIsEpicOrAbove(b.ItemID) {
			out = append(out, zhItemByID(a.bundle, b.ItemID))
		}
	}
	return out
}

// bagConfirmText is the title and body of the pending destroy confirmation.
func (a *clientApp) bagConfirmText(c bagConfirm) (title, body string) {
	switch c.kind {
	case bagConfirmSalvage:
		rar, _, _ := zhItemRarity(a.bundle, c.itemID)
		return "分解" + rar + "物品？", fmt.Sprintf("%s 将被分解为金币和碎片，无法撤销。", zhItemByID(a.bundle, c.itemID))
	case bagConfirmDiscard:
		rar, _, _ := zhItemRarity(a.bundle, c.itemID)
		return "丢弃" + rar + "物品？", fmt.Sprintf("%s 将被永久丢弃，无法撤销。", zhItemByID(a.bundle, c.itemID))
	case bagConfirmSalvageJunk:
		names := a.epicGearInBag(a.profileSig.Get())
		list := ""
		for i, n := range names {
			if i == 3 {
				list += fmt.Sprintf(" 等 %d 件", len(names))
				break
			}
			if i > 0 {
				list += "、"
			}
			list += n
		}
		return "批量分解含史诗装备", fmt.Sprintf("背包中的 %s 不是当前部位的最佳提升时会被一并分解，无法撤销。", list)
	}
	return "", ""
}

func (a *clientApp) bagModal() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		return a.bagWindow(newBagUX(cx))
	})
}

func bagItemAt(prof *protocol.ProfileUpdate, slot int) (protocol.BagItemView, bool) {
	if prof == nil {
		return protocol.BagItemView{}, false
	}
	for _, b := range prof.Bag {
		if int(b.Slot) == slot && b.ItemID != "" && b.Count > 0 {
			return b, true
		}
	}
	return protocol.BagItemView{}, false
}

func shardCountInProfile(prof *protocol.ProfileUpdate) int {
	if prof == nil {
		return 0
	}
	total := 0
	for _, b := range prof.Bag {
		if b.ItemID == "aether-shard" {
			total += int(b.Count)
		}
	}
	return total
}

func (a *clientApp) itemStatsLine(itemID string) string {
	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return ""
	}
	var out string
	add := func(label string, v float64) {
		if v == 0 {
			return
		}
		if out != "" {
			out += " · "
		}
		if v == float64(int(v)) {
			out += fmt.Sprintf("%s +%d", label, int(v))
		} else {
			out += fmt.Sprintf("%s +%.1f", label, v)
		}
	}
	if g, ok := progression.GemByItemID(itemID); ok {
		return g.Desc
	}
	add("攻击", def.Stats["power"])
	add("生命", def.Stats["health"])
	add("法力", def.Stats["mana"])
	add("移速", def.Stats["move_speed"])
	if v := def.Stats["crit"]; v != 0 {
		if out != "" {
			out += " · "
		}
		out += fmt.Sprintf("暴击 +%.0f%%", v*100)
	}
	if v := def.Stats["cdr"]; v != 0 {
		if out != "" {
			out += " · "
		}
		out += fmt.Sprintf("冷却 -%.0f%%", v*100)
	}
	if v := def.Stats["reaction"]; v != 0 {
		if out != "" {
			out += " · "
		}
		out += fmt.Sprintf("反应 +%.0f%%", v*100)
	}
	return out
}

// bagWindow renders the combined all-in-one bag: a draggable header ("<Hero>的背包" with a close button), a dense 8x6 square icon grid with rarity borders and bottom-right stack counts, a slim selected-item tooltip and equip strip, a toggleable bottom pouch bar, and a gold/silver/copper currency footer. An equipment column beside the grid takes drag-and-drop from bag cells (equip) and drags back onto the grid (unequip).
func (a *clientApp) bagWindow(ux *bagUX) core.Node {
	fill := core.Style{
		Position: core.Absolute,
		Top:      core.Pt(0),
		Right:    core.Pt(0),
		Bottom:   core.Pt(0),
		Left:     core.Pt(0),
	}

	bagSlotAt := func(slot int) (protocol.BagItemView, bool) {
		_ = a.profileSig.Get() // subscribe reactively to profile updates
		if slot < 0 || slot >= len(a.bagBySlot) {
			return protocol.BagItemView{}, false
		}
		bi := a.bagBySlot[slot]
		if bi.ItemID == "" || bi.Count == 0 {
			return protocol.BagItemView{}, false
		}
		return bi, true
	}

	bankSlotAt := func(slot int) (protocol.BagItemView, bool) {
		_ = a.profileSig.Get()
		if slot < 0 || slot >= len(a.bankBySlot) {
			return protocol.BagItemView{}, false
		}
		bi := a.bankBySlot[slot]
		if bi.ItemID == "" || bi.Count == 0 {
			return protocol.BagItemView{}, false
		}
		return bi, true
	}

	itemMatchesBagFilter := func(itemID string, filter int) bool {
		if filter == 0 {
			return true
		}
		def, ok := a.bundle.Items.Item(itemID)
		if !ok {
			return false
		}
		switch filter {
		case 1: // 装备
			return def.Equip != ""
		case 2: // 消耗品
			return def.HasTag("consumable")
		case 3: // 材料/宝石
			return def.HasTag("material") || def.HasTag("gem")
		default:
			return true
		}
	}

	activateBagSlot := func(slotIdx int) {
		bi, ok := bagSlotAt(slotIdx)
		if !ok || a.session == nil {
			return
		}
		def, exists := a.bundle.Items.Item(bi.ItemID)
		if !exists {
			return
		}
		switch {
		case def.Equip != "":
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: uint8(slotIdx)})
		case def.HasTag("consumable"), def.HasTag("gem"):
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(slotIdx)})
		case bi.ItemID == "aether-shard":
			a.bagTab.Set(1)
		}
	}

	lastClickSlot := -1
	var lastClickAt time.Time
	lastBankClick := -1
	var lastBankAt time.Time

	// Touch users inspect an item only while holding it. A synthetic mouse-enter when the drawer closes must not cover the grid.
	preview := func(kind itemHoverKind, slot int, cell core.View) core.Node {
		show := func(pos core.Point) { a.setHoveredItem(itemHoverTarget{kind: kind, slotIdx: slot, pos: pos}) }
		if a.touch != nil {
			cell.OnLongPress = func(ev core.PressEvent) { show(ev.PagePosition) }
			cell.OnPressUp = func(core.PressEvent) { a.clearHoveredItem(kind, slot) }
		} else {
			cell.OnMouseEnter = func(ev core.MouseEvent) { show(ev.PagePosition) }
			cell.OnMouseLeave = func(core.MouseEvent) { a.clearHoveredItem(kind, slot) }
		}
		return cell
	}

	bagSlotCell := func(slotIdx int) core.Node {
		return preview(hoverBagSlot, slotIdx, core.View{
			TestID: fmt.Sprintf("bag-slot-%d", slotIdx),
			Role:   core.RoleButton,
			OnPress: func(ev core.PressEvent) {
				now := time.Now()
				isDouble := ev.Clicks >= 2 || (lastClickSlot == slotIdx && now.Sub(lastClickAt) <= 450*time.Millisecond)
				a.selectedBagSlot.Set(slotIdx)
				ux.note.Set("")
				if isDouble {
					lastClickSlot = -1
					lastClickAt = time.Time{}
					activateBagSlot(slotIdx)
				} else {
					lastClickSlot = slotIdx
					lastClickAt = now
				}
			},
			// Right-click uses or equips, like a double click; destroying lives behind the selected-item bar.
			OnContextMenu: func(core.ContextMenuEvent) {
				a.selectedBagSlot.Set(slotIdx)
				activateBagSlot(slotIdx)
			},
			Ref:   &ux.bagRefs[slotIdx],
			OnPan: a.bagPan(ux, bagDragSource{kind: bagDragBag, slot: slotIdx}),
			StyleFunc: func() core.Style {
				bi, ok := bagSlotAt(slotIdx)
				selected := a.selectedBagSlot.Get() == slotIdx
				border := aeCreamBorder
				bg := aeCreamAlt
				bw := core.Points(1.0)
				op := core.Alpha(1.0)
				if ok {
					bg = aeNavy
					_, border, _ = zhItemRarity(a.bundle, bi.ItemID)
					bw = 1.6
					if !itemMatchesBagFilter(bi.ItemID, a.bagFilter.Get()) {
						op = core.Alpha(0.22)
					}
				}
				if selected && ok {
					border = aeGoldBorder
					bw = 2.0
				}
				switch d := ux.drag.Get(); {
				case d.kind == bagDragBag && d.slot == slotIdx:
					op = core.Alpha(0.45)
				case d.kind == bagDragEquip:
					// Any grid cell takes an unequipped item; the server picks the first free slot.
					border = aeGoldBorder
					bw = 2.0
				}
				return core.Style{
					Width:        core.Pt(bagCellSize),
					Height:       core.Pt(bagCellSize),
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 8,
					Opacity:      op,
					Overflow:     core.Hidden,
				}
			},
			Children: []core.Node{
				core.Show{
					When: func() bool {
						_, ok := bagSlotAt(slotIdx)
						return ok
					},
					Then: func(*core.Scope) core.Node {
						return core.Image{
							SourceFunc: func() core.ImageSource {
								bi, ok := bagSlotAt(slotIdx)
								if !ok {
									return core.ImageSource{}
								}
								return itemIconSource(bi.ItemID)
							},
							Style: fill,
						}
					},
				},
				// Top-left Soulbound badge
				core.Show{
					When: func() bool {
						bi, ok := bagSlotAt(slotIdx)
						return ok && bi.Flags&protocol.ItemFlagBound != 0
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Left:         core.Pt(2),
								Top:          core.Pt(2),
								Background:   aeNightSlate.Faded(0.82),
								BorderWidth:  0.8,
								BorderColor:  aeAmber400,
								CornerRadius: 3,
								Padding:      core.Symmetric(0, 3),
							},
							Children: []core.Node{
								core.Text{Content: "绑", Style: core.Style{Color: aeAmber200, FontSize: 8, FontWeight: core.FontWeightBold}},
							},
						}
					},
				},
				// Stack count badge in bottom-right corner
				core.Show{
					When: func() bool {
						bi, ok := bagSlotAt(slotIdx)
						return ok && bi.Count > 1
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Right:        core.Pt(1),
								Bottom:       core.Pt(1),
								Background:   aeVoidInk.Faded(0.78),
								CornerRadius: 2,
								Padding:      core.Symmetric(1, 4),
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										bi, ok := bagSlotAt(slotIdx)
										if !ok || bi.Count <= 1 {
											return ""
										}
										return fmt.Sprintf("%d", bi.Count)
									},
									Style: core.Style{Color: aeWhite, FontSize: 11.5, FontWeight: core.FontWeightBold},
								},
							},
						}
					},
				},
			},
		})
	}

	equippedAt := func(slot int) (string, uint8) {
		prof := a.profileSig.Get()
		if prof == nil {
			return "", 0
		}
		return prof.Equipped[slot], prof.Enhance[slot]
	}
	unequip := func(slot int) {
		if id, _ := equippedAt(slot); id != "" && a.session != nil {
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: uint8(slot)})
		}
	}
	lastEquipClick := -1
	var lastEquipAt time.Time

	equipSlotCell := func(slot int) core.Node {
		return preview(hoverBagEquipSlot, slot, core.View{
			TestID: fmt.Sprintf("bag-equip-%d", slot),
			Role:   core.RoleButton,
			Label:  zhEquipSlotLabel(progression.EquipmentSlotNames[slot]),
			OnPress: func(ev core.PressEvent) {
				now := time.Now()
				if ev.Clicks >= 2 || (lastEquipClick == slot && now.Sub(lastEquipAt) <= 450*time.Millisecond) {
					lastEquipClick = -1
					lastEquipAt = time.Time{}
					unequip(slot)
					return
				}
				lastEquipClick = slot
				lastEquipAt = now
			},
			OnContextMenu: func(core.ContextMenuEvent) { unequip(slot) },
			Ref:           &ux.equipRefs[slot],
			OnPan:         a.bagPan(ux, bagDragSource{kind: bagDragEquip, slot: slot}),
			StyleFunc: func() core.Style {
				id, _ := equippedAt(slot)
				border := aeCreamBorder
				bg := aeCreamAlt
				bw := core.Points(1.0)
				op := core.Alpha(1.0)
				if id != "" {
					bg = aeNavy
					_, border, _ = zhItemRarity(a.bundle, id)
					bw = 1.6
				}
				switch d := ux.drag.Get(); d.kind {
				case bagDragBag:
					// Light up the one slot the dragged item fits; dim the rest.
					fits := false
					if bi, ok := bagSlotAt(d.slot); ok {
						if def, exists := a.bundle.Items.Item(bi.ItemID); exists {
							fits = def.Equip == progression.EquipmentSlotNames[slot]
						}
					}
					if fits {
						border = aeGoldBorder
						bw = 2.4
					} else {
						op = core.Alpha(0.45)
					}
				case bagDragEquip:
					if d.slot == slot {
						op = core.Alpha(0.45)
					}
				}
				return core.Style{
					Width:          core.Pt(bagCellSize),
					Height:         core.Pt(bagCellSize),
					Background:     bg,
					BorderWidth:    bw,
					BorderColor:    border,
					CornerRadius:   8,
					Opacity:        op,
					Overflow:       core.Hidden,
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Show{
					When: func() bool {
						id, _ := equippedAt(slot)
						return id != ""
					},
					Then: func(*core.Scope) core.Node {
						return core.Image{
							SourceFunc: func() core.ImageSource {
								id, _ := equippedAt(slot)
								return itemIconSource(id)
							},
							Style: fill,
						}
					},
					Else: func(*core.Scope) core.Node {
						return core.Text{
							Content: bagEquipShort[slot],
							Style:   core.Style{Color: aeTextSubOnCr, FontSize: 10, FontWeight: core.FontWeightSemibold},
						}
					},
				},
				core.Show{
					When: func() bool {
						_, enh := equippedAt(slot)
						return enh > 0
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Right:        core.Pt(1),
								Bottom:       core.Pt(1),
								Background:   aeVoidInk.Faded(0.78),
								CornerRadius: 2,
								Padding:      core.Symmetric(1, 4),
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										_, enh := equippedAt(slot)
										return fmt.Sprintf("+%d", enh)
									},
									Style: core.Style{Color: aeAmber200, FontSize: 10.5, FontWeight: core.FontWeightBold},
								},
							},
						}
					},
				},
			},
		})
	}

	bankSlotCell := func(slotIdx int) core.Node {
		return preview(hoverBankSlot, slotIdx, core.View{
			TestID: fmt.Sprintf("bank-slot-%d", slotIdx),
			Role:   core.RoleButton,
			OnPress: func(ev core.PressEvent) {
				now := time.Now()
				isDouble := ev.Clicks >= 2 || (lastBankClick == slotIdx && now.Sub(lastBankAt) <= 450*time.Millisecond)
				a.selectedBankSlot.Set(slotIdx)
				if isDouble {
					lastBankClick = -1
					lastBankAt = time.Time{}
					if _, ok := bankSlotAt(slotIdx); ok && a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdWithdrawBankSlot, Arg: uint8(slotIdx)})
					}
				} else {
					lastBankClick = slotIdx
					lastBankAt = now
				}
			},
			StyleFunc: func() core.Style {
				bi, ok := bankSlotAt(slotIdx)
				selected := a.selectedBankSlot.Get() == slotIdx
				border := aeCreamBorder
				bg := aeCreamAlt
				bw := core.Points(1.0)
				if ok {
					bg = aeNavy
					_, border, _ = zhItemRarity(a.bundle, bi.ItemID)
					bw = 1.6
				}
				if selected && ok {
					border = aeGoldBorder
					bw = 2.0
				}
				return core.Style{
					Width:        core.Pt(bagCellSize),
					Height:       core.Pt(bagCellSize),
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 8,
					Overflow:     core.Hidden,
				}
			},
			Children: []core.Node{
				core.Show{
					When: func() bool {
						_, ok := bankSlotAt(slotIdx)
						return ok
					},
					Then: func(*core.Scope) core.Node {
						return core.Image{
							SourceFunc: func() core.ImageSource {
								bi, ok := bankSlotAt(slotIdx)
								if !ok {
									return core.ImageSource{}
								}
								return itemIconSource(bi.ItemID)
							},
							Style: fill,
						}
					},
				},
				core.Show{
					When: func() bool {
						bi, ok := bankSlotAt(slotIdx)
						return ok && bi.Flags&protocol.ItemFlagBound != 0
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Left:         core.Pt(2),
								Top:          core.Pt(2),
								Background:   aeNightSlate.Faded(0.82),
								BorderWidth:  0.8,
								BorderColor:  aeAmber400,
								CornerRadius: 3,
								Padding:      core.Symmetric(0, 3),
							},
							Children: []core.Node{
								core.Text{Content: "绑", Style: core.Style{Color: aeAmber200, FontSize: 8, FontWeight: core.FontWeightBold}},
							},
						}
					},
				},
				core.Show{
					When: func() bool {
						bi, ok := bankSlotAt(slotIdx)
						return ok && bi.Count > 1
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Right:        core.Pt(1),
								Bottom:       core.Pt(1),
								Background:   aeVoidInk.Faded(0.78),
								CornerRadius: 2,
								Padding:      core.Symmetric(1, 4),
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										bi, ok := bankSlotAt(slotIdx)
										if !ok || bi.Count <= 1 {
											return ""
										}
										return fmt.Sprintf("%d", bi.Count)
									},
									Style: core.Style{Color: aeWhite, FontSize: 11.5, FontWeight: core.FontWeightBold},
								},
							},
						}
					},
				},
			},
		})
	}

	// Six columns fit even the 360 pt phone. Keep the protocol's slot indices unchanged when equipment moves below the inventory.
	width := a.activeViewport().Width
	narrow := width < bagWinWidth
	cols, equipCols := bagCols, bagEquipCols
	contentWidth, windowWidth := core.Points(bagContentW), core.Points(bagWinWidth)
	if narrow {
		cols, equipCols = 6, 6
		windowWidth = width
		contentWidth = windowWidth - (bagWinWidth - bagContentW)
	}
	rows := func(count, columns int, cell func(int) core.Node) []core.Node {
		result := make([]core.Node, 0, (count+columns-1)/columns)
		for first := 0; first < count; first += columns {
			var cells []core.Node
			for i := first; i < min(first+columns, count); i++ {
				cells = append(cells, cell(i))
			}
			result = append(result, core.View{Style: core.Style{Direction: core.Row, Gap: bagCellGap}, Children: cells})
		}
		return result
	}
	gridRows := rows(bagRows*bagCols, cols, bagSlotCell)
	bankRows := rows(bagRows*bagCols, cols, bankSlotCell)
	equipRows := rows(len(bagEquipLayout), equipCols, func(i int) core.Node { return equipSlotCell(bagEquipLayout[i]) })

	buildRecipeRows := func() []core.Node {
		recipes := a.bundle.Recipes.Recipes()
		recipeRows := make([]core.Node, len(recipes))
		for i, recDef := range recipes {
			recIdx := i
			rec := recDef
			var outItemID string
			if len(rec.Outputs) > 0 {
				outItemID = rec.Outputs[0].Item
			}
			var costShards int
			if len(rec.Inputs) > 0 {
				costShards = rec.Inputs[0].Quantity()
			}
			rarLabel, rarBorder, _ := zhItemRarity(a.bundle, outItemID)
			statsLine := a.itemStatsLine(outItemID)

			recipeRows[i] = core.View{
				Style: core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Background:     aeCreamCard,
					BorderWidth:    1,
					BorderColor:    aeCreamBorder,
					CornerRadius:   10,
					Padding:        core.Symmetric(6, 10),
					Gap:            8,
				},
				Children: []core.Node{
					core.Image{
						Source: itemIconSource(outItemID),
						Style: core.Style{
							Width:        core.Pt(34),
							Height:       core.Pt(34),
							CornerRadius: 6,
							BorderWidth:  1.4,
							BorderColor:  rarBorder,
							Overflow:     core.Hidden,
						},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
						Children: []core.Node{
							core.Text{
								Content: fmt.Sprintf("%s [%s]", zhItemByID(a.bundle, outItemID), rarLabel),
								Style:   core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
							},
							core.Text{
								Content: fmt.Sprintf("%s · %d 星辉结晶", statsLine, costShards),
								Style:   core.Style{Color: aeTextSubOnCr, FontSize: 9.5, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
							},
						},
					},
					base.Button{
						TestID: fmt.Sprintf("forge-recipe-%d", recIdx),
						OnPress: func(core.PressEvent) {
							if a.session != nil {
								_ = a.session.SendCommand(protocol.Command{
									Kind: protocol.CmdCraft,
									Arg:  uint8(recIdx),
								})
							}
						},
						StyleFunc: func() core.Style {
							can := shardCountInProfile(a.profileSig.Get()) >= costShards
							bg := aeCreamAlt
							if can {
								bg = aeNavy
							}
							return core.Style{
								Background:   bg,
								BorderWidth:  1,
								BorderColor:  aeGoldBorder,
								CornerRadius: 999,
								Padding:      core.Symmetric(5, 11),
							}
						},
						Children: []core.Node{
							core.Text{Content: "锻造", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
						},
					},
				},
			}
		}
		return recipeRows
	}

	pouchSlot := func(artName string, border core.Color) core.Node {
		return core.Image{
			Source: artImageSource(artName),
			Style: core.Style{
				Width:        core.Pt(38),
				Height:       core.Pt(38),
				CornerRadius: 2,
				BorderWidth:  1.2,
				BorderColor:  border,
				Overflow:     core.Hidden,
			},
		}
	}

	coinDot := func(fill core.Color) core.Node {
		return core.View{
			Style: core.Style{
				Width:        core.Pt(10),
				Height:       core.Pt(10),
				CornerRadius: 5,
				Background:   fill,
				BorderWidth:  0.8,
				BorderColor:  aeBlack.Faded(0.55),
			},
		}
	}

	return a.fitPanelWindow(contentWidth, base.FloatingWindow{
		ID:            "bag",
		TestID:        "bag-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.bagOpen.Set(false) },
		InitialOffset: a.dockRightOffset(windowWidth, 558, 24, 62),
		DefaultSize:   core.Size{Width: windowWidth, Height: 558},
		Style: core.Style{
			Width:        core.Pt(windowWidth),
			Background:   aeCreamBg,
			BorderWidth:  1.6,
			BorderColor:  aeCreamFrame,
			CornerRadius: 9,
			Padding:      core.Edges{Top: 11, Bottom: 11, Left: 12, Right: 12},
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			filterPill := func(idx int, label string) core.Node {
				return base.Button{
					TestID:  fmt.Sprintf("bag-filter-%d", idx),
					OnPress: func(core.PressEvent) { a.bagFilter.Set(idx) },
					StyleFunc: func() core.Style {
						active := a.bagFilter.Get() == idx
						bg := aeCreamAlt
						border := aeCreamBorder
						if active {
							bg = aeNavy
							border = aeGoldBorder
						}
						return core.Style{Background: bg, BorderWidth: 1, BorderColor: border, CornerRadius: 5, Padding: core.Symmetric(3, 8)}
					},
					Children: []core.Node{
						core.Text{
							Content: label,
							StyleFunc: func() core.Style {
								col := aeNavy
								if a.bagFilter.Get() == idx {
									col = aeGoldText
								}
								return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
							},
						},
					},
				}
			}
			headerTab := func(tabID int, testID, label string) core.Node {
				return base.Button{
					TestID:  testID,
					OnPress: func(core.PressEvent) { a.bagTab.Set(tabID) },
					StyleFunc: func() core.Style {
						bg := aeCreamAlt
						if a.bagTab.Get() == tabID {
							bg = aeNavy
						}
						return core.Style{Background: bg, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 5, Padding: core.Symmetric(4, 9)}
					},
					Children: []core.Node{
						core.Text{
							Content: label,
							StyleFunc: func() core.Style {
								col := aeNavy
								if a.bagTab.Get() == tabID {
									col = aeGoldText
								}
								return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
							},
						},
					},
				}
			}
			miniActBtn := func(testID, label string, primary, danger bool, onPress func()) core.Node {
				bg := aeCreamAlt
				border := aeGoldBorder
				fg := aeNavy
				if primary {
					bg = aeNavy
					fg = aeGoldText
				} else if danger {
					bg = aeRed50
					border = aeRed300
					fg = aeRed700
				}
				return base.Button{
					TestID:  testID,
					OnPress: func(core.PressEvent) { onPress() },
					Style:   core.Style{Background: bg, BorderWidth: 1, BorderColor: border, CornerRadius: 5, Padding: core.Symmetric(3, 8)},
					Children: []core.Node{
						core.Text{Content: label, Style: core.Style{Color: fg, FontSize: 10, FontWeight: core.FontWeightBold}},
					},
				}
			}

			return core.View{
				Style: core.Style{Gap: 8},
				Children: []core.Node{
					// Header bar ("<Hero>的背包/仓库", 背包/仓库/锻造 tabs, Close X)
					core.View{
						TestID:        "bag-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
						Style:         core.Style{Background: aeInk, CornerRadius: 5, Padding: core.Symmetric(5, 8), Direction: core.Row, Wrap: core.Wrap, Gap: 5, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
								Children: []core.Node{
									core.Icon{SVG: lucide.ShoppingBag(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: aeBrass}},
									core.Text{
										ContentFunc: func() string {
											switch a.bagTab.Get() {
											case 2:
												return a.activeHeroName() + "的仓库"
											case 1:
												return "星辉锻造台"
											default:
												return a.activeHeroName() + "的背包"
											}
										},
										Style: core.Style{Color: aePaper, FontFamily: aeDisplayFace, FontSize: 15, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											if a.bagTab.Get() == 2 {
												return fmt.Sprintf("%d/48", len(a.profileSig.Get().Bank))
											}
											return fmt.Sprintf("%d/48", len(a.profileSig.Get().Bag))
										},
										Style: core.Style{Color: aeFoam, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
								Children: []core.Node{
									headerTab(0, "bag-tab-grid", "背包"),
									headerTab(2, "bag-tab-bank", "仓库"),
									headerTab(1, "bag-tab-forge", "锻造"),
									base.Button{
										TestID: "bag-open-prof-btn",
										OnPress: func(core.PressEvent) {
											a.closeAllModals()
											a.profOpen.Set(true)
										},
										Style: core.Style{
											Background:   aeGold,
											BorderWidth:  1,
											BorderColor:  aeGoldBorder,
											CornerRadius: 5,
											Padding:      core.Symmetric(3, 9),
										},
										Children: []core.Node{
											core.Text{ContentFunc: func() string { return a.controlLabel("专业", "professions") }, Style: core.Style{Color: aeGoldBtnText, FontSize: 10, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID: "bag-close",
										Ref:    a.pad.entry("bag"),
										OnPress: func(core.PressEvent) {
											a.bagOpen.Set(false)
										},
										Style: core.Style{
											Width:          core.Pt(25),
											Height:         core.Pt(25),
											Background:     aeCreamAlt,
											BorderWidth:    1.2,
											BorderColor:    aeGoldBorder,
											CornerRadius:   13,
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
										},
										Children: []core.Node{
											core.Icon{SVG: lucide.X(), Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: aeNavy}},
										},
									},
								},
							},
						},
					},

					// Sub-Toolbar: Bag Category Filters + Utilities OR Warehouse Gold Vault + Utilities
					core.Show{
						When: func() bool { return a.bagTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 5, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 4},
										Children: []core.Node{
											filterPill(0, "全部"),
											filterPill(1, "装备"),
											filterPill(2, "消耗品"),
											filterPill(3, "材料"),
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 4},
										Children: []core.Node{
											miniActBtn("bag-sort", "整理", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSortBag})
												}
											}),
											miniActBtn("bag-deposit-mats", "存材料", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositMaterials})
												}
											}),
											miniActBtn("bag-salvage-junk", "清垃圾", false, true, func() {
												a.requestDestroy(ux, bagConfirmSalvageJunk, 0)
											}),
										},
									},
								},
							}
						},
					},
					core.Show{
						When: func() bool { return a.bagTab.Get() == 2 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "bank-toolbar",
								Style:  core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 5, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
										Children: []core.Node{
											core.Text{
												TestID: "bank-gold-text",
												ContentFunc: func() string {
													return fmt.Sprintf("金库 %d G", a.profileSig.Get().BankGold)
												},
												Style: core.Style{Color: aeGoldDarkText, FontSize: 10.5, FontWeight: core.FontWeightBold},
											},
											miniActBtn("bank-deposit-gold", "存100G", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositGold100})
												}
											}),
											miniActBtn("bank-withdraw-gold", "取100G", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActWithdrawGold100})
												}
											}),
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 4},
										Children: []core.Node{
											miniActBtn("bank-deposit-mats", "一键存材料", true, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActDepositMaterials})
												}
											}),
											miniActBtn("bank-sort", "整理", false, false, func() {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdBankAction, Arg: protocol.BankActSort})
												}
											}),
										},
									},
								},
							}
						},
					},

					// Inventory, warehouse and forge.
					core.Show{
						When: func() bool { return a.bagTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							equipment := core.View{TestID: "bag-equip-column", Style: core.Style{Gap: bagCellGap}, Children: equipRows}
							grid := core.View{TestID: "bag-grid", Ref: &ux.gridRef, Style: core.Style{Gap: bagCellGap}, Children: gridRows}
							if narrow {
								return core.View{Style: core.Style{AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{grid,
									core.Text{Content: "已装备", Style: core.Style{AlignSelf: core.AlignStart, Color: aeNavy, FontWeight: core.FontWeightBold, FontSize: 13}},
									equipment}}
							}
							return core.View{Style: core.Style{Direction: core.Row, Gap: bagEquipGap}, Children: []core.Node{equipment, grid}}
						},
					},
					core.Show{
						When: func() bool { return a.bagTab.Get() == 2 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID:   "bank-grid",
								Style:    core.Style{Gap: bagCellGap, AlignSelf: core.AlignCenter},
								Children: bankRows,
							}
						},
					},
					core.Show{
						When: func() bool { return a.bagTab.Get() == 1 },
						Then: func(*core.Scope) core.Node {
							return core.Scroll{
								TestID: "bag-forge-list",
								Style:  core.Style{MaxHeight: core.Pt(380)},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Gap: 6},
										Children: buildRecipeRows(),
									},
								},
							}
						},
					},

					// Selected Bag Slot Action Strip (Use/Equip, Split Stack, Deposit to Bank, Salvage, Discard)
					core.Show{
						When: func() bool { return a.bagTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "bag-selected-bar",
								Style: core.Style{
									Direction:      core.Row,
									JustifyContent: core.JustifySpaceBetween,
									AlignItems:     core.AlignCenter,
									Background:     aeCreamAlt,
									BorderWidth:    1,
									BorderColor:    aeCreamBorder,
									CornerRadius:   9,
									Padding:        core.Symmetric(5, 8),
									Gap:            6,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													bi, ok := bagSlotAt(a.selectedBagSlot.Get())
													if !ok {
														return "点击格子选中物品进行操作"
													}
													if bi.Count > 1 {
														return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, bi.ItemID), bi.Count)
													}
													return zhItemByID(a.bundle, bi.ItemID)
												},
												Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
											},
											core.Text{
												TestID: "bag-selected-sub",
												ContentFunc: func() string {
													if note := ux.note.Get(); note != "" {
														return note
													}
													bi, ok := bagSlotAt(a.selectedBagSlot.Get())
													if !ok {
														if a.touch != nil {
															return "长按查看详情 · 双击使用或穿戴"
														}
														return "双击或右键使用/穿戴 · 拖到装备栏穿戴"
													}
													sb, bk := progression.UnpackItemFlags(bi.Flags)
													if bk == progression.BindNone {
														bk = progression.ItemBindKind(a.bundle, bi.ItemID)
													}
													lbl := progression.ItemBindLabel(bk, sb)
													if def, ok := a.bundle.Items.Item(bi.ItemID); ok && def.MaxStack > 1 {
														return fmt.Sprintf("%s · 堆叠 %d/%d", lbl, bi.Count, def.MaxStack)
													}
													return lbl
												},
												Style: core.Style{Color: aeTextSubOnCr, FontSize: 9, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
											},
										},
									},
									core.Show{
										When: func() bool {
											_, ok := bagSlotAt(a.selectedBagSlot.Get())
											return ok
										},
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
												Children: []core.Node{
													miniActBtn("bag-act-use", "使用", true, false, func() {
														activateBagSlot(a.selectedBagSlot.Get())
													}),
													core.Show{
														When: func() bool {
															bi, ok := bagSlotAt(a.selectedBagSlot.Get())
															return ok && bi.Count >= 2
														},
														Then: func(*core.Scope) core.Node {
															return miniActBtn("bag-act-split", "拆分", false, false, func() {
																if a.session != nil {
																	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSplitBagSlot, Arg: uint8(a.selectedBagSlot.Get())})
																}
															})
														},
													},
													miniActBtn("bag-act-deposit", "存仓", false, false, func() {
														if a.session != nil {
															_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdDepositBagSlot, Arg: uint8(a.selectedBagSlot.Get())})
														}
													}),
													core.Show{
														When: func() bool {
															bi, ok := bagSlotAt(a.selectedBagSlot.Get())
															if !ok {
																return false
															}
															def, exists := a.bundle.Items.Item(bi.ItemID)
															return exists && def.Equip != ""
														},
														Then: func(*core.Scope) core.Node {
															return miniActBtn("bag-act-salvage", "分解", false, true, func() {
																a.requestDestroy(ux, bagConfirmSalvage, a.selectedBagSlot.Get())
															})
														},
													},
													miniActBtn("bag-act-discard", "丢弃", false, true, func() {
														a.requestDestroy(ux, bagConfirmDiscard, a.selectedBagSlot.Get())
													}),
												},
											}
										},
									},
								},
							}
						},
					},

					// Selected Warehouse Slot Action Strip (Withdraw, Split Stack)
					core.Show{
						When: func() bool { return a.bagTab.Get() == 2 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "bank-selected-bar",
								Style: core.Style{
									Direction:      core.Row,
									JustifyContent: core.JustifySpaceBetween,
									AlignItems:     core.AlignCenter,
									Background:     aeCreamAlt,
									BorderWidth:    1,
									BorderColor:    aeCreamBorder,
									CornerRadius:   9,
									Padding:        core.Symmetric(5, 8),
									Gap:            6,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													bi, ok := bankSlotAt(a.selectedBankSlot.Get())
													if !ok {
														return "仓库空位 · 双击物品可取出至背包"
													}
													if bi.Count > 1 {
														return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, bi.ItemID), bi.Count)
													}
													return zhItemByID(a.bundle, bi.ItemID)
												},
												Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
											},
											core.Text{
												ContentFunc: func() string {
													bi, ok := bankSlotAt(a.selectedBankSlot.Get())
													if !ok {
														return "背包满时新掉落的战利品将自动转存仓库"
													}
													sb, bk := progression.UnpackItemFlags(bi.Flags)
													if bk == progression.BindNone {
														bk = progression.ItemBindKind(a.bundle, bi.ItemID)
													}
													return progression.ItemBindLabel(bk, sb)
												},
												Style: core.Style{Color: aeTextSubOnCr, FontSize: 9, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
											},
										},
									},
									core.Show{
										When: func() bool {
											_, ok := bankSlotAt(a.selectedBankSlot.Get())
											return ok
										},
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
												Children: []core.Node{
													miniActBtn("bank-act-withdraw", "取出", true, false, func() {
														if a.session != nil {
															_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdWithdrawBankSlot, Arg: uint8(a.selectedBankSlot.Get())})
														}
													}),
													core.Show{
														When: func() bool {
															bi, ok := bankSlotAt(a.selectedBankSlot.Get())
															return ok && bi.Count >= 2
														},
														Then: func(*core.Scope) core.Node {
															return miniActBtn("bank-act-split", "拆分", false, false, func() {
																if a.session != nil {
																	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSplitBankSlot, Arg: uint8(a.selectedBankSlot.Get())})
																}
															})
														},
													},
												},
											}
										},
									},
								},
							}
						},
					},

					// Toggleable 5-Bag Pouch Row
					core.Show{
						When: func() bool { return a.bagShowPouches.Get() },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Padding: core.Edges{Top: 2}},
								Children: []core.Node{
									pouchSlot("bag_pouch_0.jpg", aeLeather),
									pouchSlot("bag_pouch_0.jpg", aeLeather),
									pouchSlot("bag_pouch_1.jpg", aeBlue500),
									pouchSlot("bag_pouch_2.jpg", aeViolet600),
									pouchSlot("bag_pouch_2.jpg", aeViolet600),
									pouchSlot("bag_pouch_3.jpg", aeSlate500),
								},
							}
						},
					},

					// Bottom Footer: "隐藏包裹" toggle left | Gold/Silver/Copper + Shards right
					core.View{
						Style: core.Style{Direction: core.Row, Wrap: core.Wrap, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Padding: core.Edges{Top: 2}},
						Children: []core.Node{
							base.Button{
								TestID: "bag-toggle-pouches",
								OnPress: func(core.PressEvent) {
									a.bagShowPouches.Set(!a.bagShowPouches.Get())
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if a.bagShowPouches.Get() {
												return "隐藏包裹"
											}
											return "显示包裹"
										},
										Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9},
								Children: []core.Node{
									core.Text{
										TestID: "bag-shard-count",
										ContentFunc: func() string {
											return fmt.Sprintf("碎片 %d", shardCountInProfile(a.profileSig.Get()))
										},
										Style: core.Style{Color: aeTeal700, FontSize: 11, FontWeight: core.FontWeightBold},
									},
									core.Text{
										TestID: "bag-valor-count",
										ContentFunc: func() string {
											if ec := a.activeEconomy(); ec != nil {
												return fmt.Sprintf("勇气 %d · 荣誉 %d", ec.Valor, ec.Honor)
											}
											return ""
										},
										Style: core.Style{Color: aeBlue700, FontSize: 11, FontWeight: core.FontWeightBold},
									},
									core.Text{
										TestID: "bag-crystal-count",
										ContentFunc: func() string {
											if ec := a.activeEconomy(); ec != nil {
												return fmt.Sprintf("结晶 %d", ec.Crystals)
											}
											return fmt.Sprintf("结晶 %d", a.crystals.Get())
										},
										Style: core.Style{Color: aeViolet700, FontSize: 11, FontWeight: core.FontWeightBold},
									},
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 3},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													return fmt.Sprintf("%d", a.totalGold())
												},
												Style: core.Style{Color: aeGoldDarkText, FontSize: 12, FontWeight: core.FontWeightBold},
											},
											coinDot(aeYellow500),
										},
									},
								},
							},
						},
					},

					// Destroy confirmation for epic and legendary items (salvage, discard, junk salvage)
					core.Show{
						When: func() bool { return ux.confirm.Get().kind != bagConfirmNone },
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "bag-confirm",
								Role:   core.RoleDialog,
								Style: core.Style{
									Position:       core.Absolute,
									Top:            core.Pt(-11),
									Right:          core.Pt(-12),
									Bottom:         core.Pt(-11),
									Left:           core.Pt(-12),
									Background:     aeNightSlate.Faded(0.55),
									CornerRadius:   16,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
									ZIndex:         10,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{
											Width:        core.Pt(320),
											Background:   aeCreamBg,
											BorderWidth:  1.6,
											BorderColor:  aePurple500,
											CornerRadius: 12,
											Padding:      core.All(14),
											Gap:          10,
										},
										Children: []core.Node{
											core.Text{
												TestID: "bag-confirm-title",
												ContentFunc: func() string {
													title, _ := a.bagConfirmText(ux.confirm.Get())
													return title
												},
												Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
											},
											core.Text{
												TestID: "bag-confirm-body",
												ContentFunc: func() string {
													_, body := a.bagConfirmText(ux.confirm.Get())
													return body
												},
												Style: core.Style{Color: aeTextSubOnCr, FontSize: 11, LineHeight: 16},
											},
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifyEnd, Gap: 8},
												Children: []core.Node{
													miniActBtn("bag-confirm-cancel", "取消", false, false, func() {
														ux.confirm.Set(bagConfirm{})
													}),
													miniActBtn("bag-confirm-ok", "确认", false, true, func() {
														a.confirmDestroy(ux)
													}),
												},
											},
										},
									},
								},
							}
						},
					},
				},
			}
		},
	})
}
