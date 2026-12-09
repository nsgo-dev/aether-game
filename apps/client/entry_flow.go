package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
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
		return core.RGB(0x5bd18b)
	case "繁忙":
		return core.RGB(0xf2c14e)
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
			Background:     core.RGBA(0x090b18, 0.56),
			JustifyContent: core.JustifySpaceBetween,
			Padding:        core.Edges{Top: 44, Left: 56, Right: 56, Bottom: 36},
		},
		Children: []core.Node{
			// Hero Title
			core.View{
				Style: core.Style{Gap: 6},
				Children: []core.Node{
					core.Text{Content: "AELORIA · 以太之境", Style: core.Style{Color: core.RGB(0xf2c14e), FontSize: 13, FontWeight: core.FontWeightBold}},
					core.Text{Content: "艾洛利亚：浮空纪元", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 40, FontWeight: core.FontWeightBold}},
					core.Text{Content: "乘风而起，于七座浮空岛与以太尖塔之间书写你的誓约", Style: core.Style{Color: core.RGB(0xdce6f5), FontSize: 14}},
				},
			},
			// News & Announcement Card
			core.View{
				Style: core.Style{Width: core.Pt(500), Gap: 10},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Background:   core.RGBA(0x142e57, 0.90),
							BorderWidth:  1.2,
							BorderColor:  core.RGB(0xd9a74a),
							CornerRadius: 8,
							Padding:      core.All(16),
							Gap:          6,
						},
						Children: []core.Node{
							core.Text{Content: "新版本 · 3.2「潮汐回响」", Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 18, FontWeight: core.FontWeightBold}},
							core.Text{Content: "开放圣殿主城、以太尖塔 / 寒霜圣殿 / 苍穹圣殿三翼团本、星辉祈愿与拍卖行", Style: core.Style{Color: core.RGB(0xe0f2fe), FontSize: 12}},
						},
					},
					core.View{
						Style: core.Style{
							Background:   core.RGBA(0x0b0a14, 0.88),
							BorderWidth:  1,
							BorderColor:  core.RGB(0x3a3054),
							CornerRadius: 6,
							Padding:      core.Symmetric(11, 14),
							Gap:          6,
						},
						Children: []core.Node{
							core.Text{Content: "版本公告 · 国际服 简体中文", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightBold}},
							core.Text{Content: "· 3.2「潮汐回响」更新说明与维护补偿（邮箱可领星辉结晶 ×300）", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11.5}},
							core.Text{Content: "· 限时祈愿「潮汐之歌」开启：5★ 艾瑟琳概率提升", Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11.5}},
							core.Text{Content: "· 组队查找器上线：支持坦克/治疗/输出跨翼匹配与就绪确认", Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11.5}},
						},
					},
				},
			},
			// Bottom Launch Strip
			core.View{
				Style: core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     core.RGBA(0x0a0814, 0.90),
					BorderWidth:    1,
					BorderColor:    core.RGB(0x4a3975),
					CornerRadius:   6,
					Padding:        core.Symmetric(14, 20),
					Gap:            24,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 6},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
								Children: []core.Node{
									core.Text{Content: "客户端已是最新版本 v3.2.0 · 3D 资产与配置校验完成", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12}},
									core.Text{Content: "100% 就绪", Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 12, FontWeight: core.FontWeightBold}},
								},
							},
							core.View{
								Style: core.Style{Height: core.Pt(6), Background: core.RGB(0x1e293b), CornerRadius: 3, Overflow: core.Hidden},
								Children: []core.Node{
									core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pt(6), Background: core.RGB(0xf2c14e)}},
								},
							},
						},
					},
					base.Button{
						TestID:  "launcher-start-btn",
						OnPress: func(core.PressEvent) { a.entryStage.Set(entryLogin) },
						Style:   core.Style{Background: core.RGB(0xd97706), BorderWidth: 1.5, BorderColor: core.RGB(0xfde047), CornerRadius: 6, Padding: core.Symmetric(12, 34)},
						Children: []core.Node{
							core.Text{Content: "开始游戏", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 16, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}
}

func (a *clientApp) loginScreen() core.Node {
	oauthBtn := func(testID, label string) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				a.loginAccount.Set(label + " 玩家")
				a.entryStage.Set(entryServers)
			},
			Style: core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pct(46),
				Background:   core.RGB(0x141124),
				BorderWidth:  1,
				BorderColor:  core.RGB(0x4a3975),
				CornerRadius: 5,
				Padding:      core.Symmetric(8, 12),
				AlignItems:   core.AlignCenter,
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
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
			Background:     core.RGBA(0x080a16, 0.52),
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Padding:        core.Symmetric(40, 68),
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Gap: 8},
				Children: []core.Node{
					core.Text{Content: "艾洛利亚 · AELORIA", Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 34, FontWeight: core.FontWeightBold}},
					core.Text{Content: "浮空纪元 v3.2.0 · 国际服", Style: core.Style{Color: core.RGB(0xdce6f5), FontSize: 14}},
					base.Button{
						TestID:  "login-back-launcher",
						OnPress: func(core.PressEvent) { a.entryStage.Set(entryLauncher) },
						Style:   core.Style{Margin: core.Edges{Top: 12}, AlignSelf: core.AlignStart, Background: core.RGBA(0x131022, 0.85), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(6, 14)},
						Children: []core.Node{
							core.Text{Content: "← 返回启动器", Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 12}},
						},
					},
				},
			},
			core.View{
				Style: core.Style{
					Width:        core.Pt(400),
					Background:   core.RGBA(0x0b0a14, 0.94),
					BorderWidth:  1.4,
					BorderColor:  core.RGB(0xd9a74a),
					CornerRadius: 8,
					Padding:      core.All(24),
					Gap:          12,
				},
				Children: []core.Node{
					core.Text{Content: "欢迎回来，旅者", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 22, FontWeight: core.FontWeightBold}},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							base.Button{
								OnPress: func(core.PressEvent) { a.loginMode.Set(0) },
								StyleFunc: func() core.Style {
									bg := core.RGB(0x131022)
									if a.loginMode.Get() == 0 {
										bg = core.RGB(0x2e2152)
									}
									return core.Style{FlexGrow: 1, Background: bg, BorderWidth: 1, BorderColor: core.RGB(0x52427a), CornerRadius: 4, Padding: core.Symmetric(7, 10), AlignItems: core.AlignCenter}
								},
								Children: []core.Node{core.Text{Content: "邮箱登录", Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold}}},
							},
							base.Button{
								OnPress: func(core.PressEvent) { a.loginMode.Set(1) },
								StyleFunc: func() core.Style {
									bg := core.RGB(0x131022)
									if a.loginMode.Get() == 1 {
										bg = core.RGB(0x2e2152)
									}
									return core.Style{FlexGrow: 1, Background: bg, BorderWidth: 1, BorderColor: core.RGB(0x52427a), CornerRadius: 4, Padding: core.Symmetric(7, 10), AlignItems: core.AlignCenter}
								},
								Children: []core.Node{core.Text{Content: "通行密钥", Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold}}},
							},
						},
					},
					base.Input{
						TestID:      "login-email-input",
						Placeholder: "输入邮箱账号",
						Value:       func() string { return a.loginAccount.Get() },
						OnChange:    func(v string) { a.loginAccount.Set(v) },
						Style: core.Style{
							Background:   core.RGB(0x141124),
							BorderWidth:  1,
							BorderColor:  core.RGB(0x4a3975),
							CornerRadius: 4,
							Color:        core.RGB(0xf8fafc),
							FontSize:     12.5,
							Padding:      core.Symmetric(8, 12),
						},
					},
					core.Show{
						When: func() bool { return a.loginMode.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return base.Input{
								TestID:      "login-pass-input",
								Placeholder: "输入密码",
								Value:       func() string { return a.loginPass.Get() },
								OnChange:    func(v string) { a.loginPass.Set(v) },
								Style: core.Style{
									Background:   core.RGB(0x141124),
									BorderWidth:  1,
									BorderColor:  core.RGB(0x4a3975),
									CornerRadius: 4,
									Color:        core.RGB(0xf8fafc),
									FontSize:     12.5,
									Padding:      core.Symmetric(8, 12),
								},
							}
						},
					},
					base.Button{
						TestID:  "login-submit-btn",
						OnPress: func(core.PressEvent) { a.entryStage.Set(entryServers) },
						Style:   core.Style{Background: core.RGB(0xd97706), BorderWidth: 1.2, BorderColor: core.RGB(0xfde047), CornerRadius: 5, Padding: core.Symmetric(10, 16), AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{Content: "登  录", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 14, FontWeight: core.FontWeightBold}},
						},
					},
					core.Text{Content: "其他登录方式", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11, AlignSelf: core.AlignCenter}},
					core.View{
						Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
						Children: []core.Node{
							oauthBtn("login-steam", "Steam"),
							oauthBtn("login-epic", "Epic Games"),
							oauthBtn("login-google", "Google"),
							oauthBtn("login-apple", "Apple"),
						},
					},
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
				bg := core.RGB(0x120f20)
				border := core.RGB(0x3a3054)
				if active {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1.2,
					BorderColor:  border,
					CornerRadius: 5,
					Padding:      core.Symmetric(10, 12),
					Gap:          2,
				}
			},
			Children: []core.Node{
				core.Text{Content: reg.name, Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 13, FontWeight: core.FontWeightBold}},
				core.Text{Content: reg.sub, Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10.5}},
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
						bg := core.RGB(0x120f20)
						border := core.RGB(0x3a3054)
						if sel {
							bg = core.RGB(0x2e2152)
							border = core.RGB(0xfacc15)
						}
						return core.Style{
							FlexGrow:       1,
							FlexBasis:      core.Pct(47),
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceBetween,
							AlignItems:     core.AlignCenter,
							Background:     bg,
							BorderWidth:    1.2,
							BorderColor:    border,
							CornerRadius:   5,
							Padding:        core.Symmetric(11, 14),
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Gap: 3},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										reg := a.selectedRegion()
										if idx >= len(reg.servers) {
											return ""
										}
										s := reg.servers[idx]
										if s.tag != "" {
											return fmt.Sprintf("%s  [%s]", s.name, s.tag)
										}
										return s.name
									},
									Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 13.5, FontWeight: core.FontWeightBold},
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
												s := reg.servers[idx]
												if s.pingMS > 0 {
													return fmt.Sprintf("%s · %d ms", s.status, s.pingMS)
												}
												return s.status
											},
											Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11},
										},
									},
								},
							},
						},
					},
				}
			},
		}
	}

	serverSlots := make([]core.Node, 6)
	for i := range 6 {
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
			Background: core.RGBA(0x080a16, 0.72),
			Padding:    core.Edges{Top: 42, Left: 44, Right: 44, Bottom: 36},
			Gap:        16,
		},
		Children: []core.Node{
			// Header
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							base.Button{
								TestID:  "servers-back-login",
								OnPress: func(core.PressEvent) { a.entryStage.Set(entryLogin) },
								Style:   core.Style{Background: core.RGB(0x141124), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{core.Text{Content: "← 返回登录", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12}}},
							},
							core.View{
								Style: core.Style{Gap: 2},
								Children: []core.Node{
									core.Text{Content: "选择服务器", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 22, FontWeight: core.FontWeightBold}},
									core.Text{Content: "不同服务器角色与进度独立，推荐选择延迟最低的流畅大区", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11.5}},
								},
							},
						},
					},
					core.Text{
						ContentFunc: func() string { return "账号：" + a.loginAccount.Get() },
						Style:       core.Style{Color: core.RGB(0xcbd5e1), FontSize: 12},
					},
				},
			},
			// 3-Column Body
			core.View{
				Style: core.Style{Direction: core.Row, FlexGrow: 1, Gap: 18, AlignItems: core.AlignStretch},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Width: core.Pt(190), Gap: 8},
						Children: regionNodes,
					},
					core.View{
						Style:    core.Style{FlexGrow: 1, Direction: core.Row, Wrap: core.Wrap, Gap: 10, AlignContent: core.AlignStart},
						Children: serverSlots,
					},
					core.View{
						Style: core.Style{
							Width:          core.Pt(310),
							Background:     core.RGBA(0x0b0a14, 0.94),
							BorderWidth:    1.2,
							BorderColor:    core.RGB(0x6e54b5),
							CornerRadius:   6,
							Padding:        core.All(18),
							JustifyContent: core.JustifySpaceBetween,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Gap: 10},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string { return a.selectedRegion().name },
										Style:       core.Style{Color: core.RGB(0x94a3b8), FontSize: 11.5},
									},
									core.Text{
										TestID:      "server-detail-name",
										ContentFunc: func() string { return a.selectedServer().name },
										Style:       core.Style{Color: core.RGB(0xfef08a), FontSize: 26, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											s := a.selectedServer()
											if s.status == "维护" {
												return "维护中 · 预计 16:00 开放"
											}
											return fmt.Sprintf("状态：%s · 延迟 %d ms · 开服 %s", s.status, s.pingMS, s.opened)
										},
										Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12},
									},
									core.View{
										Style: core.Style{Gap: 4},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return fmt.Sprintf("在线负载 %d%%", a.selectedServer().loadPct) },
												Style:       core.Style{Color: core.RGB(0x94a3b8), FontSize: 11},
											},
											core.View{
												Style: core.Style{Height: core.Pt(7), Background: core.RGB(0x1e293b), CornerRadius: 3, Overflow: core.Hidden},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															s := a.selectedServer()
															return core.Style{Width: core.Pct(float32(s.loadPct)), Height: core.Pt(7), Background: serverStatusColor(s.status)}
														},
													},
												},
											},
										},
									},
									core.Text{
										ContentFunc: func() string {
											n := len(a.savedChars.Get().items)
											return fmt.Sprintf("本地已保存角色：%d 个", n)
										},
										Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 12, FontWeight: core.FontWeightSemibold},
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
									bg := core.RGB(0xd97706)
									if a.selectedServer().status == "维护" {
										bg = core.RGB(0x334155)
									}
									return core.Style{Background: bg, BorderWidth: 1.2, BorderColor: core.RGB(0xfde047), CornerRadius: 5, Padding: core.Symmetric(11, 18), AlignItems: core.AlignCenter}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if a.selectedServer().status == "维护" {
												return "服务器维护中"
											}
											return "进入服务器"
										},
										Style: core.Style{Color: core.RGB(0xffffff), FontSize: 14, FontWeight: core.FontWeightBold},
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
			Background:     core.RGBA(0x070914, 0.78),
			JustifyContent: core.JustifySpaceBetween,
			Padding:        core.Edges{Top: 64, Left: 72, Right: 72, Bottom: 52},
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Gap: 8, MaxWidth: core.Pt(520)},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string { return "服务器 · " + a.selectedServer().name },
						Style:       core.Style{Color: core.RGB(0xfacc15), FontSize: 13, FontWeight: core.FontWeightBold},
					},
					core.Text{
						ContentFunc: func() string {
							if a.loadingToHub {
								return "风鸣群岛 · 圣殿主城"
							}
							return "以太尖塔 · 副本入口"
						},
						Style: core.Style{Color: core.RGB(0xffffff), FontSize: 38, FontWeight: core.FontWeightBold},
					},
					core.Text{
						Content: "七座浮岛之中最先迎来日出的圣殿港湾。远航的飞空艇与三座副本传送门皆矗立于此，风之翼在广场高处随时可展开滑翔。",
						Style:   core.Style{Color: core.RGB(0xdce6f5), FontSize: 13.5},
					},
				},
			},
			core.View{
				Style: core.Style{Gap: 12},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								Content: "小贴士：空中按住 Space 展开风之翼滑翔；按 I 打开组队查找器可快速匹配副本队伍。",
								Style:   core.Style{Color: core.RGB(0xfef08a), FontSize: 13},
							},
							base.Button{
								TestID:  "loading-enter-now",
								OnPress: func(core.PressEvent) { a.finishWorldLoading() },
								Style:   core.Style{Background: core.RGB(0x2e2152), BorderWidth: 1, BorderColor: core.RGB(0xfacc15), CornerRadius: 4, Padding: core.Symmetric(6, 16)},
								Children: []core.Node{
									core.Text{Content: "立即进入 →", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12.5, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
						Children: []core.Node{
							core.View{
								Style: core.Style{FlexGrow: 1, Height: core.Pt(7), Background: core.RGB(0x1e293b), CornerRadius: 4, Overflow: core.Hidden},
								Children: []core.Node{
									core.View{
										StyleFunc: func() core.Style {
											return core.Style{Width: core.Pct(float32(a.loadingProgress.Get())), Height: core.Pt(7), Background: core.RGB(0xf2c14e)}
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
								Style: core.Style{Width: core.Pt(110), Color: core.RGB(0xfef08a), FontSize: 12.5, FontWeight: core.FontWeightBold},
							},
						},
					},
				},
			},
		},
	}
}
