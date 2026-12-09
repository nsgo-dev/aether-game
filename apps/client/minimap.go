package main

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
)

type minimapEntity struct {
	x, z      float32
	yaw       float32
	peer      netplay.PeerID
	isLocal   bool
	isAllySel bool
	down      bool
}

type minimapSnapshot struct {
	zone          uint8
	encounterIdx  uint8
	camYaw        float32
	players       []minimapEntity
	hasBoss       bool
	bossX, bossZ  float32
	bossInterrupt bool
	teleKind      uint8
	teleX, teleZ  float32
	teleRadius    float32
	adds          [][2]float32
}

func buildMinimapSnapshot(snap protocol.Snapshot, localPeer, allyTarget netplay.PeerID, camYaw float32) minimapSnapshot {
	ms := minimapSnapshot{
		zone:          snap.Zone,
		encounterIdx:  snap.EncounterIndex,
		camYaw:        camYaw,
		hasBoss:       snap.Zone == protocol.ZoneDungeon && snap.Boss.HP > 0,
		bossX:         snap.Boss.X,
		bossZ:         snap.Boss.Z,
		bossInterrupt: snap.Boss.Flags&protocol.BossFlagInterruptible != 0,
		teleKind:      snap.Boss.TelegraphKind,
		teleX:         snap.Boss.TelegraphX,
		teleZ:         snap.Boss.TelegraphZ,
		teleRadius:    snap.Boss.TelegraphRadius,
	}
	ms.players = make([]minimapEntity, 0, len(snap.Players))
	for _, p := range snap.Players {
		ms.players = append(ms.players, minimapEntity{
			x:         p.X,
			z:         p.Z,
			yaw:       p.Yaw,
			peer:      p.PeerID,
			isLocal:   p.PeerID == localPeer,
			isAllySel: p.PeerID == allyTarget && p.PeerID != localPeer,
			down:      p.Flags&protocol.PlayerFlagDown != 0,
		})
	}
	if len(snap.Adds) > 0 {
		ms.adds = make([][2]float32, 0, len(snap.Adds))
		for _, add := range snap.Adds {
			if add.HP > 0 {
				ms.adds = append(ms.adds, [2]float32{add.X, add.Z})
			}
		}
	}
	return ms
}

func (a *clientApp) minimapWidget() core.Node {
	return core.View{
		TestID: "minimap-widget",
		Style: core.Style{
			AlignItems: core.AlignCenter,
			Gap:        6,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:          core.Pt(164),
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
						Children: []core.Node{
							logoMark(14, "hud-logo"),
							core.Text{
								TestID: "minimap-zone-label",
								ContentFunc: func() string {
									vm := a.hud.Get()
									if vm.zone == protocol.ZoneDungeon {
										enc := a.bundle.EncounterByIndex(vm.encounterIdx)
										return zhName(enc.Name)
									}
									return "风鸣群岛 · 晨曦港"
								},
								Style: core.Style{Color: aeIvory, FontSize: 11.5, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Text{Content: "14:32", Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightSemibold}},
				},
			},
			core.Canvas{
				TestID: "minimap-canvas",
				Label:  "实时小地图",
				StyleFunc: func() core.Style {
					return core.Style{
						Width:  core.Pt(156),
						Height: core.Pt(156),
					}
				},
				OnPress: func(core.PressEvent) {
					a.closeAllModals()
					a.worldMapOpen.Set(true)
				},
				Draw: func(d *core.Drawing, size core.Size) {
					ms := a.minimap.Get()
					if ms == nil {
						return
					}
					drawMinimap(d, float32(size.Width), float32(size.Height), *ms, false)
				},
			},
		},
	}
}

func drawMinimap(d *core.Drawing, w, h float32, ms minimapSnapshot, expanded bool) {
	if w <= 8 || h <= 8 {
		return
	}
	cx := w * 0.5
	cy := h * 0.5
	radius := float32(math.Min(float64(w), float64(h)))*0.5 - 4
	worldSpan := sim.DefaultArenaRadius + 3.0
	if !expanded {
		worldSpan = sim.DefaultArenaRadius + 2.0
	}
	originX, originZ := float32(0), float32(0)
	if ms.zone == protocol.ZoneHub {
		worldSpan = 46.0
		if expanded {
			worldSpan = 64.0
		}
		for _, p := range ms.players {
			if p.isLocal {
				originX, originZ = p.x, p.z
				break
			}
		}
	}
	scale := (radius - 4) / worldSpan

	toMap := func(wx, wz float32) (float32, float32) {
		return cx + (wx-originX)*scale, cy + (wz-originZ)*scale
	}

	// Clip everything inside bright Aeloria sea-and-island minimap bezel.
	d.Save()
	d.BeginPath().Arc(cx, cy, radius, 0, float32(2*math.Pi), false).ClosePath()
	seaBg := core.RGB(0x5faad4)
	if ms.zone == protocol.ZoneDungeon {
		seaBg = core.RGB(0x162944)
	}
	d.SetFillColor(seaBg).Fill()
	d.Clip()

	// Bright lush meadow island / rune arena circle.
	arenaR := sim.DefaultArenaRadius * scale
	if ms.zone == protocol.ZoneHub {
		// Sunlit meadow island landmass + sandy coastal rim (matching 07_world.png).
		d.BeginPath().Arc(cx, cy-radius*0.14, radius*0.92, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(core.RGB(0xe3d2a4)).Fill()
		d.BeginPath().Arc(cx, cy-radius*0.16, radius*0.86, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(core.RGB(0x8dc26b)).Fill()
		// Sanctuary plaza path.
		d.BeginPath().Arc(cx, cy, arenaR*0.65, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(core.RGBA(0xf2e8cf, 0.72)).Fill()
	} else {
		arenaFill := core.RGBA(0x4580a8, 0.78)
		d.BeginPath().Arc(cx, cy, arenaR, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(arenaFill).Fill()
		d.SetStrokeColor(core.RGBA(0x9be6f2, 0.65)).SetLineWidth(1.2).Stroke()
	}

	if ms.zone == protocol.ZoneHub {
		// Three dungeon wing portals along the north arc.
		portals := [3]struct {
			x, z  float32
			color core.Color
		}{
			{sim.HubPortalX, sim.HubPortalZ, core.RGB(0x38bdf8)},
			{sim.FrostPortalX, sim.FrostPortalZ, core.RGB(0x67e8f9)},
			{sim.AstralPortalX, sim.AstralPortalZ, core.RGB(0xfbbf24)},
		}
		for _, pt := range portals {
			px, py := toMap(pt.x, pt.z)
			d.BeginPath().Arc(px, py, 5.5, 0, float32(2*math.Pi), false).ClosePath()
			d.SetFillColor(core.RGBA(0x0f172a, 0.7)).Fill()
			d.SetStrokeColor(pt.color).SetLineWidth(2.0).Stroke()
			d.BeginPath().Arc(px, py, 2.2, 0, float32(2*math.Pi), false).ClosePath()
			d.SetFillColor(pt.color).Fill()
		}

		// Forgemaster NPC (amber diamond) and Quest Keeper NPC (emerald diamond).
		fx, fy := toMap(sim.HubForgeNPCX, sim.HubForgeNPCZ)
		qx, qy := toMap(sim.HubQuestNPCX, sim.HubQuestNPCZ)
		drawDiamond(d, fx, fy, 4.5, core.RGB(0xf59e0b))
		drawDiamond(d, qx, qy, 4.5, core.RGB(0x34d399))

		// Nearby wild monsters & world bosses (crimson dots on overworld radar).
		for _, add := range ms.adds {
			ax, ay := toMap(add[0], add[1])
			if math.Hypot(float64(ax-cx), float64(ay-cy)) > float64(radius-3) {
				continue
			}
			d.BeginPath().Arc(ax, ay, 3.6, 0, float32(2*math.Pi), false).ClosePath()
			d.SetFillColor(core.RGB(0xef4444)).Fill()
			d.SetStrokeColor(core.RGB(0xfef2f2)).SetLineWidth(0.9).Stroke()
		}
	} else {
		// Active Boss floor telegraph (Avoid red / Stack gold).
		if ms.teleKind != protocol.TelegraphNone && ms.teleRadius > 0 {
			tx, ty := toMap(ms.teleX, ms.teleZ)
			tr := ms.teleRadius * scale
			fill := core.RGBA(0xef4444, 0.28)
			stroke := core.RGBA(0xf87171, 0.85)
			if ms.teleKind == protocol.TelegraphStack {
				fill = core.RGBA(0xfacc15, 0.28)
				stroke = core.RGBA(0xfde047, 0.90)
			}
			d.BeginPath().Arc(tx, ty, tr, 0, float32(2*math.Pi), false).ClosePath()
			d.SetFillColor(fill).Fill()
			d.SetStrokeColor(stroke).SetLineWidth(1.4).Stroke()
		}

		// Adds (Frost Crystals / Astral Orbs).
		for _, add := range ms.adds {
			ax, ay := toMap(add[0], add[1])
			drawDiamond(d, ax, ay, 4.2, core.RGB(0xc084fc))
		}

		// Boss crimson marker.
		if ms.hasBoss {
			bx, by := toMap(ms.bossX, ms.bossZ)
			if ms.bossInterrupt {
				d.BeginPath().Arc(bx, by, 8.5, 0, float32(2*math.Pi), false).ClosePath()
				d.SetStrokeColor(core.RGB(0xfde047)).SetLineWidth(1.6).Stroke()
			}
			d.BeginPath().Arc(bx, by, 5.2, 0, float32(2*math.Pi), false).ClosePath()
			d.SetFillColor(core.RGB(0xef4444)).Fill()
			d.SetStrokeColor(core.RGB(0xfef2f2)).SetLineWidth(1.2).Stroke()
		}
	}

	// Teammates and local player arrow + camera FOV wedge.
	var local *minimapEntity
	for i := range ms.players {
		p := &ms.players[i]
		if p.isLocal {
			local = p
			continue
		}
		px, py := toMap(p.x, p.z)
		col := core.RGB(0x38bdf8)
		if p.down {
			col = core.RGB(0x64748b)
		}
		if p.isAllySel {
			d.BeginPath().Arc(px, py, 6.2, 0, float32(2*math.Pi), false).ClosePath()
			d.SetStrokeColor(core.RGB(0x4ade80)).SetLineWidth(1.5).Stroke()
		}
		d.BeginPath().Arc(px, py, 3.6, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(col).Fill()
		d.SetStrokeColor(core.RGB(0x0f172a)).SetLineWidth(1.0).Stroke()
	}

	if local != nil {
		px, py := toMap(local.x, local.z)
		// Camera forward direction in map space: world forward is (-sin(camYaw), -cos(camYaw)).
		fwdAngle := float32(math.Atan2(-math.Cos(float64(ms.camYaw)), -math.Sin(float64(ms.camYaw))))
		// Translucent FOV cone.
		d.BeginPath().MoveTo(px, py).Arc(px, py, 20, fwdAngle-0.48, fwdAngle+0.48, false).ClosePath()
		d.SetFillColor(core.RGBA(0xfef08a, 0.20)).Fill()

	// Crisp white directional player arrow (matching 07_world.png).
		d.Save()
		d.Translate(px, py).Rotate(fwdAngle + float32(math.Pi/2))
		d.BeginPath().MoveTo(0, -7.5).LineTo(5.0, 5.0).LineTo(0, 2.2).LineTo(-5.0, 5.0).ClosePath()
		d.SetFillColor(core.RGB(0xffffff)).Fill()
		d.SetStrokeColor(core.RGB(0x1b2440)).SetLineWidth(1.3).Stroke()
		d.Restore()
	}

	d.Restore()

	// Outer golden bezel ring (#E8C77A) matching 07_world.png.
	d.BeginPath().Arc(cx, cy, radius, 0, float32(2*math.Pi), false).ClosePath()
	d.SetStrokeColor(core.RGB(0xe8c77a)).SetLineWidth(2.8).Stroke()
}

func drawDiamond(d *core.Drawing, x, y, r float32, col core.Color) {
	d.BeginPath().MoveTo(x, y-r).LineTo(x+r, y).LineTo(x, y+r).LineTo(x-r, y).ClosePath()
	d.SetFillColor(col).Fill()
	d.SetStrokeColor(core.RGB(0x0f172a)).SetLineWidth(1.0).Stroke()
}
