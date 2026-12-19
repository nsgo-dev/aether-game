package sim

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func newPvPRulesWorld(t *testing.T, roomID uint64) (*World, *playerState) {
	t.Helper()
	w := newSharedWorld(t, roomID, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "Solo", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[1]
	w.teleportPlayer(p, 200, 200, "test")
	return w, p
}

// A practice match must not work as a free revive: a dead player is refused and stays dead.
func TestPracticeMatchRefusedWhileDead(t *testing.T) {
	w, p := newPvPRulesWorld(t, 880)
	_ = p.sheet.SetBase("health", 0)
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActArenaPractice})
	if p.soc.fight != nil {
		t.Fatal("a dead player must not start a practice match")
	}
	if hp := p.sheet.Value("health"); hp > 0 {
		t.Fatalf("refused practice must not revive the player, health = %v", hp)
	}
}

// A practice match must not work as a free full heal in the middle of a fight.
func TestPracticeMatchRefusedWhileInCombatAtLowHealth(t *testing.T) {
	w, p := newPvPRulesWorld(t, 881)
	low := p.maxHealth * 0.05
	_ = p.sheet.SetBase("health", low)
	w.markInCombat(p)
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActArenaPractice})
	if p.soc.fight != nil {
		t.Fatal("a player in combat must not start a practice match")
	}
	if hp := p.sheet.Value("health"); hp > low+1 {
		t.Fatalf("refused practice must not heal the player: %v -> %v", low, hp)
	}
}

// A practice player who dies in the fight stays dead (graveyard respawn) instead of being raised to 30% where they fell.
func TestPracticePlayerKilledIsNotRevivedByFightEnd(t *testing.T) {
	w, p := newPvPRulesWorld(t, 882)
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActArenaPractice})
	if p.soc.fight == nil {
		t.Fatal("practice match must start")
	}
	_ = p.sheet.SetBase("health", 0)
	w.stepPvPFights()
	if p.soc.fight != nil {
		t.Fatal("the practice fight must end when its player falls")
	}
	if hp := p.sheet.Value("health"); hp > 0 {
		t.Fatalf("a dead practice player must not be revived by the fight end, health = %v", hp)
	}
}

// A practice bot that falls stays down while the rest of the match is fought.
func TestPracticeBotDoesNotRespawn(t *testing.T) {
	w, p := newPvPRulesWorld(t, 883)
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActBGPractice})
	if p.soc.fight == nil || len(p.soc.fight.bots) != 2 {
		t.Fatal("BG practice must spawn two bots")
	}
	first := w.findAliveWildMob(p.soc.fight.bots[0])
	second := w.findAliveWildMob(p.soc.fight.bots[1])
	_ = first.sheet.SetBase("health", 0)
	// Keep the player and the second bot alive past the normal wild respawn delay.
	for range int(wildMobRespawnSec+5) * max(1, w.tickRate) {
		_ = p.sheet.SetBase("health", p.maxHealth)
		_ = second.sheet.SetBase("health", second.camp.MaxHP)
		w.Step()
	}
	if p.soc.fight == nil {
		t.Fatal("the match must still run while one bot is alive")
	}
	if w.findAliveWildMob(first.entityID) != nil {
		t.Fatal("a defeated practice bot must not respawn during its match")
	}
}

// Leaving a rated arena fight (disconnect or room transfer) records the loss for the leaver.
func TestArenaLeaverTakesTheLoss(t *testing.T) {
	w := newSharedWorld(t, 884, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "Stayer", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.AddPlayer(2, "Quitter", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	stayer, quitter := w.players[1], w.players[2]
	quitter.profile.EnsureRealmInitialized()
	rating, losses := quitter.profile.Realm.ArenaRating, quitter.profile.Realm.ArenaLosses
	w.startPvPFight(progression.PvPArena, 0, [2][]*playerState{{stayer}, {quitter}})
	w.RemovePlayer(2)
	if quitter.profile.Realm.ArenaRating >= rating || quitter.profile.Realm.ArenaLosses != losses+1 {
		t.Fatalf("the leaver must take the loss: rating %d->%d losses %d->%d", rating, quitter.profile.Realm.ArenaRating, losses, quitter.profile.Realm.ArenaLosses)
	}
	if stayer.soc.fight != nil {
		t.Fatal("the fight must end for the remaining player")
	}
}

// A tick-driven duel next to the starter mobs: the auto-picked nearby mob must not steal the target, and a cast-time spell (Arcane Bolt, 450ms) must land on the opponent when it completes in Step.
func TestDuelCastTimeSpellLandsNextToStarterMobs(t *testing.T) {
	w := newSharedWorld(t, 890, progression.NewMemoryStore(), NewLiveOpsHub())
	w.SetFillBots(false)
	if err := w.AddPlayer(1, "Mage", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	if err := w.AddPlayer(2, "Rival", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	mage, rival := w.players[1], w.players[2]
	// Duels are never fought inside Sanctuary Town: stand just outside it, next to the eastern starter slime.
	w.teleportPlayer(mage, 20, -2, "test")
	w.teleportPlayer(rival, mage.x+5, mage.z, "test")
	w.Step()
	if w.findAliveWildMob(mage.targetID) == nil || !mage.targetAuto {
		t.Fatalf("precondition: the mage should auto-target a nearby starter mob, target=%d", mage.targetID)
	}

	w.HandleChat(1, protocol.ChatMessage{Text: "/duel Rival"})
	w.ApplyCommand(2, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActDuelAccept})
	if mage.soc.fight == nil {
		t.Fatal("the duel should start")
	}
	minHP := rival.sheet.Value("health")
	for range 4 * DefaultTickRate {
		w.ApplyInput(1, protocol.Input{CastSlot: 1})
		w.Step()
		minHP = min(minHP, rival.sheet.Value("health"))
		if minHP < rival.maxHealth && mage.soc.fight != nil && mage.targetID != uint32(rival.peerID) {
			t.Fatalf("the opponent target was overwritten during the duel: target=%d", mage.targetID)
		}
	}
	if minHP >= rival.maxHealth {
		t.Fatalf("Arcane Bolt never hit the duel opponent (target=%d)", mage.targetID)
	}
}

// newArenaWorld puts n players with the given arena ratings in one hub room outside town, on a hub clock the test controls.
func newArenaWorld(t *testing.T, roomID uint64, store progression.Store, ratings ...uint16) (*World, []*playerState, *time.Time) {
	t.Helper()
	w := newSharedWorld(t, roomID, store, NewLiveOpsHub())
	clk := time.Date(2026, time.June, 10, 12, 0, 0, 0, time.UTC)
	w.social().SetClock(func() time.Time { return clk })
	w.SetClock(func() time.Time { return clk })
	ps := make([]*playerState, len(ratings))
	for i, r := range ratings {
		if err := w.AddPlayer(netplay.PeerID(i+1), fmt.Sprintf("斗士%d", i+1), uint8(i%3)); err != nil {
			t.Fatalf("AddPlayer: %v", err)
		}
		ps[i] = w.players[netplay.PeerID(i+1)]
		ps[i].profile.EnsurePvPSeason(clk)
		ps[i].profile.Realm.ArenaRating = r
		w.teleportPlayer(ps[i], 200+2*float32(i), 200, "test")
	}
	return w, ps, &clk
}

func queue2v2(w *World, ps []*playerState) {
	for _, p := range ps {
		w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActArena2v2Queue})
	}
}

func TestRated2v2QueueMatchesWithinAWideningRatingWindow(t *testing.T) {
	w, ps, clk := newArenaWorld(t, 890, progression.NewMemoryStore(), 1200, 1210, 1220, 1700)
	hub := w.social()
	queue2v2(w, ps)
	for _, p := range ps {
		if q, _, _ := hub.PvPQueueStatus(p.name); q != protocol.PvPQueueArena2v2 {
			t.Fatalf("%s queue %d, want the 2v2 arena queue", p.name, q)
		}
	}
	// A 500 rating spread is outside the 150 starting window and still outside the 450 window after 60 s.
	for _, wait := range []time.Duration{0, 60 * time.Second} {
		*clk = clk.Add(wait)
		hub.StepPvP()
		if hub.InPvPMatch(ps[0].name) || hub.InPvPMatch(ps[3].name) {
			t.Fatalf("a 500 rating spread matched after %v", wait)
		}
	}
	// After 70 s every member accepts a 500 spread.
	*clk = clk.Add(10 * time.Second)
	hub.StepPvP()
	_, kind, teams, ready := hub.PvPMatchFor(w, ps[0].name)
	if !ready || kind != progression.PvPArena2v2 || len(teams[0]) != 2 || len(teams[1]) != 2 {
		t.Fatalf("2v2 match: ready %v kind %d teams %v", ready, kind, teams)
	}
	// Balanced teams: the lowest and the highest rating play together against the middle two.
	if !slices.Contains(teams[0], ps[0].name) || !slices.Contains(teams[0], ps[3].name) {
		t.Fatalf("unbalanced teams %v", teams)
	}

	// Close ratings match at once.
	w2, ps2, _ := newArenaWorld(t, 891, progression.NewMemoryStore(), 1500, 1540, 1580, 1640)
	queue2v2(w2, ps2)
	w2.social().StepPvP()
	for _, p := range ps2 {
		if !w2.social().InPvPMatch(p.name) {
			t.Fatalf("%s not matched inside a 140 spread", p.name)
		}
	}
}

func TestDodgingAFoundRatedMatchCostsRatingAndCancelsIt(t *testing.T) {
	w, ps, _ := newArenaWorld(t, 892, progression.NewMemoryStore(), 1300, 1300, 1300, 1300)
	hub := w.social()
	queue2v2(w, ps)
	hub.StepPvP()
	if !hub.InPvPMatch(ps[0].name) {
		t.Fatal("equal ratings did not match")
	}
	want := 1300 + progression.EloDelta(1300, 1300, false)
	w.ApplyCommand(ps[0].peerID, protocol.Command{Kind: protocol.CmdRealmAction, Arg: protocol.RealmActPvPLeaveQueue})
	dodger := ps[0].profile.Realm
	if int(dodger.ArenaRating) != want || dodger.ArenaDodgePenalty != 1 || dodger.SeasonLosses != 1 {
		t.Fatalf("dodger rating %d (want %d), penalty %d, season losses %d", dodger.ArenaRating, want, dodger.ArenaDodgePenalty, dodger.SeasonLosses)
	}
	if !strings.Contains(w.dirtyProfiles[ps[0].peerID], "败北") {
		t.Fatalf("dodge notice %q", w.dirtyProfiles[ps[0].peerID])
	}
	for _, p := range ps[1:] {
		if hub.InPvPMatch(p.name) || p.profile.Realm.ArenaRating != 1300 || p.profile.Realm.ArenaDodgePenalty != 0 {
			t.Fatalf("%s: still matched %v, rating %d, penalty %d", p.name, hub.InPvPMatch(p.name), p.profile.Realm.ArenaRating, p.profile.Realm.ArenaDodgePenalty)
		}
	}
}

func TestPlayerWhoNeverArrivesForARatedMatchTakesTheLossOnReturn(t *testing.T) {
	store := progression.NewMemoryStore()
	w, ps, clk := newArenaWorld(t, 893, store, 1300, 1300, 1300, 1300)
	hub := w.social()
	queue2v2(w, ps)
	hub.StepPvP()
	if !hub.InPvPMatch(ps[3].name) {
		t.Fatal("equal ratings did not match")
	}
	name := ps[3].name
	w.RemovePlayer(ps[3].peerID)
	_ = w.saves.Flush()
	*clk = clk.Add(pvpMatchGatherTimeout + time.Second)
	hub.StepPvP()
	for _, p := range ps[:3] {
		if hub.InPvPMatch(p.name) || p.profile.Realm.ArenaRating != 1300 {
			t.Fatalf("%s: match not cancelled or rating moved (%d)", p.name, p.profile.Realm.ArenaRating)
		}
	}
	if err := w.AddPlayer(9, name, 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	for range DefaultTickRate {
		w.Step()
	}
	back := w.players[9].profile.Realm
	if want := 1300 + progression.EloDelta(1300, 1300, false); int(back.ArenaRating) != want || back.ArenaDodgePenalty != 1 {
		t.Fatalf("returning dodger rating %d (want %d), penalty %d", back.ArenaRating, want, back.ArenaDodgePenalty)
	}
}

func TestDuelsAreRefusedInTownAndNoPvPHitExceedsFortyPercent(t *testing.T) {
	w, ps, _ := newArenaWorld(t, 894, progression.NewMemoryStore(), 1200, 1200)
	a, b := ps[0], ps[1]
	a.x, a.z, b.x, b.z = 0, 3, 2, 3
	if got := w.challengeDuel(a, b); got != duelTownBlock {
		t.Fatalf("challenge inside town: %q", got)
	}
	a.x, a.z, b.x, b.z = 0, -30, 2, -30
	w.challengeDuel(a, b)
	w.acceptDuel(b)
	if b.soc.fight == nil || b.soc.fight.kind != progression.PvPDuel {
		t.Fatal("duel outside town did not start")
	}
	limit := math.Floor(b.maxHealth * pvpMaxHitPct)
	landed := false
	for range 6 {
		_ = b.sheet.SetBase("health", b.maxHealth)
		w.resolvePvPHit(a, b, 1e6, 1, 1, true, "test")
		lost := b.maxHealth - hp(b)
		if lost > limit+0.5 {
			t.Fatalf("one PvP hit took %.0f of %.0f health (cap %.0f)", lost, b.maxHealth, limit)
		}
		landed = landed || lost > 0
	}
	if !landed {
		t.Fatal("no capped PvP hit landed")
	}

	// The duel continues, but a fighter who steps into town cannot be hit there.
	_ = b.sheet.SetBase("health", b.maxHealth)
	b.x, b.z = 0, 2
	w.resolvePvPHit(a, b, 500, 1, 1, true, "test")
	if hp(b) != b.maxHealth {
		t.Fatalf("a duel hit landed inside town: %.0f/%.0f", hp(b), b.maxHealth)
	}
}
