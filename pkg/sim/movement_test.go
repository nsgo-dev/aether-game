package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestMovementAllModesWalkJumpSwimFlyMountTeleport(t *testing.T) {
	w, err := NewWorld(909, 20)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(303)
	if err := w.AddPlayer(peer, "SkyWalker", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[peer]

	// 1. Walk vs Run vs Sprint speed & MoveMode checks (move East +X to stay in Hub plaza away from North Portal).
	startX := p.x
	for range 10 {
		w.ApplyInput(peer, protocol.Input{MoveX: 1, Flags: protocol.InputFlagWalk})
		w.Step()
	}
	walkDist := math.Abs(float64(p.x - startX))
	if w.Snapshot().Players[0].MoveMode != protocol.MoveModeWalk {
		t.Fatalf("expected MoveModeWalk, got %d", w.Snapshot().Players[0].MoveMode)
	}

	runStartX := p.x
	for range 10 {
		w.ApplyInput(peer, protocol.Input{MoveX: 1})
		w.Step()
	}
	runDist := math.Abs(float64(p.x - runStartX))
	if runDist <= walkDist*2.0 {
		t.Fatalf("expected Run distance >> Walk distance: walk=%.2f run=%.2f", walkDist, runDist)
	}

	sprintStartX := p.x
	for range 10 {
		w.ApplyInput(peer, protocol.Input{MoveX: 1, Flags: protocol.InputFlagDash})
		w.Step()
	}
	sprintDist := math.Abs(float64(p.x - sprintStartX))
	if sprintDist <= runDist*1.3 {
		t.Fatalf("expected Dash+Sprint distance > Run: run=%.2f sprint=%.2f", runDist, sprintDist)
	}

	// 2. Jump + Air Double-Jump during upward ascent!
	w.ApplyInput(peer, protocol.Input{})
	for range 25 {
		w.Step()
	}
	w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump})
	w.Step()
	w.ApplyInput(peer, protocol.Input{})
	w.Step()
	w.Step()
	// Quick 2nd Jump while rising (vy > 0.5) triggers Air Double Jump!
	w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump})
	w.Step()
	if !p.doubleJumped || w.Snapshot().Players[0].MoveMode != protocol.MoveModeDoubleJump {
		t.Fatalf("expected Air Double-Jump: doubleJumped=%v mode=%d vy=%.2f", p.doubleJumped, w.Snapshot().Players[0].MoveMode, p.vy)
	}

	// 3. Fast Travel Teleport to Emerald Pond -> enters Swimming immediately + Water Leap!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActFastTravelBase + 1})
	w.ApplyInput(peer, protocol.Input{})
	w.Step()
	if !p.swimming || w.Snapshot().Players[0].MoveMode != protocol.MoveModeSwim {
		t.Fatalf("expected MoveModeSwim at Emerald Pond: swimming=%v mode=%d y=%.2f", p.swimming, w.Snapshot().Players[0].MoveMode, p.y)
	}
	// Ground mount rejected in deep water!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMountAction, Arg: protocol.MountActSummonBase + 1})
	if p.mountedID != 0 {
		t.Fatalf("ground mount should be rejected in deep water, got mountedID=%d", p.mountedID)
	}
	// Water Leap on Space rising edge!
	w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump})
	w.Step()
	if p.swimming || p.vy <= 0 {
		t.Fatalf("expected Water Leap out of lake: swimming=%v vy=%.2f", p.swimming, p.vy)
	}

	// 4. Free 3D Wing Flight: Toggle -> Ascend (Space) -> Descend (InputFlagDescend) -> Auto-Land!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActFastTravelBase + 2}) // Dragonfrost Peak
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActToggleFly})
	w.ApplyInput(peer, protocol.Input{})
	w.Step()
	if !p.flying || w.Snapshot().Players[0].MoveMode != protocol.MoveModeFly {
		t.Fatalf("expected MoveModeFly after ToggleFly: flying=%v mode=%d", p.flying, w.Snapshot().Players[0].MoveMode)
	}
	altBefore := p.y
	for range 12 {
		w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump, MoveZ: -1})
		w.Step()
	}
	if p.y <= altBefore+2.5 {
		t.Fatalf("expected flight ascent while holding Jump: before=%.2f after=%.2f", altBefore, p.y)
	}
	// Descend all the way down to auto-land cleanly.
	for range 60 {
		w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagDescend})
		w.Step()
		if !p.flying {
			break
		}
	}
	if p.flying {
		t.Fatalf("expected flight to auto-land on ground touch, y=%.2f", p.y)
	}

	// 5. Flying Mount (ID 3 Starlight Broom, IsHover=true) -> MoveModeMountFly!
	p.profile.Gold = 1000
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMountAction, Arg: protocol.MountActUnlockBase + 3})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMountAction, Arg: protocol.MountActSummonBase + 3})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActToggleFly})
	w.ApplyInput(peer, protocol.Input{MoveZ: -1})
	w.Step()
	if w.Snapshot().Players[0].MoveMode != protocol.MoveModeMountFly || p.mountedID != 3 {
		t.Fatalf("expected MoveModeMountFly on broom mount: mode=%d mountID=%d", w.Snapshot().Players[0].MoveMode, p.mountedID)
	}

	// 6. Sanctuary Recall teleports back to (0, 4.5) and enforces 30s cooldown!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall})
	if math.Hypot(float64(p.x), float64(p.z-4.5)) > 0.5 || p.recallCDTicks <= 0 {
		t.Fatalf("expected Sanctuary Recall to (0,4.5) with CD: pos=(%.1f,%.1f) cd=%d", p.x, p.z, p.recallCDTicks)
	}
}

func TestScenicDistrictTravel(t *testing.T) {
	w, err := NewWorld(909, 20)
	if err != nil {
		t.Fatal(err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(97)
	if err := w.AddPlayer(peer, "Traveller", 0); err != nil {
		t.Fatal(err)
	}
	for i, spot := range world.FastTravelSpots {
		if i < world.FirstDistrict {
			continue
		}
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActFastTravelBase + uint8(i)})
		w.Step()
		p := w.players[peer]
		if p.x != spot.X || p.z != spot.Z || p.swimming || math.Abs(float64(p.y-world.GroundHeight(w.terrain, p.x, p.z))) > .01 {
			t.Fatalf("%s landed at (%f,%f,%f), swim=%v", spot.ID, p.x, p.y, p.z, p.swimming)
		}
	}
}

func TestDistrictWallsAndFlight(t *testing.T) {
	w, err := NewWorld(910, 20)
	if err != nil {
		t.Fatal(err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(75)
	if err := w.AddPlayer(peer, "Walker", 0); err != nil {
		t.Fatal(err)
	}
	p := w.players[peer]
	for i, spot := range world.FastTravelSpots {
		if spot.ID != "fjord" {
			continue
		}
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActFastTravelBase + uint8(i)})
		for range 130 {
			w.ApplyInput(peer, protocol.Input{MoveZ: -1})
			w.Step()
		}
		if dz := p.z - spot.Z; dz < -22.1 || dz > -21.5 {
			t.Fatalf("expected to stop at the hall wall, z offset %.3f", dz)
		}
		w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActToggleFly})
		for range 46 {
			w.ApplyInput(peer, protocol.Input{Flags: protocol.InputFlagJump})
			w.Step()
		}
		for range 16 {
			w.ApplyInput(peer, protocol.Input{MoveZ: -1})
			w.Step()
		}
		if p.z >= spot.Z-24 || !p.flying {
			t.Fatalf("failed to fly over the hall at z=%.2f, y=%.2f", p.z, p.y)
		}
		return
	}
	t.Fatal("missing fjord")
}

func TestCanalCrossingOnFoot(t *testing.T) {
	w, err := NewWorld(912, 20)
	if err != nil {
		t.Fatal(err)
	}
	w.SetStartInHub(true)
	peer := netplay.PeerID(78)
	if err := w.AddPlayer(peer, "Walker", 0); err != nil {
		t.Fatal(err)
	}
	p := w.players[peer]
	p.x, p.z = -72, 190
	p.y = world.GroundHeight(w.terrain, p.x, p.z)
	for range 120 {
		w.ApplyInput(peer, protocol.Input{MoveX: 1})
		w.Step()
		if p.swimming || p.y < .24 {
			t.Fatalf("fell through deck at x=%.2f y=%.2f swimming=%v", p.x, p.y, p.swimming)
		}
		if p.x >= -58 {
			return
		}
	}
	t.Fatalf("blocked on bridge at x=%.2f", p.x)
}
