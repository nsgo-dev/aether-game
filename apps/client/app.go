package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game"
	"github.com/nsgo-dev/game/pkg/input"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	windowWidth  = 1120
	windowHeight = 680
	dragTurnRate = 0.008
)

var skillNames = [protocol.AbilitySlots]string{
	"1 Arcane Bolt",
	"2 Solar Burn",
	"3 Aegis Ward",
	"4 Radiant Mend",
}

type appOptions struct {
	wsURL      string
	room       string
	name       string
	classIdx   uint8
	transport  netplay.Transport
	serverPeer netplay.PeerID
}

type hudViewModel struct {
	connected bool
	mode      string
	roomID    uint64
	tick      uint64
	bossHP    int32
	bossMaxHP int32
	bossCast  string
	bossProg  float32
	partyLine string
	selfHP    int32
	selfMaxHP int32
	selfMana  int32
	selfMaxMP int32
	castSlot  uint8
	castProg  float32
	cooldowns [protocol.AbilitySlots]float32
	shielded  bool
}

type clientApp struct {
	actions   *input.Actions
	session   *client.Session
	renderer  toonRenderer
	mode      string
	hud       *core.Signal[hudViewModel]
	gpuStatus *core.Signal[string]

	camYaw    float32
	dragging  bool
	lastMouse core.Point

	lastSnap protocol.Snapshot
	hasSnap  bool
}

func newApp(cx *core.Scope, opts appOptions) (*clientApp, core.Node) {
	desktop.SetTitle(cx, "Aether")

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
	actions.BindAxis("move_x", "left", "right")
	actions.BindAxis("move_z", "forward", "backward")
	stopKeys := actions.WatchKeys(cx)

	app := &clientApp{
		actions:   actions,
		hud:       core.NewSignal(cx, hudViewModel{mode: "Connecting..."}),
		gpuStatus: core.NewSignal(cx, ""),
	}

	var tr netplay.Transport
	var serverPeer netplay.PeerID
	var err error
	var cancelLocal context.CancelFunc
	var localDone chan error

	switch {
	case opts.transport != nil:
		tr = opts.transport
		serverPeer = opts.serverPeer
		app.mode = "custom"
	case opts.wsURL != "":
		tr, err = netplay.DialWebSocket(opts.wsURL, nil)
		app.mode = opts.wsURL
	default:
		// Embedded authoritative loopback server: single-player convenience on top of real MMO code.
		lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
		srv := server.New(lb, server.Config{
			RoomCapacity: 5,
			TickRate:     sim.DefaultTickRate,
			HostStep:     2 * time.Millisecond,
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancelLocal = cancel
		localDone = make(chan error, 1)
		go func() { localDone <- srv.Run(ctx) }()
		tr = lb.Dial()
		serverPeer = lb.LocalID()
		app.mode = "local-server"
	}

	if err != nil {
		app.hud.Set(hudViewModel{mode: fmt.Sprintf("Connect failed: %v", err)})
	} else {
		app.session = client.NewSession(tr, serverPeer, client.Options{
			Room:  opts.room,
			Name:  opts.name,
			Class: opts.classIdx,
		})
	}

	cx.Cleanup(func() {
		stopKeys()
		if app.session != nil {
			_ = app.session.Close()
		}
		if cancelLocal != nil {
			cancelLocal()
			<-localDone
		}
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
	if a.session == nil {
		return
	}

	rawX := float32(a.actions.Axis("move_x"))
	rawZ := float32(a.actions.Axis("move_z"))
	// Rotate planar input by camera orbit yaw so W moves forward along view direction.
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

	_ = a.session.Step(protocol.Input{
		MoveX:    worldX,
		MoveZ:    worldZ,
		Yaw:      a.camYaw,
		TargetID: sim.BossEntityID,
		CastSlot: castSlot,
		Flags:    flags,
	})

	if snap, ok := a.session.Snapshot(); ok {
		a.lastSnap = snap
		a.hasSnap = true
		a.hud.Set(buildHUDModel(snap, a.session.PeerID(), a.mode))
	}
}

func buildHUDModel(snap protocol.Snapshot, localPeer netplay.PeerID, mode string) hudViewModel {
	vm := hudViewModel{
		connected: true,
		mode:      mode,
		roomID:    snap.RoomID,
		tick:      snap.Tick,
		bossHP:    snap.Boss.HP,
		bossMaxHP: snap.Boss.MaxHP,
		bossCast:  snap.Boss.CastName,
		bossProg:  snap.Boss.CastProgress,
	}
	var party []string
	for _, p := range snap.Players {
		tag := ""
		if p.PeerID == localPeer {
			vm.selfHP = p.HP
			vm.selfMaxHP = p.MaxHP
			vm.selfMana = p.Mana
			vm.selfMaxMP = p.MaxMana
			vm.castSlot = p.CastingSlot
			vm.castProg = p.CastProgress
			vm.cooldowns = p.Cooldowns
			vm.shielded = p.Flags&protocol.PlayerFlagShielded != 0
			tag = "*"
		}
		party = append(party, fmt.Sprintf("%s%s  HP %d/%d  Threat %d", tag, p.Name, p.HP, p.MaxHP, p.Threat))
	}
	vm.partyLine = strings.Join(party, "\n")
	return vm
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
					peerID := netplay.PeerID(0)
					if a.session != nil {
						peerID = a.session.PeerID()
					}
					if err := a.renderer.draw(frame, a.lastSnap, peerID, a.camYaw); err != nil {
						a.gpuStatus.Set(fmt.Sprintf("GPU draw failed: %v", err))
					}
				},
				OnError: func(err gpu.Error) {
					a.gpuStatus.Set(fmt.Sprintf("GPU error: %v", err))
				},
			}),
			a.hudOverlay(),
		},
	}
	a.actions.Attach(&root)
	return root
}

func (a *clientApp) hudOverlay() core.Node {
	panel := core.Style{
		Background:   core.RGBA(0x0f172a, 0.76),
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
				Background:   core.RGBA(0x1e293b, 0.85),
				CornerRadius: 8,
				Padding:      core.Symmetric(6, 10),
				MinWidth:     core.Pt(118),
			},
			Children: []core.Node{
				core.Text{
					TestID: fmt.Sprintf("skill-%d", idx+1),
					ContentFunc: func() string {
						vm := a.hud.Get()
						if cd := vm.cooldowns[idx]; cd > 0.05 {
							return fmt.Sprintf("%s (%.1fs)", skillNames[idx], cd)
						}
						return skillNames[idx]
					},
					Style: textStyle(12, core.RGB(0xf8fafc)),
				},
			},
		}
	}

	return core.View{
		PointerEvents: core.PointerEventsNone,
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
			// Top bar: party frames (left) + boss target frame (center) + session status (right).
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignStart, Gap: 12},
				Children: []core.Node{
					core.View{
						Style: panel,
						Children: []core.Node{
							core.Text{
								TestID: "party-list",
								ContentFunc: func() string {
									vm := a.hud.Get()
									if vm.partyLine == "" {
										return "Joining encounter..."
									}
									return vm.partyLine
								},
								Style: textStyle(12, core.RGB(0xe2e8f0)),
							},
						},
					},
					core.View{
						Style: panel,
						Children: []core.Node{
							core.Text{
								TestID: "boss-frame",
								ContentFunc: func() string {
									vm := a.hud.Get()
									if !vm.connected {
										return "Aether Sentinel"
									}
									if vm.bossCast != "" {
										return fmt.Sprintf("Aether Sentinel  %d / %d  [%s %.0f%%]", vm.bossHP, vm.bossMaxHP, vm.bossCast, vm.bossProg*100)
									}
									return fmt.Sprintf("Aether Sentinel  %d / %d", vm.bossHP, vm.bossMaxHP)
								},
								Style: textStyle(14, core.RGB(0xfca5a5)),
							},
						},
					},
					core.View{
						Style: panel,
						Children: []core.Node{
							core.Text{
								TestID: "net-status",
								ContentFunc: func() string {
									vm := a.hud.Get()
									if gpuErr := a.gpuStatus.Get(); gpuErr != "" {
										return gpuErr
									}
									return fmt.Sprintf("Room %d · %s", vm.roomID, vm.mode)
								},
								Style: textStyle(12, core.RGB(0x93c5fd)),
							},
						},
					},
				},
			},
			// Bottom bar: player vitals + cast indicator + 1-4 action bar.
			core.View{
				Style: core.Style{AlignItems: core.AlignCenter, Gap: 8},
				Children: []core.Node{
					core.View{
						Style: panel,
						Children: []core.Node{
							core.Text{
								TestID: "player-vitals",
								ContentFunc: func() string {
									vm := a.hud.Get()
									status := fmt.Sprintf("HP %d/%d   MP %d/%d", vm.selfHP, vm.selfMaxHP, vm.selfMana, vm.selfMaxMP)
									if vm.shielded {
										status += "   [Aegis]"
									}
									if vm.castSlot > 0 {
										status += fmt.Sprintf("   Casting %s %.0f%%", skillNames[vm.castSlot-1], vm.castProg*100)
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
		},
	}
}
