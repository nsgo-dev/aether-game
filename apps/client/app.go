package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game"
	"github.com/nsgo-dev/game/pkg/input"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	windowWidth  = 1120
	windowHeight = 680
	dragTurnRate = 0.008
)

type appOptions struct {
	wsURL      string
	room       string
	name       string
	classIdx   uint8
	fillBots   bool
	startInHub bool
	showLobby  bool
	transport  netplay.Transport
	serverPeer netplay.PeerID
}

type hudViewModel struct {
	connected         bool
	mode              string
	zone              uint8
	roomID            uint64
	encounterState    uint8
	encounterSec      float32
	bossHP            int32
	bossMaxHP         int32
	bossName          string
	bossPhase         uint8
	bossCast          string
	bossProg          float32
	bossInterruptible bool
	bossExposed       bool
	bossShielded      bool
	addsLine          string
	partyLine         string
	feedLine          string
	chatLine          string
	bannerLine        string
	profileOpen       bool
	profileLine       string
	questLine         string
	className         string
	skillLabels       [protocol.AbilitySlots]string
	selfHP            int32
	selfMaxHP         int32
	selfMana          int32
	selfMaxMP         int32
	castSlot          uint8
	castProg          float32
	cooldowns         [protocol.AbilitySlots]float32
	shielded          bool
	cursed            bool
}

type clientApp struct {
	opts      appOptions
	bundle    *data.Bundle
	actions   *input.Actions
	session   *client.Session
	renderer  toonRenderer
	sfx       *sfx.Bank
	mode      string
	hud       *core.Signal[hudViewModel]
	gpuStatus *core.Signal[string]

	inLobby    *core.Signal[bool]
	lobbyName  *core.Signal[string]
	lobbyRoom  *core.Signal[string]
	lobbyWS    *core.Signal[string]
	lobbyClass *core.Signal[uint8]
	lobbyError *core.Signal[string]

	chatOpen  *core.Signal[bool]
	chatDraft *core.Signal[string]

	cancelLocal context.CancelFunc
	localDone   chan error
	startedAt   time.Time

	camYaw      float32
	dragging    bool
	lastMouse   core.Point
	allyTarget  netplay.PeerID
	profileOpen bool

	lastSnap    protocol.Snapshot
	hasSnap     bool
	seenEventID uint32
	vfx         []activeVFX
	combatFeed  []string
}

func newApp(cx *core.Scope, opts appOptions) (*clientApp, core.Node) {
	desktop.SetTitle(cx, "以太之境 · Aether")

	bundle, err := data.Load()
	if err != nil {
		panic(fmt.Errorf("load embedded game data: %w", err))
	}

	actions := input.NewActions()
	actions.Bind("left", input.Key("a"), input.Key("left"))
	actions.Bind("right", input.Key("d"), input.Key("right"))
	actions.Bind("forward", input.Key("w"), input.Key("up"))
	actions.Bind("backward", input.Key("s"), input.Key("down"))
	actions.Bind("skill1", input.Key("1"))
	actions.Bind("skill2", input.Key("2"))
	actions.Bind("skill3", input.Key("3"))
	actions.Bind("skill4", input.Key("4"))
	actions.Bind("target", input.Key("tab"))
	actions.Bind("ally1", input.Key("f1"))
	actions.Bind("ally2", input.Key("f2"))
	actions.Bind("ally3", input.Key("f3"))
	actions.Bind("restart", input.Key("r"))
	actions.Bind("bag", input.Key("b"))
	actions.Bind("auto_equip", input.Key("g"))
	actions.Bind("toggle_zone", input.Key("h"))
	actions.Bind("next_wing", input.Key("j"))
	actions.Bind("craft", input.Key("k"))
	actions.Bind("chat", input.Key("enter"))
	actions.Bind("cancel", input.Key("escape"))
	actions.BindAxis("move_x", "left", "right")
	actions.BindAxis("move_z", "forward", "backward")
	stopKeys := actions.WatchKeys(cx)

	clsDef := bundle.ClassByIndex(opts.classIdx)
	var defaultSkills [protocol.AbilitySlots]string
	for i := range protocol.AbilitySlots {
		defaultSkills[i] = fmt.Sprintf("%d %s", i+1, zhSkill(clsDef.Skills[i]))
	}

	app := &clientApp{
		opts:    opts,
		bundle:  bundle,
		actions: actions,
		sfx:     sfx.NewBank(cx),
		hud: core.NewSignal(cx, hudViewModel{
			mode:        "连接中...",
			className:   zhClass(clsDef),
			skillLabels: defaultSkills,
		}),
		gpuStatus:  core.NewSignal(cx, ""),
		inLobby:    core.NewSignal(cx, opts.showLobby),
		lobbyName:  core.NewSignal(cx, opts.name),
		lobbyRoom:  core.NewSignal(cx, opts.room),
		lobbyWS:    core.NewSignal(cx, opts.wsURL),
		lobbyClass: core.NewSignal(cx, opts.classIdx%3),
		lobbyError: core.NewSignal(cx, ""),
		chatOpen:   core.NewSignal(cx, false),
		chatDraft:  core.NewSignal(cx, ""),
		startedAt:  time.Now(),
	}

	if !opts.showLobby {
		app.connect(opts.startInHub)
	}

	cx.Cleanup(func() {
		stopKeys()
		app.disconnect()
	})

	loop := &game.Loop{
		Rate: sim.DefaultTickRate,
		Update: func(time.Duration) {
			app.step()
		},
		Draw: func(float64) {},
	}
	loop.Run(cx)

	return app, app.view(cx)
}

func (a *clientApp) step() {
	a.actions.Step()
	if a.inLobby.Get() || a.session == nil {
		return
	}

	if a.chatOpen.Get() {
		if a.actions.JustPressed("cancel") {
			a.chatDraft.Set("")
			a.chatOpen.Set(false)
		}
		_ = a.session.Step(protocol.Input{Yaw: a.camYaw, TargetID: sim.BossEntityID, AllyTarget: uint32(a.allyTarget)})
		a.finishStep()
		return
	}

	if a.actions.JustPressed("chat") {
		a.chatOpen.Set(true)
		_ = a.session.Step(protocol.Input{Yaw: a.camYaw, TargetID: sim.BossEntityID, AllyTarget: uint32(a.allyTarget)})
		a.finishStep()
		return
	}

	// Friendly party selection via F1-F3 (for Cleric single-target healing/dispelling).
	if a.hasSnap {
		if a.actions.JustPressed("ally1") && len(a.lastSnap.Players) >= 1 {
			a.allyTarget = a.lastSnap.Players[0].PeerID
		} else if a.actions.JustPressed("ally2") && len(a.lastSnap.Players) >= 2 {
			a.allyTarget = a.lastSnap.Players[1].PeerID
		} else if a.actions.JustPressed("ally3") && len(a.lastSnap.Players) >= 3 {
			a.allyTarget = a.lastSnap.Players[2].PeerID
		}
	}

	rawX := float32(a.actions.Axis("move_x"))
	rawZ := float32(a.actions.Axis("move_z"))
	sinY := float32(math.Sin(float64(a.camYaw)))
	cosY := float32(math.Cos(float64(a.camYaw)))
	worldX := rawX*cosY + rawZ*sinY
	worldZ := -rawX*sinY + rawZ*cosY

	var castSlot uint8
	switch {
	case a.actions.JustPressed("skill1"):
		castSlot = 1
	case a.actions.JustPressed("skill2"):
		castSlot = 2
	case a.actions.JustPressed("skill3"):
		castSlot = 3
	case a.actions.JustPressed("skill4"):
		castSlot = 4
	}
	var flags uint8
	if a.actions.JustPressed("target") {
		flags |= protocol.InputFlagTabTarget
	}
	if a.actions.JustPressed("restart") {
		flags |= protocol.InputFlagRestart
	}
	if a.actions.JustPressed("bag") {
		a.profileOpen = !a.profileOpen
	}
	if a.actions.JustPressed("auto_equip") {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
	}
	if a.actions.JustPressed("toggle_zone") {
		if a.hasSnap && a.lastSnap.Zone == protocol.ZoneHub {
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: a.lastSnap.EncounterIndex})
		} else {
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub})
		}
	}
	if a.actions.JustPressed("next_wing") {
		nextWing := uint8(0)
		if a.hasSnap && len(a.bundle.Encounters.Encounters) > 0 {
			nextWing = (a.lastSnap.EncounterIndex + 1) % uint8(len(a.bundle.Encounters.Encounters))
		}
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: nextWing})
	}
	if a.actions.JustPressed("craft") {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdCraft, Arg: 255})
	}

	_ = a.session.Step(protocol.Input{
		MoveX:      worldX,
		MoveZ:      worldZ,
		Yaw:        a.camYaw,
		TargetID:   sim.BossEntityID,
		AllyTarget: uint32(a.allyTarget),
		CastSlot:   castSlot,
		Flags:      flags,
	})

	a.finishStep()
}

func (a *clientApp) finishStep() {
	now := time.Now()
	a.pruneVFX(now)

	if snap, ok := a.session.Snapshot(); ok {
		a.lastSnap = snap
		a.hasSnap = true
		a.ingestEvents(snap.Events, now)
		a.hud.Set(a.buildHUDModel(snap))
	}
}

func (a *clientApp) ingestEvents(events []protocol.CombatEvent, now time.Time) {
	for _, ev := range events {
		if ev.ID <= a.seenEventID {
			continue
		}
		a.seenEventID = ev.ID
		a.sfx.PlayEvent(ev)

		dur := 450 * time.Millisecond
		if ev.Kind == protocol.EventInterrupt || ev.Kind == protocol.EventPhaseChange {
			dur = 650 * time.Millisecond
		}
		a.vfx = append(a.vfx, activeVFX{ev: ev, startedAt: now, duration: dur})

		if msg := formatFeedEvent(ev); msg != "" {
			a.combatFeed = append(a.combatFeed, msg)
			if len(a.combatFeed) > 5 {
				a.combatFeed = a.combatFeed[len(a.combatFeed)-5:]
			}
		}
	}
}

func (a *clientApp) pruneVFX(now time.Time) {
	if len(a.vfx) == 0 {
		return
	}
	kept := a.vfx[:0]
	for _, fx := range a.vfx {
		if now.Sub(fx.startedAt) < fx.duration {
			kept = append(kept, fx)
		}
	}
	a.vfx = kept
}

func formatFeedEvent(ev protocol.CombatEvent) string {
	switch ev.Kind {
	case protocol.EventInterrupt:
		return fmt.Sprintf("打断  %s", zhName(ev.Label))
	case protocol.EventDispel:
		if ev.Value > 0 {
			return fmt.Sprintf("驱散  %s", zhName(ev.Label))
		}
		return ""
	case protocol.EventPhaseChange:
		return fmt.Sprintf("阶段 %d  %s", ev.Value, zhName(ev.Label))
	case protocol.EventStackResolve:
		return fmt.Sprintf("分摊  %s", zhName(ev.Label))
	case protocol.EventTaunt:
		return "嘲讽  仇恨已稳固"
	case protocol.EventLootDrop:
		return "获得  " + zhNotice(ev.Label)
	default:
		return ""
	}
}

func (a *clientApp) buildHUDModel(snap protocol.Snapshot) hudViewModel {
	localPeer := a.session.PeerID()
	enc := a.bundle.EncounterByIndex(snap.EncounterIndex)
	vm := hudViewModel{
		connected:         true,
		mode:              zhMode(a.mode),
		zone:              snap.Zone,
		roomID:            snap.RoomID,
		encounterState:    snap.EncounterState,
		encounterSec:      snap.EncounterSec,
		bossName:          zhName(enc.BossName),
		bossHP:            snap.Boss.HP,
		bossMaxHP:         snap.Boss.MaxHP,
		bossPhase:         max(uint8(1), snap.Boss.Phase),
		bossCast:          zhName(snap.Boss.CastName),
		bossProg:          snap.Boss.CastProgress,
		bossInterruptible: snap.Boss.Flags&protocol.BossFlagInterruptible != 0,
		bossExposed:       snap.Boss.Flags&protocol.BossFlagExposed != 0,
		bossShielded:      snap.Boss.Flags&protocol.BossFlagShielded != 0,
		feedLine:          strings.Join(a.combatFeed, "\n"),
		chatLine:          formatChatFeed(a.session.ChatLog()),
		profileOpen:       a.profileOpen,
	}
	if len(snap.Adds) > 0 {
		var addParts []string
		for _, add := range snap.Adds {
			addParts = append(addParts, fmt.Sprintf("%s %d/%d", zhName(add.Name), add.HP, add.MaxHP))
		}
		vm.addsLine = "目标 (Tab 切换)：" + strings.Join(addParts, "  ·  ")
	}
	if prof, ok := a.session.Profile(); ok {
		vm.profileLine = a.formatProfileSummary(prof)
		vm.questLine = formatQuestTracker(prof)
	}

	var party []string
	var totalDmg, totalHeal int32
	for i, p := range snap.Players {
		totalDmg += p.DamageDone
		totalHeal += p.HealingDone
		prefix := fmt.Sprintf("F%d ", i+1)
		if p.PeerID == a.allyTarget {
			prefix = fmt.Sprintf(">F%d ", i+1)
		}
		if p.PeerID == localPeer {
			cls := a.bundle.ClassByIndex(p.Class)
			vm.className = zhClass(cls)
			for s := range protocol.AbilitySlots {
				vm.skillLabels[s] = fmt.Sprintf("%d %s", s+1, zhSkill(cls.Skills[s]))
			}
			vm.selfHP = p.HP
			vm.selfMaxHP = p.MaxHP
			vm.selfMana = p.Mana
			vm.selfMaxMP = p.MaxMana
			vm.castSlot = p.CastingSlot
			vm.castProg = p.CastProgress
			vm.cooldowns = p.Cooldowns
			vm.shielded = p.Flags&protocol.PlayerFlagShielded != 0
			vm.cursed = p.Flags&protocol.PlayerFlagCursed != 0
		}
		badges := ""
		if p.Flags&protocol.PlayerFlagShielded != 0 {
			badges += " [护盾]"
		}
		if p.Flags&protocol.PlayerFlagCursed != 0 {
			badges += " [诅咒]"
		}
		if p.Flags&protocol.PlayerFlagDown != 0 {
			badges += " [倒地]"
		}
		party = append(party, fmt.Sprintf("%s%s  %d/%d  仇:%d%s", prefix, zhName(p.Name), p.HP, p.MaxHP, p.Threat, badges))
	}
	vm.partyLine = strings.Join(party, "\n")

	switch snap.EncounterState {
	case protocol.EncounterVictory:
		vm.bannerLine = fmt.Sprintf("副本通关  %.1f秒  ·  伤害 %d  ·  治疗 %d  ·  按 R 重新挑战", snap.EncounterSec, totalDmg, totalHeal)
	case protocol.EncounterWipe:
		vm.bannerLine = fmt.Sprintf("全队阵亡  %.1f秒  ·  按 R 重新挑战", snap.EncounterSec)
	}
	return vm
}

func (a *clientApp) itemName(id string) string {
	return zhItemByID(a.bundle, id)
}

func (a *clientApp) formatProfileSummary(prof protocol.ProfileUpdate) string {
	var lines []string
	lines = append(lines, fmt.Sprintf("等级 %d  经验 %d/%d  通关 %d", prof.Level, prof.XP, prof.NextXP, prof.Clears))
	lines = append(lines, fmt.Sprintf("属性加成  +%d 生命  +%d 战力  +%.1f 移速", prof.BonusHP, prof.BonusPower, prof.BonusSpeed))
	lines = append(lines, fmt.Sprintf("武器：%s", a.itemName(prof.Equipped[0])))
	lines = append(lines, fmt.Sprintf("防具：%s", a.itemName(prof.Equipped[1])))
	lines = append(lines, fmt.Sprintf("饰品：%s", a.itemName(prof.Equipped[2])))
	if len(prof.Bag) > 0 {
		var items []string
		for _, bi := range prof.Bag {
			items = append(items, fmt.Sprintf("%s x%d", a.itemName(bi.ItemID), bi.Count))
		}
		lines = append(lines, "背包："+strings.Join(items, "、"))
	}
	if prof.LastNotice != "" {
		lines = append(lines, zhNotice(prof.LastNotice))
	}
	lines = append(lines, "锻造 [K]  ·  一键换装 [G]")
	return strings.Join(lines, "\n")
}

func formatChatFeed(log []protocol.ChatMessage) string {
	if len(log) == 0 {
		return ""
	}
	start := 0
	if len(log) > 5 {
		start = len(log) - 5
	}
	lines := make([]string, 0, len(log)-start)
	for _, m := range log[start:] {
		if m.System {
			lines = append(lines, "[系统] "+zhChatText(m.Text, true))
		} else {
			lines = append(lines, fmt.Sprintf("%s：%s", zhName(m.Sender), m.Text))
		}
	}
	return strings.Join(lines, "\n")
}

func formatQuestTracker(prof protocol.ProfileUpdate) string {
	var lines []string
	for _, q := range prof.Quests {
		mark := "[ ]"
		if q.Completed {
			mark = "[x]"
		}
		lines = append(lines, fmt.Sprintf("%s %s (%s)", mark, zhQuestTitle(q.Title), q.Summary))
	}
	return strings.Join(lines, "\n")
}

func (a *clientApp) onMouseDown(ev core.MouseButtonEvent) {
	if ev.Button == core.MouseButtonLeft {
		a.dragging = true
		a.lastMouse = ev.Position
	}
}

func (a *clientApp) onMouseMove(ev core.MouseEvent) {
	if a.dragging && ev.PressedButton != core.MouseButtonLeft {
		a.dragging = false
	}
	if a.dragging {
		a.camYaw -= float32(ev.Position.X-a.lastMouse.X) * dragTurnRate
		a.lastMouse = ev.Position
	}
}

func (a *clientApp) onMouseUp(ev core.MouseButtonEvent) {
	if ev.Button == core.MouseButtonLeft {
		a.dragging = false
	}
}

func (a *clientApp) view(cx *core.Scope) core.Node {
	fill := core.Style{
		Position: core.Absolute,
		Top:      core.Pt(0),
		Right:    core.Pt(0),
		Bottom:   core.Pt(0),
		Left:     core.Pt(0),
	}

	root := core.View{
		TestID:      "aether-root",
		Focusable:   func() bool { return true },
		Style:       core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Background: skyColor, Overflow: core.Hidden},
		OnMouseDown: a.onMouseDown,
		OnMouseMove: a.onMouseMove,
		OnMouseUp:   a.onMouseUp,
		Children: []core.Node{
			gpu.View(cx, gpu.ViewProps{
				TestID:          "aether-gpu",
				DepthFormat:     gpu.FormatDepth24Plus,
				RetainResources: true,
				Style:           fill,
				OnReady: func(dev *gpu.Device) {
					if err := a.renderer.setup(cx, dev); err != nil {
						a.gpuStatus.Set(fmt.Sprintf("GPU setup failed: %v", err))
						return
					}
					a.gpuStatus.Set("")
				},
				OnFrame: func(frame *gpu.Frame) {
					now := time.Now()
					if a.inLobby.Get() {
						preview := a.previewSnapshot(now)
						if err := a.renderer.draw(frame, preview, 1, 0, 0.25, nil, now); err != nil {
							a.gpuStatus.Set(fmt.Sprintf("GPU draw failed: %v", err))
						}
						return
					}
					peerID := netplay.PeerID(0)
					snap := a.lastSnap
					if a.session != nil {
						peerID = a.session.PeerID()
						if interp, ok := a.session.InterpolatedSnapshot(now); ok {
							snap = interp
						}
					}
					if err := a.renderer.draw(frame, snap, peerID, a.allyTarget, a.camYaw, a.vfx, now); err != nil {
						a.gpuStatus.Set(fmt.Sprintf("GPU draw failed: %v", err))
					}
				},
				OnError: func(err gpu.Error) {
					a.gpuStatus.Set(fmt.Sprintf("GPU error: %v", err))
				},
			}),
			core.Show{
				When: func() bool { return a.inLobby.Get() },
				Then: func(*core.Scope) core.Node { return a.lobbyOverlay() },
				Else: func(*core.Scope) core.Node { return a.hudOverlay() },
			},
		},
	}
	a.actions.Attach(&root)
	return root
}

func (a *clientApp) hudOverlay() core.Node {
	panel := core.Style{
		Background:   core.RGBA(0x0f172a, 0.78),
		CornerRadius: 10,
		Padding:      core.Symmetric(8, 12),
		Gap:          4,
	}
	textStyle := func(size core.Points, color core.Color) core.Style {
		return core.Style{Color: color, FontSize: size, FontWeight: core.FontWeightSemibold}
	}

	skillSlot := func(idx int) core.Node {
		return core.View{
			Style: core.Style{
				Background:   core.RGBA(0x1e293b, 0.88),
				CornerRadius: 8,
				Padding:      core.Symmetric(6, 10),
				MinWidth:     core.Pt(126),
			},
			Children: []core.Node{
				core.Text{
					TestID: fmt.Sprintf("skill-%d", idx+1),
					ContentFunc: func() string {
						vm := a.hud.Get()
						label := vm.skillLabels[idx]
						if cd := vm.cooldowns[idx]; cd > 0.05 {
							return fmt.Sprintf("%s (%.1fs)", label, cd)
						}
						return label
					},
					Style: textStyle(12, core.RGB(0xf8fafc)),
				},
			},
		}
	}

	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Padding:        core.All(14),
			PaddingEnv:     core.EnvAll(core.EnvSafeArea),
			JustifyContent: core.JustifySpaceBetween,
		},
		Children: []core.Node{
			// Top bar: party frames (left) + boss frame (center) + session & combat feed (right).
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignStart, Gap: 12},
				Children: []core.Node{
					core.View{
						Style: core.Style{AlignItems: core.AlignStart, Gap: 6},
						Children: []core.Node{
							core.View{
								Style: panel,
								Children: []core.Node{
									core.Text{
										TestID: "party-list",
										ContentFunc: func() string {
											vm := a.hud.Get()
											if vm.partyLine == "" {
												return "正在进入副本..."
											}
											return vm.partyLine
										},
										Style: textStyle(12, core.RGB(0xe2e8f0)),
									},
								},
							},
							core.Text{
								TestID: "quest-tracker",
								ContentFunc: func() string {
									return a.hud.Get().questLine
								},
								Style: textStyle(11, core.RGB(0xbae6fd)),
							},
							core.Text{
								TestID: "profile-drawer",
								ContentFunc: func() string {
									vm := a.hud.Get()
									if !vm.profileOpen {
										return ""
									}
									return vm.profileLine
								},
								Style: textStyle(11, core.RGB(0xfef3c7)),
							},
						},
					},
					core.View{
						Style: core.Style{AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.View{
								Style: panel,
								Children: []core.Node{
									core.Text{
										TestID: "boss-frame",
										ContentFunc: func() string {
											vm := a.hud.Get()
											if !vm.connected {
												return "以太守卫"
											}
											if vm.zone == protocol.ZoneHub {
												return "圣殿主城  ·  北门：以太尖塔  ·  东门：霜塔圣殿（H / J）"
											}
											name := vm.bossName
											if name == "" {
												name = "以太守卫"
											}
											line := fmt.Sprintf("%s  P%d  %d / %d", name, vm.bossPhase, vm.bossHP, vm.bossMaxHP)
											if vm.bossShielded {
												line += "  [护盾减伤 - Tab 击碎冰晶！]"
											}
											if vm.bossExposed {
												line += "  [破防易伤]"
											}
											if vm.bossCast != "" {
												tag := ""
												if vm.bossInterruptible {
													tag = " 可打断！"
												}
												line += fmt.Sprintf("  [%s %.0f%%%s]", vm.bossCast, vm.bossProg*100, tag)
											}
											if vm.addsLine != "" {
												line += "\n" + vm.addsLine
											}
											return line
										},
										Style: textStyle(14, core.RGB(0xfca5a5)),
									},
								},
							},
							core.Text{
								TestID: "encounter-banner",
								ContentFunc: func() string {
									return a.hud.Get().bannerLine
								},
								Style: textStyle(13, core.RGB(0xfde047)),
							},
						},
					},
					core.View{
						Style: core.Style{AlignItems: core.AlignEnd, Gap: 6},
						Children: []core.Node{
							core.View{
								Style: core.Style{
									Background:   core.RGBA(0x0f172a, 0.78),
									CornerRadius: 10,
									Padding:      core.Symmetric(6, 10),
									Direction:    core.Row,
									AlignItems:   core.AlignCenter,
									Gap:          8,
								},
								Children: []core.Node{
									logoMark(20, "hud-logo"),
									core.Text{
										TestID: "net-status",
										ContentFunc: func() string {
											vm := a.hud.Get()
											if gpuErr := a.gpuStatus.Get(); gpuErr != "" {
												return gpuErr
											}
											return fmt.Sprintf("房间 %d · %s · %.0f秒", vm.roomID, vm.mode, vm.encounterSec)
										},
										Style: textStyle(12, core.RGB(0x93c5fd)),
									},
								},
							},
							core.Text{
								TestID: "combat-feed",
								ContentFunc: func() string {
									return a.hud.Get().feedLine
								},
								Style: textStyle(11, core.RGB(0xfef08a)),
							},
						},
					},
				},
			},
			// Bottom bar: party chat (left) + player vitals & 1-4 skill bar (center).
			core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignEnd, Gap: 12},
				Children: []core.Node{
					core.View{
						Style: core.Style{Width: core.Pt(280), AlignItems: core.AlignStart, Gap: 6},
						Children: []core.Node{
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style:         panel,
								Children: []core.Node{
									core.Text{
										TestID: "chat-feed",
										ContentFunc: func() string {
											if line := a.hud.Get().chatLine; line != "" {
												return line
											}
											return "小队聊天 · 按 Enter 输入"
										},
										Style: textStyle(11, core.RGB(0xdbeafe)),
									},
								},
							},
							core.Show{
								When: func() bool { return a.chatOpen.Get() },
								Then: func(*core.Scope) core.Node {
									return base.Input{
										TestID:      "chat-input",
										AutoFocus:   true,
										MaxLength:   protocol.MaxChatLen,
										Placeholder: "输入聊天内容或 /roll",
										Value:       func() string { return a.chatDraft.Get() },
										Style: core.Style{
											Width:        core.Pt(260),
											Background:   core.RGBA(0x0f172a, 0.94),
											Color:        core.RGB(0xf8fafc),
											CornerRadius: 8,
											Padding:      core.Symmetric(6, 10),
											FontSize:     12,
										},
										OnChange: func(v string) { a.chatDraft.Set(v) },
										OnSubmit: func(text string) {
											msg := strings.TrimSpace(text)
											if msg == "" {
												msg = strings.TrimSpace(a.chatDraft.Get())
											}
											if msg != "" && a.session != nil {
												_ = a.session.SendChat(msg)
											}
											a.chatDraft.Set("")
											a.chatOpen.Set(false)
										},
									}
								},
							},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.View{
								Style: panel,
								Children: []core.Node{
									core.Text{
										TestID: "player-vitals",
										ContentFunc: func() string {
											vm := a.hud.Get()
											status := fmt.Sprintf("%s   生命 %d/%d   法力 %d/%d", vm.className, vm.selfHP, vm.selfMaxHP, vm.selfMana, vm.selfMaxMP)
											if vm.shielded {
												status += "   [护盾]"
											}
											if vm.cursed {
												status += "   [诅咒]"
											}
											if vm.castSlot > 0 {
												status += fmt.Sprintf("   吟唱 %s %.0f%%", vm.skillLabels[vm.castSlot-1], vm.castProg*100)
											}
											return status
										},
										Style: textStyle(13, core.RGB(0xf8fafc)),
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, Gap: 8},
								Children: []core.Node{
									skillSlot(0),
									skillSlot(1),
									skillSlot(2),
									skillSlot(3),
								},
							},
						},
					},
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Width: core.Pt(80)},
					},
				},
			},
		},
	}
}
