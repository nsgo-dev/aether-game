package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

func (a *clientApp) sendMountAction(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdMountAction, Arg: arg})
}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"collect.kind.1":    "初始赠予",
		"collect.kind.2":    "商人购买",
		"collect.kind.3":    "首领掉落",
		"collect.kind.4":    "成就奖励",
		"collect.kind.5":    "任务奖励",
		"collect.kind.6":    "宠物对战收服",
		"collect.sources":   "获取途径：%s",
		"collect.drop-only": "仅限掉落",
		"collect.not-sold":  "不出售 · %s",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"collect.kind.1":    "Starter",
		"collect.kind.2":    "Vendor",
		"collect.kind.3":    "Boss drop",
		"collect.kind.4":    "Achievement",
		"collect.kind.5":    "Quest reward",
		"collect.kind.6":    "Pet battle capture",
		"collect.sources":   "Source: %s",
		"collect.drop-only": "Drop only",
		"collect.not-sold":  "Not sold · %s",
	})
}

// collectibleSourcesText lists every named way to obtain a mount, battle pet or appearance, e.g. "获取途径：商人购买 · 圣殿马厩 · 坐骑商人；首领掉落 · 【世界首领】龙脊霜龙守卫".
func (a *clientApp) collectibleSourcesText(sources []progression.CollectibleSource) string {
	parts := make([]string, 0, len(sources))
	for _, s := range sources {
		parts = append(parts, a.tr(fmt.Sprintf("collect.kind.%d", s.Kind))+" · "+s.Name)
	}
	return a.tr("collect.sources", strings.Join(parts, "；"))
}

func (a *clientApp) toggleMount() {
	a.sendMountAction(protocol.MountActToggle)
}

func (a *clientApp) dismountNow() {
	a.sendMountAction(protocol.MountActDismount)
}

func (a *clientApp) selectMountCmd(id uint8) {
	if id == 0 {
		return
	}
	a.sendMountAction(protocol.MountActSelectBase + id)
}

func (a *clientApp) unlockMountCmd(id uint8) {
	if id == 0 {
		return
	}
	a.sendMountAction(protocol.MountActUnlockBase + id)
}

func (a *clientApp) summonMountCmd(id uint8) {
	if id == 0 {
		return
	}
	a.sendMountAction(protocol.MountActSummonBase + id)
}

type mountThemeMeta struct {
	icon   func() *core.SVG
	accent core.Color
	tintBg core.Color
	tag    string
}

func mountThemeFor(id uint8) mountThemeMeta {
	switch id {
	case 1:
		return mountThemeMeta{icon: lucide.Wind, accent: core.RGB(0x0284c7), tintBg: core.RGBA(0x0284c7, 0.12), tag: "陆行骏骑"}
	case 2:
		return mountThemeMeta{icon: lucide.Snowflake, accent: core.RGB(0x0891b2), tintBg: core.RGBA(0x0891b2, 0.12), tag: "霜原战狼"}
	case 3:
		return mountThemeMeta{icon: lucide.Sparkles, accent: core.RGB(0x7c3aed), tintBg: core.RGBA(0x7c3aed, 0.12), tag: "浮空魔具"}
	case 4:
		return mountThemeMeta{icon: lucide.Sword, accent: core.RGB(0x2563eb), tintBg: core.RGBA(0x2563eb, 0.12), tag: "御剑踏空"}
	case 5:
		return mountThemeMeta{icon: lucide.Flame, accent: core.RGB(0xd97706), tintBg: core.RGBA(0xd97706, 0.14), tag: "天穹神兽"}
	case 6:
		return mountThemeMeta{icon: lucide.Fish, accent: core.RGB(0x0ea5e9), tintBg: core.RGBA(0x0ea5e9, 0.13), tag: "冰穹灵鳐"}
	default:
		return mountThemeMeta{icon: lucide.Compass, accent: aeGoldDarkText, tintBg: core.RGBA(0xd4a94d, 0.12), tag: "坐骑"}
	}
}

func mountRarityMeta(rarity string) (label string, text, bg, border core.Color) {
	switch rarity {
	case "legendary", "传说":
		return "传说", core.RGB(0x9a5b00), core.RGBA(0xf59e0b, 0.18), core.RGB(0xd97706)
	case "epic", "史诗":
		return "史诗", core.RGB(0x6d28d9), core.RGBA(0x8b5cf6, 0.16), core.RGB(0x7c3aed)
	default:
		return "精良", core.RGB(0x1d4ed8), core.RGBA(0x3b82f6, 0.15), core.RGB(0x2563eb)
	}
}

func isMountUnlockedMask(mask uint16, id uint8) bool {
	if id < 1 || id > 16 {
		return false
	}
	return mask&(1<<(id-1)) != 0
}

func (a *clientApp) mountUnlockedMask() uint16 {
	prof := a.profileSig.Get()
	if prof == nil || prof.UnlockedMounts == 0 {
		return progression.DefaultUnlockedMounts
	}
	return prof.UnlockedMounts
}

func (a *clientApp) mountSelectedDefaultID() uint8 {
	prof := a.profileSig.Get()
	if prof == nil || prof.SelectedMount == 0 {
		return 1
	}
	return prof.SelectedMount
}

func (a *clientApp) mountUnlockedCount() int {
	mask := a.mountUnlockedMask()
	n := 0
	for _, m := range progression.MountCatalog {
		if isMountUnlockedMask(mask, m.ID) {
			n++
		}
	}
	return n
}

func (a *clientApp) mountModal() core.Node {
	currentDef := func() progression.MountDef {
		if m, ok := progression.MountByID(a.mountSelected.Get()); ok {
			return m
		}
		return progression.MountCatalog[0]
	}

	mountCard := func(def progression.MountDef) core.Node {
		theme := mountThemeFor(def.ID)
		rLabel, rText, rBg, rBorder := mountRarityMeta(def.Rarity)
		return base.Button{
			TestID: fmt.Sprintf("mount-card-%d", def.ID),
			OnPress: func(core.PressEvent) {
				a.mountSelected.Set(def.ID)
			},
			StyleFunc: func() core.Style {
				selected := a.mountSelected.Get() == def.ID
				riding := a.hud.Get().mountedID == def.ID
				bg := aeCreamCard
				bdr := aeCreamBorder
				bw := core.Points(1)
				if selected {
					bg = core.RGB(0xfff7e2)
					bdr = aeGold
					bw = 1.8
				} else if riding {
					bdr = theme.accent
					bw = 1.4
				}
				return core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Background:     bg,
					BorderWidth:    bw,
					BorderColor:    bdr,
					CornerRadius:   12,
					Padding:        core.Symmetric(9, 11),
					Gap:            10,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Width:          core.Pt(38),
								Height:         core.Pt(38),
								CornerRadius:   10,
								Background:     theme.tintBg,
								BorderWidth:    1.2,
								BorderColor:    theme.accent,
								JustifyContent: core.JustifyCenter,
								AlignItems:     core.AlignCenter,
							},
							Children: []core.Node{
								core.Icon{SVG: theme.icon(), Style: core.Style{Width: core.Pt(19), Height: core.Pt(19), Color: theme.accent}},
							},
						},
						core.View{
							Style: core.Style{Gap: 3},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.Text{
											Content: def.Name,
											Style:   core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
										},
										core.View{
											Style: core.Style{
												Background:   rBg,
												BorderWidth:  1,
												BorderColor:  rBorder,
												CornerRadius: 6,
												Padding:      core.Symmetric(1, 5),
											},
											Children: []core.Node{
												core.Text{Content: rLabel, Style: core.Style{Color: rText, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
									},
								},
								core.Text{
									Content: fmt.Sprintf("%s · 移速 +%d%%", theme.tag, def.SpeedPct),
									Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11},
								},
							},
						},
					},
				},
				core.View{
					StyleFunc: func() core.Style {
						unlocked := isMountUnlockedMask(a.mountUnlockedMask(), def.ID)
						riding := a.hud.Get().mountedID == def.ID
						isDef := a.mountSelectedDefaultID() == def.ID
						bg := core.RGBA(0x64748b, 0.14)
						if riding {
							bg = core.RGBA(0x16a34a, 0.16)
						} else if isDef && unlocked {
							bg = core.RGBA(0xd4a94d, 0.22)
						} else if unlocked {
							bg = core.RGBA(0x0284c7, 0.12)
						}
						return core.Style{
							Background:   bg,
							CornerRadius: 8,
							Padding:      core.Symmetric(3, 8),
						}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if a.hud.Get().mountedID == def.ID {
									return "骑乘中"
								}
								if !isMountUnlockedMask(a.mountUnlockedMask(), def.ID) {
									if !def.Purchasable() {
										return a.tr("collect.drop-only")
									}
									return fmt.Sprintf("%d 金", def.PriceGold)
								}
								if a.mountSelectedDefaultID() == def.ID {
									return "默认"
								}
								return "已解锁"
							},
							StyleFunc: func() core.Style {
								col := aeTextMutedOnCr
								if a.hud.Get().mountedID == def.ID {
									col = core.RGB(0x15803d)
								} else if !isMountUnlockedMask(a.mountUnlockedMask(), def.ID) {
									col = aeGoldDarkText
								} else if a.mountSelectedDefaultID() == def.ID {
									col = aeGoldDarkText
								} else {
									col = core.RGB(0x0369a1)
								}
								return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
							},
						},
					},
				},
			},
		}
	}

	listNodes := make([]core.Node, 0, len(progression.MountCatalog))
	for _, def := range progression.MountCatalog {
		listNodes = append(listNodes, mountCard(def))
	}

	leftCol := core.View{
		Style:    core.Style{Width: core.Pt(328), Gap: 8},
		Children: listNodes,
	}

	statPill := func(label string, valFn func() string) core.Node {
		return core.View{
			Style: core.Style{
				FlexGrow:     1,
				Background:   aeCreamAlt,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 10,
				Padding:      core.Symmetric(8, 10),
				Gap:          2,
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
				core.Text{ContentFunc: valFn, Style: core.Style{Color: aeNavy, FontSize: 13.5, FontWeight: core.FontWeightBold}},
			},
		}
	}

	rightCol := core.View{
		Style: core.Style{
			FlexGrow:       1,
			Background:     aeCreamCard,
			BorderWidth:    1,
			BorderColor:    aeCreamBorder,
			CornerRadius:   14,
			Padding:        core.All(16),
			JustifyContent: core.JustifySpaceBetween,
			Gap:            12,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Gap: 12},
				Children: []core.Node{
					// Crest Header
					core.View{
						StyleFunc: func() core.Style {
							theme := mountThemeFor(currentDef().ID)
							return core.Style{
								Direction:    core.Row,
								AlignItems:   core.AlignCenter,
								Gap:          14,
								Background:   theme.tintBg,
								BorderWidth:  1.2,
								BorderColor:  theme.accent,
								CornerRadius: 12,
								Padding:      core.All(14),
							}
						},
						Children: []core.Node{
							core.View{
								StyleFunc: func() core.Style {
									theme := mountThemeFor(currentDef().ID)
									return core.Style{
										Width:          core.Pt(56),
										Height:         core.Pt(56),
										CornerRadius:   14,
										Background:     aeCreamCard,
										BorderWidth:    1.5,
										BorderColor:    theme.accent,
										JustifyContent: core.JustifyCenter,
										AlignItems:     core.AlignCenter,
									}
								},
								Children: []core.Node{
									core.Icon{
										SVGFunc: func() *core.SVG { return mountThemeFor(currentDef().ID).icon() },
										StyleFunc: func() core.Style {
											return core.Style{Width: core.Pt(28), Height: core.Pt(28), Color: mountThemeFor(currentDef().ID).accent}
										},
									},
								},
							},
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 4},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
										Children: []core.Node{
											core.Text{
												TestID:      "mount-detail-name",
												ContentFunc: func() string { return currentDef().Name },
												Style:       core.Style{Color: aeNavy, FontSize: 18, FontWeight: core.FontWeightBold},
											},
											core.View{
												StyleFunc: func() core.Style {
													_, _, rBg, rBdr := mountRarityMeta(currentDef().Rarity)
													return core.Style{
														Background:   rBg,
														BorderWidth:  1,
														BorderColor:  rBdr,
														CornerRadius: 7,
														Padding:      core.Symmetric(2, 7),
													}
												},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															rLbl, _, _, _ := mountRarityMeta(currentDef().Rarity)
															return rLbl
														},
														StyleFunc: func() core.Style {
															_, rTxt, _, _ := mountRarityMeta(currentDef().Rarity)
															return core.Style{Color: rTxt, FontSize: 10.5, FontWeight: core.FontWeightBold}
														},
													},
												},
											},
										},
									},
									core.Text{
										ContentFunc: func() string {
											d := currentDef()
											return fmt.Sprintf("%s · %s", d.Subtitle, mountThemeFor(d.ID).tag)
										},
										Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
									},
								},
							},
						},
					},
					// 3 Stat Pills
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 8},
						Children: []core.Node{
							statPill("移动速度", func() string { return fmt.Sprintf("+%d%%", currentDef().SpeedPct) }),
							statPill("跳跃增强", func() string { return "+18%" }),
							statPill("骑乘方式", func() string {
								d := currentDef()
								if d.IsStanding {
									return "御剑踏空"
								}
								if d.IsHover {
									return "浮空跨骑"
								}
								return "疾驰跨骑"
							}),
						},
					},
					// Lore & Gameplay Rule
					core.View{
						Style: core.Style{
							Background:   aeCreamAlt,
							BorderWidth:  1,
							BorderColor:  aeCreamBorder,
							CornerRadius: 10,
							Padding:      core.All(12),
							Gap:          6,
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string { return currentDef().Desc },
								Style:       core.Style{Color: aeNavy, FontSize: 12.5},
							},
							core.Text{
								TestID:      "mount-detail-sources",
								ContentFunc: func() string { return a.collectibleSourcesText(currentDef().Sources) },
								Style:       core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightSemibold},
							},
							core.Text{
								Content: "野外与主城可按 Z 一键召唤/收起；施放技能、滑翔或进入秘境时自动收起坐骑。",
								Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11},
							},
						},
					},
				},
			},
			// Footer: Gold + Action Buttons
			core.View{
				Style: core.Style{Gap: 10},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceBetween,
							AlignItems:     core.AlignCenter,
							Padding:        core.Symmetric(0, 2),
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									return fmt.Sprintf("图鉴收集：%d / %d", a.mountUnlockedCount(), len(progression.MountCatalog))
								},
								Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12, FontWeight: core.FontWeightSemibold},
							},
							core.Text{
								TestID: "mount-gold-text",
								ContentFunc: func() string {
									gold := uint32(0)
									if prof := a.profileSig.Get(); prof != nil {
										gold = prof.Gold
									}
									return fmt.Sprintf("当前持有：%d 金币", gold)
								},
								Style: core.Style{Color: aeGoldDarkText, FontSize: 12.5, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Show{
						When: func() bool {
							return !isMountUnlockedMask(a.mountUnlockedMask(), currentDef().ID)
						},
						Then: func(*core.Scope) core.Node {
							// Drop-only mounts cannot be bought; name where they drop instead of offering a purchase the server refuses.
							return core.Show{
								When: func() bool { return !currentDef().Purchasable() },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "mount-drop-only",
										Style: core.Style{
											Background:     aeCreamAlt,
											BorderWidth:    1.2,
											BorderColor:    aeCreamBorder,
											CornerRadius:   999,
											Padding:        core.Symmetric(11, 16),
											AlignItems:     core.AlignCenter,
											JustifyContent: core.JustifyCenter,
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													d := currentDef()
													where := ""
													if len(d.Sources) > 0 {
														where = d.Sources[0].Name
													}
													return a.tr("collect.not-sold", where)
												},
												Style: core.Style{Color: aeTextMutedOnCr, FontSize: 13, FontWeight: core.FontWeightBold},
											},
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "mount-unlock-btn",
										OnPress: func(core.PressEvent) {
											a.unlockMountCmd(currentDef().ID)
										},
										StyleFunc: func() core.Style {
											d := currentDef()
											gold := uint32(0)
											if prof := a.profileSig.Get(); prof != nil {
												gold = prof.Gold
											}
											canBuy := int(gold) >= d.PriceGold
											bg := aeGold
											bdr := aeGoldDarkText
											if !canBuy {
												bg = aeCreamAlt
												bdr = aeCreamBorder
											}
											return core.Style{
												Direction:      core.Row,
												JustifyContent: core.JustifyCenter,
												AlignItems:     core.AlignCenter,
												Gap:            8,
												Background:     bg,
												BorderWidth:    1.4,
												BorderColor:    bdr,
												CornerRadius:   999,
												Padding:        core.Symmetric(11, 16),
											}
										},
										Children: []core.Node{
											core.Icon{
												SVG: lucide.Lock(),
												StyleFunc: func() core.Style {
													d := currentDef()
													gold := uint32(0)
													if prof := a.profileSig.Get(); prof != nil {
														gold = prof.Gold
													}
													col := aeGoldBtnText
													if int(gold) < d.PriceGold {
														col = aeTextMutedOnCr
													}
													return core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: col}
												},
											},
											core.Text{
												ContentFunc: func() string {
													d := currentDef()
													gold := uint32(0)
													if prof := a.profileSig.Get(); prof != nil {
														gold = prof.Gold
													}
													if int(gold) < d.PriceGold {
														return fmt.Sprintf("金币不足（需要 %d 金币解锁）", d.PriceGold)
													}
													return fmt.Sprintf("消耗 %d 金币解锁坐骑", d.PriceGold)
												},
												StyleFunc: func() core.Style {
													d := currentDef()
													gold := uint32(0)
													if prof := a.profileSig.Get(); prof != nil {
														gold = prof.Gold
													}
													col := aeGoldBtnText
													if int(gold) < d.PriceGold {
														col = aeTextMutedOnCr
													}
													return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold}
												},
											},
										},
									}
								},
							}
						},
						Else: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Direction: core.Row, Gap: 10},
								Children: []core.Node{
									base.Button{
										TestID: "mount-summon-btn",
										OnPress: func(core.PressEvent) {
											d := currentDef()
											if a.hud.Get().mountedID == d.ID {
												a.dismountNow()
											} else {
												a.summonMountCmd(d.ID)
												a.mountOpen.Set(false)
											}
										},
										StyleFunc: func() core.Style {
											inDungeon := a.hud.Get().zone == protocol.ZoneDungeon
											riding := a.hud.Get().mountedID == currentDef().ID
											bg := aeGold
											bdr := aeGoldDarkText
											if inDungeon {
												bg = aeCreamAlt
												bdr = aeCreamBorder
											} else if riding {
												bg = aeNavy
												bdr = aeGoldBorder
											}
											return core.Style{
												FlexGrow:       1,
												Background:     bg,
												BorderWidth:    1.4,
												BorderColor:    bdr,
												CornerRadius:   999,
												Padding:        core.Symmetric(10, 14),
												JustifyContent: core.JustifyCenter,
												AlignItems:     core.AlignCenter,
											}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if a.hud.Get().zone == protocol.ZoneDungeon {
														return "秘境内不可骑乘"
													}
													if a.hud.Get().mountedID == currentDef().ID {
														return "收起当前坐骑"
													}
													return "立即召唤骑乘"
												},
												StyleFunc: func() core.Style {
													inDungeon := a.hud.Get().zone == protocol.ZoneDungeon
													riding := a.hud.Get().mountedID == currentDef().ID
													col := aeGoldBtnText
													if inDungeon {
														col = aeTextMutedOnCr
													} else if riding {
														col = aeNavyIvory
													}
													return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold}
												},
											},
										},
									},
									base.Button{
										TestID: "mount-select-btn",
										OnPress: func(core.PressEvent) {
											a.selectMountCmd(currentDef().ID)
										},
										StyleFunc: func() core.Style {
											isDef := a.mountSelectedDefaultID() == currentDef().ID
											bg := aeNavy
											if isDef {
												bg = aeCreamAlt
											}
											return core.Style{
												Background:     bg,
												BorderWidth:    1.2,
												BorderColor:    aeGoldBorder,
												CornerRadius:   999,
												Padding:        core.Symmetric(10, 14),
												JustifyContent: core.JustifyCenter,
												AlignItems:     core.AlignCenter,
											}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if a.mountSelectedDefaultID() == currentDef().ID {
														return "已为默认 (Z)"
													}
													return "设为默认 (Z)"
												},
												StyleFunc: func() core.Style {
													col := aeNavyIvory
													if a.mountSelectedDefaultID() == currentDef().ID {
														col = aeTextMutedOnCr
													}
													return core.Style{Color: col, FontSize: 12.5, FontWeight: core.FontWeightBold}
												},
											},
										},
									},
								},
							}
						},
					},
				},
			},
		},
	}

	body := core.View{
		Style: core.Style{Direction: core.Row, Gap: 14},
		Children: []core.Node{
			leftCol,
			rightCol,
		},
	}

	return a.creamPanelWindow(
		"mount", "mount-modal", "mount-titlebar", "mount-close",
		"坐骑图鉴 · 驯兽厩",
		func() string {
			if m, ok := progression.MountByID(a.hud.Get().mountedID); ok {
				return fmt.Sprintf("正在骑乘「%s」（移速 +%d%%）· 按 Z 快速上/下坐骑", m.Name, m.SpeedPct)
			}
			return "收集艾洛利亚珍稀坐骑，按 Z 瞬召疾驰或御剑凌空"
		},
		nil,
		784, 492, core.Point{},
		func() { a.mountOpen.Set(false) },
		body,
	)
}
