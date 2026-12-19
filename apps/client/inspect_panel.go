package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// ---- inspect ----

// sendInspect asks the server to inspect player peer (protocol.CmdInspect); the answer arrives as ExtTagInspectResult and opens the inspect panel.
func (a *clientApp) sendInspect(peer netplay.PeerID) {
	if a.session == nil || peer == 0 {
		return
	}
	ext := []protocol.ExtField{{Tag: protocol.ExtTagInspectRequest, Data: protocol.AppendInspectRequest(nil, uint32(peer))}}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdInspect, Ext: &ext})
}

// absorbInspectResult opens the inspect panel with a profile update's ExtTagInspectResult answer; the server sends each answer once.
func (a *clientApp) absorbInspectResult(ext []protocol.ExtField) {
	raw, ok := protocol.ExtGet(ext, protocol.ExtTagInspectResult)
	if !ok {
		return
	}
	res, err := protocol.DecodeInspectResult(raw)
	if err != nil || res.Status != protocol.InspectOK {
		// A refusal (out of range, not a player) reaches the player as the server's notice.
		return
	}
	a.inspectSig.Set(&res)
}

// inspectableAlly is the selected player (allyTarget) when it is another player in this snapshot within protocol.InspectRange of the local hero; ok is false otherwise. The server checks the range again.
func (a *clientApp) inspectableAlly() (protocol.PlayerSnapshot, bool) {
	if a.session == nil || !a.hasSnap || a.allyTarget == 0 || a.allyTarget == a.session.PeerID() {
		return protocol.PlayerSnapshot{}, false
	}
	var self, target *protocol.PlayerSnapshot
	for i := range a.lastSnap.Players {
		p := &a.lastSnap.Players[i]
		switch p.PeerID {
		case a.session.PeerID():
			self = p
		case a.allyTarget:
			target = p
		}
	}
	if self == nil || target == nil || target.Name == "" {
		return protocol.PlayerSnapshot{}, false
	}
	if math.Hypot(float64(self.X-target.X), float64(self.Z-target.Z)) > protocol.InspectRange {
		return protocol.PlayerSnapshot{}, false
	}
	return *target, true
}

// inspectTargetButton offers to inspect the selected player while it is within inspect range.
func (a *clientApp) inspectTargetButton() core.Node {
	return core.Show{
		When: func() bool { _ = a.hud.Get(); _, ok := a.inspectableAlly(); return ok },
		Then: func(*core.Scope) core.Node {
			return base.Button{
				TestID: "inspect-target-btn",
				OnPress: func(core.PressEvent) {
					if p, ok := a.inspectableAlly(); ok {
						a.sendInspect(p.PeerID)
					}
				},
				Style: core.Style{
					Position:     core.Absolute,
					Right:        core.Pt(18),
					Top:          core.Pt(220),
					Background:   aeHudDark,
					BorderWidth:  1,
					BorderColor:  aeHudGoldStrong,
					CornerRadius: 999,
					Padding:      core.Symmetric(5, 12),
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							_ = a.hud.Get()
							if p, ok := a.inspectableAlly(); ok {
								return "观察 " + zhName(p.Name)
							}
							return ""
						},
						Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold},
					},
				},
			}
		},
	}
}

// inspectTalentLine lists the inspected class's talents with their ranks.
func (a *clientApp) inspectTalentLine(res protocol.InspectResult) string {
	list := a.bundle.TalentsForClass(a.bundle.ClassByIndex(res.Class).ID)
	var parts []string
	for i, r := range res.TalentRanks {
		if i >= len(list) {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d/%d", zhName(list[i].Name), r, list[i].MaxRank))
	}
	return strings.Join(parts, " · ")
}

// inspectPanel shows the inspected player's level, item level, every equipment slot with its enhancement, and its talents.
func (a *clientApp) inspectPanel() core.Node {
	res := func() protocol.InspectResult {
		if r := a.inspectSig.Get(); r != nil {
			return *r
		}
		return protocol.InspectResult{}
	}
	slotRow := func(i int) core.Node {
		return core.View{
			TestID: fmt.Sprintf("inspect-slot-%d", i),
			Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, Width: core.Pct(48), Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 9, Padding: core.Symmetric(4, 7)},
			Children: []core.Node{
				core.Show{
					When: func() bool { return res().Gear[i].ItemID != "" },
					Then: func(*core.Scope) core.Node {
						return core.Image{
							SourceFunc: func() core.ImageSource { return itemIconSource(res().Gear[i].ItemID) },
							Style:      core.Style{Width: core.Pt(24), Height: core.Pt(24), CornerRadius: 5, BorderWidth: 1, BorderColor: aeGoldBorder},
						}
					},
				},
				core.View{
					Style: core.Style{Gap: 1, FlexShrink: core.Shrink(1), Overflow: core.Hidden},
					Children: []core.Node{
						core.Text{Content: zhEquipSlotLabel(progression.EquipmentSlotNames[i]), Style: core.Style{Color: aeTextSubOnCr, FontSize: 9.5}},
						core.Text{
							ContentFunc: func() string {
								g := res().Gear[i]
								if g.ItemID == "" {
									return "未装备"
								}
								if g.Enhance > 0 {
									return fmt.Sprintf("%s +%d", zhItemByID(a.bundle, g.ItemID), g.Enhance)
								}
								return zhItemByID(a.bundle, g.ItemID)
							},
							Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
						},
					},
				},
			},
		}
	}
	slots := make([]core.Node, protocol.EquipSlots)
	for i := range slots {
		slots[i] = slotRow(i)
	}
	return core.View{
		Style: core.Style{Position: core.Absolute, ZIndex: 45000, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0), Background: aeScrim, JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter},
		Children: []core.Node{
			core.View{
				TestID: "inspect-panel",
				Ref:    a.pad.scope("inspect"),
				Style:  core.Style{Width: core.Pt(560), Background: aeCreamBg, BorderWidth: 1.4, BorderColor: aeCreamFrame, CornerRadius: 16, Padding: core.All(16), Gap: 10},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								Style: core.Style{Gap: 2},
								Children: []core.Node{
									core.Text{
										TestID:      "inspect-name",
										ContentFunc: func() string { return zhName(res().Name) },
										Style:       core.Style{Color: aeNavy, FontSize: 18, FontWeight: core.FontWeightBold},
									},
									core.Text{
										TestID: "inspect-summary",
										ContentFunc: func() string {
											r := res()
											return fmt.Sprintf("%s · Lv.%d · 装备等级 %d", zhClass(a.bundle.ClassByIndex(r.Class)), r.Level, r.ItemLevel)
										},
										Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12},
									},
								},
							},
							base.Button{
								TestID:  "inspect-close",
								Ref:     a.pad.entry("inspect"),
								OnPress: func(core.PressEvent) { a.inspectSig.Set(nil) },
								Style:   core.Style{Background: aeCreamPillBg, CornerRadius: 999, Padding: core.Symmetric(4, 12)},
								Children: []core.Node{
									core.Text{Content: "关闭", Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightBold}},
								},
							},
						},
					},
					core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6, JustifyContent: core.JustifySpaceBetween}, Children: slots},
					core.Text{Content: "天赋", Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}},
					core.Text{
						TestID:      "inspect-talents",
						ContentFunc: func() string { return a.inspectTalentLine(res()) },
						Style:       core.Style{Color: aeTextMutedOnCr, FontSize: 11.5},
					},
				},
			},
		},
	}
}

// ---- emotes ----

// emoteLabels names each emote (protocol.Emote*) for the floating label above a player.
var emoteLabels = [protocol.EmoteCount]string{
	protocol.EmoteWave:   "挥手",
	protocol.EmoteBow:    "鞠躬",
	protocol.EmoteDance:  "跳舞",
	protocol.EmoteCheer:  "欢呼",
	protocol.EmoteLaugh:  "大笑",
	protocol.EmoteSit:    "坐下",
	protocol.EmotePoint:  "指向",
	protocol.EmoteClap:   "鼓掌",
	protocol.EmoteSalute: "敬礼",
	protocol.EmoteCry:    "哭泣",
	protocol.EmoteThank:  "感谢",
	protocol.EmoteKneel:  "跪下",
}

// peerEmote returns the emote player peer plays in snap (protocol.ExtTagEmotes), protocol.EmoteNone when none.
func peerEmote(snap *protocol.Snapshot, peer netplay.PeerID) uint8 {
	if st, ok := protocol.EmoteOf(snap.Ext, uint32(peer)); ok {
		return st.Emote
	}
	return protocol.EmoteNone
}

// appendEmotePlates adds a floating label above every player in snap who plays an emote, so nearby players see it (the server only sends emotes of players in the observer's area of interest).
func appendEmotePlates(plates []worldPlate, snap *protocol.Snapshot) []worldPlate {
	raw, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagEmotes)
	if !ok {
		return plates
	}
	states, err := protocol.DecodeEmotes(raw)
	if err != nil {
		return plates
	}
	for _, st := range states {
		for _, p := range snap.Players {
			if uint32(p.PeerID) == st.PeerID {
				plates = append(plates, worldPlate{x: p.X, y: p.Y + 2.95, z: p.Z, title: "「" + emoteLabels[st.Emote] + "」", color: aeGoldText, hpFrac: -1})
				break
			}
		}
	}
	return plates
}

// emoteSignature folds the snapshot's emote field into the floating-frame change signature so labels appear and vanish promptly.
func emoteSignature(snap *protocol.Snapshot) uint64 {
	raw, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagEmotes)
	if !ok {
		return 0
	}
	var h uint64 = 1469598103934665603
	for i, b := range raw {
		// ElapsedDsc changes every snapshot; hash only the count, peers and emote ids (bytes 0..4 of each 7-byte entry plus the count byte).
		if i > 0 && (i-1)%7 >= 5 {
			continue
		}
		h = (h ^ uint64(b)) * 1099511628211
	}
	return h
}
