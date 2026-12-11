package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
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
