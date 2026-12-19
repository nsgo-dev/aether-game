package sim

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// wingRunTickCap bounds one scripted wing run: ten minutes of game time at the default tick rate.
const wingRunTickCap = 10 * 60 * DefaultTickRate

const scriptedPeer = netplay.PeerID(1)

// wingRunResult is how a scripted wing run ended.
type wingRunResult struct {
	victory      bool
	packsCleared int
	bossesDown   int
	packs        int
	bosses       int
	ticks        int
	companions   int
}

// newWingRunWorld seats one human arcanist in room seed, fills the rest of a 5-player party (1 tank, 1 healer, 3 damage) with AI companions and enters wing at Normal.
func newWingRunWorld(t *testing.T, seed uint64, wing uint8) *World {
	t.Helper()
	w, err := NewWorld(seed, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(true)
	if err := w.AddPlayer(scriptedPeer, "旅者", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.difficulty = data.DiffNormal
	w.forceFiveMan = true
	w.zone = protocol.ZoneHub
	if !w.enterDungeon(wing) {
		t.Fatalf("enterDungeon(%d) refused", wing)
	}
	if w.wingRoute() == nil {
		t.Fatalf("wing %d did not start its route", wing)
	}
	return w
}

// scriptedInput is the one human player's script: focus the first living trash add while the boss is sealed, else the boss; keep about 10 m away; step out of a boss telegraph aimed at them; and alternate the two damage spells.
func scriptedInput(w *World, tick int) protocol.Input {
	p := w.players[scriptedPeer]
	in := protocol.Input{TargetID: BossEntityID}
	fx, fz := w.boss.x, w.boss.z
	if w.bossSealed() {
		focus, _ := w.botTrashFocus(nil)
		if focus == nil {
			return protocol.Input{}
		}
		in.TargetID = focus.entityID
		fx, fz = focus.x, focus.z
	}
	dx, dz := fx-p.x, fz-p.z
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	dodge := w.boss.castKind == bossCastSolarNova && w.boss.castTotal > 0 && w.boss.castMech != nil &&
		math.Hypot(float64(p.x-w.boss.telegraphX), float64(p.z-w.boss.telegraphZ)) < w.boss.castMech.Radius+0.9
	switch {
	case dodge:
		in.MoveX, in.MoveZ = p.x-w.boss.telegraphX, p.z-w.boss.telegraphZ
		if in.MoveX == 0 && in.MoveZ == 0 {
			in.MoveX = 1
		}
	case dist > 12:
		in.MoveX, in.MoveZ = dx, dz
	case dist < 6:
		in.MoveX, in.MoveZ = -dx, -dz
	}
	// Match the client's unit movement stick even when a target is many meters away.
	if length := float32(math.Hypot(float64(in.MoveX), float64(in.MoveZ))); length > 1 {
		in.MoveX, in.MoveZ = in.MoveX/length, in.MoveZ/length
	}
	if !dodge && tick%15 == 0 {
		in.CastSlot = uint8(tick/15%2 + 1)
	}
	return in
}

// runScriptedWing plays one wing run to victory or the tick cap.
func runScriptedWing(t *testing.T, seed uint64, wing uint8) wingRunResult {
	t.Helper()
	w := newWingRunWorld(t, seed, wing)
	return playScriptedWing(w)
}

func playScriptedWing(w *World) wingRunResult {
	route := w.wingRoute()
	res := wingRunResult{packs: route.PackCount(), bosses: route.BossCount()}
	for _, p := range w.players {
		if p.isBot {
			res.companions++
		}
	}
	for tick := range wingRunTickCap {
		w.ApplyInput(scriptedPeer, scriptedInput(w, tick))
		w.Step()
		res.ticks = tick + 1
		if w.encounterState == protocol.EncounterVictory {
			res.victory = true
			break
		}
	}
	res.packsCleared = w.wing.packsCleared
	res.bossesDown = w.wing.bossesDown
	return res
}

// TestEveryNormalWingClearsWithAIParty clears each 5-player wing at Normal with one scripted player and an AI-filled party, and asserts the run went through every trash pack and every boss died.
func TestEveryNormalWingClearsWithAIParty(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	for wing := uint8(0); wing < data.FivePlayerWingCount; wing++ {
		enc := b.EncounterByIndex(wing)
		t.Run(enc.ID, func(t *testing.T) {
			t.Parallel()
			w := newWingRunWorld(t, 7001+uint64(wing), wing)
			res := playScriptedWing(w)
			if res.companions != 4 {
				t.Fatalf("party has %d AI companions, want 4 filling tank, healer and two damage seats", res.companions)
			}
			if !res.victory {
				t.Fatalf("wing not cleared in %d ticks: %+v", res.ticks, res)
			}
			if res.packsCleared != res.packs || res.bossesDown != res.bosses {
				t.Fatalf("victory without the full route: %d/%d packs, %d/%d bosses", res.packsCleared, res.packs, res.bossesDown, res.bosses)
			}
			if res.packs < data.MinWingPacks || res.bosses < data.MinWingBosses {
				t.Fatalf("route has %d packs and %d bosses, want at least %d and %d", res.packs, res.bosses, data.MinWingPacks, data.MinWingBosses)
			}
			// Read the server's actual reward message through the client wire codec, then leave without paying out again.
			update := w.DrainProfileUpdates()[scriptedPeer]
			paid, err := protocol.DecodeProfile(protocol.EncodeProfile(update))
			if err != nil || paid.LastClear == nil {
				t.Fatalf("missing clear on the wire: %v", err)
			}
			clear := paid.LastClear
			if clear.Wing != wing || clear.Difficulty != data.DiffNormal || clear.GoldGained == 0 || clear.XPGained == 0 || len(clear.Drops) == 0 || paid.WingClears[wing][data.DiffNormal] != 1 {
				t.Fatalf("incomplete settlement for wing %d: %+v, clears=%v", wing, clear, paid.WingClears)
			}
			w.ApplyCommand(scriptedPeer, protocol.Command{Kind: protocol.CmdReturnHub})
			back := w.DrainProfileUpdates()[scriptedPeer]
			if w.zone != protocol.ZoneHub || back.LastClear != nil || back.Gold != paid.Gold || back.WingClears != paid.WingClears {
				t.Fatalf("wing %d exit: zone=%d clear=%v gold=%d -> %d clears=%v -> %v notice=%q", wing, w.zone, back.LastClear != nil, paid.Gold, back.Gold, paid.WingClears, back.WingClears, back.LastNotice)
			}
		})
	}
}

// TestAIPartyClearsNormalWingsAcrossSeeds runs 20 seeded rooms per Normal wing (an AI party plus one scripted player) and asserts at least 19 of them clear the whole route.
func TestAIPartyClearsNormalWingsAcrossSeeds(t *testing.T) {
	if testing.Short() {
		t.Skip("20 full wing runs per wing")
	}
	const runs, need = 20, 19
	for wing := uint8(0); wing < data.FivePlayerWingCount; wing++ {
		t.Run(fmt.Sprintf("wing%d", wing), func(t *testing.T) {
			t.Parallel()
			var cleared atomic.Int32
			t.Run("seeds", func(t *testing.T) {
				for i := range runs {
					seed := 90_000 + uint64(wing)*1000 + uint64(i)
					t.Run(fmt.Sprint(seed), func(t *testing.T) {
						t.Parallel()
						res := runScriptedWing(t, seed, wing)
						if res.victory && res.packsCleared == res.packs && res.bossesDown == res.bosses {
							cleared.Add(1)
						} else {
							t.Logf("seed %d did not clear: %+v", seed, res)
						}
					})
				}
			})
			if got := cleared.Load(); got < need {
				t.Fatalf("wing %d cleared %d/%d seeded runs, want >= %d", wing, got, runs, need)
			}
		})
	}
}

// Companions never take loot: every reward of a cleared wing goes to the human, none to an AI companion.
func TestCompanionsTakeNoLoot(t *testing.T) {
	w := newWingRunWorld(t, 7100, 0)
	var botLoot, humanLoot int
	for tick := range wingRunTickCap {
		w.ApplyInput(scriptedPeer, scriptedInput(w, tick))
		w.Step()
		for _, ev := range w.Snapshot().Events {
			if ev.Kind != protocol.EventLootDrop {
				continue
			}
			if p := w.players[netplay.PeerID(ev.SourcePeer)]; p != nil && p.isBot {
				botLoot++
			} else if netplay.PeerID(ev.SourcePeer) == scriptedPeer {
				humanLoot++
			}
		}
		if w.encounterState == protocol.EncounterVictory {
			break
		}
	}
	if w.encounterState != protocol.EncounterVictory {
		t.Fatal("wing not cleared")
	}
	if botLoot != 0 {
		t.Fatalf("AI companions got %d loot events", botLoot)
	}
	if humanLoot == 0 {
		t.Fatal("the human got no loot from a full wing clear")
	}
	for _, p := range w.players {
		if p.isBot && p.profile != nil && p.profile.Bag.Count("aether-shard") > 0 {
			t.Fatalf("companion %s holds loot", p.name)
		}
	}
}

// AI companions are disabled for raids and Mythic Ascent: a solo player enters alone.
func TestCompanionsDisabledForRaidsAndAscent(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	cases := []struct {
		name string
		wing uint8
		diff uint8
	}{
		{"normal-wing", 0, data.DiffNormal},
		{"mythic-plus-wing", 0, data.DiffAscent},
		{"raid", data.FivePlayerWingCount, data.DiffNormal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, err := NewWorld(7200, DefaultTickRate)
			if err != nil {
				t.Fatalf("NewWorld: %v", err)
			}
			w.SetFillBots(true)
			if err := w.AddPlayer(scriptedPeer, "旅者", 2); err != nil {
				t.Fatalf("AddPlayer: %v", err)
			}
			// A recruited AI companion in the party stays behind where companions are disabled, and the leader is told why.
			if _, err := w.players[scriptedPeer].profile.RecruitPartyCompanion(0); err != nil {
				t.Fatalf("RecruitPartyCompanion: %v", err)
			}
			w.zone = protocol.ZoneDungeon
			w.encounterIdx = c.wing
			w.difficulty = c.diff
			_ = w.resetEncounter()
			w.syncBots()
			bots := 0
			for _, p := range w.players {
				if p.isBot {
					bots++
				}
			}
			disabled := b.EncounterByIndex(c.wing).IsRaid || c.diff == data.DiffAscent
			if disabled && bots != 0 {
				t.Fatalf("%d companions seated where they are disabled", bots)
			}
			if disabled && !strings.Contains(w.dirtyProfiles[scriptedPeer], "AI 同伴不参与") {
				t.Fatalf("leader not told why companions stayed behind: %q", w.dirtyProfiles[scriptedPeer])
			}
			if !disabled && bots == 0 {
				t.Fatal("no companions filled a Normal wing")
			}
		})
	}
}

// While a trash pack seals the boss, a player whose target is the boss (or nothing valid) is pointed at the nearest living pack add, so attacks are not absorbed by the seal; on a boss stage the boss is the target again.
func TestSealedBossTargetFallsBackToNearestPackAdd(t *testing.T) {
	w := newWingRunWorld(t, 77, 0)
	if !w.bossSealed() {
		t.Fatal("a wing run opens on a sealed trash stage")
	}
	w.ApplyInput(scriptedPeer, protocol.Input{TargetID: BossEntityID})
	w.Step()
	p := w.players[scriptedPeer]
	if p.targetID == BossEntityID {
		t.Fatal("the sealed boss must not stay the player's target")
	}
	nearest := w.sealedTargetFallback(p)
	if p.targetID != nearest || w.wingAdd(p.targetID) == nil {
		t.Fatalf("target = %d, want the nearest living pack add %d", p.targetID, nearest)
	}

	w.skipWingToFinalBoss()
	if w.bossSealed() {
		t.Fatal("the final boss stage is not sealed")
	}
	w.ApplyInput(scriptedPeer, protocol.Input{TargetID: BossEntityID})
	w.Step()
	if p.targetID != BossEntityID {
		t.Fatalf("with no pack left the boss is the target again, got %d", p.targetID)
	}
}
