package main

import (
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// layoutHUD keeps gameplay controls and status readouts mounted independently
// of transient windows. The compact layout moves the two side columns into a
// scrollable drawer so there is a clear area for steering the character.
func (a *clientApp) layoutHUD(cx *core.Scope, compactMode *core.Signal[bool], center core.View, player, target, notices, radar, chat, actions, skills, dock core.Node, overlays []core.Node) core.Node {
	size := core.NewSignal(cx, a.activeViewport())
	// Breakpoints use logical points after applying the player's UI scale.
	scale := func() float32 {
		v := size.Get()
		return min(a.a11yParams().UIScale, float32(v.Width)/352, float32(v.Height)/340)
	}
	viewport := func() core.Size {
		v := size.Get()
		s := core.Points(scale())
		return core.Size{Width: v.Width / s, Height: v.Height / s}
	}
	compact := func() bool {
		v := viewport()
		return v.Width < 1120 || v.Height < 600
	}
	cx.Effect(func() {
		compactMode.Set(compact())
		if !compact() {
			a.hudDrawer.Set(false)
		}
	})
	overlays = append(overlays, core.Show{When: a.teleportOpen.Get, Then: func(*core.Scope) core.Node {
		return a.pad.scopeView("teleport", core.Dynamic(func(*core.Scope) core.Node {
			return a.travelPanel(viewport())
		}))
	}})
	hud := core.View{
		PointerEvents: core.PointerEventsBoxNone,
		StyleFunc: func() core.Style {
			inset := core.Points(14)
			if compact() {
				inset = 8
			}
			st := uiScaleStyle(scale())
			st.Padding = core.All(inset)
			st.Padding.Top += desktop.TitleBar(cx).Top
			st.PaddingEnv = core.EnvAll(core.EnvSafeArea)
			return st
		},
		Children: append([]core.Node{core.Dynamic(func(*core.Scope) core.Node {
			layer := core.Style{FlexGrow: 1, JustifyContent: core.JustifySpaceBetween}
			row := func(align core.Align, items ...core.Node) core.Node {
				return core.View{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: align, Gap: 6}, Children: items}
			}
			guide := a.tutorialHUD()
			stack := func(children ...core.Node) core.Node {
				return core.View{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{AlignItems: core.AlignCenter, Gap: 8}, Children: children}
			}
			// Keep the space below the boss cast bar clear for the encounter.
			if !compact() {
				inDungeon := func() bool { return a.hud.Get().zone == protocol.ZoneDungeon }
				showTarget := func(*core.Scope) core.Node { return target }
				center.Style.Width = core.Pt(492)
				wideCenter := stack(center, core.Show{When: func() bool { return !inDungeon() }, Then: showTarget}, notices)
				left := core.View{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{Gap: 8, AlignItems: core.AlignStart}, Children: []core.Node{player, core.Show{When: inDungeon, Then: showTarget}, guide}}
				return core.View{PointerEvents: core.PointerEventsBoxNone, Style: layer, Children: []core.Node{row(core.AlignStart, left, wideCenter, radar), row(core.AlignEnd, chat, stack(actions, skills), dock)}}
			}
			button := func(id, label string, icon *core.SVG, press func()) core.Node {
				return base.Button{TestID: id, Label: label, OnPress: func(core.PressEvent) { press() },
					Style:    core.Style{Width: core.Pt(48), Height: core.Pt(48), Background: aeHudDark, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: 8, Gap: 3},
					Children: []core.Node{aeGlyph(icon, 21, aeFoam), core.Text{Content: label, Style: core.Style{Color: aeIvory, FontSize: 13}}}}
			}
			small := viewport().Width < 590
			menu := button("compact-tools", "菜单", lucide.LayoutGrid(), func() {
				a.chatOpen.Set(false)
				a.hudDrawer.Set(!a.hudDrawer.Get())
			})
			var tools core.Node = menu
			if !small {
				mapButton := button("compact-map", "地图", lucide.Map(), func() {
					a.chatOpen.Set(false)
					a.closeAllModals()
					a.worldMapOpen.Set(true)
				})
				tools = row(core.AlignStart, mapButton, menu)
				if a.touch == nil {
					tools = row(core.AlignStart, mapButton, button("compact-chat", "聊天", lucide.MessagesSquare(), func() {
						a.actions.Reset()
						a.hudDrawer.Set(false)
						a.chatOpen.Set(!a.chatOpen.Get())
					}), menu)
				}
			}
			var bottom core.Node = actions
			if a.touch == nil {
				if small {
					bottom = stack(actions, core.Scroll{Horizontal: true, Style: core.Style{Width: core.Pt(viewport().Width - 32)}, Children: []core.Node{skills}})
				} else {
					bottom = stack(actions, skills)
				}
			}
			layer.AlignItems = core.AlignCenter
			fullRow := func(items ...core.Node) core.View {
				return core.View{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{Width: core.Pct(100)}, Children: []core.Node{row(core.AlignStart, items...)}}
			}
			status := player
			drawerGuide := guide
			if viewport().Width >= 900 && viewport().Height >= 530 {
				status = stack(player, guide)
				drawerGuide = core.View{}
			}
			// Percent widths need a definite parent, or the long boss name and
			// timer push the health bar out of the space between the side columns.
			var headerWidth core.Points = min(492, viewport().Width-32)
			if viewport().Width >= 800 {
				headerWidth = 300
			}
			center.Style.Width = core.Pt(headerWidth)
			compactCenter := stack(center, target)
			bottom = stack(notices, bottom)
			var header core.Node = core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Width: core.Pct(100), AlignItems: core.AlignCenter, Gap: 6},
				Children:      []core.Node{fullRow(status, tools), compactCenter},
			}
			if viewport().Width >= 800 {
				// Reserve the right thumb's skill cluster below the menu.
				header = fullRow(status, core.View{
					PointerEvents: core.PointerEventsBoxNone,
					Style:         core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), AlignItems: core.AlignStart},
					Children:      []core.Node{core.View{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{Width: core.Pt(300)}, Children: []core.Node{compactCenter}}},
				}, tools)
			}
			return core.View{PointerEvents: core.PointerEventsBoxNone, Style: layer, Children: []core.Node{
				header,
				bottom,
				core.Show{When: func() bool { return a.hudDrawer.Get() || a.chatOpen.Get() }, Then: func(*core.Scope) core.Node {
					sheet := aeFill()
					sheet.Top = core.Pt(90)
					sheet.Background = aeInk.Faded(.96)
					sheet.Padding = core.All(8)
					sheet.CornerRadius = 9
					drawerDock := dock
					if a.touch == nil {
						// Reserve space above the dock for hover text within the scroll clip.
						drawerDock = core.View{Style: core.Style{Padding: core.Edges{Top: 28}}, Children: []core.Node{dock}}
					}
					var content core.Node = row(core.AlignStart, stack(drawerDock, chat, drawerGuide), radar)
					if small {
						content = stack(drawerDock, chat, drawerGuide, radar)
					}
					if a.touch != nil {
						content = stack(content, core.Scroll{Horizontal: true, Style: core.Style{Width: core.Pct(100)}, Children: []core.Node{skills}})
					}
					return core.View{TestID: "hud-drawer", Style: sheet, Children: []core.Node{
						core.Scroll{Children: []core.Node{
							core.Show{When: a.chatOpen.Get, Then: func(*core.Scope) core.Node { return chat }, Else: func(*core.Scope) core.Node { return content }},
						}},
					}}
				}},
			}}
		})}, overlays...),
	}
	return core.View{PointerEvents: core.PointerEventsBoxNone, Style: aeFill(), OnLayout: func(b core.Bounds) {
		if b.Size.Width > 0 && b.Size.Height > 0 {
			size.Set(b.Size)

		}
	}, Children: []core.Node{hud}}
}
