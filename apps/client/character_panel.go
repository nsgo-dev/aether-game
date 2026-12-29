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
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const (
	charWinMainW  = 716
	charWinTabsW  = 24
	charWinTotalW = charWinMainW + charWinTabsW // 740
	charWinTotalH = 526
	charWinTopH   = 48 // top pad 5 + header 38 + bottom gap 5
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

func (a *clientApp) activeGearVisual() uint16 {
	if a.hasCachedGear {
		return a.cachedGearVis
	}
	if prof := a.profileSig.Get(); prof != nil {
		return protocol.GearVisualFromEquipped(prof.Equipped, a.activeClassIdx())
	}
	if a.hasSnap && a.session != nil {
		localPeer := a.session.PeerID()
		for _, p := range a.lastSnap.Players {
			if p.PeerID == localPeer {
				return p.GearVisual
			}
		}
	}
	return 0
}

func (a *clientApp) activeEquipped() *[protocol.EquipSlots]string {
	if prof := a.profileSig.Get(); prof != nil {
		eq := prof.Equipped
		return &eq
	}
	return nil
}

func (a *clientApp) unlockedOutfitsMask() uint16 {
	if prof := a.profileSig.Get(); prof != nil {
		return prof.UnlockedOutfits
	}
	return protocol.DefaultUnlockedOutfits
}

func (a *clientApp) equipOrUnlockOutfit(outfitIdx uint8) {
	if int(outfitIdx) >= len(aeloriaOutfits) || a.session == nil {
		return
	}
	def := aeloriaOutfits[outfitIdx]
	mask := a.unlockedOutfitsMask()
	if mask&(1<<outfitIdx) != 0 {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSetOutfit, Arg: outfitIdx})
		return
	}
	if cur := a.crystals.Get(); a.activeEconomy() != nil && cur < def.crystalCost {
		a.appendLocalSystemChat(fmt.Sprintf("解锁「%s」需要 %d 枚星辉结晶（当前 %d 枚）", def.name, def.crystalCost, cur))
		return
	}
	// The server deducts the crystals and reports the result as a notice; the balance follows the next profile.
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUnlockOutfit, Arg: outfitIdx})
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
	rating += bits.OnesCount16(prof.SkyseedMask) * 30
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

// characterModal renders an MMO-style 18-slot obsidian Paperdoll
// Character Window: Left 8 Gear Cards | Tall Live 3D Studio Viewport | Right 8 Gear Cards
// (or Attributes/Reputation/Currency via exterior vertical tabs), Bottom Row
// (Main Hand | 8 Keystone Dungeon Medallions | Off Hand), and top-right Red/Gold Close button.
func (a *clientApp) characterModal(cx *core.Scope) core.Node {
	pd := &paperdollRenderer{}
	// pdDevice is the device still to set pd up on: setup waits for the hero, which a resumed session can still be downloading.
	var pdDevice *gpu.Device
	setupPaperdoll := func() {
		if pdDevice == nil || modelAssetPending(heroModelFile) {
			return
		}
		dev := pdDevice
		pdDevice = nil
		if err := pd.setup(cx, dev, a.opts.avatarPath); err != nil {
			a.gpuStatus.Set(fmt.Sprintf("Paperdoll GPU setup failed: %v", err))
		}
	}
	a.paperdoll = pd
	cx.Cleanup(func() {
		if a.paperdoll == pd {
			a.paperdoll = nil
		}
	})

	colEnchant := aeSeaGreen

	// realEquipCard binds every one of the 18 paperdoll slots directly to prof.Equipped[slotIdx].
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
							prof := a.profileSig.Get()
							id := prof.Equipped[slotIdx]
							if id == "" {
								return ""
							}
							var parts []string
							if e, ok := progression.EnchantByID(prof.Enchants[slotIdx]); ok {
								parts = append(parts, "✦"+e.ShortTag)
							}
							if g, ok := progression.GemByID(prof.Gems[slotIdx]); ok {
								parts = append(parts, "◆"+g.ShortName)
							}
							if len(parts) > 0 {
								out := parts[0]
								for _, p := range parts[1:] {
									out += " · " + p
								}
								return out
							}
							if s := a.itemStatsLine(id); s != "" {
								return "✦ " + s
							}
							return ""
						},
						StyleFunc: func() core.Style {
							prof := a.profileSig.Get()
							col := aeTextSubOnCr
							if prof.Equipped[slotIdx] != "" {
								if prof.Enchants[slotIdx] != 0 {
									col = colEnchant
								} else if g, ok := progression.GemByID(prof.Gems[slotIdx]); ok {
									col = core.RGB(g.ColorRGB)
								} else {
									col = colEnchant
								}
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
				if a.charTab.Get() == 5 {
					a.forgeSlot.Set(slotIdx)
					return
				}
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
			StyleFunc: func() core.Style {
				selected := a.charTab.Get() == 5 && a.forgeSlot.Get() == slotIdx
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if selected {
					bg = aeCreamAlt
					border = aeGoldBorder
					bw = 1.6
				}
				return core.Style{
					Height:       core.Pt(cardH),
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          5,
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 8,
					Padding:      core.Edges{Top: 3, Bottom: 3, Left: 5, Right: 5},
				}
			},
			Children: children,
		}
	}

	// Left Paperdoll Column: 8 real slots (Head, Neck, Shoulder, Back, Chest, Shirt, Tabard, Wrist)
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

	// Right Paperdoll Column (Default Tab 0): 8 real slots (Hands, Waist, Legs, Feet, Ring 1, Ring 2, Trinket 1, Trinket 2)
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

	// hintStatLine is statLine whose label ends with action's live control (inputHint), e.g. "生命药水 (Q)".
	hintStatLine := func(testID, label, action string, valFn func() string, valCol core.Color) core.Node {
		return core.View{
			TestID: testID,
			Style:  core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Background: aeCreamAlt, CornerRadius: 7, Padding: core.Symmetric(6, 9)},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string { return label + " (" + a.inputHint(action) + ")" },
					Style:       core.Style{Color: aeTextMutedOnCr, FontSize: 11, FontWeight: core.FontWeightMedium},
				},
				core.Text{
					ContentFunc: valFn,
					Style:       core.Style{Color: valCol, FontSize: 12, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	// serverStat shows one of the server-computed combat stats (combat_rules.yaml formulas and caps) sent in the profile's ExtTagCombatStats; "—" until the first one arrives.
	serverStat := func(testID, labelKey string, valFn func(protocol.CombatStatsView) string, valCol core.Color) core.Node {
		return statLine(testID, tr(labelKey), func() string {
			if !a.combatUI.hasStats.Get() {
				return "—"
			}
			return valFn(a.combatUI.stats.Get())
		}, valCol)
	}

	// Right Column Tab 1: Attributes Drawer
	rightAttributesCol := func() core.Node {
		return core.Scroll{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH)},
			Children: []core.Node{
				core.View{
					Style: core.Style{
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
						statLine("char-combat-score", "综合战力评分", func() string {
							prof := a.profileSig.Get()
							vm := a.hud.Get()
							score := int(vm.selfMaxHP)/2 + int(prof.BonusPower)*6 + int(prof.BonusCritPct)*14 + int(prof.BonusCDRPct)*12 + int(a.itemLevelScore(prof)*2)
							return fmt.Sprintf("%d", score)
						}, aeGoldDarkText),
						statLine("char-stat-hp", "生命值上限", func() string {
							return fmt.Sprintf("%d (+%d)", a.hud.Get().selfMaxHP, a.profileSig.Get().BonusHP)
						}, aeSeaGreen),
						statLine("char-stat-mp", "法力值上限", func() string {
							return fmt.Sprintf("%d", a.hud.Get().selfMaxMP)
						}, aeBlue600),
						statLine("char-stat-power", "攻击强度加成", func() string {
							return fmt.Sprintf("+%d", a.profileSig.Get().BonusPower)
						}, aeAmber700),
						serverStat("char-stat-crit", "charstat.crit", func(s protocol.CombatStatsView) string {
							return fmt.Sprintf("%.1f%%", s.CritChance*100)
						}, aeRed600),
						serverStat("char-stat-critdmg", "charstat.critdmg", func(s protocol.CombatStatsView) string {
							return fmt.Sprintf("×%.2f", s.CritDamage)
						}, aeRed600),
						serverStat("char-stat-attack", "charstat.attack", func(s protocol.CombatStatsView) string {
							return fmt.Sprintf("%.0f", s.Attack)
						}, aeAmber700),
						serverStat("char-stat-healing", "charstat.healing", func(s protocol.CombatStatsView) string {
							return fmt.Sprintf("%.0f", s.Healing)
						}, aeSeaGreen),
						serverStat("char-stat-defense", "charstat.defense", func(s protocol.CombatStatsView) string {
							return a.tr("charstat.defense.value", s.Defense, s.Mitigation*100)
						}, aeNavy),
						serverStat("char-stat-dodge", "charstat.dodge", func(s protocol.CombatStatsView) string {
							return fmt.Sprintf("%.1f%%", s.Dodge*100)
						}, aeNavy),
						serverStat("char-stat-haste", "charstat.haste", func(s protocol.CombatStatsView) string {
							return fmt.Sprintf("%.1f%%", s.Haste*100)
						}, aeSky600),
						serverStat("char-stat-mastery", "charstat.mastery", func(s protocol.CombatStatsView) string {
							return fmt.Sprintf("×%.2f", s.ElementalMastery)
						}, aeViolet600),
						statLine("char-stat-cdr", "冷却缩减", func() string {
							return fmt.Sprintf("%d%%", a.profileSig.Get().BonusCDRPct)
						}, aeSky600),
						statLine("char-stat-react", "元素反应增幅", func() string {
							return fmt.Sprintf("+%d%%", a.profileSig.Get().BonusReactionPct)
						}, aeViolet600),
						statLine("char-stat-speed", "移动速度加成", func() string {
							return fmt.Sprintf("+%.1f", a.profileSig.Get().BonusSpeed)
						}, aeNavy),
						statLine("char-stat-sets", "已激活套装", func() string {
							prof := a.profileSig.Get()
							activeTiers := 0
							for _, st := range progression.ActiveEquipmentSets(prof.Equipped) {
								for _, t := range st.Set.Bonuses {
									if st.Equipped >= t.Pieces {
										activeTiers++
									}
								}
							}
							return fmt.Sprintf("%d 项效果", activeTiers)
						}, aeSeaGreen),
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6, Padding: core.Edges{Top: 4}},
							Children: []core.Node{
								base.Button{
									TestID: "char-auto-equip",
									OnPress: func(core.PressEvent) {
										if a.session != nil {
											_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
										}
									},
									Style: core.Style{FlexGrow: 1, Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(6, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "一键换装", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID:  "char-open-forge",
									OnPress: func(core.PressEvent) { a.charTab.Set(5) },
									Style:   core.Style{FlexGrow: 1, Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(6, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "强化附魔", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
						// Gear & Title Loadout Preset Switcher (Schemes 1 & 2)
						core.View{
							Style: core.Style{Height: core.Pt(1), Background: aeCreamBorder, Margin: core.Symmetric(4, 0)},
						},
						core.Text{Content: "配装与称号方案", Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
						core.View{
							Style: core.Style{Gap: 5},
							Children: []core.Node{
								func(idx int) core.Node {
									return core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 4},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													_ = a.uiAddonVer.Get()
													if a.gearPresets[idx].Saved {
														return fmt.Sprintf("方案 %d · 已存", idx+1)
													}
													return fmt.Sprintf("方案 %d · 空", idx+1)
												},
												Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
											},
											core.View{
												Style: core.Style{Direction: core.Row, Gap: 4},
												Children: []core.Node{
													base.Button{
														TestID:   fmt.Sprintf("char-preset-save-%d", idx),
														OnPress:  func(core.PressEvent) { a.saveGearPreset(idx) },
														Style:    core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
														Children: []core.Node{core.Text{Content: "保存", Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}}},
													},
													base.Button{
														TestID:   fmt.Sprintf("char-preset-load-%d", idx),
														OnPress:  func(core.PressEvent) { a.applyGearPreset(idx) },
														Style:    core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
														Children: []core.Node{core.Text{Content: "切换", Style: core.Style{Color: aeGoldText, FontSize: 9.5, FontWeight: core.FontWeightBold}}},
													},
												},
											},
										},
									}
								}(0),
								func(idx int) core.Node {
									return core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 4},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													_ = a.uiAddonVer.Get()
													if a.gearPresets[idx].Saved {
														return fmt.Sprintf("方案 %d · 已存", idx+1)
													}
													return fmt.Sprintf("方案 %d · 空", idx+1)
												},
												Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
											},
											core.View{
												Style: core.Style{Direction: core.Row, Gap: 4},
												Children: []core.Node{
													base.Button{
														TestID:   fmt.Sprintf("char-preset-save-%d", idx),
														OnPress:  func(core.PressEvent) { a.saveGearPreset(idx) },
														Style:    core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
														Children: []core.Node{core.Text{Content: "保存", Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}}},
													},
													base.Button{
														TestID:   fmt.Sprintf("char-preset-load-%d", idx),
														OnPress:  func(core.PressEvent) { a.applyGearPreset(idx) },
														Style:    core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
														Children: []core.Node{core.Text{Content: "切换", Style: core.Style{Color: aeGoldText, FontSize: 9.5, FontWeight: core.FontWeightBold}}},
													},
												},
											},
										},
									}
								}(1),
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID: "char-open-bag",
									OnPress: func(core.PressEvent) {
										a.closeAllModals()
										a.bagTab.Set(0)
										a.bagOpen.Set(true)
									},
									Style: core.Style{FlexGrow: 1, Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(6, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{ContentFunc: func() string { return "背包 " + a.inputHint("bag") }, Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID:  "char-open-wardrobe",
									OnPress: func(core.PressEvent) { a.charTab.Set(4) },
									Style:   core.Style{FlexGrow: 1, Background: aeNavy, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(6, 6), AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{Content: "外观幻化", Style: core.Style{Color: aeNavyIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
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
		factionBar := func(idx int) core.Node {
			fac := progression.FactionCatalog[idx]
			col := core.RGB(fac.ColorRGB)
			return repCard(fac.Name+" · "+fac.Region, "友善 300 · 尊敬 900 · 崇拜 3000", func() int {
				if rm := a.liveRealmView(); rm != nil {
					return int(rm.FactionRep[idx])
				}
				return 0
			}, 3000, col)
		}
		return core.Scroll{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 7},
					Children: []core.Node{
						factionBar(0),
						factionBar(1),
						factionBar(2),
						factionBar(3),
						base.Button{
							TestID: "char-rep-open-realm",
							OnPress: func(core.PressEvent) {
								a.closeAllModals()
								a.realmTab.Set(1)
								a.realmOpen.Set(true)
							},
							Style: core.Style{Background: aeNavy, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(6, 10), AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{ContentFunc: func() string { return "前往阵营声望殿堂 (" + a.inputHint("realm") + ")" }, Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
						repCard("大陆生态区踏足", "风起 / 龙脊 / 琥珀 / 翡翠四区探索", func() int {
							if ac := a.activeAchView(); ac != nil {
								return bits.OnesCount8(ac.VisitedBiomeMask & 0x0f)
							}
							return 1
						}, len(world.Biomes), aeTeal600),
						repCard("大世界秘境宝箱", "浮空群岛野外宝箱收集", func() int { return bits.OnesCount16(a.profileSig.Get().OpenedChestMask) }, len(world.Chests), aeAmber700),
					},
				},
			},
		}
	}

	// Right Column Tab 3: Currency & Progression Shortcuts
	rightCurrencyCol := func() core.Node {
		// navBtn is a jump button; with action set, its label ends with that action's live control.
		navBtn := func(testID, label, action string, onPress func()) core.Node {
			text := func() string {
				if action == "" {
					return label
				}
				return label + " (" + a.inputHint(action) + ")"
			}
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
					core.Text{ContentFunc: text, Style: core.Style{Color: aeGoldText, FontSize: 11.5, FontWeight: core.FontWeightBold}},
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
						statLine("char-cur-shards", "星辉结晶", func() string { return fmt.Sprintf("%d 枚", shardCountInProfile(a.profileSig.Get())) }, aeViolet700),
						hintStatLine("char-cur-hppot", "生命药水", "use_hp", func() string { return fmt.Sprintf("%d 瓶", bagItemCount(a.profileSig.Get(), "health-potion")) }, aeOrange700),
						hintStatLine("char-cur-mppot", "法力药水", "use_mp", func() string { return fmt.Sprintf("%d 瓶", bagItemCount(a.profileSig.Get(), "mana-potion")) }, aeBlue600),
					},
				},
				navBtn("char-jump-talent", "打开天赋树", "talents", func() { a.closeAllModals(); a.talentOpen.Set(true) }),
				navBtn("char-jump-skills", "打开技能书", "skills", func() { a.closeAllModals(); a.skillOpen.Set(true) }),
				navBtn("char-jump-forge", "前往碎片锻造台", "", func() { a.closeAllModals(); a.bagTab.Set(1); a.bagOpen.Set(true) }),
				navBtn("char-jump-prof", "打开专业工坊", "professions", func() { a.closeAllModals(); a.profOpen.Set(true) }),
				navBtn("char-jump-pet", "伙伴与召唤", "pets", func() { a.closeAllModals(); a.petOpen.Set(true) }),
				navBtn("char-jump-ach", "成就与称号", "achievements", func() { a.closeAllModals(); a.achOpen.Set(true) }),
				navBtn("char-jump-event", "活动与赛季", "events", func() { a.closeAllModals(); a.eventOpen.Set(true) }),
				navBtn("char-jump-addon", "插件与快捷键", "addons", func() { a.closeAllModals(); a.addonOpen.Set(true) }),
				navBtn("char-jump-ops", "运营与安全", "ops", func() { a.closeAllModals(); a.opsOpen.Set(true) }),
				navBtn("char-jump-realm", "荣耀殿堂", "realm", func() { a.closeAllModals(); a.realmOpen.Set(true) }),
			},
		}
	}

	// Right Column Tab 4: In-Game Wardrobe & Transmog Studio (live 3D dress-up!)
	rightWardrobeCol := func() core.Node {
		followGearBtn := base.Button{
			TestID: "wardrobe-outfit-follow",
			OnPress: func(core.PressEvent) {
				if a.session != nil {
					_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSetOutfit, Arg: protocol.OutfitFollowGear})
				}
			},
			StyleFunc: func() core.Style {
				following := a.lobbyAppearance.Get().CosmeticFlags&protocol.CosmeticOutfitTransmog == 0
				bg := aeCreamCard
				bdr := aeCreamBorder
				bw := core.Points(1)
				if following {
					bg = aeNavy
					bdr = aeGoldBorder
					bw = 1.5
				}
				return core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Background:     bg,
					BorderWidth:    bw,
					BorderColor:    bdr,
					CornerRadius:   9,
					Padding:        core.Symmetric(5, 8),
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string {
						gearIdx := gearOutfitIndex(a.activeGearVisual())
						return "跟随装备 · " + aeloriaOutfits[gearIdx].name
					},
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.lobbyAppearance.Get().CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 {
							col = aeGoldText
						}
						return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
					},
				},
				core.Text{
					ContentFunc: func() string {
						if a.lobbyAppearance.Get().CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 {
							return "生效中"
						}
						return "切换"
					},
					StyleFunc: func() core.Style {
						col := aeGoldDarkText
						if a.lobbyAppearance.Get().CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 {
							col = aeNavyIvory
						}
						return core.Style{Color: col, FontSize: 9, FontWeight: core.FontWeightBold}
					},
				},
			},
		}

		outfitCards := make([]core.Node, len(aeloriaOutfits))
		for i, o := range aeloriaOutfits {
			idx := uint8(i)
			def := o
			outfitCards[i] = base.Button{
				TestID: fmt.Sprintf("wardrobe-outfit-%d", idx),
				OnPress: func(core.PressEvent) {
					a.equipOrUnlockOutfit(idx)
				},
				StyleFunc: func() core.Style {
					ap := a.lobbyAppearance.Get().Normalize()
					transmog := ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
					active := transmog && ap.OutfitColor == idx
					gearActive := !transmog && gearOutfitIndex(a.activeGearVisual()) == idx
					unlocked := a.unlockedOutfitsMask()&(1<<idx) != 0
					bg := aeCreamCard
					border := aeCreamBorder
					bw := core.Points(1)
					if active {
						bg = aeCreamSelBg
						border = aeGoldBorder
						bw = 1.6
					} else if gearActive {
						bg = aeCreamSelBg
						border = aeCreamBorder
						bw = 1.2
					} else if !unlocked {
						bg = aeCreamAlt
					}
					return core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     bg,
						BorderWidth:    bw,
						BorderColor:    border,
						CornerRadius:   9,
						Padding:        core.Symmetric(5, 8),
						Gap:            7,
					}
				},
				Children: []core.Node{
					// 3-tone color swatch preview (Top / Skirt / Cloak)
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 2},
						Children: []core.Node{
							core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(20), CornerRadius: 3, Background: core.RGB(def.topHex), BorderWidth: 0.6, BorderColor: aeCreamBorder}},
							core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(20), CornerRadius: 3, Background: core.RGB(def.skirtHex)}},
							core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(20), CornerRadius: 3, Background: core.RGB(def.cloakHex)}},
						},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1, Overflow: core.Hidden},
						Children: []core.Node{
							core.Text{
								Content: def.name,
								Style:   core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
							},
							core.Text{
								Content: def.tag,
								Style:   core.Style{Color: aeTextSubOnCr, FontSize: 8.5},
							},
						},
					},
					core.Text{
						ContentFunc: func() string {
							ap := a.lobbyAppearance.Get().Normalize()
							transmog := ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
							if transmog && ap.OutfitColor == idx {
								return "已幻化"
							}
							if !transmog && gearOutfitIndex(a.activeGearVisual()) == idx {
								return "装备"
							}
							if a.unlockedOutfitsMask()&(1<<idx) != 0 {
								return "幻化"
							}
							return fmt.Sprintf("✦%d", def.crystalCost)
						},
						StyleFunc: func() core.Style {
							ap := a.lobbyAppearance.Get().Normalize()
							transmog := ap.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0
							col := aeGoldDarkText
							if transmog && ap.OutfitColor == idx {
								col = aeSeaGreen
							} else if !transmog && gearOutfitIndex(a.activeGearVisual()) == idx {
								col = aeNavy
							}
							return core.Style{Color: col, FontSize: 9.5, FontWeight: core.FontWeightBold}
						},
					},
				},
			}
		}

		cosmeticToggle := func(testID, label string, bit uint8) core.Node {
			return base.Button{
				TestID: testID,
				OnPress: func(core.PressEvent) {
					if a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdToggleCosmetic, Arg: bit})
					}
				},
				StyleFunc: func() core.Style {
					hidden := a.lobbyAppearance.Get().CosmeticFlags&(1<<bit) != 0
					bg := aeNavy
					if hidden {
						bg = aeCreamAlt
					}
					return core.Style{
						FlexGrow:     1,
						Background:   bg,
						BorderWidth:  1,
						BorderColor:  aeGoldBorder,
						CornerRadius: 999,
						Padding:      core.Symmetric(4, 6),
						AlignItems:   core.AlignCenter,
					}
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							if a.lobbyAppearance.Get().CosmeticFlags&(1<<bit) != 0 {
								return label + "·隐"
							}
							return label + "·显"
						},
						StyleFunc: func() core.Style {
							col := aeGoldText
							if a.lobbyAppearance.Get().CosmeticFlags&(1<<bit) != 0 {
								col = aeTextMutedOnCr
							}
							return core.Style{Color: col, FontSize: 9.5, FontWeight: core.FontWeightBold}
						},
					},
				},
			}
		}

		weaponChips := make([]core.Node, len(aeloriaWeaponSkins))
		for i, ws := range aeloriaWeaponSkins {
			wIdx := uint8(i)
			wDef := ws
			weaponChips[i] = base.Button{
				TestID: fmt.Sprintf("wardrobe-weapon-%d", wIdx),
				OnPress: func(core.PressEvent) {
					if a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSetWeaponSkin, Arg: wIdx})
					}
				},
				StyleFunc: func() core.Style {
					sel := a.lobbyAppearance.Get().WeaponSkin == wIdx
					bg := aeCreamCard
					bdr := aeCreamBorder
					if sel {
						bg = aeNavy
						bdr = aeGoldBorder
					}
					return core.Style{
						Background:   bg,
						BorderWidth:  1,
						BorderColor:  bdr,
						CornerRadius: 999,
						Padding:      core.Symmetric(3, 8),
					}
				},
				Children: []core.Node{
					core.Text{
						Content: wDef.name,
						StyleFunc: func() core.Style {
							col := aeNavy
							if a.lobbyAppearance.Get().WeaponSkin == wIdx {
								col = aeGoldText
							}
							return core.Style{Color: col, FontSize: 9.5, FontWeight: core.FontWeightBold}
						},
					},
				},
			}
		}

		hairDots := make([]core.Node, len(toonchar.HairPalettes))
		for i, hp := range toonchar.HairPalettes {
			hIdx := uint8(i)
			hex := hp.Hex
			hairDots[i] = base.Button{
				TestID: fmt.Sprintf("wardrobe-hair-%d", hIdx),
				OnPress: func(core.PressEvent) {
					if a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSetHairColor, Arg: hIdx})
					}
				},
				StyleFunc: func() core.Style {
					sel := a.lobbyAppearance.Get().HairColor == hIdx
					bdr := aeCreamBorder
					bw := core.Points(1)
					if sel {
						bdr = aeGoldBorder
						bw = 2.2
					}
					return core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 10, Background: core.RGB(hex), BorderWidth: bw, BorderColor: bdr}
				},
			}
		}

		eyeDots := make([]core.Node, len(toonchar.EyePalettes))
		for i, ep := range toonchar.EyePalettes {
			eIdx := uint8(i)
			hex := ep.Hex
			eyeDots[i] = base.Button{
				TestID: fmt.Sprintf("wardrobe-eye-%d", eIdx),
				OnPress: func(core.PressEvent) {
					if a.session != nil {
						_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdSetEyeColor, Arg: eIdx})
					}
				},
				StyleFunc: func() core.Style {
					sel := a.lobbyAppearance.Get().EyeColor == eIdx
					bdr := aeCreamBorder
					bw := core.Points(1)
					if sel {
						bdr = aeGoldBorder
						bw = 2.2
					}
					return core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 10, Background: core.RGB(hex), BorderWidth: bw, BorderColor: bdr}
				},
			}
		}

		return core.Scroll{
			TestID: "char-wardrobe-panel",
			Style:  core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 6, Padding: core.Edges{Bottom: 6}},
					Children: append([]core.Node{
						core.Text{Content: "服装外观", Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
						followGearBtn,
					}, append(outfitCards,
						core.Text{Content: "配饰显隐", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold, Padding: core.Edges{Top: 4}}},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 4},
							Children: []core.Node{
								cosmeticToggle("wardrobe-toggle-helm", "头饰", 0),
								cosmeticToggle("wardrobe-toggle-cloak", "披风", 1),
								cosmeticToggle("wardrobe-toggle-shoulders", "肩甲", 2),
							},
						},
						core.Text{Content: "武器幻化", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold, Padding: core.Edges{Top: 4}}},
						core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: weaponChips},
						core.Text{Content: "发色", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold, Padding: core.Edges{Top: 4}}},
						core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 5}, Children: hairDots},
						core.Text{Content: "瞳色", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold, Padding: core.Edges{Top: 2}}},
						core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 5}, Children: eyeDots},
					)...),
				},
			},
		}
	}

	// Right Column Tab 5: Forge Workshop (强化 / 附魔 / 宝石镶嵌 / 套装总览)
	rightForgeCol := func() core.Node {
		cycleSlot := func(delta int) {
			next := (a.forgeSlot.Get() + delta + protocol.EquipSlots) % protocol.EquipSlots
			a.forgeSlot.Set(next)
		}

		// Slot enchant buttons (all 8 enchant definitions, filtered reactively by selected slot category)
		enchantRows := make([]core.Node, 0, len(progression.EnchantCatalog))
		for _, ed := range progression.EnchantCatalog {
			ed := ed
			enchantRows = append(enchantRows, core.Show{
				When: func() bool {
					return progression.SlotCategory(a.forgeSlot.Get()) == ed.Category
				},
				Then: func(*core.Scope) core.Node {
					return base.Button{
						TestID: fmt.Sprintf("forge-enchant-%d", ed.ID),
						OnPress: func(core.PressEvent) {
							if a.session == nil {
								return
							}
							slot := uint8(a.forgeSlot.Get())
							_ = a.session.SendCommand(protocol.Command{
								Kind: protocol.CmdEnchantSlot,
								Arg:  protocol.PackSlotArg(slot, ed.ID),
							})
						},
						StyleFunc: func() core.Style {
							prof := a.profileSig.Get()
							active := prof != nil && prof.Enchants[a.forgeSlot.Get()] == ed.ID
							bg := aeCreamAlt
							border := aeCreamBorder
							if active {
								bg = aeNavy
								border = aeGoldBorder
							}
							return core.Style{
								Background:   bg,
								BorderWidth:  1,
								BorderColor:  border,
								CornerRadius: 7,
								Padding:      core.Symmetric(5, 7),
								Gap:          1,
							}
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{
										Content: "✦ " + ed.Name,
										StyleFunc: func() core.Style {
											prof := a.profileSig.Get()
											col := aeNavy
											if prof != nil && prof.Enchants[a.forgeSlot.Get()] == ed.ID {
												col = aeGoldText
											}
											return core.Style{Color: col, FontSize: 9.5, FontWeight: core.FontWeightBold}
										},
									},
									core.Text{
										ContentFunc: func() string {
											prof := a.profileSig.Get()
											if prof != nil && prof.Enchants[a.forgeSlot.Get()] == ed.ID {
												return "已附魔"
											}
											return fmt.Sprintf("%dG · %d碎", ed.GoldCost, ed.ShardCost)
										},
										StyleFunc: func() core.Style {
											prof := a.profileSig.Get()
											col := aeGoldDarkText
											if prof != nil && prof.Enchants[a.forgeSlot.Get()] == ed.ID {
												col = aeGreen400
											}
											return core.Style{Color: col, FontSize: 8.5, FontWeight: core.FontWeightSemibold}
										},
									},
								},
							},
							core.Text{
								Content: ed.Desc,
								StyleFunc: func() core.Style {
									prof := a.profileSig.Get()
									col := aeTextMutedOnCr
									if prof != nil && prof.Enchants[a.forgeSlot.Get()] == ed.ID {
										col = aeNavyIvory
									}
									return core.Style{Color: col, FontSize: 8, NumberOfLines: 1, TextOverflow: core.EllipsizeTail}
								},
							},
						},
					}
				},
			})
		}

		// Gem socket chips (6 collectible gems in 2-column grid)
		gemChips := make([]core.Node, 0, len(progression.GemCatalog))
		for _, gd := range progression.GemCatalog {
			gd := gd
			gemChips = append(gemChips, base.Button{
				TestID: fmt.Sprintf("forge-gem-%d", gd.ID),
				OnPress: func(core.PressEvent) {
					if a.session == nil {
						return
					}
					slot := uint8(a.forgeSlot.Get())
					_ = a.session.SendCommand(protocol.Command{
						Kind: protocol.CmdSocketGem,
						Arg:  protocol.PackSlotArg(slot, gd.ID),
					})
				},
				StyleFunc: func() core.Style {
					prof := a.profileSig.Get()
					active := prof != nil && prof.Gems[a.forgeSlot.Get()] == gd.ID
					bg := aeCreamAlt
					border := aeCreamBorder
					if active {
						bg = aeNavy
						border = aeGoldBorder
					}
					return core.Style{
						Width:        core.Pt(91),
						Background:   bg,
						BorderWidth:  1,
						BorderColor:  border,
						CornerRadius: 7,
						Padding:      core.Symmetric(5, 5),
						Gap:          2,
					}
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
						Children: []core.Node{
							core.Image{
								Source: itemIconSource(gd.ItemID),
								Style: core.Style{
									Width:        core.Pt(18),
									Height:       core.Pt(18),
									CornerRadius: 4,
									BorderWidth:  1,
									BorderColor:  core.RGB(gd.ColorRGB),
									Overflow:     core.Hidden,
								},
							},
							core.Text{
								Content: gd.ShortName,
								StyleFunc: func() core.Style {
									prof := a.profileSig.Get()
									col := aeNavy
									if prof != nil && prof.Gems[a.forgeSlot.Get()] == gd.ID {
										col = aeGoldText
									}
									return core.Style{Color: col, FontSize: 9.5, FontWeight: core.FontWeightBold, NumberOfLines: 1}
								},
							},
						},
					},
					core.Text{
						Content: gd.Desc,
						StyleFunc: func() core.Style {
							prof := a.profileSig.Get()
							col := aeTextMutedOnCr
							if prof != nil && prof.Gems[a.forgeSlot.Get()] == gd.ID {
								col = aeNavyIvory
							}
							return core.Style{Color: col, FontSize: 7.5, NumberOfLines: 1, TextOverflow: core.EllipsizeTail}
						},
					},
					core.Text{
						ContentFunc: func() string {
							prof := a.profileSig.Get()
							if prof != nil && prof.Gems[a.forgeSlot.Get()] == gd.ID {
								return "已镶嵌"
							}
							if cnt := bagItemCount(prof, gd.ItemID); cnt > 0 {
								return fmt.Sprintf("背包 ×%d", cnt)
							}
							return fmt.Sprintf("%dG · %d碎", gd.GoldCost, gd.ShardCost)
						},
						StyleFunc: func() core.Style {
							prof := a.profileSig.Get()
							if prof != nil && prof.Gems[a.forgeSlot.Get()] == gd.ID {
								return core.Style{Color: aeGreen400, FontSize: 8, FontWeight: core.FontWeightSemibold}
							}
							if bagItemCount(prof, gd.ItemID) > 0 {
								return core.Style{Color: colEnchant, FontSize: 8, FontWeight: core.FontWeightSemibold}
							}
							return core.Style{Color: aeGoldDarkText, FontSize: 8}
						},
					},
				},
			})
		}

		// Equipment Set summary cards (all 5 collectible sets so players can inspect both active & target sets)
		setCards := make([]core.Node, 0, len(progression.EquipmentSetCatalog))
		for _, sd := range progression.EquipmentSetCatalog {
			sd := sd
			countWorn := func() int {
				prof := a.profileSig.Get()
				if prof == nil {
					return 0
				}
				n := 0
				for _, pid := range sd.Pieces {
					for _, eq := range prof.Equipped {
						if eq == pid {
							n++
							break
						}
					}
				}
				return n
			}
			tierNodes := make([]core.Node, 0, len(sd.Bonuses))
			for _, tb := range sd.Bonuses {
				tb := tb
				tierNodes = append(tierNodes, core.Text{
					Content: fmt.Sprintf("(%d) %s", tb.Pieces, tb.Label),
					StyleFunc: func() core.Style {
						col := aeTextSubOnCr
						if countWorn() >= tb.Pieces {
							col = colEnchant
						}
						return core.Style{Color: col, FontSize: 8.5, FontWeight: core.FontWeightMedium}
					},
				})
			}
			setCards = append(setCards, core.View{
				StyleFunc: func() core.Style {
					border := aeCreamBorder
					if countWorn() >= 2 {
						border = aeGoldBorder
					}
					return core.Style{
						Background:   aeCreamAlt,
						BorderWidth:  1,
						BorderColor:  border,
						CornerRadius: 7,
						Padding:      core.Symmetric(5, 7),
						Gap:          2,
					}
				},
				Children: append([]core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{Content: sd.Name, Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}},
							core.Text{
								ContentFunc: func() string { return fmt.Sprintf("%d/%d", countWorn(), len(sd.Pieces)) },
								StyleFunc: func() core.Style {
									w := countWorn()
									col := aeTextSubOnCr
									if w >= 4 {
										col = colEnchant
									} else if w >= 2 {
										col = aeGoldDarkText
									}
									return core.Style{Color: col, FontSize: 9, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
				}, tierNodes...),
			})
		}

		subTabBtn := func(idx int, label string) core.Node {
			return base.Button{
				TestID:  fmt.Sprintf("forge-subtab-%d", idx),
				OnPress: func(core.PressEvent) { a.forgeSubTab.Set(idx) },
				StyleFunc: func() core.Style {
					active := a.forgeSubTab.Get() == idx
					bg := aeCreamAlt
					border := aeCreamBorder
					if active {
						bg = aeNavy
						border = aeGoldBorder
					}
					return core.Style{
						FlexGrow:     1,
						Background:   bg,
						BorderWidth:  1,
						BorderColor:  border,
						CornerRadius: 999,
						Padding:      core.Symmetric(4, 4),
						AlignItems:   core.AlignCenter,
					}
				},
				Children: []core.Node{
					core.Text{
						Content: label,
						StyleFunc: func() core.Style {
							col := aeNavy
							if a.forgeSubTab.Get() == idx {
								col = aeGoldText
							}
							return core.Style{Color: col, FontSize: 9, FontWeight: core.FontWeightBold}
						},
					},
				},
			}
		}

		return core.Scroll{
			Style: core.Style{Width: core.Pt(charWinSideW), Height: core.Pt(charWinMidH)},
			Children: []core.Node{
				core.View{
					TestID: "char-forge-panel",
					Style:  core.Style{Gap: 6, Padding: core.Edges{Bottom: 8}},
					Children: []core.Node{
						// 1. Selected Slot Header + Prev/Next Selector
						core.View{
							Style: core.Style{
								Background:   aeCreamCard,
								BorderWidth:  1.2,
								BorderColor:  aeGoldBorder,
								CornerRadius: 9,
								Padding:      core.Symmetric(6, 8),
								Gap:          4,
							},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												s := a.forgeSlot.Get()
												return fmt.Sprintf("%s · %s", zhEquipSlotLabel(progression.EquipmentSlotNames[s]), progression.SlotCategoryLabel(s))
											},
											Style: core.Style{Color: aeGoldDarkText, FontSize: 9, FontWeight: core.FontWeightBold},
										},
										core.View{
											Style: core.Style{Direction: core.Row, Gap: 4},
											Children: []core.Node{
												base.Button{
													TestID:   "forge-slot-prev",
													OnPress:  func(core.PressEvent) { cycleSlot(-1) },
													Style:    core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 5, Padding: core.Symmetric(1, 6)},
													Children: []core.Node{core.Text{Content: "<", Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}}},
												},
												base.Button{
													TestID:   "forge-slot-next",
													OnPress:  func(core.PressEvent) { cycleSlot(1) },
													Style:    core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 5, Padding: core.Symmetric(1, 6)},
													Children: []core.Node{core.Text{Content: ">", Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}}},
												},
											},
										},
									},
								},
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
									Children: []core.Node{
										core.Image{
											SourceFunc: func() core.ImageSource {
												prof := a.profileSig.Get()
												id := ""
												if prof != nil {
													id = prof.Equipped[a.forgeSlot.Get()]
												}
												if id == "" {
													return artImageSource("icon_weapon.jpg")
												}
												return itemIconSource(id)
											},
											Style: core.Style{Width: core.Pt(30), Height: core.Pt(30), CornerRadius: 6, BorderWidth: 1.2, BorderColor: aeGoldBorder, Overflow: core.Hidden},
										},
										core.View{
											Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 1},
											Children: []core.Node{
												core.Text{
													TestID: "forge-selected-name",
													ContentFunc: func() string {
														prof := a.profileSig.Get()
														s := a.forgeSlot.Get()
														if prof == nil || prof.Equipped[s] == "" {
															return "当前槽位未装备"
														}
														return fmt.Sprintf("%s +%d", zhItemByID(a.bundle, prof.Equipped[s]), prof.Enhance[s])
													},
													Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
												},
												core.Text{
													ContentFunc: func() string {
														prof := a.profileSig.Get()
														return fmt.Sprintf("持有 %d G · %d 碎片", prof.Gold, shardCountInProfile(prof))
													},
													Style: core.Style{Color: aeTextMutedOnCr, FontSize: 8.5, FontWeight: core.FontWeightMedium},
												},
											},
										},
									},
								},
							},
						},

						// Sub-tab switcher: 强化/附魔 | 宝石镶嵌 | 套装
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 4},
							Children: []core.Node{
								subTabBtn(0, "强化附魔"),
								subTabBtn(1, "宝石镶嵌"),
								subTabBtn(2, "套装"),
							},
						},

						// Sub-tab 0: Equipment Enhancement (+0..+10) + Slot-Typed Enchantments
						core.Show{
							When: func() bool { return a.forgeSubTab.Get() == 0 },
							Then: func(*core.Scope) core.Node {
								return core.View{
									Style: core.Style{Gap: 6},
									Children: []core.Node{
										core.View{
											Style: core.Style{
												Background:   aeCreamCard,
												BorderWidth:  1,
												BorderColor:  aeCreamBorder,
												CornerRadius: 9,
												Padding:      core.Symmetric(7, 8),
												Gap:          4,
											},
											Children: []core.Node{
												core.View{
													Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
													Children: []core.Node{
														core.Text{Content: "装备强化", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
														core.Text{
															ContentFunc: func() string {
																lvl := int(a.profileSig.Get().Enhance[a.forgeSlot.Get()])
																if lvl >= progression.MaxEnhanceLevel {
																	return fmt.Sprintf("+%d 满级", lvl)
																}
																g, sh := progression.EnhanceCostForLevel(lvl)
																return fmt.Sprintf("+%d→+%d · %dG %d碎", lvl, lvl+1, g, sh)
															},
															Style: core.Style{Color: aeGoldDarkText, FontSize: 8.5, FontWeight: core.FontWeightSemibold},
														},
													},
												},
												core.Text{
													ContentFunc: func() string {
														lvl := int(a.profileSig.Get().Enhance[a.forgeSlot.Get()])
														return progression.EnhanceMilestoneSummary(lvl)
													},
													Style: core.Style{Color: aeTextMutedOnCr, FontSize: 8, LineHeight: 11},
												},
												base.Button{
													TestID: "forge-enhance-btn",
													OnPress: func(core.PressEvent) {
														if a.session != nil {
															_ = a.session.SendCommand(protocol.Command{
																Kind: protocol.CmdEnhanceSlot,
																Arg:  uint8(a.forgeSlot.Get()),
															})
														}
													},
													Style: core.Style{
														Background:   aeNavy,
														BorderWidth:  1,
														BorderColor:  aeGoldBorder,
														CornerRadius: 999,
														Padding:      core.Symmetric(5, 8),
														AlignItems:   core.AlignCenter,
													},
													Children: []core.Node{
														core.Text{
															ContentFunc: func() string {
																lvl := int(a.profileSig.Get().Enhance[a.forgeSlot.Get()])
																if lvl >= progression.MaxEnhanceLevel {
																	return "已达最高强化"
																}
																return fmt.Sprintf("强化至 +%d", lvl+1)
															},
															Style: core.Style{Color: aeGoldText, FontSize: 10, FontWeight: core.FontWeightBold},
														},
													},
												},
											},
										},
										core.View{
											Style: core.Style{
												Background:   aeCreamCard,
												BorderWidth:  1,
												BorderColor:  aeCreamBorder,
												CornerRadius: 9,
												Padding:      core.Symmetric(7, 8),
												Gap:          4,
											},
											Children: append([]core.Node{
												core.View{
													Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
													Children: []core.Node{
														core.Text{Content: "附魔铭文", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
														core.Text{
															TestID: "forge-active-enchant",
															ContentFunc: func() string {
																prof := a.profileSig.Get()
																if e, ok := progression.EnchantByID(prof.Enchants[a.forgeSlot.Get()]); ok {
																	return "✦ " + e.Name
																}
																return "未附魔"
															},
															Style: core.Style{Color: colEnchant, FontSize: 8.5, FontWeight: core.FontWeightBold},
														},
													},
												},
											}, enchantRows...),
										},
									},
								}
							},
						},

						// Sub-tab 1: Gem Socketing (6 Faceted Gems + Unsocket)
						core.Show{
							When: func() bool { return a.forgeSubTab.Get() == 1 },
							Then: func(*core.Scope) core.Node {
								return core.View{
									Style: core.Style{
										Background:   aeCreamCard,
										BorderWidth:  1,
										BorderColor:  aeCreamBorder,
										CornerRadius: 9,
										Padding:      core.Symmetric(7, 8),
										Gap:          6,
									},
									Children: []core.Node{
										core.View{
											Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
											Children: []core.Node{
												core.Text{Content: "宝石镶嵌", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
												core.Show{
													When: func() bool {
														return a.profileSig.Get().Gems[a.forgeSlot.Get()] != 0
													},
													Then: func(*core.Scope) core.Node {
														return base.Button{
															TestID: "forge-unsocket-btn",
															OnPress: func(core.PressEvent) {
																if a.session != nil {
																	_ = a.session.SendCommand(protocol.Command{
																		Kind: protocol.CmdUnsocketGem,
																		Arg:  uint8(a.forgeSlot.Get()),
																	})
																}
															},
															Style: core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(2, 7)},
															Children: []core.Node{
																core.Text{Content: "拆解宝石", Style: core.Style{Color: aeNavy, FontSize: 8.5, FontWeight: core.FontWeightBold}},
															},
														}
													},
												},
											},
										},
										core.Text{
											TestID: "forge-active-gem",
											ContentFunc: func() string {
												if g, ok := progression.GemByID(a.profileSig.Get().Gems[a.forgeSlot.Get()]); ok {
													return fmt.Sprintf("◆ %s（%s）", g.Name, g.Desc)
												}
												return "◇ 空槽位 — 点击下方宝石镶嵌"
											},
											StyleFunc: func() core.Style {
												col := aeTextSubOnCr
												if g, ok := progression.GemByID(a.profileSig.Get().Gems[a.forgeSlot.Get()]); ok {
													col = core.RGB(g.ColorRGB)
												}
												return core.Style{Color: col, FontSize: 8.5, FontWeight: core.FontWeightSemibold}
											},
										},
										core.View{
											Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 5},
											Children: gemChips,
										},
									},
								}
							},
						},

						// Sub-tab 2: All 5 Equipment Sets Overview
						core.Show{
							When: func() bool { return a.forgeSubTab.Get() == 2 },
							Then: func(*core.Scope) core.Node {
								return core.View{
									TestID: "forge-sets-card",
									Style: core.Style{
										Background:   aeCreamCard,
										BorderWidth:  1,
										BorderColor:  aeCreamBorder,
										CornerRadius: 9,
										Padding:      core.Symmetric(7, 8),
										Gap:          5,
									},
									Children: append([]core.Node{
										core.Text{Content: "套装图鉴与激活状态", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									}, setCards...),
								}
							},
						},
					},
				},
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
				BorderColor:  aeWhite.Faded(0.18),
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
		OnWheel: func(ev core.WheelEvent) bool {
			a.charZoom += float32(ev.Delta.Y) * 0.012
			if a.charZoom < 1.55 {
				a.charZoom = 1.55
			}
			if a.charZoom > 4.4 {
				a.charZoom = 4.4
			}
			return true
		},
		Style: core.Style{
			Width:          core.Pt(charWinMidW),
			Height:         core.Pt(charWinMidH),
			Background:     aeSkyMist,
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
				SampleCount:     4,
				RetainResources: true,
				PipelineCache:   a.pipelineCache,
				Style:           viewportFill,
				OnReady: func(dev *gpu.Device) {
					pdDevice = dev
					setupPaperdoll()
				},
				OnFrame: func(frame *gpu.Frame) {
					setupPaperdoll()
					if err := pd.draw(frame, a.activeClassIdx(), a.activeGender(), a.activeAppearance(), a.activeGearVisual(), a.activeEquipped(), a.charOrbitYaw, a.charZoom, time.Now()); err != nil {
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

	// Bottom-Center 8 Mythic Ascent Keystone Medallions (painted emblem + glowing level number + code + score)
	dungeonMedallion := func(artName, code string, tierFn func() string, scoreFn func() string, tierCol core.Color) core.Node {
		return core.View{
			Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, Gap: 1},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:          core.Pt(28),
						Height:         core.Pt(28),
						BorderWidth:    1,
						BorderColor:    aeTwilight,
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
								Background:     aeVoidInkDeep.Faded(0.36),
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

	// Exterior Right Vertical Tab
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

	return a.fitPanelWindow(charWinTotalW, base.FloatingWindow{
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
					// Equipment and character preview
					core.View{
						Style: core.Style{
							Width:        core.Pt(charWinMainW),
							Height:       core.Pt(charWinTotalH),
							Background:   aeCreamBg,
							BorderWidth:  1.6,
							BorderColor:  aeCreamFrame,
							CornerRadius: 9,
							Overflow:     core.Hidden,
						},
						Children: []core.Node{
							// Header Bar (drag anywhere to move window via upstream FloatingWindow OnPan)
							core.View{
								TestID:        "char-titlebar",
								PanActivation: h.PanActivation,
								OnPan:         h.OnPan,
								Style: core.Style{
									Height: core.Pt(charWinTopH), Background: aeInk,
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
											Background:     aeInk,
											BorderWidth:    1,
											BorderColor:    aeInk,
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
															if td, ok := a.activeTitleDef(); ok {
																return fmt.Sprintf("「%s」 %s", td.Name, a.activeHeroName())
															}
															return a.activeHeroName()
														},
														Style: core.Style{Color: aePaper, FontSize: 16, FontFamily: aeDisplayFace, FontWeight: core.FontWeightBold},
													},
													core.View{
														Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter},
														Children: []core.Node{
															core.Text{
																TestID: "char-modal-level",
																ContentFunc: func() string {
																	return fmt.Sprintf("Lv.%d", max(uint16(1), a.hud.Get().level))
																},
																Style: core.Style{Color: aeBrass, FontSize: 10, FontWeight: core.FontWeightBold},
															},
															core.Text{
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	cls := a.bundle.ClassByIndex(a.activeClassIdx())
																	base := fmt.Sprintf("%s · %s", zhRole(cls.Role), vm.className)
																	if g := a.activeGuild(); g != nil {
																		return base + fmt.Sprintf(" · <%s>", g.Name)
																	}
																	return base
																},
																Style: core.Style{Color: aeFoam, FontSize: 10, FontWeight: core.FontWeightSemibold},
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
																Style:       core.Style{Color: aeAmber700, FontSize: 14.5, FontWeight: core.FontWeightBold},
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
											core.Show{When: func() bool { return a.charTab.Get() == 4 }, Then: func(*core.Scope) core.Node { return rightWardrobeCol() }},
											core.Show{When: func() bool { return a.charTab.Get() == 5 }, Then: func(*core.Scope) core.Node { return rightForgeCol() }},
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
											dungeonMedallion("dungeon_0.jpg", "潮汐", func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "0"
												}
												return fmt.Sprintf("%d", int(p.WingClears[0][0])+int(p.WingClears[0][1])+int(p.WingClears[0][2]))
											}, func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "--:--"
												}
												best := minNonZeroU16(p.WingBestSec[0][0], p.WingBestSec[0][1], p.WingBestSec[0][2])
												return formatClearTime(best)
											}, aeYellow400),
											dungeonMedallion("dungeon_1.jpg", "寒霜", func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "0"
												}
												return fmt.Sprintf("%d", int(p.WingClears[1][0])+int(p.WingClears[1][1])+int(p.WingClears[1][2]))
											}, func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "--:--"
												}
												best := minNonZeroU16(p.WingBestSec[1][0], p.WingBestSec[1][1], p.WingBestSec[1][2])
												return formatClearTime(best)
											}, aeSky400),
											dungeonMedallion("dungeon_2.jpg", "传送", func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "0"
												}
												return fmt.Sprintf("%d", bits.OnesCount16(p.WaypointMask))
											}, func() string { return "锚点" }, aeGreen400),
											dungeonMedallion("dungeon_3.jpg", "星陨", func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "0"
												}
												return fmt.Sprintf("%d", int(p.WingClears[2][0])+int(p.WingClears[2][1])+int(p.WingClears[2][2]))
											}, func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "--:--"
												}
												best := minNonZeroU16(p.WingBestSec[2][0], p.WingBestSec[2][1], p.WingBestSec[2][2])
												return formatClearTime(best)
											}, aePurple400),
											dungeonMedallion("dungeon_4.jpg", "宝箱", func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "0"
												}
												return fmt.Sprintf("%d", bits.OnesCount16(p.OpenedChestMask))
											}, func() string { return "探索" }, aeOrange400),
											dungeonMedallion("dungeon_5.jpg", "神瞳", func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "0"
												}
												return fmt.Sprintf("%d", bits.OnesCount16(p.SkyseedMask))
											}, func() string { return "收集" }, aeCyan300),
											dungeonMedallion("dungeon_6.jpg", "英雄", func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "0"
												}
												return fmt.Sprintf("%d", int(p.WingClears[0][1])+int(p.WingClears[1][1])+int(p.WingClears[2][1]))
											}, func() string { return "通关" }, aeYellow300),
											dungeonMedallion("dungeon_7.jpg", "史诗", func() string {
												p := a.profileSig.Get()
												if p == nil {
													return "0"
												}
												return fmt.Sprintf("%d", int(p.WingClears[0][2])+int(p.WingClears[1][2])+int(p.WingClears[2][2]))
											}, func() string { return "M+" }, aeEmerald400),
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

					// Exterior Right Vertical Tabs (Paperdoll Gear / Attributes / Reputation / Currency / Wardrobe / Forge)
					core.View{
						Style: core.Style{Padding: core.Edges{Top: 22}, Gap: 4},
						Children: []core.Node{
							exteriorTab(0, "装\n备"),
							exteriorTab(1, "属\n性"),
							exteriorTab(2, "声\n望"),
							exteriorTab(3, "货\n币"),
							exteriorTab(4, "外\n观"),
							exteriorTab(5, "锻\n造"),
						},
					},

					// Warm Cream Circular Close Button overlapping top-right edge of Main Frame
					base.Button{
						TestID:  "character-close",
						Ref:     a.pad.entry("character"),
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
	})
}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"charstat.crit":          "暴击几率",
		"charstat.critdmg":       "暴击伤害",
		"charstat.attack":        "攻击评分",
		"charstat.healing":       "治疗评分",
		"charstat.defense":       "防御 / 减伤",
		"charstat.defense.value": "%.0f / %.1f%%",
		"charstat.dodge":         "闪避几率",
		"charstat.haste":         "冷却缩减（急速）",
		"charstat.mastery":       "元素精通倍率",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"charstat.crit":          "Critical Chance",
		"charstat.critdmg":       "Critical Damage",
		"charstat.attack":        "Attack Rating",
		"charstat.healing":       "Healing Rating",
		"charstat.defense":       "Defense / Mitigation",
		"charstat.defense.value": "%.0f / %.1f%%",
		"charstat.dodge":         "Dodge Chance",
		"charstat.haste":         "Haste (Cooldown Reduction)",
		"charstat.mastery":       "Elemental Mastery",
	})
}
