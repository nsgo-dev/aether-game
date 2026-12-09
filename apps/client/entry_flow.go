package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const (
	entryLauncher = 0
	entryLogin    = 1
	entryServers  = 2
	entryChars    = 3
	entryLoading  = 4
)

type realmServer struct {
	name    string
	status  string // 流畅 / 繁忙 / 爆满 / 维护
	tag     string // 推荐 / 新服 / ""
	pingMS  int
	opened  string
	loadPct int
}

type realmRegion struct {
	id      string
	name    string
	sub     string
	servers []realmServer
}

var realmRegions = []realmRegion{
	{
		id: "asia", name: "亚洲 · 东京", sub: "中日韩玩家推荐",
		servers: []realmServer{
			{name: "晨星", status: "流畅", tag: "推荐", pingMS: 38, opened: "2024.03", loadPct: 62},
			{name: "苍穹之誓", status: "繁忙", tag: "", pingMS: 41, opened: "2024.03", loadPct: 84},
			{name: "风鸣港", status: "流畅", tag: "新服", pingMS: 36, opened: "2026.12", loadPct: 35},
			{name: "银月湾", status: "爆满", tag: "", pingMS: 44, opened: "2024.06", loadPct: 99},
			{name: "潮汐神殿", status: "流畅", tag: "", pingMS: 39, opened: "2025.01", loadPct: 48},
			{name: "雷鸣峡谷", status: "维护", tag: "", pingMS: 0, opened: "2025.08", loadPct: 0},
			{name: "琥珀高地", status: "繁忙", tag: "", pingMS: 42, opened: "2025.04", loadPct: 78},
			{name: "星落原野", status: "流畅", tag: "", pingMS: 40, opened: "2025.10", loadPct: 41},
		},
	},
	{
		id: "sea", name: "亚洲 · 新加坡", sub: "东南亚 / 港澳台",
		servers: []realmServer{
			{name: "南风群岛", status: "流畅", tag: "推荐", pingMS: 72, opened: "2024.05", loadPct: 55},
			{name: "珊瑚之心", status: "繁忙", tag: "", pingMS: 75, opened: "2024.05", loadPct: 81},
			{name: "翡翠沙洲", status: "流畅", tag: "新服", pingMS: 70, opened: "2026.12", loadPct: 30},
			{name: "赤阳岬", status: "爆满", tag: "", pingMS: 78, opened: "2024.09", loadPct: 98},
		},
	},
	{
		id: "na", name: "北美", sub: "North America",
		servers: []realmServer{
			{name: "Dawnspire", status: "流畅", tag: "推荐", pingMS: 128, opened: "2024.03", loadPct: 58},
			{name: "Stormreach", status: "繁忙", tag: "", pingMS: 131, opened: "2024.03", loadPct: 83},
			{name: "Mistvale", status: "流畅", tag: "新服", pingMS: 126, opened: "2026.12", loadPct: 28},
			{name: "Ironcrest", status: "维护", tag: "", pingMS: 0, opened: "2025.03", loadPct: 0},
		},
	},
	{
		id: "eu", name: "欧洲", sub: "Europe",
		servers: []realmServer{
			{name: "Silvermere", status: "流畅", tag: "推荐", pingMS: 212, opened: "2024.03", loadPct: 60},
			{name: "Brightwater", status: "繁忙", tag: "", pingMS: 218, opened: "2024.04", loadPct: 80},
			{name: "Emberfall", status: "流畅", tag: "新服", pingMS: 209, opened: "2026.12", loadPct: 33},
			{name: "Frostholm", status: "爆满", tag: "", pingMS: 221, opened: "2024.10", loadPct: 97},
		},
	},
}

func serverStatusColor(status string) core.Color {
	switch status {
	case "流畅":
		return aeGreen
	case "繁忙":
		return aeGold
	case "爆满":
		return core.RGB(0xff7a6b)
	default:
		return core.RGB(0x8a93a8)
	}
}

func (a *clientApp) selectedRegion() realmRegion {
	idx := a.selectedRegionIdx.Get()
	if idx < 0 || idx >= len(realmRegions) {
		idx = 0
	}
	return realmRegions[idx]
}

func (a *clientApp) selectedServer() realmServer {
	reg := a.selectedRegion()
	idx := a.selectedServerIdx.Get()
	if idx < 0 || idx >= len(reg.servers) {
		idx = 0
	}
	return reg.servers[idx]
}

func (a *clientApp) beginWorldLoading(startInHub bool) {
	a.loadingToHub = startInHub
	a.loadingProgress.Set(18)
	a.entryStage.Set(entryLoading)
}

func (a *clientApp) finishWorldLoading() {
	if a.entryStage.Get() != entryLoading {
		return
	}
	a.entryStage.Set(entryChars)
	a.connect(a.loadingToHub)
}

func (a *clientApp) entryFlowOverlay() core.Node {
	return core.Show{
		When: func() bool { return a.entryStage.Get() == entryChars },
		Then: func(*core.Scope) core.Node { return a.lobbyOverlay() },
		Else: func(*core.Scope) core.Node {
			return core.View{
				Style: core.Style{
					Position: core.Absolute,
					Top:      core.Pt(0),
					Right:    core.Pt(0),
					Bottom:   core.Pt(0),
					Left:     core.Pt(0),
				},
				Children: []core.Node{
					core.Show{
						When: func() bool { return a.entryStage.Get() == entryLauncher },
						Then: func(*core.Scope) core.Node { return a.launcherScreen() },
					},
					core.Show{
						When: func() bool { return a.entryStage.Get() == entryLogin },
						Then: func(*core.Scope) core.Node { return a.loginScreen() },
					},
					core.Show{
						When: func() bool { return a.entryStage.Get() == entryServers },
						Then: func(*core.Scope) core.Node { return a.serverSelectScreen() },
					},
					core.Show{
						When: func() bool { return a.entryStage.Get() == entryLoading },
						Then: func(*core.Scope) core.Node { return a.loadingScreen() },
					},
				},
			}
		},
	}
}

func (a *clientApp) launcherScreen() core.Node {
	return core.View{
		TestID: "screen-launcher",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x0a1028, 0.22),
			JustifyContent: core.JustifySpaceBetween,
		},
		Children: []core.Node{
			// Top Launcher Strip
			core.View{
				Style: core.Style{
					Height:         core.Pt(46),
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Background:     core.RGBA(0x0c1226, 0.58),
					Padding:        core.Edges{Left: 86, Right: 24},
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
						Children: []core.Node{
							core.Text{Content: "✦ 艾洛利亚启动器", Style: core.Style{Color: aeGoldText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
							core.Text{Content: "国际服 · 简体中文", Style: core.Style{Color: aeSoft, FontSize: 11.5}},
						},
					},
					core.Text{Content: "v3.2.0", Style: core.Style{Color: aeMuted, FontSize: 11.5}},
				},
			},
			// Middle Left Hero Title + Version Banner & Notices
			core.View{
				Style: core.Style{
					FlexGrow:       1,
					JustifyContent: core.JustifySpaceBetween,
					Padding:        core.Edges{Top: 32, Left: 64, Right: 64, Bottom: 24},
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Gap: 4},
						Children: []core.Node{
							core.Text{Content: "A E L O R I A", Style: core.Style{Color: aeGoldText, FontSize: 15, FontWeight: core.FontWeightBold}},
							core.Text{Content: "艾洛利亚", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 52, FontWeight: core.FontWeightBold}},
							core.Text{Content: "浮 空 纪 元", Style: core.Style{Color: core.RGB(0xffe9b8), FontSize: 22, FontWeight: core.FontWeightBold}},
							core.Text{Content: "乘风而起，于七座浮空岛之间书写你的誓约", Style: core.Style{Color: aeIvory, FontSize: 14, Padding: core.Edges{Top: 6}}},
						},
					},
					core.View{
						Style: core.Style{Width: core.Pt(520), Gap: 10},
						Children: []core.Node{
							// 3.2 Tidal Echoes ocean-blue feature card with character keyart on right
							core.View{
								Style: core.Style{
									Direction:      core.Row,
									JustifyContent: core.JustifySpaceBetween,
									AlignItems:     core.AlignCenter,
									Height:         core.Pt(162),
									Background:     core.RGBA(0x1a4a78, 0.90),
									BorderWidth:    1,
									BorderColor:    core.RGBA(0xf3d48a, 0.55),
									CornerRadius:   14,
									Padding:        core.Edges{Top: 14, Bottom: 14, Left: 22, Right: 14},
									Overflow:       core.Hidden,
									Gap:            12,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 6},
										Children: []core.Node{
											core.View{
												Style: core.Style{AlignSelf: core.AlignStart, Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(2, 10)},
												Children: []core.Node{
													core.Text{Content: "新版本", Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold}},
												},
											},
											core.Text{Content: "3.2「潮汐回响」", Style: core.Style{Color: aeIvory, FontSize: 25, FontWeight: core.FontWeightBold}},
											core.Text{Content: "新区域「沉没神殿」· 新职业「织风者」· 12月12日全服开启", Style: core.Style{Color: core.RGB(0xddf2fa), FontSize: 12.5}},
										},
									},
									core.Image{
										Source: artImageSource("portrait_cleric.jpg"),
										Style: core.Style{
											Width:        core.Pt(122),
											Height:       core.Pt(138),
											CornerRadius: 10,
											BorderWidth:  1,
											BorderColor:  core.RGBA(0xf3d48a, 0.45),
											Overflow:     core.Hidden,
										},
									},
								},
							},
							// .dark-lite Notice Card
							core.View{
								Style: core.Style{
									Background:   aeHudDarkLite,
									CornerRadius: 14,
									Padding:      core.Symmetric(12, 16),
									Gap:          7,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 18},
										Children: []core.Node{
											core.Text{Content: "公告", Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold}},
											core.Text{Content: "活动", Style: core.Style{Color: aeMuted, FontSize: 13}},
											core.Text{Content: "资讯", Style: core.Style{Color: aeMuted, FontSize: 13}},
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
										Children: []core.Node{
											core.Text{Content: "3.2 版本「潮汐回响」更新说明与维护补偿", Style: core.Style{Color: aeIvory, FontSize: 12}},
											core.Text{Content: "12/09", Style: core.Style{Color: aeMuted, FontSize: 11.5}},
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
										Children: []core.Node{
											core.Text{Content: "限时活动「星落之夜」：登录即领 300 枚星辉结晶", Style: core.Style{Color: aeIvory, FontSize: 12}},
											core.Text{Content: "12/08", Style: core.Style{Color: aeMuted, FontSize: 11.5}},
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
										Children: []core.Node{
											core.Text{Content: "新职业「织风者」技能前瞻：以风为弦，治愈与切割", Style: core.Style{Color: aeIvory, FontSize: 12}},
											core.Text{Content: "12/05", Style: core.Style{Color: aeMuted, FontSize: 11.5}},
										},
									},
								},
							},
						},
					},
				},
			},
			// Full-width bottom launcher bar
			core.View{
				Style: core.Style{
					Height:         core.Pt(84),
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     core.RGBA(0x0a0f22, 0.88),
					Padding:        core.Edges{Left: 64, Right: 40},
					Gap:            28,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{FlexGrow: 1, MaxWidth: core.Pt(640), Gap: 8},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
								Children: []core.Node{
									core.Text{Content: "游戏已是最新版本 v3.2.0 · 资源校验完成", Style: core.Style{Color: aeIvory, FontSize: 12.5}},
									core.Text{Content: "已安装 42.8 GB · Aeloria", Style: core.Style{Color: aeMuted, FontSize: 12}},
								},
							},
							core.View{
								Style: core.Style{Height: core.Pt(6), Background: core.RGBA(0x000000, 0.45), CornerRadius: 4, Overflow: core.Hidden},
								Children: []core.Node{
									core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pt(6), Background: aeGold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
						Children: []core.Node{
							core.View{
								Style: core.Style{
									Width:          core.Pt(52),
									Height:         core.Pt(52),
									Background:     aeHudDark,
									BorderWidth:    1,
									BorderColor:    aeHudGoldStrong,
									CornerRadius:   12,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{
									core.Icon{SVG: lucide.SlidersHorizontal(), Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: aeGoldText}},
								},
							},
							base.Button{
								TestID:  "launcher-start-btn",
								OnPress: func(core.PressEvent) { a.entryStage.Set(entryLogin) },
								Style: core.Style{
									Width:          core.Pt(220),
									Height:         core.Pt(52),
									Background:     aeGold,
									CornerRadius:   999,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{
									core.Text{Content: "▶  开始游戏", Style: core.Style{Color: aeGoldBtnText, FontSize: 17, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (a *clientApp) loginScreen() core.Node {
	oauthBtn := func(testID, badge, label string, badgeCol core.Color) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				a.loginAccount.Set(label + " 旅者")
				a.entryStage.Set(entryServers)
			},
			Style: core.Style{
				FlexGrow:       1,
				FlexBasis:      core.Pct(46),
				Height:         core.Pt(40),
				Direction:      core.Row,
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamInputBdr,
				CornerRadius:   999,
				JustifyContent: core.JustifyStart,
				AlignItems:     core.AlignCenter,
				Padding:        core.Edges{Left: 18, Right: 12},
				Gap:            10,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:          core.Pt(20),
						Height:         core.Pt(20),
						CornerRadius:   10,
						Background:     badgeCol,
						JustifyContent: core.JustifyCenter,
						AlignItems:     core.AlignCenter,
					},
					Children: []core.Node{
						core.Text{Content: badge, Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold}},
					},
				},
				core.Text{Content: label, Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
			},
		}
	}

	roundBtn := func(testID string, svg *core.SVG, onPress func()) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				if onPress != nil {
					onPress()
				}
			},
			Style: core.Style{
				Width:          core.Pt(44),
				Height:         core.Pt(44),
				CornerRadius:   22,
				Background:     core.RGBA(0x0e152c, 0.56),
				BorderWidth:    1,
				BorderColor:    core.RGBA(0xf3d48a, 0.60),
				JustifyContent: core.JustifyCenter,
				AlignItems:     core.AlignCenter,
			},
			Children: []core.Node{
				core.Icon{SVG: svg, Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: aeNavyIvory}},
			},
		}
	}

	return core.View{
		TestID: "screen-login",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x0a1430, 0.14),
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Padding:        core.Edges{Top: 44, Left: 64, Right: 82, Bottom: 32},
		},
		Children: []core.Node{
			// Left compass emblem & brand + bottom-left 3 circular icon buttons
			core.View{
				Style: core.Style{JustifyContent: core.JustifySpaceBetween, Height: core.Pct(100), Padding: core.Symmetric(10, 0)},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 16},
						Children: []core.Node{
							logoMark(72, "login-emblem"),
							core.View{
								Style: core.Style{Gap: 3},
								Children: []core.Node{
									core.Text{Content: "艾洛利亚", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 48, FontWeight: core.FontWeightBold}},
									core.Text{Content: "AELORIA  —  浮空纪元", Style: core.Style{Color: aeNavyIvory, FontSize: 14, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 12},
						Children: []core.Node{
							roundBtn("login-notice-btn", lucide.Megaphone(), nil),
							roundBtn("login-repair-btn", lucide.Wrench(), nil),
							roundBtn("login-back-launcher", lucide.Power(), func() { a.entryStage.Set(entryLauncher) }),
						},
					},
				},
			},
			// Right .cream Ivory Card with inner gold .frame
			core.View{
				Style: core.Style{AlignItems: core.AlignEnd, Gap: 10},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Width:        core.Pt(436),
							Background:   aeCreamBg,
							BorderWidth:  1.2,
							BorderColor:  core.RGBA(0xc9a24b, 0.65),
							CornerRadius: 20,
							Padding:      core.All(8),
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{
									BorderWidth:  1,
									BorderColor:  aeCreamFrame,
									CornerRadius: 13,
									Padding:      core.Symmetric(26, 30),
									Gap:          13,
								},
								Children: []core.Node{
									// Title + Gold Divider with 3 diamond markers
									core.View{
										Style: core.Style{AlignItems: core.AlignCenter, Gap: 8},
										Children: []core.Node{
											core.Text{Content: "欢迎回来，旅者", Style: core.Style{Color: aeNavy, FontSize: 24, FontWeight: core.FontWeightBold}},
											core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Width: core.Pt(210), Gap: 8},
												Children: []core.Node{
													core.View{Style: core.Style{FlexGrow: 1, Height: core.Pt(1), Background: aeGoldBorder}},
													core.View{Style: core.Style{Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 1, BorderWidth: 1, BorderColor: aeGoldBorder}},
													core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 2, Background: aeGoldBorder}},
													core.View{Style: core.Style{Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 1, BorderWidth: 1, BorderColor: aeGoldBorder}},
													core.View{Style: core.Style{FlexGrow: 1, Height: core.Pt(1), Background: aeGoldBorder}},
												},
											},
										},
									},
									// Pill Toggle: 邮箱登录 | 通行密钥
									core.View{
										Style: core.Style{Direction: core.Row, Background: aeCreamPillBg, CornerRadius: 999, Padding: core.All(4)},
										Children: []core.Node{
											base.Button{
												OnPress: func(core.PressEvent) { a.loginMode.Set(0) },
												StyleFunc: func() core.Style {
													bg := core.RGBA(0x000000, 0)
													if a.loginMode.Get() == 0 {
														bg = aeCreamCard
													}
													return core.Style{FlexGrow: 1, Height: core.Pt(36), Background: bg, CornerRadius: 999, JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter}
												},
												Children: []core.Node{
													core.Text{Content: "邮箱登录", Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
												},
											},
											base.Button{
												OnPress: func(core.PressEvent) { a.loginMode.Set(1) },
												StyleFunc: func() core.Style {
													bg := core.RGBA(0x000000, 0)
													if a.loginMode.Get() == 1 {
														bg = aeCreamCard
													}
													return core.Style{FlexGrow: 1, Height: core.Pt(36), Background: bg, CornerRadius: 999, JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter}
												},
												Children: []core.Node{
													core.Text{Content: "通行密钥", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 13, FontWeight: core.FontWeightSemibold}},
												},
											},
										},
									},
									// Cream Pill Email Input with leading User icon
									core.View{
										Style: core.Style{
											Height:       core.Pt(46),
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Background:   aeCreamCard,
											BorderWidth:  1,
											BorderColor:  aeCreamInputBdr,
											CornerRadius: 999,
											Padding:      core.Symmetric(0, 16),
											Gap:          10,
										},
										Children: []core.Node{
											core.Icon{SVG: lucide.User(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: core.RGB(0x9a8a66)}},
											base.Input{
												TestID:      "login-email-input",
												Placeholder: "邮箱账号",
												Value:       func() string { return a.loginAccount.Get() },
												OnChange:    func(v string) { a.loginAccount.Set(v) },
												Style: core.Style{
													FlexGrow:   1,
													Background: core.RGBA(0x000000, 0),
													Color:      core.RGB(0x2a3042),
													FontSize:   13.5,
												},
											},
										},
									},
									// Cream Pill Password Input with leading Lock icon + Forgot Password
									core.Show{
										When: func() bool { return a.loginMode.Get() == 0 },
										Then: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{
													Height:       core.Pt(46),
													Direction:    core.Row,
													AlignItems:   core.AlignCenter,
													Background:   aeCreamCard,
													BorderWidth:  1,
													BorderColor:  aeCreamInputBdr,
													CornerRadius: 999,
													Padding:      core.Symmetric(0, 16),
													Gap:          10,
												},
												Children: []core.Node{
													core.Icon{SVG: lucide.Lock(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: core.RGB(0x9a8a66)}},
													base.Input{
														TestID:      "login-pass-input",
														Placeholder: "密码",
														Masked:      true,
														Value:       func() string { return a.loginPass.Get() },
														OnChange:    func(v string) { a.loginPass.Set(v) },
														Style: core.Style{
															FlexGrow:   1,
															Background: core.RGBA(0x000000, 0),
															Color:      core.RGB(0x2a3042),
															FontSize:   13.5,
														},
													},
													core.Text{Content: "忘记密码", Style: core.Style{Color: core.RGB(0x8a6520), FontSize: 12, FontWeight: core.FontWeightSemibold}},
												},
											}
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
										Children: []core.Node{
											core.View{
												Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), CornerRadius: 3, Background: aeNavy, JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter},
												Children: []core.Node{core.Text{Content: "✓", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold}}},
											},
											core.Text{Content: "我已阅读并同意《服务条款》与《隐私政策》", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5}},
										},
									},
									// Signature .btn-navy with left circular golden dot
									base.Button{
										TestID:  "login-submit-btn",
										OnPress: func(core.PressEvent) { a.entryStage.Set(entryServers) },
										Style: core.Style{
											Height:         core.Pt(50),
											Direction:      core.Row,
											Background:     aeNavy,
											BorderWidth:    1,
											BorderColor:    core.RGBA(0xf2c14e, 0.45),
											CornerRadius:   999,
											AlignItems:     core.AlignCenter,
											JustifyContent: core.JustifyCenter,
											Padding:        core.Symmetric(0, 10),
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{
													Position:       core.Absolute,
													Left:           core.Pt(8),
													Width:          core.Pt(34),
													Height:         core.Pt(34),
													CornerRadius:   17,
													Background:     aeGold,
													JustifyContent: core.JustifyCenter,
													AlignItems:     core.AlignCenter,
												},
												Children: []core.Node{
													core.Text{Content: "→", Style: core.Style{Color: aeGoldBtnText, FontSize: 16, FontWeight: core.FontWeightBold}},
												},
											},
											core.Text{Content: "登  录", Style: core.Style{Color: aeNavyIvory, FontSize: 17, FontWeight: core.FontWeightBold}},
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
										Children: []core.Node{
											core.View{Style: core.Style{FlexGrow: 1, Height: core.Pt(1), Background: core.RGB(0xd8cbb0)}},
											core.Text{Content: "其他登录方式", Style: core.Style{Color: core.RGB(0x7a7f90), FontSize: 11.5}},
											core.View{Style: core.Style{FlexGrow: 1, Height: core.Pt(1), Background: core.RGB(0xd8cbb0)}},
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
										Children: []core.Node{
											oauthBtn("login-steam", "S", "Steam", core.RGB(0x171a21)),
											oauthBtn("login-epic", "E", "Epic Games", core.RGB(0x2a2a2a)),
											oauthBtn("login-google", "G", "Google", core.RGB(0x4285f4)),
											oauthBtn("login-apple", "A", "Apple", core.RGB(0x111111)),
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifyCenter, Gap: 4},
										Children: []core.Node{
											core.Text{Content: "还没有账号？", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12}},
											core.Text{Content: "立即注册", Style: core.Style{Color: core.RGB(0x8a6520), FontSize: 12, FontWeight: core.FontWeightBold}},
										},
									},
								},
							},
						},
					},
					core.Text{Content: "v3.2.0 · 国际服", Style: core.Style{Color: core.RGB(0xdce6f5), FontSize: 11.5}},
				},
			},
		},
	}
}

func (a *clientApp) serverSelectScreen() core.Node {
	regionNodes := make([]core.Node, len(realmRegions))
	for i, r := range realmRegions {
		idx := i
		reg := r
		regionNodes[i] = base.Button{
			TestID: fmt.Sprintf("region-btn-%d", idx),
			OnPress: func(core.PressEvent) {
				a.selectedRegionIdx.Set(idx)
				a.selectedServerIdx.Set(0)
			},
			StyleFunc: func() core.Style {
				active := a.selectedRegionIdx.Get() == idx
				bg := core.RGBA(0x0e152c, 0.72)
				border := core.RGBA(0xffffff, 0.14)
				if active {
					bg = core.RGBA(0xf3d48a, 0.18)
					border = aeGoldText
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 12,
					Padding:      core.Symmetric(11, 14),
					Gap:          2,
				}
			},
			Children: []core.Node{
				core.Text{Content: reg.name, Style: core.Style{Color: aeIvory, FontSize: 14, FontWeight: core.FontWeightBold}},
				core.Text{Content: reg.sub, Style: core.Style{Color: aeMuted, FontSize: 11}},
			},
		}
	}

	legendRow := func(col core.Color, txt string) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: col}},
				core.Text{Content: txt, Style: core.Style{Color: aeSoft, FontSize: 11.5}},
			},
		}
	}

	serverSlot := func(idx int) core.Node {
		return core.Show{
			When: func() bool { return idx < len(a.selectedRegion().servers) },
			Then: func(*core.Scope) core.Node {
				return base.Button{
					TestID: fmt.Sprintf("server-btn-%d", idx),
					OnPress: func(core.PressEvent) {
						a.selectedServerIdx.Set(idx)
					},
					StyleFunc: func() core.Style {
						sel := a.selectedServerIdx.Get() == idx
						bg := core.RGBA(0x0e152c, 0.74)
						border := core.RGBA(0xffffff, 0.14)
						if sel {
							bg = core.RGBA(0xf3d48a, 0.18)
							border = aeGoldText
						}
						return core.Style{
							FlexGrow:       1,
							FlexBasis:      core.Pct(47),
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceBetween,
							AlignItems:     core.AlignCenter,
							Background:     bg,
							BorderWidth:    1,
							BorderColor:    border,
							CornerRadius:   12,
							Padding:        core.Symmetric(14, 16),
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Gap: 4},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												reg := a.selectedRegion()
												if idx >= len(reg.servers) {
													return ""
												}
												return reg.servers[idx].name
											},
											Style: core.Style{Color: aeIvory, FontSize: 15, FontWeight: core.FontWeightBold},
										},
										core.Show{
											When: func() bool {
												reg := a.selectedRegion()
												return idx < len(reg.servers) && reg.servers[idx].tag != ""
											},
											Then: func(*core.Scope) core.Node {
												return core.View{
													Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(1, 8)},
													Children: []core.Node{
														core.Text{
															ContentFunc: func() string {
																reg := a.selectedRegion()
																if idx >= len(reg.servers) {
																	return ""
																}
																return reg.servers[idx].tag
															},
															Style: core.Style{Color: aeGoldBtnText, FontSize: 10.5, FontWeight: core.FontWeightBold},
														},
													},
												}
											},
										},
									},
								},
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.View{
											StyleFunc: func() core.Style {
												reg := a.selectedRegion()
												col := core.RGB(0x8a93a8)
												if idx < len(reg.servers) {
													col = serverStatusColor(reg.servers[idx].status)
												}
												return core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: col}
											},
										},
										core.Text{
											ContentFunc: func() string {
												reg := a.selectedRegion()
												if idx >= len(reg.servers) {
													return ""
												}
												return reg.servers[idx].status
											},
											Style: core.Style{Color: core.RGB(0xc9d2e6), FontSize: 11.5},
										},
									},
								},
							},
						},
						core.Show{
							When: func() bool { return idx == 0 && len(a.savedChars.Get().items) > 0 },
							Then: func(*core.Scope) core.Node {
								return core.View{
									Style: core.Style{
										Background:   core.RGBA(0xf3d48a, 0.20),
										BorderWidth:  1,
										BorderColor:  aeGoldBorder,
										CornerRadius: 999,
										Padding:      core.Symmetric(3, 10),
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												return fmt.Sprintf("%d 个角色", len(a.savedChars.Get().items))
											},
											Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold},
										},
									},
								}
							},
						},
					},
				}
			},
		}
	}

	serverSlots := make([]core.Node, 8)
	for i := range 8 {
		serverSlots[i] = serverSlot(i)
	}

	return core.View{
		TestID: "screen-servers",
		Style: core.Style{
			Position:   core.Absolute,
			Top:        core.Pt(0),
			Right:      core.Pt(0),
			Bottom:     core.Pt(0),
			Left:       core.Pt(0),
			Background: core.RGBA(0x0b1230, 0.34),
			Padding:    core.Edges{Top: 42, Left: 44, Right: 44, Bottom: 36},
			Gap:        18,
		},
		Children: []core.Node{
			// Header
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 16},
						Children: []core.Node{
							base.Button{
								TestID:  "servers-back-login",
								OnPress: func(core.PressEvent) { a.entryStage.Set(entryLogin) },
								Style: core.Style{
									Width:          core.Pt(44),
									Height:         core.Pt(44),
									CornerRadius:   22,
									Background:     core.RGBA(0x0e152c, 0.58),
									BorderWidth:    1,
									BorderColor:    core.RGBA(0xf3d48a, 0.60),
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{core.Text{Content: "←", Style: core.Style{Color: aeGoldText, FontSize: 18, FontWeight: core.FontWeightBold}}},
							},
							core.View{
								Style: core.Style{Gap: 2},
								Children: []core.Node{
									core.Text{Content: "选择服务器", Style: core.Style{Color: aeIvory, FontSize: 28, FontWeight: core.FontWeightBold}},
									core.Text{Content: "每个服务器的角色与进度相互独立", Style: core.Style{Color: core.RGB(0xc3cce2), FontSize: 12.5}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string { return "账号 " + a.loginAccount.Get() },
								Style:       core.Style{Color: aeSoft, FontSize: 13},
							},
							base.Button{
								TestID:  "servers-switch-account",
								OnPress: func(core.PressEvent) { a.entryStage.Set(entryLogin) },
								Style: core.Style{
									Background:   aeHudDarkLite,
									BorderWidth:  1,
									BorderColor:  aeHudGoldBorder,
									CornerRadius: 999,
									Padding:      core.Symmetric(5, 13),
								},
								Children: []core.Node{
									core.Text{Content: "切换账号", Style: core.Style{Color: aeGoldText, FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
				},
			},
			// 3-Column Body
			core.View{
				Style: core.Style{Direction: core.Row, FlexGrow: 1, Gap: 20, AlignItems: core.AlignStretch},
				Children: []core.Node{
					core.View{
						Style: core.Style{Width: core.Pt(190), JustifyContent: core.JustifySpaceBetween},
						Children: []core.Node{
							core.View{Style: core.Style{Gap: 8}, Children: regionNodes},
							core.View{
								Style: core.Style{Background: aeHudDarkLite, CornerRadius: 14, Padding: core.All(13), Gap: 6},
								Children: []core.Node{
									legendRow(aeGreen, "流畅"),
									legendRow(aeGold, "繁忙"),
									legendRow(core.RGB(0xff7a6b), "爆满（需排队）"),
									legendRow(core.RGB(0x8a93a8), "维护中"),
								},
							},
						},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 10},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											r := a.selectedRegion()
											return fmt.Sprintf("%s · %d 个服务器", r.name, len(r.servers))
										},
										Style: core.Style{Color: aeMuted, FontSize: 12},
									},
									core.Text{Content: "上次登录：晨星", Style: core.Style{Color: aeMuted, FontSize: 12}},
								},
							},
							core.View{
								Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 10, AlignContent: core.AlignStart},
								Children: serverSlots,
							},
						},
					},
					core.View{
						Style: core.Style{
							Width:          core.Pt(330),
							Background:     aeHudDark,
							BorderWidth:    1,
							BorderColor:    aeHudGoldBorder,
							CornerRadius:   16,
							Padding:        core.All(22),
							JustifyContent: core.JustifySpaceBetween,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Gap: 12},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string { return a.selectedRegion().name },
										Style:       core.Style{Color: aeMuted, FontSize: 12.5},
									},
									core.Text{
										TestID:      "server-detail-name",
										ContentFunc: func() string { return a.selectedServer().name },
										Style:       core.Style{Color: aeIvory, FontSize: 30, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											s := a.selectedServer()
											if s.status == "维护" {
												return "维护中 · 预计 16:00 开放"
											}
											return fmt.Sprintf("%s  ·  延迟 %d ms  ·  开服 %s", s.status, s.pingMS, s.opened)
										},
										Style: core.Style{Color: aeSoft, FontSize: 12.5},
									},
									core.View{
										Style: core.Style{Gap: 5},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return fmt.Sprintf("在线人数  %d%%", a.selectedServer().loadPct) },
												Style:       core.Style{Color: aeMuted, FontSize: 11.5},
											},
											core.View{
												Style: core.Style{Height: core.Pt(6), Background: core.RGBA(0xffffff, 0.14), CornerRadius: 4, Overflow: core.Hidden},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															s := a.selectedServer()
															return core.Style{Width: core.Pct(float32(s.loadPct)), Height: core.Pt(6), Background: serverStatusColor(s.status)}
														},
													},
												},
											},
										},
									},
									core.View{Style: core.Style{Height: core.Pt(1), Background: core.RGBA(0xf3d48a, 0.25)}},
									core.Text{
										ContentFunc: func() string {
											return fmt.Sprintf("我的角色：%d 个", len(a.savedChars.Get().items))
										},
										Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold},
									},
								},
							},
							base.Button{
								TestID: "server-enter-btn",
								OnPress: func(core.PressEvent) {
									if a.selectedServer().status == "维护" {
										return
									}
									a.lobbyRoom.Set(a.selectedServer().name)
									a.entryStage.Set(entryChars)
								},
								StyleFunc: func() core.Style {
									bg := aeGold
									if a.selectedServer().status == "维护" {
										bg = core.RGBA(0xf2c14e, 0.35)
									}
									return core.Style{Height: core.Pt(50), Background: bg, CornerRadius: 999, JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if a.selectedServer().status == "维护" {
												return "服务器维护中"
											}
											return "进入服务器"
										},
										Style: core.Style{Color: aeGoldBtnText, FontSize: 16, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (a *clientApp) loadingScreen() core.Node {
	return core.View{
		TestID: "screen-loading",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x0a1230, 0.24),
			JustifyContent: core.JustifySpaceBetween,
			Padding:        core.Edges{Top: 72, Left: 84, Right: 84, Bottom: 54},
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Gap: 8, MaxWidth: core.Pt(480)},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string { return "风 鸣 群 岛  ·  " + a.selectedServer().name },
						Style:       core.Style{Color: aeNavyIvory, FontSize: 13.5, FontWeight: core.FontWeightSemibold},
					},
					core.Text{
						ContentFunc: func() string {
							if a.loadingToHub {
								return "晨 曦 港"
							}
							return "潮 汐 神 殿"
						},
						Style: core.Style{Color: core.RGB(0xffffff), FontSize: 52, FontWeight: core.FontWeightBold},
					},
					core.Text{
						Content: "七座浮岛之中最先迎来日出的港湾。远航的飞空艇在此停泊，灯塔守望着通往沉没神殿的海路。",
						Style:   core.Style{Color: aeIvory, FontSize: 14.5},
					},
				},
			},
			core.View{
				Style: core.Style{Gap: 14},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 24},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, FlexGrow: 1},
								Children: []core.Node{
									core.View{
										Style: core.Style{Background: aeGold, CornerRadius: 6, Padding: core.Symmetric(3, 10)},
										Children: []core.Node{
											core.Text{Content: "小贴士", Style: core.Style{Color: aeGoldBtnText, FontSize: 12, FontWeight: core.FontWeightBold}},
										},
									},
									core.Text{
										Content: "滑翔时按住 Shift 可以加速俯冲，但会持续消耗体力。体力耗尽前记得找一块浮岩落脚。",
										Style:   core.Style{Color: aeIvory, FontSize: 14},
									},
								},
							},
							base.Button{
								TestID:  "loading-enter-now",
								OnPress: func(core.PressEvent) { a.finishWorldLoading() },
								Style:   core.Style{Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{Content: "点击进入  →", Style: core.Style{Color: aeGoldText, FontSize: 15, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							core.View{
								Style: core.Style{FlexGrow: 1, Height: core.Pt(6), Background: core.RGBA(0xffffff, 0.18), CornerRadius: 4, Overflow: core.Hidden},
								Children: []core.Node{
									core.View{
										StyleFunc: func() core.Style {
											return core.Style{Width: core.Pct(float32(a.loadingProgress.Get())), Height: core.Pt(6), Background: aeGold}
										},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									p := a.loadingProgress.Get()
									stage := "载入地形"
									if p >= 75 {
										stage = "准备就绪"
									} else if p >= 50 {
										stage = "同步任务"
									} else if p >= 30 {
										stage = "载入角色"
									}
									return fmt.Sprintf("%s %d%%", stage, p)
								},
								Style: core.Style{Width: core.Pt(110), Color: aeNavyIvory, FontSize: 13, FontWeight: core.FontWeightSemibold},
							},
						},
					},
				},
			},
		},
	}
}
