package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

type partyMemberVM struct {
	peer        netplay.PeerID
	name        string
	classIdx    uint8
	hp          int32
	maxHP       int32
	shield      int32
	threat      int32
	threatPct   uint8
	hasAggro    bool
	damage      int32
	healing     int32
	damageTaken int32
	overhealing int32
	critHits    uint16
	totalHits   uint16
	selected    bool
	shielded    bool
	cursed      bool
	down        bool
}

func bagItemCount(prof *protocol.ProfileUpdate, itemID string) int {
	if prof == nil {
		return 0
	}
	n := 0
	for _, bi := range prof.Bag {
		if bi.ItemID == itemID {
			n += int(bi.Count)
		}
	}
	return n
}

func fillPercent(cur, maxVal int32) float32 {
	if maxVal <= 0 || cur <= 0 {
		return 0
	}
	p := float32(cur) / float32(maxVal) * 100
	if p > 100 {
		return 100
	}
	return p
}

// bossCastColor fills the boss cast bar: bright yellow while the cast can be interrupted, orange while it cannot.
func bossCastColor(interruptible bool) core.Color {
	if interruptible {
		return core.RGB(0xfacc15)
	}
	return core.RGB(0xf97316)
}

// cooldownSweepTracker turns the snapshot's remaining cooldown per action slot into the sweep fraction the action bar draws. The full length of a running cooldown is the remaining time seen when it started (talents, ranks and haste change it, and the server reports the result), so the sweep starts full and drains to empty; before a start is seen it falls back to the ability table's base cooldown.
type cooldownSweepTracker struct {
	total [protocol.AbilitySlots]float32
	last  [protocol.AbilitySlots]float32
}

// fraction returns how much of slot's cooldown is still to run, 0..1, given the snapshot's remaining seconds and the ability's base cooldown.
func (t *cooldownSweepTracker) fraction(slot int, remaining, base float32) float32 {
	if slot < 0 || slot >= protocol.AbilitySlots || remaining <= 0 {
		if slot >= 0 && slot < protocol.AbilitySlots {
			t.total[slot], t.last[slot] = 0, 0
		}
		return 0
	}
	if t.total[slot] == 0 {
		// First sight of this cooldown: the base length when it is longer, else what is left now.
		t.total[slot] = max(base, remaining)
	} else if remaining > t.last[slot]+0.05 {
		// The cooldown restarted (or was extended) since the last snapshot.
		t.total[slot] = remaining
	}
	t.last[slot] = remaining
	return min(1, remaining/t.total[slot])
}

// slotBaseCooldown is the active class's base cooldown of action slot idx in seconds (0 when it has none).
func (a *clientApp) slotBaseCooldown(idx int) float32 {
	if idx < 0 || idx >= protocol.AbilitySlots {
		return 0
	}
	sk := a.bundle.ClassByIndex(a.activeClassIdx()).Skills[idx]
	for _, ab := range a.bundle.Abilities.Abilities {
		if ab.ID == sk.ID {
			return float32(ab.Cooldown.Seconds())
		}
	}
	return 0
}

// slotLacksMana reports whether the player's mana in the snapshot is below the mana cost of action slot idx.
func (a *clientApp) slotLacksMana(idx int, vm *hudViewModel) bool {
	if vm == nil || !vm.connected || idx < 0 || idx >= protocol.AbilitySlots || vm.selfMaxMP <= 0 {
		return false
	}
	cost := a.bundle.ClassByIndex(a.activeClassIdx()).Skills[idx].ManaCost
	return cost > 0 && float64(vm.selfMana) < cost
}

// targetOfTargetFrame shows, inside the target frame, which player the target is attacking and that player's health; it turns red when the target is attacking the local player.
func (a *clientApp) targetOfTargetFrame() core.Node {
	return core.Show{
		When: func() bool { return a.hud.Get().totName != "" },
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID: "target-of-target-frame",
				Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Padding: core.Edges{Top: 1}},
				Children: []core.Node{
					core.Text{
						TestID: "target-of-target-name",
						ContentFunc: func() string {
							vm := a.hud.Get()
							if vm.totSelf {
								return "目标的目标：你"
							}
							return "目标的目标：" + vm.totName
						},
						StyleFunc: func() core.Style {
							col := core.RGB(0xcbd5e1)
							if a.hud.Get().totSelf {
								col = core.RGB(0xfca5a5)
							}
							return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightSemibold, FlexGrow: 1}
						},
					},
					core.View{
						TestID: "target-of-target-hp-bar",
						Style:  core.Style{Width: core.Pt(96), Height: core.Pt(6), Background: core.RGBA(0x1e293b, 0.96), CornerRadius: 3, Overflow: core.Hidden},
						Children: []core.Node{
							core.View{
								StyleFunc: func() core.Style {
									vm := a.hud.Get()
									return core.Style{Width: core.Pt(core.Points(96 * fillPercent(vm.totHP, vm.totMaxHP) / 100)), Height: core.Pt(6), Background: core.RGB(0x22c55e)}
								},
							},
						},
					},
				},
			}
		},
	}
}

func (a *clientApp) hudOverlay(cx *core.Scope) core.Node {
	panel := core.Style{
		Background:   core.RGBA(0x0f172a, 0.80),
		BorderWidth:  1,
		BorderColor:  core.RGBA(0x475569, 0.42),
		CornerRadius: 10,
		Padding:      core.Symmetric(8, 12),
		Gap:          4,
	}
	textStyle := func(size core.Points, color core.Color) core.Style {
		return core.Style{Color: color, FontSize: size, FontWeight: core.FontWeightSemibold}
	}

	partyRow := func(idx int) core.Node {
		return core.Show{
			When: func() bool { return idx < len(a.hud.Get().partyMembers) },
			Then: func(*core.Scope) core.Node {
				return base.Button{
					TestID: fmt.Sprintf("party-member-%d", idx),
					OnPress: func(core.PressEvent) {
						members := a.hud.Get().partyMembers
						if idx < len(members) {
							a.allyTarget = members[idx].peer
						}
					},
					StyleFunc: func() core.Style {
						members := a.hud.Get().partyMembers
						border := core.RGBA(0x334155, 0.65)
						if idx < len(members) && members[idx].selected {
							border = core.RGB(0x4ade80)
						}
						return core.Style{
							Width:        core.Pt(218),
							Background:   core.RGBA(0x0f172a, 0.82),
							BorderWidth:  1.2,
							BorderColor:  border,
							CornerRadius: 8,
							Padding:      core.Symmetric(5, 8),
							Gap:          3,
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										members := a.hud.Get().partyMembers
										if idx >= len(members) {
											return ""
										}
										m := members[idx]
										badges := ""
										if m.hasAggro {
											badges += " [仇]"
										}
										if m.shield > 0 {
											badges += fmt.Sprintf(" [盾%d]", m.shield)
										} else if m.shielded {
											badges += " [盾]"
										}
										if m.cursed {
											badges += " [咒]"
										}
										if m.down {
											badges += " [倒]"
										}
										return fmt.Sprintf("F%d %s%s", idx+1, m.name, badges)
									},
									Style: textStyle(11, core.RGB(0xf1f5f9)),
								},
								core.Text{
									ContentFunc: func() string {
										members := a.hud.Get().partyMembers
										if idx >= len(members) {
											return ""
										}
										m := members[idx]
										if m.threatPct > 0 {
											return fmt.Sprintf("%d/%d · 仇%d%%", m.hp, m.maxHP, m.threatPct)
										}
										return fmt.Sprintf("%d/%d · 仇%d", m.hp, m.maxHP, m.threat)
									},
									Style: textStyle(10, core.RGB(0x94a3b8)),
								},
							},
						},
						core.View{
							Style: core.Style{
								Width:        core.Pt(200),
								Height:       core.Pt(7),
								Background:   core.RGBA(0x1e293b, 0.95),
								CornerRadius: 4,
								Overflow:     core.Hidden,
							},
							Children: []core.Node{
								core.View{
									StyleFunc: func() core.Style {
										members := a.hud.Get().partyMembers
										if idx >= len(members) {
											return core.Style{Height: core.Pt(7)}
										}
										m := members[idx]
										pct := fillPercent(m.hp, m.maxHP)
										col := core.RGB(0x22c55e)
										if pct < 35 {
											col = core.RGB(0xef4444)
										} else if pct < 65 {
											col = core.RGB(0xf59e0b)
										}
										return core.Style{
											Width:      core.Pt(core.Points(200 * pct / 100)),
											Height:     core.Pt(7),
											Background: col,
										}
									},
								},
							},
						},
					},
				}
			},
		}
	}

	iconFill := core.Style{
		Position: core.Absolute,
		Top:      core.Pt(0),
		Right:    core.Pt(0),
		Bottom:   core.Pt(0),
		Left:     core.Pt(0),
	}

	const actionBtnSize = core.Points(46)
	cdSweep := &cooldownSweepTracker{}

	skillSlot := func(idx int) core.Node {
		isOrbE := idx == 4
		isOrbQ := idx == 5
		if isOrbE || isOrbQ {
			slotSize := core.Points(48)
			radius := core.Points(24)
			if isOrbQ {
				slotSize = 58
				radius = 29
			}
			return core.View{
				TestID: fmt.Sprintf("skill-btn-%d", idx+1),
				Role:   core.RoleButton,
				OnPress: func(core.PressEvent) {
					a.pendingCastSlot = uint8(idx + 1)
				},
				OnMouseEnter: func(core.MouseEvent) {
					a.hoveredSkill.Set(idx)
				},
				OnMouseLeave: func(core.MouseEvent) {
					if a.hoveredSkill.Get() == idx {
						a.hoveredSkill.Set(-1)
					}
				},
				Style: core.Style{
					Width:      core.Pt(slotSize),
					AlignItems: core.AlignCenter,
					Gap:        2,
				},
				Children: []core.Node{
					core.View{
						StyleFunc: func() core.Style {
							vm := a.hud.Get()
							border := aeViolet
							bg := core.RGBA(0x0e152c, 0.86)
							bw := core.Points(2.0)
							if isOrbQ {
								border = aeGold
								bg = core.RGB(0x3b2c6e)
								bw = 2.8
							}
							if vm.castSlot == uint8(idx+1) {
								border = aeGold
								bw = 2.8
							} else if vm.cooldowns[idx] > 0.05 {
								border = core.RGBA(0xf3d48a, 0.28)
							}
							return core.Style{
								Width:          core.Pt(slotSize),
								Height:         core.Pt(slotSize),
								Background:     bg,
								BorderWidth:    bw,
								BorderColor:    border,
								CornerRadius:   radius,
								Overflow:       core.Hidden,
								JustifyContent: core.JustifyCenter,
								AlignItems:     core.AlignCenter,
							}
						},
						Children: []core.Node{
							core.Show{
								When: func() bool { return isOrbE },
								Then: func(*core.Scope) core.Node {
									return core.Icon{SVG: lucide.Shield(), Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), Color: aeViolet}}
								},
								Else: func(*core.Scope) core.Node {
									return core.Text{
										TestID: "skill-energy",
										ContentFunc: func() string {
											vm := a.hud.Get()
											if vm.selfEnergy >= 99.5 {
												return "100%"
											}
											return fmt.Sprintf("%.0f%%", vm.selfEnergy)
										},
										StyleFunc: func() core.Style {
											col := aeNavyIvory
											if a.hud.Get().selfEnergy >= 99.5 {
												col = aeGold
											}
											return core.Style{Color: col, FontSize: 13, FontWeight: core.FontWeightBold}
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.hud.Get().cooldowns[idx] > 0.05 },
								Then: func(*core.Scope) core.Node {
									return core.View{
										PointerEvents: core.PointerEventsNone,
										Style: core.Style{
											Position:       core.Absolute,
											Top:            core.Pt(0),
											Right:          core.Pt(0),
											Bottom:         core.Pt(0),
											Left:           core.Pt(0),
											Background:     core.RGBA(0x04030a, 0.18),
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
										},
										Children: []core.Node{
											core.View{
												TestID: fmt.Sprintf("skill-cd-sweep-%d", idx+1),
												StyleFunc: func() core.Style {
													frac := cdSweep.fraction(idx, a.hud.Get().cooldowns[idx], a.slotBaseCooldown(idx))
													return core.Style{
														Position:   core.Absolute,
														Left:       core.Pt(0),
														Right:      core.Pt(0),
														Bottom:     core.Pt(0),
														Height:     core.Pct(frac * 100),
														Background: core.RGBA(0x04030a, 0.62),
													}
												},
											},
											core.Text{
												TestID: fmt.Sprintf("skill-%d", idx+1),
												ContentFunc: func() string {
													cd := a.hud.Get().cooldowns[idx]
													if cd >= 10 {
														return fmt.Sprintf("%.0f", cd)
													}
													return fmt.Sprintf("%.1f", cd)
												},
												Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 13.5, FontWeight: core.FontWeightBold},
											},
										},
									}
								},
							},
						},
					},
					core.Text{
						ContentFunc: func() string { return a.inputHint(fmt.Sprintf("skill%d", idx+1)) },
						Style:       core.Style{Color: aeSoft, FontSize: 10, FontWeight: core.FontWeightBold},
					},
				},
			}
		}

		slotSize := actionBtnSize
		radius := core.Points(8)
		return core.View{
			TestID: fmt.Sprintf("skill-btn-%d", idx+1),
			Role:   core.RoleButton,
			OnPress: func(core.PressEvent) {
				a.pendingCastSlot = uint8(idx + 1)
			},
			OnMouseEnter: func(core.MouseEvent) {
				a.hoveredSkill.Set(idx)
			},
			OnMouseLeave: func(core.MouseEvent) {
				if a.hoveredSkill.Get() == idx {
					a.hoveredSkill.Set(-1)
				}
			},
			StyleFunc: func() core.Style {
				vm := a.hud.Get()
				border := aeHudGoldStrong
				bw := core.Points(1.2)
				if vm.castSlot == uint8(idx+1) {
					border = aeGold
					bw = 2.6
				} else if vm.cooldowns[idx] > 0.05 {
					border = core.RGBA(0xf3d48a, 0.25)
				}
				return core.Style{
					Width:        core.Pt(slotSize),
					Height:       core.Pt(slotSize),
					Background:   core.RGBA(0x0a1224, 0.90),
					BorderWidth:  bw,
					BorderColor:  border,
					CornerRadius: radius,
					Overflow:     core.Hidden,
				}
			},
			Children: []core.Node{
				core.Image{
					SourceFunc: func() core.ImageSource {
						return skillIconSource(a.activeClassIdx(), idx)
					},
					Style: iconFill,
				},
				// Top-right classic MMO keybind badge
				core.View{
					PointerEvents: core.PointerEventsNone,
					Style: core.Style{
						Position:     core.Absolute,
						Top:          core.Pt(1),
						Right:        core.Pt(2),
						Background:   core.RGBA(0x05040a, 0.72),
						CornerRadius: 2,
						Padding:      core.Symmetric(0, 3),
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string { return a.inputHint(fmt.Sprintf("skill%d", idx+1)) },
							Style:       core.Style{Color: core.RGB(0xf8fafc), FontSize: 9.5, FontWeight: core.FontWeightBold},
						},
					},
				},
				// Bottom-right combo micro-badge for Slot 1
				core.Show{
					When: func() bool {
						return idx == 0 && a.hud.Get().comboStep > 0
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Bottom:       core.Pt(1),
								Right:        core.Pt(1),
								Background:   core.RGBA(0x05040a, 0.80),
								CornerRadius: 2,
								Padding:      core.Symmetric(0, 3),
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										return fmt.Sprintf("%d/3", a.hud.Get().comboStep)
									},
									Style: core.Style{Color: core.RGB(0xfde047), FontSize: 9, FontWeight: core.FontWeightBold},
								},
							},
						}
					},
				},
				// Not enough mana for the skill: a blue wash over the icon, driven by the snapshot's mana.
				core.Show{
					When: func() bool { return a.slotLacksMana(idx, a.hud.Get()) },
					Then: func(*core.Scope) core.Node {
						return core.View{
							TestID:        fmt.Sprintf("skill-nomana-%d", idx+1),
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:   core.Absolute,
								Top:        core.Pt(0),
								Right:      core.Pt(0),
								Bottom:     core.Pt(0),
								Left:       core.Pt(0),
								Background: core.RGBA(0x1d4ed8, 0.45),
							},
						}
					},
				},
				// Cooldown / GCD veil: a light veil for the global cooldown, and a dark sweep whose height is the part of the skill's cooldown still to run, with a bold center timer.
				core.Show{
					When: func() bool {
						vm := a.hud.Get()
						return vm.cooldowns[idx] > 0.05 || vm.selfGCD > 0.05
					},
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							StyleFunc: func() core.Style {
								vm := a.hud.Get()
								alpha := float32(0.18)
								if vm.cooldowns[idx] <= 0.05 {
									alpha = 0.42
								}
								return core.Style{
									Position:       core.Absolute,
									Top:            core.Pt(0),
									Right:          core.Pt(0),
									Bottom:         core.Pt(0),
									Left:           core.Pt(0),
									Background:     core.RGBA(0x04030a, alpha),
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								}
							},
							Children: []core.Node{
								core.Show{
									When: func() bool { return a.hud.Get().cooldowns[idx] > 0.05 },
									Then: func(*core.Scope) core.Node {
										return core.View{
											TestID: fmt.Sprintf("skill-cd-sweep-%d", idx+1),
											StyleFunc: func() core.Style {
												frac := cdSweep.fraction(idx, a.hud.Get().cooldowns[idx], a.slotBaseCooldown(idx))
												return core.Style{
													Position:   core.Absolute,
													Left:       core.Pt(0),
													Right:      core.Pt(0),
													Bottom:     core.Pt(0),
													Height:     core.Pct(frac * 100),
													Background: core.RGBA(0x04030a, 0.62),
												}
											},
										}
									},
								},
								core.Text{
									TestID: fmt.Sprintf("skill-%d", idx+1),
									ContentFunc: func() string {
										vm := a.hud.Get()
										cd := vm.cooldowns[idx]
										if cd <= 0.05 {
											return ""
										}
										if cd >= 10 {
											return fmt.Sprintf("%.0f", cd)
										}
										return fmt.Sprintf("%.1f", cd)
									},
									Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 13.5, FontWeight: core.FontWeightBold},
								},
							},
						}
					},
				},
			},
		}
	}

	potionSlot := func(testID, keyLabel, itemID string, hoverIdx int, onPress func()) core.Node {
		return core.View{
			TestID: testID,
			Role:   core.RoleButton,
			OnPress: func(core.PressEvent) {
				onPress()
			},
			OnMouseEnter: func(core.MouseEvent) {
				a.hoveredSkill.Set(hoverIdx)
			},
			OnMouseLeave: func(core.MouseEvent) {
				if a.hoveredSkill.Get() == hoverIdx {
					a.hoveredSkill.Set(-1)
				}
			},
			Style: core.Style{
				Width:        core.Pt(actionBtnSize),
				Height:       core.Pt(actionBtnSize),
				Background:   core.RGBA(0x0a1224, 0.90),
				BorderWidth:  1.2,
				BorderColor:  aeHudGoldStrong,
				CornerRadius: 8,
				Overflow:     core.Hidden,
			},
			Children: []core.Node{
				core.Image{
					Source: itemIconSource(itemID),
					Style:  iconFill,
				},
				core.View{
					PointerEvents: core.PointerEventsNone,
					Style: core.Style{
						Position:     core.Absolute,
						Top:          core.Pt(1),
						Right:        core.Pt(2),
						Background:   core.RGBA(0x05040a, 0.72),
						CornerRadius: 2,
						Padding:      core.Symmetric(0, 3),
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if hoverIdx == 6 {
									return a.inputHint("use_hp")
								}
								return a.inputHint("use_mp")
							},
							Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 9.5, FontWeight: core.FontWeightBold},
						},
					},
				},
				core.View{
					PointerEvents: core.PointerEventsNone,
					Style: core.Style{
						Position:     core.Absolute,
						Bottom:       core.Pt(1),
						Right:        core.Pt(2),
						Background:   core.RGBA(0x05040a, 0.78),
						CornerRadius: 2,
						Padding:      core.Symmetric(0, 3),
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								return fmt.Sprintf("%d", bagItemCount(a.profileSig.Get(), itemID))
							},
							Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10, FontWeight: core.FontWeightBold},
						},
					},
				},
				// Shared HP/MP Potion cooldown veil + countdown
				core.Show{
					When: func() bool { return a.hud.Get().selfPotionCD > 0.05 },
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:       core.Absolute,
								Top:            core.Pt(0),
								Right:          core.Pt(0),
								Bottom:         core.Pt(0),
								Left:           core.Pt(0),
								Background:     core.RGBA(0x04030a, 0.72),
								JustifyContent: core.JustifyCenter,
								AlignItems:     core.AlignCenter,
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										cd := a.hud.Get().selfPotionCD
										if cd >= 10 {
											return fmt.Sprintf("%.0f", cd)
										}
										return fmt.Sprintf("%.1f", cd)
									},
									Style: core.Style{Color: core.RGB(0x7dd3fc), FontSize: 12.5, FontWeight: core.FontWeightBold},
								},
							},
						}
					},
				},
			},
		}
	}

	microIconBtn := func(testID, tip string, size core.Points, svgFn func() *core.SVG, active func() bool, highlightGold bool, badgeDot func() bool, onPress func()) core.Node {
		iconSz := size - 15
		if iconSz < 16 {
			iconSz = 16
		}
		return core.View{
			TestID: testID,
			Role:   core.RoleButton,
			OnPress: func(core.PressEvent) {
				onPress()
			},
			OnMouseEnter: func(core.MouseEvent) {
				a.hoveredDock.Set(tip)
			},
			OnMouseLeave: func(core.MouseEvent) {
				if a.hoveredDock.Get() == tip {
					a.hoveredDock.Set("")
				}
			},
			StyleFunc: func() core.Style {
				bg := core.RGBA(0x0e152c, 0.84)
				border := core.RGBA(0xf3d48a, 0.45)
				bw := core.Points(1)
				if highlightGold {
					bg = aeGold
					border = aeGold
				} else if active != nil && active() {
					bg = core.RGBA(0xf3d48a, 0.22)
					border = aeGoldText
					bw = 1.4
				}
				return core.Style{
					Width:          core.Pt(size),
					Height:         core.Pt(size),
					Background:     bg,
					BorderWidth:    bw,
					BorderColor:    border,
					CornerRadius:   9,
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
					Overflow:       core.Hidden,
				}
			},
			Children: []core.Node{
				core.Icon{
					SVGFunc: svgFn,
					Label:   tip,
					StyleFunc: func() core.Style {
						col := aeGoldText
						if highlightGold {
							col = aeGoldBtnText
						} else if active != nil && active() {
							col = aeIvory
						}
						return core.Style{
							Width:  core.Pt(iconSz),
							Height: core.Pt(iconSz),
							Color:  col,
						}
					},
				},
				core.Show{
					When: func() bool { return badgeDot != nil && badgeDot() },
					Then: func(*core.Scope) core.Node {
						return core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Top:          core.Pt(3),
								Right:        core.Pt(3),
								Width:        core.Pt(6),
								Height:       core.Pt(6),
								CornerRadius: 3,
								Background:   aeGold,
							},
						}
					},
				},
			},
		}
	}

	chatTabBtn := func(idx int, label string) core.Node {
		return base.Button{
			TestID: fmt.Sprintf("chat-tab-%d", idx),
			OnPress: func(core.PressEvent) {
				a.chatTab.Set(idx)
			},
			StyleFunc: func() core.Style {
				active := a.chatTab.Get() == idx
				bg := core.RGBA(0x0e152c, 0.52)
				border := core.RGBA(0xffffff, 0.14)
				if active {
					bg = aeHudDark
					border = aeHudGoldStrong
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  border,
					CornerRadius: 999,
					Padding:      core.Symmetric(2, 10),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeMuted
						if a.chatTab.Get() == idx {
							col = aeGoldText
						}
						return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	resolveChatRows := func() []chatLineItem {
		vm := a.hud.Get()
		return chatRowsForTab(a.chatTab.Get(), vm.chatItems, vm.combatItems, 6)
	}

	chatRowNode := func(rowIdx int) core.Node {
		return core.Show{
			When: func() bool { return rowIdx < len(resolveChatRows()) },
			Then: func(*core.Scope) core.Node {
				return core.Text{
					ContentFunc: func() string {
						rows := resolveChatRows()
						if rowIdx >= len(rows) {
							return ""
						}
						return chatRowText(rows[rowIdx])
					},
					StyleFunc: func() core.Style {
						rows := resolveChatRows()
						col := core.RGB(0xe2e8f0)
						if rowIdx < len(rows) {
							switch rows[rowIdx].kind {
							case 0:
								col = core.RGB(0xfcd34d)
							case 1:
								col = core.RGB(0x93c5fd)
							case 2:
								col = core.RGB(0xfda4af)
							}
						}
						return core.Style{
							Color:         col,
							FontSize:      a.a11yParams().ChatFontSize,
							FontWeight:    core.FontWeightMedium,
							NumberOfLines: 2,
							TextOverflow:  core.EllipsizeTail,
						}
					},
				}
			},
		}
	}

	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		StyleFunc: func() core.Style {
			topPad := core.Points(14) + desktop.TitleBar(cx).Top
			if a.a11yParams().UIScale != 1 {
				// Accessibility UI scale: lay the HUD out at viewport/scale and scale it back up from the top-left corner.
				st := a.uiScaleStyle()
				st.Padding = core.Edges{Top: topPad, Right: 14, Bottom: 14, Left: 14}
				st.PaddingEnv = core.EnvAll(core.EnvSafeArea)
				st.JustifyContent = core.JustifySpaceBetween
				return st
			}
			return core.Style{
				Position:       core.Absolute,
				Top:            core.Pt(0),
				Right:          core.Pt(0),
				Bottom:         core.Pt(0),
				Left:           core.Pt(0),
				Padding:        core.Edges{Top: topPad, Right: 14, Bottom: 14, Left: 14},
				PaddingEnv:     core.EnvAll(core.EnvSafeArea),
				JustifyContent: core.JustifySpaceBetween,
			}
		},
		Children: []core.Node{
			// Top row: Party frames + Quest tracker (left) | Boss HP/Cast bar (center) | Radar Minimap + Feed (right)
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignStart, Gap: 12},
				Children: []core.Node{
					// Top-Left: World Player Unit Frame + Party OR Raid 10-Player 2-Group Frames + Leave Button
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{AlignItems: core.AlignStart, Gap: 6},
						Children: []core.Node{
							core.Show{
								When: func() bool { return a.hud.Get().zone == protocol.ZoneDungeon },
								Then: func(*core.Scope) core.Node {
									raidBar := func(groupIdx, memberIdx int) core.Node {
										flatIdx := groupIdx*5 + memberIdx
										return core.Show{
											When: func() bool {
												return flatIdx < len(a.hud.Get().partyMembers)
											},
											Then: func(*core.Scope) core.Node {
												return core.View{
													StyleFunc: func() core.Style {
														vm := a.hud.Get()
														bdr := core.RGBA(0xffffff, 0.14)
														if flatIdx < len(vm.partyMembers) {
															pm := vm.partyMembers[flatIdx]
															if pm.hasAggro {
																bdr = core.RGB(0xf87171)
															} else if flatIdx == 0 {
																bdr = aeGoldText
															}
														}
														return core.Style{
															Width:          core.Pt(186),
															Height:         core.Pt(25),
															Background:     core.RGBA(0x0a1224, 0.88),
															BorderWidth:    1,
															BorderColor:    bdr,
															CornerRadius:   6,
															Overflow:       core.Hidden,
															JustifyContent: core.JustifyCenter,
														}
													},
													Children: []core.Node{
														core.View{
															StyleFunc: func() core.Style {
																vm := a.hud.Get()
																pct := float32(100)
																col := uint32(0x3b82f6)
																if flatIdx < len(vm.partyMembers) {
																	pm := vm.partyMembers[flatIdx]
																	pct = fillPercent(pm.hp, pm.maxHP)
																	switch pm.classIdx % 3 {
																	case 0:
																		col = 0x2563eb // Tank
																	case 1:
																		col = 0x16a34a // Healer
																	default:
																		col = 0x7c3aed // DPS
																	}
																}
																return core.Style{
																	Position:   core.Absolute,
																	Top:        core.Pt(0),
																	Bottom:     core.Pt(0),
																	Left:       core.Pt(0),
																	Width:      core.Pct(pct),
																	Background: core.RGBA(col, 0.86),
																}
															},
														},
														core.View{
															Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, Padding: core.Symmetric(0, 8)},
															Children: []core.Node{
																core.Text{
																	ContentFunc: func() string {
																		vm := a.hud.Get()
																		if flatIdx >= len(vm.partyMembers) {
																			return ""
																		}
																		pm := vm.partyMembers[flatIdx]
																		roleTag := [3]string{"坦", "奶", "攻"}[pm.classIdx%3]
																		if pm.hasAggro {
																			return "[仇] " + pm.name
																		}
																		return fmt.Sprintf("[%s] %s", roleTag, pm.name)
																	},
																	Style: core.Style{Color: core.RGB(0xfffdf6), FontSize: 10.5, FontWeight: core.FontWeightBold},
																},
																core.Text{
																	ContentFunc: func() string {
																		vm := a.hud.Get()
																		if flatIdx >= len(vm.partyMembers) {
																			return ""
																		}
																		pm := vm.partyMembers[flatIdx]
																		pct := fillPercent(pm.hp, pm.maxHP)
																		if pm.shield > 0 {
																			return fmt.Sprintf("%.0f%% +%d", pct, pm.shield)
																		}
																		return fmt.Sprintf("%.0f%%", pct)
																	},
																	Style: core.Style{Color: core.RGB(0xfffdf6), FontSize: 10, FontWeight: core.FontWeightSemibold},
																},
															},
														},
													},
												}
											},
										}
									}
									return core.View{
										TestID: "raid-10man-frames",
										Style:  core.Style{Gap: 5},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
												Children: []core.Node{
													base.Button{
														TestID: "hud-portrait-btn",
														OnPress: func(core.PressEvent) {
															open := !a.charOpen.Get()
															a.closeAllModals()
															a.charOpen.Set(open)
														},
														Children: []core.Node{
															core.Image{
																TestID: "hud-hero-portrait",
																SourceFunc: func() core.ImageSource {
																	return classPortraitSourceForGender(a.activeClassIdx(), a.activeGender())
																},
																Style: core.Style{
																	Width:        core.Pt(34),
																	Height:       core.Pt(34),
																	CornerRadius: 17,
																	BorderWidth:  1.4,
																	BorderColor:  aeGold,
																	Overflow:     core.Hidden,
																},
															},
														},
													},
													base.Button{
														TestID:  "raid-leave-btn",
														OnPress: func(core.PressEvent) { a.toggleHubDungeon() },
														Style: core.Style{
															FlexGrow:     1,
															Direction:    core.Row,
															AlignItems:   core.AlignCenter,
															Gap:          6,
															Background:   aeHudDark,
															BorderWidth:  1,
															BorderColor:  aeHudGoldStrong,
															CornerRadius: 10,
															Padding:      core.Symmetric(7, 13),
														},
														Children: []core.Node{
															core.Icon{SVG: lucide.LogOut(), Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: aeGoldText}},
															core.Text{Content: "离开副本", Style: core.Style{Color: aeIvory, FontSize: 12.5, FontWeight: core.FontWeightBold}},
														},
													},
												},
											},
											a.playerBuffBar(),
											core.View{
												Style: core.Style{
													Background:   core.RGBA(0x0b1224, 0.80),
													CornerRadius: 6,
													Padding:      core.Symmetric(2, 8),
													Margin:       core.Edges{Top: 3},
												},
												Children: []core.Node{
													core.Text{
														TestID: "instance-roster-header",
														ContentFunc: func() string {
															vm := a.hud.Get()
															if vm.isRaid {
																return fmt.Sprintf("10 人团本 · 首领 %d/3 · 小队 1", vm.raidBossIdx+1)
															}
															return fmt.Sprintf("5 人地下城 · 队员 %d 人", len(vm.partyMembers))
														},
														Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold},
													},
												},
											},
											raidBar(0, 0), raidBar(0, 1), raidBar(0, 2), raidBar(0, 3), raidBar(0, 4),
											core.Show{
												When: func() bool { return a.hud.Get().isRaid || len(a.hud.Get().partyMembers) > 5 },
												Then: func(*core.Scope) core.Node {
													return core.View{
														Style: core.Style{Gap: 4},
														Children: []core.Node{
															core.View{
																Style: core.Style{
																	Background:   core.RGBA(0x0b1224, 0.80),
																	CornerRadius: 6,
																	Padding:      core.Symmetric(2, 8),
																	Margin:       core.Edges{Top: 2},
																},
																Children: []core.Node{
																	core.Text{Content: "团队小队 2", Style: core.Style{Color: aeSoft, FontSize: 10, FontWeight: core.FontWeightBold}},
																},
															},
															raidBar(1, 0), raidBar(1, 1), raidBar(1, 2), raidBar(1, 3), raidBar(1, 4),
														},
													}
												},
											},
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return core.View{
										PointerEvents: core.PointerEventsBoxNone,
										Style:         core.Style{Gap: 6},
										Children: []core.Node{
											core.View{
												TestID:        "hud-player-frame",
												PointerEvents: core.PointerEventsBoxNone,
												Style: core.Style{
													Width:        core.Pt(284),
													Direction:    core.Row,
													AlignItems:   core.AlignCenter,
													Background:   aeHudDark,
													BorderWidth:  1,
													BorderColor:  aeHudGoldBorder,
													CornerRadius: 14,
													Padding:      core.Symmetric(8, 10),
													Gap:          10,
												},
												Children: []core.Node{
													base.Button{
														TestID: "hud-portrait-btn",
														OnPress: func(core.PressEvent) {
															open := !a.charOpen.Get()
															a.closeAllModals()
															a.charOpen.Set(open)
														},
														Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
														Children: []core.Node{
															core.Image{
																TestID: "hud-hero-portrait",
																SourceFunc: func() core.ImageSource {
																	return classPortraitSourceForGender(a.activeClassIdx(), a.activeGender())
																},
																Style: core.Style{
																	Width:        core.Pt(46),
																	Height:       core.Pt(46),
																	CornerRadius: 23,
																	BorderWidth:  1.5,
																	BorderColor:  core.RGB(0xfcd34d),
																	Overflow:     core.Hidden,
																},
															},
															core.View{
																Style: core.Style{
																	Background:   core.RGBA(0x78350f, 0.96),
																	BorderWidth:  1,
																	BorderColor:  core.RGB(0xfde047),
																	CornerRadius: 6,
																	Padding:      core.Symmetric(1, 5),
																},
																Children: []core.Node{
																	core.Text{
																		TestID: "hud-level-badge",
																		ContentFunc: func() string {
																			vm := a.hud.Get()
																			lvl := vm.level
																			if lvl < 1 {
																				lvl = 1
																			}
																			return fmt.Sprintf("Lv.%d", lvl)
																		},
																		Style: textStyle(9.5, core.RGB(0xfef08a)),
																	},
																},
															},
														},
													},
													core.View{
														Style: core.Style{Width: core.Pt(196), Gap: 4},
														Children: []core.Node{
															core.Text{
																TestID: "player-vitals",
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	heroName := a.activeHeroName()
																	if td, ok := a.activeTitleDef(); ok {
																		heroName = fmt.Sprintf("「%s」%s", td.Name, heroName)
																	} else if g := a.activeGuild(); g != nil && g.Tag != "" {
																		heroName = fmt.Sprintf("<%s> %s", g.Tag, heroName)
																	}
																	status := fmt.Sprintf("%s · %s", heroName, vm.className)
																	if vm.gliding {
																		status += " [滑翔翼]"
																	}
																	if vm.shielded {
																		status += " [护盾]"
																	}
																	if vm.cursed {
																		status += " [诅咒]"
																	}
																	return status
																},
																Style: core.Style{
																	Color:         core.RGB(0xf8fafc),
																	FontSize:      11.5,
																	FontWeight:    core.FontWeightBold,
																	NumberOfLines: 1,
																	TextOverflow:  core.EllipsizeTail,
																},
															},
															// Prominent Player HP bar with overlaid HP/MaxHP readout
															core.View{
																TestID: "hud-hp-bar",
																Style: core.Style{
																	Width:          core.Pt(196),
																	Height:         core.Pt(16),
																	Background:     core.RGBA(0x111827, 0.96),
																	BorderWidth:    1,
																	BorderColor:    core.RGBA(0x4ade80, 0.45),
																	CornerRadius:   4,
																	Overflow:       core.Hidden,
																	JustifyContent: core.JustifyCenter,
																	AlignItems:     core.AlignCenter,
																},
																Children: []core.Node{
																	core.View{
																		TestID: "hud-hp-fill",
																		StyleFunc: func() core.Style {
																			vm := a.hud.Get()
																			pct := fillPercent(vm.selfHP, vm.selfMaxHP)
																			col := aeGreen
																			if pct < 35 {
																				col = aeRed
																			} else if pct < 65 {
																				col = aeGold
																			}
																			return core.Style{
																				Position:   core.Absolute,
																				Top:        core.Pt(0),
																				Left:       core.Pt(0),
																				Width:      core.Pt(core.Points(196 * pct / 100)),
																				Height:     core.Pt(16),
																				Background: col,
																			}
																		},
																	},
																	core.View{
																		TestID: "hud-shield-fill",
																		StyleFunc: func() core.Style {
																			vm := a.hud.Get()
																			if vm.selfShield <= 0 || vm.selfMaxHP <= 0 {
																				return core.Style{Width: core.Pt(0), Height: core.Pt(0)}
																			}
																			shPct := fillPercent(vm.selfShield, vm.selfMaxHP)
																			w := 196 * shPct / 100
																			if w > 196 {
																				w = 196
																			}
																			return core.Style{
																				Position:   core.Absolute,
																				Top:        core.Pt(0),
																				Right:      core.Pt(0),
																				Width:      core.Pt(core.Points(w)),
																				Height:     core.Pt(16),
																				Background: core.RGBA(0x38bdf8, 0.72),
																			}
																		},
																	},
																	core.Text{
																		ContentFunc: func() string {
																			vm := a.hud.Get()
																			if vm.selfShield > 0 {
																				return fmt.Sprintf("%d / %d (+%d)", vm.selfHP, vm.selfMaxHP, vm.selfShield)
																			}
																			return fmt.Sprintf("%d / %d", vm.selfHP, vm.selfMaxHP)
																		},
																		Style: textStyle(10, core.RGB(0xffffff)),
																	},
																},
															},
															// Mana bar with overlaid MP/MaxMP readout
															core.View{
																TestID: "hud-mp-bar",
																Style: core.Style{
																	Width:          core.Pt(196),
																	Height:         core.Pt(12),
																	Background:     core.RGBA(0x111827, 0.95),
																	BorderWidth:    1,
																	BorderColor:    core.RGBA(0x38bdf8, 0.35),
																	CornerRadius:   4,
																	Overflow:       core.Hidden,
																	JustifyContent: core.JustifyCenter,
																	AlignItems:     core.AlignCenter,
																},
																Children: []core.Node{
																	core.View{
																		StyleFunc: func() core.Style {
																			vm := a.hud.Get()
																			return core.Style{
																				Position:   core.Absolute,
																				Top:        core.Pt(0),
																				Left:       core.Pt(0),
																				Width:      core.Pt(core.Points(196 * fillPercent(vm.selfMana, vm.selfMaxMP) / 100)),
																				Height:     core.Pt(12),
																				Background: aeBlue,
																			}
																		},
																	},
																	core.Text{
																		ContentFunc: func() string {
																			vm := a.hud.Get()
																			return fmt.Sprintf("%d / %d", vm.selfMana, vm.selfMaxMP)
																		},
																		Style: textStyle(8.5, core.RGB(0xe0f2fe)),
																	},
																},
															},
															// Element Energy bar ("元素能量" purple bar matching 07_world.png)
															core.View{
																Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Width: core.Pt(196)},
																Children: []core.Node{
																	core.Text{Content: "元素能量", Style: core.Style{Color: core.RGB(0xc9d2e6), FontSize: 9.5}},
																	core.View{
																		Style: core.Style{
																			FlexGrow:     1,
																			Height:       core.Pt(6),
																			Background:   core.RGBA(0x000000, 0.45),
																			CornerRadius: 3,
																			Overflow:     core.Hidden,
																		},
																		Children: []core.Node{
																			core.View{
																				StyleFunc: func() core.Style {
																					pct := a.hud.Get().selfEnergy
																					if pct < 0 {
																						pct = 0
																					}
																					if pct > 100 {
																						pct = 100
																					}
																					return core.Style{
																						Width:      core.Pct(pct),
																						Height:     core.Pt(6),
																						Background: aeViolet,
																					}
																				},
																			},
																		},
																	},
																	core.Text{
																		ContentFunc: func() string { return fmt.Sprintf("%.0f", a.hud.Get().selfEnergy) },
																		Style:       core.Style{Color: core.RGB(0xc9d2e6), FontSize: 9.5, FontWeight: core.FontWeightBold},
																	},
																},
															},
															// Combat state / Aggro / OT warning status row (only shown when in combat or dungeon)
															core.Show{
																When: func() bool {
																	vm := a.hud.Get()
																	return vm.inCombat || vm.hasAggro || vm.highThreatWarn
																},
																Then: func(*core.Scope) core.Node {
																	return core.View{
																		TestID: "hud-combat-status",
																		Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
																		Children: []core.Node{
																			core.Text{
																				ContentFunc: func() string {
																					vm := a.hud.Get()
																					if vm.hasAggro {
																						return "战斗中 · 仇恨目标 100%"
																					}
																					if vm.highThreatWarn {
																						return fmt.Sprintf("战斗中 · OT警告 %d%%!", vm.selfThreatPct)
																					}
																					if vm.zone == protocol.ZoneDungeon && vm.selfThreatPct > 0 {
																						return fmt.Sprintf("战斗中 · 仇恨 %d%%", vm.selfThreatPct)
																					}
																					return "战斗中"
																				},
																				StyleFunc: func() core.Style {
																					vm := a.hud.Get()
																					col := core.RGB(0xfbbf24)
																					if vm.hasAggro {
																						col = core.RGB(0xf87171)
																					} else if vm.highThreatWarn {
																						col = core.RGB(0xfb923c)
																					}
																					return core.Style{Color: col, FontSize: 9.5, FontWeight: core.FontWeightBold}
																				},
																			},
																		},
																	}
																},
															},
														},
													},
												},
											},
											a.playerBuffBar(),
											partyRow(0),
											partyRow(1),
											partyRow(2),
											partyRow(3),
											partyRow(4),
											a.hubPartyCompanionRow(0),
											a.hubPartyCompanionRow(1),
											a.hubPartyCompanionRow(2),
											a.hubPartyCompanionRow(3),
											// Built-in UI Plugin: MiniDPS compact live combat telemetry strip
											core.Show{
												When: func() bool { return a.addonEnabled(AddonMiniDPS) },
												Then: func(*core.Scope) core.Node {
													return core.View{
														TestID: "hud-addon-minidps",
														Style: core.Style{
															Width:        core.Pt(210),
															Background:   aeHudDark,
															BorderWidth:  1,
															BorderColor:  core.RGBA(0xf87171, 0.55),
															CornerRadius: 9,
															Padding:      core.Symmetric(5, 9),
															Gap:          3,
														},
														Children: []core.Node{
															core.View{
																Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
																Children: []core.Node{
																	core.Text{Content: "MiniDPS · 实时统计", Style: core.Style{Color: core.RGB(0xfca5a5), FontSize: 9.5, FontWeight: core.FontWeightBold}},
																	core.Text{
																		ContentFunc: func() string {
																			vm := a.hud.Get()
																			return fmt.Sprintf("仇恨 %d%%", vm.selfThreatPct)
																		},
																		Style: core.Style{Color: core.RGB(0xfde047), FontSize: 9, FontWeight: core.FontWeightBold},
																	},
																},
															},
															core.Text{
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	var dmg, heal int32
																	var crit, tot uint16
																	if a.session != nil {
																		lp := a.session.PeerID()
																		for _, pm := range vm.partyMembers {
																			if pm.peer == lp {
																				dmg, heal, crit, tot = pm.damage, pm.healing, pm.critHits, pm.totalHits
																				break
																			}
																		}
																	}
																	critPct := 0
																	if tot > 0 {
																		critPct = int(crit) * 100 / int(tot)
																	}
																	sec := max(float32(1.0), vm.encounterSec)
																	return fmt.Sprintf("DPS %.0f · HPS %.0f · 暴击 %d%%", float32(dmg)/sec, float32(heal)/sec, critPct)
																},
																Style: core.Style{Color: aeIvory, FontSize: 10, FontWeight: core.FontWeightSemibold},
															},
														},
													}
												},
											},
											// Built-in UI Plugin: SysMonitor live FPS, mode & 3D coordinates bar
											core.Show{
												When: func() bool { return a.addonEnabled(AddonSysMonitor) },
												Then: func(*core.Scope) core.Node {
													return core.View{
														TestID: "hud-addon-sysmon",
														Style: core.Style{
															Width:        core.Pt(210),
															Background:   aeHudDarkLite,
															BorderWidth:  1,
															BorderColor:  core.RGBA(0x38bdf8, 0.50),
															CornerRadius: 9,
															Padding:      core.Symmetric(4, 9),
															Gap:          2,
														},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	return fmt.Sprintf("SysMon · %dFPS · %s", a.setFPSCap.Get(), vm.mode)
																},
																Style: core.Style{Color: core.RGB(0x7dd3fc), FontSize: 9.5, FontWeight: core.FontWeightBold},
															},
															core.Text{
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	return fmt.Sprintf("坐标 X:%.0f  Y:%.1f  Z:%.0f", vm.selfX, vm.selfY, vm.selfZ)
																},
																Style: core.Style{Color: aeSoft, FontSize: 9.5, FontWeight: core.FontWeightSemibold},
															},
														},
													}
												},
											},
										},
									}
								},
							},
						},
					},
					// Top-Center: Raid Ready Pill / Boss Bar
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.Show{
								When: func() bool { return a.hud.Get().zone == protocol.ZoneHub || !a.hud.Get().connected },
								Then: func(*core.Scope) core.Node {
									return core.Show{
										When: func() bool {
											q := a.activeQueue()
											return q != nil && q.State == protocol.QueueStateSearching
										},
										Then: func(*core.Scope) core.Node {
											return core.View{
												TestID: "hud-queue-pill",
												Style: core.Style{
													Direction:    core.Row,
													AlignItems:   core.AlignCenter,
													Background:   core.RGBA(0x1e1348, 0.94),
													BorderWidth:  1.4,
													BorderColor:  aeGold,
													CornerRadius: 999,
													Padding:      core.Edges{Top: 5, Bottom: 5, Left: 13, Right: 6},
													Gap:          9,
												},
												Children: []core.Node{
													core.Icon{SVG: lucide.Dices(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: aeGoldText}},
													base.Button{
														TestID: "hud-queue-open-btn",
														OnPress: func(core.PressEvent) {
															a.closeAllModals()
															a.lfgOpen.Set(true)
														},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	q := a.activeQueue()
																	if q == nil {
																		return ""
																	}
																	if q.IsRaid {
																		title := "跨服随机团本"
																		if !q.Random {
																			title = "跨服团本·" + dungeonWingShortName(data.RaidWingStart+q.Wing)
																		}
																		return fmt.Sprintf("%s[%s] 匹配中 %s · 坦%d/2 奶%d/2 输%d/6",
																			title, dungeonDifficultyLabel(q.Difficulty), formatQueueTimer(q.ElapsedSec),
																			q.TanksFound, q.HealersFound, q.DPSFound)
																	}
																	title := "随机秘境"
																	if !q.Random {
																		title = dungeonWingShortName(q.Wing)
																	}
																	return fmt.Sprintf("%s[%s] 匹配中 %s · 坦%d/1 奶%d/1 输%d/3",
																		title, dungeonDifficultyLabel(q.Difficulty), formatQueueTimer(q.ElapsedSec),
																		q.TanksFound, q.HealersFound, q.DPSFound)
																},
																Style: core.Style{Color: core.RGB(0xfef3c7), FontSize: 12, FontWeight: core.FontWeightBold},
															},
														},
													},
													base.Button{
														TestID: "hud-queue-cancel",
														OnPress: func(core.PressEvent) {
															a.sendQueueAction(protocol.QueueActCancel)
														},
														Style: core.Style{
															Background:   core.RGBA(0x334155, 0.9),
															BorderWidth:  1,
															BorderColor:  core.RGBA(0xf87171, 0.7),
															CornerRadius: 999,
															Padding:      core.Symmetric(3, 10),
														},
														Children: []core.Node{
															core.Text{Content: "取消", Style: core.Style{Color: core.RGB(0xfecaca), FontSize: 11, FontWeight: core.FontWeightBold}},
														},
													},
												},
											}
										},
										Else: func(*core.Scope) core.Node {
											return core.View{
												Style: core.Style{
													Direction:    core.Row,
													AlignItems:   core.AlignCenter,
													Background:   aeHudDark,
													BorderWidth:  1,
													BorderColor:  aeHudGoldStrong,
													CornerRadius: 999,
													Padding:      core.Edges{Top: 5, Bottom: 5, Left: 14, Right: 6},
													Gap:          8,
												},
												Children: []core.Node{
													core.Icon{SVG: lucide.Castle(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: aeGoldText}},
													core.Text{
														TestID: "boss-frame",
														ContentFunc: func() string {
															vm := a.hud.Get()
															if !vm.connected {
																return "正在连接晨曦港..."
															}
															if pv := a.activeParty(); pv != nil {
																prefix := "小队"
																capSize := 5
																if pv.IsRaid {
																	prefix = "团本"
																	capSize = 10
																}
																if pv.CrossRealm {
																	prefix = "[跨服] " + prefix
																}
																listTag := ""
																if pv.ListedCrossRealm {
																	listTag = " · 招募中"
																}
																return fmt.Sprintf("%s %d/%d · %s [%s]%s",
																	prefix, len(pv.Members)+1, capSize,
																	dungeonWingShortName(pv.TargetWing), dungeonDifficultyLabel(pv.TargetDiff), listTag)
															}
															return "未组队 · 潮汐神殿随时可战"
														},
														Style: textStyle(12, aeIvory),
													},
													base.Button{
														TestID: "hud-party-btn",
														OnPress: func(core.PressEvent) {
															open := !a.partyOpen.Get()
															a.closeAllModals()
															a.partyOpen.Set(open)
														},
														Style: core.Style{
															Background:   core.RGBA(0x1e293b, 0.92),
															BorderWidth:  1,
															BorderColor:  aeGoldBorder,
															CornerRadius: 999,
															Padding:      core.Symmetric(4, 10),
														},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	if a.activeParty() != nil {
																		return "管理队伍"
																	}
																	return "组队大厅"
																},
																Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold},
															},
														},
													},
													base.Button{
														TestID: "hud-random-queue-btn",
														OnPress: func(core.PressEvent) {
															a.openRandomDungeonFinder()
														},
														Style: core.Style{
															Background:   core.RGB(0x5b21b6),
															BorderWidth:  1,
															BorderColor:  core.RGB(0xc4b5fd),
															CornerRadius: 999,
															Padding:      core.Symmetric(4, 10),
														},
														Children: []core.Node{
															core.Text{Content: "随机匹配", Style: core.Style{Color: core.RGB(0xfef3c7), FontSize: 11, FontWeight: core.FontWeightBold}},
														},
													},
													base.Button{
														TestID: "hud-enter-dungeon-pill",
														OnPress: func(core.PressEvent) {
															if a.activeParty() != nil {
																a.sendPartyCmd(protocol.PartyActLaunch)
																return
															}
															a.toggleHubDungeon()
														},
														Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(4, 11)},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	if a.activeParty() != nil {
																		return "全队进本"
																	}
																	return "进入副本"
																},
																Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold},
															},
														},
													},
												},
											}
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return core.View{
										Style: core.Style{
											Width:        core.Pt(492),
											Background:   aeHudDark,
											BorderWidth:  1.4,
											BorderColor:  aeHudGoldStrong,
											CornerRadius: 14,
											Padding:      core.Symmetric(9, 14),
											Gap:          6,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
												Children: []core.Node{
													core.Text{
														TestID: "boss-frame",
														ContentFunc: func() string {
															vm := a.hud.Get()
															diffTag := zhDifficultyByID(vm.difficulty)
															if vm.difficulty == data.DiffAscent && vm.keystoneLevel > 0 {
																diffTag = fmt.Sprintf("M+%d", vm.keystoneLevel)
																if vm.keystoneRun {
																	diffTag += " " + keystoneTimerLabel(vm.keystoneLimit, vm.keystoneElapse)
																}
															}
															prefix := ""
															if vm.isRaid {
																prefix = fmt.Sprintf("[团本 %d/3] ", vm.raidBossIdx+1)
															}
															name := vm.bossName
															if name == "" || name == "Boss" {
																name = "潮汐女妖 · 艾瑟琳"
															}
															line := fmt.Sprintf("%s%s [%s] P%d%s", prefix, name, diffTag, vm.bossPhase, zhElementBadge(vm.bossElement))
															if vm.bossShielded {
																line += " · 护盾"
															}
															if vm.bossExposed {
																line += " · 破防"
															}
															if vm.bossEnraged {
																line += " · 狂暴!"
															}
															return line
														},
														Style: textStyle(12.5, aeIvory),
													},
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															pct := fillPercent(vm.bossHP, vm.bossMaxHP)
															enrageTag := ""
															if vm.bossEnraged {
																enrageTag = " · 狂暴"
															} else if vm.bossEnrageSec > 0 {
																enrageTag = fmt.Sprintf(" · 狂暴 %s", formatClearTime(vm.bossEnrageSec))
															}
															if vm.bossTargetName != "" {
																return fmt.Sprintf("%s · %.0f%%%s", vm.bossTargetName, pct, enrageTag)
															}
															return fmt.Sprintf("%.0f%%%s", pct, enrageTag)
														},
														Style: textStyle(11, aeGoldText),
													},
												},
											},
											// Boss HP Fill Bar (wide crisp crimson bar with gold hairline)
											core.View{
												TestID: "boss-hp-bar",
												Style: core.Style{
													Width:        core.Pt(464),
													Height:       core.Pt(13),
													Background:   core.RGBA(0x0b1022, 0.96),
													BorderWidth:  1,
													BorderColor:  aeHudGoldBorder,
													CornerRadius: 6,
													Overflow:     core.Hidden,
												},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															vm := a.hud.Get()
															col := core.RGB(0xe24a4a)
															if vm.bossShielded {
																col = core.RGB(0x8b5cf6)
															}
															return core.Style{
																Width:      core.Pt(core.Points(464 * fillPercent(vm.bossHP, vm.bossMaxHP) / 100)),
																Height:     core.Pt(13),
																Background: col,
															}
														},
													},
												},
											},
											// Boss Cast Bar (when casting)
											core.Show{
												When: func() bool { return a.hud.Get().bossCast != "" },
												Then: func(*core.Scope) core.Node {
													return core.View{
														TestID: "boss-cast-bar",
														Style:  core.Style{Gap: 3},
														Children: []core.Node{
															core.Text{
																TestID: "boss-cast-text",
																ContentFunc: func() string {
																	vm := a.hud.Get()
																	tag := ""
																	if vm.bossInterruptible {
																		tag = " · 可打断！"
																	} else {
																		switch vm.bossTeleKind {
																		case protocol.TelegraphAvoid:
																			tag = " · 远离红圈！"
																		case protocol.TelegraphStack:
																			tag = " · 全员集合分摊！"
																		case protocol.TelegraphTankBuster:
																			tag = " · 坦克重击（开减伤/换坦）！"
																		case protocol.TelegraphShockwave:
																			tag = " · 冲击波（贴近Boss内圈安全）！"
																		}
																	}
																	return fmt.Sprintf("%s %.0f%%%s", vm.bossCast, vm.bossProg*100, tag)
																},
																Style: textStyle(11, core.RGB(0xfde047)),
															},
															core.View{
																TestID: "boss-cast-track",
																Style: core.Style{
																	Height:       core.Pt(6),
																	Background:   core.RGBA(0x1e293b, 0.95),
																	CornerRadius: 3,
																	Overflow:     core.Hidden,
																},
																Children: []core.Node{
																	core.View{
																		TestID: "boss-cast-fill",
																		StyleFunc: func() core.Style {
																			vm := a.hud.Get()
																			col := bossCastColor(vm.bossInterruptible)
																			return core.Style{
																				Width:      core.Pct(vm.bossProg * 100),
																				Height:     core.Pt(6),
																				Background: col,
																			}
																		},
																	},
																},
															},
														},
													}
												},
											},
											core.Show{
												When: func() bool { return a.hud.Get().affixMask != 0 },
												Then: func(*core.Scope) core.Node {
													return core.Text{
														TestID: "boss-affix-line",
														ContentFunc: func() string {
															vm := a.hud.Get()
															labels := data.AffixLabels(vm.affixMask)
															if len(labels) == 0 {
																return ""
															}
															out := fmt.Sprintf("史诗秘境 +%d 词缀：", vm.keystoneLevel)
															for i, lb := range labels {
																if i > 0 {
																	out += " · "
																}
																out += "[" + lb + "]"
															}
															return out
														},
														Style: textStyle(10.5, core.RGB(0xfbbf24)),
													}
												},
											},
											core.Show{
												When: func() bool { return a.hud.Get().addsLine != "" },
												Then: func(*core.Scope) core.Node {
													return core.Text{
														ContentFunc: func() string { return a.hud.Get().addsLine },
														Style:       textStyle(11, core.RGB(0xd8b4fe)),
													}
												},
											},
										},
									}
								},
							},
							a.bossDebuffBar(),
							core.Show{
								When: func() bool { return a.hud.Get().targetName != "" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "target-unit-frame",
										Style: core.Style{
											Width:        core.Pt(320),
											Background:   core.RGBA(0x0f172a, 0.88),
											BorderWidth:  1.2,
											BorderColor:  core.RGBA(0xf87171, 0.72),
											CornerRadius: 10,
											Padding:      core.Symmetric(7, 11),
											Gap:          5,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															lvlTag := ""
															if vm.targetLevel > 0 {
																lvlTag = fmt.Sprintf("Lv.%d ", vm.targetLevel)
															}
															return fmt.Sprintf("目标：%s%s%s (%.0fm)", lvlTag, vm.targetName, zhElementBadge(vm.targetElement), vm.targetDist)
														},
														Style: textStyle(12, core.RGB(0xfde68a)),
													},
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															return fmt.Sprintf("%d / %d", vm.targetHP, vm.targetMaxHP)
														},
														Style: textStyle(11, core.RGB(0xfecaca)),
													},
												},
											},
											core.View{
												TestID: "target-hp-bar",
												Style: core.Style{
													Width:        core.Pt(298),
													Height:       core.Pt(11),
													Background:   core.RGBA(0x1e293b, 0.96),
													BorderWidth:  1,
													BorderColor:  core.RGBA(0xfca5a5, 0.38),
													CornerRadius: 5,
													Overflow:     core.Hidden,
												},
												Children: []core.Node{
													core.View{
														StyleFunc: func() core.Style {
															vm := a.hud.Get()
															return core.Style{
																Width:      core.Pt(core.Points(298 * fillPercent(vm.targetHP, vm.targetMaxHP) / 100)),
																Height:     core.Pt(11),
																Background: core.RGB(0xef4444),
															}
														},
													},
												},
											},
											a.targetOfTargetFrame(),
										},
									}
								},
							},
							a.focusTargetFrame(),
							core.Show{
								When: func() bool { return a.hud.Get().phaseBanner != "" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "phase-banner",
										Style: core.Style{
											Background:   core.RGBA(0x0f172a, 0.88),
											BorderWidth:  1.4,
											BorderColor:  core.RGB(0xfbbf24),
											CornerRadius: 10,
											Padding:      core.Symmetric(6, 16),
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return a.hud.Get().phaseBanner },
												Style:       textStyle(13, core.RGB(0xfde68a)),
											},
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.hud.Get().noticeToast != "" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "notice-toast",
										Style: core.Style{
											Background:   core.RGBA(0x0f172a, 0.82),
											BorderWidth:  1,
											BorderColor:  core.RGBA(0xffffff, 0.22),
											CornerRadius: 8,
											Padding:      core.Symmetric(5, 14),
										},
										Children: []core.Node{
											core.Text{
												TestID:      "notice-toast-text",
												ContentFunc: func() string { return a.hud.Get().noticeToast },
												Style:       textStyle(12, core.RGB(0xe2e8f0)),
											},
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.pendingPartyInviteFrom() != "" },
								Then: func(*core.Scope) core.Node {
									inviteBtn := func(testID, label string, bg core.Color, accept bool) core.Node {
										return base.Button{
											TestID:  testID,
											OnPress: func(core.PressEvent) { a.respondPartyInvite(accept) },
											Style:   core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 12)},
											Children: []core.Node{
												core.Text{Content: label, Style: core.Style{Color: aeIvory, FontSize: 11.5, FontWeight: core.FontWeightBold}},
											},
										}
									}
									return core.View{
										TestID: "hud-party-invite",
										Style: core.Style{
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Gap:          8,
											Background:   core.RGBA(0x0f172a, 0.88),
											BorderWidth:  1.2,
											BorderColor:  aeHudGoldStrong,
											CornerRadius: 10,
											Padding:      core.Symmetric(6, 12),
										},
										Children: []core.Node{
											core.Text{
												TestID:      "hud-party-invite-text",
												ContentFunc: func() string { return partyInvitePromptText(a.pendingPartyInviteFrom()) },
												Style:       textStyle(12.5, core.RGB(0xfde68a)),
											},
											inviteBtn("hud-party-invite-accept", "接受", core.RGB(0x15803d), true),
											inviteBtn("hud-party-invite-decline", "拒绝", core.RGB(0x64748b), false),
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.hud.Get().bannerLine != "" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: panel,
										Children: []core.Node{
											core.Text{
												TestID:      "encounter-banner",
												ContentFunc: func() string { return a.hud.Get().bannerLine },
												Style:       textStyle(13, core.RGB(0xfde047)),
											},
										},
									}
								},
							},
							// Live Server Announcement Ticker (top-center, dismissible, auto-reappears on new broadcast ID)
							core.Show{
								When: func() bool {
									if a.addonEnabled(AddonCleanUI) {
										return false
									}
									an, ok := a.latestAnnouncement()
									return ok && an.ID != a.dismissedAnnID.Get()
								},
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "hud-announcement-bar",
										Style: core.Style{
											Direction:      core.Row,
											AlignItems:     core.AlignCenter,
											JustifyContent: core.JustifySpaceBetween,
											MaxWidth:       core.Pt(520),
											Background:     core.RGBA(0x0f172a, 0.86),
											BorderWidth:    1,
											BorderColor:    core.RGBA(0x38bdf8, 0.52),
											CornerRadius:   999,
											Padding:        core.Symmetric(4, 12),
											Gap:            8,
										},
										Children: []core.Node{
											core.View{
												StyleFunc: func() core.Style {
													an, _ := a.latestAnnouncement()
													_, col := opsAnnKindBadge(an.Kind)
													return core.Style{Background: col, CornerRadius: 999, Padding: core.Symmetric(1, 7)}
												},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															an, _ := a.latestAnnouncement()
															lbl, _ := opsAnnKindBadge(an.Kind)
															return "公告·" + lbl
														},
														Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightBold},
													},
												},
											},
											core.Text{
												TestID: "hud-announcement-text",
												ContentFunc: func() string {
													an, ok := a.latestAnnouncement()
													if !ok {
														return ""
													}
													return an.Title
												},
												Style: core.Style{FlexGrow: 1, Color: core.RGB(0xe0f2fe), FontSize: 11, FontWeight: core.FontWeightBold},
											},
											base.Button{
												TestID: "hud-ann-open",
												OnPress: func(core.PressEvent) {
													a.closeAllModals()
													a.opsTab.Set(0)
													a.opsOpen.Set(true)
												},
												Style: core.Style{Background: core.RGBA(0x0284c7, 0.85), CornerRadius: 999, Padding: core.Symmetric(2, 8)},
												Children: []core.Node{
													core.Text{Content: "详情", Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightBold}},
												},
											},
											base.Button{
												TestID: "hud-ann-close",
												OnPress: func(core.PressEvent) {
													if an, ok := a.latestAnnouncement(); ok {
														a.dismissedAnnID.Set(an.ID)
													}
												},
												Style: core.Style{Padding: core.Symmetric(1, 5)},
												Children: []core.Node{
													core.Text{Content: "×", Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 11, FontWeight: core.FontWeightBold}},
												},
											},
										},
									}
								},
							},
							// Onboarding tutorial card: last in the center column so the boss bar, target frame, toasts and announcement stack above it instead of under it.
							a.tutorialHUD(),
						},
					},
					// Top-Right: Circular Radar Minimap + Right-Side Objective Tracker + Combat Feed
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{AlignItems: core.AlignEnd, MaxWidth: core.Pt(244), Gap: 8},
						Children: []core.Node{
							a.minimapWidget(),
							// Dungeon-only DBM Boss Timers + Inline Compact DPS Meter (right under minimap)
							core.Show{
								When: func() bool { return a.hud.Get().zone == protocol.ZoneDungeon },
								Then: func(*core.Scope) core.Node {
									timerBar := func(label string, cycle float64, col core.Color) core.Node {
										return core.View{
											Style: core.Style{
												Width:          core.Pt(226),
												Height:         core.Pt(20),
												Background:     core.RGBA(0x090812, 0.86),
												BorderWidth:    1,
												BorderColor:    core.RGBA(0x3c305e, 0.55),
												CornerRadius:   3,
												Overflow:       core.Hidden,
												JustifyContent: core.JustifyCenter,
											},
											Children: []core.Node{
												core.View{
													StyleFunc: func() core.Style {
														sec := float64(a.hud.Get().encounterSec)
														rem := cycle - math.Mod(sec, cycle)
														pct := float32(100 - (rem/cycle)*100)
														if pct < 0 {
															pct = 0
														}
														if pct > 100 {
															pct = 100
														}
														return core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(pct), Height: core.Pt(20), Background: col}
													},
												},
												core.View{
													Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, Padding: core.Symmetric(0, 7)},
													Children: []core.Node{
														core.Text{Content: label, Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 10, FontWeight: core.FontWeightBold}},
														core.Text{
															ContentFunc: func() string {
																sec := float64(a.hud.Get().encounterSec)
																rem := cycle - math.Mod(sec, cycle)
																return fmt.Sprintf("%.1fs", rem)
															},
															Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 10, FontWeight: core.FontWeightBold},
														},
													},
												},
											},
										}
									}
									inlineMeterRow := func(idx int) core.Node {
										return core.Show{
											When: func() bool { return idx < len(a.hud.Get().partyMembers) },
											Then: func(*core.Scope) core.Node {
												return core.View{
													Style: core.Style{
														Width:          core.Pt(208),
														Height:         core.Pt(16),
														Background:     core.RGBA(0x131022, 0.85),
														CornerRadius:   3,
														Overflow:       core.Hidden,
														JustifyContent: core.JustifyCenter,
													},
													Children: []core.Node{
														core.View{
															StyleFunc: func() core.Style {
																ms := a.hud.Get().partyMembers
																if idx >= len(ms) {
																	return core.Style{Height: core.Pt(16)}
																}
																top := int32(1)
																for _, m := range ms {
																	if m.damage > top {
																		top = m.damage
																	}
																}
																pct := float32(ms[idx].damage) / float32(top) * 100
																if pct > 100 {
																	pct = 100
																}
																return core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(pct), Height: core.Pt(16), Background: core.RGBA(0x6e54b5, 0.72)}
															},
														},
														core.View{
															Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, Padding: core.Symmetric(0, 6)},
															Children: []core.Node{
																core.Text{
																	ContentFunc: func() string {
																		ms := a.hud.Get().partyMembers
																		if idx >= len(ms) {
																			return ""
																		}
																		return fmt.Sprintf("%d. %s", idx+1, ms[idx].name)
																	},
																	Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 9.5, FontWeight: core.FontWeightSemibold},
																},
																core.Text{
																	ContentFunc: func() string {
																		ms := a.hud.Get().partyMembers
																		if idx >= len(ms) {
																			return ""
																		}
																		return fmt.Sprintf("%d", ms[idx].damage)
																	},
																	Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 9.5, FontWeight: core.FontWeightBold},
																},
															},
														},
													},
												}
											},
										}
									}
									return core.View{
										TestID: "raid-boss-timers",
										Style:  core.Style{AlignItems: core.AlignEnd, Gap: 5},
										Children: []core.Node{
											timerBar("深渊涡流", 15.0, core.RGBA(0x0284c7, 0.78)),
											timerBar("破盾重击", 24.0, core.RGBA(0xd97706, 0.78)),
											timerBar("首领狂暴", 180.0, core.RGBA(0x7c3aed, 0.75)),
											core.View{
												TestID: "raid-inline-meter",
												Role:   core.RoleButton,
												OnPress: func(core.PressEvent) {
													open := !a.meterOpen.Get()
													a.closeAllModals()
													a.meterOpen.Set(open)
												},
												Style: core.Style{
													Width:        core.Pt(226),
													Background:   core.RGBA(0x090812, 0.76),
													BorderWidth:  1,
													BorderColor:  core.RGBA(0x3c305e, 0.55),
													CornerRadius: 4,
													Padding:      core.Symmetric(6, 9),
													Gap:          4,
												},
												Children: []core.Node{
													core.View{
														Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
														Children: []core.Node{
															core.Text{Content: "实时伤害统计", Style: core.Style{Color: core.RGB(0xfacc15), FontSize: 10, FontWeight: core.FontWeightBold}},
															core.Text{
																ContentFunc: func() string {
																	s := int(a.hud.Get().encounterSec)
																	return fmt.Sprintf("%d:%02d", s/60, s%60)
																},
																Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 9.5},
															},
														},
													},
													inlineMeterRow(0),
													inlineMeterRow(1),
													inlineMeterRow(2),
												},
											},
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.hud.Get().zone != protocol.ZoneDungeon && a.hud.Get().questLine != "" },
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "quest-tracker-btn",
										OnPress: func(core.PressEvent) {
											a.bagOpen.Set(false)
											a.questOpen.Set(!a.questOpen.Get())
										},
										Style: core.Style{
											Width:        core.Pt(226),
											Background:   aeHudDarkLite,
											BorderWidth:  1,
											BorderColor:  aeHudGoldBorder,
											CornerRadius: 14,
											Padding:      core.Symmetric(9, 12),
											Gap:          6,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{
													Direction:      core.Row,
													JustifyContent: core.JustifySpaceBetween,
													AlignItems:     core.AlignCenter,
												},
												Children: []core.Node{
													core.View{
														Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
														Children: []core.Node{
															core.View{
																Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(1, 7)},
																Children: []core.Node{
																	core.Text{Content: "主线", Style: core.Style{Color: aeGoldBtnText, FontSize: 9.5, FontWeight: core.FontWeightBold}},
																},
															},
															core.Text{
																ContentFunc: func() string { return a.hud.Get().mainQuestTitle },
																Style:       core.Style{Color: aeGoldText, FontSize: 11.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
															},
														},
													},
													core.Text{
														ContentFunc: func() string {
															if r := a.hud.Get().readyQuestCount; r > 0 {
																return fmt.Sprintf("可领 %d", r)
															}
															return "L 日志"
														},
														StyleFunc: func() core.Style {
															col := aeMuted
															if a.hud.Get().readyQuestCount > 0 {
																col = core.RGB(0xfde047)
															}
															return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
														},
													},
												},
											},
											core.View{
												Style: core.Style{Height: core.Pt(1), Background: core.RGBA(0xf3d48a, 0.22)},
											},
											core.Text{
												TestID:      "quest-tracker",
												ContentFunc: func() string { return a.hud.Get().questLine },
												Style:       core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightMedium, NumberOfLines: 2, TextOverflow: core.EllipsizeTail},
											},
											core.Show{
												When: func() bool { return a.hud.Get().trackedQuestCount > 0 },
												Then: func(*core.Scope) core.Node {
													trackedRowNode := func(slotIdx int) core.Node {
														return core.Show{
															When: func() bool { return a.hud.Get().trackedQuestCount > slotIdx },
															Then: func(*core.Scope) core.Node {
																return core.View{
																	TestID: fmt.Sprintf("quest-tracker-sub-%d", slotIdx),
																	Style:  core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Padding: core.Edges{Top: 2}, Gap: 4},
																	Children: []core.Node{
																		core.View{
																			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5, FlexGrow: 1},
																			Children: []core.Node{
																				core.View{
																					StyleFunc: func() core.Style {
																						row := a.hud.Get().trackedQuests[slotIdx]
																						bg, _ := questCategoryColors(data.QuestCategory(row.cat))
																						return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(1, 6)}
																					},
																					Children: []core.Node{
																						core.Text{
																							ContentFunc: func() string {
																								row := a.hud.Get().trackedQuests[slotIdx]
																								return data.QuestCategoryName(data.QuestCategory(row.cat))
																							},
																							StyleFunc: func() core.Style {
																								row := a.hud.Get().trackedQuests[slotIdx]
																								_, fg := questCategoryColors(data.QuestCategory(row.cat))
																								return core.Style{Color: fg, FontSize: 9, FontWeight: core.FontWeightBold}
																							},
																						},
																					},
																				},
																				core.Text{
																					ContentFunc: func() string { return a.hud.Get().trackedQuests[slotIdx].title },
																					Style:       core.Style{Color: aeSoft, FontSize: 10, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
																				},
																			},
																		},
																		core.Text{
																			ContentFunc: func() string { return a.hud.Get().trackedQuests[slotIdx].progress },
																			StyleFunc: func() core.Style {
																				col := aeGreen
																				if a.hud.Get().trackedQuests[slotIdx].ready {
																					col = core.RGB(0xfde047)
																				}
																				return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
																			},
																		},
																	},
																}
															},
														}
													}
													rows := []core.Node{core.View{Style: core.Style{Height: core.Pt(1), Background: core.RGBA(0xf3d48a, 0.14)}}}
													for i := range maxTrackedQuests {
														rows = append(rows, trackedRowNode(i))
													}
													return core.View{
														Style:    core.Style{Gap: 3, Padding: core.Edges{Top: 2}},
														Children: rows,
													}
												},
											},
										},
									}
								},
							},
							// Compact Live World Event Tracker Card (visible in Hub while a World Event is active)
							core.Show{
								When: func() bool {
									vm := a.hud.Get()
									return vm.zone == protocol.ZoneHub && vm.weActive && !a.addonEnabled(AddonCleanUI)
								},
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "hud-we-banner",
										Style: core.Style{
											Width:        core.Pt(226),
											Background:   core.RGBA(0x1e1b4b, 0.88),
											BorderWidth:  1,
											BorderColor:  aeGoldBorder,
											CornerRadius: 10,
											Padding:      core.Symmetric(6, 9),
											Gap:          4,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															def := progression.WorldEventCatalog[min(int(vm.weIdx), len(progression.WorldEventCatalog)-1)]
															return "世界事件 · " + def.Name
														},
														Style: core.Style{Color: aeGoldText, FontSize: 10, FontWeight: core.FontWeightBold},
													},
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															if vm.weCompleted {
																return "已完成"
															}
															return fmt.Sprintf("%d/%d · %ds", vm.weProgress, vm.weGoal, vm.weTimeLeft)
														},
														Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 9.5, FontWeight: core.FontWeightBold},
													},
												},
											},
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 6},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															vm := a.hud.Get()
															def := progression.WorldEventCatalog[min(int(vm.weIdx), len(progression.WorldEventCatalog)-1)]
															return fmt.Sprintf("%s · %dm", def.Location, vm.weDist)
														},
														Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 9.5},
													},
													core.View{
														Style: core.Style{Direction: core.Row, Gap: 4},
														Children: []core.Node{
															base.Button{
																TestID:  "hud-we-go",
																OnPress: func(core.PressEvent) { a.sendEventCmd(protocol.EventActWETeleport) },
																Style:   core.Style{Background: core.RGB(0x2563eb), CornerRadius: 999, Padding: core.Symmetric(2, 7)},
																Children: []core.Node{
																	core.Text{Content: "前往", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9, FontWeight: core.FontWeightBold}},
																},
															},
															base.Button{
																TestID: "hud-we-open",
																OnPress: func(core.PressEvent) {
																	a.closeAllModals()
																	a.eventTab.Set(1)
																	a.eventOpen.Set(true)
																},
																Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(2, 7)},
																Children: []core.Node{
																	core.Text{Content: "详情", Style: core.Style{Color: aeGoldBtnText, FontSize: 9, FontWeight: core.FontWeightBold}},
																},
															},
														},
													},
												},
											},
										},
									}
								},
							},
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style: core.Style{
									MaxWidth:     core.Pt(226),
									Background:   aeHudDarkLite,
									CornerRadius: 999,
									Padding:      core.Symmetric(3, 10),
								},
								Children: []core.Node{
									core.Text{
										TestID: "net-status",
										ContentFunc: func() string {
											vm := a.hud.Get()
											if gpuErr := a.gpuStatus.Get(); gpuErr != "" {
												return gpuErr
											}
											return fmt.Sprintf("房间 %d · %s · %.0f秒", vm.roomID, vm.mode, vm.encounterSec)
										},
										Style: textStyle(9.5, aeMuted),
									},
								},
							},
						},
					},
				},
			},
			// Bottom row: Party Chat (left) | Player Vitals & 1-6 Skills (center) | Clickable MMO Dock (right)
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignEnd, Gap: 6},
				Children: []core.Node{
					// Bottom-Left: Tabbed Chat Frame (综合 / 小队 / 战斗 + Full Input Bar)
					core.View{
						TestID: "chat-frame",
						Style:  core.Style{Width: core.Pt(276), AlignItems: core.AlignStart, Gap: 3},
						Children: []core.Node{
							// Chat Channel Tabs + Quick /roll button
							core.View{
								Style: core.Style{
									Width:          core.Pt(276),
									Direction:      core.Row,
									JustifyContent: core.JustifySpaceBetween,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, Gap: 3},
										Children: []core.Node{
											chatTabBtn(0, "综合"),
											chatTabBtn(1, "小队"),
											chatTabBtn(2, "战斗"),
										},
									},
									base.Button{
										TestID: "chat-roll-btn",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendChat("/roll")
											}
										},
										Style: core.Style{
											Background:   aeHudDarkLite,
											BorderWidth:  1,
											BorderColor:  aeHudGoldBorder,
											CornerRadius: 999,
											Padding:      core.Symmetric(2, 9),
										},
										Children: []core.Node{
											core.Text{Content: "掷骰 /roll", Style: core.Style{Color: aeGoldText, FontSize: 9.5, FontWeight: core.FontWeightSemibold}},
										},
									},
								},
							},
							// Chat Message Viewport (click to start typing)
							core.View{
								TestID: "chat-feed",
								Role:   core.RoleButton,
								OnPress: func(core.PressEvent) {
									if !a.chatOpen.Get() {
										a.actions.Reset()
										a.chatOpen.Set(true)
									}
								},
								StyleFunc: func() core.Style {
									bg := aeHudDarkLite
									border := core.RGBA(0xf3d48a, 0.28)
									if a.chatOpen.Get() {
										bg = aeHudDark
										border = aeGoldText
									}
									return core.Style{
										Width:          core.Pt(276),
										Height:         core.Pt(118),
										Background:     bg,
										BorderWidth:    1,
										BorderColor:    border,
										CornerRadius:   12,
										Padding:        core.Edges{Top: 7, Bottom: 7, Left: 10, Right: 10},
										JustifyContent: core.JustifyEnd,
										Gap:            3,
										Overflow:       core.Hidden,
									}
								},
								Children: []core.Node{
									chatRowNode(0),
									chatRowNode(1),
									chatRowNode(2),
									chatRowNode(3),
									chatRowNode(4),
									chatRowNode(5),
								},
							},
							// Flood-mute countdown or /r reply target (ExtTagChatState), right above the input.
							core.Show{
								When: func() bool { return a.chatInputHint() != "" },
								Then: func(*core.Scope) core.Node {
									return core.Text{
										TestID:      "chat-input-hint",
										ContentFunc: a.chatInputHint,
										Style:       core.Style{Width: core.Pt(276), Color: aeGoldText, FontSize: 10, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
									}
								},
							},
							// Docked Chat Input Row (live Input when chatOpen, clean click-to-chat bar when idle)
							core.Show{
								When: func() bool { return a.chatOpen.Get() },
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: core.Style{
											Width:        core.Pt(276),
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Background:   core.RGBA(0x0a0914, 0.95),
											BorderWidth:  1.2,
											BorderColor:  core.RGB(0x60a5fa),
											CornerRadius: 3,
											Padding:      core.Edges{Top: 3, Bottom: 3, Left: 7, Right: 5},
											Gap:          6,
										},
										Children: []core.Node{
											core.Text{
												Content: "[小队]",
												Style:   core.Style{Color: core.RGB(0x60a5fa), FontSize: 10.5, FontWeight: core.FontWeightBold},
											},
											base.Input{
												TestID:      "chat-input",
												AutoFocus:   true,
												MaxLength:   protocol.MaxChatLen,
												Placeholder: "输入消息或 /roll ...",
												Value:       func() string { return a.chatDraft.Get() },
												Style: core.Style{
													FlexGrow:   1,
													FlexShrink: core.Shrink(1),
													Background: core.RGBA(0x000000, 0),
													Color:      core.RGB(0xf8fafc),
													FontSize:   11,
													Padding:    core.Symmetric(2, 2),
												},
												OnChange: func(v string) { a.chatDraft.Set(v) },
												OnSubmit: func(text string) {
													a.submitChat(text)
												},
											},
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return core.View{
										Role: core.RoleButton,
										OnPress: func(core.PressEvent) {
											a.actions.Reset()
											a.chatOpen.Set(true)
										},
										Style: core.Style{
											Width:          core.Pt(276),
											Direction:      core.Row,
											JustifyContent: core.JustifySpaceBetween,
											AlignItems:     core.AlignCenter,
											Background:     aeHudDarkLite,
											BorderWidth:    1,
											BorderColor:    aeHudGoldBorder,
											CornerRadius:   999,
											Padding:        core.Symmetric(4, 12),
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return "[小队] " + a.pressPrompt("chat", "发言...") },
												Style:       core.Style{Color: aeMuted, FontSize: 10},
											},
											core.Text{
												Content: "Enter",
												Style:   core.Style{Color: aeGoldText, FontSize: 9.5, FontWeight: core.FontWeightSemibold},
											},
										},
									}
								},
							},
						},
					},
					// Bottom-Center: Nearby NPC prompt + Player HP/MP/Cast Bars + 4 Clickable Skill Slots
					core.View{
						PointerEvents: core.PointerEventsBoxNone,
						Style:         core.Style{AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Show{
								When: func() bool { return a.hud.Get().nearbyLootCount > 0 },
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "hud-loot-pickup",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
											}
										},
										Style: core.Style{
											Background:   core.RGBA(0x1e1b4b, 0.92),
											BorderWidth:  1.5,
											BorderColor:  core.RGB(0xfacc15),
											CornerRadius: 999,
											Padding:      core.Symmetric(6, 14),
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return a.hud.Get().nearbyLootPrompt },
												Style:       textStyle(12, core.RGB(0xfef08a)),
											},
										},
									}
								},
							},
							core.Show{
								When: func() bool { return a.hud.Get().npcPrompt != "" },
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "npc-interact-prompt",
										OnPress: func(core.PressEvent) {
											a.interactNearbyNPC()
										},
										Style: core.Style{
											Background:   core.RGBA(0x0f172a, 0.90),
											BorderWidth:  1.4,
											BorderColor:  core.RGB(0xfbbf24),
											CornerRadius: 10,
											Padding:      core.Symmetric(6, 14),
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return a.hud.Get().npcPrompt },
												Style:       textStyle(12, core.RGB(0xfef08a)),
											},
										},
									}
								},
							},
							// Compact Cast Bar (visible only while casting a skill)
							core.Show{
								When: func() bool { return a.hud.Get().castSlot > 0 },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID:        "hud-cast-bar",
										PointerEvents: core.PointerEventsNone,
										Style: core.Style{
											Width:          core.Pt(260),
											Height:         core.Pt(18),
											Background:     core.RGBA(0x0b0e1a, 0.90),
											BorderWidth:    1,
											BorderColor:    core.RGBA(0xfbbf24, 0.65),
											CornerRadius:   5,
											Overflow:       core.Hidden,
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
										},
										Children: []core.Node{
											core.View{
												TestID: "hud-cast-fill",
												StyleFunc: func() core.Style {
													prog := a.hud.Get().castProg
													if prog < 0 {
														prog = 0
													}
													if prog > 1 {
														prog = 1
													}
													return core.Style{
														Position:   core.Absolute,
														Top:        core.Pt(0),
														Left:       core.Pt(0),
														Width:      core.Pt(core.Points(260 * prog)),
														Height:     core.Pt(18),
														Background: core.RGB(0xd97706),
													}
												},
											},
											core.Text{
												TestID: "hud-cast-text",
												ContentFunc: func() string {
													vm := a.hud.Get()
													if vm.castSlot > 0 && int(vm.castSlot) <= len(vm.skillLabels) {
														return fmt.Sprintf("吟唱 %s %.0f%%", vm.skillLabels[vm.castSlot-1], vm.castProg*100)
													}
													return ""
												},
												Style: textStyle(10.5, core.RGB(0xfef08a)),
											},
										},
									}
								},
							},
							// Spell Hover Tooltip anchored cleanly above Action Bar
							core.Show{
								When: func() bool { return a.hoveredSkill.Get() >= 0 },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID:        "skill-tooltip",
										PointerEvents: core.PointerEventsNone,
										Style: core.Style{
											Width:        core.Pt(280),
											Background:   core.RGBA(0x090812, 0.96),
											BorderWidth:  1.2,
											BorderColor:  core.RGB(0x52427a),
											CornerRadius: 4,
											Padding:      core.Symmetric(7, 10),
											Gap:          3,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{
														ContentFunc: func() string {
															idx := a.hoveredSkill.Get()
															switch idx {
															case 6:
																return "生命药水"
															case 7:
																return "法力药水"
															}
															if idx < 0 || idx >= protocol.AbilitySlots {
																return ""
															}
															cls := a.bundle.ClassByIndex(a.activeClassIdx())
															return zhSkill(cls.Skills[idx])
														},
														Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 12, FontWeight: core.FontWeightBold},
													},
													core.Text{
														ContentFunc: func() string {
															idx := a.hoveredSkill.Get()
															switch idx {
															case 6:
																return "快捷键 Q"
															case 7:
																return "快捷键 7"
															}
															if idx < 0 || idx >= protocol.AbilitySlots {
																return ""
															}
															return fmt.Sprintf("快捷键 %d", idx+1)
														},
														Style: core.Style{Color: core.RGB(0x94a3b8), FontSize: 10, FontWeight: core.FontWeightSemibold},
													},
												},
											},
											core.Text{
												ContentFunc: func() string {
													idx := a.hoveredSkill.Get()
													switch idx {
													case 6:
														return fmt.Sprintf("立即恢复大量生命值 · 背包剩余 %d 瓶", bagItemCount(a.profileSig.Get(), "health-potion"))
													case 7:
														return fmt.Sprintf("立即恢复法力值 · 背包剩余 %d 瓶", bagItemCount(a.profileSig.Get(), "mana-potion"))
													}
													if idx < 0 || idx >= protocol.AbilitySlots {
														return ""
													}
													cls := a.bundle.ClassByIndex(a.activeClassIdx())
													sk := cls.Skills[idx]
													elemName, _ := skillElementTag(sk.Element)
													cdStr := "瞬发"
													for _, ab := range a.bundle.Abilities.Abilities {
														if ab.ID == sk.ID {
															if ab.CastTime > 0 && ab.Cooldown > 0 {
																cdStr = fmt.Sprintf("吟唱 %.1f秒 · 冷却 %.1f秒", ab.CastTime.Seconds(), ab.Cooldown.Seconds())
															} else if ab.Cooldown > 0 {
																cdStr = fmt.Sprintf("冷却 %.1f秒", ab.Cooldown.Seconds())
															}
															break
														}
													}
													if idx == 5 {
														return fmt.Sprintf("[%s] %s · 需能量 100%%（当前 %.0f%%）", elemName, cdStr, a.hud.Get().selfEnergy)
													}
													if sk.ManaCost > 0 {
														return fmt.Sprintf("[%s] %s · 耗蓝 %.0f", elemName, cdStr, sk.ManaCost)
													}
													return fmt.Sprintf("[%s] %s", elemName, cdStr)
												},
												Style: core.Style{Color: core.RGB(0x93c5fd), FontSize: 10},
											},
											core.Show{
												When: func() bool {
													idx := a.hoveredSkill.Get()
													return idx >= 0 && idx < protocol.AbilitySlots
												},
												Then: func(*core.Scope) core.Node {
													return core.Text{
														ContentFunc: func() string {
															idx := a.hoveredSkill.Get()
															if idx < 0 || idx >= protocol.AbilitySlots {
																return ""
															}
															cls := a.bundle.ClassByIndex(a.activeClassIdx())
															return cls.Skills[idx].Description
														},
														Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 10},
													}
												},
											},
										},
									}
								},
							},
							// Quick travel to the original hubs and the five scenic districts.
							core.Show{
								When: func() bool { return a.teleportOpen.Get() },
								Then: func(*core.Scope) core.Node {
									ftButtons := make([]core.Node, 0, len(world.FastTravelSpots))
									for i, sp := range world.FastTravelSpots {
										idx := i
										spot := sp
										ftButtons = append(ftButtons, base.Button{
											TestID: fmt.Sprintf("teleport-ft-%d", idx),
											OnPress: func(core.PressEvent) {
												if a.session != nil {
													_ = a.session.SendCommand(protocol.Command{
														Kind: protocol.CmdMovementAction,
														Arg:  protocol.MoveActFastTravelBase + uint8(idx),
													})
												}
												a.teleportOpen.Set(false)
											},
											Style: core.Style{
												Width:        core.Pt(132),
												Background:   aeCreamAlt,
												BorderWidth:  1,
												BorderColor:  aeGoldBorder,
												CornerRadius: 9,
												Padding:      core.Symmetric(3, 7),
												Gap:          1,
											},
											Children: []core.Node{
												core.Text{Content: spot.Name, Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
												core.Text{Content: spot.Subtitle, Style: core.Style{Color: aeTextSubOnCr, FontSize: 8.5}},
											},
										})
									}
									return core.View{
										TestID: "teleport-popover",
										Style: core.Style{
											Width:        core.Pt(436),
											Background:   aeCreamBg,
											BorderWidth:  1.6,
											BorderColor:  aeGoldBorder,
											CornerRadius: 14,
											Padding:      core.All(10),
											Gap:          7,
										},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
												Children: []core.Node{
													core.Text{Content: "大陆快速传送", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
													base.Button{
														TestID:  "teleport-close",
														OnPress: func(core.PressEvent) { a.teleportOpen.Set(false) },
														Style:   core.Style{Background: aeCreamAlt, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 10, Padding: core.Symmetric(2, 7)},
														Children: []core.Node{
															core.Text{Content: "关闭", Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}},
														},
													},
												},
											},
											core.View{
												Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 5},
												Children: ftButtons,
											},
										},
									}
								},
							},
							// Compact Live Hunter Beast & Combat Summons HUD Control Strip
							core.Show{
								When: func() bool {
									if pv := a.activePetView(); pv != nil && (pv.ActiveBeast > 0 || pv.ActiveBattlePet > 0) {
										return true
									}
									return a.hud.Get().activeSummonCount > 0
								},
								Then: func(*core.Scope) core.Node {
									quickSumBtn := func(idx uint8, short string) core.Node {
										return base.Button{
											TestID:  fmt.Sprintf("hud-sum-%d", idx),
											OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActCastSummonBase + idx) },
											StyleFunc: func() core.Style {
												cd := uint8(0)
												if pv := a.activePetView(); pv != nil {
													cd = pv.SummonCDs[idx]
												}
												bg := core.RGBA(0x7c3aed, 0.88)
												if idx == 2 {
													bg = core.RGBA(0x16a34a, 0.88)
												}
												if cd > 0 {
													bg = core.RGBA(0x334155, 0.85)
												}
												return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(1.5, 6)}
											},
											Children: []core.Node{
												core.Text{
													ContentFunc: func() string {
														if pv := a.activePetView(); pv != nil && pv.SummonCDs[idx] > 0 {
															return fmt.Sprintf("%s%d", short, pv.SummonCDs[idx])
														}
														return short
													},
													Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9, FontWeight: core.FontWeightBold},
												},
											},
										}
									}
									return core.View{
										TestID: "hud-pet-bar",
										Style: core.Style{
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Background:   aeHudDark,
											BorderWidth:  1,
											BorderColor:  aeHudGoldBorder,
											CornerRadius: 999,
											Padding:      core.Symmetric(3, 9),
											Gap:          6,
										},
										Children: []core.Node{
											core.Show{
												When: func() bool {
													pv := a.activePetView()
													return pv != nil && pv.ActiveBeast > 0
												},
												Then: func(*core.Scope) core.Node {
													return core.View{
														Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
														Children: []core.Node{
															core.Text{
																TestID: "hud-beast-label",
																ContentFunc: func() string {
																	pv := a.activePetView()
																	if pv == nil || pv.ActiveBeast == 0 || int(pv.ActiveBeast) > len(progression.HunterBeastCatalog) {
																		return ""
																	}
																	def := progression.HunterBeastCatalog[pv.ActiveBeast-1]
																	if pv.BeastMaxHP > 0 && pv.BeastHP <= 0 {
																		return fmt.Sprintf("战兽:%s [倒下]", def.Name)
																	}
																	return fmt.Sprintf("战兽:%s %d/%d [%s]", def.Name, pv.BeastHP, pv.BeastMaxHP, beastStanceLabel(pv.BeastStance))
																},
																Style: core.Style{Color: core.RGB(0x86efac), FontSize: 9.5, FontWeight: core.FontWeightBold},
															},
															base.Button{
																TestID:  "hud-beast-atk",
																OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastCmdAttack) },
																Style:   core.Style{Background: core.RGBA(0xdc2626, 0.85), CornerRadius: 999, Padding: core.Symmetric(1.5, 6)},
																Children: []core.Node{
																	core.Text{Content: "攻", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9, FontWeight: core.FontWeightBold}},
																},
															},
															base.Button{
																TestID:  "hud-beast-follow",
																OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastCmdFollow) },
																Style:   core.Style{Background: core.RGBA(0x0284c7, 0.85), CornerRadius: 999, Padding: core.Symmetric(1.5, 6)},
																Children: []core.Node{
																	core.Text{Content: "跟", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9, FontWeight: core.FontWeightBold}},
																},
															},
															base.Button{
																TestID:  "hud-beast-spec",
																OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastCmdSpecial) },
																StyleFunc: func() core.Style {
																	bg := core.RGBA(0xd97706, 0.90)
																	if pv := a.activePetView(); pv != nil && pv.BeastSpecCD > 0 {
																		bg = core.RGBA(0x334155, 0.85)
																	}
																	return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(1.5, 6)}
																},
																Children: []core.Node{
																	core.Text{
																		ContentFunc: func() string {
																			if pv := a.activePetView(); pv != nil && pv.BeastSpecCD > 0 {
																				return fmt.Sprintf("技%d", pv.BeastSpecCD)
																			}
																			return "技"
																		},
																		Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9, FontWeight: core.FontWeightBold},
																	},
																},
															},
															base.Button{
																TestID:  "hud-beast-mend",
																OnPress: func(core.PressEvent) { a.sendPetCmd(protocol.PetActBeastMend) },
																Style:   core.Style{Background: core.RGBA(0x16a34a, 0.88), CornerRadius: 999, Padding: core.Symmetric(1.5, 6)},
																Children: []core.Node{
																	core.Text{
																		ContentFunc: func() string {
																			if pv := a.activePetView(); pv != nil && pv.BeastMaxHP > 0 && pv.BeastHP <= 0 {
																				return "复"
																			}
																			return "疗"
																		},
																		Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9, FontWeight: core.FontWeightBold},
																	},
																},
															},
														},
													}
												},
											},
											core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 3},
												Children: []core.Node{
													quickSumBtn(0, "水"),
													quickSumBtn(1, "炮"),
													quickSumBtn(2, "图"),
													quickSumBtn(3, "武"),
												},
											},
											core.Text{
												TestID: "hud-summon-label",
												ContentFunc: func() string {
													out := a.hud.Get().activeSummonSummary
													if out != "" {
														return "在场:" + out
													}
													return ""
												},
												Style: core.Style{Color: core.RGB(0x7dd3fc), FontSize: 9.5, FontWeight: core.FontWeightBold},
											},
										},
									}
								},
							},
							// Compact Locomotion Capsule (live mode badge + Walk/Fly/AutoRun/Teleport pills)
							core.View{
								TestID: "move-hud-capsule",
								Style: core.Style{
									Direction:    core.Row,
									AlignItems:   core.AlignCenter,
									Background:   aeHudDark,
									BorderWidth:  1,
									BorderColor:  aeHudGoldBorder,
									CornerRadius: 999,
									Padding:      core.Symmetric(3, 8),
									Gap:          5,
								},
								Children: []core.Node{
									core.Text{
										TestID: "move-mode-badge",
										ContentFunc: func() string {
											vm := a.hud.Get()
											switch vm.moveMode {
											case protocol.MoveModeWalk:
												return "行走"
											case protocol.MoveModeSprint:
												return "疾跑"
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
											default:
												if a.walkMode.Get() {
													return "行走"
												}
												return "奔跑"
											}
										},
										StyleFunc: func() core.Style {
											vm := a.hud.Get()
											col := aeGoldText
											switch vm.moveMode {
											case protocol.MoveModeSwim:
												col = core.RGB(0x67e8f9)
											case protocol.MoveModeFly, protocol.MoveModeMountFly:
												col = core.RGB(0xfef08a)
											case protocol.MoveModeGlide, protocol.MoveModeDoubleJump:
												col = core.RGB(0x4ade80)
											}
											return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
										},
									},
									core.View{Style: core.Style{Width: core.Pt(1), Height: core.Pt(12), Background: core.RGBA(0xffffff, 0.18)}},
									base.Button{
										TestID:  "move-toggle-walk",
										OnPress: func(core.PressEvent) { a.walkMode.Set(!a.walkMode.Get()) },
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.walkMode.Get() {
												bg = core.RGBA(0x92400e, 0.92)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if a.walkMode.Get() {
														return "步行中"
													}
													return "步/跑"
												},
												Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightSemibold},
											},
										},
									},
									base.Button{
										TestID: "move-toggle-fly",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActToggleFly})
											}
										},
										StyleFunc: func() core.Style {
											vm := a.hud.Get()
											bg := core.RGBA(0x1e293b, 0.72)
											if vm.moveMode == protocol.MoveModeFly || vm.moveMode == protocol.MoveModeMountFly {
												bg = core.RGBA(0x0369a1, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{ContentFunc: func() string { return "飞行 " + a.inputHint("toggle_fly") }, Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 9.5, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID:  "move-toggle-autorun",
										OnPress: func(core.PressEvent) { a.autoRun.Set(!a.autoRun.Get()) },
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.autoRun.Get() {
												bg = core.RGBA(0x065f46, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{ContentFunc: func() string { return "自动 " + a.inputHint("toggle_autorun") }, Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightSemibold}},
										},
									},
									base.Button{
										TestID: "move-open-teleport",
										OnPress: func(core.PressEvent) {
											open := !a.teleportOpen.Get()
											a.closeAllModals()
											a.teleportOpen.Set(open)
										},
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.teleportOpen.Get() {
												bg = core.RGBA(0x5b21b6, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{ContentFunc: func() string { return "传送 " + a.inputHint("open_teleport") }, Style: core.Style{Color: core.RGB(0xd8b4fe), FontSize: 9.5, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID: "hud-prof-btn",
										OnPress: func(core.PressEvent) {
											open := !a.profOpen.Get()
											a.closeAllModals()
											a.profOpen.Set(open)
										},
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.profOpen.Get() {
												bg = core.RGBA(0xb45309, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{ContentFunc: func() string { return "专业 " + a.inputHint("professions") }, Style: core.Style{Color: core.RGB(0xfde68a), FontSize: 9.5, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID: "hud-pet-btn",
										OnPress: func(core.PressEvent) {
											open := !a.petOpen.Get()
											a.closeAllModals()
											a.petOpen.Set(open)
										},
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.petOpen.Get() {
												bg = core.RGBA(0x7c3aed, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{ContentFunc: func() string { return "宠物 " + a.inputHint("pets") }, Style: core.Style{Color: core.RGB(0xe9d5ff), FontSize: 9.5, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID: "hud-ach-btn",
										OnPress: func(core.PressEvent) {
											open := !a.achOpen.Get()
											a.closeAllModals()
											a.achOpen.Set(open)
										},
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.achOpen.Get() {
												bg = core.RGBA(0xca8a04, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if cnt := a.unclaimedAchievementCount(); cnt > 0 {
														return fmt.Sprintf("成就 F5 · %d", cnt)
													}
													return "成就 F5"
												},
												Style: core.Style{Color: core.RGB(0xfef08a), FontSize: 9.5, FontWeight: core.FontWeightBold},
											},
										},
									},
									base.Button{
										TestID: "hud-event-btn",
										OnPress: func(core.PressEvent) {
											open := !a.eventOpen.Get()
											a.closeAllModals()
											a.eventOpen.Set(open)
										},
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.eventOpen.Get() {
												bg = core.RGBA(0xdb2777, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if cnt := a.readyEventRewardCount(); cnt > 0 {
														return fmt.Sprintf("活动 F6 · %d", cnt)
													}
													return "活动 F6"
												},
												Style: core.Style{Color: core.RGB(0xfbcfe8), FontSize: 9.5, FontWeight: core.FontWeightBold},
											},
										},
									},
									base.Button{
										TestID: "hud-addon-btn",
										OnPress: func(core.PressEvent) {
											open := !a.addonOpen.Get()
											a.closeAllModals()
											a.addonOpen.Set(open)
										},
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.addonOpen.Get() {
												bg = core.RGBA(0x0284c7, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return "插件 " + a.inputHint("addons") },
												Style:       core.Style{Color: core.RGB(0xbae6fd), FontSize: 9.5, FontWeight: core.FontWeightBold},
											},
										},
									},
									base.Button{
										TestID: "hud-ops-btn",
										OnPress: func(core.PressEvent) {
											open := !a.opsOpen.Get()
											a.closeAllModals()
											a.opsOpen.Set(open)
										},
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.opsOpen.Get() {
												bg = core.RGBA(0x0f766e, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return "运营 " + a.inputHint("ops") },
												Style:       core.Style{Color: core.RGB(0x99f6e4), FontSize: 9.5, FontWeight: core.FontWeightBold},
											},
										},
									},
									base.Button{
										TestID: "hud-realm-btn",
										OnPress: func(core.PressEvent) {
											open := !a.realmOpen.Get()
											a.closeAllModals()
											a.realmOpen.Set(open)
										},
										StyleFunc: func() core.Style {
											bg := core.RGBA(0x1e293b, 0.72)
											if a.realmOpen.Get() {
												bg = core.RGBA(0xb91c1c, 0.95)
											}
											return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(2, 7)}
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return "殿堂 " + a.inputHint("realm") },
												Style:       core.Style{Color: core.RGB(0xfecaca), FontSize: 9.5, FontWeight: core.FontWeightBold},
											},
										},
									},
								},
							},
							// Built-in UI Plugin: ExtraBar 6-slot Consumables & Profession Gadgets Secondary Bar
							core.Show{
								When: func() bool { return a.addonEnabled(AddonExtraBar) || a.actionBarPage.Get() == 1 },
								Then: func(*core.Scope) core.Node {
									slots := make([]core.Node, len(extraBarSlots))
									for i, sp := range extraBarSlots {
										spec := sp
										slots[i] = base.Button{
											TestID:  fmt.Sprintf("hud-extrabar-%d", i),
											OnPress: func(core.PressEvent) { a.useBagItemByID(spec.itemID) },
											Style: core.Style{
												Direction:    core.Row,
												AlignItems:   core.AlignCenter,
												Background:   core.RGBA(0x131d38, 0.92),
												BorderWidth:  1,
												BorderColor:  aeHudGoldBorder,
												CornerRadius: 7,
												Padding:      core.Symmetric(3, 7),
												Gap:          4,
											},
											Children: []core.Node{
												core.Text{Content: spec.short, Style: core.Style{Color: aeGoldText, FontSize: 9.5, FontWeight: core.FontWeightBold}},
												core.Text{
													ContentFunc: func() string {
														return fmt.Sprintf("×%d", bagItemCount(a.profileSig.Get(), spec.itemID))
													},
													Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 9, FontWeight: core.FontWeightSemibold},
												},
											},
										}
									}
									return core.View{
										TestID: "hud-extra-bar",
										Style: core.Style{
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Background:   aeHudDark,
											BorderWidth:  1,
											BorderColor:  aeHudGoldBorder,
											CornerRadius: 10,
											Padding:      core.Symmetric(3, 6),
											Gap:          4,
										},
										Children: slots,
									}
								},
							},
							// Action Bar: Mount Quick-Dock + Square Gold-Bordered Slots (1-4 + Q/7) + Circular Violet E & Gold Q Orbs
							core.View{
								TestID: "hud-action-bar",
								Style: core.Style{
									Direction:  core.Row,
									AlignItems: core.AlignEnd,
									Gap:        6,
								},
								Children: []core.Node{
									core.View{
										Style: core.Style{
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Background:   aeHudDark,
											BorderWidth:  1,
											BorderColor:  aeHudGoldBorder,
											CornerRadius: 12,
											Padding:      core.Symmetric(4, 5),
											Gap:          4,
										},
										Children: []core.Node{
											core.View{
												OnMouseEnter: func(core.MouseEvent) {
													if a.hud.Get().mountedID > 0 {
														a.hoveredDock.Set("收起坐骑 Z")
													} else {
														a.hoveredDock.Set("召唤坐骑 Z")
													}
												},
												OnMouseLeave: func(core.MouseEvent) { a.hoveredDock.Set("") },
												Children: []core.Node{
													base.Button{
														TestID: "hud-mount-btn",
														OnPress: func(core.PressEvent) {
															a.toggleMount()
														},
														StyleFunc: func() core.Style {
															vm := a.hud.Get()
															mounted := vm.mountedID > 0
															inDungeon := vm.zone == protocol.ZoneDungeon
															id := vm.mountedID
															if id == 0 {
																id = a.mountSelectedDefaultID()
															}
															theme := mountThemeFor(id)
															bg := core.RGBA(0x131d38, 0.92)
															bdr := aeHudGoldBorder
															if mounted {
																bg = core.RGBA(0x0c2d48, 0.96)
																bdr = theme.accent
															} else if inDungeon {
																bg = core.RGBA(0x0f172a, 0.65)
																bdr = core.RGBA(0x64748b, 0.35)
															}
															return core.Style{
																Width:          core.Pt(42),
																Height:         core.Pt(42),
																CornerRadius:   9,
																Background:     bg,
																BorderWidth:    1.4,
																BorderColor:    bdr,
																JustifyContent: core.JustifyCenter,
																AlignItems:     core.AlignCenter,
															}
														},
														Children: []core.Node{
															core.Icon{
																SVGFunc: func() *core.SVG {
																	id := a.hud.Get().mountedID
																	if id == 0 {
																		id = a.mountSelectedDefaultID()
																	}
																	return mountThemeFor(id).icon()
																},
																StyleFunc: func() core.Style {
																	vm := a.hud.Get()
																	id := vm.mountedID
																	if id == 0 {
																		id = a.mountSelectedDefaultID()
																	}
																	col := aeGoldText
																	if vm.mountedID > 0 {
																		col = mountThemeFor(id).accent
																	} else if vm.zone == protocol.ZoneDungeon {
																		col = core.RGBA(0x94a3b8, 0.45)
																	}
																	return core.Style{Width: core.Pt(19), Height: core.Pt(19), Color: col}
																},
															},
															core.Text{
																ContentFunc: func() string { return a.inputHint("mount") },
																Style: core.Style{
																	Position:   core.Absolute,
																	Top:        core.Pt(2),
																	Left:       core.Pt(4),
																	Color:      aeGoldText,
																	FontSize:   9,
																	FontWeight: core.FontWeightBold,
																},
															},
														},
													},
												},
											},
											core.View{
												OnMouseEnter: func(core.MouseEvent) { a.hoveredDock.Set("坐骑图鉴") },
												OnMouseLeave: func(core.MouseEvent) { a.hoveredDock.Set("") },
												Children: []core.Node{
													base.Button{
														TestID: "hud-mount-panel-btn",
														OnPress: func(core.PressEvent) {
															open := !a.mountOpen.Get()
															a.closeAllModals()
															if open {
																a.mountSelected.Set(a.mountSelectedDefaultID())
															}
															a.mountOpen.Set(open)
														},
														StyleFunc: func() core.Style {
															active := a.mountOpen.Get()
															bg := core.RGBA(0x162040, 0.88)
															bdr := aeHudGoldBorder
															if active {
																bg = aeGold
																bdr = aeGoldText
															}
															return core.Style{
																Width:          core.Pt(24),
																Height:         core.Pt(42),
																CornerRadius:   7,
																Background:     bg,
																BorderWidth:    1.1,
																BorderColor:    bdr,
																JustifyContent: core.JustifyCenter,
																AlignItems:     core.AlignCenter,
															}
														},
														Children: []core.Node{
															core.Icon{
																SVG: lucide.Crown(),
																StyleFunc: func() core.Style {
																	col := aeGoldText
																	if a.mountOpen.Get() {
																		col = aeGoldBtnText
																	}
																	return core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: col}
																},
															},
														},
													},
												},
											},
										},
									},
									core.View{
										Style: core.Style{
											Direction:    core.Row,
											AlignItems:   core.AlignCenter,
											Background:   aeHudDark,
											BorderWidth:  1,
											BorderColor:  aeHudGoldBorder,
											CornerRadius: 12,
											Padding:      core.Symmetric(4, 6),
											Gap:          4,
										},
										Children: []core.Node{
											skillSlot(0),
											skillSlot(1),
											skillSlot(2),
											skillSlot(3),
											potionSlot("potion-hp-btn", "Q", "health-potion", 6, func() {
												a.pendingUseHP = true
											}),
											potionSlot("potion-mp-btn", "7", "mana-potion", 7, func() {
												a.pendingUseMP = true
											}),
											// Action Bar Page Switcher (1/2) & Lock Micro-Column
											core.View{
												Style: core.Style{Gap: 3, AlignItems: core.AlignCenter},
												Children: []core.Node{
													base.Button{
														TestID: "hud-bar-page",
														OnPress: func(core.PressEvent) {
															if a.actionBarLocked.Get() {
																return
															}
															a.actionBarPage.Set((a.actionBarPage.Get() + 1) % 2)
														},
														Style: core.Style{
															Width:          core.Pt(22),
															Height:         core.Pt(19),
															Background:     core.RGBA(0x162040, 0.92),
															BorderWidth:    1,
															BorderColor:    aeHudGoldBorder,
															CornerRadius:   5,
															AlignItems:     core.AlignCenter,
															JustifyContent: core.JustifyCenter,
														},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string { return fmt.Sprintf("%d", a.actionBarPage.Get()+1) },
																Style:       core.Style{Color: aeGoldText, FontSize: 9.5, FontWeight: core.FontWeightBold},
															},
														},
													},
													base.Button{
														TestID: "hud-bar-lock",
														OnPress: func(core.PressEvent) {
															a.actionBarLocked.Set(!a.actionBarLocked.Get())
															a.saveUIConfig()
														},
														StyleFunc: func() core.Style {
															bg := core.RGBA(0x162040, 0.92)
															if a.actionBarLocked.Get() {
																bg = core.RGBA(0xb45309, 0.95)
															}
															return core.Style{
																Width:          core.Pt(22),
																Height:         core.Pt(19),
																Background:     bg,
																BorderWidth:    1,
																BorderColor:    aeHudGoldBorder,
																CornerRadius:   5,
																AlignItems:     core.AlignCenter,
																JustifyContent: core.JustifyCenter,
															}
														},
														Children: []core.Node{
															core.Text{
																ContentFunc: func() string {
																	if a.actionBarLocked.Get() {
																		return "锁"
																	}
																	return "开"
																},
																Style: core.Style{Color: aeGoldText, FontSize: 8.5, FontWeight: core.FontWeightBold},
															},
														},
													},
												},
											},
										},
									},
									// Signature circular Elemental Skill (5) & Elemental Burst (6) orbs
									skillSlot(4),
									skillSlot(5),
								},
							},
							// Slim Lavender-Violet XP Bar (#C3A2F7) directly beneath Action Bar
							core.View{
								TestID:        "hud-xp-bar",
								PointerEvents: core.PointerEventsNone,
								Style: core.Style{
									Width:          core.Pt(426),
									Height:         core.Pt(14),
									Background:     core.RGBA(0x0e152c, 0.78),
									BorderWidth:    1,
									BorderColor:    aeHudGoldBorder,
									CornerRadius:   6,
									Overflow:       core.Hidden,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{
									core.View{
										TestID: "hud-xp-fill",
										StyleFunc: func() core.Style {
											vm := a.hud.Get()
											next := vm.nextXP
											if next == 0 {
												next = 150
											}
											frac := float32(vm.xp) / float32(next)
											if frac < 0 {
												frac = 0
											}
											if frac > 1 {
												frac = 1
											}
											return core.Style{
												Position:   core.Absolute,
												Top:        core.Pt(0),
												Left:       core.Pt(0),
												Width:      core.Pt(core.Points(426 * frac)),
												Height:     core.Pt(14),
												Background: aeViolet,
											}
										},
									},
									core.Text{
										TestID: "hud-xp-text",
										ContentFunc: func() string {
											vm := a.hud.Get()
											lvl := vm.level
											if lvl < 1 {
												lvl = 1
											}
											next := vm.nextXP
											if next == 0 {
												next = 150
											}
											pct := float32(vm.xp) / float32(next) * 100
											if pct > 100 {
												pct = 100
											}
											txt := fmt.Sprintf("Lv.%d · 经验 %d / %d (%.0f%%)", lvl, vm.xp, next, pct)
											if vm.talentPoints > 0 {
												txt += fmt.Sprintf(" · +%d 天赋点", vm.talentPoints)
											}
											return txt
										},
										Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
					// Bottom-Right: Exact 5x2 .sq Gold-Bordered Micro-Menu Grid from Aeloria v3 Mockup
					core.View{
						TestID: "hud-micro-dock",
						Style:  core.Style{AlignItems: core.AlignEnd, Gap: 5},
						Children: []core.Node{
							core.Show{
								When: func() bool { return a.hoveredDock.Get() != "" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID:        "dock-tooltip",
										PointerEvents: core.PointerEventsNone,
										Style: core.Style{
											Background:   aeHudDark,
											BorderWidth:  1,
											BorderColor:  aeHudGoldStrong,
											CornerRadius: 8,
											Padding:      core.Symmetric(4, 10),
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return a.hoveredDock.Get() },
												Style:       core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
											},
										},
									}
								},
							},
							// Row 1 (5 icons): 角色 C | 背包 B | 天赋 N | 任务 L | 地图 M (unified gold-line .sq grid matching 07_world.png)
							core.View{
								TestID: "hud-bag-bar",
								Style:  core.Style{Direction: core.Row, Gap: 5},
								Children: []core.Node{
									microIconBtn("dock-char", "角色 C", 36, lucide.User, func() bool { return a.charOpen.Get() }, false, nil, func() {
										open := !a.charOpen.Get()
										a.closeAllModals()
										a.charOpen.Set(open)
									}),
									microIconBtn("dock-bag", "背包 B", 36, lucide.ShoppingBag, func() bool { return a.bagOpen.Get() }, false, nil, func() {
										open := !a.bagOpen.Get()
										a.closeAllModals()
										a.bagTab.Set(0)
										a.bagOpen.Set(open)
									}),
									microIconBtn("dock-skill", "技能书 V", 36, lucide.BookOpen, func() bool { return a.skillOpen.Get() }, false, nil, func() {
										open := !a.skillOpen.Get()
										a.closeAllModals()
										a.skillOpen.Set(open)
									}),
									microIconBtn("dock-talent", "天赋 N", 36, lucide.Sparkles, func() bool { return a.talentOpen.Get() }, false, func() bool { return a.hud.Get().talentPoints > 0 }, func() {
										open := !a.talentOpen.Get()
										a.closeAllModals()
										a.talentOpen.Set(open)
									}),
									microIconBtn("dock-quest", "任务日志 L", 36, lucide.ScrollText, func() bool { return a.questOpen.Get() }, false, nil, func() {
										open := !a.questOpen.Get()
										a.closeAllModals()
										a.questOpen.Set(open)
									}),
									microIconBtn("dock-map", "地图 M", 36, lucide.Map, func() bool { return a.worldMapOpen.Get() }, false, nil, func() {
										open := !a.worldMapOpen.Get()
										a.closeAllModals()
										a.worldMapOpen.Set(open)
									}),
								},
							},
							// Row 2 (5 icons): 社交 O | 拍卖行 Y | 组队查找 I | 商城祈愿 U (金色高亮) | 设置 Esc
							core.View{
								TestID: "hud-micro-menu",
								Style:  core.Style{Direction: core.Row, Gap: 5},
								Children: []core.Node{
									microIconBtn("dock-social", "社交 O", 36, lucide.Users, func() bool { return a.socialOpen.Get() }, false, func() bool {
										_ = a.socialVer.Get()
										return a.unclaimedMailCount() > 0 || a.pendingFriendNotifyCount() > 0
									}, func() {
										open := !a.socialOpen.Get()
										a.closeAllModals()
										a.socialOpen.Set(open)
									}),
									microIconBtn("dock-guild", "公会 F", 36, lucide.Flag, func() bool { return a.guildOpen.Get() }, false, func() bool {
										g := a.activeGuild()
										return g != nil && !g.CheckedInToday
									}, func() {
										open := !a.guildOpen.Get()
										a.closeAllModals()
										a.guildOpen.Set(open)
									}),
									microIconBtn("dock-auction", "拍卖行 / 经济 Y", 36, lucide.Gavel, func() bool { return a.auctionOpen.Get() }, false, func() bool { return a.unclaimedMailCount() > 0 || a.activeTrade() != nil }, func() {
										open := !a.auctionOpen.Get()
										a.closeAllModals()
										a.auctionOpen.Set(open)
									}),
									microIconBtn("dock-lfg", "副本秘境 I", 36, lucide.Shield, func() bool { return a.lfgOpen.Get() || a.activeQueue() != nil }, false, func() bool { return a.activeQueue() != nil }, func() {
										open := !a.lfgOpen.Get()
										a.closeAllModals()
										a.lfgOpen.Set(open)
									}),
									microIconBtn("dock-shop", "商城与祈愿 U", 36, lucide.Store, func() bool { return a.shopOpen.Get() }, true, nil, func() {
										open := !a.shopOpen.Get()
										a.closeAllModals()
										a.shopOpen.Set(open)
									}),
									microIconBtn("dock-settings", "设置 Esc", 36, lucide.Settings, func() bool { return a.settingsOpen.Get() }, false, nil, func() {
										open := !a.settingsOpen.Get()
										a.closeAllModals()
										a.settingsOpen.Set(open)
									}),
								},
							},
						},
					},
				},
			},
			// Full-screen Death / Wipe Respawn Overlay
			core.Show{
				When: func() bool {
					vm := a.hud.Get()
					return vm.connected && vm.selfMaxHP > 0 && (vm.selfHP <= 0 || vm.encounterState == protocol.EncounterWipe)
				},
				Then: func(*core.Scope) core.Node {
					return core.View{
						TestID: "death-overlay",
						Style: core.Style{
							Position:       core.Absolute,
							Top:            core.Pt(0),
							Right:          core.Pt(0),
							Bottom:         core.Pt(0),
							Left:           core.Pt(0),
							Background:     core.RGBA(0x280c14, 0.62),
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
							Gap:            14,
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									if a.hud.Get().encounterState == protocol.EncounterWipe {
										return "团队灭团"
									}
									return "你已阵亡"
								},
								Style: core.Style{Color: core.RGB(0xfecaca), FontSize: 34, FontWeight: core.FontWeightBold},
							},
							core.Text{
								Content: "灵魂正在圣殿复苏，点击下方按钮立即重新挑战或返回主城。",
								Style:   core.Style{Color: core.RGB(0xf1f5f9), FontSize: 13},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 12},
								Children: []core.Node{
									base.Button{
										TestID: "death-respawn-btn",
										OnPress: func(core.PressEvent) {
											a.pendingRestart = true
										},
										Style: core.Style{Background: core.RGB(0xd97706), BorderWidth: 1.2, BorderColor: core.RGB(0xfde047), CornerRadius: 5, Padding: core.Symmetric(10, 24)},
										Children: []core.Node{
											core.Text{Content: "重新挑战 / 复活", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 13.5, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID: "death-hub-btn",
										OnPress: func(core.PressEvent) {
											if a.session != nil {
												_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub})
											}
										},
										Style: core.Style{Background: core.RGB(0x1f1933), BorderWidth: 1, BorderColor: core.RGB(0x6e54b5), CornerRadius: 5, Padding: core.Symmetric(10, 20)},
										Children: []core.Node{
											core.Text{Content: "返回圣殿主城", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 13, FontWeight: core.FontWeightSemibold}},
										},
									},
								},
							},
						},
					}
				},
			},
			// Full-screen Dungeon Victory / Clear Settlement Overlay
			core.Show{
				When: func() bool {
					vm := a.hud.Get()
					return vm != nil && vm.connected && vm.zone == protocol.ZoneDungeon && vm.encounterState == protocol.EncounterVictory && !a.victoryDismissed.Get()
				},
				Then: func(*core.Scope) core.Node {
					return a.dungeonVictoryOverlay()
				},
			},
			// Loading screen while the server moves the party between a hub shard and its instance.
			core.Show{
				When: func() bool {
					vm := a.hud.Get()
					return vm != nil && vm.transferLine != ""
				},
				Then: func(*core.Scope) core.Node {
					return core.View{
						TestID: "zone-transfer-overlay",
						Style: core.Style{
							Position:       core.Absolute,
							Top:            core.Pt(0),
							Right:          core.Pt(0),
							Bottom:         core.Pt(0),
							Left:           core.Pt(0),
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
							Background:     core.RGBA(0x0b0a14, 0.92),
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									if vm := a.hud.Get(); vm != nil {
										return vm.transferLine
									}
									return ""
								},
								Style: textStyle(18, core.RGB(0xfde68a)),
							},
						},
					}
				},
			},
		},
	}
}

func dungeonClearGrade(clearSec uint16) (string, core.Color) {
	switch {
	case clearSec > 0 && clearSec <= 45:
		return "S", core.RGB(0xfbbf24)
	case clearSec > 0 && clearSec <= 90:
		return "A", core.RGB(0x38bdf8)
	default:
		return "B", core.RGB(0x34d399)
	}
}

func (a *clientApp) dungeonVictoryOverlay() core.Node {
	clearInfo := func() (wing uint8, diff uint8, clearSec uint16, gold uint32, xp uint32, newBest bool, drops []protocol.BagItemView) {
		vm := a.hud.Get()
		if vm != nil {
			wing = vm.encounterIdx
			diff = vm.difficulty
			if vm.encounterSec > 0 {
				clearSec = uint16(vm.encounterSec)
			}
		}
		if prof := a.profileSig.Get(); prof != nil && prof.LastClear != nil {
			lc := prof.LastClear
			wing = lc.Wing
			diff = lc.Difficulty
			clearSec = lc.ClearSec
			gold = lc.GoldGained
			xp = lc.XPGained
			newBest = lc.NewBest
			drops = lc.Drops
		}
		return
	}

	nextTarget := func(wing, diff uint8) (nextWing, nextDiff uint8, label string) {
		if wing >= data.RaidWingStart {
			bossIdx := wing - data.RaidWingStart
			if bossIdx+1 < data.RaidBossCount {
				return wing + 1, diff, fmt.Sprintf("挑战下一首领 (%d/3)", bossIdx+2)
			}
			if diff+1 < data.DifficultyCount {
				return data.RaidWingStart, diff + 1, fmt.Sprintf("挑战%s团本", dungeonDifficultyLabel(diff+1))
			}
			return data.RaidWingStart, diff, "再战深渊圣殿"
		}
		// Mythic Ascent only opens the owned keystone's dungeon, so the M+ suggestion follows the keystone and is skipped without one.
		prof := a.profileSig.Get()
		keyLevel := ownedKeystoneFromProfile(prof)
		if diff+1 < data.DiffAscent {
			nextWing = wing
			nextDiff = diff + 1
			label = fmt.Sprintf("挑战%s难度", dungeonDifficultyLabel(nextDiff))
			return
		}
		if keyLevel > 0 {
			return prof.InstanceProgress.KeystoneWing, data.DiffAscent, fmt.Sprintf("开启钥石 +%d · %s", selectedKeystoneFromProfile(prof), dungeonWingDisplayName(prof.InstanceProgress.KeystoneWing))
		}
		if wing < 2 {
			nextWing = wing + 1
			nextDiff = 0
			label = fmt.Sprintf("前往%s", dungeonWingDisplayName(nextWing))
			return
		}
		return 0, data.DiffNormal, fmt.Sprintf("前往%s", dungeonWingDisplayName(0))
	}

	dropTile := func(idx int) core.Node {
		return core.Show{
			When: func() bool {
				_, _, _, _, _, _, drops := clearInfo()
				return idx < len(drops)
			},
			Then: func(*core.Scope) core.Node {
				getDrop := func() protocol.BagItemView {
					_, _, _, _, _, _, drops := clearInfo()
					if idx < len(drops) {
						return drops[idx]
					}
					return protocol.BagItemView{}
				}
				return core.View{
					TestID: fmt.Sprintf("victory-drop-%d", idx),
					OnMouseEnter: func(ev core.MouseEvent) {
						if d := getDrop(); d.ItemID != "" {
							a.setHoveredItem(itemHoverTarget{kind: hoverPreviewItem, slotIdx: 100 + idx, itemID: d.ItemID, pos: ev.PagePosition})
						}
					},
					OnMouseMove: func(ev core.MouseEvent) {
						if d := getDrop(); d.ItemID != "" {
							a.setHoveredItem(itemHoverTarget{kind: hoverPreviewItem, slotIdx: 100 + idx, itemID: d.ItemID, pos: ev.PagePosition})
						}
					},
					OnMouseLeave: func(core.MouseEvent) {
						a.clearHoveredItem(hoverPreviewItem, 100+idx)
					},
					Style: core.Style{
						Width:      core.Pt(86),
						AlignItems: core.AlignCenter,
						Gap:        4,
					},
					Children: []core.Node{
						core.View{
							StyleFunc: func() core.Style {
								d := getDrop()
								_, border, _ := zhItemRarity(a.bundle, d.ItemID)
								return core.Style{
									Width:          core.Pt(52),
									Height:         core.Pt(52),
									CornerRadius:   9,
									BorderWidth:    1.8,
									BorderColor:    border,
									Background:     core.RGBA(0x0b1024, 0.92),
									Overflow:       core.Hidden,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								}
							},
							Children: []core.Node{
								core.Image{
									SourceFunc: func() core.ImageSource {
										return itemIconSource(getDrop().ItemID)
									},
									Style: core.Style{Width: core.Pt(50), Height: core.Pt(50)},
								},
							},
						},
						core.Text{
							ContentFunc: func() string {
								d := getDrop()
								name := zhItemByID(a.bundle, d.ItemID)
								if d.Count > 1 {
									return fmt.Sprintf("%s ×%d", name, d.Count)
								}
								return name
							},
							StyleFunc: func() core.Style {
								d := getDrop()
								_, col, _ := zhItemRarity(a.bundle, d.ItemID)
								return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
							},
						},
					},
				}
			},
		}
	}

	dropNodes := make([]core.Node, 6)
	for i := range 6 {
		dropNodes[i] = dropTile(i)
	}

	return core.View{
		TestID: "victory-overlay",
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Background:     core.RGBA(0x070c1c, 0.62),
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Width:        core.Pt(560),
					Background:   core.RGBA(0x0e152c, 0.95),
					BorderWidth:  1.6,
					BorderColor:  core.RGBA(0xf3d48a, 0.78),
					CornerRadius: 18,
					Padding:      core.All(24),
					AlignItems:   core.AlignCenter,
					Gap:          14,
				},
				Children: []core.Node{
					// Header row with Clear Grade + Title + Dismiss
					core.View{
						Style: core.Style{
							Width:          core.Pct(100),
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceBetween,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
								Children: []core.Node{
									core.View{
										StyleFunc: func() core.Style {
											_, _, sec, _, _, _, _ := clearInfo()
											_, col := dungeonClearGrade(sec)
											return core.Style{
												Width:          core.Pt(54),
												Height:         core.Pt(54),
												CornerRadius:   27,
												Background:     core.RGBA(0x162040, 0.96),
												BorderWidth:    2.2,
												BorderColor:    col,
												JustifyContent: core.JustifyCenter,
												AlignItems:     core.AlignCenter,
											}
										},
										Children: []core.Node{
											core.Text{
												TestID: "victory-grade",
												ContentFunc: func() string {
													_, _, sec, _, _, _, _ := clearInfo()
													g, _ := dungeonClearGrade(sec)
													return g
												},
												StyleFunc: func() core.Style {
													_, _, sec, _, _, _, _ := clearInfo()
													_, col := dungeonClearGrade(sec)
													return core.Style{Color: col, FontSize: 28, FontWeight: core.FontWeightBold}
												},
											},
										},
									},
									core.View{
										Style: core.Style{Gap: 3},
										Children: []core.Node{
											core.View{
												Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
												Children: []core.Node{
													core.Text{
														Content: "秘境通关",
														Style:   core.Style{Color: core.RGB(0xfef3c7), FontSize: 24, FontWeight: core.FontWeightBold},
													},
													core.Show{
														When: func() bool {
															_, _, _, _, _, newBest, _ := clearInfo()
															return newBest
														},
														Then: func(*core.Scope) core.Node {
															return core.View{
																TestID: "victory-new-best",
																Style: core.Style{
																	Background:   core.RGB(0xd97706),
																	CornerRadius: 999,
																	Padding:      core.Symmetric(2, 9),
																},
																Children: []core.Node{
																	core.Text{Content: "新纪录", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 10.5, FontWeight: core.FontWeightBold}},
																},
															}
														},
													},
												},
											},
											core.Text{
												ContentFunc: func() string {
													wing, diff, _, _, _, _, _ := clearInfo()
													return fmt.Sprintf("%s · %s难度", dungeonWingDisplayName(wing), dungeonDifficultyLabel(diff))
												},
												Style: core.Style{Color: aeSoft, FontSize: 13},
											},
										},
									},
								},
							},
							base.Button{
								TestID:  "victory-close-btn",
								OnPress: func(core.PressEvent) { a.victoryDismissed.Set(true) },
								Style: core.Style{
									Width:          core.Pt(30),
									Height:         core.Pt(30),
									CornerRadius:   15,
									Background:     core.RGBA(0x1e293b, 0.85),
									BorderWidth:    1,
									BorderColor:    core.RGBA(0x94a3b8, 0.5),
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{
									core.Text{Content: "×", Style: core.Style{Color: aeIvory, FontSize: 16, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},

					// Metrics strip: Clear Time, XP, Gold
					core.View{
						Style: core.Style{
							Width:          core.Pct(100),
							Direction:      core.Row,
							JustifyContent: core.JustifySpaceAround,
							Background:     core.RGBA(0x162040, 0.85),
							BorderWidth:    1,
							BorderColor:    core.RGBA(0x64748b, 0.35),
							CornerRadius:   12,
							Padding:        core.Symmetric(10, 14),
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
								Children: []core.Node{
									core.Text{Content: "通关耗时", Style: core.Style{Color: aeSoft, FontSize: 11}},
									core.Text{
										ContentFunc: func() string {
											_, _, sec, _, _, _, _ := clearInfo()
											return formatClearTime(sec)
										},
										Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 16, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.View{
								Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
								Children: []core.Node{
									core.Text{Content: "获得经验", Style: core.Style{Color: aeSoft, FontSize: 11}},
									core.Text{
										ContentFunc: func() string {
											_, _, _, _, xp, _, _ := clearInfo()
											return fmt.Sprintf("+%d XP", xp)
										},
										Style: core.Style{Color: core.RGB(0x7dd3fc), FontSize: 16, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.View{
								Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
								Children: []core.Node{
									core.Text{Content: "获得金币", Style: core.Style{Color: aeSoft, FontSize: 11}},
									core.Text{
										ContentFunc: func() string {
											_, _, _, gold, _, _, _ := clearInfo()
											return fmt.Sprintf("+%d 金币", gold)
										},
										Style: core.Style{Color: core.RGB(0xfde047), FontSize: 16, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},

					// Random Dungeon Extra Bonus Banner (when cleared via Random Matchmaking)
					core.Show{
						When: func() bool {
							prof := a.profileSig.Get()
							return prof != nil && prof.LastClear != nil && prof.LastClear.RandomBonus
						},
						Then: func(*core.Scope) core.Node {
							return core.View{
								TestID: "victory-random-bonus",
								Style: core.Style{
									Width:          core.Pct(100),
									Direction:      core.Row,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
									Background:     core.RGBA(0x3b1f78, 0.92),
									BorderWidth:    1.2,
									BorderColor:    aeGold,
									CornerRadius:   10,
									Padding:        core.Symmetric(7, 12),
									Gap:            8,
								},
								Children: []core.Node{
									core.Icon{SVG: lucide.Dices(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: aeGoldText}},
									core.Text{
										ContentFunc: func() string {
											prof := a.profileSig.Get()
											if prof == nil || prof.LastClear == nil {
												return ""
											}
											lc := prof.LastClear
											return fmt.Sprintf("随机秘境额外奖励：金币 +%d · 经验 +%d · 星辉结晶 ×%d", lc.RandomGold, lc.RandomXP, lc.RandomShards)
										},
										Style: core.Style{Color: core.RGB(0xfef3c7), FontSize: 12, FontWeight: core.FontWeightBold},
									},
								},
							}
						},
					},

					// Loot Drops Section
					core.View{
						Style: core.Style{
							Width:        core.Pct(100),
							Background:   core.RGBA(0x111a34, 0.88),
							BorderWidth:  1,
							BorderColor:  core.RGBA(0xf3d48a, 0.25),
							CornerRadius: 12,
							Padding:      core.All(12),
							AlignItems:   core.AlignCenter,
							Gap:          10,
						},
						Children: []core.Node{
							core.Text{Content: "战利品结算（已自动存入背包）", Style: core.Style{Color: core.RGB(0xf3d48a), FontSize: 12, FontWeight: core.FontWeightBold}},
							core.View{
								Style:    core.Style{Direction: core.Row, JustifyContent: core.JustifyCenter, Gap: 8},
								Children: dropNodes,
							},
						},
					},

					// Action buttons
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 10},
						Children: []core.Node{
							base.Button{
								TestID: "victory-retry-btn",
								OnPress: func(core.PressEvent) {
									a.victoryDismissed.Set(true)
									a.pendingRestart = true
								},
								Style: core.Style{
									Background:   core.RGB(0x1e293b),
									BorderWidth:  1.2,
									BorderColor:  core.RGB(0x64748b),
									CornerRadius: 999,
									Padding:      core.Symmetric(9, 18),
								},
								Children: []core.Node{
									core.Text{Content: "再次挑战", Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 13, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID: "victory-next-btn",
								OnPress: func(core.PressEvent) {
									wing, diff, _, _, _, _, _ := clearInfo()
									nw, nd, _ := nextTarget(wing, diff)
									a.enterSelectedDungeon(nw, nd)
								},
								Style: core.Style{
									Background:   aeGold,
									BorderWidth:  1.4,
									BorderColor:  aeGoldDarkText,
									CornerRadius: 999,
									Padding:      core.Symmetric(9, 20),
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											wing, diff, _, _, _, _, _ := clearInfo()
											_, _, label := nextTarget(wing, diff)
											return label
										},
										Style: core.Style{Color: aeGoldBtnText, FontSize: 13, FontWeight: core.FontWeightBold},
									},
								},
							},
							base.Button{
								TestID: "victory-requeue-random-btn",
								OnPress: func(core.PressEvent) {
									_, diff, _, _, _, _, _ := clearInfo()
									a.victoryDismissed.Set(true)
									a.startDungeonQueue(lfgSelectRandom, diff)
								},
								Style: core.Style{
									Background:   core.RGB(0x5b21b6),
									BorderWidth:  1.2,
									BorderColor:  core.RGB(0xc4b5fd),
									CornerRadius: 999,
									Padding:      core.Symmetric(9, 16),
								},
								Children: []core.Node{
									core.Text{Content: "再排随机", Style: core.Style{Color: core.RGB(0xfef3c7), FontSize: 13, FontWeight: core.FontWeightBold}},
								},
							},
							base.Button{
								TestID: "victory-hub-btn",
								OnPress: func(core.PressEvent) {
									a.victoryDismissed.Set(false)
									if a.session != nil {
										_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub})
									}
								},
								Style: core.Style{
									Background:   core.RGB(0x1f1933),
									BorderWidth:  1.2,
									BorderColor:  core.RGB(0x8b5cf6),
									CornerRadius: 999,
									Padding:      core.Symmetric(9, 18),
								},
								Children: []core.Node{
									core.Text{Content: "返回主城", Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 13, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
				},
			},
		},
	}
}
