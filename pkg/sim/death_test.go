package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func kill(p *playerState) { _ = p.sheet.SetBase("health", 0) }

func hasEffect(p *playerState, name string) bool {
	_, n := activeEffect(p.sheet, name, "")
	return n > 0
}

// Releasing in the open world respawns at the nearest unlocked waypoint with the death cost and respawn protection.
func TestReleaseSpiritRespawnsAtTheNearestUnlockedWaypoint(t *testing.T) {
	w, p := hubTestWorld(t, 0, 45, 30)
	ruins := 2
	if world.Waypoints[ruins].ID != "wp-ruins" {
		t.Fatalf("waypoint %d is %s", ruins, world.Waypoints[ruins].ID)
	}
	// Locked waypoints are skipped: the town obelisk is the nearest unlocked one until the ruins anchor is unlocked.
	if got := w.nearestUnlockedWaypoint(p); got != 0 {
		t.Fatalf("nearest unlocked waypoint = %d, want 0 (only the starting obelisk is unlocked)", got)
	}
	p.profile.UnlockWaypoint(ruins)
	kill(p)
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdCombatAction, Arg: protocol.CombatActRelease})
	wp := world.Waypoints[ruins]
	if p.isDead() || p.x != wp.X || p.z != wp.Z {
		t.Fatalf("after release: dead %v at (%.1f,%.1f), want alive at %s (%.1f,%.1f)", p.isDead(), p.x, p.z, wp.ID, wp.X, wp.Z)
	}
	if want := math.Round(p.maxHealth * w.rules.Death.ReleaseHealthPct); hp(p) != want {
		t.Fatalf("released with %.0f health, want %.0f", hp(p), want)
	}
	if !hasEffect(p, w.rules.Death.CostEffect) || !p.sheet.HasTag("status.debuff.weakened") {
		t.Fatal("release did not apply the death cost debuff")
	}
	if p.cr.immuneTicks < w.secToTicks(3) {
		t.Fatalf("respawn protection %d ticks, want at least 3 s", p.cr.immuneTicks)
	}
	// The death cost lowers outgoing damage through the attack formula.
	if f, base := p.outgoingDamageFactor(), progression.DamageFactor(p.bonuses(), progression.NoBuffs); f >= base {
		t.Fatalf("weakened damage factor %.2f not below the unweakened %.2f", f, base)
	}
	// Releasing a living player does nothing.
	x := p.x
	if w.releaseSpirit(p) || p.x != x {
		t.Fatal("living player released")
	}
}

func TestDungeonRecoveryActionsFollowTheServer(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	leader, member := ps[0], ps[1]
	flags := func(p *playerState) uint8 {
		t.Helper()
		snap, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(w.Snapshot()))
		if err != nil {
			t.Fatal(err)
		}
		for _, pl := range snap.Players {
			if pl.PeerID == p.peerID {
				return pl.CombatFlags
			}
		}
		t.Fatal("missing player in snapshot")
		return 0
	}
	kill(member)
	if flags(member)&protocol.CombatFlagReleaseBlocked != 0 {
		t.Fatal("individual release should be available before a pull")
	}
	w.boss.targetPeer = leader.peerID
	if flags(member)&protocol.CombatFlagReleaseBlocked == 0 {
		t.Fatal("an engaged boss must block individual release")
	}
	kill(leader)
	w.Step()
	if w.encounterState != protocol.EncounterWipe || flags(leader)&protocol.CombatFlagAwaitLeader != 0 || flags(member)&protocol.CombatFlagAwaitLeader == 0 {
		t.Fatal("wipe actions should belong to the leader only")
	}
	w.ApplyCommand(member.peerID, protocol.Command{Kind: protocol.CmdCombatAction, Arg: protocol.CombatActRelease})
	if !member.isDead() || hasEffect(member, w.rules.Death.CostEffect) {
		t.Fatal("a late release during a wipe must not revive or penalize the player")
	}
	w.ApplyInput(leader.peerID, protocol.Input{Seq: 4, Flags: protocol.InputFlagRestart})
	w.Step()
	if member.isDead() || flags(member)&(protocol.CombatFlagAwaitLeader|protocol.CombatFlagReleaseBlocked) != 0 {
		t.Fatal("reset did not restore the member's play state")
	}
}

// Dungeon deaths release to the instance entrance, but not while the boss fight is on.
func TestDungeonReleaseRespawnsAtTheEntranceOutsideBossFights(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	p := ps[1]
	p.x, p.z = 3, 3
	kill(p)
	w.boss.targetPeer = ps[0].peerID
	if w.releaseSpirit(p) || !p.isDead() {
		t.Fatal("released during an engaged boss fight")
	}
	w.boss.targetPeer = 0
	_ = w.boss.sheet.SetBase("health", w.bossScaledMaxHP())
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdCombatAction, Arg: protocol.CombatActRelease})
	sx, sz := spawnPosForIndex(1)
	if p.isDead() || p.x != sx || p.z != sz {
		t.Fatalf("dungeon release: dead %v at (%.1f,%.1f), want the entrance (%.1f,%.1f)", p.isDead(), p.x, p.z, sx, sz)
	}
	if !hasEffect(p, w.rules.Death.CostEffect) || p.cr.immuneTicks == 0 {
		t.Fatal("dungeon release without death cost or respawn protection")
	}
}

// A dungeon death without release stays dead: there is no automatic release inside instances.
func TestDungeonDeathHasNoAutoRelease(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	kill(ps[1])
	for range w.secToTicks(w.rules.Death.AutoReleaseSec) + 5 {
		// Keep the survivor up so no wipe reset revives the party.
		ps[0].cr.immuneTicks = 100
		_ = ps[0].sheet.SetBase("health", ps[0].maxHealth)
		w.Step()
	}
	if w.encounterState != protocol.EncounterActive {
		t.Fatalf("encounter state %d, want still active", w.encounterState)
	}
	if !ps[1].isDead() {
		t.Fatal("dungeon death released automatically")
	}
}

// A healer's Radiant Resurrection brings an ally back where they fell, without the death cost, and is validated like any cast.
func TestResurrectionByAHealer(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 1, 0)
	healer, fallen := ps[0], ps[1]
	res := w.rules.Death.Resurrect
	healer.x, healer.z = 0, 0
	fallen.x, fallen.z = float32(res.Range)+5, 0
	kill(fallen)
	w.resurrectAlly(healer)
	if got := castFails(w, healer); len(got) != 1 || got[0] != protocol.CastFailInvalidTarget {
		t.Fatalf("resurrection with nobody dead in range: %v, want InvalidTarget", got)
	}
	healer.allyTarget = fallen.peerID
	healer.castFailCDTicks = 0
	w.resurrectAlly(healer)
	if got := castFails(w, healer); got[len(got)-1] != protocol.CastFailOutOfRange {
		t.Fatalf("selected ally out of range: %v, want OutOfRange", got)
	}

	fallen.x = 6
	manaBefore := healer.sheet.Value("mana")
	w.ApplyCommand(healer.peerID, protocol.Command{Kind: protocol.CmdCombatAction, Arg: protocol.CombatActResurrect})
	if fallen.isDead() || fallen.x != 6 {
		t.Fatalf("resurrection failed: dead %v at x=%.1f", fallen.isDead(), fallen.x)
	}
	if want := math.Round(fallen.maxHealth * res.HealthPct); hp(fallen) != want {
		t.Fatalf("resurrected with %.0f health, want %.0f", hp(fallen), want)
	}
	if hasEffect(fallen, w.rules.Death.CostEffect) || fallen.cr.immuneTicks == 0 {
		t.Fatal("resurrection must skip the death cost and grant respawn protection")
	}
	if healer.sheet.Value("mana") != manaBefore-res.ManaCost || healer.cr.resCDTicks != w.secToTicks(res.CooldownSec) {
		t.Fatalf("resurrection cost: mana %.0f -> %.0f, cooldown %d", manaBefore, healer.sheet.Value("mana"), healer.cr.resCDTicks)
	}
	sawEvent := false
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventHeal && te.ev.Label == res.Label && te.ev.TargetID == uint32(fallen.peerID) {
			sawEvent = true
		}
	}
	if !sawEvent {
		t.Fatal("resurrection missing from the combat event stream")
	}
	kill(fallen)
	healer.castFailCDTicks = 0
	w.resurrectAlly(healer)
	if got := castFails(w, healer); got[len(got)-1] != protocol.CastFailCooldown || !fallen.isDead() {
		t.Fatalf("resurrection on cooldown: %v", got)
	}
}

// Dead players cannot move, trade, loot, gather, shop or teleport.
func TestDeadPlayersCannotActOnTheWorld(t *testing.T) {
	w, p := hubTestWorld(t, 0, 60, 60)
	kill(p)
	w.Step()
	x, z := p.x, p.z
	gold := p.profile.Gold
	for _, cmd := range []protocol.Command{
		{Kind: protocol.CmdTeleportWaypoint, Arg: 0},
		{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall},
		{Kind: protocol.CmdPickupLoot, Arg: 255},
		{Kind: protocol.CmdOpenChest, Arg: 0},
		{Kind: protocol.CmdTradeAction, Arg: 0},
		{Kind: protocol.CmdBuyItem, Arg: 0},
		{Kind: protocol.CmdShopAction, Arg: protocol.ShopActSellJunk},
	} {
		if !deadBlockedCommand(cmd.Kind) {
			t.Fatalf("command %d is not blocked for the dead", cmd.Kind)
		}
		w.DrainProfileUpdates()
		w.ApplyCommand(p.peerID, cmd)
		upd := w.DrainProfileUpdates()[p.peerID]
		if rendered(upd.LastNotice) != "阵亡状态下无法进行此操作" {
			t.Fatalf("command %d while dead: notice %q", cmd.Kind, upd.LastNotice)
		}
	}
	for i := range 10 {
		w.ApplyInput(p.peerID, protocol.Input{Seq: uint32(i + 1), MoveX: 1, Flags: protocol.InputFlagJump | protocol.InputFlagDash})
		w.Step()
	}
	if p.x != x || p.z != z || p.profile.Gold != gold || !p.isDead() {
		t.Fatalf("dead player changed the world: (%.1f,%.1f)->(%.1f,%.1f) gold %d->%d", x, z, p.x, p.z, gold, p.profile.Gold)
	}
	// The profile update carries the death state for the release prompt.
	w.markProfileDirty(p.peerID, "")
	upd := w.DrainProfileUpdates()[p.peerID]
	raw, ok := protocol.ExtGet(upd.Ext, protocol.ExtTagDeathState)
	ds, decoded := protocol.DecodeDeathState(raw)
	if !ok || !decoded || !ds.Dead || ds.AutoReleaseSec == 0 || int(ds.AutoReleaseSec) > int(w.rules.Death.AutoReleaseSec) {
		t.Fatalf("death state ext = %+v (present %v, decoded %v)", ds, ok, decoded)
	}
}

// Respawn protection blocks damage for at least 3 s, ends early on the player's first attack, and expires on its own.
func TestRespawnProtectionEndsOnAttackOrTimeout(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2, 0)
	p := ps[0]
	p.x, p.z = w.boss.x, w.boss.z-8
	w.grantRespawnProtection(p)
	if p.cr.immuneTicks < w.secToTicks(3) {
		t.Fatalf("protection lasts %d ticks", p.cr.immuneTicks)
	}
	if _, ok := findBuffView(w, p, protocol.BuffRespawnShield); !ok {
		t.Fatal("respawn protection not shown as a buff")
	}
	before := hp(p)
	w.damagePlayerFrom(p, 50, 0, 0, "test")
	if hp(p) != before {
		t.Fatal("protected player took damage")
	}
	w.applyScaledDamage(p, w.boss.sheet, 10, 1, 1, true, false, 0)
	if p.cr.immuneTicks != 0 {
		t.Fatal("attacking did not end respawn protection")
	}
	w.damagePlayerFrom(p, 50, 0, 0, "test")
	if hp(p) >= before && !dodged(w, p) {
		t.Fatal("unprotected player took no damage")
	}

	w.grantRespawnProtection(p)
	for range p.cr.immuneTicks {
		p.stepCombatRulesTimers()
	}
	if p.cr.immuneTicks != 0 {
		t.Fatal("respawn protection did not expire")
	}
}

func countEvents(w *World, kind uint8, target uint32) int {
	n := 0
	for _, te := range w.events {
		if te.ev.Kind == kind && te.ev.TargetID == target {
			n++
		}
	}
	return n
}

// Deaths and newly started buffs and debuffs reach the combat event stream once each, for the combat log.
func TestDeathsAndEffectStartsAreCombatEvents(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	victim := ps[1]
	for i := 0; i < 20 && !victim.isDead(); i++ {
		w.damagePlayerFrom(victim, 1e6, w.boss.x, w.boss.z, "Void Bolt") // retried past dodge rolls
	}
	for range 3 {
		w.Step()
	}
	if n := countEvents(w, protocol.EventDeath, uint32(victim.peerID)); n != 1 {
		t.Fatalf("%d death events for one death, want 1", n)
	}
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventDeath && te.ev.Label != "Void Bolt" {
			t.Fatalf("death event names killing blow %q, want Void Bolt", te.ev.Label)
		}
	}
	// The death pushes a profile update so the client can show the release prompt.
	u, ok := w.DrainProfileUpdates()[victim.peerID]
	if !ok {
		t.Fatal("death sent no profile update")
	}
	payload, ok := protocol.ExtGet(u.Ext, protocol.ExtTagDeathState)
	if ds, dok := protocol.DecodeDeathState(payload); !ok || !dok || !ds.Dead {
		t.Fatalf("death state in the profile update = %+v (present %v)", ds, ok)
	}

	tank := ps[0]
	w.applyEnemyEffect(tank.caster.Source, "sunder-armor", w.boss.sheet, nil, true)
	w.applyEnemyEffect(tank.caster.Source, "sunder-armor", w.boss.sheet, nil, true)
	if n := countEvents(w, protocol.EventDebuffApplied, BossEntityID); n != 1 {
		t.Fatalf("%d debuff events for one new debuff and a restack, want 1", n)
	}
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventDebuffApplied && (te.ev.SourcePeer != uint32(tank.peerID) || te.ev.Label != "sunder-armor" || te.ev.Value <= 0) {
			t.Fatalf("debuff event = %+v", te.ev)
		}
	}
	if countEvents(w, protocol.EventBuffApplied, uint32(tank.peerID)) != 0 {
		t.Fatal("a debuff on the boss was logged as a buff on the player sharing its ID")
	}
	w.applyNamedBuff(tank, "self", "aegis-shield")
	if countEvents(w, protocol.EventBuffApplied, uint32(tank.peerID)) != 1 {
		t.Fatal("player buff start missing from the combat event stream")
	}

	_ = w.boss.sheet.SetBase("health", 0)
	w.Step()
	if countEvents(w, protocol.EventKill, BossEntityID) != 1 {
		t.Fatal("boss kill missing from the combat event stream")
	}
}

func dodged(w *World, p *playerState) bool {
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventDodge && te.ev.TargetID == uint32(p.peerID) && te.ev.Label == "Dodge" {
			return true
		}
	}
	return false
}

func findBuffView(w *World, p *playerState, kind uint8) (protocol.BuffView, bool) {
	for _, b := range w.collectPlayerBuffs(p) {
		if b.Kind == kind {
			return b, true
		}
	}
	return protocol.BuffView{}, false
}
