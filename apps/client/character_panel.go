package main

import (
	"fmt"
	"math/bits"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	charWinMainW   = 900
	charWinTabsW   = 30
	charWinTotalW  = charWinMainW + charWinTabsW // 930
	charWinTotalH  = 590
	charWinTopH    = 64  // top pad 10 + header 46 + bottom gap 8
	charWinSideTot = 274 // outer pad 12 + col 254 + inner gap 8
	charWinSideW   = 254
	charWinMidW    = charWinMainW - charWinSideTot*2 // 352
	charWinMidH    = 442
	charWinBotH    = 66
	charWinBotTot  = 84 // top gap 8 + bottom row 66 + bottom pad 10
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
		return 10.0
	}
	score := float32(max(uint16(1), prof.Level)) * 12.0
	for i, id := range prof.Equipped {
		if id == "" {
			continue
		}
		if def, ok := a.bundle.Items.Item(id); ok {
			switch {
			case def.HasTag("legendary"):
				score += 58
			case def.HasTag("epic"):
				score += 40
			case def.HasTag("rare"):
				score += 24
			default:
				score += 12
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
	baseLvl := int(max(uint16(1), prof.Level))*10 + 120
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

func (a *clientApp) charWindowOrigin() (float32, float32) {
	lw := a.logicalW
	lh := a.logicalH
	if lw <= 0 {
		lw = windowWidth
	}
	if lh <= 0 {
		lh = windowHeight
	}
	left := (lw-charWinTotalW)*0.5 + a.charWinOffX.Get()
	top := (lh-charWinTotalH)*0.5 + a.charWinOffY.Get()
	maxLeft := max(float32(0), lw-charWinTotalW)
	maxTop := max(float32(0), lh-charWinTotalH)
	if left < 0 {
		left = 0
	} else if left > maxLeft {
		left = maxLeft
	}
	if top < 0 {
		top = 0
	} else if top > maxTop {
		top = maxTop
	}
	return left, top
}

// characterModal renders a modern WoW-style 3-column Paperdoll Character Window:
// Left Equipment Column | Center Live 3D Character Studio Viewport (< > - + o) | Right Panel,
// Bottom Row (Main Hand | Dungeon Medallions | Off Hand / Relic), and Exterior Vertical Right Tabs.
func (a *clientApp) characterModal(cx *core.Scope) core.Node {
	pd := &paperdollRenderer{}
	a.paperdoll = pd
	cx.Cleanup(func() {
		if a.paperdoll == pd {
			a.paperdoll = nil
		}
	})
	equippedCard := func(testID string, slotIdx int, slotLabel string, cardH core.Points) core.Node {
		return core.View{
			TestID: testID,
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				id := prof.Equipped[slotIdx]
				_, border, _ := zhItemRarity(a.bundle, id)
				if id == "" {
					border = core.RGBA(0x475569, 0.45)
				}
				return core.Style{
					Height:       core.Pt(cardH),
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          9,
					Background:   core.RGBA(0x110e1d, 0.94),
					BorderWidth:  1.2,
					BorderColor:  border,
					CornerRadius: 6,
					Padding:      core.Symmetric(6, 8),
				}
			},
			Children: []core.Node{
				core.Image{
					SourceFunc: func() core.ImageSource {
						return itemIconSource(a.profileSig.Get().Equipped[slotIdx])
					},
					StyleFunc: func() core.Style {
						prof := a.profileSig.Get()
						_, border, _ := zhItemRarity(a.bundle, prof.Equipped[slotIdx])
						return core.Style{
							Width:        core.Pt(42),
							Height:       core.Pt(42),
							CornerRadius: 5,
							BorderWidth:  1.4,
							BorderColor:  border,
							Overflow:     core.Hidden,
						}
					},
				},
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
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
								_, border, _ := zhItemRarity(a.bundle, id)
								col := border
								if id == "" {
									col = core.RGB(0x64748b)
								}
								return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
							},
						},
						core.Text{
							ContentFunc: func() string {
								prof := a.profileSig.Get()
								id := prof.Equipped[slotIdx]
								if id == "" {
									return "未装备"
								}
								return fmt.Sprintf("%d 装等  ·  强化 %d/%d", a.itemSlotLevel(prof, slotIdx), prof.Enhance[slotIdx], progression.MaxEnhanceLevel)
							},
							Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 10, FontWeight: core.FontWeightSemibold},
						},
						core.Text{
							ContentFunc: func() string {
								id := a.profileSig.Get().Equipped[slotIdx]
								if id == "" {
									return "击败首领或锻造获取"
								}
								if s := a.itemStatsLine(id); s != "" {
									return "✦ " + s
								}
								return "✦ 基础词条"
							},
							Style: core.Style{Color: core.RGB(0x4ade80), FontSize: 9, FontWeight: core.FontWeightMedium},
						},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("char-enhance-%d", slotIdx),
					OnPress: func(core.PressEvent) {
						if a.session != nil {
							_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnhanceSlot, Arg: uint8(slotIdx)})
						}
					},
					Style: core.Style{
						Background:   core.RGBA(0x3b1f5e, 0.90),
						BorderWidth:  1,
						BorderColor:  core.RGBA(0xc084fc, 0.75),
						CornerRadius: 5,
						Padding:      core.Symmetric(4, 6),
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
							Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 10, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	// Clean dimmed paperdoll slot matching WoW's empty/cosmetic slots (like Off Hand in reference).
	cosmeticSlotCard := func(slotLabel, subLabel string, valueFn func() string, accent core.Color, cardH core.Points) core.Node {
		return core.View{
			Style: core.Style{
				Height:       core.Pt(cardH),
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          9,
				Background:   core.RGBA(0x0f0d1a, 0.88),
				BorderWidth:  1,
				BorderColor:  core.RGBA(0x4c3f7a, 0.50),
				CornerRadius: 6,
				Padding:      core.Symmetric(6, 8),
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:          core.Pt(42),
						Height:         core.Pt(42),
						Background:     core.RGBA(0x18152a, 0.95),
						BorderWidth:    1,
						BorderColor:    core.RGBA(0x64748b, 0.35),
						CornerRadius:   5,
						JustifyContent: core.JustifyCenter,
						AlignItems:     core.AlignCenter,
					},
					Children: []core.Node{
						core.Text{
							Content: slotLabel,
							Style:   core.Style{Color: core.RGB(0x64748b), FontSize: 10, FontWeight: core.FontWeightBold},
						},
					},
				},
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							ContentFunc: valueFn,
							Style:       core.Style{Color: accent, FontSize: 11, FontWeight: core.FontWeightSemibold},
						},
						core.Text{
							Content: subLabel,
							Style:   core.Style{Color: core.RGB(0x64748b), FontSize: 10},
						},
					},
				},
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
				Padding:        core.Symmetric(4, 8),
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

	// Left Paperdoll Column (6 stacked WoW gear/cosmetic cards, height 68pt each + 6pt gaps = 438pt).
	leftGearColumn := func() core.Node {
		const h = core.Points(68)
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 6},
			Children: []core.Node{
				cosmeticSlotCard("头饰", "角色外观 · 发型", func() string {
					ap := a.activeAppearance()
					names := toonchar.FemaleHairNames
					if a.activeGender()%2 == 1 {
						names = toonchar.MaleHairNames
					}
					return names[int(ap.HairStyle)%len(names)]
				}, core.RGB(0xc084fc), h),
				cosmeticSlotCard("眼瞳", "角色外观 · 眼型", func() string {
					ap := a.activeAppearance()
					return toonchar.EyeStyleNames[int(ap.EyeStyle)%len(toonchar.EyeStyleNames)]
				}, core.RGB(0x60a5fa), h),
				equippedCard("char-equip-1", 1, "护甲", h),
				cosmeticSlotCard("披风", "风之翼 · 滑翔装备", func() string {
					return "苍穹风之翼"
				}, core.RGB(0x34d399), h),
				cosmeticSlotCard("护腕", "副槽 · 探索解锁", func() string {
					return "未装备"
				}, core.RGB(0x64748b), h),
				cosmeticSlotCard("体型", "角色身高比例", func() string {
					ap := a.activeAppearance()
					return fmt.Sprintf("身高比例 %d%%", 92+int(ap.BodyScale)*4)
				}, core.RGB(0x94a3b8), h),
			},
		}
	}

	// Right Column Tab 0: Attributes (default, matching WoW "Attributes" tab!)
	rightAttributesCol := func() core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 7},
			Children: []core.Node{
				equippedCard("char-equip-2", 2, "饰品 / 圣遗物", 68),
				core.View{
					Style: core.Style{
						FlexGrow:     1,
						Background:   core.RGBA(0x110e1d, 0.94),
						BorderWidth:  1,
						BorderColor:  core.RGBA(0x4c3f7a, 0.55),
						CornerRadius: 6,
						Padding:      core.All(8),
						Gap:          3,
					},
					Children: []core.Node{
						core.Text{
							Content: "基础与战斗属性",
							Style:   core.Style{Color: core.RGB(0xfde68a), FontSize: 11, FontWeight: core.FontWeightBold},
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
						statLine("char-stat-xp", "当前升级进度", func() string {
							vm := a.hud.Get()
							next := vm.nextXP
							if next == 0 {
								next = 150
							}
							return fmt.Sprintf("%d / %d", vm.xp, next)
						}, core.RGB(0xd8b4fe)),
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID: "char-auto-equip",
									OnPress: func(core.PressEvent) {
										if a.session != nil {
											_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
										}
									},
									Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x047857, 0.90), CornerRadius: 6, Padding: core.Symmetric(6, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "一键换装", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID: "char-open-bag",
									OnPress: func(core.PressEvent) {
										a.closeAllModals()
										a.bagTab.Set(0)
										a.bagOpen.Set(true)
									},
									Style: core.Style{FlexGrow: 1, Background: core.RGBA(0x1d4ed8, 0.90), CornerRadius: 6, Padding: core.Symmetric(6, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "背包 B", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				},
			},
		}
	}

	// Right Column Tab 1: Reputation / Continent Exploration
	rightReputationCol := func() core.Node {
		repCard := func(name, sub string, curFn func() int, total int, col core.Color) core.Node {
			return core.View{
				Style: core.Style{
					Background:   core.RGBA(0x110e1d, 0.94),
					BorderWidth:  1,
					BorderColor:  core.RGBA(0x4c3f7a, 0.55),
					CornerRadius: 6,
					Padding:      core.All(10),
					Gap:          5,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
						Children: []core.Node{
							core.Text{Content: name, Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold}},
							core.Text{
								ContentFunc: func() string { return fmt.Sprintf("%d / %d", curFn(), total) },
								Style:       core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Text{Content: sub, Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10}},
					core.View{
						Style: core.Style{Width: core.Pt(232), Height: core.Pt(7), Background: core.RGBA(0x1e1b4b, 0.95), CornerRadius: 4, Overflow: core.Hidden},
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
									return core.Style{Width: core.Pt(core.Points(232 * frac)), Height: core.Pt(7), Background: col}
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

	// Right Column Tab 2: Currency & Quick Progression
	rightCurrencyCol := func() core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH), Gap: 8},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Background:   core.RGBA(0x110e1d, 0.94),
						BorderWidth:  1,
						BorderColor:  core.RGBA(0x4c3f7a, 0.55),
						CornerRadius: 6,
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
				base.Button{
					TestID: "char-jump-talent",
					OnPress: func(core.PressEvent) {
						a.closeAllModals()
						a.talentOpen.Set(true)
					},
					Style: core.Style{Background: core.RGBA(0x5b21b6, 0.90), BorderWidth: 1, BorderColor: core.RGB(0xa78bfa), CornerRadius: 7, Padding: core.Symmetric(9, 10), AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{Content: "打开天赋树 (N)", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 12, FontWeight: core.FontWeightBold}},
					},
				},
				base.Button{
					TestID: "char-jump-skills",
					OnPress: func(core.PressEvent) {
						a.closeAllModals()
						a.skillOpen.Set(true)
					},
					Style: core.Style{Background: core.RGBA(0x0f766e, 0.90), BorderWidth: 1, BorderColor: core.RGB(0x34d399), CornerRadius: 7, Padding: core.Symmetric(9, 10), AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{Content: "打开技能书 (V)", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 12, FontWeight: core.FontWeightBold}},
					},
				},
				base.Button{
					TestID: "char-jump-forge",
					OnPress: func(core.PressEvent) {
						a.closeAllModals()
						a.bagTab.Set(1)
						a.bagOpen.Set(true)
					},
					Style: core.Style{Background: core.RGBA(0x92400e, 0.90), BorderWidth: 1, BorderColor: core.RGB(0xfbbf24), CornerRadius: 7, Padding: core.Symmetric(9, 10), AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{Content: "前往碎片锻造台", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}

	// Center Live 3D Model Viewport with dedicated embedded gpu.View so dragging
	// the Character Window moves the Metal surface atomically with zero tearing.
	camBtn := func(testID, label string, onPress func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onPress() },
			Style: core.Style{
				Background:   core.RGBA(0x18152a, 0.86),
				BorderWidth:  1,
				BorderColor:  core.RGBA(0x64748b, 0.45),
				CornerRadius: 4,
				Padding:      core.Symmetric(2, 8),
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightBold}},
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
			if a.charZoom < 1.65 {
				a.charZoom = 1.65
			}
			if a.charZoom > 4.6 {
				a.charZoom = 4.6
			}
		},
		Style: core.Style{
			Width:          core.Pt(charWinMidW),
			Height:         core.Pt(charWinMidH),
			Background:     core.RGB(0x06050c),
			BorderWidth:    1.1,
			BorderColor:    core.RGBA(0x5b4d8a, 0.65),
			CornerRadius:   4,
			Overflow:       core.Hidden,
			JustifyContent: core.JustifyEnd,
			AlignItems:     core.AlignCenter,
			Padding:        core.All(8),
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
				Style: core.Style{Direction: core.Row, Gap: 6},
				Children: []core.Node{
					camBtn("char-rot-left", "<", func() { a.charOrbitYaw -= 0.42 }),
					camBtn("char-rot-right", ">", func() { a.charOrbitYaw += 0.42 }),
					camBtn("char-zoom-out", "-", func() {
						a.charZoom += 0.45
						if a.charZoom > 4.6 {
							a.charZoom = 4.6
						}
					}),
					camBtn("char-zoom-in", "+", func() {
						a.charZoom -= 0.45
						if a.charZoom < 1.65 {
							a.charZoom = 1.65
						}
					}),
					camBtn("char-cam-reset", "o", func() {
						a.charOrbitYaw = 0.0
						a.charZoom = 3.65
					}),
				},
			},
		},
	}

	// Bottom-Center Dungeon & World Boss Medallions (like WoW Mythic+ score icons under the 3D hero).
	dungeonBadge := func(code, tier string, scoreFn func() string, bg core.Color, border core.Color) core.Node {
		return core.View{
			Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, Gap: 2},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:          core.Pt(38),
						Height:         core.Pt(38),
						Background:     bg,
						BorderWidth:    1.4,
						BorderColor:    border,
						CornerRadius:   5,
						JustifyContent: core.JustifyCenter,
						AlignItems:     core.AlignCenter,
					},
					Children: []core.Node{
						core.Text{Content: tier, Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 13, FontWeight: core.FontWeightBold}},
					},
				},
				core.Text{Content: code, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 9, FontWeight: core.FontWeightBold}},
				core.Text{ContentFunc: scoreFn, Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 9}},
			},
		}
	}

	// Exterior Right Vertical Tab (sticking out on the right side of the WoW window!).
	exteriorTab := func(idx int, vertLabel string) core.Node {
		return base.Button{
			TestID:   fmt.Sprintf("char-tab-%d", idx),
			Selected: func() bool { return a.charTab.Get() == idx },
			OnPress:  func(core.PressEvent) { a.charTab.Set(idx) },
			StyleFunc: func() core.Style {
				active := a.charTab.Get() == idx
				bg := core.RGBA(0x161226, 0.92)
				border := core.RGBA(0x4c3f7a, 0.72)
				if active {
					bg = core.RGBA(0x2e2352, 0.98)
					border = core.RGB(0xc084fc)
				}
				return core.Style{
					Width:          core.Pt(charWinTabsW),
					Background:     bg,
					BorderWidth:    1.2,
					BorderColor:    border,
					CornerRadius:   6,
					Padding:        core.Symmetric(12, 4),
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
						return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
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
			// Outer wrapper: [Main WoW Window (900x590) | Exterior Right Vertical Tabs (30)], draggable via title bar
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				StyleFunc: func() core.Style {
					left, top := a.charWindowOrigin()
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
							Background:   core.RGBA(0x0b0a14, 0.98),
							BorderWidth:  1.8,
							BorderColor:  core.RGBA(0x6d5ca8, 0.88),
							CornerRadius: 9,
							Overflow:     core.Hidden,
						},
						Children: []core.Node{
							// Header Bar (drag anywhere except the close button to move window via native OnPan)
							core.View{
								TestID:        "char-titlebar",
								PanActivation: core.PanActivation{ActiveOffsetX: 2, ActiveOffsetY: 2},
								OnPan: func(ev core.PanEvent) {
									switch ev.Phase {
									case core.GestureBegan:
										a.charWinDragging = true
										a.dragging = false
										a.charWinStartX = a.charWinOffX.Get()
										a.charWinStartY = a.charWinOffY.Get()
										a.setCharWinOffset(a.charWinStartX+float32(ev.Translation.X), a.charWinStartY+float32(ev.Translation.Y))
									case core.GestureChanged:
										if a.charWinDragging {
											a.setCharWinOffset(a.charWinStartX+float32(ev.Translation.X), a.charWinStartY+float32(ev.Translation.Y))
										}
									case core.GestureEnded, core.GestureCancelled:
										a.charWinDragging = false
									}
								},
								Style: core.Style{
									Height:         core.Pt(charWinTopH),
									Background:     core.RGBA(0x0b0a14, 0.98),
									Padding:        core.Edges{Top: 10, Left: 12, Right: 12, Bottom: 8},
									JustifyContent: core.JustifyCenter,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{
											Height:         core.Pt(46),
											Direction:      core.Row,
											JustifyContent: core.JustifySpaceBetween,
											AlignItems:     core.AlignCenter,
											Background:     core.RGBA(0x110e1d, 0.96),
											BorderWidth:    1,
											BorderColor:    core.RGBA(0x4c3f7a, 0.55),
											CornerRadius:   6,
											Padding:        core.Symmetric(5, 12),
										},
										Children: []core.Node{
											core.View{
												PointerEvents: core.PointerEventsNone,
												Style:         core.Style{Gap: 1},
												Children: []core.Node{
													core.Text{
														TestID: "char-modal-name",
														ContentFunc: func() string {
															return fmt.Sprintf("%s  ·  Lv.%d", a.activeHeroName(), max(uint16(1), a.hud.Get().level))
														},
														Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 15, FontWeight: core.FontWeightBold},
													},
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															cls := a.bundle.ClassByIndex(a.activeClassIdx())
															gTag := "女"
															if a.activeGender()%2 == 1 {
																gTag = "男"
															}
															return fmt.Sprintf("Lv.%d  %s · %s（%s）", max(uint16(1), vm.level), vm.className, zhRole(cls.Role), gTag)
														},
														Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 11, FontWeight: core.FontWeightSemibold},
													},
												},
											},
											core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
												Children: []core.Node{
													// Mythic+ / Conquest Rating Box
													core.View{
														PointerEvents: core.PointerEventsNone,
														Style: core.Style{
															Direction:    core.Row,
															AlignItems:   core.AlignCenter,
															Gap:          8,
															Background:   core.RGBA(0x161226, 0.98),
															BorderWidth:  1,
															BorderColor:  core.RGBA(0x4c3f7a, 0.55),
															CornerRadius: 5,
															Padding:      core.Symmetric(4, 10),
														},
														Children: []core.Node{
															core.Text{Content: "秘境评分", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10, FontWeight: core.FontWeightMedium}},
															core.Text{
																TestID:      "char-mythic-rating",
																ContentFunc: func() string { return fmt.Sprintf("%d", a.mythicRatingScore(a.profileSig.Get())) },
																Style:       core.Style{Color: core.RGB(0xfb923c), FontSize: 16, FontWeight: core.FontWeightBold},
															},
														},
													},
													// Item Level Box
													core.View{
														PointerEvents: core.PointerEventsNone,
														Style: core.Style{
															Direction:    core.Row,
															AlignItems:   core.AlignCenter,
															Gap:          8,
															Background:   core.RGBA(0x161226, 0.98),
															BorderWidth:  1,
															BorderColor:  core.RGBA(0x4c3f7a, 0.55),
															CornerRadius: 5,
															Padding:      core.Symmetric(4, 10),
														},
														Children: []core.Node{
															core.Text{Content: "装备等级", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10, FontWeight: core.FontWeightMedium}},
															core.Text{
																TestID:      "char-item-level",
																ContentFunc: func() string { return fmt.Sprintf("%.1f", a.itemLevelScore(a.profileSig.Get())) },
																Style:       core.Style{Color: core.RGB(0xfacc15), FontSize: 16, FontWeight: core.FontWeightBold},
															},
														},
													},
													// Classic WoW Red/Gold Close Button
													base.Button{
														TestID:  "character-close",
														OnPress: func(core.PressEvent) { a.charOpen.Set(false) },
														Style: core.Style{
															Background:   core.RGB(0x991b1b),
															BorderWidth:  1.4,
															BorderColor:  core.RGB(0xfbbf24),
															CornerRadius: 5,
															Padding:      core.Symmetric(4, 9),
														},
														Children: []core.Node{
															core.Text{Content: "×", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 14, FontWeight: core.FontWeightBold}},
														},
													},
												},
											},
										},
									},
								},
							},

							// Middle 3-Column Core: Left Gear Column | Center Embedded 3D GPU Studio | Right Tabbed Panel
							core.View{
								Style: core.Style{
									Height:    core.Pt(charWinMidH),
									Direction: core.Row,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{
											Width:      core.Pt(charWinSideTot),
											Height:     core.Pt(charWinMidH),
											Background: core.RGBA(0x0b0a14, 0.98),
											Padding:    core.Edges{Left: 12, Right: 8},
										},
										Children: []core.Node{leftGearColumn()},
									},
									centerModelViewport,
									core.View{
										Style: core.Style{
											Width:      core.Pt(charWinSideTot),
											Height:     core.Pt(charWinMidH),
											Background: core.RGBA(0x0b0a14, 0.98),
											Padding:    core.Edges{Left: 8, Right: 12},
										},
										Children: []core.Node{
											core.Show{When: func() bool { return a.charTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return rightAttributesCol() }},
											core.Show{When: func() bool { return a.charTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return rightReputationCol() }},
											core.Show{When: func() bool { return a.charTab.Get() == 2 }, Then: func(*core.Scope) core.Node { return rightCurrencyCol() }},
										},
									},
								},
							},

							// Bottom Row (solid dark obsidian bottom bezel): Main Hand | Dungeon Medallions | Off Hand
							core.View{
								Style: core.Style{
									Height:     core.Pt(charWinBotTot),
									Direction:  core.Row,
									Gap:        8,
									Background: core.RGBA(0x0b0a14, 0.98),
									Padding:    core.Edges{Top: 8, Left: 12, Right: 12, Bottom: 10},
								},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Width: core.Pt(charWinSideW)},
										Children: []core.Node{equippedCard("char-equip-0", 0, "主手武器", charWinBotH)},
									},
									core.View{
										Style: core.Style{
											Width:        core.Pt(charWinMidW),
											Height:       core.Pt(charWinBotH),
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Background:   core.RGBA(0x110e1d, 0.94),
											BorderWidth:  1,
											BorderColor:  core.RGBA(0x4c3f7a, 0.50),
											CornerRadius: 6,
											Padding:      core.Symmetric(4, 6),
											Gap:          4,
										},
										Children: []core.Node{
											dungeonBadge("尖塔", "I", func() string { return fmt.Sprintf("%d", int(a.profileSig.Get().Clears)*120) }, core.RGBA(0x1e3a8a, 0.9), core.RGB(0x60a5fa)),
											dungeonBadge("寒霜", "II", func() string { return fmt.Sprintf("%d", int(a.profileSig.Get().Clears)*135) }, core.RGBA(0x164e63, 0.9), core.RGB(0x22d3ee)),
											dungeonBadge("苍穹", "III", func() string { return fmt.Sprintf("%d", int(a.profileSig.Get().Clears)*150) }, core.RGBA(0x581c87, 0.9), core.RGB(0xc084fc)),
											dungeonBadge("霜龙", "WB", func() string { return fmt.Sprintf("%d", bits.OnesCount16(a.profileSig.Get().WaypointMask)*40) }, core.RGBA(0x14532d, 0.9), core.RGB(0x4ade80)),
											dungeonBadge("巨像", "WB", func() string { return fmt.Sprintf("%d", bits.OnesCount16(a.profileSig.Get().OpenedChestMask)*25) }, core.RGBA(0x7c2d12, 0.9), core.RGB(0xfb923c)),
										},
									},
									core.View{
										Style: core.Style{Width: core.Pt(charWinSideW)},
										Children: []core.Node{
											cosmeticSlotCard("副手", "副手槽位 · 未装备", func() string { return "副手" }, core.RGB(0x64748b), charWinBotH),
										},
									},
								},
							},
						},
					},

					// Exterior Right Vertical Tabs (Attributes / Reputation / Currency)
					core.View{
						Style: core.Style{Padding: core.Edges{Top: 32}, Gap: 6},
						Children: []core.Node{
							exteriorTab(0, "属\n性"),
							exteriorTab(1, "声\n望"),
							exteriorTab(2, "货\n币"),
						},
					},
				},
			},
		},
	}
}
