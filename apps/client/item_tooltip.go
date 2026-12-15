package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	itemTooltipWidth   = core.Points(256)
	itemTooltipMargin  = core.Points(10)
	itemTooltipOffsetX = core.Points(16)
	itemTooltipOffsetY = core.Points(16)
)

type itemHoverKind uint8

const (
	hoverNone itemHoverKind = iota
	hoverEquipSlot
	hoverBagSlot
	hoverBankSlot
	hoverPreviewItem
	// hoverBagEquipSlot is an equipped slot shown in the bag window's equipment column.
	hoverBagEquipSlot
)

// tooltipStatDelta is one stat line of the "equip this instead" comparison; better marks a gain over the equipped item.
type tooltipStatDelta struct {
	text   string
	better bool
}

// itemCompareStat is one stat the comparison reports, with how itemStatLines scales it by slot enhancement.
type itemCompareStat struct {
	key        string
	label      string
	pct        bool
	flatPerEnh float64
	scales     bool
}

var itemCompareStats = []itemCompareStat{
	{key: "power", label: "攻击强度", flatPerEnh: 6, scales: true},
	{key: "health", label: "最大生命值", flatPerEnh: 12, scales: true},
	{key: "mana", label: "最大法力值", scales: true},
	{key: "move_speed", label: "移动速度"},
	{key: "crit", label: "暴击几率", pct: true},
	{key: "cdr", label: "冷却缩减", pct: true},
	{key: "reaction", label: "元素反应伤害", pct: true},
}

// itemCompareValue is the effective value of one stat of itemID in a slot carrying the given enhancement, using the same scaling itemStatLines prints.
func (a *clientApp) itemCompareValue(itemID string, st itemCompareStat, enhance uint8) float64 {
	if itemID == "" {
		return 0
	}
	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return 0
	}
	v := def.Stats[st.key]
	if st.scales && enhance > 0 && (v != 0 || st.flatPerEnh != 0) {
		v = math.Round(v*(1.0+float64(enhance)*0.08)) + float64(enhance)*st.flatPerEnh
	}
	return v
}

// itemCompareDeltas lists every stat that changes when candidateID replaces equippedID (empty when the slot is bare) in a slot with the given enhancement, gains first in stat order.
func (a *clientApp) itemCompareDeltas(candidateID, equippedID string, enhance uint8) []tooltipStatDelta {
	var out []tooltipStatDelta
	for _, st := range itemCompareStats {
		d := a.itemCompareValue(candidateID, st, enhance) - a.itemCompareValue(equippedID, st, enhance)
		if math.Abs(d) < 1e-9 {
			continue
		}
		sign := "+"
		if d < 0 {
			sign = "-"
		}
		mag := math.Abs(d)
		var text string
		switch {
		case st.pct:
			text = fmt.Sprintf("%s %s%.0f%%", st.label, sign, mag*100)
		case mag == math.Trunc(mag):
			text = fmt.Sprintf("%s %s%d", st.label, sign, int(mag))
		default:
			text = fmt.Sprintf("%s %s%.1f", st.label, sign, mag)
		}
		out = append(out, tooltipStatDelta{text: text, better: d > 0})
	}
	return out
}

// equipSlotIndex returns the equipment slot index an item with the given Equip kind occupies.
func equipSlotIndex(equip string) (int, bool) {
	for i, name := range progression.EquipmentSlotNames {
		if name == equip {
			return i, true
		}
	}
	return 0, false
}

// fillEquipComparison sets the comparison header and per-stat deltas of an unequipped gear tooltip against what the player wears in that slot.
func (a *clientApp) fillEquipComparison(res *resolvedTooltipItem, prof *protocol.ProfileUpdate, itemID, equip string) {
	idx, ok := equipSlotIndex(equip)
	if !ok {
		return
	}
	curID := prof.Equipped[idx]
	if curID == itemID {
		return
	}
	if curID == "" {
		res.compareLabel = fmt.Sprintf("%s当前未装备", zhEquipSlotLabel(equip))
	} else {
		res.compareLabel = fmt.Sprintf("当前已装备：%s", zhItemByID(a.bundle, curID))
	}
	res.compareDeltas = a.itemCompareDeltas(itemID, curID, prof.Enhance[idx])
}

type itemHoverTarget struct {
	kind    itemHoverKind
	slotIdx int
	itemID  string
	pos     core.Point
}

type tooltipSetLine struct {
	text   string
	active bool
}

type resolvedTooltipItem struct {
	itemID        string
	count         int
	ilvl          int
	enhance       uint8
	slotLabel     string
	rarityLabel   string
	rarityColor   core.Color
	bindLabel     string
	bindColor     core.Color
	stackLabel    string
	stats         []string
	milestoneLine string
	enchantLine   string
	gemLine       string
	gemColor      core.Color
	setHeader     string
	setLines      []tooltipSetLine
	compareLabel  string
	compareDeltas []tooltipStatDelta
	coreLines     []tooltipCoreLine
	desc          string
	hint          string
}

func (a *clientApp) setHoveredItem(t itemHoverTarget) {
	cur := a.hoveredItem.Get()
	if cur.kind == t.kind && cur.slotIdx == t.slotIdx && cur.itemID == t.itemID {
		if math.Abs(float64(cur.pos.X-t.pos.X)) < 2 && math.Abs(float64(cur.pos.Y-t.pos.Y)) < 2 {
			return
		}
	}
	a.hoveredItem.Set(t)
}

func (a *clientApp) clearHoveredItem(kind itemHoverKind, slotIdx int) {
	cur := a.hoveredItem.Get()
	if cur.kind == hoverNone {
		return
	}
	if kind == hoverNone || (cur.kind == kind && cur.slotIdx == slotIdx) {
		a.hoveredItem.Set(itemHoverTarget{})
	}
}

func (a *clientApp) itemLevelForID(prof *protocol.ProfileUpdate, itemID string, enhance uint8) int {
	lvl := uint16(1)
	if prof != nil && prof.Level > 1 {
		lvl = prof.Level
	}
	baseLvl := int(lvl)*10 + 140
	if def, ok := a.bundle.Items.Item(itemID); ok {
		switch {
		case def.HasTag("legendary"):
			baseLvl += 95
		case def.HasTag("epic"):
			baseLvl += 65
		case def.HasTag("rare"):
			baseLvl += 35
		}
	}
	return baseLvl + int(enhance)*6
}

func (a *clientApp) itemStatLines(itemID string, enhance uint8) []string {
	if g, ok := progression.GemByItemID(itemID); ok {
		return []string{"宝石属性：" + g.Desc}
	}
	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return nil
	}
	var lines []string
	// Each enhancement level grants +8% scaling plus +12 HP and +6 Power (matches progression.StatBonuses).
	scale := 1.0 + float64(enhance)*0.08
	addStat := func(label string, baseVal, flatPerEnh float64, scaleWithEnhance bool) {
		if baseVal == 0 && (enhance == 0 || flatPerEnh == 0) {
			return
		}
		eff := baseVal
		if scaleWithEnhance && enhance > 0 {
			eff = math.Round(baseVal*scale) + float64(enhance)*flatPerEnh
		}
		if eff == float64(int(eff)) {
			if scaleWithEnhance && enhance > 0 && eff != baseVal {
				lines = append(lines, fmt.Sprintf("+%d %s（强化 +%d）", int(eff), label, int(eff-baseVal)))
			} else {
				lines = append(lines, fmt.Sprintf("+%d %s", int(eff), label))
			}
		} else {
			lines = append(lines, fmt.Sprintf("+%.1f %s", eff, label))
		}
	}
	addStat("攻击强度", def.Stats["power"], 6, true)
	addStat("最大生命值", def.Stats["health"], 12, true)
	addStat("最大法力值", def.Stats["mana"], 0, true)
	addStat("移动速度", def.Stats["move_speed"], 0, false)
	if v := def.Stats["crit"]; v > 0 {
		lines = append(lines, fmt.Sprintf("+%.0f%% 暴击几率", v*100))
	}
	if v := def.Stats["cdr"]; v > 0 {
		lines = append(lines, fmt.Sprintf("-%.0f%% 技能冷却", v*100))
	}
	if v := def.Stats["reaction"]; v > 0 {
		lines = append(lines, fmt.Sprintf("+%.0f%% 元素反应伤害", v*100))
	}
	return lines
}

func (a *clientApp) resolveHoveredItem() (resolvedTooltipItem, bool) {
	t := a.hoveredItem.Get()
	if t.kind == hoverNone || a.inLobby.Get() || a.winStack.Dragging() {
		return resolvedTooltipItem{}, false
	}
	prof := a.profileSig.Get()
	if prof == nil {
		return resolvedTooltipItem{}, false
	}

	var (
		itemID    string
		count     = 1
		enhance   uint8
		enchantID uint8
		gemID     uint8
		itemFlags uint8
		isEquip   bool
		isBank    bool
	)
	switch t.kind {
	case hoverEquipSlot, hoverBagEquipSlot:
		if t.slotIdx < 0 || t.slotIdx >= protocol.EquipSlots {
			return resolvedTooltipItem{}, false
		}
		if t.kind == hoverEquipSlot && !a.charOpen.Get() {
			return resolvedTooltipItem{}, false
		}
		if t.kind == hoverBagEquipSlot && (!a.bagOpen.Get() || a.bagTab.Get() != 0) {
			return resolvedTooltipItem{}, false
		}
		itemID = prof.Equipped[t.slotIdx]
		if itemID == "" {
			return resolvedTooltipItem{}, false
		}
		enhance = prof.Enhance[t.slotIdx]
		enchantID = prof.Enchants[t.slotIdx]
		gemID = prof.Gems[t.slotIdx]
		itemFlags = protocol.ItemFlagBound | (progression.ItemBindKind(a.bundle, itemID) << 1)
		isEquip = true
	case hoverBagSlot:
		if !a.bagOpen.Get() || a.bagTab.Get() != 0 {
			return resolvedTooltipItem{}, false
		}
		bi, ok := bagItemAt(prof, t.slotIdx)
		if !ok {
			return resolvedTooltipItem{}, false
		}
		itemID = bi.ItemID
		count = int(bi.Count)
		itemFlags = bi.Flags
	case hoverBankSlot:
		if !a.bagOpen.Get() || a.bagTab.Get() != 2 {
			return resolvedTooltipItem{}, false
		}
		if t.slotIdx < 0 || t.slotIdx >= len(a.bankBySlot) {
			return resolvedTooltipItem{}, false
		}
		bi := a.bankBySlot[t.slotIdx]
		if bi.ItemID == "" || bi.Count == 0 {
			return resolvedTooltipItem{}, false
		}
		itemID = bi.ItemID
		count = int(bi.Count)
		itemFlags = bi.Flags
		isBank = true
	case hoverPreviewItem:
		if t.itemID == "" {
			return resolvedTooltipItem{}, false
		}
		itemID = t.itemID
		itemFlags = progression.ItemBindKind(a.bundle, itemID) << 1
	default:
		return resolvedTooltipItem{}, false
	}

	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return resolvedTooltipItem{}, false
	}
	rarLabel, rarCol, _ := zhItemRarity(a.bundle, itemID)
	soulbound, bindKind := progression.UnpackItemFlags(itemFlags)
	if bindKind == progression.BindNone {
		bindKind = progression.ItemBindKind(a.bundle, itemID)
	}
	bindLbl := progression.ItemBindLabel(bindKind, soulbound)
	bindCol := core.RGB(0x94a3b8)
	switch {
	case soulbound:
		bindCol = core.RGB(0xfbbf24)
	case bindKind == progression.BindOnPickup:
		bindCol = core.RGB(0xf87171)
	case bindKind == progression.BindOnEquip:
		bindCol = core.RGB(0x38bdf8)
	case bindKind == progression.BindAccount:
		bindCol = core.RGB(0xc084fc)
	}
	stackLbl := ""
	if def.MaxStack > 1 {
		stackLbl = fmt.Sprintf("堆叠 %d / %d", count, def.MaxStack)
	}

	res := resolvedTooltipItem{
		itemID:      itemID,
		count:       count,
		enhance:     enhance,
		rarityLabel: rarLabel,
		rarityColor: rarCol,
		bindLabel:   bindLbl,
		bindColor:   bindCol,
		stackLabel:  stackLbl,
		stats:       a.itemStatLines(itemID, enhance),
		desc:        zhItemDesc(a.bundle, itemID),
	}
	wornIdx := -1
	if isEquip {
		wornIdx = t.slotIdx
	}
	res.coreLines = coreLoopTooltipLines(a.bundle, prof, a.activeClassIdx(), itemID, wornIdx)

	switch {
	case def.Equip != "":
		res.slotLabel = zhEquipSlotLabel(def.Equip)
		res.ilvl = a.itemLevelForID(prof, itemID, enhance)
		if isEquip {
			if enhance >= 3 {
				switch {
				case enhance >= 9:
					res.milestoneLine = "★ +9 巅峰里程碑：暴击+3% · 冷却-3% · 攻疗+3%"
				case enhance >= 6:
					res.milestoneLine = "★ +6 强化里程碑：暴击+2% · 冷却-2%"
				default:
					res.milestoneLine = "★ +3 强化里程碑：暴击+1%"
				}
			}
			if e, ok := progression.EnchantByID(enchantID); ok {
				res.enchantLine = fmt.Sprintf("✦ 附魔：%s（%s）", e.Name, e.Desc)
			}
			if g, ok := progression.GemByID(gemID); ok {
				res.gemLine = fmt.Sprintf("◆ 镶嵌：%s（%s）", g.Name, g.Desc)
				res.gemColor = core.RGB(g.ColorRGB)
			} else {
				res.gemLine = "◇ 空宝石槽（锻造页可镶嵌）"
				res.gemColor = core.RGB(0x94a3b8)
			}
			switch {
			case t.kind == hoverBagEquipSlot:
				res.hint = "双击或右键卸下 · 拖回背包格卸下"
				if a.touch != nil {
					res.hint = "双击卸下 · 拖回背包格卸下"
				}
			case a.charTab.Get() == 5:
				res.hint = "点击选中该部位进行强化 / 附魔 / 镶嵌"
			default:
				res.hint = "点击卸下至背包 · 锻造页可强化附魔镶嵌"
			}
		} else if t.kind == hoverPreviewItem {
			res.hint = "秘境首领掉落预览"
			a.fillEquipComparison(&res, prof, itemID, def.Equip)
		} else {
			g, sh := progression.SalvageYield(def)
			res.hint = fmt.Sprintf("双击穿戴（右键同效）· 拖至装备栏穿戴 · 分解得 %d金 %d碎片", g, sh)
			if a.touch != nil {
				res.hint = fmt.Sprintf("双击穿戴 · 拖至装备栏穿戴 · 分解得 %d金 %d碎片", g, sh)
			}
			a.fillEquipComparison(&res, prof, itemID, def.Equip)
		}
		if setDef, ok := progression.SetForItem(itemID); ok {
			worn := 0
			for _, pid := range setDef.Pieces {
				for _, eqID := range prof.Equipped {
					if eqID == pid {
						worn++
						break
					}
				}
			}
			res.setHeader = fmt.Sprintf("%s (%d/%d)", setDef.Name, worn, len(setDef.Pieces))
			for _, tier := range setDef.Bonuses {
				res.setLines = append(res.setLines, tooltipSetLine{
					text:   fmt.Sprintf("(%d) 套装：%s", tier.Pieces, tier.Label),
					active: worn >= tier.Pieces,
				})
			}
		}
	case def.HasTag("gem"):
		res.slotLabel = "镶嵌宝石"
		res.hint = "双击快捷镶嵌至装备空槽"
	case def.HasTag("consumable"):
		res.slotLabel = "消耗品"
		res.hint = "双击使用"
	case itemID == "aether-shard":
		res.slotLabel = "锻造材料"
		res.hint = "用于强化 / 附魔 / 锻造装备"
	default:
		res.slotLabel = "物品"
	}
	if isBank {
		res.hint = "双击取出至背包 · 可在底部栏拆分堆叠"
	}
	return res, true
}

func (a *clientApp) tooltipPosition(cursor core.Point, tipW, tipH core.Points) (core.Points, core.Points) {
	vp := a.viewportSize
	if vp.Width <= 0 {
		vp.Width = windowWidth
	}
	if vp.Height <= 0 {
		vp.Height = windowHeight
	}
	if tipH <= 0 {
		tipH = 160
	}

	x := cursor.X + itemTooltipOffsetX
	if x+tipW > vp.Width-itemTooltipMargin {
		x = cursor.X - tipW - itemTooltipOffsetX
	}
	y := cursor.Y + itemTooltipOffsetY
	if y+tipH > vp.Height-itemTooltipMargin {
		y = cursor.Y - tipH - itemTooltipOffsetY
	}

	maxX := max(itemTooltipMargin, vp.Width-tipW-itemTooltipMargin)
	maxY := max(itemTooltipMargin, vp.Height-tipH-itemTooltipMargin)
	x = min(max(x, itemTooltipMargin), maxX)
	y = min(max(y, itemTooltipMargin), maxY)
	return core.Points(math.Round(float64(x))), core.Points(math.Round(float64(y)))
}

// itemTooltipOverlay renders a single shared obsidian item tooltip inside the game viewport right beside the mouse cursor (never spawning an off-window OS panel).
func (a *clientApp) itemTooltipOverlay() core.Node {
	return core.Show{
		When: func() bool {
			_, ok := a.resolveHoveredItem()
			return ok
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID:        "item-tooltip",
				PointerEvents: core.PointerEventsNone,
				OnLayout: func(b core.Bounds) {
					if b.Size.Height > 0 && math.Abs(float64(b.Size.Height-a.tooltipHeight.Get())) > 1 {
						a.tooltipHeight.Set(b.Size.Height)
					}
				},
				StyleFunc: func() core.Style {
					info, ok := a.resolveHoveredItem()
					border := core.RGB(0x6e54b5)
					if ok {
						border = info.rarityColor
					}
					x, y := a.tooltipPosition(a.hoveredItem.Get().pos, itemTooltipWidth, a.tooltipHeight.Get())
					return core.Style{
						Position:     core.Absolute,
						Left:         core.Pt(x),
						Top:          core.Pt(y),
						ZIndex:       100000,
						Width:        core.Pt(itemTooltipWidth),
						Background:   core.RGBA(0x090712, 0.96),
						BorderWidth:  1.5,
						BorderColor:  border,
						CornerRadius: 4,
						Padding:      core.All(10),
						Gap:          6,
					}
				},
				Children: []core.Node{
					// Header: Icon + Name + Rarity & Slot Category
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Image{
								SourceFunc: func() core.ImageSource {
									info, ok := a.resolveHoveredItem()
									if !ok {
										return core.ImageSource{}
									}
									return itemIconSource(info.itemID)
								},
								StyleFunc: func() core.Style {
									border := core.RGB(0x6e54b5)
									if info, ok := a.resolveHoveredItem(); ok {
										border = info.rarityColor
									}
									return core.Style{
										Width:        core.Pt(36),
										Height:       core.Pt(36),
										CornerRadius: 3,
										BorderWidth:  1.4,
										BorderColor:  border,
										Overflow:     core.Hidden,
									}
								},
							},
							core.View{
								Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 2},
								Children: []core.Node{
									core.Text{
										TestID: "item-tooltip-name",
										ContentFunc: func() string {
											info, ok := a.resolveHoveredItem()
											if !ok {
												return ""
											}
											if info.count > 1 {
												return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, info.itemID), info.count)
											}
											return zhItemByID(a.bundle, info.itemID)
										},
										StyleFunc: func() core.Style {
											col := core.RGB(0xf8fafc)
											if info, ok := a.resolveHoveredItem(); ok {
												col = info.rarityColor
											}
											return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold}
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
										Children: []core.Node{
											core.Text{
												TestID: "item-tooltip-slot",
												ContentFunc: func() string {
													if info, ok := a.resolveHoveredItem(); ok {
														return info.slotLabel
													}
													return ""
												},
												Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 10.5, FontWeight: core.FontWeightMedium},
											},
											core.Text{
												ContentFunc: func() string {
													if info, ok := a.resolveHoveredItem(); ok {
														return info.rarityLabel
													}
													return ""
												},
												StyleFunc: func() core.Style {
													col := core.RGB(0x94a3b8)
													if info, ok := a.resolveHoveredItem(); ok {
														col = info.rarityColor
													}
													return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightSemibold}
												},
											},
										},
									},
								},
							},
						},
					},

					// Bind Status & Stack Capacity Row
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								TestID: "item-tooltip-bind",
								ContentFunc: func() string {
									if info, ok := a.resolveHoveredItem(); ok {
										return info.bindLabel
									}
									return ""
								},
								StyleFunc: func() core.Style {
									col := core.RGB(0x94a3b8)
									if info, ok := a.resolveHoveredItem(); ok {
										col = info.bindColor
									}
									return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightSemibold}
								},
							},
							core.Show{
								When: func() bool {
									info, ok := a.resolveHoveredItem()
									return ok && info.stackLabel != ""
								},
								Then: func(*core.Scope) core.Node {
									return core.Text{
										ContentFunc: func() string {
											if info, ok := a.resolveHoveredItem(); ok {
												return info.stackLabel
											}
											return ""
										},
										Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 9.5, FontWeight: core.FontWeightMedium},
									}
								},
							},
						},
					},

					// Gear Item Level & Enhancement Line
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && info.ilvl > 0
						},
						Then: func(*core.Scope) core.Node {
							return core.Text{
								TestID: "item-tooltip-ilvl",
								ContentFunc: func() string {
									info, ok := a.resolveHoveredItem()
									if !ok || info.ilvl == 0 {
										return ""
									}
									if info.enhance > 0 {
										return fmt.Sprintf("物品等级 %d  ·  强化 +%d/%d", info.ilvl, info.enhance, progression.MaxEnhanceLevel)
									}
									return fmt.Sprintf("物品等级 %d", info.ilvl)
								},
								Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 10.5, FontWeight: core.FontWeightSemibold},
							}
						},
					},

					// Core-loop lines: durability with low / broken warnings, equip requirements, consumable cooldown category
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && len(info.coreLines) > 0
						},
						Then: func(*core.Scope) core.Node {
							coreRow := func(idx int) core.Node {
								return core.Show{
									When: func() bool {
										info, ok := a.resolveHoveredItem()
										return ok && idx < len(info.coreLines)
									},
									Then: func(*core.Scope) core.Node {
										return core.Text{
											TestID: fmt.Sprintf("item-tooltip-core-%d", idx),
											ContentFunc: func() string {
												info, ok := a.resolveHoveredItem()
												if !ok || idx >= len(info.coreLines) {
													return ""
												}
												return info.coreLines[idx].text
											},
											StyleFunc: func() core.Style {
												col := coreLineOK
												if info, ok := a.resolveHoveredItem(); ok && idx < len(info.coreLines) {
													col = info.coreLines[idx].color
												}
												return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightSemibold}
											},
										}
									},
								}
							}
							return core.View{
								TestID:   "item-tooltip-core",
								Style:    core.Style{Gap: 2},
								Children: []core.Node{coreRow(0), coreRow(1), coreRow(2), coreRow(3), coreRow(4)},
							}
						},
					},

					// Stats block (one line per stat, in the green stat color)
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && len(info.stats) > 0
						},
						Then: func(*core.Scope) core.Node {
							statRow := func(idx int) core.Node {
								return core.Show{
									When: func() bool {
										info, ok := a.resolveHoveredItem()
										return ok && idx < len(info.stats)
									},
									Then: func(*core.Scope) core.Node {
										return core.Text{
											ContentFunc: func() string {
												info, ok := a.resolveHoveredItem()
												if !ok || idx >= len(info.stats) {
													return ""
												}
												return info.stats[idx]
											},
											Style: core.Style{Color: core.RGB(0x4ade80), FontSize: 11, FontWeight: core.FontWeightMedium},
										}
									},
								}
							}
							return core.View{
								TestID: "item-tooltip-stats",
								Style: core.Style{
									Padding: core.Edges{Top: 4, Bottom: 2},
									Gap:     2,
								},
								Children: []core.Node{
									core.View{Style: core.Style{Height: core.Pt(1), Background: core.RGB(0x2e2648), Margin: core.Edges{Bottom: 4}}},
									statRow(0),
									statRow(1),
									statRow(2),
									statRow(3),
									statRow(4),
									statRow(5),
									statRow(6),
								},
							}
						},
					},

					// Enhancement Milestone / Enchant / Gem Socket Lines
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && (info.milestoneLine != "" || info.enchantLine != "" || info.gemLine != "")
						},
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "item-tooltip-craft",
								Style:  core.Style{Gap: 3},
								Children: []core.Node{
									core.Show{
										When: func() bool {
											info, ok := a.resolveHoveredItem()
											return ok && info.milestoneLine != ""
										},
										Then: func(*core.Scope) core.Node {
											return core.Text{
												ContentFunc: func() string {
													if info, ok := a.resolveHoveredItem(); ok {
														return info.milestoneLine
													}
													return ""
												},
												Style: core.Style{Color: core.RGB(0xfbbf24), FontSize: 10, FontWeight: core.FontWeightSemibold},
											}
										},
									},
									core.Show{
										When: func() bool {
											info, ok := a.resolveHoveredItem()
											return ok && info.enchantLine != ""
										},
										Then: func(*core.Scope) core.Node {
											return core.Text{
												TestID: "item-tooltip-enchant",
												ContentFunc: func() string {
													if info, ok := a.resolveHoveredItem(); ok {
														return info.enchantLine
													}
													return ""
												},
												Style: core.Style{Color: core.RGB(0x34d399), FontSize: 10.5, FontWeight: core.FontWeightSemibold},
											}
										},
									},
									core.Show{
										When: func() bool {
											info, ok := a.resolveHoveredItem()
											return ok && info.gemLine != ""
										},
										Then: func(*core.Scope) core.Node {
											return core.Text{
												TestID: "item-tooltip-gem",
												ContentFunc: func() string {
													if info, ok := a.resolveHoveredItem(); ok {
														return info.gemLine
													}
													return ""
												},
												StyleFunc: func() core.Style {
													col := core.RGB(0x94a3b8)
													if info, ok := a.resolveHoveredItem(); ok {
														col = info.gemColor
													}
													return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightSemibold}
												},
											}
										},
									},
								},
							}
						},
					},

					// Equipment Set Bonus Block (2pc / 4pc active vs locked)
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && info.setHeader != ""
						},
						Then: func(*core.Scope) core.Node {
							setTierRow := func(idx int) core.Node {
								return core.Show{
									When: func() bool {
										info, ok := a.resolveHoveredItem()
										return ok && idx < len(info.setLines)
									},
									Then: func(*core.Scope) core.Node {
										return core.Text{
											ContentFunc: func() string {
												if info, ok := a.resolveHoveredItem(); ok && idx < len(info.setLines) {
													return info.setLines[idx].text
												}
												return ""
											},
											StyleFunc: func() core.Style {
												col := core.RGB(0x64748b)
												if info, ok := a.resolveHoveredItem(); ok && idx < len(info.setLines) && info.setLines[idx].active {
													col = core.RGB(0x4ade80)
												}
												return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightMedium}
											},
										}
									},
								}
							}
							return core.View{
								TestID: "item-tooltip-set",
								Style:  core.Style{Gap: 2, Padding: core.Edges{Top: 2}},
								Children: []core.Node{
									core.View{Style: core.Style{Height: core.Pt(1), Background: core.RGB(0x2e2648), Margin: core.Edges{Bottom: 3}}},
									core.Text{
										ContentFunc: func() string {
											if info, ok := a.resolveHoveredItem(); ok {
												return info.setHeader
											}
											return ""
										},
										Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 10.5, FontWeight: core.FontWeightBold},
									},
									setTierRow(0),
									setTierRow(1),
								},
							}
						},
					},

					// Description
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && info.desc != ""
						},
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Gap: 4},
								Children: []core.Node{
									core.View{Style: core.Style{Height: core.Pt(1), Background: core.RGB(0x2e2648)}},
									core.Text{
										TestID: "item-tooltip-desc",
										ContentFunc: func() string {
											if info, ok := a.resolveHoveredItem(); ok {
												return info.desc
											}
											return ""
										},
										Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 10.5, LineHeight: 15},
									},
								},
							}
						},
					},

					// Equipped comparison line (when hovering a different gear item in Bag)
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && info.compareLabel != ""
						},
						Then: func(*core.Scope) core.Node {
							return core.Text{
								TestID: "item-tooltip-compare",
								ContentFunc: func() string {
									if info, ok := a.resolveHoveredItem(); ok {
										return info.compareLabel
									}
									return ""
								},
								Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10, FontWeight: core.FontWeightMedium},
							}
						},
					},

					// Per-stat change if this item replaced the equipped one (green gain, red loss)
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && len(info.compareDeltas) > 0
						},
						Then: func(*core.Scope) core.Node {
							deltaRow := func(idx int) core.Node {
								return core.Show{
									When: func() bool {
										info, ok := a.resolveHoveredItem()
										return ok && idx < len(info.compareDeltas)
									},
									Then: func(*core.Scope) core.Node {
										return core.Text{
											TestID: fmt.Sprintf("item-tooltip-delta-%d", idx),
											ContentFunc: func() string {
												if info, ok := a.resolveHoveredItem(); ok && idx < len(info.compareDeltas) {
													return info.compareDeltas[idx].text
												}
												return ""
											},
											StyleFunc: func() core.Style {
												col := core.RGB(0xf87171)
												if info, ok := a.resolveHoveredItem(); ok && idx < len(info.compareDeltas) && info.compareDeltas[idx].better {
													col = core.RGB(0x4ade80)
												}
												return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightSemibold}
											},
										}
									},
								}
							}
							rows := make([]core.Node, len(itemCompareStats))
							for i := range rows {
								rows[i] = deltaRow(i)
							}
							return core.View{TestID: "item-tooltip-deltas", Style: core.Style{Gap: 2}, Children: rows}
						},
					},

					// Action Hint
					core.Show{
						When: func() bool {
							info, ok := a.resolveHoveredItem()
							return ok && info.hint != ""
						},
						Then: func(*core.Scope) core.Node {
							return core.Text{
								TestID: "item-tooltip-hint",
								ContentFunc: func() string {
									if info, ok := a.resolveHoveredItem(); ok {
										return info.hint
									}
									return ""
								},
								Style: core.Style{Color: core.RGB(0xfde68a), FontSize: 10, FontWeight: core.FontWeightSemibold},
							}
						},
					},
				},
			}
		},
	}
}
