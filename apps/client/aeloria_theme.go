package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Exact visual tokens from the user's Aeloria v3 design mockup.
var (
	aeCreamBg       = core.RGB(0xefe8da)
	aeCreamCard     = core.RGB(0xfffdf8)
	aeCreamAlt      = core.RGB(0xe6ddcb)
	aeCreamPillBg   = core.RGB(0xe2d8c4)
	aeCreamSelBg    = core.RGB(0xf8e9c4)
	aeCreamBorder   = core.RGB(0xe0d3b6)
	aeCreamInputBdr = core.RGB(0xd8cbae)
	aeCreamFrame    = core.RGB(0xd6c192)
	aeGold          = core.RGB(0xf2c14e)
	aeGoldText      = core.RGB(0xf3d48a)
	aeGoldBorder    = core.RGB(0xc9a24b)
	aeGoldDarkText  = core.RGB(0x7a5414)
	aeGoldBtnText   = core.RGB(0x3a2a0c)
	aeNavy          = core.RGB(0x3b4255)
	aeNavyDark      = core.RGB(0x2a3150)
	aeNavyIvory     = core.RGB(0xfff1c9)
	aeTextMutedOnCr = core.RGB(0x5c6378)
	aeTextSubOnCr   = core.RGB(0x6b7186)
	aeHudDark       = core.RGBA(0x0e152c, 0.84)
	aeHudDarkLite   = core.RGBA(0x0e152c, 0.66)
	aeHudGoldBorder = core.RGBA(0xf3d48a, 0.38)
	aeHudGoldStrong = core.RGBA(0xf3d48a, 0.55)
	aeIvory         = core.RGB(0xfff6e3)
	aeSoft          = core.RGB(0xdce3f2)
	aeMuted         = core.RGB(0xaeb9d3)
	aeViolet        = core.RGB(0xc3a2f7)
	aeGreen         = core.RGB(0x5bd18b)
	aeBlue          = core.RGB(0x5fb8f0)
	aeRed           = core.RGB(0xd9534f)
	aeCoral         = core.RGB(0xff9b96)
	aeWhite         = core.RGB(0xffffff)
	aeToggleOff     = core.RGB(0xcfc6b2)
	aeScrim         = core.RGBA(0x0e152c, 0.72)
	aeErrorText     = core.RGB(0xb4232a)
	aeSuccessText   = core.RGB(0x15803d)
	aeOnline        = core.RGB(0x2f9e5b)
	aeOffline       = core.RGB(0x9aa0b2)
	aeDotIdle       = core.RGB(0xd8cbb0)
	aeCreamGlass    = core.RGBA(0xefe8da, 0.96)
	aeChoiceSel     = core.RGBA(0x1e40af, 0.90)
	aeDialogBg      = core.RGBA(0x0b1230, 0.84)
	aeHudGoldFaint  = core.RGBA(0xf3d48a, 0.22)
	aeGoldWash      = core.RGBA(0xf2c14e, 0.16)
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
	var tabNodes []core.Node
	for _, tb := range tabs {
		spec := tb
		tabNodes = append(tabNodes, base.Button{
			TestID:  spec.testID,
			OnPress: func(core.PressEvent) { spec.onTap() },
			StyleFunc: func() core.Style {
				bg := core.RGBA(0x000000, 0)
				if spec.active() {
					bg = aeNavy
				}
				return core.Style{
					Background:   bg,
					CornerRadius: 999,
					Padding:      core.Symmetric(6, 15),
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
						col := aeTextMutedOnCr
						wt := core.FontWeightMedium
						if spec.active() {
							col = aeNavyIvory
							wt = core.FontWeightBold
						}
						return core.Style{Color: col, FontSize: 12.5, FontWeight: wt}
					},
				},
			},
		})
	}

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
			BorderColor:  core.RGBA(0xc9a24b, 0.65),
			CornerRadius: 18,
			Padding:      core.All(8),
		}),
		Content: func(handle base.FloatingWindowHandle) core.Node {
			headerRight := make([]core.Node, 0, 2)
			if len(tabNodes) > 0 {
				headerRight = append(headerRight, core.View{
					Style: core.Style{
						Direction:    core.Row,
						Wrap:         core.Wrap,
						FlexShrink:   core.Shrink(1),
						Background:   aeCreamPillBg,
						CornerRadius: 999,
						Padding:      core.All(3),
						Gap:          4,
					},
					Children: tabNodes,
				})
			}
			headerRight = append(headerRight, base.Button{
				TestID:  closeID,
				OnPress: func(core.PressEvent) { onClose() },
				Style: core.Style{
					Width:          core.Pt(34),
					Height:         core.Pt(34),
					CornerRadius:   17,
					Background:     aeNavy,
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{Content: "×", Style: core.Style{Color: aeNavyIvory, FontSize: 17, FontWeight: core.FontWeightBold}},
				},
			})

			return core.View{
				// Inner .frame gold line (inset 8px from cream outer shell)
				Style: core.Style{
					BorderWidth:  1,
					BorderColor:  aeCreamFrame,
					CornerRadius: 12,
					Padding:      core.Symmetric(16, 20),
					Gap:          12,
				},
				Children: []core.Node{
					core.View{
						TestID:        titlebarID,
						PanActivation: handle.PanActivation,
						OnPan:         handle.OnPan,
						Style:         core.Style{Direction: core.Row, Wrap: core.Wrap, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 12},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         core.Style{Gap: 2, FlexShrink: core.Shrink(1)},
								Children: []core.Node{
									core.Text{ContentFunc: titleFunc, Style: core.Style{Color: aeNavy, FontSize: 21, FontWeight: core.FontWeightBold}},
									core.Text{
										ContentFunc: subFunc,
										Style:       core.Style{Color: aeTextSubOnCr, FontSize: 11.5},
									},
								},
							},
							core.View{
								Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, FlexShrink: core.Shrink(1), Gap: 10},
								Children: headerRight,
							},
						},
					},
					panelScrollBody(w-creamPanelChrome, body),
				},
			}
		},
	}
}

// creamPanelChrome is the horizontal space the cream panel's borders and paddings take from its width: the outer shell (1.2 border, 8 padding) and the gold inner frame (1 border, 20 padding) on both sides.
const creamPanelChrome core.Points = 2 * (1.2 + 8 + 1 + 20)

// panelFitStyle caps a floating panel's frame at its viewport, so a panel designed for a desktop window never runs off a phone screen (360x640 dp); content that no longer fits scrolls inside panelScrollBody instead of being clipped.
func panelFitStyle(s core.Style) core.Style {
	s.MaxWidth = core.Pct(100)
	s.MaxHeight = core.Pct(100)
	return s
}

// fitPanelWindow makes a floating panel window phone-safe: its frame is capped at the viewport (panelFitStyle) and its content, contentW points wide by design, scrolls inside it (panelScrollBody).
func fitPanelWindow(contentW core.Points, w base.FloatingWindow) base.FloatingWindow {
	w.Style = panelFitStyle(w.Style)
	if content := w.Content; content != nil {
		w.Content = func(h base.FloatingWindowHandle) core.Node { return panelScrollBody(contentW, content(h)) }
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
		CornerRadius: 12,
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
			BorderColor:  core.RGBA(0xf2c14e, 0.45),
			CornerRadius: 999,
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
			CornerRadius: 999,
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
			BorderColor:  core.RGB(0xcdbf9f),
			CornerRadius: 999,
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
		return core.RGB(0xa85f1c)
	case "史诗":
		return core.RGB(0x6a46a6)
	case "稀有":
		return core.RGB(0x2f66a0)
	case "优秀":
		return core.RGB(0x3f7d54)
	default:
		return core.RGB(0x5f6577)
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
