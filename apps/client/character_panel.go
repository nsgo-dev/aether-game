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
)

const (
	charWinMainW   = 910
	charWinTabsW   = 28
	charWinTotalW  = charWinMainW + charWinTabsW // 938
	charWinTotalH  = 636
	charWinTopH    = 56 // top pad 6 + header 44 + bottom gap 6
	charWinSideW   = 254
	charWinMidW    = 366 // 910 - 20(outer pads) - 16(two 8pt gaps) - 508(two side cols)
	charWinMidH    = 500 // 8 cards * 59pt + 7 * 4pt gaps = 500pt
	charWinCardH   = 59
	charWinBotH    = 60
	charWinBotTot  = 76 // top gap 6 + bottom row 60 + bottom pad 10
	charDefaultZm  = float32(3.55)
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
		return 120.0
	}
	score := 120.0 + float32(max(uint16(1), prof.Level))*12.0
	for i, id := range prof.Equipped {
		if id == "" {
			continue
		}
		if def, ok := a.bundle.Items.Item(id); ok {
			switch {
			case def.HasTag("legendary"):
				score += 48
			case def.HasTag("epic"):
				score += 34
			case def.HasTag("rare"):
				score += 20
			default:
				score += 10
			}
		}
		score += float32(prof.Enhance[i]) * 4.5
	}
	return score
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

	const (
		colEpic     = 0xc084fc
		colRare     = 0x60a5fa
		colUncommon = 0x4ade80
		colLegend   = 0xf59e0b
		colEnchant  = 0x4ade80
	)

	// liveGearCard renders a real gameplay-backed equipment slot (0=MainHand, 1=Chest/Armor, 2=Trinket).
	// Pressing the card directly enhances that slot (clean WoW aesthetic without a bulky inline button).
	liveGearCard := func(testID string, slotIdx int, fallbackName, iconArt string, chevronLeft, chevronRight bool, cardH core.Points) core.Node {
		chev := func(glyph string) core.Node {
			return core.Text{
				Content: glyph,
				Style:   core.Style{Color: core.RGB(0x6e59a8), FontSize: 9, FontWeight: core.FontWeightBold},
			}
		}

		children := make([]core.Node, 0, 4)
		if chevronLeft {
			children = append(children, chev("<"))
		}
		children = append(children,
			core.Image{
				SourceFunc: func() core.ImageSource {
					if slotIdx == 0 {
						return artImageSource("icon_weapon.jpg")
					}
					return artImageSource(iconArt)
				},
				StyleFunc: func() core.Style {
					prof := a.profileSig.Get()
					id := prof.Equipped[slotIdx]
					_, border, _ := zhItemRarity(a.bundle, id)
					if id == "" {
						border = core.RGB(0x475569)
					}
					return core.Style{
						Width:        core.Pt(42),
						Height:       core.Pt(42),
						CornerRadius: 2,
						BorderWidth:  1.4,
						BorderColor:  border,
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
								return fallbackName
							}
							return zhItemByID(a.bundle, id)
						},
						StyleFunc: func() core.Style {
							id := a.profileSig.Get().Equipped[slotIdx]
							_, border, _ := zhItemRarity(a.bundle, id)
							col := border
							if id == "" {
								col = core.RGB(0x64748b)
							}
							return core.Style{
								Color:         col,
								FontSize:      10.5,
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
							return fmt.Sprintf("%d 装等  ·  %s %d/%d", a.itemSlotLevel(prof, slotIdx), tier, prof.Enhance[slotIdx]+1, progression.MaxEnhanceLevel+1)
						},
						Style: core.Style{
							Color:         core.RGB(0xe2e8f0),
							FontSize:      9.5,
							FontWeight:    core.FontWeightSemibold,
							NumberOfLines: 1,
							TextOverflow:  core.EllipsizeTail,
						},
					},
					core.Text{
						ContentFunc: func() string {
							id := a.profileSig.Get().Equipped[slotIdx]
							if id == "" {
								return "击败首领或锻造获取"
							}
							if s := a.itemStatsLine(id); s != "" {
								return "✦ 附魔 · " + s + "（点击强化）"
							}
							return "✦ 附魔 · 点击强化此部位"
						},
						Style: core.Style{
							Color:         core.RGB(colEnchant),
							FontSize:      8.5,
							FontWeight:    core.FontWeightMedium,
							NumberOfLines: 1,
							TextOverflow:  core.EllipsizeTail,
						},
					},
				},
			},
		)
		if chevronRight {
			children = append(children, chev(">"))
		}

		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				if a.session != nil {
					_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnhanceSlot, Arg: uint8(slotIdx)})
				}
			},
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				id := prof.Equipped[slotIdx]
				border := core.RGB(0x3a2e5c)
				if id != "" {
					_, rar, _ := zhItemRarity(a.bundle, id)
					border = rar
				}
				return core.Style{
					Height:       core.Pt(cardH),
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          6,
					Background:   core.RGB(0x0d0b16),
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 3,
					Padding:      core.Edges{Top: 4, Bottom: 4, Left: 4, Right: 6},
				}
			},
			Children: children,
		}
	}

	// paperdollGearCard renders a themed WoW armor/accessory slot with crisp painted icon,
	// dynamic level-scaled ilvl, Myth/Hero track, and green enchant/gem line.
	paperdollGearCard := func(iconArt string, nameFn func() string, ilvlOffset int, track string, enchant string, rarityHex uint32, cardBorderHex uint32, chevronLeft, chevronRight bool) core.Node {
		chev := func(glyph string) core.Node {
			return core.Text{
				Content: glyph,
				Style:   core.Style{Color: core.RGB(0x6e59a8), FontSize: 9, FontWeight: core.FontWeightBold},
			}
		}

		children := make([]core.Node, 0, 4)
		if chevronLeft {
			children = append(children, chev("<"))
		}
		children = append(children,
			core.Image{
				Source: artImageSource(iconArt),
				Style: core.Style{
					Width:        core.Pt(42),
					Height:       core.Pt(42),
					CornerRadius: 2,
					BorderWidth:  1.4,
					BorderColor:  core.RGB(rarityHex),
					Overflow:     core.Hidden,
				},
			},
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
				Children: []core.Node{
					core.Text{
						ContentFunc: nameFn,
						Style: core.Style{
							Color:         core.RGB(rarityHex),
							FontSize:      10.5,
							FontWeight:    core.FontWeightBold,
							NumberOfLines: 1,
							TextOverflow:  core.EllipsizeTail,
						},
					},
					core.Text{
						ContentFunc: func() string {
							if ilvlOffset <= 0 {
								return track
							}
							prof := a.profileSig.Get()
							ilvl := int(max(uint16(1), prof.Level))*10 + ilvlOffset + int(prof.Clears)*4
							return fmt.Sprintf("%d 装等  ·  %s", ilvl, track)
						},
						Style: core.Style{
							Color:         core.RGB(0xe2e8f0),
							FontSize:      9.5,
							FontWeight:    core.FontWeightSemibold,
							NumberOfLines: 1,
							TextOverflow:  core.EllipsizeTail,
						},
					},
					core.Text{
						Content: enchant,
						Style: core.Style{
							Color:         core.RGB(colEnchant),
							FontSize:      8.5,
							FontWeight:    core.FontWeightMedium,
							NumberOfLines: 1,
							TextOverflow:  core.EllipsizeTail,
						},
					},
				},
			},
		)
		if chevronRight {
			children = append(children, chev(">"))
		}

		return core.View{
			Style: core.Style{
				Height:       core.Pt(charWinCardH),
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          6,
				Background:   core.RGB(0x0d0b16),
				BorderWidth:  1,
				BorderColor:  core.RGB(cardBorderHex),
				CornerRadius: 3,
				Padding:      core.Edges{Top: 4, Bottom: 4, Left: 4, Right: 6},
			},
			Children: children,
		}
	}

	classGearName := func(vanguard, cleric, arcanist string) func() string {
		return func() string {
			switch a.activeClassIdx() % 3 {
			case 0:
				return vanguard
			case 1:
				return cleric
			default:
				return arcanist
			}
		}
	}

	// Left Paperdoll Column: 8 classic WoW slots (Head, Neck, Shoulder, Back, Chest, Shirt, Tabard, Wrist)
	leftGearColumn := func() core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 4},
			Children: []core.Node{
				paperdollGearCard("gear_helm.jpg", classGearName("星辉圣殿战盔", "苍林光辉之冠", "以太星穹兜帽"), 248, "神话 6/6", "✦ 附魔头盔 · 强化星辉咒印", colEpic, 0x3b2d5e, true, false),
				paperdollGearCard("gear_neck.jpg", func() string { return "苍蓝弦月吊坠" }, 236, "英雄 2/6", "◆ 镶嵌 · 恒辉风神钻石", colEpic, 0x3b2d5e, true, false),
				paperdollGearCard("gear_shoulder.jpg", classGearName("狮心重铸护肩", "翠叶晨露护肩", "星流织纹护肩"), 244, "英雄 6/6", "✦ 附魔护肩 · 银月铭文", colEpic, 0x3b2d5e, true, false),
				paperdollGearCard("gear_cloak.jpg", func() string { return "绯红风之翼披风" }, 238, "英雄 3/6", "✦ 附魔披风 · 疾风滑翔", colEpic, 0x3b2d5e, true, false),
				liveGearCard("char-equip-1", 1, "护甲 · 胸甲", "gear_chest.jpg", true, false, charWinCardH),
				paperdollGearCard("gear_shirt.jpg", func() string { return "月丝礼服衬衣" }, 0, "外观衬衣 · 蒙德织坊", "✦ 角色时装槽位", colUncommon, 0x22c55e, true, false),
				paperdollGearCard("gear_tabard.jpg", func() string { return "以太骑士团战袍" }, 0, "荣耀战袍 · 声望崇拜", "✦ 风起大陆声望徽记", colEpic, 0x3b2d5e, true, false),
				paperdollGearCard("gear_wrist.jpg", classGearName("秘银符文护腕", "圣愈鎏金护腕", "虚空织光护腕"), 246, "神话 4/6", "✦ 附魔护腕 · 吸血 +3%", colEpic, 0x3b2d5e, true, false),
			},
		}
	}

	// Right Paperdoll Column (Default Tab 0): 8 classic WoW slots (Hands, Waist, Legs, Feet, Ring 1, Ring 2, Trinket 1, Trinket 2)
	rightGearColumn := func() core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 4},
			Children: []core.Node{
				paperdollGearCard("gear_hands.jpg", classGearName("龙鳞战意护手", "林荫复苏手套", "秘焰星痕手套"), 234, "勇士 4/6", "✦ 附魔手套 · 急速 +42", colEpic, 0x3b2d5e, false, true),
				paperdollGearCard("gear_waist.jpg", func() string { return "黑曜星石束带" }, 240, "英雄 3/6", "◆ 镶嵌 · 暴击琥珀石", colEpic, 0x3b2d5e, false, true),
				paperdollGearCard("gear_legs.jpg", classGearName("深蓝圣殿护腿", "森语长青护腿", "苍穹奥术护腿"), 246, "英雄 6/6", "✦ 护腿片 · 主属性 +41 体力 +115", colEpic, 0x3b2d5e, false, true),
				paperdollGearCard("gear_feet.jpg", func() string { return "银翼追风战靴" }, 235, "英雄 1/6", "✦ 附魔战靴 · 迅捷行军", colEpic, 0x3b2d5e, false, true),
				paperdollGearCard("gear_ring1.jpg", func() string { return "炽红秘印之戒" }, 232, "勇士 3/6", "◆ 附魔戒指 · 精通 +36", colEpic, 0x3b2d5e, false, true),
				paperdollGearCard("gear_ring2.jpg", func() string { return "紫晶星流指环" }, 240, "英雄 3/6", "◆ 附魔戒指 · 暴击 +38", colEpic, 0x3b2d5e, false, true),
				liveGearCard("char-equip-2", 2, "饰品 · 圣遗物", "gear_trinket1.jpg", false, true, charWinCardH),
				paperdollGearCard("gear_trinket2.jpg", func() string { return "余烬凤羽护符" }, 242, "英雄 3/6", "✦ 触发 · 元素爆发伤害 +12%", colEpic, 0x3b2d5e, false, true),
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
				Padding:        core.Symmetric(5, 8),
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					Style:   core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11, FontWeight: core.FontWeightMedium},
				},
				core.Text{
					ContentFunc: valFn,
					Style:       core.Style{Color: valCol, FontSize: 12, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	// Right Column Tab 1: Attributes Drawer
	rightAttributesCol := func() core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 8},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						FlexGrow:     1,
						Background:   core.RGB(0x0d0b16),
						BorderWidth:  1,
						BorderColor:  core.RGB(0x3b2d5e),
						CornerRadius: 3,
						Padding:      core.All(10),
						Gap:          4,
					},
					Children: []core.Node{
						core.Text{
							Content: "角色战斗属性",
							Style:   core.Style{Color: core.RGB(0xfde68a), FontSize: 12, FontWeight: core.FontWeightBold},
						},
						statLine("char-stat-hp", "生命值上限", func() string {
							return fmt.Sprintf("%d (+%d)", a.hud.Get().selfMaxHP, a.profileSig.Get().BonusHP)
						}, core.RGB(0x4ade80)),
						statLine("char-stat-mp", "法力值上限", func() string {
							return fmt.Sprintf("%d", a.hud.Get().selfMaxMP)
						}, core.RGB(0x38bdf8)),
						statLine("char-stat-power", "攻击强度加成", func() string {
							return fmt.Sprintf("+%d", a.profileSig.Get().BonusPower)
						}, core.RGB(0xfb923c)),
						statLine("char-stat-stamina", "体力上限", func() string {
							return fmt.Sprintf("%.0f", a.hud.Get().selfMaxStam)
						}, core.RGB(0xfbbf24)),
						statLine("char-stat-speed", "移动速度加成", func() string {
							return fmt.Sprintf("+%.1f", a.profileSig.Get().BonusSpeed)
						}, core.RGB(0xe2e8f0)),
						statLine("char-stat-talents", "可分配天赋点", func() string {
							return fmt.Sprintf("%d 点", a.hud.Get().talentPoints)
						}, core.RGB(0xc084fc)),
						statLine("char-stat-xp", "升级经验进度", func() string {
							vm := a.hud.Get()
							next := vm.nextXP
							if next == 0 {
								next = 150
							}
							return fmt.Sprintf("%d / %d", vm.xp, next)
						}, core.RGB(0xd8b4fe)),
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6, Padding: core.Edges{Top: 8}},
							Children: []core.Node{
								base.Button{
									TestID: "char-auto-equip",
									OnPress: func(core.PressEvent) {
										if a.session != nil {
											_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
										}
									},
									Style: core.Style{FlexGrow: 1, Background: core.RGB(0x1f1938), BorderWidth: 1, BorderColor: core.RGB(0x6e54b5), CornerRadius: 3, Padding: core.Symmetric(7, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "一键换装", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID: "char-open-bag",
									OnPress: func(core.PressEvent) {
										a.closeAllModals()
										a.bagTab.Set(0)
										a.bagOpen.Set(true)
									},
									Style: core.Style{FlexGrow: 1, Background: core.RGB(0x1f1938), BorderWidth: 1, BorderColor: core.RGB(0x6e54b5), CornerRadius: 3, Padding: core.Symmetric(7, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "背包 B", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightBold}},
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
					Background:   core.RGB(0x0d0b16),
					BorderWidth:  1,
					BorderColor:  core.RGB(0x3b2d5e),
					CornerRadius: 3,
					Padding:      core.All(10),
					Gap:          5,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
						Children: []core.Node{
							core.Text{Content: name, Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 11.5, FontWeight: core.FontWeightBold}},
							core.Text{
								ContentFunc: func() string { return fmt.Sprintf("%d / %d", curFn(), total) },
								Style:       core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Text{Content: sub, Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 9.5}},
					core.View{
						Style: core.Style{Width: core.Pt(232), Height: core.Pt(6), Background: core.RGB(0x1a1530), CornerRadius: 2, Overflow: core.Hidden},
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
									return core.Style{Width: core.Pt(core.Points(232 * frac)), Height: core.Pt(6), Background: col}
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
				repCard("风起大陆 · 传送锚点", "七天神像与区域传送点", func() int { return bits.OnesCount16(a.profileSig.Get().WaypointMask) }, len(world.Waypoints), core.RGB(0x38bdf8)),
				repCard("大世界秘境宝箱", "四地貌野外宝箱收集", func() int { return bits.OnesCount16(a.profileSig.Get().OpenedChestMask) }, len(world.Chests), core.RGB(0xfbbf24)),
				repCard("散失的风神瞳", "每枚永久 +10 体力上限", func() int { return bits.OnesCount16(a.profileSig.Get().OculiMask) }, len(world.Oculi), core.RGB(0x34d399)),
				repCard("团队副本征服", "已完成首领击杀进度", func() int { return min(10, int(a.profileSig.Get().Clears)) }, 10, core.RGB(0xc084fc)),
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
					Background:   core.RGB(0x171329),
					BorderWidth:  1,
					BorderColor:  core.RGB(0x5b4696),
					CornerRadius: 3,
					Padding:      core.Symmetric(8, 10),
					AlignItems:   core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{Content: label, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11.5, FontWeight: core.FontWeightBold}},
				},
			}
		}
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 8},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Background:   core.RGB(0x0d0b16),
						BorderWidth:  1,
						BorderColor:  core.RGB(0x3b2d5e),
						CornerRadius: 3,
						Padding:      core.All(10),
						Gap:          6,
					},
					Children: []core.Node{
						core.Text{Content: "角色货币与消耗品", Style: core.Style{Color: core.RGB(0xfde68a), FontSize: 12, FontWeight: core.FontWeightBold}},
						statLine("char-cur-gold", "金币", func() string { return fmt.Sprintf("%d G", a.profileSig.Get().Gold) }, core.RGB(0xfde047)),
						statLine("char-cur-shards", "以太碎片", func() string { return fmt.Sprintf("%d 枚", shardCountInProfile(a.profileSig.Get())) }, core.RGB(0xc084fc)),
						statLine("char-cur-hppot", "生命药水 (Q)", func() string { return fmt.Sprintf("%d 瓶", bagItemCount(a.profileSig.Get(), "health-potion")) }, core.RGB(0xf87171)),
						statLine("char-cur-mppot", "法力药水 (7)", func() string { return fmt.Sprintf("%d 瓶", bagItemCount(a.profileSig.Get(), "mana-potion")) }, core.RGB(0x60a5fa)),
					},
				},
				navBtn("char-jump-talent", "打开天赋树 (N)", func() { a.closeAllModals(); a.talentOpen.Set(true) }),
				navBtn("char-jump-skills", "打开技能书 (V)", func() { a.closeAllModals(); a.skillOpen.Set(true) }),
				navBtn("char-jump-forge", "前往碎片锻造台", func() { a.closeAllModals(); a.bagTab.Set(1); a.bagOpen.Set(true) }),
			},
		}
	}

	// Minimal borderless WoW camera glyph buttons (<  >  -  +  o) floating over pitch-black studio floor.
	camBtn := func(testID, label string, onPress func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onPress() },
			Style: core.Style{
				Padding: core.Symmetric(2, 7),
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 12, FontWeight: core.FontWeightBold}},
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
			Background:     core.RGB(0x040408),
			BorderWidth:    1,
			BorderColor:    core.RGB(0x3a2e5c),
			CornerRadius:   2,
			Overflow:       core.Hidden,
			JustifyContent: core.JustifyEnd,
			AlignItems:     core.AlignCenter,
			Padding:        core.Edges{Bottom: 6},
		},
		Children: []core.Node{
			gpu.View(cx, gpu.ViewProps{
				TestID:          "char-3d-gpu",
				DepthFormat:     gpu.FormatDepth24Plus,
				RetainResources: true,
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
						Width:          core.Pt(38),
						Height:         core.Pt(38),
						BorderWidth:    1,
						BorderColor:    core.RGB(0x524180),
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
									Style:       core.Style{Color: tierCol, FontSize: 15, FontWeight: core.FontWeightBold},
								},
							},
						},
					},
				},
				core.Text{Content: code, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 8.5, FontWeight: core.FontWeightBold}},
				core.Text{ContentFunc: scoreFn, Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 8.5}},
			},
		}
	}

	// Dimmed WoW Off Hand empty slot (matching bottom-right of reference screenshot)
	offHandCard := core.View{
		Style: core.Style{
			Width:        core.Pt(charWinSideW),
			Height:       core.Pt(charWinBotH),
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          8,
			Background:   core.RGB(0x0d0b16),
			BorderWidth:  1,
			BorderColor:  core.RGB(0x3a2e5c),
			CornerRadius: 3,
			Padding:      core.Edges{Top: 4, Bottom: 4, Left: 8, Right: 8},
		},
		Children: []core.Node{
			core.Image{
				Source: artImageSource("gear_offhand.jpg"),
				Style: core.Style{
					Width:        core.Pt(42),
					Height:       core.Pt(42),
					CornerRadius: 2,
					BorderWidth:  1,
					BorderColor:  core.RGB(0x3f3a52),
					Overflow:     core.Hidden,
				},
			},
			core.Text{
				Content: "副手",
				Style:   core.Style{Color: core.RGB(0x64748b), FontSize: 11, FontWeight: core.FontWeightMedium},
			},
		},
	}

	// Exterior Right Vertical Tab (flush against right edge of the obsidian frame!)
	exteriorTab := func(idx int, vertLabel string) core.Node {
		return base.Button{
			TestID:   fmt.Sprintf("char-tab-%d", idx),
			Selected: func() bool { return a.charTab.Get() == idx },
			OnPress:  func(core.PressEvent) { a.charTab.Set(idx) },
			StyleFunc: func() core.Style {
				active := a.charTab.Get() == idx
				bg := core.RGB(0x1b1633)
				border := core.RGB(0x4c3b7a)
				if active {
					bg = core.RGB(0x31255c)
					border = core.RGB(0x9f7aea)
				}
				return core.Style{
					Width:          core.Pt(charWinTabsW),
					Background:     bg,
					BorderWidth:    1,
					BorderColor:    border,
					CornerRadius:   4,
					Padding:        core.Symmetric(12, 3),
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: vertLabel,
					StyleFunc: func() core.Style {
						col := core.RGB(0x94a3b8)
						if a.charTab.Get() == idx {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	return core.View{
		TestID:        "character-modal",
		PointerEvents: core.PointerEventsBoxNone,
		OnLayout: func(b core.Bounds) {
			if b.Size.Width > 0 && b.Size.Height > 0 {
				a.logicalW = float32(b.Size.Width)
				a.logicalH = float32(b.Size.Height)
			}
		},
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
		},
		Children: []core.Node{
			// Outer wrapper: [Main WoW Obsidian Frame (910x636) | Exterior Right Vertical Tabs (28)] + Corner Red/Gold Close X
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				StyleFunc: func() core.Style {
					left, top := a.windowOrigin(a.charWin)
					return core.Style{
						Position:   core.Absolute,
						Left:       core.Pt(core.Points(left)),
						Top:        core.Pt(core.Points(top)),
						Width:      core.Pt(charWinTotalW),
						Height:     core.Pt(charWinTotalH),
						Direction:  core.Row,
						AlignItems: core.AlignStart,
					}
				},
				Children: []core.Node{
					// Main Obsidian WoW Paperdoll Frame
					core.View{
						Style: core.Style{
							Width:        core.Pt(charWinMainW),
							Height:       core.Pt(charWinTotalH),
							Background:   core.RGB(0x0a0812),
							BorderWidth:  1.5,
							BorderColor:  core.RGB(0x6e54b5),
							CornerRadius: 4,
							Overflow:     core.Hidden,
						},
						Children: []core.Node{
							// Header Bar (drag anywhere to move window via native OnPan)
							core.View{
								TestID:        "char-titlebar",
								PanActivation: core.PanActivation{ActiveOffsetX: 2, ActiveOffsetY: 2},
								OnPan:         a.windowTitlePan(a.charWin),
								Style: core.Style{
									Height:         core.Pt(charWinTopH),
									Padding:        core.Edges{Top: 6, Left: 10, Right: 10, Bottom: 6},
									JustifyContent: core.JustifyCenter,
								},
								Children: []core.Node{
									core.View{
										PointerEvents: core.PointerEventsNone,
										Style: core.Style{
											Height:         core.Pt(44),
											Direction:      core.Row,
											JustifyContent: core.JustifySpaceBetween,
											AlignItems:     core.AlignCenter,
											Background:     core.RGB(0x0d0b16),
											BorderWidth:    1,
											BorderColor:    core.RGB(0x3a2e5c),
											CornerRadius:   2,
											Padding:        core.Edges{Top: 4, Bottom: 4, Left: 12, Right: 22},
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
														Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 14, FontWeight: core.FontWeightBold},
													},
													core.View{
														Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter},
														Children: []core.Node{
															core.Text{
																TestID: "char-modal-level",
																ContentFunc: func() string {
																	return fmt.Sprintf("Lv.%d", max(uint16(1), a.hud.Get().level))
																},
																Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightSemibold},
															},
															core.Text{
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	cls := a.bundle.ClassByIndex(a.activeClassIdx())
																	return fmt.Sprintf("%s · %s", zhRole(cls.Role), vm.className)
																},
																Style: core.Style{Color: core.RGB(0xf59e0b), FontSize: 11, FontWeight: core.FontWeightBold},
															},
														},
													},
												},
											},
											core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
												Children: []core.Node{
													// Mythic+ Rating Box (2-line label left, big orange numeral right)
													core.View{
														Style: core.Style{
															Direction:    core.Row,
															AlignItems:   core.AlignCenter,
															Gap:          12,
															Background:   core.RGB(0x110e1c),
															BorderWidth:  1,
															BorderColor:  core.RGB(0x3a2e5c),
															CornerRadius: 2,
															Padding:      core.Symmetric(3, 10),
														},
														Children: []core.Node{
															core.Text{Content: "秘境\n评分", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 8.5, FontWeight: core.FontWeightMedium}},
															core.Text{
																TestID:      "char-mythic-rating",
																ContentFunc: func() string { return fmt.Sprintf("%d", a.mythicRatingScore(a.profileSig.Get())) },
																Style:       core.Style{Color: core.RGB(0xfb923c), FontSize: 17, FontWeight: core.FontWeightBold},
															},
														},
													},
													// Item Level Box (2-line label left, big gold numeral right)
													core.View{
														Style: core.Style{
															Direction:    core.Row,
															AlignItems:   core.AlignCenter,
															Gap:          12,
															Background:   core.RGB(0x110e1c),
															BorderWidth:  1,
															BorderColor:  core.RGB(0x3a2e5c),
															CornerRadius: 2,
															Padding:      core.Symmetric(3, 10),
														},
														Children: []core.Node{
															core.Text{Content: "装备\n等级", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 8.5, FontWeight: core.FontWeightMedium}},
															core.Text{
																TestID:      "char-item-level",
																ContentFunc: func() string { return fmt.Sprintf("%.1f", a.itemLevelScore(a.profileSig.Get())) },
																Style:       core.Style{Color: core.RGB(0xfacc15), FontSize: 17, FontWeight: core.FontWeightBold},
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
									Padding:   core.Symmetric(0, 10),
									Gap:       8,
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
									Gap:        8,
									Padding:    core.Edges{Top: 6, Left: 10, Right: 10, Bottom: 8},
								},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Width: core.Pt(charWinSideW)},
										Children: []core.Node{liveGearCard("char-equip-0", 0, "主手武器", "icon_weapon.jpg", false, false, charWinBotH)},
									},
									core.View{
										Style: core.Style{
											Width:      core.Pt(charWinMidW),
											Height:     core.Pt(charWinBotH),
											Direction:  core.Row,
											AlignItems: core.AlignCenter,
											Gap:        5,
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
									offHandCard,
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

					// Classic WoW Corner Red/Gold Close Button overlapping top-right edge of Main Frame
					base.Button{
						TestID:  "character-close",
						OnPress: func(core.PressEvent) { a.charOpen.Set(false) },
						Style: core.Style{
							Position:       core.Absolute,
							Top:            core.Pt(1),
							Left:           core.Pt(charWinMainW - 21),
							Width:          core.Pt(22),
							Height:         core.Pt(22),
							Background:     core.RGB(0x8c1d18),
							BorderWidth:    1.4,
							BorderColor:    core.RGB(0xd9a74a),
							CornerRadius:   3,
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{
							core.Text{Content: "×", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 13, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}
}
