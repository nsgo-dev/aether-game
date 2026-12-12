package main

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// combatLogCap bounds the combat log: older lines drop off.
const combatLogCap = 200

// combatLogEntry is one combat log line, resolved from a server combat event when it arrived (so the names survive the unit dying or leaving view). Key is a "combatlog.*" locale format taking, by explicit index, %[1]s source, %[2]s target, %[3]s skill and %[4]d amount; it is formatted at render time so the log follows the UI language.
type combatLogEntry struct {
	ID     uint32
	At     time.Duration // since the session started
	Key    string
	Source string
	Target string
	Skill  string
	Amount int32
}

// text renders the entry in the active locale.
func (e combatLogEntry) text() string {
	return tr(e.Key, e.Source, e.Target, e.Skill, e.Amount)
}

// line renders the entry with its timestamp.
func (e combatLogEntry) line() string {
	sec := int(e.At / time.Second)
	return fmt.Sprintf("[%02d:%02d] %s", sec/60, sec%60, e.text())
}

// combatUIState holds the client state of the combat rules work: the combat log, the focus target, the server-computed character stats and the death state.
type combatUIState struct {
	logOpen     *core.Signal[bool]
	logVer      *core.Signal[int]
	log         []combatLogEntry
	focusID     *core.Signal[uint32]
	stats       *core.Signal[protocol.CombatStatsView]
	hasStats    *core.Signal[bool]
	death       *core.Signal[protocol.DeathStateView]
	deathAt     time.Time // when death was received, for the auto-release countdown
	shopVendor  *core.Signal[int]
	shopWasOpen bool // the shop window's state last frame, to pick the nearest vendor when it opens
}

func newCombatUIState(cx *core.Scope) combatUIState {
	return combatUIState{
		logOpen:    core.NewSignal(cx, false),
		logVer:     core.NewSignal(cx, 0),
		focusID:    core.NewSignal(cx, uint32(0)),
		stats:      core.NewSignal(cx, protocol.CombatStatsView{}),
		hasStats:   core.NewSignal(cx, false),
		death:      core.NewSignal(cx, protocol.DeathStateView{}),
		shopVendor: core.NewSignal(cx, 0),
	}
}

// skillText shows a server ability or cast label: the English label in English, the registered Chinese name otherwise.
func skillText(label string) string {
	if currentLocale() == localeEn {
		return label
	}
	return zhName(label)
}

// effectText names a stats.yaml effect.
func effectText(name string) string {
	if s, ok := lookupLocale("effect", name); ok {
		return s
	}
	return name
}

// castFailText is the localized reason of a cast failure code, falling back to the server's label for codes this client does not know.
func castFailText(code uint8, label string) string {
	if code > protocol.CastFailGeneric && code < protocol.CastFailReasonCount {
		return tr(fmt.Sprintf("castfail.%d", code))
	}
	if label != "" {
		return zhNotice(label)
	}
	return tr("castfail.0")
}

// resolveCombatLogEntry turns a server combat event into a combat log line. localPeer limits cast failures to the local player's own. It reports false for events the log does not show.
func resolveCombatLogEntry(ev protocol.CombatEvent, n combatNames, localPeer uint32) (combatLogEntry, bool) {
	e := combatLogEntry{ID: ev.ID, Amount: ev.Value}
	src := func() string {
		if ev.SourcePeer == 0 {
			return ""
		}
		return n.player(ev.SourcePeer)
	}
	switch ev.Kind {
	case protocol.EventCastHit:
		if ev.SourcePeer == 0 {
			// An enemy cast resolving: TargetID is the caster, Value how many players it hit.
			e.Key, e.Source, e.Skill = "combatlog.enemycast", n.enemy(ev.TargetID), skillText(ev.Label)
			return e, true
		}
		e.Key, e.Source, e.Target, e.Skill = "combatlog.hit", src(), n.enemy(ev.TargetID), skillText(ev.Label)
	case protocol.EventCritHit:
		e.Key, e.Source, e.Target, e.Skill = "combatlog.crit", src(), n.enemy(ev.TargetID), skillText(ev.Label)
	case protocol.EventSkillBurst:
		e.Key, e.Source, e.Skill = "combatlog.burst", src(), skillText(ev.Label)
		if ev.Value > 0 {
			e.Key = "combatlog.burst.dmg"
		}
	case protocol.EventHeal, protocol.EventCritHeal, protocol.EventHoTTick:
		switch ev.Kind {
		case protocol.EventCritHeal:
			e.Key = "combatlog.critheal"
		case protocol.EventHoTTick:
			e.Key = "combatlog.hot"
		default:
			e.Key = "combatlog.heal"
		}
		e.Source, e.Target, e.Skill = src(), n.player(ev.TargetID), skillText(ev.Label)
		if e.Source == "" {
			e.Source = e.Target
		}
	case protocol.EventPlayerHit:
		e.Key, e.Source, e.Target, e.Skill = "combatlog.hit", n.enemyAt(ev.FromX, ev.FromZ), n.player(ev.TargetID), skillText(ev.Label)
	case protocol.EventDoTTick:
		// Damage over time ticks on a player come from an enemy (SourcePeer 0); on an enemy from a player.
		if ev.SourcePeer == 0 {
			e.Source, e.Target = n.enemyAt(ev.FromX, ev.FromZ), n.player(ev.TargetID)
		} else {
			e.Source, e.Target = src(), n.enemy(ev.TargetID)
		}
		e.Key, e.Skill = "combatlog.dot", skillText(ev.Label)
	case protocol.EventAbsorb:
		e.Key, e.Target, e.Skill = "combatlog.absorb", n.player(ev.TargetID), skillText(ev.Label)
	case protocol.EventDodge:
		switch ev.Label {
		case protocol.CCImmuneLabelBoss:
			e.Key, e.Target = "combatlog.ccimmune", n.enemy(ev.TargetID)
		case protocol.CCImmuneLabelPlayer:
			e.Key, e.Target = "combatlog.immune", n.player(ev.TargetID)
		default:
			e.Key, e.Target = "combatlog.dodge", n.player(ev.TargetID)
		}
	case protocol.EventInterrupt:
		e.Key, e.Source, e.Target, e.Skill = "combatlog.interrupt", src(), n.enemy(ev.TargetID), skillText(ev.Label)
	case protocol.EventDispel:
		e.Key, e.Source, e.Target, e.Skill = "combatlog.dispel", src(), n.player(ev.TargetID), skillText(ev.Label)
	case protocol.EventTaunt:
		e.Key, e.Source, e.Target, e.Skill = "combatlog.taunt", src(), n.enemy(ev.TargetID), skillText(ev.Label)
	case protocol.EventReaction:
		e.Key, e.Source, e.Target, e.Skill = "combatlog.reaction", src(), n.enemy(ev.TargetID), zhReactionName(ev.Label)
	case protocol.EventPhaseChange:
		e.Key, e.Target, e.Skill = "combatlog.phase", n.bossName, skillText(ev.Label)
		if n.bossName == "" {
			e.Key = "combatlog.phase.world"
		}
	case protocol.EventStackResolve:
		e.Key, e.Skill = "combatlog.stack", skillText(ev.Label)
	case protocol.EventLootDrop:
		e.Key, e.Source, e.Skill = "combatlog.loot", src(), zhNotice(ev.Label)
		if e.Source == "" {
			e.Source = tr("combatlog.someone")
		}
	case protocol.EventCastFail:
		if ev.SourcePeer != localPeer {
			return e, false
		}
		code := uint8(0)
		if ev.Value >= 0 && ev.Value < int32(protocol.CastFailReasonCount) {
			code = uint8(ev.Value)
		}
		e.Key, e.Skill, e.Amount = "combatlog.castfail", castFailText(code, ev.Label), 0
	case protocol.EventAchievement:
		e.Key, e.Source, e.Skill = "combatlog.achievement", src(), zhNotice(ev.Label)
	case protocol.EventDeath:
		e.Key, e.Target, e.Skill = "combatlog.death", n.player(ev.TargetID), skillText(ev.Label)
		if ev.Label == "" {
			e.Key = "combatlog.death.plain"
		}
	case protocol.EventKill:
		e.Key, e.Source, e.Target = "combatlog.kill", src(), n.enemy(ev.TargetID)
		if e.Source == "" {
			e.Key = "combatlog.kill.plain"
		}
	case protocol.EventBuffApplied:
		e.Key, e.Source, e.Target, e.Skill = "combatlog.buff", src(), n.player(ev.TargetID), effectText(ev.Label)
		if e.Source == "" {
			e.Key = "combatlog.buff.plain"
		}
	case protocol.EventDebuffApplied:
		e.Key, e.Source, e.Target, e.Skill = "combatlog.debuff", src(), n.enemy(ev.TargetID), effectText(ev.Label)
		if e.Source == "" {
			e.Key = "combatlog.debuff.plain"
		}
	default:
		return e, false
	}
	return e, true
}

// recordCombatLog appends the log line of ev, if it has one.
func (a *clientApp) recordCombatLog(ev protocol.CombatEvent, n combatNames, localPeer uint32, now time.Time) {
	e, ok := resolveCombatLogEntry(ev, n, localPeer)
	if !ok {
		return
	}
	e.At = now.Sub(a.startedAt)
	a.combatUI.log = append(a.combatUI.log, e)
	if over := len(a.combatUI.log) - combatLogCap; over > 0 {
		a.combatUI.log = append(a.combatUI.log[:0], a.combatUI.log[over:]...)
	}
	a.combatUI.logVer.Set(a.combatUI.logVer.Get() + 1)
}

// combatLogModal is the scrollable combat log window (newest line first).
func (a *clientApp) combatLogModal() core.Node {
	const w, h = 560, 420
	closeLog := func() { a.combatUI.logOpen.Set(false) }
	// The frame has a 1.5 border and 14 padding on each side.
	return a.fitPanelWindow(w-2*(1.5+14), base.FloatingWindow{
		ID:            "combatlog",
		TestID:        "combat-log-modal",
		Stack:         a.winStack,
		OnClose:       closeLog,
		InitialOffset: a.dockRightOffset(w, h, 24, 96),
		DefaultSize:   core.Size{Width: w, Height: h},
		Style: core.Style{
			Width:        core.Pt(w),
			Background:   core.RGB(0x0a0812),
			BorderWidth:  1.5,
			BorderColor:  core.RGB(0x6e54b5),
			CornerRadius: 5,
			Padding:      core.All(14),
		},
		Content: func(hd base.FloatingWindowHandle) core.Node {
			return core.View{
				Style: core.Style{Gap: 8},
				Children: []core.Node{
					core.View{
						TestID:        "combat-log-titlebar",
						PanActivation: hd.PanActivation,
						OnPan:         hd.OnPan,
						Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Text{
								PointerEvents: core.PointerEventsNone,
								ContentFunc: func() string {
									_ = a.combatUI.logVer.Get()
									return a.tr("combatlog.title", len(a.combatUI.log))
								},
								Style: core.Style{Color: core.RGB(0xf8fafc), FontSize: 15, FontWeight: core.FontWeightBold, FlexGrow: 1},
							},
							base.Button{
								TestID: "combat-log-clear",
								OnPress: func(core.PressEvent) {
									a.combatUI.log = a.combatUI.log[:0]
									a.combatUI.logVer.Set(a.combatUI.logVer.Get() + 1)
								},
								Style: core.Style{Background: core.RGBA(0x334155, 0.85), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{ContentFunc: func() string { return a.tr("combatlog.clear") }, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
							base.Button{
								TestID:  "combat-log-close",
								Ref:     a.pad.entry("combatlog"),
								OnPress: func(core.PressEvent) { closeLog() },
								Style:   core.Style{Background: core.RGBA(0x334155, 0.85), CornerRadius: 8, Padding: core.Symmetric(6, 12)},
								Children: []core.Node{
									core.Text{ContentFunc: func() string { return a.tr("combatlog.close") }, Style: core.Style{Color: core.RGB(0xe2e8f0), FontSize: 12, FontWeight: core.FontWeightSemibold}},
								},
							},
						},
					},
					core.Scroll{
						TestID: "combat-log-scroll",
						Style:  core.Style{Height: core.Pt(h - 70)},
						Children: []core.Node{
							core.Dynamic(func(*core.Scope) core.Node {
								_ = a.combatUI.logVer.Get()
								_ = a.locale.Get()
								log := a.combatUI.log
								if len(log) == 0 {
									return core.Text{
										TestID:  "combat-log-empty",
										Content: tr("combatlog.empty"),
										Style:   core.Style{Color: core.RGB(0x94a3b8), FontSize: 12},
									}
								}
								rows := make([]core.Node, 0, len(log))
								for i := len(log) - 1; i >= 0; i-- {
									rows = append(rows, core.Text{
										TestID:  fmt.Sprintf("combat-log-line-%d", log[i].ID),
										Content: log[i].line(),
										Style:   core.Style{Color: combatLogColor(log[i].Key), FontSize: 11.5},
									})
								}
								return core.View{Style: core.Style{Gap: 3}, Children: rows}
							}),
						},
					},
				},
			}
		},
	})
}

// combatLogColor tints a line by what happened.
func combatLogColor(key string) core.Color {
	switch key {
	case "combatlog.heal", "combatlog.critheal", "combatlog.hot", "combatlog.absorb":
		return core.RGB(0x86efac)
	case "combatlog.crit", "combatlog.reaction", "combatlog.burst", "combatlog.burst.dmg":
		return core.RGB(0xfcd34d)
	case "combatlog.death", "combatlog.death.plain", "combatlog.castfail":
		return core.RGB(0xfca5a5)
	case "combatlog.kill", "combatlog.kill.plain", "combatlog.loot", "combatlog.achievement":
		return core.RGB(0xc4b5fd)
	case "combatlog.buff", "combatlog.buff.plain", "combatlog.debuff", "combatlog.debuff.plain":
		return core.RGB(0x7dd3fc)
	default:
		return core.RGB(0xe2e8f0)
	}
}

func init() {
	// Every combatlog line format uses explicit argument indexes: %[1]s source, %[2]s target, %[3]s skill, %[4]d amount.
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"combatlog.title":               "战斗记录（%[1]d 条）",
		"combatlog.clear":               "清空",
		"combatlog.close":               "关闭",
		"combatlog.empty":               "暂无战斗记录",
		"combatlog.someone":             "某位玩家",
		"combatlog.enemy":               "敌人",
		"combatlog.hit":                 "%[1]s 的 %[3]s 命中 %[2]s，造成 %[4]d 点伤害",
		"combatlog.crit":                "%[1]s 的 %[3]s 暴击 %[2]s，造成 %[4]d 点伤害",
		"combatlog.enemycast":           "%[1]s 施放 %[3]s，命中 %[4]d 名目标",
		"combatlog.burst":               "%[1]s 释放爆发技 %[3]s",
		"combatlog.burst.dmg":           "%[1]s 释放爆发技 %[3]s，造成 %[4]d 点伤害",
		"combatlog.heal":                "%[1]s 的 %[3]s 为 %[2]s 恢复 %[4]d 点生命",
		"combatlog.critheal":            "%[1]s 的 %[3]s 暴击，为 %[2]s 恢复 %[4]d 点生命",
		"combatlog.hot":                 "%[1]s 的 %[3]s 为 %[2]s 持续恢复 %[4]d 点生命",
		"combatlog.dot":                 "%[1]s 的 %[3]s 对 %[2]s 造成 %[4]d 点持续伤害",
		"combatlog.absorb":              "%[2]s 的护盾吸收了 %[3]s 的 %[4]d 点伤害",
		"combatlog.dodge":               "%[2]s 闪避了攻击",
		"combatlog.immune":              "%[2]s 免疫了这次效果",
		"combatlog.ccimmune":            "%[2]s 免疫控制效果",
		"combatlog.interrupt":           "%[1]s 打断了 %[2]s 的 %[3]s",
		"combatlog.dispel":              "%[1]s 驱散了 %[2]s 身上的 %[3]s",
		"combatlog.taunt":               "%[1]s 用 %[3]s 嘲讽了 %[2]s",
		"combatlog.reaction":            "%[1]s 对 %[2]s 触发 %[3]s，造成 %[4]d 点伤害",
		"combatlog.phase":               "%[2]s 进入第 %[4]d 阶段：%[3]s",
		"combatlog.phase.world":         "战斗进入第 %[4]d 阶段：%[3]s",
		"combatlog.stack":               "分摊伤害结算：%[3]s",
		"combatlog.loot":                "%[1]s 获得 %[3]s",
		"combatlog.castfail":            "施法失败：%[3]s",
		"combatlog.achievement":         "%[1]s 达成成就：%[3]s",
		"combatlog.death":               "%[2]s 阵亡（致命一击：%[3]s）",
		"combatlog.death.plain":         "%[2]s 阵亡",
		"combatlog.kill":                "%[1]s 击败了 %[2]s",
		"combatlog.kill.plain":          "%[2]s 被击败",
		"combatlog.buff":                "%[1]s 使 %[2]s 获得 %[3]s（%[4]d 秒）",
		"combatlog.buff.plain":          "%[2]s 获得 %[3]s（%[4]d 秒）",
		"combatlog.debuff":              "%[1]s 对 %[2]s 施加 %[3]s（%[4]d 秒）",
		"combatlog.debuff.plain":        "%[2]s 受到 %[3]s（%[4]d 秒）",
		"castfail.0":                    "无法施放",
		"castfail.1":                    "目标超出射程",
		"castfail.2":                    "视线被地形阻挡",
		"castfail.3":                    "技能冷却中",
		"castfail.4":                    "公共冷却中",
		"castfail.5":                    "法力不足",
		"castfail.6":                    "元素能量不足",
		"castfail.7":                    "阵亡状态下无法施法",
		"castfail.8":                    "昏迷中，无法行动",
		"castfail.9":                    "沉默中，无法施法",
		"castfail.10":                   "无效的目标",
		"castfail.11":                   "安全区内禁止攻击",
		"castfail.12":                   "药水冷却中",
		"effect.aegis-shield":           "神盾庇护",
		"effect.taunt-resolve":          "坚毅意志",
		"effect.taunt-fixate":           "嘲讽锁定",
		"effect.sanctuary-ward":         "圣域守护",
		"effect.sanctuary-hot":          "圣域回春",
		"effect.sanctuary-blessing":     "圣所祝福",
		"effect.arcane-surge":           "奥术涌动",
		"effect.abyssal-curse":          "深渊诅咒",
		"effect.boss-exposed":           "破绽暴露",
		"effect.solar-burn":             "烈阳灼烧",
		"effect.celestial-bastion-ward": "天穹壁垒",
		"effect.sunder-armor":           "破甲",
		"effect.frostbite":              "冻伤减速",
		"effect.cc-stun":                "昏迷",
		"effect.cc-root":                "定身",
		"effect.cc-silence":             "沉默",
		"effect.weakened":               "虚弱",
		"effect.elixir-fury-buff":       "狂怒药剂",
		"effect.elixir-aegis-buff":      "坚盾药剂",
		"effect.feast-starlight-buff":   "星光盛宴",
		"effect.scroll-haste-buff":      "迅捷卷轴",
		"effect.flask-arcane-buff":      "奥术合剂",
		"effect.whetstone-star-buff":    "星辉磨刀石",
		"effect.rocket-boots-buff":      "疾风靴",
		"effect.cooked-skewers-buff":    "烤肉串",
		"effect.festival-blessing":      "庆典祝福",
		"effect.homestead-rested":       "家园休整",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"combatlog.title":               "Combat Log (%[1]d lines)",
		"combatlog.clear":               "Clear",
		"combatlog.close":               "Close",
		"combatlog.empty":               "No combat yet",
		"combatlog.someone":             "Someone",
		"combatlog.enemy":               "Enemy",
		"combatlog.hit":                 "%[1]s's %[3]s hits %[2]s for %[4]d",
		"combatlog.crit":                "%[1]s's %[3]s crits %[2]s for %[4]d",
		"combatlog.enemycast":           "%[1]s casts %[3]s, hitting %[4]d targets",
		"combatlog.burst":               "%[1]s unleashes %[3]s",
		"combatlog.burst.dmg":           "%[1]s unleashes %[3]s for %[4]d",
		"combatlog.heal":                "%[1]s's %[3]s heals %[2]s for %[4]d",
		"combatlog.critheal":            "%[1]s's %[3]s critically heals %[2]s for %[4]d",
		"combatlog.hot":                 "%[1]s's %[3]s heals %[2]s for %[4]d over time",
		"combatlog.dot":                 "%[1]s's %[3]s deals %[4]d to %[2]s over time",
		"combatlog.absorb":              "%[2]s's shield absorbs %[4]d of %[3]s",
		"combatlog.dodge":               "%[2]s dodges",
		"combatlog.immune":              "%[2]s is immune",
		"combatlog.ccimmune":            "%[2]s is immune to crowd control",
		"combatlog.interrupt":           "%[1]s interrupts %[2]s's %[3]s",
		"combatlog.dispel":              "%[1]s dispels %[3]s from %[2]s",
		"combatlog.taunt":               "%[1]s taunts %[2]s with %[3]s",
		"combatlog.reaction":            "%[1]s triggers %[3]s on %[2]s for %[4]d",
		"combatlog.phase":               "%[2]s enters phase %[4]d: %[3]s",
		"combatlog.phase.world":         "The fight enters phase %[4]d: %[3]s",
		"combatlog.stack":               "Shared damage resolves: %[3]s",
		"combatlog.loot":                "%[1]s receives %[3]s",
		"combatlog.castfail":            "Cast failed: %[3]s",
		"combatlog.achievement":         "%[1]s earns %[3]s",
		"combatlog.death":               "%[2]s dies (killing blow: %[3]s)",
		"combatlog.death.plain":         "%[2]s dies",
		"combatlog.kill":                "%[1]s defeats %[2]s",
		"combatlog.kill.plain":          "%[2]s is defeated",
		"combatlog.buff":                "%[1]s gives %[2]s %[3]s (%[4]ds)",
		"combatlog.buff.plain":          "%[2]s gains %[3]s (%[4]ds)",
		"combatlog.debuff":              "%[1]s afflicts %[2]s with %[3]s (%[4]ds)",
		"combatlog.debuff.plain":        "%[2]s suffers %[3]s (%[4]ds)",
		"castfail.0":                    "Cannot cast",
		"castfail.1":                    "Target out of range",
		"castfail.2":                    "Target not in line of sight",
		"castfail.3":                    "Ability on cooldown",
		"castfail.4":                    "Global cooldown",
		"castfail.5":                    "Not enough mana",
		"castfail.6":                    "Not enough elemental energy",
		"castfail.7":                    "You are dead",
		"castfail.8":                    "You are stunned",
		"castfail.9":                    "You are silenced",
		"castfail.10":                   "Invalid target",
		"castfail.11":                   "No fighting in the safe zone",
		"castfail.12":                   "Potion on cooldown",
		"effect.aegis-shield":           "Aegis Shield",
		"effect.taunt-resolve":          "Resolve",
		"effect.taunt-fixate":           "Taunted",
		"effect.sanctuary-ward":         "Sanctuary Ward",
		"effect.sanctuary-hot":          "Sanctuary Renewal",
		"effect.sanctuary-blessing":     "Sanctuary Blessing",
		"effect.arcane-surge":           "Arcane Surge",
		"effect.abyssal-curse":          "Abyssal Curse",
		"effect.boss-exposed":           "Exposed",
		"effect.solar-burn":             "Solar Burn",
		"effect.celestial-bastion-ward": "Celestial Bastion",
		"effect.sunder-armor":           "Sunder Armor",
		"effect.frostbite":              "Frostbite",
		"effect.cc-stun":                "Stunned",
		"effect.cc-root":                "Rooted",
		"effect.cc-silence":             "Silenced",
		"effect.weakened":               "Weakened",
		"effect.elixir-fury-buff":       "Elixir of Fury",
		"effect.elixir-aegis-buff":      "Elixir of the Aegis",
		"effect.feast-starlight-buff":   "Starlight Feast",
		"effect.scroll-haste-buff":      "Scroll of Haste",
		"effect.flask-arcane-buff":      "Arcane Flask",
		"effect.whetstone-star-buff":    "Star Whetstone",
		"effect.rocket-boots-buff":      "Gale Boots",
		"effect.cooked-skewers-buff":    "Grilled Skewers",
		"effect.festival-blessing":      "Festival Blessing",
		"effect.homestead-rested":       "Rested at Home",
	})
}
