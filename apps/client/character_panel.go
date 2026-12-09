package main

import (
	"fmt"
	"math/bits"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const (
	charWinMainW  = 716
	charWinTabsW  = 24
	charWinTotalW = charWinMainW + charWinTabsW // 740
	charWinTotalH = 526
	charWinTopH   = 48  // top pad 5 + header 38 + bottom gap 5
	charWinSideW  = 212
	charWinMidW   = 264 // 716 - 16(outer pads) - 12(two 6pt gaps) - 424(two side cols)
	charWinMidH   = 413 // 8 cards * 49pt + 7 * 3pt gaps = 413pt
	charWinCardH  = 49
	charWinBotH   = 50
	charWinBotTot = 62 // top gap 5 + bottom row 50 + bottom pad 7
	charDefaultZm = float32(3.80)
)

func (a *clientApp) activeAppearance() protocol.Appearance {
	if a.hasSnap && a.session != nil {
		localPeer := a.session.PeerID()
		for _, p := range a.lastSnap.Players {
			if p.PeerID == localPeer {
				return p.Appearance.Normalize()
			}
		}
	}
	return a.lobbyAppearance.Get().Normalize()
}

func (a *clientApp) activeHeroName() string {
	if a.hasSnap && a.session != nil {
		localPeer := a.session.PeerID()
		for _, p := range a.lastSnap.Players {
			if p.PeerID == localPeer && p.Name != "" {
				return p.Name
			}
		}
	}
	if n := a.lobbyName.Get(); n != "" {
		return n
	}
	return "旅行者"
}

func (a *clientApp) itemLevelScore(prof *protocol.ProfileUpdate) float32 {
	if prof == nil {
		return 0.0
	}
	total := float32(0)
	count := 0
	for i := range protocol.EquipSlots {
		if prof.Equipped[i] == "" {
			continue
		}
		total += float32(a.itemSlotLevel(prof, i))
		count++
	}
	if count == 0 {
		return 0.0
	}
	return total / float32(count)
}

func (a *clientApp) mythicRatingScore(prof *protocol.ProfileUpdate) int {
	if prof == nil {
		return 0
	}
	rating := int(prof.Clears)*220 + int(max(uint16(1), prof.Level)-1)*65
	rating += bits.OnesCount16(prof.WaypointMask) * 35
	rating += bits.OnesCount16(prof.OpenedChestMask) * 20
	rating += bits.OnesCount16(prof.OculiMask) * 30
	return rating
}

func (a *clientApp) itemSlotLevel(prof *protocol.ProfileUpdate, slotIdx int) int {
	if prof == nil {
		return 0
	}
	id := prof.Equipped[slotIdx]
	if id == "" {
		return 0
	}
	baseLvl := int(max(uint16(1), prof.Level))*10 + 140
	if def, ok := a.bundle.Items.Item(id); ok {
		switch {
		case def.HasTag("legendary"):
			baseLvl += 95
		case def.HasTag("epic"):
			baseLvl += 65
		case def.HasTag("rare"):
			baseLvl += 35
		}
	}
	return baseLvl + int(prof.Enhance[slotIdx])*6
}

// characterModal renders a WoW Dragonflight/TWW-style 18-slot obsidian Paperdoll
// Character Window: Left 8 Gear Cards | Tall Live 3D Studio Viewport | Right 8 Gear Cards
// (or Attributes/Reputation/Currency via exterior vertical tabs), Bottom Row
// (Main Hand | 8 Keystone Dungeon Medallions | Off Hand), and top-right Red/Gold Close button.
func (a *clientApp) characterModal(cx *core.Scope) core.Node {
	pd := &paperdollRenderer{}
	a.paperdoll = pd
	cx.Cleanup(func() {
		if a.paperdoll == pd {
			a.paperdoll = nil
		}
	})

	const colEnchant = 0x2e8b57

	// realEquipCard binds every one of the 18 WoW paperdoll slots directly to prof.Equipped[slotIdx].
	// Clicking an equipped card unequips the item into the 48-slot Bag (CmdUnequipSlot); clicking
	// the compact "+" corner pill enhances that slot (CmdEnhanceSlot).
	realEquipCard := func(testID string, slotIdx int, slotLabel, emptyIconArt string, chevronLeft, chevronRight bool, cardH core.Points) core.Node {
		chev := func(glyph string) core.Node {
			return core.Text{
				Content: glyph,
				Style:   core.Style{Color: aeGoldBorder, FontSize: 9, FontWeight: core.FontWeightBold},
			}
		}

		children := make([]core.Node, 0, 5)
		if chevronLeft {
			children = append(children, chev("<"))
		}
		children = append(children,
			core.Image{
				SourceFunc: func() core.ImageSource {
					id := a.profileSig.Get().Equipped[slotIdx]
					if id == "" {
						return artImageSource(emptyIconArt)
					}
					return itemIconSource(id)
				},
				StyleFunc: func() core.Style {
					id := a.profileSig.Get().Equipped[slotIdx]
					border := aeCreamBorder
					opacity := core.Alpha(0.35)
					if id != "" {
						_, border, _ = zhItemRarity(a.bundle, id)
						opacity = core.Alpha(1.0)
					}
					return core.Style{
						Width:        core.Pt(34),
						Height:       core.Pt(34),
						CornerRadius: 6,
						BorderWidth:  1.2,
						BorderColor:  border,
						Opacity:      opacity,
						Overflow:     core.Hidden,
					}
				},
			},
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							id := a.profileSig.Get().Equipped[slotIdx]
							if id == "" {
								return slotLabel
							}
							return zhItemByID(a.bundle, id)
						},
						StyleFunc: func() core.Style {
							id := a.profileSig.Get().Equipped[slotIdx]
							col := aeTextSubOnCr
							if id != "" {
								col = aeNavy
							}
							return core.Style{
								Color:         col,
								FontSize:      10,
								FontWeight:    core.FontWeightBold,
								NumberOfLines: 1,
								TextOverflow:  core.EllipsizeTail,
							}
						},
					},
					core.Text{
						ContentFunc: func() string {
							prof := a.profileSig.Get()
							id := prof.Equipped[slotIdx]
							if id == "" {
								return "未装备"
							}
							tier := "英雄"
							if prof.Enhance[slotIdx] >= 4 {
								tier = "神话"
							}
							return fmt.Sprintf("%d 装等 · %s %d/%d", a.itemSlotLevel(prof, slotIdx), tier, prof.Enhance[slotIdx]+1, progression.MaxEnhanceLevel+1)
						},
						StyleFunc: func() core.Style {
							col := aeTextSubOnCr
							if a.profileSig.Get().Equipped[slotIdx] != "" {
								col = aeGoldDarkText
							}
							return core.Style{
								Color:         col,
								FontSize:      8.5,
								FontWeight:    core.FontWeightSemibold,
								NumberOfLines: 1,
								TextOverflow:  core.EllipsizeTail,
							}
						},
					},
					core.Text{
						ContentFunc: func() string {
							id := a.profileSig.Get().Equipped[slotIdx]
							if id == "" {
								return ""
							}
							if s := a.itemStatsLine(id); s != "" {
								return "✦ " + s
							}
							return ""
						},
						StyleFunc: func() core.Style {
							col := aeTextSubOnCr
							if a.profileSig.Get().Equipped[slotIdx] != "" {
								col = core.RGB(colEnchant)
							}
							return core.Style{
								Color:         col,
								FontSize:      8,
								FontWeight:    core.FontWeightMedium,
								NumberOfLines: 1,
								TextOverflow:  core.EllipsizeTail,
							}
						},
					},
				},
			},
			core.Show{
				When: func() bool { return a.profileSig.Get().Equipped[slotIdx] != "" },
				Then: func(*core.Scope) core.Node {
					return base.Button{
						TestID: fmt.Sprintf("char-enhance-%d", slotIdx),
						OnPress: func(core.PressEvent) {
							if a.session != nil {
								_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnhanceSlot, Arg: uint8(slotIdx)})
							}
						},
						Style: core.Style{
							Background:   aeNavy,
							BorderWidth:  1,
							BorderColor:  aeGoldBorder,
							CornerRadius: 6,
							Padding:      core.Symmetric(2, 5),
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									lvl := a.profileSig.Get().Enhance[slotIdx]
									if int(lvl) >= progression.MaxEnhanceLevel {
										return "满"
									}
									return fmt.Sprintf("+%d", lvl+1)
								},
								Style: core.Style{Color: aeGoldText, FontSize: 8.5, FontWeight: core.FontWeightBold},
							},
						},
					}
				},
			},
		)
		if chevronRight {
			children = append(children, chev(">"))
		}

		return core.View{
			TestID: testID,
			Role:   core.RoleButton,
			OnPress: func(core.PressEvent) {
				if a.session == nil {
					return
				}
				if a.profileSig.Get().Equipped[slotIdx] != "" {
					_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUnequipSlot, Arg: uint8(slotIdx)})
				}
			},
			OnMouseEnter: func(ev core.MouseEvent) {
				a.setHoveredItem(itemHoverTarget{kind: hoverEquipSlot, slotIdx: slotIdx, pos: ev.PagePosition})
			},
			OnMouseLeave: func(core.MouseEvent) {
				a.clearHoveredItem(hoverEquipSlot, slotIdx)
			},
			Style: core.Style{
				Height:       core.Pt(cardH),
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          5,
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 8,
				Padding:      core.Edges{Top: 3, Bottom: 3, Left: 5, Right: 5},
			},
			Children: children,
		}
	}

	// Left Paperdoll Column: 8 real WoW slots (Head, Neck, Shoulder, Back, Chest, Shirt, Tabard, Wrist)
	leftGearColumn := func() core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 3},
			Children: []core.Node{
				realEquipCard("char-equip-3", 3, "头盔", "gear_helm.jpg", true, false, charWinCardH),
				realEquipCard("char-equip-4", 4, "项链", "gear_neck.jpg", true, false, charWinCardH),
				realEquipCard("char-equip-5", 5, "护肩", "gear_shoulder.jpg", true, false, charWinCardH),
				realEquipCard("char-equip-6", 6, "披风", "gear_cloak.jpg", true, false, charWinCardH),
				realEquipCard("char-equip-1", 1, "胸甲", "gear_chest.jpg", true, false, charWinCardH),
				realEquipCard("char-equip-7", 7, "衬衣", "gear_shirt.jpg", true, false, charWinCardH),
				realEquipCard("char-equip-8", 8, "战袍", "gear_tabard.jpg", true, false, charWinCardH),
				realEquipCard("char-equip-9", 9, "护腕", "gear_wrist.jpg", true, false, charWinCardH),
			},
		}
	}

	// Right Paperdoll Column (Default Tab 0): 8 real WoW slots (Hands, Waist, Legs, Feet, Ring 1, Ring 2, Trinket 1, Trinket 2)
	rightGearColumn := func() core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 3},
			Children: []core.Node{
				realEquipCard("char-equip-10", 10, "护手", "gear_hands.jpg", false, true, charWinCardH),
				realEquipCard("char-equip-11", 11, "腰带", "gear_waist.jpg", false, true, charWinCardH),
				realEquipCard("char-equip-12", 12, "护腿", "gear_legs.jpg", false, true, charWinCardH),
				realEquipCard("char-equip-13", 13, "战靴", "gear_feet.jpg", false, true, charWinCardH),
				realEquipCard("char-equip-14", 14, "戒指 1", "gear_ring1.jpg", false, true, charWinCardH),
				realEquipCard("char-equip-15", 15, "戒指 2", "gear_ring2.jpg", false, true, charWinCardH),
				realEquipCard("char-equip-2", 2, "饰品 1", "gear_trinket1.jpg", false, true, charWinCardH),
				realEquipCard("char-equip-16", 16, "饰品 2", "gear_trinket2.jpg", false, true, charWinCardH),
			},
		}
	}

	statLine := func(testID, label string, valFn func() string, valCol core.Color) core.Node {
		return core.View{
			TestID: testID,
			Style: core.Style{
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     aeCreamAlt,
				CornerRadius:   7,
				Padding:        core.Symmetric(6, 9),
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11, FontWeight: core.FontWeightMedium},
				},
				core.Text{
					ContentFunc: valFn,
					Style:       core.Style{Color: valCol, FontSize: 12, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	// Right Column Tab 1: Attributes Drawer (Aeloria v3 Warm Cream parchment card matching 09_character.png)
	rightAttributesCol := func() core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 8},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						FlexGrow:     1,
						Background:   aeCreamCard,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 10,
						Padding:      core.All(10),
						Gap:          5,
					},
					Children: []core.Node{
						core.Text{
							Content: "角色战斗属性",
							Style:   core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
						},
						statLine("char-stat-hp", "生命值上限", func() string {
							return fmt.Sprintf("%d (+%d)", a.hud.Get().selfMaxHP, a.profileSig.Get().BonusHP)
						}, core.RGB(0x2e8b57)),
						statLine("char-stat-mp", "法力值上限", func() string {
							return fmt.Sprintf("%d", a.hud.Get().selfMaxMP)
						}, core.RGB(0x2563eb)),
						statLine("char-stat-power", "攻击强度加成", func() string {
							return fmt.Sprintf("+%d", a.profileSig.Get().BonusPower)
						}, core.RGB(0xb45309)),
						statLine("char-stat-stamina", "体力上限", func() string {
							return fmt.Sprintf("%.0f", a.hud.Get().selfMaxStam)
						}, aeGoldDarkText),
						statLine("char-stat-speed", "移动速度加成", func() string {
							return fmt.Sprintf("+%.1f", a.profileSig.Get().BonusSpeed)
						}, aeNavy),
						statLine("char-stat-talents", "可分配天赋点", func() string {
							return fmt.Sprintf("%d 点", a.hud.Get().talentPoints)
						}, core.RGB(0x6d28d9)),
						statLine("char-stat-xp", "升级经验进度", func() string {
							vm := a.hud.Get()
							next := vm.nextXP
							if next == 0 {
								next = 150
							}
							return fmt.Sprintf("%d / %d", vm.xp, next)
						}, aeNavy),
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6, Padding: core.Edges{Top: 6}},
							Children: []core.Node{
								base.Button{
									TestID: "char-auto-equip",
									OnPress: func(core.PressEvent) {
										if a.session != nil {
											_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
										}
									},
									Style: core.Style{FlexGrow: 1, Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(7, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "一键换装", Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID: "char-open-bag",
									OnPress: func(core.PressEvent) {
										a.closeAllModals()
										a.bagTab.Set(0)
										a.bagOpen.Set(true)
									},
									Style: core.Style{FlexGrow: 1, Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(7, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "外观 / 背包", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				},
			},
		}
	}

	// Right Column Tab 2: Reputation / Continent Exploration
	rightReputationCol := func() core.Node {
		repCard := func(name, sub string, curFn func() int, total int, col core.Color) core.Node {
			return core.View{
				Style: core.Style{
					Background:   aeCreamCard,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 10,
					Padding:      core.All(10),
					Gap:          5,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
						Children: []core.Node{
							core.Text{Content: name, Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
							core.Text{
								ContentFunc: func() string { return fmt.Sprintf("%d / %d", curFn(), total) },
								Style:       core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Text{Content: sub, Style: core.Style{Color: aeTextSubOnCr, FontSize: 9.5}},
					core.View{
						Style: core.Style{Width: core.Pt(190), Height: core.Pt(6), Background: aeCreamAlt, CornerRadius: 3, Overflow: core.Hidden},
						Children: []core.Node{
							core.View{
								StyleFunc: func() core.Style {
									frac := float32(0)
									if total > 0 {
										frac = float32(curFn()) / float32(total)
									}
									if frac > 1 {
										frac = 1
									}
									return core.Style{Width: core.Pt(core.Points(190 * frac)), Height: core.Pt(6), Background: col}
								},
							},
						},
					},
				},
			}
		}
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 8},
			Children: []core.Node{
				repCard("风鸣群岛 · 传送锚点", "七天神像与区域传送点", func() int { return bits.OnesCount16(a.profileSig.Get().WaypointMask) }, len(world.Waypoints), core.RGB(0x2563eb)),
				repCard("大世界秘境宝箱", "浮空群岛野外宝箱收集", func() int { return bits.OnesCount16(a.profileSig.Get().OpenedChestMask) }, len(world.Chests), core.RGB(0xb45309)),
				repCard("散失的风神瞳", "每枚永久 +10 体力上限", func() int { return bits.OnesCount16(a.profileSig.Get().OculiMask) }, len(world.Oculi), core.RGB(0x2e8b57)),
				repCard("潮汐神殿 · 团队征服", "已完成首领击杀进度", func() int { return min(10, int(a.profileSig.Get().Clears)) }, 10, core.RGB(0x6d28d9)),
			},
		}
	}

	// Right Column Tab 3: Currency & Progression Shortcuts
	rightCurrencyCol := func() core.Node {
		navBtn := func(testID, label string, onPress func()) core.Node {
			return base.Button{
				TestID:  testID,
				OnPress: func(core.PressEvent) { onPress() },
				Style: core.Style{
					Background:   aeNavy,
					BorderWidth:  1,
					BorderColor:  aeGoldBorder,
					CornerRadius: 999,
					Padding:      core.Symmetric(8, 10),
					AlignItems:   core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{Content: label, Style: core.Style{Color: aeGoldText, FontSize: 11.5, FontWeight: core.FontWeightBold}},
				},
			}
		}
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 8},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Background:   aeCreamCard,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 10,
						Padding:      core.All(10),
						Gap:          6,
					},
					Children: []core.Node{
						core.Text{Content: "角色货币与消耗品", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
						statLine("char-cur-gold", "金币", func() string { return fmt.Sprintf("%d G", a.profileSig.Get().Gold) }, aeGoldDarkText),
						statLine("char-cur-shards", "星辉结晶", func() string { return fmt.Sprintf("%d 枚", shardCountInProfile(a.profileSig.Get())) }, core.RGB(0x6d28d9)),
						statLine("char-cur-hppot", "生命药水 (Q)", func() string { return fmt.Sprintf("%d 瓶", bagItemCount(a.profileSig.Get(), "health-potion")) }, core.RGB(0xc2410c)),
						statLine("char-cur-mppot", "法力药水 (7)", func() string { return fmt.Sprintf("%d 瓶", bagItemCount(a.profileSig.Get(), "mana-potion")) }, core.RGB(0x2563eb)),
					},
				},
				navBtn("char-jump-talent", "打开天赋树 (N)", func() { a.closeAllModals(); a.talentOpen.Set(true) }),
				navBtn("char-jump-skills", "打开技能书 (V)", func() { a.closeAllModals(); a.skillOpen.Set(true) }),
				navBtn("char-jump-forge", "前往碎片锻造台", func() { a.closeAllModals(); a.bagTab.Set(1); a.bagOpen.Set(true) }),
			},
		}
	}

	// Minimal borderless camera glyph buttons (<  >  -  +  o) floating over sunlit sky studio floor.
	camBtn := func(testID, label string, onPress func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onPress() },
			Style: core.Style{
				Background:   aeHudDarkLite,
				BorderWidth:  1,
				BorderColor:  core.RGBA(0xffffff, 0.18),
				CornerRadius: 999,
				Padding:      core.Symmetric(2, 8),
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: aeIvory, FontSize: 11.5, FontWeight: core.FontWeightBold}},
			},
		}
	}

	viewportFill := core.Style{
		Position: core.Absolute,
		Top:      core.Pt(0),
		Right:    core.Pt(0),
		Bottom:   core.Pt(0),
		Left:     core.Pt(0),
	}

	centerModelViewport := core.View{
		TestID:        "char-3d-viewport",
		PanActivation: core.PanActivation{ActiveOffsetX: 2, ActiveOffsetY: 2},
		OnPan: func(ev core.PanEvent) {
			switch ev.Phase {
			case core.GestureBegan:
				a.charPanStartYaw = a.charOrbitYaw
				a.charOrbitYaw = a.charPanStartYaw - float32(ev.Translation.X)*dragTurnRate*1.4
			case core.GestureChanged:
				a.charOrbitYaw = a.charPanStartYaw - float32(ev.Translation.X)*dragTurnRate*1.4
			}
		},
		OnWheel: func(ev core.WheelEvent) {
			a.charZoom += float32(ev.Delta.Y) * 0.012
			if a.charZoom < 1.55 {
				a.charZoom = 1.55
			}
			if a.charZoom > 4.4 {
				a.charZoom = 4.4
			}
		},
		Style: core.Style{
			Width:          core.Pt(charWinMidW),
			Height:         core.Pt(charWinMidH),
			Background:     core.RGB(0x5da0de),
			BorderWidth:    1.4,
			BorderColor:    aeGoldBorder,
			CornerRadius:   12,
			Overflow:       core.Hidden,
			JustifyContent: core.JustifyEnd,
			AlignItems:     core.AlignCenter,
			Padding:        core.Edges{Bottom: 8},
		},
		Children: []core.Node{
			gpu.View(cx, gpu.ViewProps{
				TestID:          "char-3d-gpu",
				DepthFormat:     gpu.FormatDepth24Plus,
				RetainResources: true,
				PipelineCache:   a.pipelineCache,
				Style:           viewportFill,
				OnReady: func(dev *gpu.Device) {
					if err := pd.setup(cx, dev, a.opts.avatarPath); err != nil {
						a.gpuStatus.Set(fmt.Sprintf("Paperdoll GPU setup failed: %v", err))
					}
				},
				OnFrame: func(frame *gpu.Frame) {
					if err := pd.draw(frame, a.activeClassIdx(), a.activeGender(), a.activeAppearance(), a.charOrbitYaw, a.charZoom, time.Now()); err != nil {
						a.gpuStatus.Set(fmt.Sprintf("Paperdoll GPU draw failed: %v", err))
					}
				},
				OnError: func(err gpu.Error) {
					a.gpuStatus.Set(fmt.Sprintf("Paperdoll GPU error: %v", err))
				},
			}),
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8},
				Children: []core.Node{
					camBtn("char-rot-left", "<", func() { a.charOrbitYaw -= 0.42 }),
					camBtn("char-rot-right", ">", func() { a.charOrbitYaw += 0.42 }),
					camBtn("char-zoom-out", "-", func() {
						a.charZoom += 0.35
						if a.charZoom > 4.4 {
							a.charZoom = 4.4
						}
					}),
					camBtn("char-zoom-in", "+", func() {
						a.charZoom -= 0.35
						if a.charZoom < 1.55 {
							a.charZoom = 1.55
						}
					}),
					camBtn("char-cam-reset", "o", func() {
						a.charOrbitYaw = 0.0
						a.charZoom = charDefaultZm
					}),
				},
			},
		},
	}

	// Bottom-Center 8 WoW Mythic+ Keystone Medallions (painted emblem + glowing level number + code + score)
	dungeonMedallion := func(artName, code string, tierFn func() string, scoreFn func() string, tierCol core.Color) core.Node {
		return core.View{
			Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, Gap: 1},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:          core.Pt(28),
						Height:         core.Pt(28),
						BorderWidth:    1,
						BorderColor:    core.RGB(0x352b52),
						CornerRadius:   2,
						Overflow:       core.Hidden,
						JustifyContent: core.JustifyCenter,
						AlignItems:     core.AlignCenter,
					},
					Children: []core.Node{
						core.Image{
							Source: artImageSource(artName),
							Style:  viewportFill,
						},
						core.View{
							Style: core.Style{
								Position:       core.Absolute,
								Top:            core.Pt(0),
								Right:          core.Pt(0),
								Bottom:         core.Pt(0),
								Left:           core.Pt(0),
								Background:     core.RGBA(0x06040c, 0.36),
								JustifyContent: core.JustifyCenter,
								AlignItems:     core.AlignCenter,
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: tierFn,
									Style:       core.Style{Color: tierCol, FontSize: 12.5, FontWeight: core.FontWeightBold},
								},
							},
						},
					},
				},
				core.Text{Content: code, Style: core.Style{Color: aeNavy, FontSize: 7.5, FontWeight: core.FontWeightBold}},
				core.Text{ContentFunc: scoreFn, Style: core.Style{Color: aeTextSubOnCr, FontSize: 7.5}},
			},
		}
	}

	// Exterior Right Vertical Tab (Aeloria v3 Warm Cream + Gold border)
	exteriorTab := func(idx int, vertLabel string) core.Node {
		return base.Button{
			TestID:   fmt.Sprintf("char-tab-%d", idx),
			Selected: func() bool { return a.charTab.Get() == idx },
			OnPress:  func(core.PressEvent) { a.charTab.Set(idx) },
			StyleFunc: func() core.Style {
				active := a.charTab.Get() == idx
				bg := aeCreamAlt
				border := aeCreamBorder
				if active {
					bg = aeNavy
					border = aeGoldBorder
				}
				return core.Style{
					Width:          core.Pt(charWinTabsW),
					Background:     bg,
					BorderWidth:    1.2,
					BorderColor:    border,
					CornerRadius:   7,
					Padding:        core.Symmetric(10, 2),
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: vertLabel,
					StyleFunc: func() core.Style {
						col := aeTextMutedOnCr
						if a.charTab.Get() == idx {
							col = aeGoldText
						}
						return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	return base.FloatingWindow{
		ID:            "character",
		TestID:        "character-modal",
		Stack:         a.winStack,
		OnClose:       func() { a.charOpen.Set(false) },
		InitialOffset: a.dockLeftOffset(charWinTotalW, charWinTotalH, 24, 68),
		DefaultSize:   core.Size{Width: charWinTotalW, Height: charWinTotalH},
		Style: core.Style{
			Width:  core.Pt(charWinTotalW),
			Height: core.Pt(charWinTotalH),
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style: core.Style{
					Width:      core.Pt(charWinTotalW),
					Height:     core.Pt(charWinTotalH),
					Direction:  core.Row,
					AlignItems: core.AlignStart,
				},
				Children: []core.Node{
					// Main Aeloria v3 Warm Cream Parchment Paperdoll Frame
					core.View{
						Style: core.Style{
							Width:        core.Pt(charWinMainW),
							Height:       core.Pt(charWinTotalH),
							Background:   aeCreamBg,
							BorderWidth:  1.6,
							BorderColor:  aeGoldBorder,
							CornerRadius: 16,
							Overflow:     core.Hidden,
						},
						Children: []core.Node{
							// Header Bar (drag anywhere to move window via upstream FloatingWindow OnPan)
							core.View{
								TestID:        "char-titlebar",
								PanActivation: h.PanActivation,
								OnPan:         h.OnPan,
								Style: core.Style{
									Height:         core.Pt(charWinTopH),
									Padding:        core.Edges{Top: 5, Left: 8, Right: 8, Bottom: 5},
									JustifyContent: core.JustifyCenter,
								},
								Children: []core.Node{
									core.View{
										PointerEvents: core.PointerEventsNone,
										Style: core.Style{
											Height:         core.Pt(38),
											Direction:      core.Row,
											JustifyContent: core.JustifySpaceBetween,
											AlignItems:     core.AlignCenter,
											Background:     aeCreamCard,
											BorderWidth:    1,
											BorderColor:    aeCreamBorder,
											CornerRadius:   10,
											Padding:        core.Edges{Top: 3, Bottom: 3, Left: 12, Right: 28},
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Gap: 1},
												Children: []core.Node{
													core.Text{
														TestID: "char-modal-name",
														ContentFunc: func() string {
															return a.activeHeroName()
														},
														Style: core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold},
													},
													core.View{
														Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter},
														Children: []core.Node{
															core.Text{
																TestID: "char-modal-level",
																ContentFunc: func() string {
																	return fmt.Sprintf("Lv.%d", max(uint16(1), a.hud.Get().level))
																},
																Style: core.Style{Color: aeGoldDarkText, FontSize: 10, FontWeight: core.FontWeightBold},
															},
															core.Text{
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	cls := a.bundle.ClassByIndex(a.activeClassIdx())
																	return fmt.Sprintf("%s · %s", zhRole(cls.Role), vm.className)
																},
																Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10, FontWeight: core.FontWeightSemibold},
															},
														},
													},
												},
											},
											core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
												Children: []core.Node{
													core.View{
														Style: core.Style{
															Direction:    core.Row,
															AlignItems:   core.AlignCenter,
															Gap:          8,
															Background:   aeCreamAlt,
															BorderWidth:  1,
															BorderColor:  aeCreamBorder,
															CornerRadius: 8,
															Padding:      core.Symmetric(2, 8),
														},
														Children: []core.Node{
															core.Text{Content: "秘境\n评分", Style: core.Style{Color: aeTextSubOnCr, FontSize: 8, FontWeight: core.FontWeightMedium}},
															core.Text{
																TestID:      "char-mythic-rating",
																ContentFunc: func() string { return fmt.Sprintf("%d", a.mythicRatingScore(a.profileSig.Get())) },
																Style:       core.Style{Color: core.RGB(0xb45309), FontSize: 14.5, FontWeight: core.FontWeightBold},
															},
														},
													},
													core.View{
														Style: core.Style{
															Direction:    core.Row,
															AlignItems:   core.AlignCenter,
															Gap:          8,
															Background:   aeCreamAlt,
															BorderWidth:  1,
															BorderColor:  aeCreamBorder,
															CornerRadius: 8,
															Padding:      core.Symmetric(2, 8),
														},
														Children: []core.Node{
															core.Text{Content: "装备\n等级", Style: core.Style{Color: aeTextSubOnCr, FontSize: 8, FontWeight: core.FontWeightMedium}},
															core.Text{
																TestID:      "char-item-level",
																ContentFunc: func() string { return fmt.Sprintf("%.1f", a.itemLevelScore(a.profileSig.Get())) },
																Style:       core.Style{Color: aeNavy, FontSize: 14.5, FontWeight: core.FontWeightBold},
															},
														},
													},
												},
											},
										},
									},
								},
							},

							// Middle 3-Column Core: Left 8 Gear Cards | Center Live 3D Studio | Right 8 Gear Cards (or Drawer)
							core.View{
								Style: core.Style{
									Height:    core.Pt(charWinMidH),
									Direction: core.Row,
									Padding:   core.Symmetric(0, 8),
									Gap:       6,
								},
								Children: []core.Node{
									leftGearColumn(),
									centerModelViewport,
									core.View{
										Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH)},
										Children: []core.Node{
											core.Show{When: func() bool { return a.charTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return rightGearColumn() }},
											core.Show{When: func() bool { return a.charTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return rightAttributesCol() }},
											core.Show{When: func() bool { return a.charTab.Get() == 2 }, Then: func(*core.Scope) core.Node { return rightReputationCol() }},
											core.Show{When: func() bool { return a.charTab.Get() == 3 }, Then: func(*core.Scope) core.Node { return rightCurrencyCol() }},
										},
									},
								},
							},

							// Bottom Row: Main Hand | 8 Painted Dungeon Keystone Medallions | Off Hand
							core.View{
								Style: core.Style{
									Height:     core.Pt(charWinBotTot),
									Direction:  core.Row,
									AlignItems: core.AlignCenter,
									Gap:        6,
									Padding:    core.Edges{Top: 5, Left: 8, Right: 8, Bottom: 7},
								},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Width: core.Pt(charWinSideW)},
										Children: []core.Node{realEquipCard("char-equip-0", 0, "主手武器", "icon_weapon.jpg", false, false, charWinBotH)},
									},
									core.View{
										Style: core.Style{
											Width:      core.Pt(charWinMidW),
											Height:     core.Pt(charWinBotH),
											Direction:  core.Row,
											AlignItems: core.AlignCenter,
											Gap:        3,
										},
										Children: []core.Node{
											dungeonMedallion("dungeon_0.jpg", "SP", func() string { return fmt.Sprintf("%d", 10+min(10, int(a.profileSig.Get().Clears))) }, func() string { return fmt.Sprintf("%d", 240+int(a.profileSig.Get().Clears)*35) }, core.RGB(0xfacc15)),
											dungeonMedallion("dungeon_1.jpg", "FR", func() string { return fmt.Sprintf("%d", 10+min(10, int(a.profileSig.Get().Clears))) }, func() string { return fmt.Sprintf("%d", 230+int(a.profileSig.Get().Clears)*32) }, core.RGB(0x38bdf8)),
											dungeonMedallion("dungeon_2.jpg", "MW", func() string { return fmt.Sprintf("%d", 8+bits.OnesCount16(a.profileSig.Get().WaypointMask)) }, func() string { return fmt.Sprintf("%d", 210+bits.OnesCount16(a.profileSig.Get().WaypointMask)*28) }, core.RGB(0x4ade80)),
											dungeonMedallion("dungeon_3.jpg", "AR", func() string { return fmt.Sprintf("%d", 9+min(10, int(a.profileSig.Get().Clears))) }, func() string { return fmt.Sprintf("%d", 225+int(a.profileSig.Get().Clears)*30) }, core.RGB(0xc084fc)),
											dungeonMedallion("dungeon_4.jpg", "DL", func() string { return fmt.Sprintf("%d", 8+bits.OnesCount16(a.profileSig.Get().OpenedChestMask)) }, func() string { return fmt.Sprintf("%d", 205+bits.OnesCount16(a.profileSig.Get().OpenedChestMask)*24) }, core.RGB(0xfb923c)),
											dungeonMedallion("dungeon_5.jpg", "WT", func() string { return fmt.Sprintf("%d", 8+bits.OnesCount16(a.profileSig.Get().OculiMask)) }, func() string { return fmt.Sprintf("%d", 200+bits.OnesCount16(a.profileSig.Get().OculiMask)*26) }, core.RGB(0x67e8f9)),
											dungeonMedallion("dungeon_6.jpg", "DC", func() string { return fmt.Sprintf("%d", 11+min(10, int(a.profileSig.Get().Clears))) }, func() string { return fmt.Sprintf("%d", 250+int(a.profileSig.Get().Clears)*34) }, core.RGB(0xfde047)),
											dungeonMedallion("dungeon_7.jpg", "AS", func() string { return fmt.Sprintf("%d", 10+min(10, int(a.profileSig.Get().Clears))) }, func() string { return fmt.Sprintf("%d", 235+int(a.profileSig.Get().Clears)*33) }, core.RGB(0x34d399)),
										},
									},
									core.View{
										Style:    core.Style{Width: core.Pt(charWinSideW)},
										Children: []core.Node{realEquipCard("char-equip-17", 17, "副手", "gear_offhand.jpg", false, false, charWinBotH)},
									},
								},
							},
						},
					},

					// Exterior Right Vertical Tabs (Paperdoll Gear / Attributes / Reputation / Currency)
					core.View{
						Style: core.Style{Padding: core.Edges{Top: 22}, Gap: 4},
						Children: []core.Node{
							exteriorTab(0, "装\n备"),
							exteriorTab(1, "属\n性"),
							exteriorTab(2, "声\n望"),
							exteriorTab(3, "货\n币"),
						},
					},

					// Warm Cream Circular Close Button overlapping top-right edge of Main Frame
					base.Button{
						TestID:  "character-close",
						OnPress: func(core.PressEvent) { a.charOpen.Set(false) },
						Style: core.Style{
							Position:       core.Absolute,
							Top:            core.Pt(10),
							Left:           core.Pt(charWinMainW - 34),
							Width:          core.Pt(26),
							Height:         core.Pt(26),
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
			}
		},
	}
}
