package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) applyGraphicsSettings() {
	a.renderer.shadowsOff = !a.setShadows.Get()
	if a.setFPSFn != nil {
		a.setFPSFn(a.setFPSCap.Get())
	}
}

func (a *clientApp) applyAudioSettings() {
	if a.sfx == nil {
		return
	}
	a.sfx.SetVolumes(
		float32(a.setVolMaster.Get())/100.0,
		float32(a.setVolMusic.Get())/100.0,
		float32(a.setVolSFX.Get())/100.0,
	)
}

func (a *clientApp) applyQualityPreset(preset string) {
	a.setQuality.Set(preset)
	switch preset {
	case "low":
		a.setShadows.Set(false)
		a.setFPSCap.Set(30)
	case "mid":
		a.setShadows.Set(true)
		a.setFPSCap.Set(60)
	case "high":
		a.setShadows.Set(true)
		a.setFPSCap.Set(60)
	case "ultra":
		a.setShadows.Set(true)
		a.setFPSCap.Set(120)
	}
	a.applyGraphicsSettings()
}

func (a *clientApp) settingsModal() core.Node {
	tabBtn := func(idx int, label string) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("settings-tab-%d", idx),
			OnPress: func(core.PressEvent) {
				a.settingsTab.Set(idx)
			},
			StyleFunc: func() core.Style {
				active := a.settingsTab.Get() == idx
				bg := core.RGB(0x131022)
				border := core.RGB(0x3a3054)
				if active {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 4,
					Padding:      core.Symmetric(5, 14),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := core.RGB(0x94a3b8)
						if a.settingsTab.Get() == idx {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	presetBtn := func(key, label string) core.Node {
		return base.Button{
			TestID: "settings-preset-" + key,
			OnPress: func(core.PressEvent) {
				a.applyQualityPreset(key)
			},
			StyleFunc: func() core.Style {
				active := a.setQuality.Get() == key
				bg := core.RGB(0x131022)
				border := core.RGB(0x3a3054)
				if active {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  1.2,
					BorderColor:  border,
					CornerRadius: 4,
					Padding:      core.Symmetric(9, 10),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := core.RGB(0xcbd5e1)
						if a.setQuality.Get() == key {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 12.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	toggleRow := func(testID, label string, sig *core.Signal[bool], onChange func()) core.Node {
		return core.View{
			Style: core.Style{
				FlexGrow:       1,
				FlexBasis:      core.Pct(47),
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     core.RGB(0x120f20),
				BorderWidth:    1,
				BorderColor:    core.RGB(0x2f2547),
				CornerRadius:   4,
				Padding:        core.Symmetric(9, 12),
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
				base.Button{
					TestID: testID,
					OnPress: func(core.PressEvent) {
						sig.Set(!sig.Get())
						a.setQuality.Set("custom")
						if onChange != nil {
							onChange()
						}
					},
					StyleFunc: func() core.Style {
						bg := core.RGB(0x334155)
						border := core.RGB(0x475569)
						if sig.Get() {
							bg = core.RGB(0xd97706)
							border = core.RGB(0xfacc15)
						}
						return core.Style{
							Width:        core.Pt(52),
							Background:   bg,
							BorderWidth:  1,
							BorderColor:  border,
							CornerRadius: 4,
							Padding:      core.Symmetric(4, 8),
							AlignItems:   core.AlignCenter,
						}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if sig.Get() {
									return "开启"
								}
								return "关闭"
							},
							Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	fpsBtn := func(fps int, label string) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("settings-fps-%d", fps),
			OnPress: func(core.PressEvent) {
				a.setFPSCap.Set(fps)
				a.setQuality.Set("custom")
				a.applyGraphicsSettings()
			},
			StyleFunc: func() core.Style {
				active := a.setFPSCap.Get() == fps
				bg := core.RGB(0x131022)
				border := core.RGB(0x3a3054)
				if active {
					bg = core.RGB(0x2e2152)
					border = core.RGB(0xfacc15)
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 4,
					Padding:      core.Symmetric(6, 8),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := core.RGB(0x94a3b8)
						if a.setFPSCap.Get() == fps {
							col = core.RGB(0xfef08a)
						}
						return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	volRow := func(testID, label string, sig *core.Signal[int]) core.Node {
		stepBtn := func(delta int, txt string, suffix string) core.Node {
			return base.Button{
				TestID: testID + suffix,
				OnPress: func(core.PressEvent) {
					v := sig.Get() + delta
					if v < 0 {
						v = 0
					}
					if v > 100 {
						v = 100
					}
					sig.Set(v)
					a.applyAudioSettings()
				},
				Style: core.Style{
					Width:        core.Pt(32),
					Background:   core.RGB(0x1e1a33),
					BorderWidth:  1,
					BorderColor:  core.RGB(0x4a3975),
					CornerRadius: 4,
					Padding:      core.Symmetric(4, 0),
					AlignItems:   core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{Content: txt, Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightBold}},
				},
			}
		}
		return core.View{
			Style: core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Background:   core.RGB(0x120f20),
				BorderWidth:  1,
				BorderColor:  core.RGB(0x2f2547),
				CornerRadius: 4,
				Padding:      core.Symmetric(10, 14),
				Gap:          12,
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Width: core.Pt(78), Color: core.RGB(0xe2e8f0), FontSize: 12.5, FontWeight: core.FontWeightSemibold}},
				stepBtn(-10, "-", "-dec"),
				core.View{
					Style: core.Style{
						FlexGrow:     1,
						Height:       core.Pt(10),
						Background:   core.RGB(0x090812),
						BorderWidth:  1,
						BorderColor:  core.RGB(0x3a3054),
						CornerRadius: 4,
						Overflow:     core.Hidden,
					},
					Children: []core.Node{
						core.View{
							StyleFunc: func() core.Style {
								return core.Style{
									Width:      core.Pct(float32(sig.Get())),
									Height:     core.Pt(10),
									Background: core.RGB(0xd9a74a),
								}
							},
						},
					},
				},
				stepBtn(10, "+", "-inc"),
				core.Text{
					ContentFunc: func() string { return fmt.Sprintf("%d%%", sig.Get()) },
					Style:       core.Style{Width: core.Pt(42), Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	keybinds := [][2]string{
		{"移动角色", "W A S D / 方向键"},
		{"跳跃 / 风之翼滑翔", "Space（空中按住）"},
		{"闪避冲刺", "Shift"},
		{"切换目标", "Tab"},
		{"职业技能 1–6", "数字键 1–6 / 左键"},
		{"生命 / 法力药水", "Q / 7"},
		{"互动 / 拾取 / 对话", "E"},
		{"角色面板 / 背包", "C / B"},
		{"技能书 / 天赋树", "V / N"},
		{"任务与成就 / 世界地图", "L / M"},
		{"社交（好友/公会/邮件）", "O"},
		{"拍卖行 / 组队查找", "Y / I"},
		{"商店与祈愿 / 战斗统计", "U / P"},
		{"主城副本切换 / 切副本翼", "H / J"},
		{"小队聊天", "Enter"},
		{"关闭面板 / 系统设置", "Esc"},
	}
	keyNodes := make([]core.Node, len(keybinds))
	for i, kb := range keybinds {
		keyNodes[i] = core.View{
			Style: core.Style{
				FlexGrow:       1,
				FlexBasis:      core.Pct(47),
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     core.RGB(0x120f20),
				BorderWidth:    1,
				BorderColor:    core.RGB(0x2f2547),
				CornerRadius:   4,
				Padding:        core.Symmetric(7, 11),
			},
			Children: []core.Node{
				core.Text{Content: kb[0], Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11.5}},
				core.Text{Content: kb[1], Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 11.5, FontWeight: core.FontWeightBold}},
			},
		}
	}

	return base.FloatingWindow{
		ID:          "settings",
		TestID:      "settings-modal",
		Stack:       a.winStack,
		OnClose:     func() { a.settingsOpen.Set(false) },
		DefaultSize: core.Size{Width: 660, Height: 470},
		Style: core.Style{
			Width:        core.Pt(660),
			Background:   core.RGB(0x0a0812),
			BorderWidth:  1.5,
			BorderColor:  core.RGB(0x6e54b5),
			CornerRadius: 5,
			Padding:      core.All(16),
		},
		Content: func(h base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 12},
				Children: []core.Node{
					core.View{
						TestID:        "settings-titlebar",
						PanActivation: h.PanActivation,
						OnPan:         h.OnPan,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
								Children: []core.Node{
									core.Text{Content: "系统设置", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 16, FontWeight: core.FontWeightBold}},
									core.Text{Content: "画质与音效修改立即生效", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11}},
								},
							},
							base.Button{
								TestID:  "settings-close",
								OnPress: func(core.PressEvent) { a.settingsOpen.Set(false) },
								Style:   core.Style{Background: core.RGB(0x1f1933), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(4, 10)},
								Children: []core.Node{
									core.Text{Content: "关闭 (Esc)", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							tabBtn(0, "画面"),
							tabBtn(1, "声音"),
							tabBtn(2, "按键"),
							tabBtn(3, "系统"),
						},
					},
					// Tab 0: Graphics
					core.Show{
						When: func() bool { return a.settingsTab.Get() == 0 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Gap: 10},
								Children: []core.Node{
									core.Text{Content: "画质预设", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11, FontWeight: core.FontWeightSemibold}},
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 8},
										Children: []core.Node{
											presetBtn("low", "流畅"),
											presetBtn("mid", "均衡"),
											presetBtn("high", "高清"),
											presetBtn("ultra", "极致"),
										},
									},
									core.View{
										Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
										Children: []core.Node{
											toggleRow("settings-toggle-shadows", "实时阴影", a.setShadows, a.applyGraphicsSettings),
											toggleRow("settings-toggle-plates", "显示敌人头顶名牌", a.setShowPlates, nil),
											toggleRow("settings-toggle-dmg", "显示浮动伤害数字", a.setShowDmg, nil),
										},
									},
									core.View{
										Style: core.Style{
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Background:   core.RGB(0x120f20),
											BorderWidth:  1,
											BorderColor:  core.RGB(0x2f2547),
											CornerRadius: 4,
											Padding:      core.Symmetric(9, 12),
											Gap:          10,
										},
										Children: []core.Node{
											core.Text{Content: "帧率上限", Style: core.Style{Width: core.Pt(78), Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
											fpsBtn(30, "30 FPS"),
											fpsBtn(60, "60 FPS"),
											fpsBtn(120, "120 FPS"),
										},
									},
								},
							}
						},
					},
					// Tab 1: Audio
					core.Show{
						When: func() bool { return a.settingsTab.Get() == 1 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Gap: 10},
								Children: []core.Node{
									volRow("settings-vol-master", "主音量", a.setVolMaster),
									volRow("settings-vol-music", "背景音乐", a.setVolMusic),
									volRow("settings-vol-sfx", "战斗音效", a.setVolSFX),
									toggleRow("settings-toggle-mute", "全局静音", a.mutedSig, func() {
										if a.sfx != nil {
											a.sfx.SetMuted(a.mutedSig.Get())
										}
									}),
								},
							}
						},
					},
					// Tab 2: Keybindings
					core.Show{
						When: func() bool { return a.settingsTab.Get() == 2 },
						Then: func(*core.Scope) core.Node {
							return core.Scroll{
								Style: core.Style{MaxHeight: core.Pt(340)},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6},
										Children: keyNodes,
									},
								},
							}
						},
					},
					// Tab 3: System actions
					core.Show{
						When: func() bool { return a.settingsTab.Get() == 3 },
						Then: func(*core.Scope) core.Node {
							return core.View{
								Style: core.Style{Gap: 10, MaxWidth: core.Pt(320)},
								Children: []core.Node{
									base.Button{
										TestID:  "settings-resume",
										OnPress: func(core.PressEvent) { a.settingsOpen.Set(false) },
										Style:   core.Style{Background: core.RGB(0x2e2152), BorderWidth: 1.2, BorderColor: core.RGB(0xfacc15), CornerRadius: 4, Padding: core.Symmetric(10, 16), AlignItems: core.AlignCenter},
										Children: []core.Node{
											core.Text{Content: "返回游戏", Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 13, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID: "settings-return-lobby",
										OnPress: func(core.PressEvent) {
											a.closeAllModals()
											a.chatOpen.Set(false)
											a.disconnect()
											a.refreshSavedCharacters()
											a.lobbyCustomizeOpen.Set(false)
											a.lobbyCloseup.Set(false)
											a.lobbyCreating.Set(len(a.savedChars.Get().items) == 0)
											a.inLobby.Set(true)
										},
										Style: core.Style{Background: core.RGB(0x131022), BorderWidth: 1, BorderColor: core.RGB(0x4a3975), CornerRadius: 4, Padding: core.Symmetric(10, 16), AlignItems: core.AlignCenter},
										Children: []core.Node{
											core.Text{Content: "返回角色选择", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12.5, FontWeight: core.FontWeightSemibold}},
										},
									},
									core.Text{
										Content: "以太之境 · Aether  ·  NSGo 3D 跨平台客户端",
										Style:   core.Style{Color: core.RGB(0x64748b), FontSize: 11},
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
