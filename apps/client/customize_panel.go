package main

import (
	"fmt"
	"math/rand/v2"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// creationOutfitChoices lists the wardrobe catalog outfits a new character owns (protocol.DefaultUnlockedOutfits), in catalog order.
func creationOutfitChoices() []aeloriaOutfitDef {
	var out []aeloriaOutfitDef
	for _, def := range aeloriaOutfits {
		if def.id < 16 && protocol.DefaultUnlockedOutfits&(1<<def.id) != 0 {
			out = append(out, def)
		}
	}
	return out
}

func (a *clientApp) customizePanel() core.Node {
	updateAp := func(fn func(*protocol.Appearance)) {
		ap := a.lobbyAppearance.Get()
		fn(&ap)
		a.lobbyAppearance.Set(ap.Normalize())
	}

	sectionTitle := func(text string) core.Node {
		return core.Text{
			Content: text,
			Style:   core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold},
		}
	}

	swatchRow := func(prefix string, colors []uint32, selected func() uint8, onSelect func(uint8)) core.Node {
		nodes := make([]core.Node, len(colors))
		for i, hex := range colors {
			idx := uint8(i)
			col := core.RGB(hex)
			nodes[i] = base.Button{
				TestID: fmt.Sprintf("%s-%d", prefix, i),
				OnPress: func(core.PressEvent) {
					onSelect(idx)
				},
				StyleFunc: func() core.Style {
					border := core.RGBA(0x94a3b8, 0.45)
					bw := core.Points(1.2)
					if selected() == idx {
						border = core.RGB(0xfef08a)
						bw = 2.2
					}
					return core.Style{
						Width:        core.Pt(28),
						Height:       core.Pt(24),
						Background:   col,
						BorderWidth:  bw,
						BorderColor:  border,
						CornerRadius: 12,
					}
				},
			}
		}
		return core.View{
			Style:    core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter},
			Children: nodes,
		}
	}

	pillBtn := func(testID string, labelFn func() string, activeFn func() bool, onPress func()) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				onPress()
			},
			StyleFunc: func() core.Style {
				bg := core.RGBA(0x0a1024, 0.62)
				border := core.RGBA(0xffffff, 0.14)
				if activeFn() {
					bg = core.RGBA(0xf3d48a, 0.18)
					border = aeGoldText
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  1.1,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(5, 6),
					AlignItems:   core.AlignCenter,
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: labelFn,
					StyleFunc: func() core.Style {
						col := aeSoft
						if activeFn() {
							col = aeGoldText
						}
						return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	stepControl := func(label, decID, incID string, valueText func() string, onDec, onInc func()) core.Node {
		stepBtn := func(id, txt string, fn func()) core.Node {
			return base.Button{
				TestID: id,
				OnPress: func(core.PressEvent) {
					fn()
				},
				Style: core.Style{
					Width:          core.Pt(26),
					Height:         core.Pt(22),
					Background:     core.RGBA(0x1e293b, 0.92),
					BorderWidth:    1,
					BorderColor:    core.RGBA(0x64748b, 0.6),
					CornerRadius:   6,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				Children: []core.Node{
					core.Text{Content: txt, Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold}},
				},
			}
		}
		return core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 11, FontWeight: core.FontWeightSemibold}},
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter},
					Children: []core.Node{
						stepBtn(decID, "-", onDec),
						core.Text{
							ContentFunc: valueText,
							Style:       core.Style{Color: core.RGB(0x7dd3fc), FontSize: 11, FontWeight: core.FontWeightBold, MinWidth: core.Pt(46)},
						},
						stepBtn(incID, "+", onInc),
					},
				},
			},
		}
	}

	hairColors := make([]uint32, len(toonchar.HairPalettes))
	for i, p := range toonchar.HairPalettes {
		hairColors[i] = p.Hex
	}
	eyeColors := make([]uint32, len(toonchar.EyePalettes))
	for i, p := range toonchar.EyePalettes {
		eyeColors[i] = p.Hex
	}
	skinColors := make([]uint32, len(toonchar.SkinPalettes))
	for i, p := range toonchar.SkinPalettes {
		skinColors[i] = p.Hex
	}
	// Appearance.OutfitColor indexes the wardrobe catalog, so creation offers exactly the catalog outfits every new character owns, colored and named like the wardrobe.
	outfitChoices := creationOutfitChoices()
	outfitBtns := make([]core.Node, len(outfitChoices))
	for i, def := range outfitChoices {
		id := def.id
		top, trim := core.RGB(def.topHex), core.RGB(def.trimHex)
		outfitBtns[i] = base.Button{
			TestID: fmt.Sprintf("cust-outfit-%d", id),
			OnPress: func(core.PressEvent) {
				updateAp(func(ap *protocol.Appearance) { ap.OutfitColor = id })
			},
			StyleFunc: func() core.Style {
				border := core.RGBA(0xffffff, 0.14)
				if a.lobbyAppearance.Get().OutfitColor == id {
					border = core.RGB(0xfef08a)
				}
				return core.Style{
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          5,
					Background:   core.RGBA(0x0a1024, 0.62),
					BorderWidth:  1.2,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(3, 8),
				}
			},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Background: top, BorderWidth: 2, BorderColor: trim, CornerRadius: 7}},
				core.Text{Content: def.name, Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightSemibold}},
			},
		}
	}

	hairBtns := make([]core.Node, 4)
	for i := range 4 {
		idx := uint8(i)
		hairBtns[i] = pillBtn(
			fmt.Sprintf("cust-hair-%d", i),
			func() string {
				if a.lobbyGender.Get()%2 == protocol.GenderMale {
					return toonchar.MaleHairNames[idx]
				}
				return toonchar.FemaleHairNames[idx]
			},
			func() bool { return a.lobbyAppearance.Get().HairStyle == idx },
			func() { updateAp(func(ap *protocol.Appearance) { ap.HairStyle = idx }) },
		)
	}

	eyeStyleBtns := make([]core.Node, 4)
	for i := range 4 {
		idx := uint8(i)
		eyeStyleBtns[i] = pillBtn(
			fmt.Sprintf("cust-eyestyle-%d", i),
			func() string { return toonchar.EyeStyleNames[idx] },
			func() bool { return a.lobbyAppearance.Get().EyeStyle == idx },
			func() { updateAp(func(ap *protocol.Appearance) { ap.EyeStyle = idx }) },
		)
	}

	return core.View{
		TestID: "customize-panel",
		Style: core.Style{
			Width:        core.Pt(330),
			Background:   aeHudDark,
			BorderWidth:  1,
			BorderColor:  aeHudGoldBorder,
			CornerRadius: 16,
			Padding:      core.All(16),
			Gap:          9,
		},
		Children: []core.Node{
			// Header & quick actions
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{
						Content: "角色捏脸 · 拖拽旋转预览",
						Style:   core.Style{Color: aeIvory, FontSize: 14, FontWeight: core.FontWeightBold},
					},
					base.Button{
						TestID: "customize-close",
						OnPress: func(core.PressEvent) {
							a.lobbyCustomizeOpen.Set(false)
							a.lobbyCloseup.Set(false)
						},
						Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(4, 12)},
						Children: []core.Node{
							core.Text{Content: "完成捏脸", Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
			// Camera closeup / randomize / reset bar
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 6},
				Children: []core.Node{
					pillBtn(
						"customize-cam-toggle",
						func() string {
							if a.lobbyCloseup.Get() {
								return "切回全身"
							}
							return "面部特写"
						},
						func() bool { return a.lobbyCloseup.Get() },
						func() { a.lobbyCloseup.Set(!a.lobbyCloseup.Get()) },
					),
					pillBtn(
						"customize-random",
						func() string { return "随机捏脸" },
						func() bool { return false },
						func() {
							a.lobbyAppearance.Set(protocol.Appearance{
								HairStyle:   uint8(rand.IntN(4)),
								HairColor:   uint8(rand.IntN(8)),
								EyeColor:    uint8(rand.IntN(8)),
								EyeStyle:    uint8(rand.IntN(4)),
								EyeSize:     uint8(rand.IntN(5)),
								SkinTone:    uint8(rand.IntN(4)),
								OutfitColor: outfitChoices[rand.IntN(len(outfitChoices))].id,
								BodyScale:   uint8(1 + rand.IntN(3)),
							})
						},
					),
					pillBtn(
						"customize-reset",
						func() string { return "重置默认" },
						func() bool { return false },
						func() {
							a.lobbyAppearance.Set(protocol.DefaultAppearance(a.lobbyClass.Get()))
						},
					),
				},
			},
			sectionTitle("发型"),
			core.View{Style: core.Style{Direction: core.Row, Gap: 5}, Children: hairBtns},
			sectionTitle("发色"),
			swatchRow("cust-haircol", hairColors, func() uint8 { return a.lobbyAppearance.Get().HairColor }, func(v uint8) {
				updateAp(func(ap *protocol.Appearance) { ap.HairColor = v })
			}),
			sectionTitle("瞳色"),
			swatchRow("cust-eyecol", eyeColors, func() uint8 { return a.lobbyAppearance.Get().EyeColor }, func(v uint8) {
				updateAp(func(ap *protocol.Appearance) { ap.EyeColor = v })
			}),
			sectionTitle("眼型"),
			core.View{Style: core.Style{Direction: core.Row, Gap: 5}, Children: eyeStyleBtns},
			sectionTitle("肤色"),
			swatchRow("cust-skin", skinColors, func() uint8 { return a.lobbyAppearance.Get().SkinTone }, func(v uint8) {
				updateAp(func(ap *protocol.Appearance) { ap.SkinTone = v })
			}),
			sectionTitle("时装配色"),
			core.View{Style: core.Style{Direction: core.Row, Gap: 5, Wrap: core.Wrap}, Children: outfitBtns},
			// Fine-tuning sliders: Eye Size & Body Height
			core.View{
				Style: core.Style{
					Background:   core.RGBA(0x1e293b, 0.70),
					CornerRadius: 9,
					Padding:      core.Symmetric(8, 10),
					Gap:          6,
				},
				Children: []core.Node{
					stepControl(
						"眼眸大小", "cust-eyesize-dec", "cust-eyesize-inc",
						func() string {
							pct := 86 + int(a.lobbyAppearance.Get().EyeSize)*7
							return fmt.Sprintf("%d%%", pct)
						},
						func() {
							updateAp(func(ap *protocol.Appearance) {
								if ap.EyeSize > 0 {
									ap.EyeSize--
								}
							})
						},
						func() {
							updateAp(func(ap *protocol.Appearance) {
								if ap.EyeSize < 4 {
									ap.EyeSize++
								}
							})
						},
					),
					stepControl(
						"身高比例", "cust-height-dec", "cust-height-inc",
						func() string {
							pct := 92 + int(a.lobbyAppearance.Get().BodyScale)*4
							return fmt.Sprintf("%d%%", pct)
						},
						func() {
							updateAp(func(ap *protocol.Appearance) {
								if ap.BodyScale > 0 {
									ap.BodyScale--
								}
							})
						},
						func() {
							updateAp(func(ap *protocol.Appearance) {
								if ap.BodyScale < 4 {
									ap.BodyScale++
								}
							})
						},
					),
				},
			},
			// Direct action row so players can finish customization and enter immediately.
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8, Padding: core.Edges{Top: 4}},
				Children: []core.Node{
					base.Button{
						TestID:  "customize-done",
						OnPress: func(core.PressEvent) { a.lobbyCustomizeOpen.Set(false) },
						Style: core.Style{
							Height:         core.Pt(38),
							Background:     core.RGBA(0x0e152c, 0.72),
							BorderWidth:    1,
							BorderColor:    aeHudGoldBorder,
							CornerRadius:   999,
							Padding:        core.Symmetric(0, 14),
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{
							core.Text{Content: "返回", Style: core.Style{Color: aeSoft, FontSize: 12.5, FontWeight: core.FontWeightBold}},
						},
					},
					base.Button{
						TestID: "lobby-enter-hub",
						OnPress: func(core.PressEvent) {
							a.lobbyCustomizeOpen.Set(false)
							if a.opts.startAtLauncher {
								a.beginWorldLoading(true)
							} else {
								a.connect(true)
							}
						},
						Style: core.Style{
							FlexGrow:       1,
							Height:         core.Pt(38),
							Background:     aeGold,
							CornerRadius:   999,
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{
							core.Text{Content: "创 建 角 色", Style: core.Style{Color: aeGoldBtnText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}
}
