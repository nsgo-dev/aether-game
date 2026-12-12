package main

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// lootResultShowFor is how long a finished need/greed roll stays listed after its result arrives.
const lootResultShowFor = 12 * time.Second

// lootRollState is the party need/greed rolls as the server last reported them (protocol.ExtTagLootRolls): the open rolls with each one's deadline on the server clock, and the recent results with when each first arrived.
type lootRollState struct {
	open      []protocol.LootRollView
	deadlines map[uint16]time.Time
	results   []protocol.LootRollResult
	resultAt  map[uint16]time.Time
	// hidden are the rolls (and their results) the player closed the window on; an undecided one still passes on its own when its timer runs out, as the server does for every roll nobody answers.
	hidden map[uint16]bool
}

// shownOpen are the open rolls the player has not closed the window on.
func (s *lootRollState) shownOpen() []protocol.LootRollView {
	if s == nil {
		return nil
	}
	out := make([]protocol.LootRollView, 0, len(s.open))
	for _, o := range s.open {
		if !s.hidden[o.ID] {
			out = append(out, o)
		}
	}
	return out
}

// withHidden is a copy of s with every open roll and result it lists hidden.
func (s *lootRollState) withHidden() *lootRollState {
	next := *s
	next.hidden = make(map[uint16]bool, len(s.open)+len(s.results))
	for id := range s.hidden {
		next.hidden[id] = true
	}
	for _, o := range s.open {
		next.hidden[o.ID] = true
	}
	for _, r := range s.results {
		next.hidden[r.ID] = true
	}
	return &next
}

// dismissLootRolls closes the loot roll window (its × button, Esc or the controller's B) until a new roll opens.
func (a *clientApp) dismissLootRolls() {
	if st := a.lootRollSig.Get(); st != nil {
		a.lootRollSig.Set(st.withHidden())
	}
}

// nextLootRollState folds a profile update's ExtTagLootRolls field (absent = no open rolls and no results) into prev at server time now. Each open roll's deadline is refreshed from the server's SecondsLeft; a result keeps the time it first arrived so it fades after lootResultShowFor.
func nextLootRollState(prev *lootRollState, ext []protocol.ExtField, now time.Time) *lootRollState {
	next := &lootRollState{deadlines: map[uint16]time.Time{}, resultAt: map[uint16]time.Time{}, hidden: map[uint16]bool{}}
	defer func() {
		// A closed roll stays closed while the server still lists it or its result.
		if prev == nil {
			return
		}
		for _, o := range next.open {
			if prev.hidden[o.ID] {
				next.hidden[o.ID] = true
			}
		}
		for _, r := range next.results {
			if prev.hidden[r.ID] {
				next.hidden[r.ID] = true
			}
		}
	}()
	raw, ok := protocol.ExtGet(ext, protocol.ExtTagLootRolls)
	if !ok {
		return next
	}
	v, err := protocol.DecodeLootRolls(raw)
	if err != nil {
		if prev != nil {
			return prev
		}
		return next
	}
	next.open = v.Open
	for _, o := range v.Open {
		next.deadlines[o.ID] = now.Add(time.Duration(o.SecondsLeft) * time.Second)
	}
	next.results = v.Results
	for _, r := range v.Results {
		at := now
		if prev != nil {
			if t, seen := prev.resultAt[r.ID]; seen {
				at = t
			}
		}
		next.resultAt[r.ID] = at
	}
	return next
}

// visibleResults are the results that arrived less than lootResultShowFor before now, newest first.
func (s *lootRollState) visibleResults(now time.Time) []protocol.LootRollResult {
	if s == nil {
		return nil
	}
	var out []protocol.LootRollResult
	for i := len(s.results) - 1; i >= 0; i-- {
		r := s.results[i]
		if !s.hidden[r.ID] && now.Sub(s.resultAt[r.ID]) < lootResultShowFor {
			out = append(out, r)
		}
	}
	return out
}

// secondsLeft is how many whole seconds remain on open roll id at now (0 once due).
func (s *lootRollState) secondsLeft(id uint16, now time.Time) int {
	if s == nil {
		return 0
	}
	left := s.deadlines[id].Sub(now)
	if left <= 0 {
		return 0
	}
	return int((left + time.Second - 1) / time.Second)
}

// lootChoiceLabel names a roll choice.
func lootChoiceLabel(choice uint8) string {
	switch choice {
	case protocol.LootChoiceNeed:
		return "需求"
	case protocol.LootChoiceGreed:
		return "贪婪"
	case protocol.LootChoicePass:
		return "放弃"
	default:
		return ""
	}
}

// lootResultLine words a finished roll for the panel.
func (a *clientApp) lootResultLine(r protocol.LootRollResult) string {
	item := zhItemByID(a.bundle, r.ItemID)
	if r.Winner == "" {
		return fmt.Sprintf("%s ×%d：全员放弃，已掉落在地面", item, r.Count)
	}
	return fmt.Sprintf("%s ×%d：%s（%s %d）", item, r.Count, r.Winner, lootChoiceLabel(r.Choice), r.Roll)
}

// sendLootChoice answers open roll id with choice (protocol.CmdLootRoll).
func (a *clientApp) sendLootChoice(id uint16, choice uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdLootRoll, Arg: choice, Ref: id})
}

// lootRollPanelVisible reports whether there is an open roll or a fresh result to show.
func (a *clientApp) lootRollPanelVisible() bool {
	st := a.lootRollSig.Get()
	if st == nil {
		return false
	}
	return len(st.shownOpen()) > 0 || len(st.visibleResults(time.Unix(a.serverSec.Get(), 0))) > 0
}

// lootRollPanel is the party need/greed window: each open roll with its item, a countdown to the 60 s timeout and need / greed / pass buttons (need disabled for items the player's class cannot use), then the latest results.
func (a *clientApp) lootRollPanel() core.Node {
	now := func() time.Time { return time.Unix(a.serverSec.Get(), 0) }
	openAt := func(i int) (protocol.LootRollView, bool) {
		open := a.lootRollSig.Get().shownOpen()
		if i >= len(open) {
			return protocol.LootRollView{}, false
		}
		return open[i], true
	}
	choiceBtn := func(i int, choice uint8, label string, bg core.Color) core.Node {
		disabled := func() bool {
			o, ok := openAt(i)
			return !ok || o.MyChoice != protocol.LootChoiceNone || (choice == protocol.LootChoiceNeed && !o.CanNeed)
		}
		return base.Button{
			TestID:   fmt.Sprintf("loot-roll-%d-%s", i, map[uint8]string{protocol.LootChoiceNeed: "need", protocol.LootChoiceGreed: "greed", protocol.LootChoicePass: "pass"}[choice]),
			Disabled: disabled,
			OnPress: func(core.PressEvent) {
				if o, ok := openAt(i); ok && !disabled() {
					a.sendLootChoice(o.ID, choice)
				}
			},
			StyleFunc: func() core.Style {
				fill := bg
				if disabled() {
					fill = aeToggleOff
				}
				return core.Style{Background: fill, CornerRadius: 999, Padding: core.Symmetric(4, 11)}
			},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{Color: aeNavyIvory, FontSize: 11, FontWeight: core.FontWeightBold}},
			},
		}
	}
	rollRow := func(i int) core.Node {
		return core.Show{
			When: func() bool { _, ok := openAt(i); return ok },
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID: fmt.Sprintf("loot-roll-row-%d", i),
					Style:  core.Style{Background: aeCreamCard, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 11, Padding: core.Symmetric(8, 10), Gap: 6},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
							Children: []core.Node{
								core.Image{
									SourceFunc: func() core.ImageSource {
										if o, ok := openAt(i); ok {
											return itemIconSource(o.ItemID)
										}
										return core.ImageSource{}
									},
									Style: core.Style{Width: core.Pt(32), Height: core.Pt(32), CornerRadius: 6, BorderWidth: 1, BorderColor: aeGoldBorder},
								},
								core.View{
									Style: core.Style{FlexGrow: 1, Gap: 2},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												if o, ok := openAt(i); ok {
													return fmt.Sprintf("%s ×%d", zhItemByID(a.bundle, o.ItemID), o.Count)
												}
												return ""
											},
											Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold, NumberOfLines: 1, TextOverflow: core.EllipsizeTail},
										},
										core.Text{
											TestID: fmt.Sprintf("loot-roll-%d-status", i),
											ContentFunc: func() string {
												o, ok := openAt(i)
												if !ok {
													return ""
												}
												left := a.lootRollSig.Get().secondsLeft(o.ID, now())
												if o.MyChoice != protocol.LootChoiceNone {
													return fmt.Sprintf("已选择%s · 等待队友 %d 秒", lootChoiceLabel(o.MyChoice), left)
												}
												if !o.CanNeed {
													return fmt.Sprintf("%d 秒后自动放弃 · 职业无法使用，不可需求", left)
												}
												return fmt.Sprintf("%d 秒后自动放弃", left)
											},
											Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5},
										},
									},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, JustifyContent: core.JustifyEnd, Gap: 6},
							Children: []core.Node{
								choiceBtn(i, protocol.LootChoiceNeed, "需求", aeNavy),
								choiceBtn(i, protocol.LootChoiceGreed, "贪婪", aeGoldDarkText),
								choiceBtn(i, protocol.LootChoicePass, "放弃", aeTextSubOnCr),
							},
						},
					},
				}
			},
		}
	}
	rows := make([]core.Node, protocol.MaxLootRollViews)
	for i := range rows {
		rows[i] = rollRow(i)
	}
	return core.View{
		TestID: "loot-roll-panel",
		Ref:    a.pad.scope("loot-roll"),
		Style: core.Style{
			Position:     core.Absolute,
			Right:        core.Pt(18),
			Bottom:       core.Pt(150),
			Width:        core.Pt(330),
			Background:   aeCreamGlass,
			BorderWidth:  1.4,
			BorderColor:  aeCreamFrame,
			CornerRadius: 14,
			Padding:      core.All(10),
			Gap:          7,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
				Children: []core.Node{
					core.Text{TestID: "loot-roll-title", Content: "队伍拾取 · 需求 / 贪婪", Style: core.Style{Color: aeNavy, FontSize: 13, FontWeight: core.FontWeightBold}},
					base.Button{
						TestID:  "loot-roll-close",
						Ref:     a.pad.entry("loot-roll"),
						OnPress: func(core.PressEvent) { a.dismissLootRolls() },
						Style:   core.Style{Width: core.Pt(24), Height: core.Pt(24), CornerRadius: 12, Background: aeNavy, JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{Content: "×", Style: core.Style{Color: aeNavyIvory, FontSize: 13, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
			core.View{Style: core.Style{Gap: 6}, Children: rows},
			core.Text{
				TestID: "loot-roll-results",
				ContentFunc: func() string {
					res := a.lootRollSig.Get().visibleResults(now())
					out := ""
					for i, r := range res {
						if i > 0 {
							out += "\n"
						}
						out += a.lootResultLine(r)
					}
					return out
				},
				Style: core.Style{Color: aeGoldDarkText, FontSize: 11, FontWeight: core.FontWeightSemibold},
			},
		},
	}
}
