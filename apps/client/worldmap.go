package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const (
	worldMapViewportW = float32(580)
	worldMapViewportH = float32(500)
)

var (
	continentMapOnce sync.Once
	continentMapPNG  []byte
)

// continentMapSource lazily bakes a 512x512 hillshaded topographic painted map
// directly from pkg/world's deterministic 640m x 640m four-biome heightfield.
func continentMapSource() core.ImageSource {
	continentMapOnce.Do(func() {
		continentMapPNG = bakeContinentMapPNG()
	})
	return core.ImageSource{Data: continentMapPNG}
}

func bakeContinentMapPNG() []byte {
	const sz = 512
	hm := world.OverworldTerrain()
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))

	const worldMin = -320.0
	const worldSpan = 640.0
	for py := range sz {
		wz := float32(worldMin + (float64(py)+0.5)/float64(sz)*worldSpan)
		for px := range sz {
			wx := float32(worldMin + (float64(px)+0.5)/float64(sz)*worldSpan)
			h := world.GroundHeight(hm, wx, wz)
			hx := world.GroundHeight(hm, wx+2.5, wz) - world.GroundHeight(hm, wx-2.5, wz)
			hz := world.GroundHeight(hm, wx, wz+2.5) - world.GroundHeight(hm, wx, wz-2.5)

			// NW sunlit hillshade for crisp topographic relief.
			nx, ny, nz := -hx*0.32, float32(1.0), -hz*0.32
			nLen := float32(math.Sqrt(float64(nx*nx + ny*ny + nz*nz)))
			nx, ny, nz = nx/nLen, ny/nLen, nz/nLen
			shade := 0.72 + 0.36*(nx*(-0.55)+ny*0.72+nz*(-0.42))
			if shade < 0.56 {
				shade = 0.56
			}
			if shade > 1.15 {
				shade = 1.15
			}

			bw := world.BiomeWeights(wx, wz)
			// Base painterly parchment-atlas palette per biome.
			r := bw[0]*118 + bw[1]*224 + bw[2]*212 + bw[3]*92
			g := bw[0]*168 + bw[1]*236 + bw[2]*142 + bw[3]*156
			b := bw[0]*96 + bw[1]*248 + bw[2]*88 + bw[3]*128

			// Highlight alpine snow ridges & steep canyon cliff faces.
			if h > 11.0 {
				snowT := clampF32Local((h-11.0)/10.0, 0, 1) * (0.35 + 0.65*bw[1])
				r = r*(1-snowT) + 242*snowT
				g = g*(1-snowT) + 247*snowT
				b = b*(1-snowT) + 255*snowT
			}
			slopeSq := (hx*hx + hz*hz) * (0.16 * 0.16)
			if slopeSq > 0.32*0.32 {
				slope := float32(math.Sqrt(float64(slopeSq)))
				rockT := clampF32Local((slope-0.32)*1.5, 0, 0.72)
				rr := float32(154)*(1-bw[2]) + float32(168)*bw[2]
				rg := float32(146)*(1-bw[2]) + float32(102)*bw[2]
				rb := float32(134)*(1-bw[2]) + float32(68)*bw[2]
				r = r*(1-rockT) + rr*rockT
				g = g*(1-rockT) + rg*rockT
				b = b*(1-rockT) + rb*rockT
			}

			// Sanctuary Lake (-16, 40) and Giant Emerald Wetlands Lake (-65, 170).
			slx, slz := wx+16, wz-40
			inSmallLake := slx*slx+slz*slz < 12.6*12.6
			blx, blz := wx+65, wz-170
			bigLakeD2 := blx*blx + blz*blz
			inBigLake := bigLakeD2 < 50.0*50.0 && h < -0.15
			if inSmallLake || inBigLake {
				depth := clampF32Local((-h)*0.45+0.25, 0.1, 1.0)
				r = 46*(1-depth) + 20*depth
				g = 176*(1-depth) + 122*depth
				b = 208*(1-depth) + 178*depth
				shade = 0.96
			} else if bigLakeD2 < 56.0*56.0 && h < 0.75 {
				// Warm sandy shoreline ring.
				r, g, b = 216, 204, 152
			}

			// Sanctuary Town pale ivory circular plaza.
			dTownSq := wx*wx + wz*wz
			if dTownSq < 15.5*15.5 {
				r, g, b = 224, 219, 204
				if dTownSq > 13.8*13.8 {
					r, g, b = 210, 186, 126
				}
			}

			// Main continent limestone roads connecting Sanctuary Town to all 3 outer Statues.
			if !inBigLake && !inSmallLake && dTownSq >= 15.5*15.5 {
				if distToSegmentSq(wx, wz, 0, 0, -158, -145) < 2.6*2.6 ||
					distToSegmentSq(wx, wz, 0, 0, 175, -115) < 2.6*2.6 ||
					distToSegmentSq(wx, wz, 0, 0, 95, 188) < 2.6*2.6 ||
					distToSegmentSq(wx, wz, 0, 0, -55, 135) < 2.4*2.4 {
					r = r*0.35 + 216*0.65
					g = g*0.35 + 204*0.65
					b = b*0.35 + 172*0.65
				}
			}

			// Crisp topographic elevation contour lines every 3.5m.
			if !inBigLake && !inSmallLake && dTownSq >= 16.0*16.0 {
				modH := math.Mod(math.Abs(float64(h)), 3.5)
				if modH < 0.18 || modH > 3.32 {
					shade *= 0.87
				}
			}

			// Subtle parchment vignette near map edges.
			ex := (float64(px)/float64(sz) - 0.5) * 2.0
			ey := (float64(py)/float64(sz) - 0.5) * 2.0
			vig := 1.0 - 0.20*math.Max(0, ex*ex+ey*ey-0.55)
			shade *= float32(vig)

			img.SetRGBA(px, py, color.RGBA{
				R: clampByte(r * shade),
				G: clampByte(g * shade),
				B: clampByte(b * shade),
				A: 255,
			})
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func distToSegmentSq(px, pz, ax, az, bx, bz float32) float32 {
	abx, abz := bx-ax, bz-az
	abLenSq := abx*abx + abz*abz
	if abLenSq <= 1e-6 {
		dx, dz := px-ax, pz-az
		return dx*dx + dz*dz
	}
	t := clampF32Local(((px-ax)*abx+(pz-az)*abz)/abLenSq, 0, 1)
	dx, dz := px-(ax+abx*t), pz-(az+abz*t)
	return dx*dx + dz*dz
}

func clampF32Local(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampByte(v float32) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func (a *clientApp) worldMapTransform() (zoom, panX, panY float32) {
	zoom = a.mapZoom.Get()
	if zoom < 0.8 {
		zoom = 1.0
	}
	return zoom, a.mapPanX.Get(), a.mapPanY.Get()
}

func (a *clientApp) worldToMapScreen(wx, wz, vw, vh float32) (float32, float32) {
	zoom, panX, panY := a.worldMapTransform()
	baseScale := min(vw, vh) / 640.0
	sc := baseScale * zoom
	return vw*0.5 + (wx-panX)*sc, vh*0.5 + (wz-panY)*sc
}

func (a *clientApp) mapScreenToWorld(sx, sy, vw, vh float32) (float32, float32) {
	zoom, panX, panY := a.worldMapTransform()
	baseScale := min(vw, vh) / 640.0
	sc := baseScale * zoom
	return panX + (sx-vw*0.5)/sc, panY + (sy-vh*0.5)/sc
}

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
					if a.renderer.particles != nil && !a.renderer.vfxOff {
						a.renderer.particles.SpawnTeleportWarpPos(wp.X, 0, wp.Z)
					}
					a.worldMapOpen.Set(false)
				}
			},
			StyleFunc: func() core.Style {
				prof := a.profileSig.Get()
				unlocked := prof != nil && prof.WaypointMask&(1<<uint(idx)) != 0
				bg := core.RGBA(0x1f2848, 0.72)
				border := core.RGBA(0xffffff, 0.14)
				if unlocked {
					bg = core.RGBA(0x283562, 0.88)
					border = aeGoldBorder
					if !wp.IsStatue {
						border = core.RGBA(0x7cc8e8, 0.65)
					}
				}
				return core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1,
					BorderColor:    border,
					CornerRadius:   10,
					Padding:        core.Symmetric(6, 10),
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Width:        core.Pt(7),
								Height:       core.Pt(7),
								CornerRadius: 3.5,
								Background: func() core.Color {
									if wp.IsStatue {
										return aeGoldBorder
									}
									return core.RGB(0x63d6c4)
								}(),
							},
						},
						core.Text{
							Content: wp.Name,
							Style:   core.Style{Color: aeIvory, FontSize: 11.5, FontWeight: core.FontWeightSemibold},
						},
					},
				},
				core.Text{
					ContentFunc: func() string {
						prof := a.profileSig.Get()
						if prof != nil && prof.WaypointMask&(1<<uint(idx)) != 0 {
							return "传送"
						}
						return "未解锁"
					},
					Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	// 7 Floating Island Region Chips from Aeloria v3 design
	regionChips := make([]core.Node, len(aeloriaRegions))
	for i, reg := range aeloriaRegions {
		rIdx := i
		region := reg
		regionChips[i] = base.Button{
			TestID: fmt.Sprintf("worldmap-region-%d", rIdx),
			OnPress: func(core.PressEvent) {
				// Pan map toward the region's coordinates
				a.mapPanX.Set((region.mapX - 0.5) * 380)
				a.mapPanY.Set((region.mapY - 0.5) * 340)
				a.mapZoom.Set(1.4)
			},
			Style: core.Style{
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     core.RGBA(0x1f2848, 0.72),
				BorderWidth:    1,
				BorderColor:    core.RGBA(0xffffff, 0.14),
				CornerRadius:   10,
				Padding:        core.Symmetric(5, 9),
			},
			Children: []core.Node{
				core.Text{Content: region.name, Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightSemibold}},
				core.Text{
					ContentFunc: func() string {
						pct := region.explore
						if ac := a.activeAchView(); ac != nil {
							switch rIdx {
							case 0, 1:
								pct = int(ac.BiomePct[0])
							case 2, 5:
								pct = int(ac.BiomePct[1])
							case 3, 6:
								pct = int(ac.BiomePct[2])
							case 4:
								pct = int(ac.BiomePct[3])
							}
						}
						return fmt.Sprintf("%s · %d%%", region.level, pct)
					},
					Style: core.Style{Color: aeGoldText, FontSize: 10, FontWeight: core.FontWeightMedium},
				},
			},
		}
	}

	iconCircleBtn := func(testID string, svg *core.SVG, onPress func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onPress() },
			Style: core.Style{
				Width:          core.Pt(34),
				Height:         core.Pt(34),
				Background:     aeHudDark,
				BorderWidth:    1,
				BorderColor:    core.RGBA(0xffffff, 0.18),
				CornerRadius:   17,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			Children: []core.Node{
				core.Icon{SVG: svg, Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: aeIvory}},
			},
		}
	}

	ctrlBtn := func(testID, label string, onPress func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onPress() },
			Style: core.Style{
				Background:   aeHudDark,
				BorderWidth:  1,
				BorderColor:  core.RGBA(0xffffff, 0.18),
				CornerRadius: 999,
				Padding:      core.Symmetric(6, 12),
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: aeIvory, FontSize: 11.5, FontWeight: core.FontWeightSemibold}},
			},
		}
	}

	legendDot := func(hex uint32, label string) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: core.RGB(hex)}},
				core.Text{Content: label, Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightMedium}},
			},
		}
	}

	// A viewport narrower than the map plus its side panel (a phone) stacks them in a scroll view; the layout is chosen when the map opens.
	narrow := a.viewportSize.Width > 0 && a.viewportSize.Width < worldMapWideMinW

	// Full-viewport Aeloria v3 World Map matching 10_map.png
	return core.View{
		TestID: "worldmap-modal",
		Style: core.Style{
			Position:   core.Absolute,
			Top:        core.Pt(0),
			Right:      core.Pt(0),
			Bottom:     core.Pt(0),
			Left:       core.Pt(0),
			Background: core.RGBA(0x3a7ab8, 0.35),
			Padding:    core.Edges{Top: 18, Right: 22, Bottom: 18, Left: 22},
			Gap:        12,
		},
		Children: []core.Node{
			// Top Floating Bar: Title + Search Pill left | Zoom/Reset + Warm Cream Close X right
			core.View{
				TestID: "worldmap-titlebar",
				Style: core.Style{
					Direction:      core.Row,
					Wrap:           core.Wrap,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Gap:            8,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, Wrap: core.Wrap, FlexShrink: core.Shrink(1), AlignItems: core.AlignCenter, Gap: 12},
						Children: []core.Node{
							core.View{
								Style: core.Style{
									Direction:    core.Row,
									AlignItems:   core.AlignCenter,
									Gap:          8,
									Background:   aeHudDark,
									BorderWidth:  1,
									BorderColor:  aeGoldBorder,
									CornerRadius: 999,
									Padding:      core.Symmetric(7, 16),
								},
								Children: []core.Node{
									core.Icon{SVG: lucide.Map(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: aeGoldText}},
									core.Text{Content: "艾洛利亚 · 世界地图", Style: core.Style{Color: aeIvory, FontSize: 14, FontWeight: core.FontWeightBold}},
									core.Text{Content: "风鸣群岛七大浮空领", Style: core.Style{Color: aeMuted, FontSize: 11.5}},
								},
							},
							core.View{
								Style: core.Style{
									Direction:    core.Row,
									AlignItems:   core.AlignCenter,
									Gap:          6,
									Background:   aeHudDarkLite,
									BorderWidth:  1,
									BorderColor:  core.RGBA(0xffffff, 0.16),
									CornerRadius: 999,
									Padding:      core.Symmetric(6, 14),
								},
								Children: []core.Node{
									core.Icon{SVG: lucide.Compass(), Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: aeGoldText}},
									core.Text{
										ContentFunc: func() string {
											return fmt.Sprintf("拖拽平移 · 滚轮缩放 (%.1f×) · 点击已解锁神像直传", a.mapZoom.Get())
										},
										Style: core.Style{Color: aeMuted, FontSize: 11},
									},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Wrap: core.Wrap, FlexShrink: core.Shrink(1), AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							ctrlBtn("worldmap-zoom-in", "放大 +", func() {
								a.mapZoom.Set(clampF32Local(a.mapZoom.Get()*1.25, 0.8, 3.0))
							}),
							ctrlBtn("worldmap-zoom-out", "缩小 -", func() {
								a.mapZoom.Set(clampF32Local(a.mapZoom.Get()/1.25, 0.8, 3.0))
							}),
							ctrlBtn("worldmap-reset", "居中", func() {
								a.mapZoom.Set(1.0)
								a.mapPanX.Set(0)
								a.mapPanY.Set(0)
							}),
							ctrlBtn("worldmap-clear-pin", "清除标点", func() {
								a.mapPinActive.Set(false)
							}),
							iconCircleBtn("worldmap-close", lucide.X(), func() {
								a.worldMapOpen.Set(false)
							}),
						},
					},
				},
			},

			// Main Split: Left Large Interactive Topographic & Island Map | Right Floating Dark Detail Panel
			worldMapSplit(narrow, core.View{
				Style: core.Style{
					FlexGrow:   1,
					Direction:  core.Row,
					Gap:        16,
					AlignItems: core.AlignStretch,
				},
				Children: []core.Node{
					// Interactive Map Stage with floating bottom-left Legend pill
					core.View{
						Style: core.Style{
							FlexGrow:       1,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
						},
						Children: []core.Node{
							core.View{
								TestID: "worldmap-viewport",
								Style: core.Style{
									Width:  core.Pt(core.Points(worldMapViewportW)),
									Height: core.Pt(core.Points(worldMapViewportH)),
									// A window narrower than the map shows less of it; the map pans and zooms.
									MaxWidth:     core.Pct(100),
									Background:   core.RGB(0x4b93c8),
									BorderWidth:  2,
									BorderColor:  aeGoldBorder,
									CornerRadius: 18,
									Overflow:     core.Hidden,
								},
								OnMouseDown: func(ev core.MouseButtonEvent) {
									if ev.Button == core.MouseButtonLeft {
										a.mapDragging = true
										a.mapDragMoved = false
										a.mapDragStart = ev.Position
										a.mapLastMouse = ev.Position
									}
								},
								OnMouseMove: func(ev core.MouseEvent) {
									if a.mapDragging && ev.PressedButton != core.MouseButtonLeft {
										a.mapDragging = false
									}
									if a.mapDragging {
										if math.Hypot(float64(ev.Position.X-a.mapDragStart.X), float64(ev.Position.Y-a.mapDragStart.Y)) > 4 {
											a.mapDragMoved = true
										}
										zoom := a.mapZoom.Get()
										if zoom < 0.8 {
											zoom = 1.0
										}
										sc := (min(worldMapViewportW, worldMapViewportH) / 640.0) * zoom
										dx := float32(ev.Position.X-a.mapLastMouse.X) / sc
										dy := float32(ev.Position.Y-a.mapLastMouse.Y) / sc
										a.mapPanX.Set(clampF32Local(a.mapPanX.Get()-dx, -260, 260))
										a.mapPanY.Set(clampF32Local(a.mapPanY.Get()-dy, -260, 260))
										a.mapLastMouse = ev.Position
									}
								},
								OnMouseUp: func(ev core.MouseButtonEvent) {
									if ev.Button == core.MouseButtonLeft {
										if a.mapDragging && !a.mapDragMoved {
											a.handleWorldMapClick(float32(ev.Position.X), float32(ev.Position.Y))
										}
										a.mapDragging = false
									}
								},
								OnWheel: func(ev core.WheelEvent) {
									factor := float32(1.0 - ev.Delta.Y*0.002)
									if factor < 0.82 {
										factor = 0.82
									}
									if factor > 1.22 {
										factor = 1.22
									}
									a.mapZoom.Set(clampF32Local(a.mapZoom.Get()*factor, 0.8, 3.0))
								},
								Children: []core.Node{
									core.Image{
										TestID: "worldmap-relief-img",
										Source: continentMapSource(),
										StyleFunc: func() core.Style {
											zoom, panX, panY := a.worldMapTransform()
											baseSz := min(worldMapViewportW, worldMapViewportH)
											imgSz := baseSz * zoom
											sc := baseSz / 640.0 * zoom
											left := worldMapViewportW*0.5 - (320+panX)*sc
											top := worldMapViewportH*0.5 - (320+panY)*sc
											return core.Style{
												Position: core.Absolute,
												Left:     core.Pt(core.Points(left)),
												Top:      core.Pt(core.Points(top)),
												Width:    core.Pt(core.Points(imgSz)),
												Height:   core.Pt(core.Points(imgSz)),
											}
										},
									},
									core.Canvas{
										TestID: "worldmap-canvas",
										Label:  "风起大陆世界地图叠加层",
										Style: core.Style{
											Position: core.Absolute,
											Top:      core.Pt(0),
											Left:     core.Pt(0),
											Width:    core.Pt(core.Points(worldMapViewportW)),
											Height:   core.Pt(core.Points(worldMapViewportH)),
										},
										Draw: func(d *core.Drawing, size core.Size) {
											ms := a.minimap.Get()
											prof := a.profileSig.Get()
											var chestMask, wpMask, skyseedMask, gatherMask uint16
											if prof != nil {
												chestMask = prof.OpenedChestMask
												wpMask = prof.WaypointMask
												skyseedMask = prof.SkyseedMask
												if prof.Professions != nil {
													gatherMask = prof.Professions.GatheredMask
												}
											}
											a.drawWorldMapOverlay(d, float32(size.Width), float32(size.Height), ms, chestMask, wpMask, skyseedMask, gatherMask)
										},
									},
									// Bottom-left floating legend pill inside viewport
									core.View{
										Style: core.Style{
											Position:     core.Absolute,
											Left:         core.Pt(12),
											Bottom:       core.Pt(12),
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Gap:          12,
											Background:   aeHudDark,
											BorderWidth:  1,
											BorderColor:  core.RGBA(0xffffff, 0.16),
											CornerRadius: 999,
											Padding:      core.Symmetric(5, 14),
										},
										Children: []core.Node{
											legendDot(0xf0cd74, "以太方尖碑"),
											legendDot(0x63d6c4, "传送锚点"),
											legendDot(0x7be07b, "灵种"),
											legendDot(0x22c55e, "采集点"),
											legendDot(0xe85a5a, "世界首领"),
										},
									},
								},
							},
						},
					},

					// Right Floating .dark Exploration & Fast-Travel Panel (matches 10_map.png right drawer)
					core.View{
						Style: worldMapNarrow(narrow, core.Style{
							Width:        core.Pt(worldMapPanelW),
							Background:   aeHudDark,
							BorderWidth:  1,
							BorderColor:  core.RGBA(0xffffff, 0.16),
							CornerRadius: 18,
							Padding:      core.All(16),
							Gap:          10,
						}, func(s *core.Style) { s.Width = core.Length{} }),
						Children: []core.Node{
							core.View{
								Style: core.Style{
									Background:   core.RGBA(0xffffff, 0.06),
									BorderWidth:  1,
									BorderColor:  core.RGBA(0xe8c77a, 0.35),
									CornerRadius: 12,
									Padding:      core.All(12),
									Gap:          4,
								},
								Children: []core.Node{
									core.Text{Content: "浮空群岛探索总览", Style: core.Style{Color: aeGoldText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
									core.Text{
										TestID: "worldmap-progress",
										ContentFunc: func() string {
											prof := a.profileSig.Get()
											wps, chests, skyseeds := 1, 0, 0
											if prof != nil {
												wps = popcount16(prof.WaypointMask)
												chests = popcount16(prof.OpenedChestMask)
												skyseeds = popcount16(prof.SkyseedMask)
											}
											total := len(world.Waypoints) + len(world.Chests) + len(world.Skyseeds)
											pct := (wps + chests + skyseeds) * 100 / max(1, total)
											return fmt.Sprintf("总探索度 %d%% · 锚点 %d/%d · 宝箱 %d/%d\n灵种 %d/%d（已获 +%d 体力上限）",
												pct, wps, len(world.Waypoints), chests, len(world.Chests), skyseeds, len(world.Skyseeds), skyseeds*10)
										},
										Style: core.Style{Color: aeIvory, FontSize: 11.5},
									},
								},
							},
							core.Text{Content: "以太方尖碑与传送锚点（点击直传）", Style: core.Style{Color: aeGoldText, FontSize: 12, FontWeight: core.FontWeightBold}},
							core.Scroll{
								Style: worldMapNarrow(narrow, core.Style{FlexGrow: 1}, func(s *core.Style) {
									s.FlexGrow = 0
									s.Height = core.Pt(worldMapNarrowListH)
								}),
								Children: []core.Node{
									core.View{
										Style: core.Style{Gap: 5},
										Children: append(wpButtons, append([]core.Node{
											core.Text{Content: "艾洛利亚 · 七大浮空领", Style: core.Style{Color: aeGoldText, FontSize: 12, FontWeight: core.FontWeightBold, Padding: core.Edges{Top: 8, Bottom: 2}}},
										}, regionChips...)...),
									},
								},
							},
						},
					},
				},
			}),
		},
	}
}

// worldMapWideMinW is the narrowest viewport that holds the map viewport and the side panel next to each other (map, gap, panel and the modal's side padding).
const worldMapWideMinW = core.Points(worldMapViewportW) + 16 + worldMapPanelW + 44

// worldMapPanelW is the width of the world map's side panel; on a narrow viewport it takes the full width instead.
const worldMapPanelW core.Points = 320

// worldMapNarrowListH is the height of the side panel's waypoint list when the panel is stacked under the map and cannot stretch to the map's height.
const worldMapNarrowListH core.Points = 260

// worldMapSplit lays out the map and its side panel: side by side as designed, or on a narrow viewport stacked in a vertical scroll view (the map is then capped at the viewport width, worldMapNarrow, and the panel takes the full width).
func worldMapSplit(narrow bool, split core.View) core.Node {
	if !narrow {
		return split
	}
	split.Style.Direction = core.Column
	split.Style.FlexGrow = 0
	return core.Scroll{TestID: "worldmap-scroll", Style: core.Style{FlexGrow: 1}, Children: []core.Node{split}}
}

// worldMapNarrow returns the designed style s, or on a narrow viewport s after adjust changed its sizing for the stacked layout.
func worldMapNarrow(narrow bool, s core.Style, adjust func(*core.Style)) core.Style {
	if narrow {
		adjust(&s)
	}
	return s
}

func (a *clientApp) handleWorldMapClick(sx, sy float32) {
	prof := a.profileSig.Get()
	var wpMask uint16
	if prof != nil {
		wpMask = prof.WaypointMask
	}
	// Check if click landed near any unlocked Statue/Waypoint -> instant teleport!
	for i, wp := range world.Waypoints {
		if wpMask&(1<<uint(i)) == 0 {
			continue
		}
		wx, wy := a.worldToMapScreen(wp.X, wp.Z, worldMapViewportW, worldMapViewportH)
		if math.Hypot(float64(sx-wx), float64(sy-wy)) <= 16.0 {
			if a.session != nil {
				_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: uint8(i)})
				if a.renderer.particles != nil && !a.renderer.vfxOff {
					a.renderer.particles.SpawnTeleportWarpPos(wp.X, 0, wp.Z)
				}
				a.worldMapOpen.Set(false)
			}
			return
		}
	}
	// Check if click landed near any Profession Gathering Node -> snap exploration pin to it!
	for _, gn := range world.GatherNodes {
		gx, gy := a.worldToMapScreen(gn.X, gn.Z, worldMapViewportW, worldMapViewportH)
		if math.Hypot(float64(sx-gx), float64(sy-gy)) <= 12.0 {
			a.mapPinX.Set(gn.X)
			a.mapPinZ.Set(gn.Z)
			a.mapPinActive.Set(true)
			return
		}
	}
	// Otherwise drop/move the golden custom exploration pin at clicked world coordinates!
	wx, wz := a.mapScreenToWorld(sx, sy, worldMapViewportW, worldMapViewportH)
	wx = clampF32Local(wx, -world.OverworldHalfExtent, world.OverworldHalfExtent)
	wz = clampF32Local(wz, -world.OverworldHalfExtent, world.OverworldHalfExtent)
	a.mapPinX.Set(wx)
	a.mapPinZ.Set(wz)
	a.mapPinActive.Set(true)
}

func (a *clientApp) drawWorldMapOverlay(d *core.Drawing, w, h float32, ms *minimapSnapshot, chestMask, wpMask, skyseedMask, gatherMask uint16) {
	if w <= 10 || h <= 10 {
		return
	}
	zoom, _, _ := a.worldMapTransform()
	sc := (min(w, h) / 640.0) * zoom
	toPt := func(wx, wz float32) (float32, float32) {
		return a.worldToMapScreen(wx, wz, w, h)
	}

	// Region Fog-of-War shroud over outer biomes whose Aether Obelisk hasn't been unlocked yet.
	for _, b := range world.Biomes {
		if b.ID == world.BiomeWindrise {
			continue
		}
		if wpMask&(1<<uint(b.RevealWPID)) != 0 {
			continue
		}
		bx, by := toPt(b.CenterX, b.CenterZ)
		fogR := float32(142.0) * sc
		d.BeginPath().Arc(bx, by, fogR, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(core.RGBA(0x0f172a, 0.56)).Fill()
		d.SetStrokeColor(core.RGBA(0x94a3b8, 0.35)).SetLineWidth(1.5).Stroke()
	}

	// Subtle map grid lines for cartographic polish.
	for g := float32(-240); g <= 240; g += 120 {
		x0, y0 := toPt(g, -320)
		x1, y1 := toPt(g, 320)
		d.BeginPath().MoveTo(x0, y0).LineTo(x1, y1)
		d.SetStrokeColor(core.RGBA(0xf8fafc, 0.08)).SetLineWidth(1).Stroke()
		x0, y0 = toPt(-320, g)
		x1, y1 = toPt(320, g)
		d.BeginPath().MoveTo(x0, y0).LineTo(x1, y1)
		d.SetStrokeColor(core.RGBA(0xf8fafc, 0.08)).SetLineWidth(1).Stroke()
	}

	// 6 Gale updraft rings.
	for _, wc := range world.WindCurrents {
		px, py := toPt(wc.X, wc.Z)
		d.BeginPath().Arc(px, py, max(5.0, wc.Radius*sc*1.1), 0, float32(2*math.Pi), false).ClosePath()
		d.SetStrokeColor(core.RGBA(0x34d399, 0.85)).SetLineWidth(1.6).Stroke()
	}

	// Three northern dungeon wing portals in Sanctuary Town.
	portals := [3][2]float32{
		{sim.HubPortalX, sim.HubPortalZ},
		{sim.FrostPortalX, sim.FrostPortalZ},
		{sim.AstralPortalX, sim.AstralPortalZ},
	}
	for _, p := range portals {
		px, py := toPt(p[0], p[1])
		d.BeginPath().Arc(px, py, 4.8, 0, float32(2*math.Pi), false).ClosePath()
		d.SetStrokeColor(core.RGB(0x38bdf8)).SetLineWidth(1.8).Stroke()
	}

	// 16 Overworld Treasure Chests.
	for i, ch := range world.Chests {
		px, py := toPt(ch.X, ch.Z)
		col := core.RGB(0xfbbf24)
		if chestMask&(1<<uint(i)) != 0 {
			col = core.RGBA(0x64748b, 0.45)
		}
		d.BeginPath().Rect(px-3.5, py-3.5, 7, 7).ClosePath()
		d.SetFillColor(col).Fill()
		d.SetStrokeColor(core.RGBA(0x0f172a, 0.8)).SetLineWidth(1).Stroke()
	}

	// 12 Collectible Skyseeds (emerald-cyan glowing star diamonds).
	for i, oc := range world.Skyseeds {
		if skyseedMask&(1<<uint(i)) != 0 {
			continue
		}
		px, py := toPt(oc.X, oc.Z)
		drawDiamond(d, px, py, 5.2, core.RGB(0x2dd4bf))
		d.BeginPath().Arc(px, py, 7.5, 0, float32(2*math.Pi), false).ClosePath()
		d.SetStrokeColor(core.RGBA(0x5eead4, 0.55)).SetLineWidth(1.1).Stroke()
	}

	// 12 Overworld Profession Gathering Nodes (color-coded diamonds; dimmed when harvested).
	for i, gn := range world.GatherNodes {
		px, py := toPt(gn.X, gn.Z)
		col := gatherNodeMapColor(gn.Kind)
		if gatherMask&(1<<uint(i)) != 0 {
			col = core.RGBA(0x64748b, 0.48)
		}
		drawDiamond(d, px, py, 4.4, col)
	}

	// Wild monsters & World Bosses.
	for _, camp := range world.MonsterCamps {
		px, py := toPt(camp.X, camp.Z)
		if camp.MaxHP >= 1000 {
			// World Boss crimson-gold emblem.
			drawDiamond(d, px, py, 7.5, core.RGB(0xef4444))
			d.BeginPath().Arc(px, py, 10.5, 0, float32(2*math.Pi), false).ClosePath()
			d.SetStrokeColor(core.RGB(0xfca5a5)).SetLineWidth(1.5).Stroke()
		} else {
			d.BeginPath().Arc(px, py, 3.0, 0, float32(2*math.Pi), false).ClosePath()
			d.SetFillColor(core.RGBA(0xf87171, 0.82)).Fill()
		}
	}

	// 8 Aether Obelisks & Teleport Waypoints.
	for i, wp := range world.Waypoints {
		px, py := toPt(wp.X, wp.Z)
		unlocked := wpMask&(1<<uint(i)) != 0
		if wp.IsStatue {
			col := core.RGB(0x94a3b8)
			if unlocked {
				col = core.RGB(0xfbbf24)
			}
			drawDiamond(d, px, py, 9.0, col)
			d.BeginPath().Arc(px, py, 11.5, 0, float32(2*math.Pi), false).ClosePath()
			d.SetStrokeColor(core.RGBA(0xfef08a, 0.85)).SetLineWidth(1.5).Stroke()
		} else {
			col := core.RGB(0x94a3b8)
			if unlocked {
				col = core.RGB(0x38bdf8)
			}
			drawDiamond(d, px, py, 6.8, col)
		}
	}

	// Live Overworld World Event pulsing beacon & zone ring.
	if a.hasSnap && a.lastSnap.Zone == protocol.ZoneHub && a.lastSnap.WorldEvent != nil && a.lastSnap.WorldEvent.Active {
		we := a.lastSnap.WorldEvent
		wx, wy := toPt(we.X, we.Z)
		d.BeginPath().Arc(wx, wy, 15.0, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(core.RGBA(0xf59e0b, 0.24)).Fill()
		d.SetStrokeColor(core.RGB(0xfde047)).SetLineWidth(2.0).Stroke()
		drawDiamond(d, wx, wy, 8.2, core.RGB(0xfacc15))
	}

	// Custom Golden Exploration Pin + path line from local player.
	var playerSX, playerSY float32
	hasPlayer := false
	if ms != nil {
		for _, p := range ms.players {
			px, py := toPt(p.x, p.z)
			if p.isLocal {
				playerSX, playerSY, hasPlayer = px, py, true
			}
		}
	}
	if a.mapPinActive.Get() {
		pinX, pinY := toPt(a.mapPinX.Get(), a.mapPinZ.Get())
		if hasPlayer {
			d.BeginPath().MoveTo(playerSX, playerSY).LineTo(pinX, pinY)
			d.SetStrokeColor(core.RGBA(0xfde047, 0.65)).SetLineWidth(1.8).Stroke()
		}
		d.BeginPath().Arc(pinX, pinY, 8.5, 0, float32(2*math.Pi), false).ClosePath()
		d.SetFillColor(core.RGBA(0xf59e0b, 0.35)).Fill()
		d.SetStrokeColor(core.RGB(0xfef08a)).SetLineWidth(2.0).Stroke()
		drawDiamond(d, pinX, pinY, 5.2, core.RGB(0xfef08a))
	}

	// Players + Local player facing cone.
	if ms != nil {
		for _, p := range ms.players {
			px, py := toPt(p.x, p.z)
			if p.isLocal {
				// Camera/facing wedge.
				fwdX := float32(math.Sin(float64(ms.camYaw)))
				fwdY := float32(math.Cos(float64(ms.camYaw)))
				d.BeginPath().
					MoveTo(px, py).
					LineTo(px-fwdX*16-fwdY*8, py-fwdY*16+fwdX*8).
					LineTo(px-fwdX*16+fwdY*8, py-fwdY*16-fwdX*8).
					ClosePath()
				d.SetFillColor(core.RGBA(0xfef08a, 0.32)).Fill()

				d.BeginPath().Arc(px, py, 6.2, 0, float32(2*math.Pi), false).ClosePath()
				d.SetFillColor(core.RGB(0xfef08a)).Fill()
				d.SetStrokeColor(core.RGB(0x0f172a)).SetLineWidth(1.6).Stroke()
			} else {
				d.BeginPath().Arc(px, py, 4.5, 0, float32(2*math.Pi), false).ClosePath()
				d.SetFillColor(core.RGB(0x38bdf8)).Fill()
			}
		}
	}
}

func popcount16(v uint16) int {
	n := 0
	for v != 0 {
		n += int(v & 1)
		v >>= 1
	}
	return n
}

func cardinalLabel(camYaw float32) string {
	// Camera orbits behind the hero looking toward (-sin(yaw), -cos(yaw)).
	return cardinalFromVector(-float32(math.Sin(float64(camYaw))), -float32(math.Cos(float64(camYaw))))
}

func cardinalFromVector(dx, dz float32) string {
	// World -Z = North, +X = East, +Z = South, -X = West.
	ang := math.Atan2(float64(dx), float64(-dz)) // 0 = North, +pi/2 = East
	if ang < 0 {
		ang += 2 * math.Pi
	}
	idx := int(math.Round(ang/(math.Pi/4.0))) % 8
	dirs := [8]string{"北 N", "东北 NE", "东 E", "东南 SE", "南 S", "西南 SW", "西 W", "西北 NW"}
	return dirs[idx]
}
