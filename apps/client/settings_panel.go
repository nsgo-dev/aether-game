package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Settings panel tabs.
const (
	settingsTabGraphics = iota
	settingsTabAudio
	settingsTabControls
	settingsTabAccessibility
	settingsTabSystem
	settingsTabCount
)

var settingsTabKeys = [settingsTabCount]string{"settings.tab.graphics", "settings.tab.audio", "settings.tab.controls", "settings.tab.accessibility", "settings.tab.system"}

// applyQualityPreset switches every graphics option to preset (graphicsPresets).
func (a *clientApp) applyQualityPreset(preset string) {
	a.updateSettings(func(s *gameSettings) { applyPreset(s, preset) })
}

// setGraphicsOption changes one graphics option; the preset becomes "custom".
func (a *clientApp) setGraphicsOption(fn func(*gameSettings)) {
	a.updateSettings(func(s *gameSettings) {
		fn(s)
		s.Quality = "custom"
	})
}

func (a *clientApp) settingsModal() core.Node {
	// settingsGet subscribes the calling StyleFunc/ContentFunc to the settings.
	settingsGet := func() gameSettings { return a.prefs.settings.Get() }

	pill := func(testID string, label func() string, active func() bool, onTap func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onTap() },
			StyleFunc: func() core.Style {
				bg, border, bw := aeCreamCard, aeCreamBorder, core.Points(1)
				if active() {
					bg, border, bw = aeCreamSelBg, aeGoldBorder, 1.8
				}
				return core.Style{FlexGrow: 1, Background: bg, BorderWidth: bw, BorderColor: border, CornerRadius: 999, Padding: core.Symmetric(6, 8), AlignItems: core.AlignCenter}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: label,
					StyleFunc: func() core.Style {
						col := aeTextMutedOnCr
						if active() {
							col = aeGoldDarkText
						}
						return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	rowCard := func(children ...core.Node) core.Node {
		return core.View{
			Style: core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.Symmetric(9, 14),
				Gap:          10,
			},
			Children: children,
		}
	}
	rowLabel := func(key string) core.Node {
		return core.Text{
			ContentFunc: func() string { return a.tr(key) },
			Style:       core.Style{Width: core.Pt(118), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightSemibold},
		}
	}

	toggleRow := func(testID, key string, get func(gameSettings) bool, set func(*gameSettings, bool), graphics bool) core.Node {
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
				Padding:        core.Symmetric(9, 14),
			},
			Children: []core.Node{
				core.Text{ContentFunc: func() string { return a.tr(key) }, Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightSemibold}},
				base.Button{
					TestID: testID,
					OnPress: func(core.PressEvent) {
						fn := func(s *gameSettings) { set(s, !get(*s)) }
						if graphics {
							a.setGraphicsOption(fn)
						} else {
							a.updateSettings(fn)
						}
					},
					StyleFunc: func() core.Style {
						bg := aeToggleOff
						if get(settingsGet()) {
							bg = aeGoldBorder
						}
						return core.Style{Width: core.Pt(58), Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 10), AlignItems: core.AlignCenter}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if get(settingsGet()) {
									return a.tr("settings.on")
								}
								return a.tr("settings.off")
							},
							Style: core.Style{Color: aeWhite, FontSize: 11.5, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}

	// stepperRow edits an int option in [lo, hi] by step; bar draws a fill proportional to the value.
	stepperRow := func(testID, key string, get func(gameSettings) int, set func(*gameSettings, int), lo, hi, step int, format func(int) string, graphics bool) core.Node {
		change := func(delta int) {
			fn := func(s *gameSettings) { set(s, clampInt(get(*s)+delta, lo, hi)) }
			if graphics {
				a.setGraphicsOption(fn)
			} else {
				a.updateSettings(fn)
			}
		}
		stepBtn := func(delta int, txt, suffix string) core.Node {
			return base.Button{
				TestID:   testID + suffix,
				OnPress:  func(core.PressEvent) { change(delta) },
				Style:    core.Style{Width: core.Pt(30), Height: core.Pt(28), Background: aeCreamPillBg, CornerRadius: 14, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{core.Text{Content: txt, Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold}}},
			}
		}
		return rowCard(
			rowLabel(key),
			stepBtn(-step, "-", "-dec"),
			core.View{
				Style: core.Style{FlexGrow: 1, Height: core.Pt(8), Background: aeCreamAlt, CornerRadius: 4, Overflow: core.Hidden},
				Children: []core.Node{
					core.View{
						StyleFunc: func() core.Style {
							pct := float32(get(settingsGet())-lo) * 100 / float32(max(1, hi-lo))
							return core.Style{Width: core.Pct(pct), Height: core.Pt(8), Background: aeNavy}
						},
					},
				},
			},
			stepBtn(step, "+", "-inc"),
			core.Text{
				TestID:      testID + "-value",
				ContentFunc: func() string { return format(get(settingsGet())) },
				Style:       core.Style{Width: core.Pt(52), Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
			},
		)
	}
	pctFormat := func(v int) string { return fmt.Sprintf("%d%%", v) }
	intFormat := func(v int) string { return fmt.Sprintf("%d", v) }

	presetRow := core.View{
		Style: core.Style{Direction: core.Row, Gap: 8},
		Children: func() []core.Node {
			nodes := make([]core.Node, 0, len(graphicsPresets))
			for _, p := range graphicsPresets {
				nodes = append(nodes, pill("settings-preset-"+p,
					func() string { return a.tr("settings.preset." + p) },
					func() bool { return settingsGet().Quality == p },
					func() { a.applyQualityPreset(p) }))
			}
			return nodes
		}(),
	}

	fpsRow := rowCard(
		rowLabel("settings.fps"),
		pill("settings-fps-30", func() string { return "30" }, func() bool { return settingsGet().FPSCap == 30 }, func() { a.setGraphicsOption(func(s *gameSettings) { s.FPSCap = 30 }) }),
		pill("settings-fps-60", func() string { return "60" }, func() bool { return settingsGet().FPSCap == 60 }, func() { a.setGraphicsOption(func(s *gameSettings) { s.FPSCap = 60 }) }),
		pill("settings-fps-120", func() string { return "120" }, func() bool { return settingsGet().FPSCap == 120 }, func() { a.setGraphicsOption(func(s *gameSettings) { s.FPSCap = 120 }) }),
		pill("settings-fps-0", func() string { return a.tr("settings.fps.unlimited") }, func() bool { return settingsGet().FPSCap == 0 }, func() { a.setGraphicsOption(func(s *gameSettings) { s.FPSCap = 0 }) }),
	)

	graphicsTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 8},
			Children: []core.Node{
				presetRow,
				core.View{
					Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
					Children: []core.Node{
						toggleRow("settings-toggle-shadows", "settings.shadows", func(s gameSettings) bool { return s.Shadows }, func(s *gameSettings, v bool) { s.Shadows = v }, true),
						toggleRow("settings-toggle-bloom", "settings.bloom", func(s gameSettings) bool { return s.Bloom }, func(s *gameSettings, v bool) { s.Bloom = v }, true),
						toggleRow("settings-toggle-ssao", "settings.ssao", func(s gameSettings) bool { return s.SSAO }, func(s *gameSettings, v bool) { s.SSAO = v }, true),
						toggleRow("settings-toggle-vfx", "settings.vfx", func(s gameSettings) bool { return s.VFX }, func(s *gameSettings, v bool) { s.VFX = v }, true),
						toggleRow("settings-toggle-plates", "settings.plates", func(s gameSettings) bool { return s.Plates }, func(s *gameSettings, v bool) { s.Plates = v }, false),
						toggleRow("settings-toggle-dmg", "settings.dmg", func(s gameSettings) bool { return s.DmgNumbers }, func(s *gameSettings, v bool) { s.DmgNumbers = v }, false),
					},
				},
				stepperRow("settings-render-scale", "settings.renderscale", func(s gameSettings) int { return s.RenderScale }, func(s *gameSettings, v int) { s.RenderScale = v }, renderScaleMin, renderScaleMax, 10, pctFormat, true),
				stepperRow("settings-view-distance", "settings.viewdistance", func(s gameSettings) int { return s.ViewDistance }, func(s *gameSettings, v int) { s.ViewDistance = v }, viewDistanceMin, viewDistanceMax, 40, func(v int) string { return fmt.Sprintf("%dm", v) }, true),
				fpsRow,
				a.settingsWeatherRow(),
			},
		}
	}

	audioTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 10},
			Children: []core.Node{
				stepperRow("settings-vol-master", "settings.vol.master", func(s gameSettings) int { return s.VolMaster }, func(s *gameSettings, v int) { s.VolMaster = v }, 0, 100, 10, intFormat, false),
				stepperRow("settings-vol-music", "settings.vol.music", func(s gameSettings) int { return s.VolMusic }, func(s *gameSettings, v int) { s.VolMusic = v }, 0, 100, 10, intFormat, false),
				stepperRow("settings-vol-sfx", "settings.vol.sfx", func(s gameSettings) int { return s.VolSFX }, func(s *gameSettings, v int) { s.VolSFX = v }, 0, 100, 10, intFormat, false),
				toggleRow("settings-toggle-mute", "settings.mute", func(s gameSettings) bool { return s.Muted }, func(s *gameSettings, v bool) { s.Muted = v }, false),
			},
		}
	}

	controlsTab := func() core.Node {
		return core.View{
			Style: core.Style{Gap: 8},
			Children: []core.Node{
				stepperRow("settings-mouse-sens", "settings.mousesens", func(s gameSettings) int { return s.MouseSensitivity }, func(s *gameSettings, v int) { s.MouseSensitivity = v }, mouseSensMin, mouseSensMax, 25, pctFormat, false),
				core.View{
					Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
					Children: []core.Node{
						toggleRow("settings-toggle-invert-y", "settings.inverty", func(s gameSettings) bool { return s.InvertY }, func(s *gameSettings, v bool) { s.InvertY = v }, false),
						toggleRow("settings-toggle-held", "settings.toggleheld", func(s gameSettings) bool { return s.ToggleHeldKeys }, func(s *gameSettings, v bool) { s.ToggleHeldKeys = v }, false),
					},
				},
				a.settingsKeybindSection(),
			},
		}
	}

	accessibilityTab := func() core.Node {
		pills := []core.Node{rowLabel("settings.palette")}
		for _, key := range paletteKeys {
			pills = append(pills, pill("settings-palette-"+key,
				func() string { return a.tr("settings.palette." + key) },
				func() bool { return settingsGet().Palette == key },
				func() { a.updateSettings(func(s *gameSettings) { s.Palette = key }) }))
		}
		return core.Scroll{
			Style: core.Style{MaxHeight: core.Pt(360)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 8},
					Children: []core.Node{
						stepperRow("settings-ui-scale", "settings.uiscale", func(s gameSettings) int { return s.UIScale }, func(s *gameSettings, v int) { s.UIScale = v }, uiScaleMin, uiScaleMax, 10, pctFormat, false),
						rowCard(pills...),
						core.View{
							Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
							Children: []core.Node{
								toggleRow("settings-toggle-reduced-flash", "settings.reducedflash", func(s gameSettings) bool { return s.ReducedFlashing }, func(s *gameSettings, v bool) { s.ReducedFlashing = v }, false),
								toggleRow("settings-toggle-shake", "settings.camerashake", func(s gameSettings) bool { return s.CameraShake }, func(s *gameSettings, v bool) { s.CameraShake = v }, false),
							},
						},
						stepperRow("settings-particles", "settings.particles", func(s gameSettings) int { return s.ParticlePct }, func(s *gameSettings, v int) { s.ParticlePct = v }, particlePctMin, particlePctMax, 25, pctFormat, false),
						stepperRow("settings-chat-size", "settings.chatsize", func(s gameSettings) int { return s.ChatTextSize }, func(s *gameSettings, v int) { s.ChatTextSize = v }, chatTextSizeMin, chatTextSizeMax, 1, intFormat, false),
						stepperRow("settings-combat-text", "settings.combattext", func(s gameSettings) int { return s.CombatTextPct }, func(s *gameSettings, v int) { s.CombatTextPct = v }, combatTextPctMin, combatTextPctMax, 10, pctFormat, false),
					},
				},
			},
		}
	}

	systemTab := func() core.Node {
		langPill := func(lang, label string) core.Node {
			return pill("settings-lang-"+lang, func() string { return label }, func() bool { return settingsGet().Language == lang }, func() {
				a.updateSettings(func(s *gameSettings) { s.Language = lang })
			})
		}
		return core.View{
			Style: core.Style{Gap: 10},
			Children: []core.Node{
				rowCard(rowLabel("settings.language"), langPill(localeZhCN, "简体中文"), langPill(localeEn, "English")),
				core.View{
					Style: core.Style{Gap: 10, MaxWidth: core.Pt(340)},
					Children: []core.Node{
						navyPillBtn("settings-resume", a.tr("settings.resume"), func() { a.settingsOpen.Set(false) }),
						creamLinePillBtn("settings-open-help", a.tr("help.title"), func() {
							a.closeAllModals()
							a.help.open.Set(true)
						}),
						creamLinePillBtn("settings-return-lobby", a.tr("settings.returnlobby"), func() {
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
						creamLinePillBtn("settings-return-launcher", a.tr("settings.returnlauncher"), func() {
							a.closeAllModals()
							a.chatOpen.Set(false)
							a.disconnect()
							a.entryStage.Set(entryLauncher)
							a.inLobby.Set(true)
						}),
						core.Text{TestID: "settings-version", ContentFunc: func() string { return a.tr("settings.version", clientVersionLabel()) }, Style: core.Style{Color: aeTextSubOnCr, FontSize: 11.5, Padding: core.Edges{Top: 6}}},
					},
				},
			},
		}
	}

	tabBodies := [settingsTabCount]func() core.Node{graphicsTab, audioTab, controlsTab, accessibilityTab, systemTab}
	bodyNodes := make([]core.Node, 0, settingsTabCount)
	for i, build := range tabBodies {
		bodyNodes = append(bodyNodes, core.Show{
			When: func() bool { return a.settingsTab.Get() == i },
			Then: func(*core.Scope) core.Node { return build() },
		})
	}
	tabs := make([]creamTabSpec, 0, settingsTabCount)
	for i, key := range settingsTabKeys {
		tabs = append(tabs, creamTabSpec{
			testID:    fmt.Sprintf("settings-tab-%d", i),
			labelFunc: func() string { return a.tr(key) },
			active:    func() bool { return a.settingsTab.Get() == i },
			onTap:     func() { a.settingsTab.Set(i) },
		})
	}

	return a.creamPanelWindowFunc(
		"settings", "settings-modal", "settings-titlebar", "settings-close",
		func() string { return a.tr("settings.title") },
		func() string { return a.tr("settings.subtitle") },
		tabs,
		760, 540, core.Point{},
		func() { a.settingsOpen.Set(false) },
		core.View{Style: core.Style{Gap: 10}, Children: bodyNodes},
	)
}

// settingsKeybindSection lists every rebindable action with its key; pressing a key chip captures the next key press (onRootKeyDown), and the notice line reports the rebind result, including which action a conflicting key was taken from.
func (a *clientApp) settingsKeybindSection() core.Node {
	chip := func(kb keybindSlotDef) core.Node {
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
				CornerRadius:   10,
				Padding:        core.Symmetric(6, 12),
			},
			Children: []core.Node{
				core.Text{ContentFunc: func() string { return a.tr("keybind." + kb.action) }, Style: core.Style{Color: aeNavy, FontSize: 12}},
				base.Button{
					TestID: "settings-kb-" + kb.action,
					OnPress: func(core.PressEvent) {
						if a.capturingKeyAction.Get() == kb.action {
							a.capturingKeyAction.Set("")
							return
						}
						a.capturingKeyAction.Set(kb.action)
						a.focusWorldRoot()
					},
					StyleFunc: func() core.Style {
						bg := aeNavy
						if a.capturingKeyAction.Get() == kb.action {
							bg = aeRed
						}
						return core.Style{MinWidth: core.Pt(56), Background: bg, CornerRadius: 8, Padding: core.Symmetric(3, 10), AlignItems: core.AlignCenter}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if a.capturingKeyAction.Get() == kb.action {
									return a.tr("settings.kb.capturing")
								}
								return a.keybindDisplay(kb.action)
							},
							Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}
	chips := make([]core.Node, 0, len(rebindableKeybinds))
	for _, kb := range rebindableKeybinds {
		chips = append(chips, chip(kb))
	}
	return core.View{
		Style: core.Style{Gap: 6},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
				Children: []core.Node{
					core.Text{
						TestID: "settings-kb-notice",
						ContentFunc: func() string {
							if act := a.capturingKeyAction.Get(); act != "" {
								return a.tr("settings.kb.prompt", a.tr("keybind."+act))
							}
							if n := a.rebindNotice.Get(); n != "" {
								return n
							}
							return a.tr("settings.kb.hint")
						},
						Style: core.Style{FlexShrink: core.Shrink(1), Color: aeTextMutedOnCr, FontSize: 11},
					},
					creamLinePillBtn("settings-kb-reset", a.tr("settings.kb.reset"), func() {
						a.applyKeybindPreset(false)
						a.rebindNotice.Set(a.tr("settings.kb.resetdone"))
					}),
				},
			},
			core.Scroll{
				Style: core.Style{MaxHeight: core.Pt(250)},
				Children: []core.Node{
					core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: chips},
				},
			},
		},
	}
}

func (a *clientApp) settingsWeatherRow() core.Node {
	wBtn := func(testID, key string, activeFn func() bool, onTap func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onTap() },
			StyleFunc: func() core.Style {
				bg, border, bw := aeCreamCard, aeCreamBorder, core.Points(1)
				if activeFn() {
					bg, border, bw = aeCreamSelBg, aeGoldBorder, 1.8
				}
				return core.Style{FlexGrow: 1, Background: bg, BorderWidth: bw, BorderColor: border, CornerRadius: 999, Padding: core.Symmetric(6, 7), AlignItems: core.AlignCenter}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string { return a.tr(key) },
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
	manual := func(k WeatherKind) func() bool {
		return func() bool { return !a.weatherAutoSig.Get() && a.weatherKindSig.Get() == k }
	}
	return core.View{
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Background:   aeCreamCard,
			BorderWidth:  1,
			BorderColor:  aeCreamBorder,
			CornerRadius: 12,
			Padding:      core.Symmetric(9, 14),
			Gap:          7,
		},
		Children: []core.Node{
			core.Text{ContentFunc: func() string { return a.tr("settings.weather") }, Style: core.Style{Width: core.Pt(70), Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightSemibold}},
			wBtn("settings-weather-auto", "settings.weather.auto", func() bool { return a.weatherAutoSig.Get() }, func() { a.setWeatherAuto(true) }),
			wBtn("settings-weather-0", "settings.weather.clear", manual(WeatherClear), func() { a.setWeatherManual(WeatherClear) }),
			wBtn("settings-weather-1", "settings.weather.cloudy", manual(WeatherCloudy), func() { a.setWeatherManual(WeatherCloudy) }),
			wBtn("settings-weather-2", "settings.weather.rain", manual(WeatherRain), func() { a.setWeatherManual(WeatherRain) }),
			wBtn("settings-weather-3", "settings.weather.storm", manual(WeatherStorm), func() { a.setWeatherManual(WeatherStorm) }),
			wBtn("settings-weather-4", "settings.weather.snow", manual(WeatherSnow), func() { a.setWeatherManual(WeatherSnow) }),
		},
	}
}
