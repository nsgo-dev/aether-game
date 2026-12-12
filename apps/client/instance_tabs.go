package main

import (
	"fmt"
	"math/bits"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func wingClearStats(prof *protocol.ProfileUpdate, wingIdx, diff int) (clears, bestSec uint16) {
	if prof == nil || wingIdx < 0 || wingIdx >= 3 {
		return 0, 0
	}
	if diff >= 0 && diff < 3 {
		return prof.WingClears[wingIdx][diff], prof.WingBestSec[wingIdx][diff]
	}
	if diff == int(data.DiffMythicPlus) && prof.InstanceProgress != nil {
		return prof.InstanceProgress.WingClearsMPlus[wingIdx], prof.InstanceProgress.WingBestMPlus[wingIdx]
	}
	return 0, 0
}

// lockoutResetCountdown formats the time left until the next weekly lockout reset (data.NextLockoutReset) as days, hours and minutes.
func lockoutResetCountdown(now time.Time) string {
	left := data.NextLockoutReset(now).Sub(now)
	mins := int(left.Minutes())
	if left > time.Duration(mins)*time.Minute {
		mins++
	}
	d, h, m := mins/(24*60), mins/60%24, mins%60
	if d > 0 {
		return fmt.Sprintf("%d 天 %d 小时 %d 分后重置", d, h, m)
	}
	return fmt.Sprintf("%d 小时 %d 分后重置", h, m)
}

func raidBossMaskForDiff(prof *protocol.ProfileUpdate, diff uint8) uint8 {
	if prof == nil || prof.InstanceProgress == nil {
		return 0
	}
	return prof.InstanceProgress.RaidBossMask[diff%data.DifficultyCount] & 0x07
}

func raidAnyFullCleared(prof *protocol.ProfileUpdate) bool {
	if prof == nil || prof.InstanceProgress == nil {
		return false
	}
	for _, mask := range prof.InstanceProgress.RaidBossMask {
		if mask&0x07 == 0x07 {
			return true
		}
	}
	return false
}

// selectedKeystoneFromProfile returns the level the owned keystone will be run at, or 0 without a keystone.
func selectedKeystoneFromProfile(prof *protocol.ProfileUpdate) uint8 {
	owned := ownedKeystoneFromProfile(prof)
	if owned == 0 {
		return 0
	}
	if sel := prof.InstanceProgress.SelectedKeyLevel; sel >= progression.MinKeystoneLevel && sel <= owned {
		return sel
	}
	return owned
}

// ownedKeystoneFromProfile returns the owned keystone level, or 0 without a keystone.
func ownedKeystoneFromProfile(prof *protocol.ProfileUpdate) uint8 {
	if prof == nil || prof.InstanceProgress == nil || prof.InstanceProgress.OwnedKeyLevel < progression.MinKeystoneLevel {
		return 0
	}
	return prof.InstanceProgress.OwnedKeyLevel
}

// keystoneTimerLabel formats the remaining keystone run time as m:ss, or the overtime as +m:ss once the timer ran out.
func keystoneTimerLabel(limitSec, elapsedSec uint16) string {
	rem := int(limitSec) - int(elapsedSec)
	sign := ""
	if rem < 0 {
		sign = "+"
		rem = -rem
	}
	return fmt.Sprintf("%s%d:%02d", sign, rem/60, rem%60)
}

// mythicPlusKeyBar renders the compact M+ Keystone level selector (+2..+15) and
// live weekly affix badges when Difficulty == DiffMythicPlus.
func (a *clientApp) mythicPlusKeyBar() core.Node {
	stepBtn := func(testID, label string, delta int) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				// The server only runs the owned keystone, at any level from +2 up to the owned level.
				owned := int(ownedKeystoneFromProfile(a.profileSig.Get()))
				if owned == 0 {
					a.sendInstanceAction(protocol.InstanceActSelectKeyBase + progression.MinKeystoneLevel)
					return
				}
				cur := int(a.lfgKeyLevel.Get())
				if cur < int(progression.MinKeystoneLevel) || cur > owned {
					cur = int(selectedKeystoneFromProfile(a.profileSig.Get()))
				}
				next := cur + delta
				if next < int(progression.MinKeystoneLevel) {
					next = int(progression.MinKeystoneLevel)
				}
				if next > owned {
					next = owned
				}
				a.lfgKeyLevel.Set(uint8(next))
				a.sendInstanceAction(protocol.InstanceActSelectKeyBase + uint8(next))
			},
			Style: core.Style{
				Width:          core.Pt(24),
				Height:         core.Pt(22),
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeGoldBorder,
				CornerRadius:   6,
				JustifyContent: core.JustifyCenter,
				AlignItems:     core.AlignCenter,
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
			},
		}
	}

	return core.Show{
		When: func() bool { return a.lfgDifficulty.Get() == data.DiffMythicPlus },
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID: "lfg-mplus-bar",
				Style: core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     core.RGB(0xfef3c7),
					BorderWidth:    1.1,
					BorderColor:    core.RGB(0xd97706),
					CornerRadius:   10,
					Padding:        core.Symmetric(5, 10),
					Gap:            8,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.Text{Content: "秘境钥石", Style: core.Style{Color: core.RGB(0x92400e), FontSize: 11, FontWeight: core.FontWeightBold}},
							stepBtn("lfg-key-minus", "-", -1),
							core.Text{
								TestID: "lfg-key-level",
								ContentFunc: func() string {
									prof := a.profileSig.Get()
									owned := ownedKeystoneFromProfile(prof)
									if owned == 0 {
										return "未持有钥石"
									}
									kl := a.lfgKeyLevel.Get()
									if kl < progression.MinKeystoneLevel || kl > owned {
										kl = selectedKeystoneFromProfile(prof)
									}
									wing := prof.InstanceProgress.KeystoneWing
									return fmt.Sprintf("+%d 层 · %s", kl, zhName(a.dungeonEncounterForWing(int(wing)).Name))
								},
								Style: core.Style{Color: core.RGB(0xb45309), FontSize: 12, FontWeight: core.FontWeightBold},
							},
							stepBtn("lfg-key-plus", "+", 1),
						},
					},
					core.Text{
						TestID: "lfg-mplus-affixes",
						ContentFunc: func() string {
							kl := a.lfgKeyLevel.Get()
							if kl < progression.MinKeystoneLevel {
								kl = selectedKeystoneFromProfile(a.profileSig.Get())
							}
							labels := data.AffixLabels(data.ActiveAffixesForRun(data.DiffMythicPlus, kl, data.AffixWeekIndex(a.serverNow())))
							return "本周词缀：" + strings.Join(labels, " · ")
						},
						Style: core.Style{Color: core.RGB(0x92400e), FontSize: 10.5, FontWeight: core.FontWeightBold},
					},
				},
			}
		},
	}
}

// raidTabView renders Tab 1 of the Instance Hub: the 10-player Raid "星穹深渊圣殿"
// with 4 difficulties, 3 sequential Raid bosses, mechanic handbook tags, Resume,
// Weekly Raid Vault claim, and Lockout Reset.
func (a *clientApp) raidTabView(diffBtns []core.Node) core.Node {
	bossCards := make([]core.Node, len(data.RaidBosses))
	for i, bm := range data.RaidBosses {
		idx := i
		meta := bm
		enc := a.dungeonEncounterForWing(int(meta.WingIdx))
		mechPills := make([]core.Node, len(meta.Mechanics))
		for mi, mLabel := range meta.Mechanics {
			lbl := mLabel
			mechPills[mi] = core.View{
				Style: core.Style{
					Background:   aeCreamPillBg,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 999,
					Padding:      core.Symmetric(1, 7),
				},
				Children: []core.Node{
					core.Text{Content: lbl, Style: core.Style{Color: aeNavy, FontSize: 9.5, FontWeight: core.FontWeightBold}},
				},
			}
		}

		bossCards[i] = core.View{
			TestID: fmt.Sprintf("raid-boss-card-%d", idx),
			StyleFunc: func() core.Style {
				mask := raidBossMaskForDiff(a.profileSig.Get(), a.lfgDifficulty.Get())
				defeated := mask&(1<<uint(idx)) != 0
				bg := aeCreamCard
				bd := aeCreamBorder
				if defeated {
					bg = core.RGB(0xf0fdf4)
					bd = core.RGB(0x86efac)
				}
				return core.Style{
					Direction:      core.Row,
					JustifyContent: core.JustifySpaceBetween,
					AlignItems:     core.AlignCenter,
					Background:     bg,
					BorderWidth:    1.2,
					BorderColor:    bd,
					CornerRadius:   11,
					Padding:        core.Symmetric(6, 11),
					Gap:            10,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 3},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
							Children: []core.Node{
								core.View{
									Style: core.Style{Background: core.RGB(0x5b21b6), CornerRadius: 999, Padding: core.Symmetric(1, 7)},
									Children: []core.Node{
										core.Text{Content: fmt.Sprintf("%d/3", idx+1), Style: core.Style{Color: core.RGB(0xfef3c7), FontSize: 9.5, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{Content: meta.Name, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
								core.Text{
									ContentFunc: func() string {
										d := data.DifficultyByID(a.lfgDifficulty.Get())
										hp := int(enc.BossMaxHP * d.HPMult)
										return fmt.Sprintf("Lv.%d+ · 首领生命 %d", meta.RecommendedLv, hp)
									},
									Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10},
								},
								core.Text{
									ContentFunc: func() string {
										mask := raidBossMaskForDiff(a.profileSig.Get(), a.lfgDifficulty.Get())
										if mask&(1<<uint(idx)) != 0 {
											return "本周已击败 ✓"
										}
										return "待开荒"
									},
									StyleFunc: func() core.Style {
										mask := raidBossMaskForDiff(a.profileSig.Get(), a.lfgDifficulty.Get())
										col := core.RGB(0xb45309)
										if mask&(1<<uint(idx)) != 0 {
											col = core.RGB(0x15803d)
										}
										return core.Style{Color: col, FontSize: 10, FontWeight: core.FontWeightBold}
									},
								},
							},
						},
						core.Text{
							Content: meta.Summary,
							Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 10, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
						},
						core.View{
							Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 5},
							Children: mechPills,
						},
					},
				},
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
					Children: []core.Node{
						base.Button{
							TestID: fmt.Sprintf("raid-queue-boss-%d", idx),
							OnPress: func(core.PressEvent) {
								a.raidFinderTarget.Set(idx)
								a.startRaidQueue(idx, a.lfgDifficulty.Get())
							},
							Style: core.Style{
								Background:   aeNavy,
								BorderWidth:  1,
								BorderColor:  aeNavy,
								CornerRadius: 999,
								Padding:      core.Symmetric(5, 10),
							},
							Children: []core.Node{
								core.Text{Content: "跨服匹配", Style: core.Style{Color: aeNavyIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
							},
						},
						base.Button{
							TestID: fmt.Sprintf("raid-enter-boss-%d", idx),
							OnPress: func(core.PressEvent) {
								diff := a.lfgDifficulty.Get()
								a.enterSelectedDungeon(meta.WingIdx, diff)
							},
							Style: core.Style{
								Background:   aeGold,
								BorderWidth:  1.1,
								BorderColor:  aeGoldBorder,
								CornerRadius: 999,
								Padding:      core.Symmetric(5, 11),
							},
							Children: []core.Node{
								core.Text{Content: "直接挑战", Style: core.Style{Color: aeGoldBtnText, FontSize: 10.5, FontWeight: core.FontWeightBold}},
							},
						},
					},
				},
			},
		}
	}

	raidRoleBtn := func(testID, label string, roleBit uint8, sig *core.Signal[bool]) core.Node {
		return base.Button{
			TestID: testID,
			OnPress: func(core.PressEvent) {
				next := !sig.Get()
				if !next {
					other := 0
					if a.lfgRoleTank.Get() && roleBit != protocol.QueueRoleTank {
						other++
					}
					if a.lfgRoleHeal.Get() && roleBit != protocol.QueueRoleHealer {
						other++
					}
					if a.lfgRoleDPS.Get() && roleBit != protocol.QueueRoleDPS {
						other++
					}
					if other == 0 {
						return
					}
				}
				sig.Set(next)
			},
			StyleFunc: func() core.Style {
				on := sig.Get()
				bg := aeCreamCard
				bdr := aeCreamBorder
				if on {
					bg = aeCreamSelBg
					bdr = core.RGB(0x7c3aed)
				}
				return core.Style{
					Background:   bg,
					BorderWidth:  1.2,
					BorderColor:  bdr,
					CornerRadius: 999,
					Padding:      core.Symmetric(3, 10),
				}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						col := aeNavy
						if sig.Get() {
							col = core.RGB(0x5b21b6)
						}
						return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	return core.View{
		TestID: "lfg-raid-view",
		Style:  core.Style{Gap: 6},
		Children: []core.Node{
			// 4-Difficulty selector bar
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 8},
				Children: diffBtns,
			},
			a.mythicPlusKeyBar(),
			// 10-Player Cross-Realm Raid Finder Bar (LFR)
			core.View{
				TestID: "raid-finder-bar",
				Style: core.Style{
					Background:   core.RGB(0xf5f3ff),
					BorderWidth:  1.2,
					BorderColor:  core.RGB(0x7c3aed),
					CornerRadius: 11,
					Padding:      core.Symmetric(7, 11),
					Gap:          5,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7},
								Children: []core.Node{
									core.View{
										Style: core.Style{Background: core.RGB(0x5b21b6), CornerRadius: 999, Padding: core.Symmetric(1, 7)},
										Children: []core.Node{
											core.Text{Content: "跨服团队查找器", Style: core.Style{Color: core.RGB(0xfef3c7), FontSize: 9.5, FontWeight: core.FontWeightBold}},
										},
									},
									core.Text{
										ContentFunc: func() string {
											prof := a.profileSig.Get()
											diff := a.lfgDifficulty.Get()
											done := bits.OnesCount8(raidBossMaskForDiff(prof, diff))
											lockID := uint32(0)
											if prof != nil && prof.InstanceProgress != nil {
												lockID = prof.InstanceProgress.RaidLockoutID
											}
											return fmt.Sprintf("「%s」2坦/2奶/6攻 · %s进度 %d/3 · ID #%d",
												data.RaidName, dungeonDifficultyLabel(diff), done, lockID)
										},
										Style: core.Style{Color: core.RGB(0x4c1d95), FontSize: 11, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
								Children: []core.Node{
									core.Text{Content: "职责", Style: core.Style{Color: aeTextSubOnCr, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									raidRoleBtn("raid-role-tank", "坦克", protocol.QueueRoleTank, a.lfgRoleTank),
									raidRoleBtn("raid-role-heal", "治疗", protocol.QueueRoleHealer, a.lfgRoleHeal),
									raidRoleBtn("raid-role-dps", "输出", protocol.QueueRoleDPS, a.lfgRoleDPS),
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Text{
								TestID: "raid-finder-bonus-text",
								ContentFunc: func() string {
									if q := a.activeQueue(); q != nil && q.IsRaid {
										return fmt.Sprintf("跨服团本匹配中（%s）· 坦克 %d/2 · 治疗 %d/2 · 输出 %d/6",
											formatQueueTimer(q.ElapsedSec), q.TanksFound, q.HealersFound, q.DPSFound)
									}
									prof := a.profileSig.Get()
									dailyFirst := prof == nil || !prof.DailyRandomClaimed
									g, xp, sh := progression.RaidFinderBonus(a.lfgDifficulty.Get(), dailyFirst, true)
									return fmt.Sprintf("随机 10 人团本跨服匹配奖励：金币 +%d · 经验 +%d · 星辉结晶 ×%d（含紧缺补给）", g, xp, sh)
								},
								Style: core.Style{Color: core.RGB(0x6d28d9), FontSize: 10.5, FontWeight: core.FontWeightBold},
							},
							core.Show{
								When: func() bool {
									q := a.activeQueue()
									return q != nil && q.IsRaid
								},
								Then: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "lfg-raid-cancel-btn",
										OnPress: func(core.PressEvent) {
											a.sendQueueAction(protocol.QueueActCancel)
										},
										Style: core.Style{
											Background:   aeNavyDark,
											BorderWidth:  1,
											BorderColor:  aeGoldBorder,
											CornerRadius: 999,
											Padding:      core.Symmetric(5, 13),
										},
										Children: []core.Node{
											core.Text{Content: "取消团本匹配", Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return base.Button{
										TestID: "lfg-raid-queue-btn",
										OnPress: func(core.PressEvent) {
											a.raidFinderTarget.Set(lfgSelectRandom)
											a.startRaidQueue(lfgSelectRandom, a.lfgDifficulty.Get())
										},
										Style: core.Style{
											Background:   core.RGB(0x6d28d9),
											BorderWidth:  1.2,
											BorderColor:  core.RGB(0x4c1d95),
											CornerRadius: 999,
											Padding:      core.Symmetric(5, 14),
										},
										Children: []core.Node{
											core.Text{Content: "随机 10 人团本匹配（跨服）", Style: core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}},
										},
									}
								},
							},
						},
					},
				},
			},
			// 3 Sequential Raid Bosses
			core.View{
				Style:    core.Style{Gap: 5},
				Children: bossCards,
			},
			// Bottom Action Bar: Resume Raid + Claim 3/3 Vault + Reset Lockout
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
				Children: []core.Node{
					base.Button{
						TestID: "raid-resume-btn",
						OnPress: func(core.PressEvent) {
							diff := a.lfgDifficulty.Get()
							a.victoryDismissed.Set(false)
							a.closeAllModals()
							a.sendInstanceAction(protocol.InstanceActEnterRaidResumeBase + diff)
						},
						Style: core.Style{
							FlexGrow:       1,
							Background:     aeGold,
							BorderWidth:    1.3,
							BorderColor:    aeGoldDarkText,
							CornerRadius:   999,
							Padding:        core.Symmetric(7, 16),
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									mask := raidBossMaskForDiff(a.profileSig.Get(), a.lfgDifficulty.Get())
									nextIdx := 0
									for b := range 3 {
										if mask&(1<<uint(b)) == 0 {
											nextIdx = b
											break
										}
									}
									return fmt.Sprintf("继续 10 人团本开荒（第 %d/3 首领 · %s）", nextIdx+1, data.RaidBosses[nextIdx].Name)
								},
								Style: core.Style{Color: aeGoldBtnText, FontSize: 12, FontWeight: core.FontWeightBold},
							},
						},
					},
					base.Button{
						TestID: "raid-claim-chest-btn",
						OnPress: func(core.PressEvent) {
							a.sendInstanceAction(protocol.InstanceActClaimRaidChest)
						},
						StyleFunc: func() core.Style {
							prof := a.profileSig.Get()
							claimed := prof != nil && prof.InstanceProgress != nil && prof.InstanceProgress.RaidChestClaimed
							ready := raidAnyFullCleared(prof) && !claimed
							bg := aeCreamCard
							bd := aeCreamBorder
							if claimed {
								bg = core.RGB(0xdcfce7)
								bd = core.RGB(0x86efac)
							} else if ready {
								bg = core.RGB(0x7c3aed)
								bd = core.RGB(0x5b21b6)
							}
							return core.Style{
								Background:   bg,
								BorderWidth:  1.1,
								BorderColor:  bd,
								CornerRadius: 999,
								Padding:      core.Symmetric(7, 12),
							}
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									prof := a.profileSig.Get()
									if prof != nil && prof.InstanceProgress != nil && prof.InstanceProgress.RaidChestClaimed {
										return "3/3 宝库已领 ✓"
									}
									return "领取 3/3 团本宝库"
								},
								StyleFunc: func() core.Style {
									prof := a.profileSig.Get()
									claimed := prof != nil && prof.InstanceProgress != nil && prof.InstanceProgress.RaidChestClaimed
									if claimed {
										return core.Style{Color: core.RGB(0x166534), FontSize: 11, FontWeight: core.FontWeightBold}
									}
									if raidAnyFullCleared(prof) {
										return core.Style{Color: core.RGB(0xffffff), FontSize: 11, FontWeight: core.FontWeightBold}
									}
									return core.Style{Color: aeTextSubOnCr, FontSize: 11, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
					base.Button{
						TestID: "raid-reset-btn",
						OnPress: func(core.PressEvent) {
							a.sendInstanceAction(protocol.InstanceActResetRaid)
						},
						Style: core.Style{
							Background:   aeCreamPillBg,
							BorderWidth:  1,
							BorderColor:  aeCreamBorder,
							CornerRadius: 999,
							Padding:      core.Symmetric(7, 11),
						},
						Children: []core.Node{
							core.Text{Content: "重置进度", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}
}

// instanceProgressTabView renders Tab 2 of the Instance Hub: weekly Raid lockouts,
// Weekly Dungeon Progress Vault, M+ Best Keystone, and 4-difficulty Clear Matrix.
func (a *clientApp) instanceProgressTabView() core.Node {
	wingMatrixRow := func(wIdx int) core.Node {
		meta := dungeonWingMetas[wIdx]
		cells := make([]core.Node, data.DifficultyCount)
		for d := range data.DifficultyCount {
			diffIdx := d
			cells[d] = core.View{
				Style: core.Style{
					FlexGrow:     1,
					Background:   aeCreamAlt,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 8,
					Padding:      core.Symmetric(5, 6),
					AlignItems:   core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							c, best := wingClearStats(a.profileSig.Get(), wIdx, diffIdx)
							if c == 0 {
								return "未通关"
							}
							return fmt.Sprintf("%d 次 · %s", c, formatClearTime(best))
						},
						StyleFunc: func() core.Style {
							c, _ := wingClearStats(a.profileSig.Get(), wIdx, diffIdx)
							col := aeTextMutedOnCr
							if c > 0 {
								col = core.RGB(data.DifficultyByID(uint8(diffIdx)).AccentRGB)
							}
							return core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}
						},
					},
				},
			}
		}
		return core.View{
			Style: core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 10,
				Padding:      core.Symmetric(7, 10),
				Gap:          8,
			},
			Children: append([]core.Node{
				core.Text{
					Content: meta.shortName,
					Style:   core.Style{Width: core.Pt(92), Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
				},
			}, cells...),
		}
	}

	raidMatrixCells := make([]core.Node, data.DifficultyCount)
	for d := range data.DifficultyCount {
		diffIdx := d
		raidMatrixCells[d] = core.View{
			Style: core.Style{
				FlexGrow:     1,
				Background:   core.RGB(0xf5f3ff),
				BorderWidth:  1,
				BorderColor:  core.RGB(0xc4b5fd),
				CornerRadius: 8,
				Padding:      core.Symmetric(5, 6),
				AlignItems:   core.AlignCenter,
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string {
						prof := a.profileSig.Get()
						done := bits.OnesCount8(raidBossMaskForDiff(prof, uint8(diffIdx)))
						total := uint16(0)
						if prof != nil && prof.InstanceProgress != nil {
							total = prof.InstanceProgress.RaidClears[diffIdx]
						}
						return fmt.Sprintf("本周 %d/3 (累计%d)", done, total)
					},
					Style: core.Style{Color: core.RGB(0x5b21b6), FontSize: 10.5, FontWeight: core.FontWeightBold},
				},
			},
		}
	}

	return core.View{
		TestID: "lfg-progress-view",
		Style:  core.Style{Gap: 10},
		Children: []core.Node{
			// Top 2 Weekly Lockout & Vault Cards
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 10},
				Children: []core.Node{
					// Left: 10-Player Raid Weekly Lockout Card
					core.View{
						TestID: "raid-lockout-card",
						Style: core.Style{
							FlexGrow:     1,
							Background:   aeCreamCard,
							BorderWidth:  1.2,
							BorderColor:  core.RGB(0x7c3aed),
							CornerRadius: 12,
							Padding:      core.All(11),
							Gap:          7,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{Content: "团队副本 · 本周进度锁", Style: core.Style{Color: core.RGB(0x5b21b6), FontSize: 13, FontWeight: core.FontWeightBold}},
									core.Text{
										TestID: "raid-lockout-reset",
										ContentFunc: func() string {
											// Subscribing to the HUD model re-evaluates the countdown whenever a new snapshot changes the HUD, so it stays current while the panel is open.
											_ = a.hud.Get()
											reset := lockoutResetCountdown(a.serverNow())
											if prof := a.profileSig.Get(); prof != nil && prof.InstanceProgress != nil {
												return fmt.Sprintf("进度 ID #%d · %s", prof.InstanceProgress.RaidLockoutID, reset)
											}
											return "进度 ID #-- · " + reset
										},
										Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5, FontWeight: core.FontWeightSemibold},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									prof := a.profileSig.Get()
									return fmt.Sprintf("星穹深渊圣殿：普通 %d/3 · 英雄 %d/3 · 史诗 %d/3 · M+ %d/3",
										bits.OnesCount8(raidBossMaskForDiff(prof, 0)),
										bits.OnesCount8(raidBossMaskForDiff(prof, 1)),
										bits.OnesCount8(raidBossMaskForDiff(prof, 2)),
										bits.OnesCount8(raidBossMaskForDiff(prof, 3)),
									)
								},
								Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold},
							},
							core.Text{
								Content: "全通奖励：+600 金币 · +500 经验 · 以太碎片 x12 · 星辰钻 x1",
								Style:   core.Style{Color: core.RGB(0x2f7d4f), FontSize: 10.5, FontWeight: core.FontWeightBold},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 7},
								Children: []core.Node{
									base.Button{
										TestID: "progress-claim-raid-vault",
										OnPress: func(core.PressEvent) {
											a.sendInstanceAction(protocol.InstanceActClaimRaidChest)
										},
										Style: core.Style{
											FlexGrow:       1,
											Background:     aeGold,
											BorderWidth:    1,
											BorderColor:    aeGoldBorder,
											CornerRadius:   999,
											Padding:        core.Symmetric(5, 10),
											JustifyContent: core.JustifyCenter,
											AlignItems:     core.AlignCenter,
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													if prof := a.profileSig.Get(); prof != nil && prof.InstanceProgress != nil && prof.InstanceProgress.RaidChestClaimed {
														return "团本宝库已领 ✓"
													}
													return "领取 3/3 团本宝库"
												},
												Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold},
											},
										},
									},
									base.Button{
										TestID: "progress-reset-raid-btn",
										OnPress: func(core.PressEvent) {
											a.sendInstanceAction(protocol.InstanceActResetRaid)
										},
										Style: core.Style{
											Background:   aeCreamPillBg,
											BorderWidth:  1,
											BorderColor:  aeCreamBorder,
											CornerRadius: 999,
											Padding:      core.Symmetric(5, 11),
										},
										Children: []core.Node{
											core.Text{Content: "重置进度", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
										},
									},
								},
							},
						},
					},
					// Right: 5-Player Dungeon Weekly Progress Vault Card
					core.View{
						TestID: "dungeon-vault-card",
						Style: core.Style{
							FlexGrow:     1,
							Background:   aeCreamCard,
							BorderWidth:  1.2,
							BorderColor:  aeGoldBorder,
							CornerRadius: 12,
							Padding:      core.All(11),
							Gap:          7,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									core.Text{Content: "每周秘境宝库 · M+ 钥石", Style: core.Style{Color: aeGoldDarkText, FontSize: 13, FontWeight: core.FontWeightBold}},
									core.Text{
										ContentFunc: func() string {
											best := uint8(0)
											if prof := a.profileSig.Get(); prof != nil && prof.InstanceProgress != nil {
												best = prof.InstanceProgress.BestKeyLevel
											}
											if best == 0 {
												return "最高钥石：未通关"
											}
											return fmt.Sprintf("最高钥石：+%d 层", best)
										},
										Style: core.Style{Color: core.RGB(0xb45309), FontSize: 10.5, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									wk := uint8(0)
									if prof := a.profileSig.Get(); prof != nil && prof.InstanceProgress != nil {
										wk = prof.InstanceProgress.WeeklyClears
									}
									return fmt.Sprintf("本周任意副本通关进度：%d / %d 次（满 3 次解锁每周秘境宝箱）", min(int(wk), progression.DungeonVaultTarget), progression.DungeonVaultTarget)
								},
								Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold},
							},
							core.Text{
								Content: "宝箱奖励：+360 金币 · +320 经验 · 以太碎片 x8 · 虚空紫晶 x1",
								Style:   core.Style{Color: core.RGB(0x2f7d4f), FontSize: 10.5, FontWeight: core.FontWeightBold},
							},
							base.Button{
								TestID: "progress-claim-dungeon-vault",
								OnPress: func(core.PressEvent) {
									a.sendInstanceAction(protocol.InstanceActClaimDungeonVault)
								},
								Style: core.Style{
									Background:     aeGold,
									BorderWidth:    1,
									BorderColor:    aeGoldBorder,
									CornerRadius:   999,
									Padding:        core.Symmetric(5, 12),
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if prof := a.profileSig.Get(); prof != nil && prof.InstanceProgress != nil && prof.InstanceProgress.DungeonVaultClaimed {
												return "每周秘境宝箱已领 ✓"
											}
											return "领取每周秘境宝箱"
										},
										Style: core.Style{Color: aeGoldBtnText, FontSize: 11, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					},
				},
			},
			// 4-Difficulty Clear & Speedrun Matrix Header
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Padding: core.Symmetric(2, 10), Gap: 8},
				Children: []core.Node{
					core.Text{Content: "副本 / 难度", Style: core.Style{Width: core.Pt(92), Color: aeTextSubOnCr, FontSize: 10.5, FontWeight: core.FontWeightBold}},
					core.Text{Content: "普通", Style: core.Style{FlexGrow: 1, Color: core.RGB(0x15803d), FontSize: 11, FontWeight: core.FontWeightBold, TextAlign: core.TextAlignCenter}},
					core.Text{Content: "英雄", Style: core.Style{FlexGrow: 1, Color: core.RGB(0x1d4ed8), FontSize: 11, FontWeight: core.FontWeightBold, TextAlign: core.TextAlignCenter}},
					core.Text{Content: "史诗", Style: core.Style{FlexGrow: 1, Color: core.RGB(0x7e22ce), FontSize: 11, FontWeight: core.FontWeightBold, TextAlign: core.TextAlignCenter}},
					core.Text{Content: "史诗 M+", Style: core.Style{FlexGrow: 1, Color: core.RGB(0xb45309), FontSize: 11, FontWeight: core.FontWeightBold, TextAlign: core.TextAlignCenter}},
				},
			},
			wingMatrixRow(0),
			wingMatrixRow(1),
			wingMatrixRow(2),
			core.View{
				Style: core.Style{
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Background:   aeCreamCard,
					BorderWidth:  1.2,
					BorderColor:  core.RGB(0x7c3aed),
					CornerRadius: 10,
					Padding:      core.Symmetric(7, 10),
					Gap:          8,
				},
				Children: append([]core.Node{
					core.Text{
						Content: "星穹深渊团本",
						Style:   core.Style{Width: core.Pt(92), Color: core.RGB(0x5b21b6), FontSize: 12, FontWeight: core.FontWeightBold},
					},
				}, raidMatrixCells...),
			},
		},
	}
}
