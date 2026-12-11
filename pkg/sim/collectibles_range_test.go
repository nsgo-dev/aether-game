package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func newCollectorWorld(t *testing.T, store progression.Store, roomID uint64) (*World, *playerState) {
	t.Helper()
	w := newSharedWorld(t, roomID, store, NewLiveOpsHub())
	if err := w.AddPlayer(1, "寻宝人", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[1]
	if w.zone != protocol.ZoneHub {
		t.Fatalf("collector starts in zone %d, want the hub", w.zone)
	}
	return w, p
}

// standAt places p at (x, z) on the terrain and runs one overworld step, the pass that auto-unlocks waypoints and collects Anemoculi.
func standAt(w *World, p *playerState, x, z, y float32) {
	p.x, p.z, p.y = x, z, y
	p.vy = 0
	w.stepOverworld(w.sortedPeerIDs(), 1/float32(DefaultTickRate))
}

func TestChestOpensOnlyWithinFiveMetresAndOnlyOnce(t *testing.T) {
	store := progression.NewMemoryStore()
	w, p := newCollectorWorld(t, store, 951)
	const idx = 3
	chest := world.Chests[idx]
	open := func() string {
		w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdOpenChest, Arg: idx})
		return w.dirtyProfiles[p.peerID]
	}

	p.x, p.z = chest.X+5.5, chest.Z
	gold := p.profile.Gold
	if notice := open(); p.profile.OpenedChests[chest.ID] || p.profile.Gold != gold || !strings.Contains(notice, "太远") {
		t.Fatalf("a chest 5.5 m away opened or gave no feedback (notice %q)", notice)
	}

	p.x, p.z = chest.X+4.5, chest.Z
	open()
	if !p.profile.OpenedChests[chest.ID] || p.profile.Gold != gold+chest.Gold {
		t.Fatalf("chest within 4.5 m: opened %v gold %d->%d (+%d expected)", p.profile.OpenedChests[chest.ID], gold, p.profile.Gold, chest.Gold)
	}
	gold = p.profile.Gold
	if notice := open(); p.profile.Gold != gold || !strings.Contains(notice, "已经开启") {
		t.Fatalf("a second open paid again or gave no feedback (notice %q)", notice)
	}

	w.RemovePlayer(1)
	w2, back := newCollectorWorld(t, store, 952)
	back.x, back.z = chest.X, chest.Z
	gold = back.profile.Gold
	w2.ApplyCommand(back.peerID, protocol.Command{Kind: protocol.CmdOpenChest, Arg: idx})
	if !back.profile.OpenedChests[chest.ID] || back.profile.Gold != gold {
		t.Fatal("an opened chest must stay opened after logout and never pay twice")
	}
}

func TestWaypointUnlocksOnlyWithinFiveMetres(t *testing.T) {
	store := progression.NewMemoryStore()
	w, p := newCollectorWorld(t, store, 953)
	idx := -1
	for i, wp := range world.Waypoints {
		if !wp.DefaultUnlocked {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("no locked waypoint in the world")
	}
	wp := world.Waypoints[idx]
	ground := world.GroundHeight(w.terrain, wp.X, wp.Z)

	standAt(w, p, wp.X+5.4, wp.Z, ground)
	if p.profile.UnlockedWaypoints[wp.ID] {
		t.Fatalf("%s unlocked from 5.4 m", wp.Name)
	}
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: uint8(idx)})
	if notice := w.dirtyProfiles[p.peerID]; notice != "Waypoint not yet unlocked" {
		t.Fatalf("teleport to a locked waypoint: notice %q", notice)
	}

	standAt(w, p, wp.X+4.6, wp.Z, ground)
	if !p.profile.UnlockedWaypoints[wp.ID] {
		t.Fatalf("%s not unlocked from 4.6 m", wp.Name)
	}

	w.RemovePlayer(1)
	_, back := newCollectorWorld(t, store, 954)
	if !back.profile.UnlockedWaypoints[wp.ID] {
		t.Fatal("an unlocked waypoint must persist across logout")
	}
}

func TestAnemoculusCollectsOnlyWhenTouchedAndPersists(t *testing.T) {
	store := progression.NewMemoryStore()
	w, p := newCollectorWorld(t, store, 955)
	const idx = 0
	oc := world.Oculi[idx]
	ocY := world.GroundHeight(w.terrain, oc.X, oc.Z) + oc.Y
	baseStamina := p.maxStamina()

	// Right below it but horizontally 3.8 m away: out of reach.
	standAt(w, p, oc.X+3.8, oc.Z, ocY-1)
	if p.profile.CollectedOculi[oc.ID] {
		t.Fatal("Anemoculus collected from 3.8 m away")
	}
	// Horizontally on it but gliding 6 m above: out of reach.
	standAt(w, p, oc.X, oc.Z, ocY+5)
	if p.profile.CollectedOculi[oc.ID] {
		t.Fatal("Anemoculus collected from 6 m above")
	}
	standAt(w, p, oc.X+3.0, oc.Z, ocY-1)
	if !p.profile.CollectedOculi[oc.ID] {
		t.Fatal("Anemoculus not collected when touched")
	}
	if p.maxStamina() <= baseStamina {
		t.Fatalf("max stamina %.0f did not grow from %.0f", p.maxStamina(), baseStamina)
	}
	grown := p.maxStamina()
	standAt(w, p, oc.X, oc.Z, ocY-1)
	if p.maxStamina() != grown {
		t.Fatal("touching a collected Anemoculus again must not grant more stamina")
	}

	w.RemovePlayer(1)
	_, back := newCollectorWorld(t, store, 956)
	if !back.profile.CollectedOculi[oc.ID] || back.maxStamina() != grown {
		t.Fatalf("collected Anemoculus lost after logout (max stamina %.0f, want %.0f)", back.maxStamina(), grown)
	}
}
