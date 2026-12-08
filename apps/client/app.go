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
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	windowWidth   = 1120
	windowHeight  = 680
	dragTurnRate  = 0.008
	dragPitchRate = 0.005
)

type appOptions struct {
	wsURL         string
	room          string
	name          string
	classIdx      uint8
	fillBots      bool
	startInHub    bool
	showLobby     bool
	ephemeralSave bool
	saveDir       string
	transport     netplay.Transport
	serverPeer    netplay.PeerID
}

type hudViewModel struct {
	connected         bool
	mode              string
	zone              uint8
	encounterIdx      uint8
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
	partyMembers      []partyMemberVM
	feedLine          string
	chatLine          string
	bannerLine        string
	questLine         string
	npcPrompt         string
	npcKind           uint8 // 0=none, 1=forge NPC, 2=quest NPC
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
	hud        *core.Signal[*hudViewModel]
	minimap    *core.Signal[*minimapSnapshot]
	profileSig *core.Signal[*protocol.ProfileUpdate]
	gpuStatus  *core.Signal[string]

	inLobby    *core.Signal[bool]
	lobbyName  *core.Signal[string]
	lobbyRoom  *core.Signal[string]
	lobbyWS    *core.Signal[string]
	lobbyClass *core.Signal[uint8]
	lobbyError *core.Signal[string]

	bagOpen         *core.Signal[bool]
	bagTab          *core.Signal[int]
	selectedBagSlot *core.Signal[int]
	questOpen       *core.Signal[bool]
	mapExpanded     *core.Signal[bool]
	mutedSig        *core.Signal[bool]

	chatOpen  *core.Signal[bool]
	chatDraft *core.Signal[string]

	cancelLocal context.CancelFunc
	localDone   chan error
	startedAt   time.Time

	camYaw          float32
	camPitch        float32
	camDist         float32
	dragging        bool
	lastMouse       core.Point
	allyTarget      netplay.PeerID
	pendingCastSlot uint8

	lastSnap      protocol.Snapshot
	hasSnap       bool
	wingCursor    uint8
	hasWingCursor bool
	seenEventID   uint32
	lastBGMZone int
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
	actions.Bind("quest_log", input.Key("l"))
	actions.Bind("minimap", input.Key("m"))
	actions.Bind("interact", input.Key("e"))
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
		hud: core.NewSignal(cx, &hudViewModel{
			mode:        "连接中...",
			className:   zhClass(clsDef),
			skillLabels: defaultSkills,
		}),
		minimap:         core.NewSignal(cx, &minimapSnapshot{}),
		profileSig:      core.NewSignal(cx, &protocol.ProfileUpdate{Level: 1, NextXP: 150}),
		gpuStatus:       core.NewSignal(cx, ""),
		inLobby:         core.NewSignal(cx, opts.showLobby),
		lobbyName:       core.NewSignal(cx, opts.name),
		lobbyRoom:       core.NewSignal(cx, opts.room),
		lobbyWS:         core.NewSignal(cx, opts.wsURL),
		lobbyClass:      core.NewSignal(cx, opts.classIdx%3),
		lobbyError:      core.NewSignal(cx, ""),
		bagOpen:         core.NewSignal(cx, false),
		bagTab:          core.NewSignal(cx, 0),
		selectedBagSlot: core.NewSignal(cx, 0),
		questOpen:       core.NewSignal(cx, false),
		mapExpanded:     core.NewSignal(cx, false),
		mutedSig:        core.NewSignal(cx, false),
		chatOpen:        core.NewSignal(cx, false),
		chatDraft:       core.NewSignal(cx, ""),
		startedAt:       time.Now(),
		camPitch:        cameraPitch,
		camDist:         cameraDistance,
		lastBGMZone:     -1,
	}

	if !opts.showLobby {
		app.connect(opts.startInHub)
	}

	cx.Cleanup(func() {
		stopKeys()
		app.sfx.StopBGM()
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

func (a *clientApp) toggleHubDungeon() {
	if a.session == nil {
		return
	}
	if a.hasSnap && a.lastSnap.Zone == protocol.ZoneHub {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: a.lastSnap.EncounterIndex})
	} else {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub})
	}
}

func (a *clientApp) cycleNextWing() {
	if a.session == nil || len(a.bundle.Encounters.Encounters) == 0 {
		return
	}
	count := uint8(len(a.bundle.Encounters.Encounters))
	if !a.hasWingCursor && a.hasSnap {
		a.wingCursor = a.lastSnap.EncounterIndex
	}
	a.wingCursor = (a.wingCursor + 1) % count
	a.hasWingCursor = true
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: a.wingCursor})
}

func (a *clientApp) interactNearbyNPC() {
	switch a.hud.Get().npcKind {
	case 1:
		a.questOpen.Set(false)
		a.bagTab.Set(1)
		a.bagOpen.Set(true)
	case 2:
		a.bagOpen.Set(false)
		a.questOpen.Set(true)
	}
}

func (a *clientApp) submitChat(text string) {
	msg := strings.TrimSpace(text)
	if msg == "" {
		msg = strings.TrimSpace(a.chatDraft.Get())
	}
	if msg != "" && a.session != nil {
		_ = a.session.SendChat(msg)
	}
	a.chatDraft.Set("")
	a.chatOpen.Set(false)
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

	if a.actions.JustPressed("cancel") {
		if a.bagOpen.Get() || a.questOpen.Get() || a.mapExpanded.Get() {
			a.bagOpen.Set(false)
			a.questOpen.Set(false)
			a.mapExpanded.Set(false)
		}
	}

	if a.actions.JustPressed("chat") {
		a.bagOpen.Set(false)
		a.questOpen.Set(false)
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
	if a.pendingCastSlot > 0 {
		castSlot = a.pendingCastSlot
		a.pendingCastSlot = 0
	}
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
		a.questOpen.Set(false)
		a.bagOpen.Set(!a.bagOpen.Get())
	}
	if a.actions.JustPressed("quest_log") {
		a.bagOpen.Set(false)
		a.questOpen.Set(!a.questOpen.Get())
	}
	if a.actions.JustPressed("minimap") {
		a.mapExpanded.Set(!a.mapExpanded.Get())
	}
	if a.actions.JustPressed("interact") {
		a.interactNearbyNPC()
	}
	if a.actions.JustPressed("auto_equip") {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip})
	}
	if a.actions.JustPressed("toggle_zone") {
		a.toggleHubDungeon()
	}
	if a.actions.JustPressed("next_wing") {
		a.cycleNextWing()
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

	if prof, ok := a.session.Profile(); ok {
		pCopy := prof
		a.profileSig.Set(&pCopy)
	}
	if snap, ok := a.session.Snapshot(); ok {
		if a.hasWingCursor && snap.EncounterIndex == a.wingCursor {
			a.hasWingCursor = false
		}
		a.lastSnap = snap
		a.hasSnap = true
		a.ingestEvents(snap.Events, now)
		if int(snap.Zone) != a.lastBGMZone {
			a.lastBGMZone = int(snap.Zone)
			a.sfx.SetZoneBGM(snap.Zone == protocol.ZoneDungeon)
		}
		ms := buildMinimapSnapshot(snap, a.session.PeerID(), a.allyTarget, a.camYaw)
		a.minimap.Set(&ms)
		vm := a.buildHUDModel(snap)
		a.hud.Set(&vm)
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
		encounterIdx:      snap.EncounterIndex,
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
	}
	if len(snap.Adds) > 0 {
		var addParts []string
		for _, add := range snap.Adds {
			addParts = append(addParts, fmt.Sprintf("%s %d/%d", zhName(add.Name), add.HP, add.MaxHP))
		}
		vm.addsLine = "目标 (Tab 切换)：" + strings.Join(addParts, "  ·  ")
	}
	if prof, ok := a.session.Profile(); ok {
		vm.questLine = formatQuestTracker(prof)
	}

	vm.partyMembers = make([]partyMemberVM, 0, len(snap.Players))
	var totalDmg, totalHeal int32
	for _, p := range snap.Players {
		totalDmg += p.DamageDone
		totalHeal += p.HealingDone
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
			if snap.Zone == protocol.ZoneHub {
				if math.Hypot(float64(p.X-sim.HubForgeNPCX), float64(p.Z-sim.HubForgeNPCZ)) <= 3.6 {
					vm.npcKind = 1
					vm.npcPrompt = "按 E 与铸星工匠对话 · 打开碎片锻造台"
				} else if math.Hypot(float64(p.X-sim.HubQuestNPCX), float64(p.Z-sim.HubQuestNPCZ)) <= 3.6 {
					vm.npcKind = 2
					vm.npcPrompt = "按 E 与星谕使者对话 · 查看任务日志"
				}
			}
		}
		vm.partyMembers = append(vm.partyMembers, partyMemberVM{
			peer:     p.PeerID,
			name:     zhName(p.Name),
			hp:       p.HP,
			maxHP:    p.MaxHP,
			threat:   p.Threat,
			selected: p.PeerID == a.allyTarget,
			shielded: p.Flags&protocol.PlayerFlagShielded != 0,
			cursed:   p.Flags&protocol.PlayerFlagCursed != 0,
			down:     p.Flags&protocol.PlayerFlagDown != 0,
		})
	}

	switch snap.EncounterState {
	case protocol.EncounterVictory:
		vm.bannerLine = fmt.Sprintf("副本通关  %.1f秒  ·  伤害 %d  ·  治疗 %d  ·  按 R 重新挑战", snap.EncounterSec, totalDmg, totalHeal)
	case protocol.EncounterWipe:
		vm.bannerLine = fmt.Sprintf("全队阵亡  %.1f秒  ·  按 R 重新挑战", snap.EncounterSec)
	}
	return vm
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
		if q.Completed {
			continue
		}
		lines = append(lines, fmt.Sprintf("· %s (%s)", zhQuestTitle(q.Title), zhQuestSummary(q.Summary)))
		if len(lines) >= 3 {
			break
		}
	}
	if len(lines) == 0 && len(prof.Quests) > 0 {
		lines = append(lines, fmt.Sprintf("已完成 %d 项任务 · 按 L 查看", len(prof.Quests)))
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
		a.camPitch += float32(ev.Position.Y-a.lastMouse.Y) * dragPitchRate
		if a.camPitch < 0.18 {
			a.camPitch = 0.18
		}
		if a.camPitch > 1.05 {
			a.camPitch = 1.05
		}
		a.lastMouse = ev.Position
	}
}

func (a *clientApp) onMouseUp(ev core.MouseButtonEvent) {
	if ev.Button == core.MouseButtonLeft {
		a.dragging = false
	}
}

func (a *clientApp) onWheel(ev core.WheelEvent) {
	if a.bagOpen.Get() || a.questOpen.Get() || a.inLobby.Get() {
		return
	}
	a.camDist += float32(ev.Delta.Y) * 0.02
	if a.camDist < 6.5 {
		a.camDist = 6.5
	}
	if a.camDist > 18.0 {
		a.camDist = 18.0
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
		OnWheel:     a.onWheel,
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
						if err := a.renderer.draw(frame, preview, 1, 0, 0.25, 0.34, 8.8, nil, now); err != nil {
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
					if err := a.renderer.draw(frame, snap, peerID, a.allyTarget, a.camYaw, a.camPitch, a.camDist, a.vfx, now); err != nil {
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
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.bagOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.bagModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.questOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.questModal() },
			},
		},
	}
	a.actions.Attach(&root)
	return root
}
