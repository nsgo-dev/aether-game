package main

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
)

// Tab targeting is server-authoritative: the client sends InputFlagTabTarget with the camera yaw and pkg/sim picks the next hostile inside the camera's front cone, nearest first. The client only keeps the focus target, which is a display choice.

// combatNames resolves the participants of combat events against one snapshot. Player peer IDs and enemy entity IDs overlap, so callers say which kind of ID they hold.
type combatNames struct {
	snap     *protocol.Snapshot
	bossName string // the current encounter's boss, "" outside a dungeon
}

// player names the player peer id.
func (n combatNames) player(id uint32) string {
	if n.snap != nil {
		for i := range n.snap.Players {
			if uint32(n.snap.Players[i].PeerID) == id {
				return zhName(n.snap.Players[i].Name)
			}
		}
	}
	return tr("combatlog.someone")
}

// enemy names the enemy entity id: the boss or a living add or wild mob.
func (n combatNames) enemy(id uint32) string {
	if n.snap != nil {
		if n.snap.Zone == protocol.ZoneDungeon && n.bossName != "" && n.snap.Boss.EntityID == id {
			return n.bossName
		}
		for i := range n.snap.Adds {
			if n.snap.Adds[i].EntityID == id {
				return zhName(n.snap.Adds[i].Name)
			}
		}
	}
	return tr("combatlog.enemy")
}

// enemyAt names the enemy standing closest to (x, z) within 4 m, the attacker of a hit whose event only carries where it came from.
func (n combatNames) enemyAt(x, z float32) string {
	if n.snap == nil {
		return tr("combatlog.enemy")
	}
	best, bestD := "", float32(4*4)
	consider := func(name string, ex, ez float32) {
		if d := (ex-x)*(ex-x) + (ez-z)*(ez-z); d <= bestD {
			best, bestD = name, d
		}
	}
	if n.snap.Zone == protocol.ZoneDungeon && n.bossName != "" {
		consider(n.bossName, n.snap.Boss.X, n.snap.Boss.Z)
	}
	for i := range n.snap.Adds {
		consider(zhName(n.snap.Adds[i].Name), n.snap.Adds[i].X, n.snap.Adds[i].Z)
	}
	if best == "" {
		return tr("combatlog.enemy")
	}
	return best
}

// combatNamesFor builds the name resolver for the client's latest snapshot.
func (a *clientApp) combatNamesFor(snap *protocol.Snapshot) combatNames {
	n := combatNames{snap: snap}
	if snap != nil && snap.Zone == protocol.ZoneDungeon && a.bundle != nil {
		n.bossName = zhName(a.bundle.EncounterByIndex(snap.EncounterIndex).BossName)
	}
	return n
}

// nextFocus is the focus key: it focuses the current target, or clears the focus when there is no target or the target already is the focus.
func nextFocus(focus, target uint32) uint32 {
	if target == 0 || target == focus {
		return 0
	}
	return target
}

// focusFrameModel is what the focus frame shows: the focused enemy's name and health from a snapshot. ok is false when nothing is focused or the focus is gone (dead, despawned or out of interest range).
type focusFrameModel struct {
	name      string
	hp, maxHP int32
	casting   string // the boss's current cast, "" when none
}

func focusModel(n combatNames, focus uint32) (focusFrameModel, bool) {
	if focus == 0 || n.snap == nil {
		return focusFrameModel{}, false
	}
	if n.snap.Zone == protocol.ZoneDungeon && n.snap.Boss.EntityID == focus && n.snap.Boss.HP > 0 {
		m := focusFrameModel{name: n.enemy(focus), hp: n.snap.Boss.HP, maxHP: n.snap.Boss.MaxHP}
		if n.snap.Boss.CastName != "" {
			m.casting = zhName(n.snap.Boss.CastName)
		}
		return m, true
	}
	for i := range n.snap.Adds {
		ad := &n.snap.Adds[i]
		if ad.EntityID == focus && ad.HP > 0 {
			return focusFrameModel{name: zhName(ad.Name), hp: ad.HP, maxHP: ad.MaxHP}, true
		}
	}
	return focusFrameModel{}, false
}

// localTargetID returns the local player's current server-side target.
func (a *clientApp) localTargetID() uint32 {
	if !a.hasSnap || a.session == nil {
		return 0
	}
	local := a.session.PeerID()
	for i := range a.lastSnap.Players {
		if a.lastSnap.Players[i].PeerID == local {
			return a.lastSnap.Players[i].TargetID
		}
	}
	return 0
}

// toggleFocus applies the focus key to the current target and confirms it in the banner.
func (a *clientApp) toggleFocus(now time.Time) {
	f := nextFocus(a.combatUI.focusID.Get(), a.localTargetID())
	a.combatUI.focusID.Set(f)
	if f == 0 {
		a.phaseBannerText = tr("focus.cleared")
	} else {
		a.phaseBannerText = tr("focus.set", a.combatNamesFor(&a.lastSnap).enemy(f))
	}
	a.phaseBannerUntil = now.Add(1400 * time.Millisecond)
}

// focusTargetFrame is the HUD frame of the focus target, shown under the target frame while the focus is alive and in view.
func (a *clientApp) focusTargetFrame() core.Node {
	model := func() (focusFrameModel, bool) {
		_ = a.hud.Get() // refresh with every snapshot
		if !a.hasSnap {
			return focusFrameModel{}, false
		}
		return focusModel(a.combatNamesFor(&a.lastSnap), a.combatUI.focusID.Get())
	}
	return core.Show{
		When: func() bool { _, ok := model(); return ok },
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID: "focus-unit-frame",
				Style: core.Style{
					Width:        core.Pt(320),
					Background:   core.RGBA(0x0f172a, 0.86),
					BorderWidth:  1.2,
					BorderColor:  core.RGBA(0xa78bfa, 0.72),
					CornerRadius: 10,
					Padding:      core.Symmetric(6, 10),
					Gap:          4,
				},
				Children: []core.Node{
					core.Text{
						TestID: "focus-name",
						ContentFunc: func() string {
							m, _ := model()
							if m.casting != "" {
								return a.tr("focus.frame.casting", m.name, m.casting)
							}
							return a.tr("focus.frame", m.name)
						},
						Style: core.Style{Color: core.RGB(0xddd6fe), FontSize: 11.5, FontWeight: core.FontWeightBold},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.View{
								TestID: "focus-hp-bar",
								Style:  core.Style{FlexGrow: 1, Height: core.Pt(8), Background: core.RGBA(0x1e293b, 0.96), CornerRadius: 4, Overflow: core.Hidden},
								Children: []core.Node{
									core.View{
										StyleFunc: func() core.Style {
											m, _ := model()
											return core.Style{Width: core.Pct(fillPercent(m.hp, m.maxHP)), Height: core.Pt(8), Background: core.RGB(0xa855f7)}
										},
									},
								},
							},
							core.Text{
								ContentFunc: func() string {
									m, _ := model()
									return fmt.Sprintf("%d%%", int(math.Round(float64(fillPercent(m.hp, m.maxHP)))))
								},
								Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 10.5, FontWeight: core.FontWeightSemibold},
							},
						},
					},
				},
			}
		},
	}
}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"focus.frame":         "焦点：%s",
		"focus.frame.casting": "焦点：%s · 正在施放 %s",
		"focus.set":           "已将 %s 设为焦点目标",
		"focus.cleared":       "已清除焦点目标",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"focus.frame":         "Focus: %s",
		"focus.frame.casting": "Focus: %s · casting %s",
		"focus.set":           "Focus set on %s",
		"focus.cleared":       "Focus cleared",
	})
}
