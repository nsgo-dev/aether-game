package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

type minimapEntity struct {
	x, z      float32
	yaw       float32
	peer      netplay.PeerID
	isLocal   bool
	isAllySel bool
	down      bool
}

type minimapPet struct {
	x, z float32
	kind uint8
}

type minimapSnapshot struct {
	zone          uint8
	encounterIdx  uint8
	camYaw        float32
	players       []minimapEntity
	pets          []minimapPet
	hasBoss       bool
	bossX, bossZ  float32
	bossInterrupt bool
	teleKind      uint8
	teleX, teleZ  float32
	teleRadius    float32
	hasWE         bool
	weX, weZ      float32
	weRadius      float32
	adds          [][2]float32
	questMarks    []minimapQuestMark
}

// minimapQuestMark is a quest marker on the minimap: a gold "?" at the giver of a quest ready to hand in, or a blue "!" at the region of a tracked active quest.
type minimapQuestMark struct {
	x, z  float32
	ready bool
}

// buildMinimapQuestMarks appends one marker per quest giver with a quest ready to hand in (at the giver's live position when the snapshot carries it) and one per region of a tracked active quest (its fast-travel spot), without duplicates.
func buildMinimapQuestMarks(dst []minimapQuestMark, quests []protocol.QuestView, npcs []protocol.NPCSnapshot) []minimapQuestMark {
	dst = dst[:0]
	add := func(m minimapQuestMark) {
		for _, o := range dst {
			if o == m {
				return
			}
		}
		dst = append(dst, m)
	}
	for _, q := range quests {
		meta := data.MetaForQuest(q.ID)
		switch {
		case q.State == protocol.QuestStateReadyClaim && !meta.AutoClaim:
			for i, n := range world.TownNPCs {
				if n.YarnNode != meta.GiverNPC {
					continue
				}
				x, z := n.X, n.Z
				for _, live := range npcs {
					if int(live.NPCIdx) == i {
						x, z = live.X, live.Z
					}
				}
				add(minimapQuestMark{x: x, z: z, ready: true})
				break
			}
		case q.State == protocol.QuestStateActive && (q.Tracked || meta.Category == data.QuestCatMain) && meta.FastTravelIdx > 0 && meta.FastTravelIdx < len(world.FastTravelSpots):
			spot := world.FastTravelSpots[meta.FastTravelIdx]
			add(minimapQuestMark{x: spot.X, z: spot.Z})
		}
	}
	return dst
}

// drawQuestMark draws one quest marker; markers outside the minimap are pinned to its rim so the player can follow the direction.
func drawQuestMark(d *core.Drawing, x, y, cx, cy, rim float32, ready bool) {
	dx, dy := x-cx, y-cy
	if dist := float32(math.Hypot(float64(dx), float64(dy))); dist > rim {
		x, y = cx+dx/dist*rim, cy+dy/dist*rim
	}
	col := core.RGB(0x38bdf8)
	if ready {
		col = core.RGB(0xfacc15)
	}
	d.BeginPath().Arc(x, y, 5.4, 0, float32(2*math.Pi), false).ClosePath()
	d.SetFillColor(core.RGBA(0x0f172a, 0.85)).Fill()
	d.SetStrokeColor(col).SetLineWidth(1.6).Stroke()
	if ready {
		// "?" glyph: an open hook plus a dot.
		d.BeginPath().Arc(x, y-1.4, 2.0, float32(math.Pi), float32(2.4*math.Pi), false)
		d.LineTo(x, y+1.0)
		d.SetStrokeColor(col).SetLineWidth(1.3).Stroke()
	} else {
		// "!" glyph: a bar plus a dot.
		d.BeginPath().MoveTo(x, y-3.0).LineTo(x, y+0.8)
		d.SetStrokeColor(col).SetLineWidth(1.5).Stroke()
	}
	d.BeginPath().Arc(x, y+2.6, 0.8, 0, float32(2*math.Pi), false).ClosePath()
	d.SetFillColor(col).Fill()
}

func buildMinimapSnapshot(snap protocol.Snapshot, localPeer, allyTarget netplay.PeerID, camYaw float32) minimapSnapshot {
	var ms minimapSnapshot
	buildMinimapSnapshotInto(&ms, snap, localPeer, allyTarget, camYaw)
	return ms
}

func buildMinimapSnapshotInto(dst *minimapSnapshot, snap protocol.Snapshot, localPeer, allyTarget netplay.PeerID, camYaw float32) {
	dst.zone = snap.Zone
	dst.encounterIdx = snap.EncounterIndex
	dst.camYaw = camYaw
	dst.hasBoss = snap.Zone == protocol.ZoneDungeon && snap.Boss.HP > 0
	dst.bossX = snap.Boss.X
	dst.bossZ = snap.Boss.Z
	dst.bossInterrupt = snap.Boss.Flags&protocol.BossFlagInterruptible != 0
	dst.teleKind = snap.Boss.TelegraphKind
	dst.teleX = snap.Boss.TelegraphX
	dst.teleZ = snap.Boss.TelegraphZ
	dst.teleRadius = snap.Boss.TelegraphRadius
	dst.hasWE = snap.Zone == protocol.ZoneHub && snap.WorldEvent != nil && snap.WorldEvent.Active
	if dst.hasWE {
		dst.weX = snap.WorldEvent.X
		dst.weZ = snap.WorldEvent.Z
		dst.weRadius = snap.WorldEvent.Radius
	} else {
		dst.weX, dst.weZ, dst.weRadius = 0, 0, 0
	}
	if cap(dst.players) < len(snap.Players) {
		dst.players = make([]minimapEntity, 0, len(snap.Players))
	} else {
		dst.players = dst.players[:0]
	}
	for _, p := range snap.Players {
		dst.players = append(dst.players, minimapEntity{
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
		if cap(dst.adds) < len(snap.Adds) {
			dst.adds = make([][2]float32, 0, len(snap.Adds))
		} else {
			dst.adds = dst.adds[:0]
		}
		for _, add := range snap.Adds {
			if add.HP > 0 {
				dst.adds = append(dst.adds, [2]float32{add.X, add.Z})
			}
		}
	} else {
		dst.adds = dst.adds[:0]
	}
	if len(snap.Pets) > 0 {
		if cap(dst.pets) < len(snap.Pets) {
			dst.pets = make([]minimapPet, 0, len(snap.Pets))
		} else {
			dst.pets = dst.pets[:0]
		}
		for _, pe := range snap.Pets {
			if pe.Kind == protocol.PetKindHunterBeast || pe.Kind == protocol.PetKindSummon {
				dst.pets = append(dst.pets, minimapPet{x: pe.X, z: pe.Z, kind: pe.Kind})
			}
		}
	} else {
		dst.pets = dst.pets[:0]
	}
}

func (a *clientApp) minimapWidget() core.Node {
	a.bindWeatherClock()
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
					core.Text{
						TestID:      "minimap-clock",
						ContentFunc: func() string { return a.weatherClockSig.Get() },
						Style:       core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightSemibold},
					},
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
					var gMask uint16
					if pv := a.activeProfessions(); pv != nil {
						gMask = pv.GatheredMask
					}
					drawMinimap(d, float32(size.Width), float32(size.Height), *ms, false, gMask, a.minimapZoom.Get(), a.minimapRotate.Get(), a.minimapFilters.Get())
					if o, _, _, ok := a.activeObjective(); ok {
						drawMinimapObjective(d, float32(size.Width), float32(size.Height), ms, a.minimapZoom.Get(), a.minimapRotate.Get(), o.area)
					}
				},
			},
			core.Show{
				When: func() bool {
					_ = a.minimap.Get()
					_, _, _, ok := a.activeObjective()
					return ok
				},
				Then: func(cx *core.Scope) core.Node {
					return core.Text{
						TestID: "minimap-objective",
						ContentFunc: func() string {
							_ = a.minimap.Get()
							o, px, pz, ok := a.activeObjective()
							if !ok {
								return ""
							}
							return objectiveCompassLine(o, px, pz)
						},
						Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightSemibold, MaxWidth: core.Pt(164)},
					}
				},
			},
			// Compact Minimap Control Bar: Live (X, Z) coords + Zoom (-/+) + Rotate (北/转) + Layer Filter
			core.View{
				Style: core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Width:          core.Pt(164),
					Gap:            3,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Background: aeHudDarkLite, BorderWidth: 1, BorderColor: core.RGBA(0xf3d48a, 0.35), CornerRadius: 999, Padding: core.Symmetric(2, 6)},
						Children: []core.Node{
							core.Text{
								TestID: "minimap-coords",
								ContentFunc: func() string {
									vm := a.hud.Get()
									return fmt.Sprintf("%.0f, %.0f", vm.selfX, vm.selfZ)
								},
								Style: core.Style{Color: aeGoldText, FontSize: 9, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 3},
						Children: []core.Node{
							base.Button{
								TestID: "minimap-zoom-out",
								OnPress: func(core.PressEvent) {
									z := a.minimapZoom.Get()
									if z > 1.2 {
										a.minimapZoom.Set(1.0)
									} else {
										a.minimapZoom.Set(0.75)
									}
									a.saveUIConfig()
								},
								Style:    core.Style{Width: core.Pt(18), Height: core.Pt(18), Background: aeHudDark, BorderWidth: 1, BorderColor: aeHudGoldBorder, CornerRadius: 9, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
								Children: []core.Node{core.Text{Content: "-", Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}}},
							},
							base.Button{
								TestID: "minimap-zoom-in",
								OnPress: func(core.PressEvent) {
									z := a.minimapZoom.Get()
									if z < 0.85 {
										a.minimapZoom.Set(1.0)
									} else {
										a.minimapZoom.Set(1.45)
									}
									a.saveUIConfig()
								},
								Style:    core.Style{Width: core.Pt(18), Height: core.Pt(18), Background: aeHudDark, BorderWidth: 1, BorderColor: aeHudGoldBorder, CornerRadius: 9, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
								Children: []core.Node{core.Text{Content: "+", Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}}},
							},
							base.Button{
								TestID: "minimap-rotate-btn",
								OnPress: func(core.PressEvent) {
									a.minimapRotate.Set(!a.minimapRotate.Get())
									a.saveUIConfig()
								},
								StyleFunc: func() core.Style {
									bg := aeHudDark
									if a.minimapRotate.Get() {
										bg = core.RGBA(0x0284c7, 0.92)
									}
									return core.Style{Width: core.Pt(20), Height: core.Pt(18), Background: bg, BorderWidth: 1, BorderColor: aeHudGoldBorder, CornerRadius: 9, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if a.minimapRotate.Get() {
												return "转"
											}
											return "北"
										},
										Style: core.Style{Color: aeGoldText, FontSize: 8.5, FontWeight: core.FontWeightBold},
									},
								},
							},
							base.Button{
								TestID: "minimap-filter-btn",
								OnPress: func(core.PressEvent) {
									a.minimapFilterOpen.Set(!a.minimapFilterOpen.Get())
								},
								StyleFunc: func() core.Style {
									bg := aeHudDark
									if a.minimapFilterOpen.Get() {
										bg = core.RGBA(0x7c3aed, 0.92)
									}
									return core.Style{Width: core.Pt(20), Height: core.Pt(18), Background: bg, BorderWidth: 1, BorderColor: aeHudGoldBorder, CornerRadius: 9, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
								},
								Children: []core.Node{
									core.Text{Content: "筛", Style: core.Style{Color: aeIvory, FontSize: 8.5, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
				},
			},
			// Popover: Minimap Layer Tracking Filters
			core.Show{
				When: func() bool { return a.minimapFilterOpen.Get() },
				Then: func(*core.Scope) core.Node {
					fltBtn := func(testID, label string, bit uint8) core.Node {
						return base.Button{
							TestID:  testID,
							OnPress: func(core.PressEvent) { a.toggleMinimapFilter(bit) },
							StyleFunc: func() core.Style {
								on := a.minimapFilters.Get()&bit != 0
								bg := core.RGBA(0x334155, 0.85)
								if on {
									bg = core.RGB(0x15803d)
								}
								return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
							},
							Children: []core.Node{
								core.Text{Content: label, Style: core.Style{Color: aeIvory, FontSize: 9, FontWeight: core.FontWeightBold}},
							},
						}
					}
					return core.View{
						TestID: "minimap-filter-popover",
						Style: core.Style{
							Direction:    core.Row,
							Background:   aeHudDark,
							BorderWidth:  1,
							BorderColor:  aeHudGoldBorder,
							CornerRadius: 9,
							Padding:      core.Symmetric(4, 6),
							Gap:          4,
						},
						Children: []core.Node{
							fltBtn("mm-flt-gather", "采集", mmFilterGather),
							fltBtn("mm-flt-mobs", "魔物", mmFilterMobs),
							fltBtn("mm-flt-npc", "NPC", mmFilterNPCs),
							fltBtn("mm-flt-pets", "伙伴", mmFilterPets),
						},
					}
				},
			},
			a.weatherWidget(),
		},
	}
}

func weatherIconSVG(k WeatherKind) *core.SVG {
	switch k {
	case WeatherCloudy:
		return lucide.Cloud()
	case WeatherRain:
		return lucide.CloudRain()
	case WeatherStorm:
		return lucide.CloudLightning()
	case WeatherSnow:
		return lucide.Snowflake()
	default:
		return lucide.Sun()
	}
}

func (a *clientApp) weatherWidget() core.Node {
	optBtn := func(k WeatherKind) core.Node {
		p := weatherPresetFor(k)
		return base.Button{
			TestID: fmt.Sprintf("weather-opt-%d", k),
			OnPress: func(core.PressEvent) {
				a.setWeatherManual(k)
			},
			StyleFunc: func() core.Style {
				active := !a.weatherAutoSig.Get() && a.weatherKindSig.Get() == k
				bg := core.RGBA(0x1e293b, 0.85)
				border := core.RGBA(0x64748b, 0.45)
				if active {
					bg = core.RGBA(0x312e81, 0.95)
					border = aeGold
				}
				return core.Style{
					FlexGrow:       1,
					FlexBasis:      core.Pct(30),
					Direction:      core.Row,
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1,
					BorderColor:    border,
					CornerRadius:   8,
					Padding:        core.Symmetric(4, 6),
					Gap:            4,
				}
			},
			Children: []core.Node{
				core.Icon{SVG: weatherIconSVG(k), Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), Color: p.accentColor}},
				core.Text{Content: p.name, Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
			},
		}
	}

	return core.View{
		Style: core.Style{AlignItems: core.AlignEnd, Gap: 5},
		Children: []core.Node{
			base.Button{
				TestID: "hud-weather-btn",
				OnPress: func(core.PressEvent) {
					a.weatherMenuOpen.Set(!a.weatherMenuOpen.Get())
				},
				StyleFunc: func() core.Style {
					p := weatherPresetFor(a.weatherKindSig.Get())
					border := aeHudGoldBorder
					if a.weatherMenuOpen.Get() {
						border = p.accentColor
					}
					return core.Style{
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Background:   aeHudDark,
						BorderWidth:  1,
						BorderColor:  border,
						CornerRadius: 999,
						Padding:      core.Symmetric(3, 10),
						Gap:          6,
					}
				},
				Children: []core.Node{
					core.Icon{
						SVGFunc: func() *core.SVG { return weatherIconSVG(a.weatherKindSig.Get()) },
						StyleFunc: func() core.Style {
							p := weatherPresetFor(a.weatherKindSig.Get())
							return core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: p.accentColor}
						},
					},
					core.Text{
						TestID: "hud-weather-label",
						ContentFunc: func() string {
							p := weatherPresetFor(a.weatherKindSig.Get())
							if a.weatherAutoSig.Get() {
								return p.name + " · 自动"
							}
							return p.name + " · 手动"
						},
						Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold},
					},
				},
			},
			core.Show{
				When: func() bool { return a.weatherMenuOpen.Get() },
				Then: func(*core.Scope) core.Node {
					return core.View{
						TestID: "weather-popover",
						Style: core.Style{
							Width:        core.Pt(218),
							Background:   core.RGBA(0x0f172a, 0.94),
							BorderWidth:  1.2,
							BorderColor:  aeHudGoldStrong,
							CornerRadius: 12,
							Padding:      core.All(9),
							Gap:          7,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{Content: "天气调节", Style: core.Style{Color: aeGoldText, FontSize: 11.5, FontWeight: core.FontWeightBold}},
									base.Button{
										TestID: "weather-auto-btn",
										OnPress: func(core.PressEvent) {
											a.setWeatherAuto(!a.weatherAutoSig.Get())
										},
										StyleFunc: func() core.Style {
											on := a.weatherAutoSig.Get()
											bg := core.RGBA(0x334155, 0.9)
											border := core.RGBA(0x94a3b8, 0.5)
											if on {
												bg = core.RGB(0x15803d)
												border = core.RGB(0x4ade80)
											}
											return core.Style{
												Background:   bg,
												BorderWidth:  1,
												BorderColor:  border,
												CornerRadius: 999,
												Padding:      core.Symmetric(2, 9),
											}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if a.weatherAutoSig.Get() {
														return "自动：开"
													}
													return "自动：关"
												},
												Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold},
											},
										},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 5},
								Children: []core.Node{
									optBtn(WeatherClear),
									optBtn(WeatherCloudy),
									optBtn(WeatherRain),
									optBtn(WeatherStorm),
									optBtn(WeatherSnow),
								},
							},
						},
					}
				},
			},
		},
	}
}

func gatherNodeMapColor(kind world.GatherKind) core.Color {
	switch kind {
	case world.GatherOre:
		return core.RGB(0xf59e0b)
	case world.GatherHerb:
		return core.RGB(0x22c55e)
	case world.GatherFish:
		return core.RGB(0x38bdf8)
	default:
		return core.RGB(0xc084fc)
	}
}

// minimapProjection maps world positions onto a minimap of w x h points: centered on the local player in the open world (on the arena center in a dungeon), scaled by zoom, and turned with the camera when rotate is set.
type minimapProjection struct {
	cx, cy, radius, scale float32
	originX, originZ      float32
	rotate                bool
	cosR, sinR            float32
}

func newMinimapProjection(w, h float32, ms *minimapSnapshot, expanded bool, zoom float32, rotate bool) minimapProjection {
	if zoom < 0.5 || zoom > 2.0 {
		zoom = 1.0
	}
	pr := minimapProjection{cx: w * 0.5, cy: h * 0.5, rotate: rotate}
	pr.radius = float32(math.Min(float64(w), float64(h)))*0.5 - 4
	worldSpan := sim.DefaultArenaRadius + 3.0
	if !expanded {
		worldSpan = sim.DefaultArenaRadius + 2.0
	}
	if ms.zone == protocol.ZoneHub {
		worldSpan = 46.0
		if expanded {
			worldSpan = 64.0
		}
		for _, p := range ms.players {
			if p.isLocal {
				pr.originX, pr.originZ = p.x, p.z
				break
			}
		}
	}
	pr.scale = ((pr.radius - 4) / worldSpan) * zoom
	rotAngle := float64(0)
	if rotate {
		// Rotate map so camera forward (-sin(camYaw), -cos(camYaw)) points straight UP (0, -1).
		rotAngle = float64(ms.camYaw)
	}
	pr.cosR, pr.sinR = float32(math.Cos(rotAngle)), float32(math.Sin(rotAngle))
	return pr
}

func (pr *minimapProjection) toMap(wx, wz float32) (float32, float32) {
	dx := (wx - pr.originX) * pr.scale
	dz := (wz - pr.originZ) * pr.scale
	if pr.rotate {
		rx := dx*pr.cosR - dz*pr.sinR
		rz := dx*pr.sinR + dz*pr.cosR
		return pr.cx + rx, pr.cy + rz
	}
	return pr.cx + dx, pr.cy + dz
}

// activeObjective returns the quest objective the minimap points to (activeQuestObjective over the profile's objective areas, from the local player's position) and that player's position; ok is false outside the open world or without an objective.
func (a *clientApp) activeObjective() (o worldMapObjective, px, pz float32, ok bool) {
	players, _, px, pz := a.localOverworldPlayers()
	prof := a.profileSig.Get()
	if players == nil || prof == nil {
		return o, 0, 0, false
	}
	areas, has := protocol.ProfileQuestObjectives(*prof)
	if !has {
		return o, 0, 0, false
	}
	i, ok := activeQuestObjective(areas, px, pz)
	if !ok {
		return o, 0, 0, false
	}
	return worldMapObjective{area: areas[i], label: a.worldMapQuestTitle(int(areas[i].QuestIndex))}, px, pz, true
}

// objectiveCompassLine is the compass line under the minimap: the active objective's quest, direction and distance from the player.
func objectiveCompassLine(o worldMapObjective, px, pz float32) string {
	dx, dz := o.area.X-px, o.area.Z-pz
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	label := o.label
	if label == "" {
		label = "任务目标"
	}
	if o.area.Objective == protocol.QuestObjectiveTurnIn {
		label += "（交付）"
	}
	if dist <= max(o.area.Radius, 1) {
		return fmt.Sprintf("◆ %s · 已到达", label)
	}
	return fmt.Sprintf("◆ %s · %s %.0f 米", label, cardinalFromVector(dx, dz), dist)
}

// drawMinimapObjective points the minimap at the active quest objective: its area when it is in range, else a gold arrow on the rim in its direction.
func drawMinimapObjective(d *core.Drawing, w, h float32, ms *minimapSnapshot, zoom float32, rotate bool, o protocol.QuestObjectiveArea) {
	if w <= 8 || h <= 8 || ms.zone != protocol.ZoneHub {
		return
	}
	pr := newMinimapProjection(w, h, ms, false, zoom, rotate)
	x, y := pr.toMap(o.X, o.Z)
	dx, dy := x-pr.cx, y-pr.cy
	dist := float32(math.Hypot(float64(dx), float64(dy)))
	gold, ink := core.RGB(0xfde047), core.RGB(0x0f172a)
	rim := pr.radius - 9
	if dist <= rim {
		r := max(4, o.Radius*pr.scale)
		d.BeginPath().Arc(x, y, r, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(core.RGBA(0xfbbf24, 0.18)).Fill()
		d.SetStrokeColor(gold).SetLineWidth(1.6).Stroke()
		drawDiamond(d, x, y, 4.2, gold)
		return
	}
	ux, uy := dx/dist, dy/dist
	tipX, tipY := pr.cx+ux*(rim+6), pr.cy+uy*(rim+6)
	baseX, baseY := pr.cx+ux*(rim-4), pr.cy+uy*(rim-4)
	d.BeginPath().MoveTo(tipX, tipY).LineTo(baseX-uy*5.5, baseY+ux*5.5).LineTo(baseX+uy*5.5, baseY-ux*5.5).ClosePath()
	d.SetFillColor(gold).Fill()
	d.SetStrokeColor(ink).SetLineWidth(1.2).Stroke()
}

func drawMinimap(d *core.Drawing, w, h float32, ms minimapSnapshot, expanded bool, gatheredMask uint16, zoom float32, rotate bool, filters uint8) {
	if w <= 8 || h <= 8 {
		return
	}
	if filters == 0 {
		filters = mmFilterAll
	}
	pr := newMinimapProjection(w, h, &ms, expanded, zoom, rotate)
	cx, cy, radius, scale := pr.cx, pr.cy, pr.radius, pr.scale
	toMap := pr.toMap

	const twoPiF = float32(2 * math.Pi)
	rClip := radius - 3
	rClipSq := rClip * rClip
	weClip := radius + 10
	weClipSq := weClip * weClip

	// Clip everything inside the compass bezel.
	d.Save()
	d.BeginPath().Arc(cx, cy, radius, 0, twoPiF, false).ClosePath()
	seaBg := aeDeepSea
	if ms.zone == protocol.ZoneDungeon {
		seaBg = core.RGB(0x162944)
	}
	d.SetFillColor(seaBg).Fill()
	d.Clip()

	// District, overworld or dungeon geometry.
	arenaR := sim.DefaultArenaRadius * scale
	if idx := world.DistrictAt(pr.originX, pr.originZ); ms.zone == protocol.ZoneHub && idx >= 0 {
		spot := world.FastTravelSpots[idx]
		land := uint32(0x85bc91)
		switch spot.ID {
		case "fjord", "shrine":
			land = 0xcbdcec
		case "sun":
			land = 0xe4bc75
		case "azure":
			land = 0xe9daae
		}
		d.BeginPath().Arc(cx, cy, radius, 0, twoPiF, false).ClosePath().SetFillColor(core.RGB(land)).Fill()
		for _, row := range districtShorelines[spot.ID] {
			x0, y0 := toMap(row.left, row.z)
			x1, y1 := toMap(row.right, row.z)
			d.BeginPath().MoveTo(x0, y0).LineTo(x1, y1).SetStrokeColor(seaBg).SetLineWidth(2*scale + .5).Stroke()
		}
		drawDistrictPlan(d, spot, scale, toMap)
	} else if ms.zone == protocol.ZoneHub {
		// The map and pins share the same origin, zoom and camera rotation.
		d.Save()
		d.Translate(cx, cy)
		if rotate {
			d.Rotate(ms.camYaw)
		}
		d.DrawImageIn(core.ImageSource{Pixels: continentTerrain()}, (-320-pr.originX)*scale, (-320-pr.originZ)*scale, 640*scale, 640*scale)
		d.Restore()
		d.SetFillColor(aeInk.Faded(.34)).FillRect(0, 0, w, h)
		px, py := toMap(0, 0)
		d.BeginPath().Arc(px, py, world.PlazaRadius*scale, 0, twoPiF, false).ClosePath()
		d.SetFillColor(aePaper.Faded(.24)).Fill()
		d.SetStrokeColor(aeBrass.Faded(.72)).SetLineWidth(1.4).Stroke()
		d.BeginPath().Arc(px, py, world.TownSafeRadius*scale, 0, twoPiF, false).ClosePath()
		d.SetStrokeColor(aeFoam.Faded(.4)).SetLineWidth(1).Stroke()
	} else {
		arenaFill := core.RGBA(0x226075, 0.78)
		d.BeginPath().Arc(cx, cy, arenaR, 0, twoPiF, false).ClosePath()
		d.SetFillColor(arenaFill).Fill()
		d.SetStrokeColor(aeFoam.Faded(.22)).SetLineWidth(1).Stroke()
		d.BeginPath().Arc(cx, cy, arenaR*.78, 0, twoPiF, false).ClosePath()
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
			d.BeginPath().Arc(px, py, 5.5, 0, twoPiF, false).ClosePath()
			d.SetFillColor(core.RGBA(0x0f172a, 0.7)).Fill()
			d.SetStrokeColor(pt.color).SetLineWidth(2.0).Stroke()
			d.BeginPath().Arc(px, py, 2.2, 0, twoPiF, false).ClosePath()
			d.SetFillColor(pt.color).Fill()
		}

		for _, g := range world.DistrictPortals {
			x, y := toMap(g.X, g.Z)
			if (x-cx)*(x-cx)+(y-cy)*(y-cy) > rClipSq {
				continue
			}
			size := min(4, max(2, scale*1.8))
			d.BeginPath().Arc(x, y, size, 0, twoPiF, false).ClosePath()
			d.SetFillColor(aeDeepSea).Fill()
			d.SetStrokeColor(core.RGB(districtGateColor(world.FastTravelSpots[g.District].ID))).SetLineWidth(1.5).Stroke()
		}

		// Forgemaster NPC (amber diamond) and Quest Keeper NPC (emerald diamond).
		if filters&mmFilterNPCs != 0 {
			fx, fy := toMap(sim.HubForgeNPCX, sim.HubForgeNPCZ)
			qx, qy := toMap(sim.HubQuestNPCX, sim.HubQuestNPCZ)
			drawDiamond(d, fx, fy, 4.5, core.RGB(0xf59e0b))
			drawDiamond(d, qx, qy, 4.5, core.RGB(0x34d399))
		}

		// Nearby unharvested Profession Gathering Resource Nodes (color-coded by kind).
		if filters&mmFilterGather != 0 {
			for i, gn := range world.GatherNodes {
				if gatheredMask&(1<<uint(i)) != 0 {
					continue
				}
				gx, gy := toMap(gn.X, gn.Z)
				dx, dy := gx-cx, gy-cy
				if dx*dx+dy*dy > rClipSq {
					continue
				}
				drawDiamond(d, gx, gy, 3.2, gatherNodeMapColor(gn.Kind))
			}
		}

		// Active Overworld World Event star beacon & perimeter ring.
		if ms.hasWE {
			wx, wy := toMap(ms.weX, ms.weZ)
			dx, dy := wx-cx, wy-cy
			if dx*dx+dy*dy <= weClipSq {
				wr := ms.weRadius * scale
				d.BeginPath().Arc(wx, wy, wr, 0, twoPiF, false).ClosePath()
				d.SetFillColor(core.RGBA(0xf59e0b, 0.20)).Fill()
				d.SetStrokeColor(core.RGBA(0xfde047, 0.90)).SetLineWidth(1.5).Stroke()
				drawDiamond(d, wx, wy, 5.2, core.RGB(0xfacc15))
			}
		}

		// Quest markers: hand-in givers and tracked quest regions.
		for _, qm := range ms.questMarks {
			qx, qy := toMap(qm.x, qm.z)
			drawQuestMark(d, qx, qy, cx, cy, rClip-6, qm.ready)
		}

		// Nearby wild monsters & world bosses (crimson dots on overworld radar).
		if filters&mmFilterMobs != 0 {
			for _, add := range ms.adds {
				ax, ay := toMap(add[0], add[1])
				dx, dy := ax-cx, ay-cy
				if dx*dx+dy*dy > rClipSq {
					continue
				}
				d.BeginPath().Arc(ax, ay, 2.6, 0, twoPiF, false).ClosePath()
				d.SetFillColor(core.RGB(0xef4444)).Fill()
				d.SetStrokeColor(core.RGB(0xfef2f2)).SetLineWidth(0.9).Stroke()
			}
		}
	} else {
		// Active Boss floor telegraph, in the accessibility palette's color with a per-kind shape cue.
		if ms.teleKind != protocol.TelegraphNone && ms.teleRadius > 0 {
			tx, ty := toMap(ms.teleX, ms.teleZ)
			drawTelegraphMarker(d, tx, ty, ms.teleRadius*scale, ms.teleKind, activeRenderSettings().Palette)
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
				d.BeginPath().Arc(bx, by, 8.5, 0, twoPiF, false).ClosePath()
				d.SetStrokeColor(core.RGB(0xfde047)).SetLineWidth(1.6).Stroke()
			}
			d.BeginPath().Arc(bx, by, 5.2, 0, twoPiF, false).ClosePath()
			d.SetFillColor(core.RGB(0xef4444)).Fill()
			d.SetStrokeColor(core.RGB(0xfef2f2)).SetLineWidth(1.2).Stroke()
		}
	}

	// Allied Hunter Beasts (emerald circle) and Combat Summons (cyan diamond) on radar.
	if filters&mmFilterPets != 0 {
		for _, pet := range ms.pets {
			px, py := toMap(pet.x, pet.z)
			dx, dy := px-cx, py-cy
			if dx*dx+dy*dy > rClipSq {
				continue
			}
			if pet.kind == protocol.PetKindHunterBeast {
				d.BeginPath().Arc(px, py, 3.2, 0, twoPiF, false).ClosePath()
				d.SetFillColor(core.RGB(0x22c55e)).Fill()
				d.SetStrokeColor(core.RGB(0xfef08a)).SetLineWidth(1.0).Stroke()
			} else {
				drawDiamond(d, px, py, 3.3, core.RGB(0x38bdf8))
			}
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
		// Camera forward direction in map space: straight up (-pi/2) when rotated, or world camYaw.
		fwdAngle := float32(-math.Pi / 2)
		if !rotate {
			fwdAngle = float32(math.Atan2(-math.Cos(float64(ms.camYaw)), -math.Sin(float64(ms.camYaw))))
		}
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

	// Compass graduations turn with the terrain. North keeps its single gold kite.
	d.Save()
	d.Translate(cx, cy)
	if rotate {
		d.Rotate(ms.camYaw)
	}
	d.BeginPath().Arc(0, 0, radius, 0, twoPiF, false)
	d.SetStrokeColor(aeInk).SetLineWidth(5).Stroke()
	d.SetStrokeColor(aeBrass).SetLineWidth(1.25).Stroke()
	for i := range 24 {
		length := float32(3)
		if i%6 == 0 {
			length = 7
		}
		d.BeginPath().MoveTo(0, 2-radius).LineTo(0, 2+length-radius).SetStrokeColor(aePaper.Faded(.85)).SetLineWidth(1.4).Stroke()
		d.Rotate(twoPiF / 24)
	}
	d.BeginPath().MoveTo(0, -radius-3).LineTo(4, 6-radius).LineTo(0, 4-radius).LineTo(-4, 6-radius).ClosePath()
	d.SetFillColor(aeBrass).Fill().SetStrokeColor(aeInk).SetLineWidth(1).Stroke()
	d.Restore()
}

// drawTelegraphMarker draws a boss floor telegraph of radius r at (x, y): a translucent fill and ring in the palette's color, plus the kind's shape cue (telegraphShapes) so the kinds stay distinct without color.
func drawTelegraphMarker(d *core.Drawing, x, y, r float32, kind uint8, pal colorPalette) {
	const twoPiF = float32(2 * math.Pi)
	rgb, ok := (a11yParams{Palette: pal}).telegraphRGB(kind)
	if !ok {
		return
	}
	d.BeginPath().Arc(x, y, r, 0, twoPiF, false).ClosePath()
	d.SetFillColor(core.RGBA(rgb, 0.28)).Fill()
	d.SetStrokeColor(core.RGBA(rgb, 0.9)).SetLineWidth(1.4).Stroke()
	cue := core.RGBA(0xffffff, 0.9)
	switch telegraphShape(kind) {
	case "double-ring":
		d.BeginPath().Arc(x, y, r*0.55, 0, twoPiF, false).ClosePath()
		d.SetStrokeColor(cue).SetLineWidth(1.2).Stroke()
	case "crosshair":
		d.BeginPath().MoveTo(x-r, y).LineTo(x+r, y).MoveTo(x, y-r).LineTo(x, y+r)
		d.SetStrokeColor(cue).SetLineWidth(1.2).Stroke()
	case "dashed-rings":
		for i := range 8 {
			a0 := float32(i) * twoPiF / 8
			d.BeginPath().Arc(x, y, r*0.6, a0, a0+twoPiF/16, false)
			d.SetStrokeColor(cue).SetLineWidth(1.2).Stroke()
		}
	}
}

func drawDiamond(d *core.Drawing, x, y, r float32, col core.Color) {
	d.BeginPath().MoveTo(x, y-r).LineTo(x+r, y).LineTo(x, y+r).LineTo(x-r, y).ClosePath()
	d.SetFillColor(col).Fill()
	d.SetStrokeColor(core.RGB(0x0f172a)).SetLineWidth(1.0).Stroke()
}
