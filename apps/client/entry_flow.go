package main

import (
	"fmt"
	"strings"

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

// clientBuildVersion is the one client version shown on the launcher, login, and settings screens. It must match `version` in apps/client/nsgo.yaml (TestClientBuildVersionMatchesNsgoYAML).
const clientBuildVersion = "0.2.0"

func clientVersionLabel() string { return "v" + clientBuildVersion }

// realmOccupancyColor colors a room by real occupancy: green with space, gold when nearly full, coral when full, grey when unknown.
func realmOccupancyColor(e realmEntry) core.Color {
	switch {
	case e.capacity == 0:
		return aeMuted
	case e.full():
		return aeCoral
	case e.members*5 >= e.capacity*4:
		return aeGold
	default:
		return aeGreen
	}
}

func (a *clientApp) beginWorldLoading(startInHub bool) {
	a.loadingToHub = startInHub
	a.entryStage.Set(entryLoading)
	zoneLoader.request(zoneHero)
	zoneLoader.request(zoneLandscape)
	zoneLoader.request(zoneWorld)
}

// Enter on the first update after every entry zone is ready, including cached and fallback assets.
func (a *clientApp) finishWorldLoading() {
	if a.entryStage.Get() != entryLoading || !worldZoneReadyToEnter() {
		return
	}
	a.entryStage.Set(entryChars)
	a.connect(a.loadingToHub)
}

func (a *clientApp) entryFlowOverlay() core.Node {
	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position: core.Absolute,
			Top:      core.Pt(0),
			Right:    core.Pt(0),
			Bottom:   core.Pt(0),
			Left:     core.Pt(0),
		},
		Children: []core.Node{a.entryStageScreens(), a.zoneDownloadBanner(), a.crashNoticeBanner(), a.saveWarningBanner()},
	}
}

func (a *clientApp) entryStageScreens() core.Node {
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
						Then: func(cx *core.Scope) core.Node {
							// Every visit to the login screen, and every language switch while it is open, reloads the server's message of the day.
							cx.Effect(func() {
								_ = a.locale.Get()
								cx.Untrack(a.refreshLoginNews)
							})
							return a.loginScreen()
						},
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

func (a *clientApp) loginNewsCard() core.Node {
	lines := func() (string, string) {
		_ = a.locale.Get()
		return loginNewsLines(a.acct.news.Get())
	}
	return core.Show{
		When: func() bool {
			text, _ := lines()
			return text != ""
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID: "login-news",
				Style: core.Style{

					Background:   aeWhite.Faded(.06),
					BorderWidth:  1,
					BorderColor:  aeWhite.Faded(.18),
					CornerRadius: 6,
					Padding:      core.Symmetric(12, 16),
					Gap:          6,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Icon{SVG: lucide.Megaphone(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: aeGoldText}},
							core.Text{ContentFunc: func() string { return a.tr("login.news.title") }, Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold}},
						},
					},
					core.Text{
						TestID:      "login-news-text",
						ContentFunc: func() string { text, _ := lines(); return text },
						Style:       core.Style{Color: aeIvory, FontSize: 12.5},
					},
					core.Show{
						When: func() bool { _, notes := lines(); return notes != "" },
						Then: func(*core.Scope) core.Node {
							return core.Text{
								TestID:      "login-news-notes",
								ContentFunc: func() string { _, notes := lines(); return notes },
								Style:       core.Style{Color: aeSoft, FontSize: 11.5},
							}
						},
					},
				},
			}
		},
	}
}

func dawnScreen(id string, content core.Node) core.Node {
	frame := aeFill()
	frame.Background = aeDeepSea
	frame.Overflow = core.Hidden
	art := aeFill()
	art.Width, art.Height = core.Pct(100), core.Pct(100)
	return core.View{TestID: id, Style: frame, Children: []core.Node{
		core.Image{Source: artImageSource("dawn.jpg"), Style: art, ResizeMode: core.Cover},
		core.Dynamic(func(cx *core.Scope) core.Node {
			if cx.Env().Window().Width < 690 {
				return aeShade(90, aeInk.Faded(.78), aeInk.Faded(.44), aeInk.Faded(.15))
			}
			return aeShade(90, aeInk.Faded(.82), aeInk.Faded(.57), aeInk.Faded(.09), 0, 0)
		}),
		aeShade(0, aeInk.Faded(.66), 0, 0, 0),
		content,
	}}
}

func (a *clientApp) startFromTitle() {
	if strings.TrimSpace(a.lobbyWS.Get()) != "" {
		a.entryStage.Set(entryLogin)
		return
	}
	// The local realm has no credentials or server choice. Use the usual roster refresh and skip the two redundant confirmations.
	a.submitLogin(false)
	if a.entryStage.Get() == entryServers {
		a.lobbyRoom.Set(a.selectedRealm().tag)
		a.entryStage.Set(entryChars)
	}
}

func (a *clientApp) launcherScreen() core.Node {
	local := strings.TrimSpace(a.lobbyWS.Get()) == ""
	begin := aeAction("launcher-start-btn", func() string {
		if local {
			return "本地冒险"
		}
		return "开始游戏"
	}, lucide.ArrowRight(), a.startFromTitle)
	begin.AutoFocus = true
	return dawnScreen("screen-launcher", core.Func(func(cx *core.Scope) core.Node {
		small := core.NewSignal(cx, false)
		body := aeFill()
		body.PaddingEnv = core.EnvAll(core.EnvSafeArea)
		body.JustifyContent = core.JustifyCenter
		body.Padding = core.Symmetric(0, 26)
		body.Padding.Left = 9
		body.PaddingPercent = core.SideLeft
		return core.View{Style: body, OnLayout: func(b core.Bounds) { small.Set(b.Size.Width < 690 || b.Size.Height < 480) }, Children: []core.Node{
			core.Dynamic(func(*core.Scope) core.Node {
				size, gap := core.Points(76), core.Points(38)
				if small.Get() {
					size, gap = 46, 18
				}
				return core.View{Style: core.Style{Gap: gap, AlignItems: core.AlignStart}, Children: []core.Node{
					core.View{Style: core.Style{Gap: 9}, Children: []core.Node{
						core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12}, Children: []core.Node{
							aeGlyph(lucide.Orbit(), 23, aeBrass), aeKicker("A E T H E R"),
							core.View{Style: core.Style{Width: core.Pt(64), Height: core.Pt(1), Background: aeBrass.Faded(.74)}},
						}},
						aeDisplay("以太之境", size),
						core.Text{Content: "浮  空  纪  元", Style: core.Style{Color: aePaper, FontSize: 17, LetterSpacing: 5, FontFamily: aeDisplayFace}},
					}},
					core.View{Style: core.Style{Width: core.Pt(244), MaxWidth: core.Pct(100), Gap: 6}, Children: []core.Node{
						begin,
						core.Show{When: func() bool { return local }, Then: func(*core.Scope) core.Node {
							return aeTextButton("launcher-connect-btn", "连接服务器", lucide.Globe(), func() { a.entryStage.Set(entryLogin) })
						}},
					}},
				}}
			}),
			core.View{Style: core.Style{Position: core.Absolute, Left: core.Pct(9), Bottom: core.Pct(5), Direction: core.Row, Gap: 10, AlignItems: core.AlignCenter}, Children: []core.Node{
				core.Text{TestID: "launcher-version", Content: clientVersionLabel(), Style: core.Style{Color: aeSoft, FontSize: 12, LetterSpacing: 1}},
			}},
		}}
	}))
}

// Keep the painted horizon visible beside the form on desktop. A narrow or
// short viewport scrolls the entire form, including actions and server notices.
func entryColumn(id string, back base.Button, aside core.Node, content ...core.Node) core.Node {
	s := aeFill()
	s.MaxWidth = core.Pt(486)
	s.JustifyContent = core.JustifyCenter
	s.PaddingEnv = core.EnvAll(core.EnvSafeArea)
	s.Background = aeInk.Faded(.89)
	s.Padding = core.Symmetric(20, 26)
	header := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 10}, Children: []core.Node{back, aside}}
	return dawnScreen(id, core.View{Style: s, Children: []core.Node{
		header,
		core.View{Style: core.Style{FlexGrow: 1}},
		core.Scroll{Style: core.Style{FlexShrink: core.Shrink(1)}, Children: []core.Node{
			core.View{Style: core.Style{Padding: core.Symmetric(22, 10), Gap: 16}, Children: content},
		}},
		core.View{Style: core.Style{FlexGrow: 1}},
	}})
}

func entryField(id, label, hint string, value *core.Signal[string], masked bool) core.Node {
	return core.View{Style: core.Style{Gap: 7}, Children: []core.Node{
		core.Text{Content: label, Style: core.Style{Color: aeSoft, FontSize: 13, FontWeight: core.FontWeightSemibold}},
		base.Input{TestID: id, Value: value.Get, OnChange: value.Set, Masked: masked, Placeholder: hint,
			Style: core.Style{Height: core.Pt(46), CornerRadius: 5, Background: aePaper, Color: aeDeepSea, FontSize: 15, Padding: core.Symmetric(0, 14), BorderWidth: 2, BorderColor: aePaper, Focus: &core.Style{BorderColor: aeTeal500}}},
	}}
}

func (a *clientApp) loginScreen() core.Node {
	login := aeAction("login-submit-btn", func() string {
		if a.acct.busy.Get() {
			return "正在连接…"
		}
		if a.lobbyWS.Get() == "" {
			return "本地游玩"
		}
		return "登录"
	}, lucide.ArrowRight(), func() { a.submitLogin(false) })
	login.Disabled = a.acct.busy.Get
	signup := aeTextButton("login-register-btn", "注册账号", lucide.CircleUser(), func() { a.submitLogin(true) })
	signup.Disabled = a.acct.busy.Get
	return entryColumn("screen-login", aeTextButton("login-back-launcher", "返回", lucide.ArrowLeft(), func() { a.entryStage.Set(entryLauncher) }),
		core.Text{TestID: "login-version", Content: clientVersionLabel(), Style: core.Style{Color: aeSoft, FontSize: 12}},
		aeKicker("AETHER"), aeDisplay("连接世界", 35),
		entryField("login-server-input", "服务器地址", "留空使用本地存档", a.lobbyWS, false),
		core.Show{When: func() bool { return strings.TrimSpace(a.lobbyWS.Get()) != "" }, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Gap: 10}, Children: []core.Node{
				entryField("login-email-input", "账号", "输入账号名称", a.loginAccount, false),
				a.loginFieldHint("login-account-hint", func() string { msg, _ := loginFieldErrors(a.loginAccount.Get(), "", false); return msg }),
				entryField("login-pass-input", "密码", "输入密码", a.loginPass, true),
				a.loginFieldHint("login-pass-hint", func() string { _, msg := loginFieldErrors("", a.loginPass.Get(), false); return msg }),
			}}
		}, Else: func(*core.Scope) core.Node {
			return core.Text{Content: "无需账号。若要和朋友联机，请填写服务器地址。", Style: core.Style{FontSize: 14, Color: aeSoft}}
		}},
		core.Show{When: func() bool { return a.acct.loginError.Get() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{TestID: "login-error", ContentFunc: a.acct.loginError.Get, Style: core.Style{Color: aeCoral, FontSize: 14}}
		}},
		login,
		core.Show{When: a.remoteMode, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween}, Children: []core.Node{
				signup, aeTextButton("login-notice-btn", "刷新公告", lucide.RefreshCw(), a.refreshLoginNews),
			}}
		}}, a.loginNewsCard())
}

func (a *clientApp) serverSelectScreen() core.Node {
	enter := aeAction("server-enter-btn", func() string {
		if blocked, why := a.realmEnterBlocked(); blocked {
			return why
		}
		if len(a.savedChars.Get().items) == 0 {
			return "创建角色"
		}
		return "选择角色"
	}, lucide.ArrowRight(), func() {
		if blocked, _ := a.realmEnterBlocked(); blocked {
			return
		}
		a.lobbyRoom.Set(a.selectedRealm().tag)
		a.entryStage.Set(entryChars)
	})
	enter.Disabled = func() bool { blocked, _ := a.realmEnterBlocked(); return blocked }
	return entryColumn("screen-servers", aeTextButton("servers-back-login", "返回", lucide.ArrowLeft(), func() { a.entryStage.Set(entryLogin) }),
		core.Show{When: a.remoteMode, Then: func(*core.Scope) core.Node {
			return aeTextButton("servers-refresh", "刷新", lucide.RefreshCw(), a.refreshRealms)
		}},
		aeKicker("REALMS"), aeDisplay("选择世界", 35),
		core.Text{TestID: "server-detail-name", ContentFunc: func() string {
			if a.remoteMode() {
				return a.realmName()
			}
			return "角色与进度保存在此设备上。"
		}, Style: core.Style{Color: aeSoft, FontSize: 14}},
		core.Dynamic(func(*core.Scope) core.Node {
			rows := []core.Node{}
			for idx, e := range a.realmEntries() {
				summary := fmt.Sprintf("%d 个角色", len(a.savedChars.Get().items))
				color := aeFoam
				if a.remoteMode() {
					color = realmOccupancyColor(e)
					summary = "进入时创建"
					if e.capacity > 0 {
						summary = fmt.Sprintf("%d / %d", e.members, e.capacity)
					}

				}
				selected := func() bool { return a.selectedServerIdx.Get() == idx }
				rows = append(rows, core.View{TestID: "server-row-" + e.tag, Children: []core.Node{base.Button{TestID: fmt.Sprintf("server-btn-%d", idx), Selected: selected,
					OnPress: func(core.PressEvent) { a.selectedServerIdx.Set(idx) },
					Style: core.Style{Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter, Padding: core.Symmetric(18, 14), Background: aeWhite.Faded(.05), BorderWidth: 1, BorderColor: aeWhite.Faded(.15), CornerRadius: 5,
						Selected: &core.Style{Background: aeFoam.Faded(.13), BorderColor: aeFoam}, Hover: &core.Style{Background: aeWhite.Faded(.16)}},
					Children: []core.Node{
						aeGlyph(lucide.Globe(), 19, color),
						core.Text{Content: e.name, Style: core.Style{Color: aePaper, FontSize: 16, FlexGrow: 1, FlexShrink: core.Shrink(1), FontWeight: core.FontWeightSemibold}},
						core.Text{Content: summary, Style: core.Style{Color: aeSoft, FontSize: 13}},
						core.Show{When: selected, Then: func(*core.Scope) core.Node { return aeGlyph(lucide.Check(), 17, aeFoam) }},
					}}}})
			}
			return core.View{Style: core.Style{Gap: 8}, Children: rows}
		}),
		core.Text{TestID: "server-detail-status", ContentFunc: a.realmStatusLine, Style: core.Style{Color: aeFoam, FontSize: 14}},
		enter)
}

func (a *clientApp) loadingScreen() core.Node {
	title := "晨曦港"
	if !a.loadingToHub {
		title = "潮汐神殿"
	}
	s := aeFill()
	s.PaddingEnv = core.EnvAll(core.EnvSafeArea)
	s.Padding = core.Symmetric(36, 7)
	s.PaddingPercent = core.SidesHorizontal
	s.JustifyContent = core.JustifyEnd
	s.Gap = 16
	return dawnScreen("screen-loading", core.View{Style: s, Children: []core.Node{
		aeShade(0, aeInk.Faded(.92), aeInk.Faded(.18), 0),
		aeKicker("AETHER"), aeDisplay(title, 40),
		core.Text{ContentFunc: a.realmName, Style: core.Style{FontSize: 14, Color: aeSoft}},
		a.worldLoadingProgressRow(),
	}})
}
