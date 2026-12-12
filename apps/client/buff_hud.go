package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

type buffHoverTarget struct {
	active bool
	isBoss bool
	slot   int
	pos    core.Point
}

type buffVisualMeta struct {
	name       string
	category   string
	desc       string
	hint       string
	hintAction string // when set, hint's %s is this action's live control (inputHint)
	icon       func() *core.SVG
	accent     core.Color
	bg         core.Color
	border     core.Color
	cancelable bool
}

func buffMetaFor(kind uint8) buffVisualMeta {
	switch kind {
	case protocol.BuffAegisShield:
		return buffVisualMeta{
			name: "圣佑护盾", category: "技能增益",
			desc: "承受伤害 -50% · 移动速度 +15%",
			hint: "点击图标可取消此增益",
			icon: lucide.Shield, accent: core.RGB(0x38bdf8), bg: core.RGBA(0x0c2d48, 0.92), border: core.RGB(0x38bdf8), cancelable: true,
		}
	case protocol.BuffTauntResolve:
		return buffVisualMeta{
			name: "战意咆哮", category: "技能增益",
			desc: "移动速度 +12% · 伤害输出 +10%",
			hint: "点击图标可取消此增益",
			icon: lucide.Swords, accent: core.RGB(0xfbbf24), bg: core.RGBA(0x3b2609, 0.92), border: core.RGB(0xf59e0b), cancelable: true,
		}
	case protocol.BuffSanctuaryWard:
		return buffVisualMeta{
			name: "圣殿庇护", category: "团队增益",
			desc: "全队承受伤害 -28%",
			hint: "点击图标可取消此增益",
			icon: lucide.Shield, accent: core.RGB(0x4ade80), bg: core.RGBA(0x0b3321, 0.92), border: core.RGB(0x22c55e), cancelable: true,
		}
	case protocol.BuffSanctuaryHoT:
		return buffVisualMeta{
			name: "圣光回春", category: "持续治疗",
			desc: "每秒恢复 +14 点生命值",
			hint: "点击图标可取消此增益",
			icon: lucide.Heart, accent: core.RGB(0x86efac), bg: core.RGBA(0x0e3a28, 0.92), border: core.RGB(0x4ade80), cancelable: true,
		}
	case protocol.BuffArcaneSurge:
		return buffVisualMeta{
			name: "奥术涌动", category: "技能增益",
			desc: "伤害输出 +20% · 移动速度 +15% · 暴击率 +6%",
			hint: "点击图标可取消此增益",
			icon: lucide.Zap, accent: core.RGB(0xc084fc), bg: core.RGBA(0x2e1065, 0.92), border: core.RGB(0xa855f7), cancelable: true,
		}
	case protocol.BuffCelestialBastion:
		return buffVisualMeta{
			name: "炽焰壁垒", category: "爆发增益",
			desc: "承受伤害 -38% · 伤害输出 +12%",
			hint: "点击图标可取消此增益",
			icon: lucide.Crown, accent: core.RGB(0xfb923c), bg: core.RGBA(0x431407, 0.92), border: core.RGB(0xf97316), cancelable: true,
		}
	case protocol.BuffElixirFury:
		return buffVisualMeta{
			name: "狂战合剂", category: "药剂增益",
			desc: "伤害输出 +18% · 暴击率 +8%（换装与过图保留）",
			hint: "点击图标可取消此合剂效果",
			icon: lucide.FlaskConical, accent: core.RGB(0xf87171), bg: core.RGBA(0x450a0a, 0.92), border: core.RGB(0xef4444), cancelable: true,
		}
	case protocol.BuffElixirAegis:
		return buffVisualMeta{
			name: "磐石合剂", category: "药剂增益",
			desc: "承受伤害 -15% · 移动速度 +12%（换装与过图保留）",
			hint: "点击图标可取消此合剂效果",
			icon: lucide.FlaskConical, accent: core.RGB(0x60a5fa), bg: core.RGBA(0x172554, 0.92), border: core.RGB(0x3b82f6), cancelable: true,
		}
	case protocol.BuffFeastStarlight:
		return buffVisualMeta{
			name: "星辉盛宴", category: "料理增益",
			desc: "每秒恢复 +8 生命 · 伤害 +10% · 治疗 +10%",
			hint: "点击图标可取消此料理效果",
			icon: lucide.Utensils, accent: core.RGB(0xfde047), bg: core.RGBA(0x3b2d06, 0.92), border: core.RGB(0xeab308), cancelable: true,
		}
	case protocol.BuffSanctuaryBlessing:
		return buffVisualMeta{
			name: "神像赐福", category: "世界祝福",
			desc: "以太方尖碑庇护：移速 +10% · 治疗 +8% · 承伤 -8%",
			hint: "点击图标可取消此祝福",
			icon: lucide.Sun, accent: core.RGB(0xfef08a), bg: core.RGBA(0x362a0b, 0.92), border: core.RGB(0xfacc15), cancelable: true,
		}
	case protocol.BuffPartyTrinity:
		return buffVisualMeta{
			name: "铁三角共鸣", category: "常驻光环",
			desc: "坦+奶+输齐备：最大生命 +40 · 攻击 +10 · 暴击 +3%",
			hint: "队伍共鸣常驻生效",
			icon: lucide.Users, accent: core.RGB(0x34d399), bg: core.RGBA(0x063628, 0.90), border: core.RGB(0x10b981), cancelable: false,
		}
	case protocol.BuffGuildBlessing:
		return buffVisualMeta{
			name: "公会守护", category: "常驻光环",
			desc: "公会光环与科技树提供的常驻属性加成",
			hint: "加入公会期间常驻生效",
			icon: lucide.Flag, accent: core.RGB(0xf5d08a), bg: core.RGBA(0x2a210f, 0.90), border: core.RGB(0xd4a94d), cancelable: false,
		}
	case protocol.BuffFriendBond:
		return buffVisualMeta{
			name: "好友羁绊", category: "常驻光环",
			desc: "每层提供 +10 最大生命与 +2 攻击力（最高 6 层）",
			hint: "提升好友亲密度自动升级层数",
			icon: lucide.Sparkles, accent: core.RGB(0xf472b6), bg: core.RGBA(0x3d1129, 0.90), border: core.RGB(0xec4899), cancelable: false,
		}
	case protocol.BuffMounted:
		return buffVisualMeta{
			name: "坐骑疾驰", category: "坐骑状态",
			desc: "移动速度大幅提升 · 跳跃增强 +18%",
			hint: "按 %s 或点击图标可收起坐骑", hintAction: "mount",
			icon: lucide.Wind, accent: core.RGB(0x38bdf8), bg: core.RGBA(0x0c2d48, 0.92), border: core.RGB(0x38bdf8), cancelable: true,
		}
	case protocol.BuffScrollHaste:
		return buffVisualMeta{
			name: "疾风迅捷", category: "卷轴增益",
			desc: "移动速度 +25% · 技能冷却 -10%（持续 3 分钟）",
			hint: "点击图标可取消此卷轴效果",
			icon: lucide.Wind, accent: core.RGB(0x2dd4bf), bg: core.RGBA(0x042f2e, 0.92), border: core.RGB(0x14b8a6), cancelable: true,
		}
	case protocol.BuffFlaskArcane:
		return buffVisualMeta{
			name: "星穹奥能合剂", category: "炼金合剂",
			desc: "每秒回蓝 +5 · 技能冷却 -10% · 元素反应增伤 +15%",
			hint: "点击图标可取消此合剂效果",
			icon: lucide.FlaskConical, accent: core.RGB(0xc084fc), bg: core.RGBA(0x2e1065, 0.92), border: core.RGB(0xa855f7), cancelable: true,
		}
	case protocol.BuffWhetstoneStar:
		return buffVisualMeta{
			name: "星铁磨刀石", category: "锻造淬刃",
			desc: "武器伤害输出 +12% · 暴击率 +6%（持续 5 分钟）",
			hint: "点击图标可取消此淬刃效果",
			icon: lucide.Swords, accent: core.RGB(0xfbbf24), bg: core.RGBA(0x451a03, 0.92), border: core.RGB(0xf59e0b), cancelable: true,
		}
	case protocol.BuffRocketBoots:
		return buffVisualMeta{
			name: "疾风喷射推进", category: "工程装置",
			desc: "火箭推进全速冲刺：移动速度 +55%（持续 12 秒）",
			hint: "点击图标可取消此推进效果",
			icon: lucide.Zap, accent: core.RGB(0x38bdf8), bg: core.RGBA(0x082f49, 0.92), border: core.RGB(0x0ea5e9), cancelable: true,
		}
	case protocol.BuffCookedSkewers:
		return buffVisualMeta{
			name: "星焰风味烤串", category: "烹饪料理",
			desc: "暴击率 +6% · 移动速度 +10%（持续 5 分钟）",
			hint: "点击图标可取消此料理效果",
			icon: lucide.Utensils, accent: core.RGB(0xfb923c), bg: core.RGBA(0x431407, 0.92), border: core.RGB(0xf97316), cancelable: true,
		}
	case protocol.BuffBattlePetAura:
		return buffVisualMeta{
			name: "宠物光环", category: "伙伴光环",
			desc: "出战战斗宠物提供的常驻属性光环（随宠物等级成长）",
			hint: "按 %s 打开伙伴与召唤中心管理", hintAction: "pets",
			icon: lucide.Sparkles, accent: core.RGB(0xc084fc), bg: core.RGBA(0x2e1065, 0.92), border: core.RGB(0xa855f7), cancelable: false,
		}
	case protocol.BuffFestivalBlessing:
		return buffVisualMeta{
			name: "节日星辉赐福", category: "节日祝福",
			desc: "庆典星辉庇护：伤害 +10% · 治疗 +10% · 移速 +10% · 暴击 +4%",
			hint: "点击图标可取消此节日赐福",
			icon: lucide.Star, accent: core.RGB(0xfde047), bg: core.RGBA(0x3b1f5e, 0.94), border: core.RGB(0xfacc15), cancelable: true,
		}
	case protocol.BuffHomesteadRested:
		return buffVisualMeta{
			name: "庄园休憩赐福", category: "庄园增益",
			desc: "在星穹庄园充分休憩：伤害 +12% · 治疗 +12% · 移速 +10% · 暴击 +5%",
			hint: "点击图标可取消此庄园赐福，按 %s 管理星穹庄园", hintAction: "realm",
			icon: lucide.Castle, accent: core.RGB(0x5eead4), bg: core.RGBA(0x134e4a, 0.94), border: core.RGB(0x14b8a6), cancelable: true,
		}
	case protocol.BuffAbyssalCurse:
		return buffVisualMeta{
			name: "深渊诅咒", category: "负面减益",
			desc: "每秒受到 14 点暗影伤害 · 输出降低 12%（可叠加 2 层）",
			hint: "可由治疗职业「净化脉冲」驱散",
			icon: lucide.Skull, accent: core.RGB(0xe879f9), bg: core.RGBA(0x3b0764, 0.94), border: core.RGB(0xd946ef), cancelable: false,
		}
	case protocol.BuffSolarBurn:
		return buffVisualMeta{
			name: "烈焰灼烧", category: "负面减益",
			desc: "每秒受到 10 点灼烧伤害（可叠加 3 层）",
			hint: "持续燃烧效果",
			icon: lucide.Flame, accent: core.RGB(0xfb923c), bg: core.RGBA(0x451208, 0.94), border: core.RGB(0xef4444), cancelable: false,
		}
	case protocol.BuffBossExposed:
		return buffVisualMeta{
			name: "破防易伤", category: "首领减益",
			desc: "首领施法被打断，承受的所有伤害提高 30%",
			hint: "抓住爆发窗口全力输出",
			icon: lucide.ShieldAlert, accent: core.RGB(0xf87171), bg: core.RGBA(0x450a0a, 0.94), border: core.RGB(0xef4444), cancelable: false,
		}
	case protocol.BuffBossShielded:
		return buffVisualMeta{
			name: "晶柱护盾", category: "首领增益",
			desc: "场上有守护晶柱/星陨法球存活，首领受到大幅减伤",
			hint: "优先转火击破场上晶柱破盾",
			icon: lucide.Star, accent: core.RGB(0x7dd3fc), bg: core.RGBA(0x0c2742, 0.94), border: core.RGB(0x38bdf8), cancelable: false,
		}
	case protocol.BuffSunderArmor:
		return buffVisualMeta{
			name: "破甲裂防", category: "战斗减益",
			desc: "护甲破碎，每层承受的伤害提高 10%（最高叠加 3 层）",
			hint: "圣盾先锋重击与疾风碎裂施加",
			icon: lucide.Swords, accent: core.RGB(0xfbbf24), bg: core.RGBA(0x451a03, 0.94), border: core.RGB(0xf59e0b), cancelable: false,
		}
	case protocol.BuffFrostbite:
		return buffVisualMeta{
			name: "冻伤迟缓", category: "元素减益",
			desc: "寒霜侵蚀，移动速度与攻击频率降低 25%",
			hint: "冰霜技能施加",
			icon: lucide.Snowflake, accent: core.RGB(0x7dd3fc), bg: core.RGBA(0x082f49, 0.94), border: core.RGB(0x38bdf8), cancelable: false,
		}
	case protocol.BuffTauntFixate:
		return buffVisualMeta{
			name: "强制嘲讽", category: "仇恨锁定",
			desc: "被坦克强力嘲讽锁定，3.5 秒内无法转移目标且承受伤害 +5%",
			hint: "输出与治疗可安心爆发",
			icon: lucide.Flame, accent: core.RGB(0xf87171), bg: core.RGBA(0x450a0a, 0.94), border: core.RGB(0xef4444), cancelable: false,
		}
	default:
		return buffVisualMeta{
			name: "状态效果", category: "增益",
			desc: "当前激活的战斗状态效果",
			icon: lucide.Sparkles, accent: aeGoldText, bg: aeHudDark, border: aeHudGoldBorder,
		}
	}
}

func buffMetaForView(bf protocol.BuffView) buffVisualMeta {
	meta := buffMetaFor(bf.Kind)
	if bf.Kind == protocol.BuffMounted {
		if m, ok := progression.MountByID(bf.Stacks); ok {
			theme := mountThemeFor(m.ID)
			meta.name = "骑乘 · " + m.Name
			meta.desc = fmt.Sprintf("移动速度 +%d%% · 跳跃增强 +18%%", m.SpeedPct)
			meta.icon = theme.icon
			meta.accent = theme.accent
			meta.border = theme.accent
		}
	} else if bf.Kind == protocol.BuffBattlePetAura && bf.Stacks >= 1 && int(bf.Stacks) <= len(progression.BattlePetCatalog) {
		def := progression.BattlePetCatalog[bf.Stacks-1]
		meta.name = "宠物 · " + def.Name
		meta.desc = def.AuraDesc
		meta.accent = core.RGB(def.ColorRGB)
		meta.border = core.RGB(def.AccentRGB)
	}
	return meta
}

func formatBuffTimerShort(sec uint16, passive bool) string {
	if passive {
		return "∞"
	}
	if sec >= 60 {
		return fmt.Sprintf("%dm", (sec+59)/60)
	}
	return fmt.Sprintf("%ds", sec)
}

func formatBuffTimerLong(sec uint16, passive bool) string {
	if passive {
		return "常驻生效"
	}
	if sec >= 60 {
		return fmt.Sprintf("剩余 %02d:%02d", sec/60, sec%60)
	}
	return fmt.Sprintf("剩余 %d 秒", sec)
}

func (a *clientApp) cancelPlayerBuffCmd(kind uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdCancelBuff, Arg: kind})
}

func (a *clientApp) playerBuffBar() core.Node {
	tile := func(idx int) core.Node {
		getBuff := func() (protocol.BuffView, bool) {
			vm := a.hud.Get()
			if vm == nil || idx >= len(vm.playerBuffs) {
				return protocol.BuffView{}, false
			}
			return vm.playerBuffs[idx], true
		}
		return core.Show{
			When: func() bool {
				_, ok := getBuff()
				return ok
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
					OnMouseEnter: func(ev core.MouseEvent) {
						a.hoveredBuff.Set(buffHoverTarget{active: true, isBoss: false, slot: idx, pos: ev.PagePosition})
					},
					OnMouseMove: func(ev core.MouseEvent) {
						a.hoveredBuff.Set(buffHoverTarget{active: true, isBoss: false, slot: idx, pos: ev.PagePosition})
					},
					OnMouseLeave: func(core.MouseEvent) {
						cur := a.hoveredBuff.Get()
						if cur.active && !cur.isBoss && cur.slot == idx {
							a.hoveredBuff.Set(buffHoverTarget{})
						}
					},
					Children: []core.Node{
						base.Button{
							TestID: fmt.Sprintf("hud-buff-%d", idx),
							OnPress: func(core.PressEvent) {
								if bf, ok := getBuff(); ok {
									meta := buffMetaForView(bf)
									if meta.cancelable && (bf.Kind == protocol.BuffMounted || bf.Flags&(protocol.BuffFlagDebuff|protocol.BuffFlagPassive) == 0) {
										a.hoveredBuff.Set(buffHoverTarget{})
										a.cancelPlayerBuffCmd(bf.Kind)
									}
								}
							},
							StyleFunc: func() core.Style {
								bf, _ := getBuff()
								meta := buffMetaForView(bf)
								return core.Style{
									Width:          core.Pt(30),
									Height:         core.Pt(30),
									CornerRadius:   7,
									Background:     meta.bg,
									BorderWidth:    1.5,
									BorderColor:    meta.border,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								}
							},
							Children: []core.Node{
								core.Icon{
									SVGFunc: func() *core.SVG {
										bf, _ := getBuff()
										return buffMetaForView(bf).icon()
									},
									StyleFunc: func() core.Style {
										bf, _ := getBuff()
										meta := buffMetaForView(bf)
										return core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: meta.accent}
									},
								},
								core.Show{
									When: func() bool {
										bf, ok := getBuff()
										return ok && bf.Kind != protocol.BuffMounted && bf.Kind != protocol.BuffBattlePetAura && bf.Stacks > 1
									},
									Then: func(*core.Scope) core.Node {
										return core.View{
											Style: core.Style{
												Position:     core.Absolute,
												Right:        core.Pt(-2),
												Bottom:       core.Pt(-2),
												Background:   core.RGBA(0x0b1024, 0.95),
												BorderWidth:  1,
												BorderColor:  aeGoldBorder,
												CornerRadius: 5,
												Padding:      core.Symmetric(0, 3),
											},
											Children: []core.Node{
												core.Text{
													ContentFunc: func() string {
														bf, _ := getBuff()
														return fmt.Sprintf("%d", bf.Stacks)
													},
													Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 8.5, FontWeight: core.FontWeightBold},
												},
											},
										}
									},
								},
							},
						},
						core.View{
							Style: core.Style{
								Background:   core.RGBA(0x0b1024, 0.78),
								CornerRadius: 4,
								Padding:      core.Symmetric(0, 4),
							},
							Children: []core.Node{
								core.Text{
									TestID: fmt.Sprintf("hud-buff-timer-%d", idx),
									ContentFunc: func() string {
										bf, ok := getBuff()
										if !ok {
											return ""
										}
										if bf.Kind == protocol.BuffMounted {
											return "骑乘"
										}
										return formatBuffTimerShort(bf.RemainingSec, bf.Flags&protocol.BuffFlagPassive != 0)
									},
									StyleFunc: func() core.Style {
										bf, _ := getBuff()
										col := aeIvory
										if bf.Flags&protocol.BuffFlagDebuff != 0 {
											col = core.RGB(0xfda4af)
										} else if bf.Kind == protocol.BuffMounted || bf.Flags&protocol.BuffFlagPassive != 0 {
											col = aeGoldText
										}
										return core.Style{Color: col, FontSize: 9, FontWeight: core.FontWeightBold}
									},
								},
							},
						},
					},
				}
			},
		}
	}

	tiles := make([]core.Node, protocol.MaxPlayerBuffs)
	for i := range protocol.MaxPlayerBuffs {
		tiles[i] = tile(i)
	}
	return core.Show{
		When: func() bool {
			vm := a.hud.Get()
			return vm != nil && len(vm.playerBuffs) > 0
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID:        "hud-player-buffs",
				PointerEvents: core.PointerEventsBoxNone,
				Style: core.Style{
					Width:     core.Pt(284),
					Direction: core.Row,
					Wrap:      core.Wrap,
					Gap:       5,
				},
				Children: tiles,
			}
		},
	}
}

func (a *clientApp) bossDebuffBar() core.Node {
	chip := func(idx int) core.Node {
		getBuff := func() (protocol.BuffView, bool) {
			vm := a.hud.Get()
			if vm == nil || idx >= len(vm.bossBuffs) {
				return protocol.BuffView{}, false
			}
			return vm.bossBuffs[idx], true
		}
		return core.Show{
			When: func() bool {
				_, ok := getBuff()
				return ok
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("boss-buff-%d", idx),
					OnMouseEnter: func(ev core.MouseEvent) {
						a.hoveredBuff.Set(buffHoverTarget{active: true, isBoss: true, slot: idx, pos: ev.PagePosition})
					},
					OnMouseMove: func(ev core.MouseEvent) {
						a.hoveredBuff.Set(buffHoverTarget{active: true, isBoss: true, slot: idx, pos: ev.PagePosition})
					},
					OnMouseLeave: func(core.MouseEvent) {
						cur := a.hoveredBuff.Get()
						if cur.active && cur.isBoss && cur.slot == idx {
							a.hoveredBuff.Set(buffHoverTarget{})
						}
					},
					StyleFunc: func() core.Style {
						bf, _ := getBuff()
						meta := buffMetaFor(bf.Kind)
						return core.Style{
							Direction:    core.Row,
							AlignItems:   core.AlignCenter,
							Background:   meta.bg,
							BorderWidth:  1.2,
							BorderColor:  meta.border,
							CornerRadius: 999,
							Padding:      core.Symmetric(2, 8),
							Gap:          4,
						}
					},
					Children: []core.Node{
						core.Icon{
							SVGFunc: func() *core.SVG {
								bf, _ := getBuff()
								return buffMetaFor(bf.Kind).icon()
							},
							StyleFunc: func() core.Style {
								bf, _ := getBuff()
								meta := buffMetaFor(bf.Kind)
								return core.Style{Width: core.Pt(11), Height: core.Pt(11), Color: meta.accent}
							},
						},
						core.Text{
							TestID: fmt.Sprintf("boss-buff-text-%d", idx),
							ContentFunc: func() string {
								bf, ok := getBuff()
								if !ok {
									return ""
								}
								meta := buffMetaFor(bf.Kind)
								stackTxt := ""
								if bf.Stacks > 1 {
									stackTxt = fmt.Sprintf("×%d", bf.Stacks)
								}
								if bf.Flags&protocol.BuffFlagPassive != 0 {
									return meta.name + stackTxt
								}
								return fmt.Sprintf("%s%s %ds", meta.name, stackTxt, bf.RemainingSec)
							},
							Style: core.Style{Color: aeIvory, FontSize: 10, FontWeight: core.FontWeightBold},
						},
					},
				}
			},
		}
	}

	chips := make([]core.Node, protocol.MaxBossBuffs)
	for i := range protocol.MaxBossBuffs {
		chips[i] = chip(i)
	}
	return core.Show{
		When: func() bool {
			vm := a.hud.Get()
			return vm != nil && vm.zone == protocol.ZoneDungeon && len(vm.bossBuffs) > 0
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID:        "hud-boss-debuffs",
				PointerEvents: core.PointerEventsBoxNone,
				Style: core.Style{
					Direction:      core.Row,
					Wrap:           core.Wrap,
					JustifyContent: core.JustifyCenter,
					Gap:            5,
				},
				Children: chips,
			}
		},
	}
}

func (a *clientApp) resolveHoveredBuff() (protocol.BuffView, bool) {
	ht := a.hoveredBuff.Get()
	if !ht.active {
		return protocol.BuffView{}, false
	}
	vm := a.hud.Get()
	if vm == nil {
		return protocol.BuffView{}, false
	}
	list := vm.playerBuffs
	if ht.isBoss {
		list = vm.bossBuffs
	}
	if ht.slot < 0 || ht.slot >= len(list) {
		return protocol.BuffView{}, false
	}
	return list[ht.slot], true
}

func (a *clientApp) buffTooltipOverlay() core.Node {
	return core.Show{
		When: func() bool {
			_, ok := a.resolveHoveredBuff()
			return ok
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID:        "buff-tooltip",
				PointerEvents: core.PointerEventsNone,
				StyleFunc: func() core.Style {
					ht := a.hoveredBuff.Get()
					bf, _ := a.resolveHoveredBuff()
					meta := buffMetaForView(bf)
					const tipW = 248.0
					const tipH = 108.0
					x := float64(ht.pos.X) + 14
					y := float64(ht.pos.Y) + 14
					if x+tipW > 1264 {
						x = float64(ht.pos.X) - tipW - 14
					}
					if x < 12 {
						x = 12
					}
					if y+tipH > 744 {
						y = float64(ht.pos.Y) - tipH - 12
					}
					if y < 12 {
						y = 12
					}
					return core.Style{
						Position:     core.Absolute,
						ZIndex:       100000,
						Left:         core.Pt(core.Points(x)),
						Top:          core.Pt(core.Points(y)),
						Width:        core.Pt(tipW),
						Background:   core.RGBA(0x0b1024, 0.96),
						BorderWidth:  1.4,
						BorderColor:  meta.border,
						CornerRadius: 10,
						Padding:      core.All(10),
						Gap:          5,
					}
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
								Children: []core.Node{
									core.Icon{
										SVGFunc: func() *core.SVG {
											bf, _ := a.resolveHoveredBuff()
											return buffMetaForView(bf).icon()
										},
										StyleFunc: func() core.Style {
											bf, _ := a.resolveHoveredBuff()
											return core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: buffMetaForView(bf).accent}
										},
									},
									core.Text{
										ContentFunc: func() string {
											bf, _ := a.resolveHoveredBuff()
											meta := buffMetaForView(bf)
											if bf.Kind != protocol.BuffMounted && bf.Kind != protocol.BuffBattlePetAura && bf.Stacks > 1 {
												return fmt.Sprintf("%s ×%d", meta.name, bf.Stacks)
											}
											return meta.name
										},
										Style: core.Style{Color: core.RGB(0xfef3c7), FontSize: 13, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									bf, _ := a.resolveHoveredBuff()
									return buffMetaForView(bf).category
								},
								StyleFunc: func() core.Style {
									bf, _ := a.resolveHoveredBuff()
									return core.Style{Color: buffMetaForView(bf).accent, FontSize: 10.5, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
					core.Text{
						ContentFunc: func() string {
							bf, _ := a.resolveHoveredBuff()
							return buffMetaForView(bf).desc
						},
						Style: core.Style{Color: aeIvory, FontSize: 11.5},
					},
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									bf, _ := a.resolveHoveredBuff()
									if bf.Kind == protocol.BuffMounted {
										return "骑乘中"
									}
									return formatBuffTimerLong(bf.RemainingSec, bf.Flags&protocol.BuffFlagPassive != 0)
								},
								Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
							},
							core.Text{
								ContentFunc: func() string {
									bf, _ := a.resolveHoveredBuff()
									m := buffMetaForView(bf)
									if m.hintAction != "" {
										return fmt.Sprintf(m.hint, a.inputHint(m.hintAction))
									}
									return m.hint
								},
								Style: core.Style{Color: aeMuted, FontSize: 10},
							},
						},
					},
				},
			}
		},
	}
}
