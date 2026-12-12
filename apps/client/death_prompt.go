package main

import (
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// ingestCombatRulesExt reads the server-computed character stats and the death state from a profile update's extension block.
func (a *clientApp) ingestCombatRulesExt(ext []protocol.ExtField, now time.Time) {
	if payload, ok := protocol.ExtGet(ext, protocol.ExtTagCombatStats); ok {
		if v, ok := protocol.DecodeCombatStats(payload); ok {
			if a.combatUI.stats.Get() != v || !a.combatUI.hasStats.Get() {
				a.combatUI.stats.Set(v)
				a.combatUI.hasStats.Set(true)
			}
		}
	}
	if payload, ok := protocol.ExtGet(ext, protocol.ExtTagDeathState); ok {
		if v, ok := protocol.DecodeDeathState(payload); ok && v != a.combatUI.death.Get() {
			a.combatUI.death.Set(v)
			a.combatUI.deathAt = now
		}
	}
}

// localDead reports whether the local player has no health left in the latest snapshot.
func (a *clientApp) localDead() bool {
	if !a.hasSnap || a.session == nil {
		return false
	}
	local := a.session.PeerID()
	for i := range a.lastSnap.Players {
		if p := &a.lastSnap.Players[i]; p.PeerID == local {
			return p.MaxHP > 0 && p.HP <= 0
		}
	}
	return false
}

// countdownLeft is how many whole seconds of a server countdown of sec seconds, received at at, remain at now; at and now are both read from the server clock (clientApp.serverNow).
func countdownLeft(sec uint16, at, now time.Time) int {
	left := float64(sec) - now.Sub(at).Seconds()
	if left <= 0 {
		return 0
	}
	return int(math.Ceil(left))
}

// canResurrectClass reports whether classID may cast the resurrection in combat_rules.yaml.
func canResurrectClass(classID string) bool {
	rules, err := data.LoadCombatRules()
	return err == nil && slices.Contains(rules.Death.Resurrect.Classes, classID)
}

// deadAllyName returns the name of a dead group member the local player could resurrect, "" when there is none.
func (a *clientApp) deadAllyName() string {
	if !a.hasSnap || a.session == nil || a.bundle == nil || a.localDead() {
		return ""
	}
	if !canResurrectClass(a.bundle.ClassByIndex(a.activeClassIdx()).ID) {
		return ""
	}
	local := a.session.PeerID()
	for i := range a.lastSnap.Players {
		if p := &a.lastSnap.Players[i]; p.PeerID != local && p.MaxHP > 0 && p.HP <= 0 {
			return zhName(p.Name)
		}
	}
	return ""
}

func (a *clientApp) sendCombatAction(act uint8) {
	if a.session != nil {
		a.handleSendErr(a.session.SendCommand(protocol.Command{Kind: protocol.CmdCombatAction, Arg: act}))
	}
}

// deathPrompt is the release dialog of a dead player, and the resurrection button of a healer with a dead ally.
func (a *clientApp) deathPrompt() core.Node {
	btn := func(testID, key string, ref *core.Ref, onPress func()) core.Node {
		return base.Button{
			TestID:  testID,
			Ref:     ref,
			OnPress: func(core.PressEvent) { onPress() },
			Style:   core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(7, 18), AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{ContentFunc: func() string { return a.tr(key) }, Style: core.Style{Color: aeGoldBtnText, FontSize: 13, FontWeight: core.FontWeightBold}},
			},
		}
	}
	panel := core.Style{
		Width:        core.Pt(360),
		Background:   aeSlate900.Faded(0.92),
		BorderWidth:  1.4,
		BorderColor:  aeRed400.Faded(0.8),
		CornerRadius: 12,
		Padding:      core.Symmetric(14, 18),
		Gap:          8,
		AlignItems:   core.AlignCenter,
	}
	// A full-width strip under the top HUD centres the prompts; only the panels themselves take clicks.
	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style:         core.Style{Position: core.Absolute, Top: core.Pt(150), Left: core.Pt(0), Right: core.Pt(0), AlignItems: core.AlignCenter, Gap: 10},
		Children: []core.Node{
			core.Show{
				When: func() bool { _ = a.hud.Get(); return a.localDead() },
				Then: func(*core.Scope) core.Node {
					st := panel
					return core.View{
						Ref:    a.pad.scope("death"),
						TestID: "death-prompt",
						Style:  st,
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string { return a.tr("death.title") },
								Style:       core.Style{Color: aeRed300, FontSize: 16, FontWeight: core.FontWeightBold},
							},
							core.Text{
								TestID: "death-detail",
								ContentFunc: func() string {
									_ = a.hud.Get()
									ds := a.combatUI.death.Get()
									if a.lastSnap.Zone == protocol.ZoneDungeon {
										return a.tr("death.dungeon")
									}
									if left := countdownLeft(ds.AutoReleaseSec, a.combatUI.deathAt, a.serverNow()); ds.Dead && left > 0 {
										return a.tr("death.auto", left)
									}
									return a.tr("death.world")
								},
								Style: core.Style{Color: aeSlate200, FontSize: 12},
							},
							btn("death-release", "death.release", a.pad.entry("death"), func() { a.sendCombatAction(protocol.CombatActRelease) }),
						},
					}
				},
			},
			core.Show{
				When: func() bool { _ = a.hud.Get(); return a.deadAllyName() != "" },
				Then: func(*core.Scope) core.Node {
					st := panel
					st.BorderColor = aeAmber200.Faded(0.8)
					return core.View{
						TestID: "resurrect-prompt",
						Style:  st,
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									_ = a.hud.Get()
									ds := a.combatUI.death.Get()
									if left := countdownLeft(ds.ResurrectCDSec, a.combatUI.deathAt, a.serverNow()); left > 0 {
										return a.tr("death.res.cd", a.deadAllyName(), left)
									}
									return a.tr("death.res.ready", a.deadAllyName())
								},
								Style: core.Style{Color: aeAmber200, FontSize: 13, FontWeight: core.FontWeightBold},
							},
							btn("death-resurrect", "death.resurrect", nil, func() { a.sendCombatAction(protocol.CombatActResurrect) }),
						},
					}
				},
			},
		},
	}
}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"death.title":     "你已阵亡",
		"death.world":     "释放灵魂后将在最近的已解锁传送锚点复活，并获得一段时间的虚弱",
		"death.auto":      "%d 秒后自动释放灵魂，复活于最近的已解锁传送锚点",
		"death.dungeon":   "释放灵魂后将在副本入口复活；首领战斗进行中无法释放，可等待队友复活",
		"death.release":   "释放灵魂",
		"death.res.ready": "%s 已阵亡，可以施放复活",
		"death.res.cd":    "%s 已阵亡 · 复活冷却 %d 秒",
		"death.resurrect": "复活队友",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"death.title":     "You died",
		"death.world":     "Release to return at the nearest unlocked waypoint, weakened for a while",
		"death.auto":      "Releasing automatically in %d s to the nearest unlocked waypoint",
		"death.dungeon":   "Release to return at the dungeon entrance; not during a boss fight, but an ally can resurrect you",
		"death.release":   "Release Spirit",
		"death.res.ready": "%s is dead and can be resurrected",
		"death.res.cd":    "%s is dead · resurrection ready in %d s",
		"death.resurrect": "Resurrect",
	})
}
