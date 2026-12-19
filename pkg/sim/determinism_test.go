package sim

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Determinism harness: two Worlds built from the same seed (the room ID, which seeds w.rollState and every derived roll) and the same injected clock replay one scripted input log for 10,000 ticks across the open world, a PvP duel and a dungeon, and every tick's encoded snapshot must be byte-identical.

const (
	detSeed         uint64 = 0x5eed_a37e
	detTicks               = 10_000
	detWalkOutTicks        = 120
	detRestTicks           = 1_200 // long enough to respawn after an open-world death and drop combat
	detDuelTick            = 3_400 // open world until here
	detDungeonTick         = 6_700 // duel from detDuelTick, dungeon from here
	detPeerMage            = netplay.PeerID(1)
	detPeerBlade           = netplay.PeerID(2)
)

// detEvent is one entry of the scripted input log, applied before the Step of its tick.
type detEvent struct {
	tick  int
	peer  netplay.PeerID
	input *protocol.Input
	cmd   *protocol.Command
	chat  string
	place *[2]float32 // teleports the peer to (x, z) through the server's own teleport path
}

// detDuelSpot is where the duelists are placed before the duel: outside the Sanctuary Town safe plaza (duels are refused inside it) and beyond the aggro range of the nearest wild camps, matching the duel spot of the social and PvP rule tests.
var detDuelSpot = map[netplay.PeerID][2]float32{detPeerMage: {0, -30}, detPeerBlade: {2, -30}}

// detInputLog builds the scripted log: wandering, jumping, dashing, potions, tab-targeting and all six skill slots in the open world; a consented duel with both players casting at each other; then the leader opens the first dungeon wing and both fight the boss.
func detInputLog() []detEvent {
	var log []detEvent
	seq := map[netplay.PeerID]uint32{}
	add := func(tick int, peer netplay.PeerID, in protocol.Input) {
		seq[peer]++
		in.Seq = seq[peer]
		log = append(log, detEvent{tick: tick, peer: peer, input: &in})
	}
	for tick := range detTicks {
		for _, peer := range []netplay.PeerID{detPeerMage, detPeerBlade} {
			phase := float64(tick)/25 + float64(peer)
			var in protocol.Input
			switch {
			case tick < detWalkOutTicks:
				// Leave the plaza southwards, away from the Spire Portal north of it.
				in.MoveZ = 1
			case tick >= detDuelTick-detRestTicks && tick < detDuelTick:
				// Rest before the duel: drink a potion and leave combat (respawning first after an open-world death) so both may duel; the waypoint teleport below brings them together and the placement at detDuelSpot then moves them out of the safe plaza.
				if tick == detDuelTick-detRestTicks {
					in.Flags |= protocol.InputFlagUseHP
				}
			case tick < detDuelTick:
				// Open world: walk a short closed loop (one turn every ~5 s) and act on a staggered cadence.
				in.MoveX = float32(0.6 * math.Sin(phase))
				in.MoveZ = float32(0.6 * math.Cos(phase))
				in.Yaw = float32(math.Mod(phase, 2*math.Pi))
				if tick%45 == int(peer)*7 {
					in.CastSlot = uint8((tick/45)%6 + 1)
				}
				if tick%97 == 0 {
					in.Flags |= protocol.InputFlagJump
				}
				if tick%211 == int(peer) {
					in.Flags |= protocol.InputFlagDash
				}
				if tick%30 == 3 {
					in.Flags |= protocol.InputFlagTabTarget
				}
				if tick%1500 == 700 {
					in.Flags |= protocol.InputFlagUseHP
				}
			case tick < detDungeonTick:
				// Duel: face and target the opponent, cast every slot in turn.
				other := detPeerBlade
				if peer == detPeerBlade {
					other = detPeerMage
				}
				in.TargetID = uint32(other)
				if tick%20 == int(peer)*5 {
					in.CastSlot = uint8((tick/20)%6 + 1)
				}
				if tick%120 == 60 {
					in.MoveX = 0.4
				}
			default:
				// Dungeon: target the boss, close in, cast, dodge now and then.
				in.TargetID = BossEntityID
				in.MoveZ = 0.6
				if tick%25 == int(peer)*4 {
					in.CastSlot = uint8((tick/25)%6 + 1)
				}
				if tick%173 == 0 {
					in.Flags |= protocol.InputFlagDash
				}
			}
			add(tick, peer, in)
		}
		switch tick {
		case detDuelTick - detRestTicks:
			// An open-world death waits for a spirit release (or the 60 s auto-release), so release right away; then rest inside the Sanctuary Town safe plaza, because a duelist resting next to a camp would be attacked for the whole rest and never leave combat.
			for _, peer := range []netplay.PeerID{detPeerMage, detPeerBlade} {
				log = append(log, detEvent{tick: tick, peer: peer, cmd: &protocol.Command{Kind: protocol.CmdCombatAction, Arg: protocol.CombatActRelease}})
				spot := [2]float32{float32(peer) * 2, -6}
				log = append(log, detEvent{tick: tick, peer: peer, place: &spot})
			}
		case detDuelTick - 90:
			for _, peer := range []netplay.PeerID{detPeerMage, detPeerBlade} {
				log = append(log, detEvent{tick: tick, peer: peer, cmd: &protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: 0}})
			}
		case detDuelTick - 30:
			for _, peer := range []netplay.PeerID{detPeerMage, detPeerBlade} {
				spot := detDuelSpot[peer]
				log = append(log, detEvent{tick: tick, peer: peer, place: &spot})
			}
		case detDuelTick:
			log = append(log, detEvent{tick: tick, peer: detPeerMage, chat: "/duel Bravo"})
		case detDuelTick + 1:
			log = append(log, detEvent{tick: tick, peer: detPeerBlade, cmd: &protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActDuelAccept}})
		case detDungeonTick:
			log = append(log, detEvent{tick: tick, peer: detPeerMage, cmd: &protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}})
		}
	}
	return log
}

// detCoverage records that a run really visited every mode it claims to cover.
type detCoverage struct {
	hubTicks, duelTicks, dungeonTicks int
	duelDamage, bossDamage            bool
	wildMobsSeen                      bool
	duelEndTick                       int
	notes                             []string // chat replies and the pre-duel state, printed with the coverage to explain a mode that was not reached
}

// runDeterminism builds a fresh World from detSeed, replays log and returns every tick's encoded snapshot.
func runDeterminism(t *testing.T, log []detEvent) ([][]byte, detCoverage) {
	t.Helper()
	base := time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC)
	// The social hub refreshes leaderboards on its own goroutine and reads the clock there, so the clock's tick is atomic.
	var clockTick atomic.Int64
	clock := func() time.Time { return base.Add(time.Duration(clockTick.Load()) * time.Second / DefaultTickRate) }
	tick := 0

	hub := NewLiveOpsHub()
	hub.SetClock(clock)
	hub.Social().SetClock(clock)
	w, err := NewWorld(detSeed, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetClock(clock)
	w.SetLiveOpsHub(hub)
	w.SetStartInHub(true)
	w.SetFillBots(true)
	if err := w.AddPlayer(detPeerMage, "Alpha", 2); err != nil {
		t.Fatalf("AddPlayer mage: %v", err)
	}
	if err := w.AddPlayer(detPeerBlade, "Bravo", 0); err != nil {
		t.Fatalf("AddPlayer vanguard: %v", err)
	}

	var cov detCoverage
	snaps := make([][]byte, 0, detTicks)
	next := 0
	var bossMax int32
	for tick = 0; tick < detTicks; tick++ {
		clockTick.Store(int64(tick))
		for ; next < len(log) && log[next].tick == tick; next++ {
			ev := log[next]
			switch {
			case ev.input != nil:
				w.ApplyInput(ev.peer, *ev.input)
			case ev.cmd != nil:
				w.ApplyCommand(ev.peer, *ev.cmd)
			case ev.place != nil:
				w.teleportPlayer(w.players[ev.peer], ev.place[0], ev.place[1], "切磋场地")
			case ev.chat != "":
				if reply, ok := w.HandleChat(ev.peer, protocol.ChatMessage{Text: ev.chat}); ok {
					cov.notes = append(cov.notes, reply.Text)
				}
			}
		}
		w.Step()
		if tick == detDuelTick-1 {
			for _, id := range []netplay.PeerID{detPeerMage, detPeerBlade} {
				q := w.players[id]
				cov.notes = append(cov.notes, fmt.Sprintf("pre-duel %s hp=%.0f/%.0f combat=%d respawn=%d at (%.1f,%.1f)", q.name, q.sheet.Value("health"), q.maxHealth, q.combatTicks, q.respawnTicks, q.x, q.z))
			}
		}
		snap := w.Snapshot()
		snaps = append(snaps, protocol.EncodeSnapshot(snap))

		switch snap.Zone {
		case protocol.ZoneHub:
			cov.hubTicks++
			if len(snap.Adds) > 0 {
				cov.wildMobsSeen = true
			}
		case protocol.ZoneDungeon:
			cov.dungeonTicks++
			if snap.Boss.MaxHP > 0 {
				bossMax = max(bossMax, snap.Boss.MaxHP)
				if snap.Boss.HP < bossMax {
					cov.bossDamage = true
				}
			}
			// A wing run opens on trash packs with the boss sealed, so damage to the pack counts as the encounter taking damage.
			for _, a := range snap.Adds {
				if a.HP < a.MaxHP {
					cov.bossDamage = true
				}
			}
		}
		if p := w.players[detPeerMage]; p != nil && p.soc.fight == nil && cov.duelTicks > 0 && cov.duelEndTick == 0 {
			cov.duelEndTick = tick
		}
		if p := w.players[detPeerMage]; p != nil && p.soc.fight != nil {
			cov.duelTicks++
			for _, id := range []netplay.PeerID{detPeerMage, detPeerBlade} {
				if q := w.players[id]; q != nil && q.sheet.Value("health") < q.maxHealth {
					cov.duelDamage = true
				}
			}
		}
	}
	if next != len(log) {
		t.Fatalf("input log not fully replayed: %d of %d events", next, len(log))
	}
	return snaps, cov
}

func TestSimDeterminismAcrossRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("10,000-tick determinism replay runs in the full suite")
	}
	log := detInputLog()
	first, cov := runDeterminism(t, log)
	second, cov2 := runDeterminism(t, log)

	if len(first) != detTicks || len(second) != detTicks {
		t.Fatalf("expected %d snapshots per run, got %d and %d", detTicks, len(first), len(second))
	}
	for i := range first {
		if bytes.Equal(first[i], second[i]) {
			continue
		}
		a, errA := protocol.DecodeSnapshot(first[i])
		b, errB := protocol.DecodeSnapshot(second[i])
		if errA != nil || errB != nil {
			t.Fatalf("tick %d: snapshots differ and do not decode (%v, %v)", i, errA, errB)
		}
		t.Logf("run 1 events at tick %d: %+v", i, a.Events)
		t.Logf("run 2 events at tick %d: %+v", i, b.Events)
		t.Fatalf("tick %d (of %d): snapshots differ at %s", i, detTicks, firstDifference(reflect.ValueOf(a), reflect.ValueOf(b), "Snapshot"))
	}
	if !reflect.DeepEqual(cov, cov2) {
		t.Fatalf("coverage differs between runs: %+v vs %+v", cov, cov2)
	}

	t.Logf("coverage: %+v", cov)
	if cov.hubTicks < detDuelTick/2 || !cov.wildMobsSeen {
		t.Errorf("open-world phase not covered: %+v", cov)
	}
	if cov.duelTicks < 60 || !cov.duelDamage || cov.duelEndTick == 0 || cov.duelEndTick >= detDungeonTick {
		t.Errorf("PvP duel not covered: %+v", cov)
	}
	if cov.dungeonTicks < (detTicks-detDungeonTick)/2 || !cov.bossDamage {
		t.Errorf("dungeon phase not covered: %+v", cov)
	}
}

// firstDifference returns the path and values of the first field where a and b differ.
func firstDifference(a, b reflect.Value, path string) string {
	if a.Kind() != b.Kind() {
		return fmt.Sprintf("%s: kind %s vs %s", path, a.Kind(), b.Kind())
	}
	switch a.Kind() {
	case reflect.Struct:
		for i := range a.NumField() {
			f := a.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			if !reflect.DeepEqual(a.Field(i).Interface(), b.Field(i).Interface()) {
				return firstDifference(a.Field(i), b.Field(i), path+"."+f.Name)
			}
		}
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: len %d vs %d", path, a.Len(), b.Len())
		}
		for i := range a.Len() {
			if !reflect.DeepEqual(a.Index(i).Interface(), b.Index(i).Interface()) {
				return firstDifference(a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i))
			}
		}
	case reflect.Pointer, reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return fmt.Sprintf("%s: nil=%v vs nil=%v", path, a.IsNil(), b.IsNil())
		}
		return firstDifference(a.Elem(), b.Elem(), path)
	case reflect.Map:
		return fmt.Sprintf("%s: %v vs %v", path, a.Interface(), b.Interface())
	}
	if a.CanInterface() {
		return fmt.Sprintf("%s: %v vs %v", path, a.Interface(), b.Interface())
	}
	return path
}

func TestFirstDifferenceNamesTheField(t *testing.T) {
	a := protocol.Snapshot{Tick: 7, Players: []protocol.PlayerSnapshot{{PeerID: 1, X: 1}}}
	b := protocol.Snapshot{Tick: 7, Players: []protocol.PlayerSnapshot{{PeerID: 1, X: 2}}}
	if got := firstDifference(reflect.ValueOf(a), reflect.ValueOf(b), "Snapshot"); got != "Snapshot.Players[0].X: 1 vs 2" {
		t.Fatalf("firstDifference = %q", got)
	}
}
