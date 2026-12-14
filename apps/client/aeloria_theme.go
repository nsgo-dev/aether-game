package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Porcelain surfaces, deep water headers and sea-glass selection states.
var (
	aeCreamBg       = core.RGB(0xecf2ef)
	aeCreamCard     = core.RGB(0xfffffb)
	aeCreamAlt      = core.RGB(0xdee9e6)
	aeCreamPillBg   = core.RGB(0xd5e4df)
	aeCreamSelBg    = core.RGB(0xc9eee5)
	aeCreamBorder   = core.RGB(0xc7d8d5)
	aeCreamInputBdr = core.RGB(0xa3bfba)
	aeCreamFrame    = core.RGB(0x86aaa6)
	aeGold          = core.RGB(0xf0c782)
	aeGoldText      = core.RGB(0xf8d998)
	aeGoldBorder    = core.RGB(0xb48a50)
	aeGoldDarkText  = core.RGB(0x785016)
	aeGoldBtnText   = core.RGB(0x342810)
	aeNavy          = core.RGB(0x173d47)
	aeNavyDark      = core.RGB(0x102d3c)
	aeNavyIvory     = core.RGB(0xe2f9f3)
	aeTextMutedOnCr = core.RGB(0x455e67)
	aeTextSubOnCr   = core.RGB(0x506971)
	aeHudDark       = core.RGBA(0x071e2b, 0.89)
	aeHudDarkLite   = core.RGBA(0x071e2b, 0.66)
	aeHudGoldBorder = core.RGBA(0xa2d5d3, 0.38)
	aeHudGoldStrong = core.RGBA(0xa2d5d3, 0.55)
	aeIvory         = core.RGB(0xf4f7ef)
	aeSoft          = core.RGB(0xdce9ed)
	aeMuted         = core.RGB(0xa6c6cb)
	aeViolet        = core.RGB(0xb0b7ec)
	aeGreen         = core.RGB(0x53ceb2)
	aeBlue          = core.RGB(0x64bfea)
	aeRed           = core.RGB(0xd9534f)
	aeCoral         = core.RGB(0xff9b96)
	aeWhite         = core.RGB(0xffffff)
	aeToggleOff     = core.RGB(0xafc1c0)
	aeScrim         = core.RGBA(0x071e2b, 0.72)
	aeErrorText     = core.RGB(0xb4232a)
	aeSuccessText   = core.RGB(0x15803d)
	aeOnline        = core.RGB(0x2f9e5b)
	aeOffline       = core.RGB(0x9aa0b2)
	aeDotIdle       = core.RGB(0x9dbdb9)
	aeCreamGlass    = core.RGBA(0xecf2ef, 0.96)
	aeChoiceSel     = core.RGBA(0x176a72, 0.90)
	aeDialogBg      = core.RGBA(0x071e2b, 0.89)
	aeHudGoldFaint  = core.RGBA(0xa2d5d3, 0.22)
	aeGoldWash      = core.RGBA(0xf0c782, 0.16)
)

// The shared color scale every panel, tab and HUD file draws from: panels name a token (optionally faded with Color.Faded for a translucent wash) and never write a hex literal, which TestPanelFilesTakeColorsFromTheTheme enforces. Hue scales run from 50 (palest wash) to 950 (deepest ink).
var (
	aeBlack = core.RGB(0x000000)

	// Slate: neutral text, dividers and dark glass.
	aeSlate50  = core.RGB(0xf8fafc)
	aeSlate100 = core.RGB(0xf1f5f9)
	aeSlate200 = core.RGB(0xe2e8f0)
	aeSlate300 = core.RGB(0xcbd5e1)
	aeSlate400 = core.RGB(0x94a3b8)
	aeSlate500 = core.RGB(0x64748b)
	aeSlate600 = core.RGB(0x475569)
	aeSlate700 = core.RGB(0x334155)
	aeSlate800 = core.RGB(0x1e293b)
	aeSlate900 = core.RGB(0x0f172a)

	// Red: danger, health, hostile.
	aeRed50  = core.RGB(0xfef2f2)
	aeRed100 = core.RGB(0xfee2e2)
	aeRed300 = core.RGB(0xfca5a5)
	aeRed400 = core.RGB(0xf87171)
	aeRed500 = core.RGB(0xef4444)
	aeRed600 = core.RGB(0xdc2626)
	aeRed700 = core.RGB(0xb91c1c)
	aeRed800 = core.RGB(0x991b1b)

	// Rose and pink: festival and social accents.
	aeRose100 = core.RGB(0xffe4e6)
	aeRose800 = core.RGB(0x9f1239)
	aePink100 = core.RGB(0xfce7f3)
	aePink800 = core.RGB(0x9d174d)

	// Orange.
	aeOrange400 = core.RGB(0xfb923c)
	aeOrange500 = core.RGB(0xf97316)
	aeOrange700 = core.RGB(0xc2410c)

	// Amber: warnings, gold rewards, legendary.
	aeAmber50  = core.RGB(0xfffbeb)
	aeAmber100 = core.RGB(0xfef3c7)
	aeAmber200 = core.RGB(0xfde68a)
	aeAmber300 = core.RGB(0xfcd34d)
	aeAmber400 = core.RGB(0xfbbf24)
	aeAmber500 = core.RGB(0xf59e0b)
	aeAmber600 = core.RGB(0xd97706)
	aeAmber700 = core.RGB(0xb45309)
	aeAmber800 = core.RGB(0x92400e)

	// Yellow.
	aeYellow50  = core.RGB(0xfefce8)
	aeYellow200 = core.RGB(0xfef08a)
	aeYellow300 = core.RGB(0xfde047)
	aeYellow400 = core.RGB(0xfacc15)
	aeYellow500 = core.RGB(0xeab308)

	// Green: success, healing, completed.
	aeGreen50  = core.RGB(0xf0fdf4)
	aeGreen100 = core.RGB(0xdcfce7)
	aeGreen300 = core.RGB(0x86efac)
	aeGreen400 = core.RGB(0x4ade80)
	aeGreen500 = core.RGB(0x22c55e)
	aeGreen600 = core.RGB(0x16a34a)
	aeGreen700 = core.RGB(0x15803d)
	aeGreen800 = core.RGB(0x166534)
	aeGreen900 = core.RGB(0x14532d)

	// Emerald and teal: nature, gathering, uncommon.
	aeEmerald100 = core.RGB(0xd1fae5)
	aeEmerald400 = core.RGB(0x34d399)
	aeEmerald600 = core.RGB(0x059669)
	aeEmerald700 = core.RGB(0x047857)
	aeEmerald800 = core.RGB(0x065f46)
	aeTeal50     = core.RGB(0xf0fdfa)
	aeTeal500    = core.RGB(0x14b8a6)
	aeTeal600    = core.RGB(0x0d9488)
	aeTeal700    = core.RGB(0x0f766e)

	// Cyan and sky: information, mana, frost.
	aeCyan50  = core.RGB(0xecfeff)
	aeCyan300 = core.RGB(0x67e8f9)
	aeCyan600 = core.RGB(0x0891b2)
	aeCyan800 = core.RGB(0x155e75)
	aeSky50   = core.RGB(0xf0f9ff)
	aeSky100  = core.RGB(0xe0f2fe)
	aeSky300  = core.RGB(0x7dd3fc)
	aeSky400  = core.RGB(0x38bdf8)
	aeSky500  = core.RGB(0x0ea5e9)
	aeSky600  = core.RGB(0x0284c7)
	aeSky700  = core.RGB(0x0369a1)
	aeSky800  = core.RGB(0x075985)

	// Blue: rare, links, selection.
	aeBlue300 = core.RGB(0x93c5fd)
	aeBlue500 = core.RGB(0x3b82f6)
	aeBlue600 = core.RGB(0x2563eb)
	aeBlue700 = core.RGB(0x1d4ed8)

	// Violet and purple: epic, arcane, seasons.
	aeViolet50  = core.RGB(0xf5f3ff)
	aeViolet100 = core.RGB(0xede9fe)
	aeViolet300 = core.RGB(0xc4b5fd)
	aeViolet500 = core.RGB(0x8b5cf6)
	aeViolet600 = core.RGB(0x7c3aed)
	aeViolet700 = core.RGB(0x6d28d9)
	aeViolet800 = core.RGB(0x5b21b6)
	aeViolet900 = core.RGB(0x4c1d95)
	aeViolet950 = core.RGB(0x2e1065)
	aePurple100 = core.RGB(0xf3e8ff)
	aePurple400 = core.RGB(0xc084fc)
	aePurple500 = core.RGB(0xa855f7)
	aePurple600 = core.RGB(0x9333ea)
	aePurple700 = core.RGB(0x7e22ce)
	aePurple800 = core.RGB(0x6b21a8)

	// Aeloria signature tones: night inks for dark glass, parchment creams, and the gold, frost and twilight accents of the art direction.
	aeVoidInk       = core.RGB(0x05040a)
	aeVoidInkDeep   = core.RGB(0x06040c)
	aeVoidPlum      = core.RGB(0x0a0812)
	aeNightInk      = core.RGB(0x080c1e)
	aeNightNavy     = core.RGB(0x0a1024)
	aeNightSlate    = core.RGB(0x0b0e1a)
	aeHudInk        = core.RGB(0x0e152c)
	aeMidnight      = core.RGB(0x162040)
	aeDuskPlum      = core.RGB(0x1e1b2e)
	aeDeepSea       = core.RGB(0x102737)
	aeTideBlue      = core.RGB(0x1f5a86)
	aeTwilight      = core.RGB(0x352b52)
	aeTwilightDeep  = core.RGB(0x3a2a5c)
	aeAmethyst      = core.RGB(0x6e54b5)
	aeLavender      = core.RGB(0x8e74c8)
	aeLilac         = core.RGB(0xb48cf2)
	aeSkyMist       = core.RGB(0x5da0de)
	aeFrostBlue     = core.RGB(0x7fb8e8)
	aeIceGlow       = core.RGB(0x9be6f2)
	aeIceMist       = core.RGB(0xbff2f8)
	aeSeaGreen      = core.RGB(0x2e8b57)
	aeFernGreen     = core.RGB(0x2f7d4f)
	aeMossGreen     = core.RGB(0x2f855a)
	aeBronzeDark    = core.RGB(0x523914)
	aeLeather       = core.RGB(0xb8a070)
	aeOchre         = core.RGB(0x9a5b00)
	aeGoldLeaf      = core.RGB(0xd4a94d)
	aeGoldBright    = core.RGB(0xf4c45d)
	aeCreamLine     = core.RGB(0xcdbf9f)
	aeParchment     = core.RGB(0xfdf7e7)
	aeParchmentWarm = core.RGB(0xfef7e4)
	aeLemonCream    = core.RGB(0xfef9c7)
	aeIvoryCream    = core.RGB(0xfef9e7)
	aeCreamSun      = core.RGB(0xfff7e2)
)

// Semantic roles over the scale, for new UI: status messages, resource bars, item rarity on cream cards and the controller focus highlight.
var (
	aeStatusSuccess = aeGreen700
	aeStatusWarning = aeAmber700
	aeStatusDanger  = aeRed700
	aeStatusInfo    = aeSky700

	aeResourceHealth = aeRed600
	aeResourceMana   = aeBlue600
	aeResourceXP     = aeViolet600

	aeRarityLegendary = core.RGB(0xa85f1c)
	aeRarityEpic      = core.RGB(0x6a46a6)
	aeRarityRare      = core.RGB(0x2f66a0)
	aeRarityUncommon  = core.RGB(0x3f7d54)
	aeRarityCommon    = core.RGB(0x5f6577)

	aeFocusRing = aeGold
	aeFocusGlow = aeGold.Faded(0.18)
)

type creamTabSpec struct {
	testID    string
	label     string
	labelFunc func() string // reactive label (localized tabs); overrides label when set
	active    func() bool
	onTap     func()
}

// creamPanelWindow renders the signature Aeloria .cream (#EFE8DA) floating panel with inner gold .frame (#D6C192), serif title/subtitle, #E2D8C4 pill tabs, and circular #3B4255 close button.
func (a *clientApp) creamPanelWindow(
	id, testID, titlebarID, closeID string,
	title string,
	subFunc func() string,
	tabs []creamTabSpec,
	w, h core.Points,
	initialOffset core.Point,
	onClose func(),
	body core.Node,
) core.Node {
	return a.creamPanelWindowFunc(id, testID, titlebarID, closeID, func() string { return title }, subFunc, tabs, w, h, initialOffset, onClose, body)
}

// creamPanelWindowFunc is creamPanelWindow with a reactive title, so a localized title follows a runtime language switch.
func (a *clientApp) creamPanelWindowFunc(
	id, testID, titlebarID, closeID string,
	titleFunc func() string,
	subFunc func() string,
	tabs []creamTabSpec,
	w, h core.Points,
	initialOffset core.Point,
	onClose func(),
	body core.Node,
) core.Node {
	// The controller's focus starts on the first tab, or on the close button of a panel without tabs.
	var tabNodes []core.Node
	var closeEntry *core.Ref
	if len(tabs) == 0 {
		closeEntry = a.pad.entry(id)
	}
	for i, tb := range tabs {
		spec := tb
		var ref *core.Ref
		if i == 0 {
			ref = a.pad.entry(id)
		}
		tabNodes = append(tabNodes, base.Button{
			TestID:  spec.testID,
			Ref:     ref,
			OnPress: func(core.PressEvent) { spec.onTap() },
			StyleFunc: func() core.Style {
				bg := aeBlack.Faded(0)
				if spec.active() {
					bg = aeFoam
				}
				return core.Style{
					Background:   bg,
					CornerRadius: 5,
					Padding:      core.Symmetric(7, 12),
				}
			},
			Children: []core.Node{
				core.Text{
					TestID: spec.testID + "-label",
					ContentFunc: func() string {
						if spec.labelFunc != nil {
							return spec.labelFunc()
						}
						return spec.label
					},
					StyleFunc: func() core.Style {
						col := aeSoft
						wt := core.FontWeightMedium
						if spec.active() {
							col = aeInk
							wt = core.FontWeightBold
						}
						return core.Style{Color: col, FontSize: 12.5, FontWeight: wt}
					},
				},
			},
		})
	}

	// The window's controller focus scope, and its tabs for LB / RB (gamepad_focus.go).
	scope := a.pad.scope(id)
	a.pad.tabs[id] = tabs

	return base.FloatingWindow{
		ID:            id,
		TestID:        testID,
		Stack:         a.winStack,
		OnClose:       onClose,
		InitialOffset: initialOffset,
		DefaultSize:   core.Size{Width: w, Height: h},
		Style: panelFitStyle(core.Style{
			Width:        core.Pt(w),
			Background:   aeCreamBg,
			BorderWidth:  1.2,
			BorderColor:  aeCreamFrame,
			CornerRadius: 10, Overflow: core.Hidden,
		}),
		Content: func(handle base.FloatingWindowHandle) core.Node {
			headerRight := make([]core.Node, 0, 2)
			if len(tabNodes) > 0 {
				headerRight = append(headerRight, core.View{
					Style: core.Style{
						Direction:    core.Row,
						Wrap:         core.Wrap,
						FlexShrink:   core.Shrink(1),
						Background:   aeInk.Faded(.38),
						CornerRadius: 5,
						Padding:      core.All(3),
						Gap:          4,
					},
					Children: tabNodes,
				})
			}
			headerRight = append(headerRight, base.Button{
				TestID:  closeID,
				Ref:     closeEntry,
				OnPress: func(core.PressEvent) { onClose() },
				Style: core.Style{
					Width:          core.Pt(34),
					Height:         core.Pt(34),
					CornerRadius:   5,
					Background:     aeFoam.Faded(.14),
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{Content: "×", Style: core.Style{Color: aeNavyIvory, FontSize: 17, FontWeight: core.FontWeightBold}},
				},
			})

			return core.View{
				Ref:   scope,
				Style: core.Style{Padding: core.Edges{Bottom: 18}, Gap: 16},
				Children: []core.Node{
					core.View{
						TestID:        titlebarID,
						PanActivation: handle.PanActivation,
						OnPan:         handle.OnPan,
						Style:         core.Style{Direction: core.Row, Wrap: core.Wrap, Background: aeInk, Gradients: []core.Gradient{core.LinearGradient(90, aeInk, aeDeepSea)}, Padding: core.Symmetric(14, 20), JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 12},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Gap: 2, FlexShrink: core.Shrink(1)},
								Children: []core.Node{
									core.Text{TestID: titlebarID + "-title", ContentFunc: titleFunc, Style: core.Style{Color: aePaper, FontFamily: aeDisplayFace, LetterSpacing: 1, FontSize: 21, FontWeight: core.FontWeightBold}},
									core.Text{
										ContentFunc: subFunc,
										Style:       core.Style{Color: aeFoam, FontSize: 11.5},
									},
								},
							},
							core.View{
								Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, FlexShrink: core.Shrink(1), Gap: 10},
								Children: headerRight,
							},
						},
					},
					core.View{Style: core.Style{Padding: core.Symmetric(0, panelInset), FlexShrink: core.Shrink(1)}, Children: []core.Node{panelScrollBody(w-creamPanelChrome, body)}},
				},
			}
		},
	}
}

const panelInset core.Points = 24
const creamPanelChrome core.Points = 2 * (1.2 + panelInset)

// panelFitStyle caps a floating panel's frame at its viewport, so a panel designed for a desktop window never runs off a phone screen (360x640 dp); content that no longer fits scrolls inside panelScrollBody instead of being clipped.
func panelFitStyle(s core.Style) core.Style {
	s.MaxWidth = core.Pct(100)
	s.MaxHeight = core.Pct(100)
	return s
}

// fitPanelWindow makes a floating panel window phone-safe: its frame is capped at the viewport (panelFitStyle) and its content, contentW points wide by design, scrolls inside it (panelScrollBody). The content carries the window's controller focus scope (padUI.scope under w.ID).
func (a *clientApp) fitPanelWindow(contentW core.Points, w base.FloatingWindow) base.FloatingWindow {
	w.Style = panelFitStyle(w.Style)
	if content := w.Content; content != nil {
		scope := a.pad.scope(w.ID)
		w.Content = func(h base.FloatingWindowHandle) core.Node {
			// An auto-sized wrapper shrinks with the scroll view inside it, so the scope keeps the body's phone-safe layout.
			return core.View{Ref: scope, Children: []core.Node{panelScrollBody(contentW, content(h))}}
		}
	}
	return w
}

// panelScrollBody holds a panel's body at its designed width contentW inside a vertical scroll view and a horizontal one. Where the panel has room (desktop) both are exactly the content's size and never move; on a narrow or short viewport (panelFitStyle) the body scrolls on either axis rather than being clipped.
func panelScrollBody(contentW core.Points, body core.Node) core.Node {
	return core.Scroll{
		TestID: "panel-scroll",
		Children: []core.Node{
			core.Scroll{
				Horizontal: true,
				Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(contentW)}, Children: []core.Node{body}},
				},
			},
		},
	}
}

func creamCardStyle(pad core.Edges, gap core.Points) core.Style {
	return core.Style{
		Background:   aeCreamCard,
		BorderWidth:  1,
		BorderColor:  aeCreamBorder,
		CornerRadius: 6,
		Padding:      pad,
		Gap:          gap,
	}
}

func navyPillBtn(testID, label string, onPress func()) core.Node {
	return base.Button{
		TestID:  testID,
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   aeNavy,
			BorderWidth:  1,
			BorderColor:  aeGold.Faded(0.45),
			CornerRadius: 6,
			Padding:      core.Symmetric(8, 18),
			AlignItems:   core.AlignCenter,
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{Color: aeNavyIvory, FontSize: 12.5, FontWeight: core.FontWeightBold}},
		},
	}
}

func goldPillBtn(testID, label string, onPress func()) core.Node {
	return base.Button{
		TestID:  testID,
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   aeGold,
			CornerRadius: 6,
			Padding:      core.Symmetric(9, 20),
			AlignItems:   core.AlignCenter,
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{Color: aeGoldBtnText, FontSize: 13, FontWeight: core.FontWeightBold}},
		},
	}
}

func creamLinePillBtn(testID, label string, onPress func()) core.Node {
	return base.Button{
		TestID:  testID,
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Background:   aeCreamCard,
			BorderWidth:  1,
			BorderColor:  aeCreamLine,
			CornerRadius: 6,
			Padding:      core.Symmetric(8, 16),
			AlignItems:   core.AlignCenter,
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightSemibold}},
		},
	}
}

func creamRarityColor(rar string) core.Color {
	// Colorblind palettes replace the cream-tuned defaults with the palette's tier colors.
	if pal := activeRenderSettings().Palette; pal != paletteDefault {
		tier := rarityCommon
		switch rar {
		case "传说":
			tier = rarityLegendary
		case "史诗":
			tier = rarityEpic
		case "稀有":
			tier = rarityRare
		case "优秀":
			tier = rarityUncommon
		}
		return (a11yParams{Palette: pal}).rarityColor(tier)
	}
	switch rar {
	case "传说":
		return aeRarityLegendary
	case "史诗":
		return aeRarityEpic
	case "稀有":
		return aeRarityRare
	case "优秀":
		return aeRarityUncommon
	default:
		return aeRarityCommon
	}
}

func creamPillBadge(txt string, bg, fg core.Color) core.Node {
	return core.View{
		Style: core.Style{
			Background:   bg,
			CornerRadius: 999,
			Padding:      core.Symmetric(2, 9),
		},
		Children: []core.Node{
			core.Text{Content: txt, Style: core.Style{Color: fg, FontSize: 11, FontWeight: core.FontWeightBold}},
		},
	}
}

func fmtGoldText(gold int) string {
	return fmt.Sprintf("%d 金", gold)
}

// The dawn painting, the map and the in-world compass share this palette.
var (
	aeInk   = core.RGB(0x09202e)
	aeFoam  = core.RGB(0xbbede5)
	aeBrass = core.RGB(0xf8d998)
	aePaper = core.RGB(0xfff6dc)
)

const aeDisplayFace = "Songti SC, STSong, SimSun, Georgia, serif"

func aeGlyph(svg *core.SVG, size core.Points, c core.Color) core.Node {
	return core.Icon{SVG: svg, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), Color: c}}
}

func aeFill() core.Style {
	return core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0)}
}

func aeShade(angle float32, stops ...core.Color) core.Node {
	s := aeFill()
	s.Gradients = []core.Gradient{core.LinearGradient(angle, stops...)}
	return core.View{Style: s, PointerEvents: core.PointerEventsNone}
}

func aeKicker(label string) core.Node {
	return core.Text{Content: label, Style: core.Style{FontSize: 11, LetterSpacing: 3, FontWeight: core.FontWeightSemibold, Color: aeBrass}}
}

func aeDisplay(label string, size core.Points) core.Node {
	return core.Text{Content: label, Style: core.Style{FontFamily: aeDisplayFace, FontSize: size, FontWeight: core.FontWeightBold, Color: aePaper, LetterSpacing: 2}}
}

func aeAction(id string, title func() string, icon *core.SVG, press func()) base.Button {
	return base.Button{TestID: id, OnPress: func(core.PressEvent) { press() }, LabelFunc: title,
		Style: core.Style{Height: core.Pt(52), Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Padding: core.Symmetric(0, 20),
			Background: aeBrass, BorderColor: aePaper, BorderWidth: 1, CornerRadius: 5,
			Hover: &core.Style{Background: aePaper}, Active: &core.Style{Background: aeGold},
			Disabled:     &core.Style{Background: aeSlate300, BorderColor: aeSlate400},
			FocusVisible: &core.Style{OutlineWidth: 2, OutlineOffset: 3, OutlineColor: aeFoam}},
		Children: []core.Node{core.Text{ContentFunc: title, Style: core.Style{FontSize: 17, FontWeight: core.FontWeightBold, LetterSpacing: 2, Color: aeDeepSea}}, aeGlyph(icon, 21, aeDeepSea)}}
}

func aeTextButton(id, label string, icon *core.SVG, press func()) base.Button {
	return base.Button{TestID: id, Label: label, OnPress: func(core.PressEvent) { press() },
		Style: core.Style{Direction: core.Row, Gap: 8, Height: core.Pt(42), AlignItems: core.AlignCenter, Padding: core.Symmetric(0, 9), CornerRadius: 5,
			Hover: &core.Style{Background: aeWhite.Faded(.12)}, Active: &core.Style{Background: aeWhite.Faded(.22)},
			FocusVisible: &core.Style{OutlineColor: aeFoam, OutlineWidth: 2}},
		Children: []core.Node{aeGlyph(icon, 17, aeBrass), core.Text{Content: label, Style: core.Style{Color: aePaper, FontSize: 14, FontWeight: core.FontWeightSemibold}}}}
}
