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
	hoverPreviewItem
)

type itemHoverTarget struct {
	kind    itemHoverKind
	slotIdx int
	itemID  string
	pos     core.Point
}

type resolvedTooltipItem struct {
	itemID       string
	count        int
	ilvl         int
	enhance      uint8
	slotLabel    string
	rarityLabel  string
	rarityColor  core.Color
	stats        []string
	compareLabel string
	desc         string
	hint         string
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
	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return nil
	}
	var lines []string
	// Each enhancement level grants +12% slot bonus on power/health/mana (matches progression.StatBonuses).
	scale := 1.0 + float64(enhance)*0.12
	addStat := func(label string, baseVal float64, scaleWithEnhance bool) {
		if baseVal == 0 {
			return
		}
		eff := baseVal
		if scaleWithEnhance && enhance > 0 {
			eff = math.Round(baseVal * scale)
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
	addStat("攻击强度", def.Stats["power"], true)
	addStat("最大生命值", def.Stats["health"], true)
	addStat("最大法力值", def.Stats["mana"], true)
	addStat("移动速度", def.Stats["move_speed"], false)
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
		itemID  string
		count   = 1
		enhance uint8
		isEquip bool
	)
	switch t.kind {
	case hoverEquipSlot:
		if !a.charOpen.Get() || t.slotIdx < 0 || t.slotIdx >= protocol.EquipSlots {
			return resolvedTooltipItem{}, false
		}
		itemID = prof.Equipped[t.slotIdx]
		if itemID == "" {
			return resolvedTooltipItem{}, false
		}
		enhance = prof.Enhance[t.slotIdx]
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
	case hoverPreviewItem:
		if t.itemID == "" {
			return resolvedTooltipItem{}, false
		}
		itemID = t.itemID
	default:
		return resolvedTooltipItem{}, false
	}

	def, ok := a.bundle.Items.Item(itemID)
	if !ok {
		return resolvedTooltipItem{}, false
	}
	rarLabel, rarCol, _ := zhItemRarity(a.bundle, itemID)

	res := resolvedTooltipItem{
		itemID:      itemID,
		count:       count,
		enhance:     enhance,
		rarityLabel: rarLabel,
		rarityColor: rarCol,
		stats:       a.itemStatLines(itemID, enhance),
		desc:        zhItemDesc(a.bundle, itemID),
	}

	switch {
	case def.Equip != "":
		res.slotLabel = zhEquipSlotLabel(def.Equip)
		res.ilvl = a.itemLevelForID(prof, itemID, enhance)
		if isEquip {
			res.hint = "点击卸下至背包"
		} else if t.kind == hoverPreviewItem {
			res.hint = "秘境首领掉落预览"
			for i, name := range progression.EquipmentSlotNames {
				if name == def.Equip {
					if curID := prof.Equipped[i]; curID != "" && curID != itemID {
						res.compareLabel = fmt.Sprintf("当前已装备：%s", zhItemByID(a.bundle, curID))
					}
					break
				}
			}
		} else {
			g, sh := progression.SalvageYield(def)
			res.hint = fmt.Sprintf("双击穿戴 · 右键分解 (+%d金 +%d碎片)", g, sh)
			// Show currently equipped item in the matching slot for quick comparison.
			for i, name := range progression.EquipmentSlotNames {
				if name == def.Equip {
					if curID := prof.Equipped[i]; curID != "" && curID != itemID {
						res.compareLabel = fmt.Sprintf("当前已装备：%s", zhItemByID(a.bundle, curID))
					}
					break
				}
			}
		}
	case def.HasTag("consumable"):
		res.slotLabel = "消耗品"
		res.hint = "双击使用"
	case itemID == "aether-shard":
		res.slotLabel = "锻造材料"
		res.hint = "双击前往锻造台"
	default:
		res.slotLabel = "物品"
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

// itemTooltipOverlay renders a single shared WoW-style obsidian item tooltip
// inside the game viewport right beside the mouse cursor (never spawning an
// off-window OS panel).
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

					// Stats block (one line per stat, green WoW stat styling)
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
