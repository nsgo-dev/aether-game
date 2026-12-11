package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) applyGraphicsSettings() {
	a.renderer.shadowsOff = !a.setShadows.Get()
	a.renderer.vfxOff = !a.setShowVFX.Get()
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
		a.setShowVFX.Set(false)
		a.setFPSCap.Set(30)
	case "mid":
		a.setShadows.Set(true)
		a.setShowVFX.Set(true)
		a.setFPSCap.Set(60)
	case "high":
		a.setShadows.Set(true)
		a.setShowVFX.Set(true)
		a.setFPSCap.Set(60)
	case "ultra":
		a.setShadows.Set(true)
		a.setShowVFX.Set(true)
		a.setFPSCap.Set(120)
	}
	a.applyGraphicsSettings()
}

func (a *clientApp) settingsModal() core.Node {
	presetBtn := func(key, label string) core.Node {
		return base.Button{
			TestID:  "settings-preset-" + key,
			OnPress: func(core.PressEvent) { a.applyQualityPreset(key) },
			StyleFunc: func() core.Style {
				active := a.setQuality.Get() == key
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if active {
					bg = aeCreamSelBg
					border = aeGoldBorder
					bw = 1.8
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 12,
					Padding:      core.Symmetric(11, 10),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if a.setQuality.Get() == key {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 13.5, FontWeight: core.FontWeightBold}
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
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   12,
				Padding:        core.Symmetric(10, 14),
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightSemibold}},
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
						bg := core.RGB(0xcfc6b2)
						if sig.Get() {
							bg = aeGoldBorder
						}
						return core.Style{
							Width:        core.Pt(52),
							Background:   bg,
							CornerRadius: 999,
							Padding:      core.Symmetric(4, 10),
							AlignItems:   core.AlignCenter,
						}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if sig.Get() {
									return "开"
								}
								return "关"
							},
							Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11.5, FontWeight: core.FontWeightBold},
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
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if active {
					bg = aeCreamSelBg
					border = aeGoldBorder
					bw = 1.8
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(6, 8),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeTextMutedOnCr
						if a.setFPSCap.Get() == fps {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	volRow := func(testID, label string, sig *core.Signal[int]) core.Node {
		stepBtn := func(delta int, txt, suffix string) core.Node {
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
					Width:        core.Pt(30),
					Height:       core.Pt(28),
					Background:   aeCreamPillBg,
					CornerRadius: 14,
					AlignItems:   core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				Children: []core.Node{
					core.Text{Content: txt, Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold}},
				},
			}
		}
		return core.View{
			Style: core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.Symmetric(10, 14),
				Gap:          12,
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Width: core.Pt(78), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightSemibold}},
				stepBtn(-10, "-", "-dec"),
				core.View{
					Style: core.Style{FlexGrow: 1, Height: core.Pt(8), Background: aeCreamAlt, CornerRadius: 4, Overflow: core.Hidden},
					Children: []core.Node{
						core.View{
							StyleFunc: func() core.Style {
								return core.Style{Width: core.Pct(float32(sig.Get())), Height: core.Pt(8), Background: aeNavy}
							},
						},
					},
				},
				stepBtn(10, "+", "-inc"),
				core.Text{
					ContentFunc: func() string { return fmt.Sprintf("%d", sig.Get()) },
					Style:       core.Style{Width: core.Pt(36), Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	keybinds := [][2]string{
		{"移动", "W A S D"},
		{"跳跃 / 滑翔", "空格（空中按住）"},
		{"冲刺", "Shift"},
		{"召唤 / 收起坐骑", "Z"},
		{"选择目标", "Tab"},
		{"技能 1–6", "数字键 1–6 / 左键"},
		{"生命 / 法力药水", "Q / 7"},
		{"互动 / 对话", "E"},
		{"角色 / 背包", "C / B"},
		{"技能书 / 天赋", "V / N"},
		{"任务与成就 / 地图", "L / M"},
		{"社交 / 公会大厅", "O / F"},
		{"组队大厅 / 副本秘境", "X / I"},
		{"拍卖行 / 商城祈愿", "Y / U"},
		{"专业 / 宠物 / 成就 / 活动", "K / F4 / F5 / F6"},
		{"插件 / 运营 / 荣耀殿堂", "F7 / F8 / F9"},
		{"战斗统计", "P"},
		{"主城副本 / 切翼", "H / J"},
		{"设置 / 关闭面板", "Esc"},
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
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   10,
				Padding:        core.Symmetric(8, 12),
			},
			Children: []core.Node{
				core.Text{Content: kb[0], Style: core.Style{Color: aeNavy, FontSize: 12.5}},
				core.Text{Content: kb[1], Style: core.Style{Color: aeGoldDarkText, FontSize: 12.5, FontWeight: core.FontWeightBold}},
			},
		}
	}

	body := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			core.Show{
				When: func() bool { return a.settingsTab.Get() == 0 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 10},
						Children: []core.Node{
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
									toggleRow("settings-toggle-vfx", "场景与技能光效", a.setShowVFX, a.applyGraphicsSettings),
									toggleRow("settings-toggle-plates", "显示敌人名牌", a.setShowPlates, nil),
									toggleRow("settings-toggle-dmg", "显示伤害数字", a.setShowDmg, nil),
									toggleRow("settings-toggle-foliage", "草地与花丛", a.setFoliage, nil),
									toggleRow("settings-toggle-vsync", "垂直同步", a.setVSync, nil),
								},
							},
							core.View{
								Style: core.Style{
									Direction:    core.Row,
									AlignItems:   core.AlignCenter,
									Background:   aeCreamCard,
									BorderWidth:  1,
									BorderColor:  aeCreamBorder,
									CornerRadius: 12,
									Padding:      core.Symmetric(10, 14),
									Gap:          10,
								},
								Children: []core.Node{
									core.Text{Content: "帧率上限", Style: core.Style{Width: core.Pt(82), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightSemibold}},
									fpsBtn(30, "30"),
									fpsBtn(60, "60"),
									fpsBtn(120, "120"),
									fpsBtn(0, "不限"),
								},
							},
							a.settingsWeatherRow(),
						},
					}
				},
			},
			core.Show{
				When: func() bool { return a.settingsTab.Get() == 1 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 10},
						Children: []core.Node{
							volRow("settings-vol-master", "主音量", a.setVolMaster),
							volRow("settings-vol-music", "音乐", a.setVolMusic),
							volRow("settings-vol-sfx", "音效", a.setVolSFX),
							toggleRow("settings-toggle-mute", "静音", a.mutedSig, func() {
								if a.sfx != nil {
									a.sfx.SetMuted(a.mutedSig.Get())
								}
							}),
						},
					}
				},
			},
			core.Show{
				When: func() bool { return a.settingsTab.Get() == 2 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 8},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{Content: "支持点击改绑核心技能、药水与面板快捷键", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
									navyPillBtn("settings-open-addons", "自定义快捷键与 UI 插件 (F7)", func() {
										a.settingsOpen.Set(false)
										a.addonTab.Set(1)
										a.addonOpen.Set(true)
									}),
								},
							},
							core.Scroll{
								Style: core.Style{MaxHeight: core.Pt(290)},
								Children: []core.Node{
									core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 7}, Children: keyNodes},
								},
							},
						},
					}
				},
			},
			core.Show{
				When: func() bool { return a.settingsTab.Get() == 3 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 10, MaxWidth: core.Pt(340)},
						Children: []core.Node{
							navyPillBtn("settings-resume", "返回游戏", func() { a.settingsOpen.Set(false) }),
							creamLinePillBtn("settings-return-lobby", "返回角色选择", func() {
								a.closeAllModals()
								a.chatOpen.Set(false)
								a.disconnect()
								a.refreshSavedCharacters()
								a.lobbyCustomizeOpen.Set(false)
								a.lobbyCloseup.Set(false)
								a.lobbyCreating.Set(len(a.savedChars.Get().items) == 0)
								a.entryStage.Set(entryChars)
								a.inLobby.Set(true)
							}),
							creamLinePillBtn("settings-return-launcher", "退出到启动器", func() {
								a.closeAllModals()
								a.chatOpen.Set(false)
								a.disconnect()
								a.entryStage.Set(entryLauncher)
								a.inLobby.Set(true)
							}),
							core.Text{TestID: "settings-version", Content: "艾洛利亚：浮空纪元 " + clientVersionLabel() + " · NSGo 3D 客户端", Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5, Padding: core.Edges{Top: 6}}},
						},
					}
				},
			},
		},
	}

	return a.creamPanelWindow(
		"settings", "settings-modal", "settings-titlebar", "settings-close",
		"设置",
		func() string { return "画质设置会立即作用于 3D 场景" },
		[]creamTabSpec{
			{testID: "settings-tab-0", label: "画面", active: func() bool { return a.settingsTab.Get() == 0 }, onTap: func() { a.settingsTab.Set(0) }},
			{testID: "settings-tab-1", label: "声音", active: func() bool { return a.settingsTab.Get() == 1 }, onTap: func() { a.settingsTab.Set(1) }},
			{testID: "settings-tab-2", label: "按键", active: func() bool { return a.settingsTab.Get() == 2 }, onTap: func() { a.settingsTab.Set(2) }},
			{testID: "settings-tab-3", label: "系统", active: func() bool { return a.settingsTab.Get() == 3 }, onTap: func() { a.settingsTab.Set(3) }},
		},
		720, 510, core.Point{},
		func() { a.settingsOpen.Set(false) },
		body,
	)
}

func (a *clientApp) settingsWeatherRow() core.Node {
	wBtn := func(testID, label string, activeFn func() bool, onTap func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onTap() },
			StyleFunc: func() core.Style {
				active := activeFn()
				bg := aeCreamCard
				border := aeCreamBorder
				bw := core.Points(1)
				if active {
					bg = aeCreamSelBg
					border = aeGoldBorder
					bw = 1.8
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(6, 7),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeTextMutedOnCr
						if activeFn() {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}
	return core.View{
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Background:   aeCreamCard,
			BorderWidth:  1,
			BorderColor:  aeCreamBorder,
			CornerRadius: 12,
			Padding:      core.Symmetric(10, 14),
			Gap:          7,
		},
		Children: []core.Node{
			core.Text{Content: "天气系统", Style: core.Style{Width: core.Pt(70), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightSemibold}},
			wBtn("settings-weather-auto", "自动", func() bool { return a.weatherAutoSig.Get() }, func() { a.setWeatherAuto(true) }),
			wBtn("settings-weather-0", "晴朗", func() bool { return !a.weatherAutoSig.Get() && a.weatherKindSig.Get() == WeatherClear }, func() { a.setWeatherManual(WeatherClear) }),
			wBtn("settings-weather-1", "多云", func() bool { return !a.weatherAutoSig.Get() && a.weatherKindSig.Get() == WeatherCloudy }, func() { a.setWeatherManual(WeatherCloudy) }),
			wBtn("settings-weather-2", "细雨", func() bool { return !a.weatherAutoSig.Get() && a.weatherKindSig.Get() == WeatherRain }, func() { a.setWeatherManual(WeatherRain) }),
			wBtn("settings-weather-3", "雷暴", func() bool { return !a.weatherAutoSig.Get() && a.weatherKindSig.Get() == WeatherStorm }, func() { a.setWeatherManual(WeatherStorm) }),
			wBtn("settings-weather-4", "飘雪", func() bool { return !a.weatherAutoSig.Get() && a.weatherKindSig.Get() == WeatherSnow }, func() { a.setWeatherManual(WeatherSnow) }),
		},
	}
}
