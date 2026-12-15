package main

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

func (a *clientApp) toggleTravel() {
	open := !a.teleportOpen.Get()
	a.closeAllModals()
	a.autoRun.Set(false)
	a.teleportOpen.Set(open)
	a.focusWorldRoot()
}

func (vm hudViewModel) movementLabel() string {
	switch vm.moveMode {
	case protocol.MoveModeJump:
		return "跳跃"
	case protocol.MoveModeDoubleJump:
		return "二段跳"
	case protocol.MoveModeGlide:
		return fmt.Sprintf("滑翔 %.0fm", vm.altitude)
	case protocol.MoveModeSwim:
		return "游泳"
	case protocol.MoveModeFly:
		return fmt.Sprintf("飞行 %.0fm", vm.altitude)
	case protocol.MoveModeMountGround:
		return "骑乘"
	case protocol.MoveModeMountFly:
		return fmt.Sprintf("御空 %.0fm", vm.altitude)
	}
	if !vm.moving {
		return "静止"
	}
	switch vm.moveMode {
	case protocol.MoveModeWalk:
		return "行走"
	case protocol.MoveModeSprint:
		return "疾跑"
	}
	return "奔跑"
}

func (a *clientApp) movementBar() core.Node {
	height := core.Points(30)
	if a.touch != nil {
		height = 44
	}
	button := func(id, action, title, reverse string, active func() bool, press func()) core.Node {
		label := func() string {
			if active() {
				return reverse
			}
			return title
		}
		return base.Button{
			TestID: id, LabelFunc: func() string { return a.controlLabel(label(), action) },
			OnPress: func(core.PressEvent) { press() },
			StyleFunc: func() core.Style {
				bg := aeFoam.Faded(.08)
				if active() {
					bg = core.RGB(0x19655f)
				}
				return core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
					Height: core.Pt(height), MinWidth: core.Pt(52), Padding: core.Symmetric(0, 8), CornerRadius: 5, Gap: 6, Background: bg,
					Hover: &core.Style{Background: aeFoam.Faded(.21)}, FocusVisible: &core.Style{OutlineColor: aeBrass, OutlineWidth: 2}}
			},
			Children: []core.Node{
				core.Text{ContentFunc: label, Style: core.Style{Color: aePaper, FontSize: 13, FontWeight: core.FontWeightSemibold}},
				core.Show{When: func() bool { return a.touch == nil || a.gamepadActive() }, Then: func(*core.Scope) core.Node {
					return core.Text{ContentFunc: func() string { return a.inputHint(action) }, Style: core.Style{Color: aeBrass, FontSize: 11, FontWeight: core.FontWeightBold}}
				}},
			},
		}
	}
	flying := func() bool {
		mode := a.hud.Get().moveMode
		return mode == protocol.MoveModeFly || mode == protocol.MoveModeMountFly
	}
	return core.View{
		TestID: "move-hud-capsule",
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Background: aeHudDark, BorderWidth: 1,
			BorderColor: aeHudGoldBorder, CornerRadius: 8, Padding: core.Symmetric(4, 6), Gap: 4},
		Children: []core.Node{
			core.Text{TestID: "move-mode-badge", ContentFunc: func() string { return a.hud.Get().movementLabel() },
				Style: core.Style{Color: aeBrass, FontSize: 12, Padding: core.Symmetric(0, 6), FontWeight: core.FontWeightBold}},
			button("move-toggle-walk", "toggle_walk", "步行", "跑步", a.walkMode.Get, func() { a.walkMode.Set(!a.walkMode.Get()) }),
			button("move-toggle-fly", "toggle_fly", "飞行", "降落", flying, func() {
				if a.session != nil {
					a.handleSendErr(a.session.SendCommand(protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActToggleFly}))
				}
			}),
			button("move-toggle-autorun", "toggle_autorun", "自动跑", "停止", a.autoRun.Get, func() { a.autoRun.Set(!a.autoRun.Get()) }),
			button("move-open-teleport", "open_teleport", "传送", "关闭", a.teleportOpen.Get, a.toggleTravel),
		},
	}
}

func (a *clientApp) travelPanel(viewport core.Size) core.Node {
	width := min(viewport.Width-28, 660)
	cols := 3
	if width < 570 {
		cols = 2
	}
	const gap, inset = 8, 12
	cell := (width - 2*inset - 2 - gap*core.Points(cols-1)) / core.Points(cols)
	height := core.Points(70)
	if viewport.Height < 440 {
		height = 58
	}
	icons := map[string]*core.SVG{
		"ft-sanctuary": lucide.Castle(), "ft-emerald-lake": lucide.Droplet(),
		"ft-dragonfrost": lucide.Snowflake(), "ft-amber-canyon": lucide.Mountain(),
	}
	tiles := make([]core.Node, 0, len(world.FastTravelSpots))
	for i, spot := range world.FastTravelSpots {
		var emblem core.Node = core.Canvas{Style: core.Style{Width: core.Pt(28), Height: core.Pt(28)}, Draw: func(d *core.Drawing, _ core.Size) {
			drawDistrictBadge(d, 14, 14, spot.ID)
		}}
		if icon := icons[spot.ID]; icon != nil {
			emblem = aeGlyph(icon, 24, aeBrass)
		}
		tiles = append(tiles, base.Button{
			TestID: fmt.Sprintf("teleport-ft-%d", i), Label: spot.Name + " " + spot.Subtitle,
			OnPress: func(core.PressEvent) { a.travelToDistrict(i) },
			Style: core.Style{Width: core.Pt(cell), Height: core.Pt(height), Padding: core.Symmetric(0, 7),
				Background: aeFoam.Faded(.075), BorderColor: aeFoam.Faded(.16), BorderWidth: 1, CornerRadius: 6,
				JustifyContent: core.JustifyCenter, Gap: 4,
				Hover:        &core.Style{Background: aeFoam.Faded(.18), BorderColor: aeBrass},
				FocusVisible: &core.Style{OutlineColor: aeBrass, OutlineWidth: 2}},
			Children: []core.Node{
				core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7}, Children: []core.Node{
					emblem, core.Text{Content: spot.Name, Style: core.Style{Color: aePaper, FontSize: 15, FontWeight: core.FontWeightBold}},
				}},
				core.Text{Content: spot.Subtitle, Style: core.Style{Color: aeFoam, FontSize: 11}},
			},
		})
	}
	scrim := aeFill()
	scrim.Background = aeInk.Faded(.66)
	scrim.AlignItems = core.AlignCenter
	scrim.JustifyContent = core.JustifyCenter
	closeBtn := aeTextButton("teleport-close", "关闭", lucide.X(), a.toggleTravel)
	closeBtn.Style.Height = core.Pt(44)
	return core.View{Style: scrim, Children: []core.Node{
		core.View{TestID: "teleport-popover",
			Style: core.Style{Width: core.Pt(width), Padding: core.All(inset), Gap: gap, Background: aeDeepSea,
				BorderWidth: 1, BorderColor: aeBrass, CornerRadius: 12},
			Children: []core.Node{
				core.View{Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{aeDisplay("快速传送", 22), closeBtn}},
				core.Scroll{Style: core.Style{MaxHeight: core.Pt(viewport.Height - 110)}, Children: []core.Node{
					core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: gap}, Children: tiles},
				}},
			}},
	}}
}
