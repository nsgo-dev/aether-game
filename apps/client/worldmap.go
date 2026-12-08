package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) worldMapModal() core.Node {
	wpButtons := make([]core.Node, len(world.Waypoints))
	for i, wpDef := range world.Waypoints {
		idx := i
		wp := wpDef
		wpButtons[i] = base.Button{
			TestID: fmt.Sprintf("worldmap-wp-%d", idx),
			OnPress: func(core.PressEvent) {
				if a.session != nil {
					_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: uint8(idx)})
					a.worldMapOpen.Set(false)
				}
			},
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				unlocked := prof != nil && prof.WaypointMask&(1<<uint(idx)) != 0
				bg := core.RGBA(0x1e293b, 0.78)
				border := core.RGBA(0x475569, 0.55)
				if unlocked {
					bg = core.RGBA(0x0c4a6e, 0.85)
					border = core.RGB(0x38bdf8)
				}
				return core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1.2,
					BorderColor:    border,
					CornerRadius:   9,
					Padding:        core.Symmetric(8, 12),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: wp.Name,
					Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightSemibold},
				},
				core.Text{
					ContentFunc: func() string {
						prof := a.profileSig.Get()
						if prof != nil && prof.WaypointMask&(1<<uint(idx)) != 0 {
							return "点击传送"
						}
						return "未解锁（探索靠近解锁）"
					},
					Style: core.Style{Color: core.RGB(0x7dd3fc), FontSize: 10, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	return core.View{
		TestID: "worldmap-modal",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x020617, 0.64),
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Padding:        core.All(24),
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(780),
					Background:   core.RGBA(0x0f172a, 0.96),
					BorderWidth:  1.5,
					BorderColor:  core.RGBA(0x64748b, 0.55),
					CornerRadius: 16,
					Padding:      core.All(18),
					Gap:          14,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{
								Content: "风起原野 · 交互世界地图（160m × 160m）",
								Style:   core.Style{Color: core.RGB(0xf8fafc), FontSize: 16, FontWeight: core.FontWeightBold},
							},
							base.Button{
								TestID: "worldmap-close",
								OnPress: func(core.PressEvent) {
									a.worldMapOpen.Set(false)
								},
								Style: core.Style{Background: core.RGBA(0x334155, 0.85), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{Content: "关闭 (M)", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 16, AlignItems: core.AlignStart},
						Children: []core.Node{
							core.Canvas{
								TestID: "worldmap-canvas",
								Label:  "风起原野世界地图",
								Style: core.Style{
									Width:        core.Pt(460),
									Height:       core.Pt(420),
									CornerRadius: 12,
								},
								Draw: func(d *core.Drawing, size core.Size) {
									ms := a.minimap.Get()
									prof := a.profileSig.Get()
									var chestMask, wpMask uint16
									if prof != nil {
										chestMask = prof.OpenedChestMask
										wpMask = prof.WaypointMask
									}
									drawWorldMapCanvas(d, float32(size.Width), float32(size.Height), ms, chestMask, wpMask)
								},
							},
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 10},
								Children: append([]core.Node{
									core.Text{
										Content: "传送锚点（快速移动）",
										Style:   core.Style{Color: core.RGB(0xfcd34d), FontSize: 13, FontWeight: core.FontWeightBold},
									},
								}, append(wpButtons,
									core.View{
										Style: core.Style{
											Background:   core.RGBA(0x1e293b, 0.78),
											CornerRadius: 10,
											Padding:      core.All(12),
											Gap:          6,
										},
										Children: []core.Node{
											core.Text{Content: "图例与探索进度", Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 12, FontWeight: core.FontWeightBold}},
											core.Text{
												ContentFunc: func() string {
													prof := a.profileSig.Get()
													opened := 0
													if prof != nil {
														for i := range len(world.Chests) {
															if prof.OpenedChestMask&(1<<uint(i)) != 0 {
																opened++
															}
														}
													}
													return fmt.Sprintf("金色方块：原野宝箱（已开启 %d / %d）\n青色菱形：传送锚点\n红/紫点：野外魔物与精英首领\n圆环：三大副本传送门", opened, len(world.Chests))
												},
												Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 11},
											},
										},
									},
								)...),
							},
						},
					},
				},
			},
		},
	}
}

func drawWorldMapCanvas(d *core.Drawing, w, h float32, ms *minimapSnapshot, chestMask, wpMask uint16) {
	if w <= 10 || h <= 10 {
		return
	}
	d.BeginPath().RoundRect(0, 0, w, h, 12).ClosePath()
	d.SetFillColor(core.RGB(0x10221c)).Fill()

	cx, cy := w*0.5, h*0.5
	span := world.OverworldHalfExtent + 6
	sx := (w * 0.46) / span
	sy := (h * 0.46) / span
	toPt := func(wx, wz float32) (float32, float32) {
		return cx + wx*sx, cy + wz*sy
	}

	// Terrain biome landmarks: Windcliff highland (NW), Ruins plateau (SE), Emerald Lake (SW).
	wx, wy := toPt(-36, -24)
	d.BeginPath().Arc(wx, wy, 20*sx, 0, float32(2*math.Pi), false).ClosePath()
	d.SetFillColor(core.RGBA(0x365314, 0.48)).Fill()

	rx, ry := toPt(38, 22)
	d.BeginPath().Arc(rx, ry, 20*sx, 0, float32(2*math.Pi), false).ClosePath()
	d.SetFillColor(core.RGBA(0x3f6212, 0.42)).Fill()

	lx, ly := toPt(-16, 40)
	d.BeginPath().Arc(lx, ly, 12*sx, 0, float32(2*math.Pi), false).ClosePath()
	d.SetFillColor(core.RGBA(0x0284c7, 0.55)).Fill()

	// Sanctuary Town plaza safe circle.
	d.BeginPath().Arc(cx, cy, world.TownSafeRadius*sx, 0, float32(2*math.Pi), false).ClosePath()
	d.SetFillColor(core.RGBA(0x334155, 0.55)).Fill()
	d.SetStrokeColor(core.RGBA(0xf4c45d, 0.65)).SetLineWidth(1.4).Stroke()

	// Three northern dungeon wing portals.
	portals := [3][2]float32{
		{sim.HubPortalX, sim.HubPortalZ},
		{sim.FrostPortalX, sim.FrostPortalZ},
		{sim.AstralPortalX, sim.AstralPortalZ},
	}
	for _, p := range portals {
		px, py := toPt(p[0], p[1])
		d.BeginPath().Arc(px, py, 5, 0, float32(2*math.Pi), false).ClosePath()
		d.SetStrokeColor(core.RGB(0x38bdf8)).SetLineWidth(1.8).Stroke()
	}

	// 6 Overworld Treasure Chests.
	for i, ch := range world.Chests {
		px, py := toPt(ch.X, ch.Z)
		col := core.RGB(0xfbbf24)
		if chestMask&(1<<uint(i)) != 0 {
			col = core.RGBA(0x64748b, 0.55)
		}
		d.BeginPath().Rect(px-3.5, py-3.5, 7, 7).ClosePath()
		d.SetFillColor(col).Fill()
	}

	// 3 Overworld Teleport Waypoints.
	for i, wp := range world.Waypoints {
		px, py := toPt(wp.X, wp.Z)
		col := core.RGB(0x94a3b8)
		if wpMask&(1<<uint(i)) != 0 {
			col = core.RGB(0x38bdf8)
		}
		drawDiamond(d, px, py, 6.5, col)
	}

	// Wild monsters & players.
	if ms != nil {
		for _, add := range ms.adds {
			ax, ay := toPt(add[0], add[1])
			d.BeginPath().Arc(ax, ay, 3.6, 0, float32(2*math.Pi), false).ClosePath()
			d.SetFillColor(core.RGB(0xf87171)).Fill()
		}
		for _, p := range ms.players {
			px, py := toPt(p.x, p.z)
			if p.isLocal {
				d.BeginPath().Arc(px, py, 6.0, 0, float32(2*math.Pi), false).ClosePath()
				d.SetFillColor(core.RGB(0xfef08a)).Fill()
				d.SetStrokeColor(core.RGB(0x0f172a)).SetLineWidth(1.4).Stroke()
			} else {
				d.BeginPath().Arc(px, py, 4.2, 0, float32(2*math.Pi), false).ClosePath()
				d.SetFillColor(core.RGB(0x38bdf8)).Fill()
			}
		}
	}

	// Outer map frame.
	d.BeginPath().RoundRect(1, 1, w-2, h-2, 12).ClosePath()
	d.SetStrokeColor(core.RGBA(0xf4c45d, 0.65)).SetLineWidth(1.5).Stroke()
}
