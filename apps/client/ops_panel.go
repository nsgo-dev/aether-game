package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) sendOpsCmd(arg uint8) {
	if a.session != nil {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdOpsAction, Arg: arg})
	}
}

func (a *clientApp) liveOpsView() *protocol.OpsSystemView {
	prof := a.profileSig.Get()
	if prof == nil || prof.Ops == nil {
		return nil
	}
	return prof.Ops
}

func (a *clientApp) latestAnnouncement() (protocol.AnnouncementView, bool) {
	ops := a.liveOpsView()
	if ops == nil || len(ops.Announcements) == 0 {
		return protocol.AnnouncementView{}, false
	}
	return ops.Announcements[0], true
}

func opsAnnKindBadge(kind uint8) (string, core.Color) {
	switch kind {
	case 0:
		return "活动", core.RGB(0x0284c7)
	case 1:
		return "维护", core.RGB(0x7c3aed)
	case 2:
		return "紧急", core.RGB(0xdc2626)
	default:
		return "安全", core.RGB(0x0d9488)
	}
}

func opsReportStatusBadge(status uint8) (string, core.Color) {
	switch status {
	case 1:
		return "已核实封禁", core.RGB(0xdc2626)
	case 2:
		return "已驳回", core.RGB(0x64748b)
	default:
		return "待审理", core.RGB(0xd97706)
	}
}

func opsFindBanState(ops *protocol.OpsSystemView, target string) (banned bool, muted bool, reason string) {
	if ops == nil {
		return false, false, ""
	}
	key := strings.ToLower(strings.TrimSpace(target))
	for _, b := range ops.Bans {
		if strings.ToLower(strings.TrimSpace(b.Target)) != key {
			continue
		}
		if b.Kind == 0 {
			banned = true
			reason = b.Reason
		} else {
			muted = true
			if reason == "" {
				reason = b.Reason
			}
		}
	}
	return banned, muted, reason
}

// opsModal renders the Live-Ops, Anti-Cheat, Player Reporting, Moderation & GM Console (F8).
func (a *clientApp) opsModal() core.Node {
	buildAnnounceAndGiftsTab := func() core.Node {
		ops := a.liveOpsView()
		var anns []protocol.AnnouncementView
		var giftMask uint8
		if ops != nil {
			anns = ops.Announcements
			giftMask = ops.GiftRedeemedMask
		}

		// Top quick bar linking to Featured Mall Packs
		topStrip := core.View{
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifySpaceBetween,
				Background:     aeCreamAlt,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   12,
				Padding:        core.Symmetric(8, 12),
				Gap:            10,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							Content: "全服运营公告 · 福利礼包码 · 商城特惠联动",
							Style:   core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
						},
						core.Text{
							Content: fmt.Sprintf("当前星辉结晶 %d · 金币 %d · 也可在聊天框输入 /redeem <礼包码> 或 /gm help", a.crystals.Get(), a.totalGold()),
							Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11},
						},
					},
				},
				base.Button{
					TestID: "ops-open-mall",
					OnPress: func(core.PressEvent) {
						a.closeAllModals()
						a.shopTab.Set(3)
						a.shopOpen.Set(true)
					},
					Style: core.Style{
						Background:   aeGold,
						CornerRadius: 999,
						Padding:      core.Symmetric(6, 14),
					},
					Children: []core.Node{
						core.Text{
							Content: "前往特惠礼包商城",
							Style:   core.Style{Color: aeGoldBtnText, FontSize: 11.5, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}

		// Announcements cards (up to 4 most recent)
		annNodes := make([]core.Node, 0, 4)
		maxAnn := min(len(anns), 4)
		for i := range maxAnn {
			an := anns[i]
			kindText, kindCol := opsAnnKindBadge(an.Kind)
			annNodes = append(annNodes, core.View{
				TestID: fmt.Sprintf("ops-ann-card-%d", i),
				Style: core.Style{
					Background:   aeCreamCard,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 11,
					Padding:      core.Symmetric(7, 11),
					Gap:          3,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.View{
								Style: core.Style{Background: kindCol, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
								Children: []core.Node{
									core.Text{Content: kindText, Style: core.Style{Color: aeIvory, FontSize: 10, FontWeight: core.FontWeightBold}},
								},
							},
							core.Text{
								Content: fmt.Sprintf("#%d  %s", an.ID, an.Title),
								Style:   core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold},
							},
						},
					},
					core.Text{
						Content: an.Body,
						Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11},
					},
				},
			})
		}
		if len(annNodes) == 0 {
			annNodes = append(annNodes, core.Text{
				Content: "暂无全服公告",
				Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 12},
			})
		}

		// 2x2 Gift Code cards
		giftRows := make([]core.Node, 0, 2)
		for rowIdx := 0; rowIdx < len(progression.GiftCodeCatalog); rowIdx += 2 {
			pair := make([]core.Node, 0, 2)
			for j := rowIdx; j < rowIdx+2 && j < len(progression.GiftCodeCatalog); j++ {
				idx := j
				gc := progression.GiftCodeCatalog[j]
				redeemed := giftMask&(1<<uint(idx)) != 0
				btnBg := aeNavy
				btnText := "立即兑换"
				btnCol := aeNavyIvory
				if redeemed {
					btnBg = aeCreamPillBg
					btnText = "已领取"
					btnCol = aeTextMutedOnCr
				}
				pair = append(pair, core.View{
					Style: core.Style{
						FlexGrow:       1,
						FlexBasis:      core.Pt(0),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   11,
						Padding:        core.Symmetric(8, 11),
						Gap:            8,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.View{
											Style: core.Style{Background: core.RGB(0x0f766e), CornerRadius: 6, Padding: core.Symmetric(1, 6)},
											Children: []core.Node{
												core.Text{Content: gc.Code, Style: core.Style{Color: aeIvory, FontSize: 10, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{Content: gc.Title, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{Content: gc.Desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
							},
						},
						base.Button{
							TestID:  fmt.Sprintf("ops-gift-%d", idx),
							OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActRedeemGiftBase + uint8(idx)) },
							Style:   core.Style{Background: btnBg, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
							Children: []core.Node{
								core.Text{Content: btnText, Style: core.Style{Color: btnCol, FontSize: 11, FontWeight: core.FontWeightBold}},
							},
						},
					},
				})
			}
			giftRows = append(giftRows, core.View{
				Style:    core.Style{Direction: core.Row, Gap: 8},
				Children: pair,
			})
		}

		return core.Scroll{
			Style: core.Style{MaxHeight: core.Pt(420)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 8},
					Children: append(
						append(
							[]core.Node{
								topStrip,
								core.Text{Content: "最新全服公告", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
							},
							annNodes...,
						),
						append(
							[]core.Node{
								core.Text{Content: "官方礼包码一键兑换", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
							},
							giftRows...,
						)...,
					),
				},
			},
		}
	}

	buildReportTab := func() core.Node {
		ops := a.liveOpsView()
		selTarget := a.opsRepTarget.Get()
		selReason := a.opsRepReason.Get()

		targetPills := make([]core.Node, len(sim.PresetOpsTargets))
		for i, name := range sim.PresetOpsTargets {
			idx := i
			active := selTarget == idx
			bg := aeCreamAlt
			col := aeNavy
			if active {
				bg = aeNavy
				col = aeNavyIvory
			}
			targetPills[i] = base.Button{
				TestID:  fmt.Sprintf("ops-rep-target-%d", idx),
				OnPress: func(core.PressEvent) { a.opsRepTarget.Set(idx) },
				Style: core.Style{
					FlexGrow:     1,
					FlexBasis:    core.Pt(0),
					AlignItems:   core.AlignCenter,
					Background:   bg,
					BorderWidth:  1,
					BorderColor:  aeCreamBorder,
					CornerRadius: 9,
					Padding:      core.Symmetric(6, 8),
				},
				Children: []core.Node{
					core.Text{Content: name, Style: core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}},
				},
			}
		}

		reasonRows := make([]core.Node, 0, 2)
		for rowIdx := 0; rowIdx < len(sim.PresetReportReasons); rowIdx += 2 {
			pair := make([]core.Node, 0, 2)
			for j := rowIdx; j < rowIdx+2 && j < len(sim.PresetReportReasons); j++ {
				idx := j
				active := selReason == idx
				bg := aeCreamAlt
				col := aeNavy
				if active {
					bg = core.RGB(0xb91c1c)
					col = aeIvory
				}
				pair = append(pair, base.Button{
					TestID:  fmt.Sprintf("ops-rep-reason-%d", idx),
					OnPress: func(core.PressEvent) { a.opsRepReason.Set(idx) },
					Style: core.Style{
						FlexGrow:     1,
						FlexBasis:    core.Pt(0),
						Background:   bg,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 9,
						Padding:      core.Symmetric(6, 10),
					},
					Children: []core.Node{
						core.Text{Content: sim.PresetReportReasons[idx], Style: core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightBold}},
					},
				})
			}
			reasonRows = append(reasonRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
		}

		submitForm := core.View{
			Style: core.Style{
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.Symmetric(10, 12),
				Gap:          8,
			},
			Children: append(
				[]core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
						Children: []core.Node{
							core.Text{Content: "提交违规行为举报（服务端实时工单）", Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
							core.Text{Content: "聊天快捷命令：/report <目标> <原因>", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
						},
					},
					core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: targetPills},
				},
				append(reasonRows, core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
					Children: []core.Node{
						core.Text{
							Content: fmt.Sprintf("待举报：%s · %s", sim.PresetOpsTargets[selTarget], sim.PresetReportReasons[selReason]),
							Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11.5},
						},
						base.Button{
							TestID: "ops-rep-submit",
							OnPress: func(core.PressEvent) {
								arg := protocol.OpsActReportBase + uint8(selTarget*4+selReason)
								a.sendOpsCmd(arg)
							},
							Style: core.Style{Background: core.RGB(0xdc2626), CornerRadius: 999, Padding: core.Symmetric(6, 16)},
							Children: []core.Node{
								core.Text{Content: "提交举报工单", Style: core.Style{Color: aeIvory, FontSize: 11.5, FontWeight: core.FontWeightBold}},
							},
						},
					},
				})...,
			),
		}

		repNodes := make([]core.Node, 0, 6)
		if ops != nil {
			for i, rp := range ops.Reports {
				stText, stCol := opsReportStatusBadge(rp.Status)
				repNodes = append(repNodes, core.View{
					TestID: fmt.Sprintf("ops-report-row-%d", i),
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   10,
						Padding:        core.Symmetric(7, 11),
						Gap:            8,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.Text{
									Content: fmt.Sprintf("工单 #%d  被举报：%s（举报人：%s）", rp.ID, rp.Target, rp.Reporter),
									Style:   core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold},
								},
								core.Text{
									Content: "原因：" + rp.Reason,
									Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11},
								},
							},
						},
						core.View{
							Style: core.Style{Background: stCol, CornerRadius: 999, Padding: core.Symmetric(3, 10)},
							Children: []core.Node{
								core.Text{Content: stText, Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
							},
						},
					},
				})
			}
		}
		if len(repNodes) == 0 {
			repNodes = append(repNodes, core.Text{Content: "暂无举报记录", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12}})
		}

		return core.Scroll{
			Style: core.Style{MaxHeight: core.Pt(420)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 8},
					Children: append(
						[]core.Node{
							submitForm,
							core.Text{Content: "实时举报队列（可在 GM 控制台审理）", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
						},
						repNodes...,
					),
				},
			},
		}
	}

	buildAntiCheatAndBansTab := func() core.Node {
		ops := a.liveOpsView()
		var score uint16
		var flags uint8
		var alerts []string
		if ops != nil {
			score = ops.AntiCheatScore
			flags = ops.AntiCheatFlags
			alerts = ops.AntiCheatAlerts
		}

		shieldLabel := "安全盾运行正常"
		shieldCol := core.RGB(0x15803d)
		if score >= 60 || flags&protocol.AntiCheatFlagFlagged != 0 {
			shieldLabel = "高危异常已标记"
			shieldCol = core.RGB(0xdc2626)
		} else if score >= 20 {
			shieldLabel = "检测到异常波动"
			shieldCol = core.RGB(0xd97706)
		}

		flagBadge := func(label string, active bool) core.Node {
			bg := aeCreamAlt
			col := aeTextMutedOnCr
			if active {
				bg = core.RGB(0xdc2626)
				col = aeIvory
			}
			return core.View{
				Style: core.Style{Background: bg, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 999, Padding: core.Symmetric(2, 9)},
				Children: []core.Node{
					core.Text{Content: label, Style: core.Style{Color: col, FontSize: 10.5, FontWeight: core.FontWeightBold}},
				},
			}
		}

		alertLines := make([]core.Node, 0, 4)
		for i := range min(len(alerts), 3) {
			alertLines = append(alertLines, core.Text{
				Content: "• " + alerts[i],
				Style:   core.Style{Color: core.RGB(0x991b1b), FontSize: 11},
			})
		}
		if len(alertLines) == 0 {
			alertLines = append(alertLines, core.Text{
				Content: "• 暂无安全告警：位移范围校验、指令速率限制、封禁拦截全部在线。",
				Style:   core.Style{Color: aeTextMutedOnCr, FontSize: 11},
			})
		}

		acCard := core.View{
			Style: core.Style{
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.Symmetric(10, 12),
				Gap:          8,
			},
			Children: append(
				[]core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									core.View{
										Style: core.Style{Background: shieldCol, CornerRadius: 999, Padding: core.Symmetric(3, 10)},
										Children: []core.Node{
											core.Text{TestID: "ops-ac-status", Content: shieldLabel, Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
										},
									},
									core.Text{
										TestID:  "ops-ac-score",
										Content: fmt.Sprintf("风险评分 %d / 100", score),
										Style:   core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 6},
								Children: []core.Node{
									base.Button{
										TestID:  "ops-ac-probe",
										OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActGMSimulateCheat) },
										Style:   core.Style{Background: core.RGB(0xd97706), CornerRadius: 999, Padding: core.Symmetric(5, 11)},
										Children: []core.Node{
											core.Text{Content: "异常检测探针", Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
										},
									},
									base.Button{
										TestID:  "ops-ac-clear",
										OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActGMClearAntiCheat) },
										Style:   core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(5, 11)},
										Children: []core.Node{
											core.Text{Content: "重置风险分", Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
										},
									},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							flagBadge("加速校验", flags&protocol.AntiCheatFlagSpeed != 0),
							flagBadge("洪泛限流", flags&protocol.AntiCheatFlagFlood != 0),
							flagBadge("非法向量", flags&protocol.AntiCheatFlagInvalid != 0),
							flagBadge("高危标记", flags&protocol.AntiCheatFlagFlagged != 0),
						},
					},
				},
				alertLines...,
			),
		}

		// 2x2 Moderation target cards (Ban / Unban & Mute / Unmute)
		modRows := make([]core.Node, 0, 2)
		for rowIdx := 0; rowIdx < len(sim.PresetOpsTargets); rowIdx += 2 {
			pair := make([]core.Node, 0, 2)
			for j := rowIdx; j < rowIdx+2 && j < len(sim.PresetOpsTargets); j++ {
				idx := j
				target := sim.PresetOpsTargets[j]
				banned, muted, reason := opsFindBanState(ops, target)
				statusText := "状态正常"
				statusCol := core.RGB(0x15803d)
				if banned {
					statusText = "已封禁"
					statusCol = core.RGB(0xdc2626)
				} else if muted {
					statusText = "禁言中"
					statusCol = core.RGB(0xd97706)
				}
				if reason == "" {
					reason = "当前无违规处罚记录"
				}
				banBtnLabel := "封禁"
				banBtnBg := core.RGB(0xdc2626)
				if banned {
					banBtnLabel = "解封"
					banBtnBg = core.RGB(0x0f766e)
				}
				muteBtnLabel := "禁言"
				muteBtnBg := core.RGB(0xd97706)
				if muted {
					muteBtnLabel = "解禁"
					muteBtnBg = aeNavy
				}
				pair = append(pair, core.View{
					Style: core.Style{
						FlexGrow:     1,
						FlexBasis:    core.Pt(0),
						Background:   aeCreamCard,
						BorderWidth:  1,
						BorderColor:  aeCreamBorder,
						CornerRadius: 11,
						Padding:      core.Symmetric(8, 11),
						Gap:          6,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
							Children: []core.Node{
								core.Text{Content: target, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
								core.View{
									Style: core.Style{Background: statusCol, CornerRadius: 999, Padding: core.Symmetric(2, 8)},
									Children: []core.Node{
										core.Text{Content: statusText, Style: core.Style{Color: aeIvory, FontSize: 10, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
						core.Text{Content: reason, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID:  fmt.Sprintf("ops-ban-toggle-%d", idx),
									OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActGMBanToggleBase + uint8(idx)) },
									Style:   core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), AlignItems: core.AlignCenter, Background: banBtnBg, CornerRadius: 8, Padding: core.Symmetric(5, 8)},
									Children: []core.Node{
										core.Text{Content: banBtnLabel, Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID:  fmt.Sprintf("ops-mute-toggle-%d", idx),
									OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActGMMuteToggleBase + uint8(idx)) },
									Style:   core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), AlignItems: core.AlignCenter, Background: muteBtnBg, CornerRadius: 8, Padding: core.Symmetric(5, 8)},
									Children: []core.Node{
										core.Text{Content: muteBtnLabel, Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				})
			}
			modRows = append(modRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
		}

		return core.Scroll{
			Style: core.Style{MaxHeight: core.Pt(420)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 8},
					Children: append(
						[]core.Node{
							acCard,
							core.Text{Content: "跨服账号封禁与禁言管控（封禁后服务端拒绝登录，禁言拦截发言）", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
						},
						modRows...,
					),
				},
			},
		}
	}

	buildGMConsoleTab := func() core.Node {
		ops := a.liveOpsView()
		if ops == nil || !ops.IsGM {
			return core.View{
				Style: core.Style{
					Background:   aeCreamCard,
					BorderColor:  aeCreamBorder,
					BorderWidth:  1,
					CornerRadius: 12,
					Padding:      core.All(16),
					Gap:          6,
				},
				Children: []core.Node{
					core.Text{Content: "GM 权限受限", Style: core.Style{Color: aeNavy, FontSize: 14, FontWeight: core.FontWeightBold}},
					core.Text{Content: "当前账号不在服务端 GM 白名单内，无法调用 GM 发放、广播或封禁指令。", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12}},
				},
			}
		}

		gmBtn := func(testID, title, sub string, bg core.Color, textCol core.Color, arg uint8) core.Node {
			return base.Button{
				TestID:  testID,
				OnPress: func(core.PressEvent) { a.sendOpsCmd(arg) },
				Style: core.Style{
					FlexGrow:     1,
					FlexBasis:    core.Pt(0),
					AlignItems:   core.AlignCenter,
					Background:   bg,
					CornerRadius: 11,
					Padding:      core.Symmetric(8, 10),
					Gap:          2,
				},
				Children: []core.Node{
					core.Text{Content: title, Style: core.Style{Color: textCol, FontSize: 12.5, FontWeight: core.FontWeightBold}},
					core.Text{Content: sub, Style: core.Style{Color: textCol, FontSize: 10}},
				},
			}
		}

		quickActions := core.View{
			Style: core.Style{Direction: core.Row, Gap: 8},
			Children: []core.Node{
				gmBtn("ops-gm-gold", "+500 金币", "实时发放入包", aeGold, aeGoldBtnText, protocol.OpsActGMGold500),
				gmBtn("ops-gm-crystals", "+500 星辉结晶", "用于商城与祈愿", core.RGB(0x0284c7), aeIvory, protocol.OpsActGMCrystals500),
				gmBtn("ops-gm-level", "直升 +1 级", "同步属性回满", core.RGB(0x7c3aed), aeIvory, protocol.OpsActGMLevelUp),
				gmBtn("ops-gm-heal", "满血满蓝满能", "GM 战斗调试", core.RGB(0x0f766e), aeIvory, protocol.OpsActGMFullHeal),
			},
		}

		// 2x2 Quick Broadcast Announcements
		annRows := make([]core.Node, 0, 2)
		for rowIdx := 0; rowIdx < len(sim.PresetGMAnnouncements); rowIdx += 2 {
			pair := make([]core.Node, 0, 2)
			for j := rowIdx; j < rowIdx+2 && j < len(sim.PresetGMAnnouncements); j++ {
				idx := j
				preset := sim.PresetGMAnnouncements[j]
				kindText, kindCol := opsAnnKindBadge(preset.Kind)
				pair = append(pair, core.View{
					Style: core.Style{
						FlexGrow:       1,
						FlexBasis:      core.Pt(0),
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   10,
						Padding:        core.Symmetric(7, 10),
						Gap:            8,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
									Children: []core.Node{
										core.View{
											Style: core.Style{Background: kindCol, CornerRadius: 999, Padding: core.Symmetric(1, 6)},
											Children: []core.Node{
												core.Text{Content: kindText, Style: core.Style{Color: aeIvory, FontSize: 9.5, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{Content: preset.Title, Style: core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold}},
									},
								},
								core.Text{Content: preset.Body, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10}},
							},
						},
						base.Button{
							TestID:  fmt.Sprintf("ops-gm-ann-%d", idx),
							OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActGMAnnounceBase + uint8(idx)) },
							Style:   core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(5, 10)},
							Children: []core.Node{
								core.Text{Content: "推送公告", Style: core.Style{Color: aeNavyIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
							},
						},
					},
				})
			}
			annRows = append(annRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
		}

		// Report review queue (up to 4)
		reviewRows := make([]core.Node, 0, 4)
		if ops != nil {
			for i := range min(len(ops.Reports), 4) {
				idx := i
				rp := ops.Reports[i]
				stText, stCol := opsReportStatusBadge(rp.Status)
				reviewRows = append(reviewRows, core.View{
					Style: core.Style{
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifySpaceBetween,
						Background:     aeCreamCard,
						BorderWidth:    1,
						BorderColor:    aeCreamBorder,
						CornerRadius:   10,
						Padding:        core.Symmetric(6, 10),
						Gap:            8,
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								core.Text{
									Content: fmt.Sprintf("#%d %s · %s", rp.ID, rp.Target, rp.Reason),
									Style:   core.Style{Color: aeNavy, FontSize: 11.5, FontWeight: core.FontWeightBold},
								},
								core.Text{
									Content: fmt.Sprintf("举报人：%s · 状态：%s", rp.Reporter, stText),
									Style:   core.Style{Color: stCol, FontSize: 10.5},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 6},
							Children: []core.Node{
								base.Button{
									TestID:  fmt.Sprintf("ops-gm-rep-ban-%d", idx),
									OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActGMReportBan0 + uint8(idx)) },
									Style:   core.Style{Background: core.RGB(0xdc2626), CornerRadius: 999, Padding: core.Symmetric(4, 10)},
									Children: []core.Node{
										core.Text{Content: "核实封禁", Style: core.Style{Color: aeIvory, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									},
								},
								base.Button{
									TestID:  fmt.Sprintf("ops-gm-rep-dismiss-%d", idx),
									OnPress: func(core.PressEvent) { a.sendOpsCmd(protocol.OpsActGMReportDismiss0 + uint8(idx)) },
									Style:   core.Style{Background: aeCreamPillBg, CornerRadius: 999, Padding: core.Symmetric(4, 10)},
									Children: []core.Node{
										core.Text{Content: "驳回", Style: core.Style{Color: aeNavy, FontSize: 10.5, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
					},
				})
			}
		}

		return core.Scroll{
			Style: core.Style{MaxHeight: core.Pt(420)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 8},
					Children: append(
						append(
							[]core.Node{
								core.Text{Content: "GM 实时发放与调试（聊天支持 /gm gold /gm crystals /gm level /gm announce /gm ban /gm unban）", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
								quickActions,
								core.Text{Content: "全服公告跑马灯一键广播", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
							},
							annRows...,
						),
						append(
							[]core.Node{
								core.Text{Content: "玩家举报 GM 审理队列", Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
							},
							reviewRows...,
						)...,
					),
				},
			},
		}
	}

	body := core.Dynamic(func(*core.Scope) core.Node {
		// Subscribe to profile updates and crystal balance so every GM/report/ban/gift change re-renders immediately.
		_ = a.profileSig.Get()
		_ = a.crystals.Get()
		switch a.opsTab.Get() {
		case 1:
			return buildReportTab()
		case 2:
			return buildAntiCheatAndBansTab()
		case 3:
			return buildGMConsoleTab()
		case 4:
			return a.passwordChangeCard()
		default:
			return buildAnnounceAndGiftsTab()
		}
	})

	return a.creamPanelWindow(
		"ops", "ops-modal", "ops-titlebar", "ops-close",
		"运营与安全中心",
		func() string {
			ops := a.liveOpsView()
			if ops == nil {
				return "GM 控制台 · 反作弊安全盾 · 玩家举报 · 封禁管控 · 全服公告 · 按 F8 打开或关闭"
			}
			openReps := 0
			for _, r := range ops.Reports {
				if r.Status == 0 {
					openReps++
				}
			}
			return fmt.Sprintf("全服公告 %d · 待审举报 %d · 生效处罚 %d · 安全盾风险 %d/100 · 按 F8 开关", len(ops.Announcements), openReps, len(ops.Bans), ops.AntiCheatScore)
		},
		[]creamTabSpec{
			{testID: "ops-tab-0", label: "公告与礼包", active: func() bool { return a.opsTab.Get() == 0 }, onTap: func() { a.opsTab.Set(0) }},
			{testID: "ops-tab-1", label: "玩家举报", active: func() bool { return a.opsTab.Get() == 1 }, onTap: func() { a.opsTab.Set(1) }},
			{testID: "ops-tab-2", label: "反作弊与封禁", active: func() bool { return a.opsTab.Get() == 2 }, onTap: func() { a.opsTab.Set(2) }},
			{testID: "ops-tab-3", label: "GM 控制台", active: func() bool { return a.opsTab.Get() == 3 }, onTap: func() { a.opsTab.Set(3) }},
			{testID: "ops-tab-4", labelFunc: func() string { return a.tr("account.pw.tab") }, active: func() bool { return a.opsTab.Get() == 4 }, onTap: func() { a.opsTab.Set(4) }},
		},
		860, 580, core.Point{},
		func() { a.opsOpen.Set(false) },
		body,
	)
}
