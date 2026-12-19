package sim

import (
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
)

// newEncounterTestWorld seats one player per class index (peers 1..n) inside encounter encIdx at difficulty diff, with no AI companions.
func newEncounterTestWorld(t *testing.T, encIdx, diff uint8, classes ...uint8) (*World, []*playerState) {
	t.Helper()
	w, err := NewWorld(910, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	names := []string{"甲", "乙", "丙", "丁", "戊", "己"}
	for i, cls := range classes {
		if err := w.AddPlayer(netplay.PeerID(i+1), names[i], cls); err != nil {
			t.Fatalf("AddPlayer: %v", err)
		}
	}
	w.zone = protocol.ZoneDungeon
	w.encounterIdx = encIdx
	w.difficulty = diff
	if err := w.resetEncounter(); err != nil {
		t.Fatalf("resetEncounter: %v", err)
	}
	ps := make([]*playerState, len(classes))
	for i := range classes {
		ps[i] = w.players[netplay.PeerID(i+1)]
	}
	return w, ps
}

func hp(p *playerState) float64 { return p.sheet.Value("health") }

// expectHit checks that p lost exactly one hit of raw damage want since before, after p's defense mitigation (combat_rules.yaml stats.defense), or dodged (dodge rolls are part of the damage pipeline).
func expectHit(t *testing.T, w *World, p *playerState, before, want float64) {
	t.Helper()
	want = math.Max(1, math.Round(want*(1-p.mitigation())))
	lost := before - hp(p)
	if math.Abs(lost-want) < 0.5 {
		return
	}
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventDodge && te.ev.TargetID == uint32(p.peerID) {
			return
		}
	}
	t.Fatalf("%s lost %.0f health, want %.0f", p.name, lost, want)
}

func expectUntouched(t *testing.T, p *playerState, before float64) {
	t.Helper()
	if hp(p) != before {
		t.Fatalf("%s health %.0f -> %.0f, want untouched", p.name, before, hp(p))
	}
}

func rotationIDs(w *World) []string {
	var ids []string
	for _, m := range w.bossRotation() {
		ids = append(ids, m.ID)
	}
	return ids
}

func equalIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// forceBossCast starts mechanic id as the boss's active cast aimed at target, the way startNextBossCast would.
func forceBossCast(t *testing.T, w *World, id string, target *playerState) *data.BossMechanic {
	t.Helper()
	m := w.bossTuning().Mechanic(id)
	if m == nil {
		t.Fatalf("encounter %d has no mechanic %q", w.encounterIdx, id)
	}
	for i, cand := range w.bossRotation() {
		if cand == m {
			w.boss.abilityIndex = i
			w.startNextBossCast(w.sortedPeerIDs(), target)
			if w.boss.castMech != m {
				t.Fatalf("startNextBossCast picked %v, want %q", w.boss.castMech, id)
			}
			w.events = w.events[:0]
			return m
		}
	}
	t.Fatalf("mechanic %q is not in the current rotation %v", id, rotationIDs(w))
	return nil
}

func TestDeadPlayersStayDeadUntilTheEncounterEnds(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	tank, dps := ps[0], ps[1]
	_ = dps.sheet.SetBase("health", 0)

	// The old rule revived the DPS in place after 6 s at 75%; now it must stay down for the whole fight.
	for range w.secToTicks(15) {
		_ = tank.sheet.SetBase("health", tank.maxHealth)
		w.Step()
		if hp(dps) > 0 {
			t.Fatalf("dead DPS revived mid-encounter at tick %d with %.0f HP", w.tick, hp(dps))
		}
	}
	if w.encounterState != protocol.EncounterActive {
		t.Fatalf("encounter state = %d, want active while the tank lives", w.encounterState)
	}

	// A level-up / gear refill must not bring them back either.
	w.applyProfileStats(dps, true)
	if hp(dps) > 0 {
		t.Fatal("refill revived a player who died during the live encounter")
	}

	_ = w.boss.sheet.SetBase("health", 0)
	w.Step()
	if w.encounterState != protocol.EncounterVictory {
		t.Fatalf("encounter state = %d, want victory", w.encounterState)
	}
	if want := math.Round(dps.maxHealth * victoryRevivePct); hp(dps) != want {
		t.Fatalf("victory revive health = %.0f, want %.0f", hp(dps), want)
	}
}

func TestHealOverTimeDoesNotReviveTheDead(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 1)
	tank, healer := ps[0], ps[1]
	hot := w.bundle.Effects["sanctuary-hot"]
	if _, err := healer.sheet.Apply("test", hot); err != nil {
		t.Fatalf("apply HoT: %v", err)
	}
	_ = healer.sheet.SetBase("health", 0)
	for range w.secToTicks(4) {
		_ = tank.sheet.SetBase("health", tank.maxHealth)
		w.Step()
		if hp(healer) > 0 {
			t.Fatalf("a HoT tick revived the dead healer with %.0f HP", hp(healer))
		}
	}
}

func TestWipeResetsThePartyAtTheEntrance(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	for _, p := range ps {
		p.x, p.z = 3, -2
		_ = p.sheet.SetBase("health", 0)
	}
	w.Step()
	if w.encounterState != protocol.EncounterWipe {
		t.Fatalf("encounter state = %d, want wipe", w.encounterState)
	}
	for range w.secToTicks(wipeResetSec) {
		w.Step()
	}
	if w.encounterState != protocol.EncounterActive {
		t.Fatalf("encounter state = %d, want active after the wipe reset", w.encounterState)
	}
	for idx, id := range w.sortedPeerIDs() {
		p := w.players[id]
		sx, sz := spawnPosForIndex(idx)
		if hp(p) != p.maxHealth || p.x != sx || p.z != sz {
			t.Fatalf("%s after wipe: hp %.0f/%.0f at (%.1f,%.1f), want full at entrance (%.1f,%.1f)", p.name, hp(p), p.maxHealth, p.x, p.z, sx, sz)
		}
	}
}

// An open-world death auto-releases after death.autoReleaseSec to the nearest unlocked waypoint (the starting Sanctuary obelisk here).
func TestOpenWorldDeathAutoReleasesToTheNearestWaypoint(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2)
	p := ps[0]
	w.returnToHub()
	p.x, p.z = 120, 120
	_ = p.sheet.SetBase("health", 0)
	delay := w.secToTicks(w.rules.Death.AutoReleaseSec)
	for range delay {
		w.Step()
	}
	if hp(p) > 0 {
		t.Fatal("open-world death released before the auto-release delay elapsed")
	}
	w.Step()
	// The starting obelisk is a statue waypoint, whose blessing may top the released player up on arrival.
	if want := math.Round(p.maxHealth * w.rules.Death.ReleaseHealthPct); hp(p) < want {
		t.Fatalf("released health = %.0f, want at least %.0f", hp(p), want)
	}
	if !p.sheet.HasTag("status.debuff.weakened") || p.cr.immuneTicks == 0 {
		t.Fatal("auto-release skipped the death cost or respawn protection")
	}
	wp := world.Waypoints[0]
	if p.x != wp.X || p.z != wp.Z || !w.inTownSafePoint(p.x, p.z) {
		t.Fatalf("released at (%.1f,%.1f), want waypoint %s (%.1f,%.1f) inside the safe zone", p.x, p.z, wp.ID, wp.X, wp.Z)
	}
}

func TestHubReturnClearsDifficultyAndEnrage(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffAscent, 2)
	p := ps[0]
	w.keystoneLevel = 10
	w.boss.enraged = true
	w.boss.phase = 3
	if s := w.difficultyDamageScale(); s < 3 {
		t.Fatalf("enraged M+10 damage scale = %.2f, want > 3 inside the dungeon", s)
	}

	w.returnToHub()
	if w.difficulty != data.DiffNormal || w.boss.enraged || w.boss.phase != 1 {
		t.Fatalf("after hub return: difficulty %d enraged %v phase %d, want normal/false/1", w.difficulty, w.boss.enraged, w.boss.phase)
	}
	if s := w.difficultyDamageScale(); s != 1 {
		t.Fatalf("hub damage scale = %.2f, want 1", s)
	}

	// A difficulty picked in town for the next run must not scale open-world mob damage.
	w.difficulty = data.DiffMythic
	w.boss.enraged = true
	if s := w.difficultyDamageScale(); s != 1 {
		t.Fatalf("hub damage scale with Mythic selected = %.2f, want 1", s)
	}
	w.events = w.events[:0]
	before := hp(p)
	w.damagePlayerFrom(p, 20, p.x+1, p.z, "Wild Mob")
	expectHit(t, w, p, before, 20)

	// The selected difficulty applies again once the party is inside.
	w.boss.enraged = false
	w.enterDungeon(0)
	if s := w.difficultyDamageScale(); s != data.DifficultyByID(data.DiffMythic).DamageMult {
		t.Fatalf("dungeon damage scale = %.2f, want Mythic %.2f", s, data.DifficultyByID(data.DiffMythic).DamageMult)
	}
}

func TestGroupSupportRespectsRadius(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 1, 0, 2)
	cleric, near, far := ps[0], ps[1], ps[2]
	cleric.x, cleric.z = -8, 0
	near.x, near.z = -6, 0
	far.x, far.z = 12, 0 // 20 m away: beyond Sanctuary's 18 m and Radiant Bloom's 10 m

	w.onAbilityActivated(cleric, "sanctuary-barrier")
	if cleric.shield <= 0 || near.shield <= 0 {
		t.Fatalf("Sanctuary shields: caster %.0f near %.0f, want both > 0", cleric.shield, near.shield)
	}
	if far.shield != 0 || far.sheet.HasTag("status.buff.shield") {
		t.Fatalf("Sanctuary reached an ally 20 m away (shield %.0f)", far.shield)
	}

	_ = near.sheet.SetBase("health", near.maxHealth/2)
	_ = far.sheet.SetBase("health", far.maxHealth/2)
	nearBefore, farBefore := hp(near), hp(far)
	cleric.castTargetX, cleric.castTargetZ = cleric.x, cleric.z
	w.onAbilityActivated(cleric, "radiant-bloom")
	if hp(near) <= nearBefore {
		t.Fatal("Radiant Bloom did not heal the ally in range")
	}
	expectUntouched(t, far, farBefore)

	curse := w.bundle.Effects["abyssal-curse"]
	_, _ = near.sheet.Apply("test", curse)
	_, _ = far.sheet.Apply("test", curse)
	cleric.castTarget = near.peerID
	w.onAbilityActivated(cleric, "purify-pulse")
	if near.sheet.HasTag("status.debuff.curse") {
		t.Fatal("Purify Pulse did not cleanse the ally in range")
	}
	if !far.sheet.HasTag("status.debuff.curse") {
		t.Fatal("Purify Pulse cleansed an ally 20 m away")
	}
}

func TestOpenWorldGroupSupportOnlyReachesTheParty(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 1, 0)
	cleric, stranger := ps[0], ps[1]
	w.returnToHub()
	cleric.x, cleric.z = 0, 6
	stranger.x, stranger.z = 2, 6

	w.onAbilityActivated(cleric, "sanctuary-barrier")
	if stranger.shield != 0 {
		t.Fatal("Sanctuary shielded a nearby player outside the caster's party in the open world")
	}

	// A one-sided roster entry (a stale party after a kick) is not a party.
	cleric.profile.Party = progression.PartyState{Active: true, Members: []progression.PartyMemberRecord{{Name: stranger.name, Class: 0, Human: true}}}
	w.onAbilityActivated(cleric, "sanctuary-barrier")
	if stranger.shield != 0 {
		t.Fatal("Sanctuary shielded a player who does not list the caster in their own party")
	}
	stranger.profile.Party = progression.PartyState{Active: true, Members: []progression.PartyMemberRecord{{Name: cleric.name, Class: 1, Human: true}}}
	w.onAbilityActivated(cleric, "sanctuary-barrier")
	if stranger.shield <= 0 {
		t.Fatal("Sanctuary did not shield a party member in range")
	}
}

func TestSavedClassIsAuthoritativeOnLogin(t *testing.T) {
	w, err := NewWorld(911, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	if err := w.AddPlayer(1, "Hero", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.RemovePlayer(1)

	// Logging back in while asking for the Vanguard keeps the saved Arcanist.
	if err := w.AddPlayer(1, "Hero", 0); err != nil {
		t.Fatalf("re-AddPlayer: %v", err)
	}
	p := w.players[1]
	if p.classIdx != 2 || p.profile.Class != 2 || p.classDef.ID != "arcanist" {
		t.Fatalf("relogin class = %d/%d/%s, want the saved arcanist", p.classIdx, p.profile.Class, p.classDef.ID)
	}
	if got := w.Snapshot().Players[0].Class; got != 2 {
		t.Fatalf("snapshot class = %d, want 2", got)
	}
	// A brand-new character still gets the class it asked for.
	if err := w.AddPlayer(2, "Fresh", 1); err != nil {
		t.Fatalf("AddPlayer fresh: %v", err)
	}
	if got := w.players[2].classIdx; got != 1 {
		t.Fatalf("new character class = %d, want 1", got)
	}
}

// The server's join path loads the save off the room goroutine (BeginProfileLoad + AddLoadedPlayer); the saved class must win there too.
func TestSavedClassIsAuthoritativeOnAsyncLoad(t *testing.T) {
	w, err := NewWorld(912, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	if err := w.AddPlayer(1, "Hero", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.RemovePlayer(1)

	load := w.BeginProfileLoad("Hero", 0)()
	if err := load.Err(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := w.AddLoadedPlayer(1, load, protocol.GenderFemale, protocol.DefaultAppearance(0)); err != nil {
		t.Fatalf("AddLoadedPlayer: %v", err)
	}
	p := w.players[1]
	if p.classIdx != 2 || p.profile.Class != 2 || p.classDef.ID != "arcanist" {
		t.Fatalf("async relogin class = %d/%d/%s, want the saved arcanist", p.classIdx, p.profile.Class, p.classDef.ID)
	}

	fresh := w.BeginProfileLoad("Fresh", 1)()
	if err := w.AddLoadedPlayer(2, fresh, protocol.GenderMale, protocol.DefaultAppearance(1)); err != nil {
		t.Fatalf("AddLoadedPlayer fresh: %v", err)
	}
	if got := w.players[2].classIdx; got != 1 {
		t.Fatalf("new character class = %d, want 1", got)
	}
}

func TestBossRotationComesFromEncounterData(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	if got, want := rotationIDs(w), []string{"void-bolt", "solar-nova", "gale-lance"}; !equalIDs(got, want) {
		t.Fatalf("Normal phase 1 rotation = %v, want %v (tank buster is hardOnly)", got, want)
	}
	w.difficulty = data.DiffHeroic
	if got, want := rotationIDs(w), []string{"tank-buster", "void-bolt", "solar-nova", "gale-lance"}; !equalIDs(got, want) {
		t.Fatalf("Heroic phase 1 rotation = %v, want %v", got, want)
	}
	w.boss.phase = 2
	if got, want := rotationIDs(w), []string{"convergence", "void-bolt", "solar-nova", "tank-buster", "gale-lance"}; !equalIDs(got, want) {
		t.Fatalf("Heroic phase 2 rotation = %v, want %v", got, want)
	}

	// The legacy Solar Nova keeps its numbers: 2.2 s cast, 4.5 m circle, 60 damage.
	w.difficulty = data.DiffNormal
	w.boss.phase = 1
	tank, dps := ps[0], ps[1]
	tank.x, tank.z = 0, -3
	dps.x, dps.z = 10, 10
	m := forceBossCast(t, w, "solar-nova", tank)
	if w.boss.castTotal != w.secToTicks(2.2) || w.boss.telegraphX != tank.x || w.boss.telegraphZ != tank.z {
		t.Fatalf("Solar Nova cast %d ticks at (%.1f,%.1f)", w.boss.castTotal, w.boss.telegraphX, w.boss.telegraphZ)
	}
	snap := w.Snapshot()
	if snap.Boss.CastName != m.CastName || snap.Boss.TelegraphKind != protocol.TelegraphAvoid || snap.Boss.TelegraphRadius != 4.5 {
		t.Fatalf("snapshot cast %q kind %d radius %.1f", snap.Boss.CastName, snap.Boss.TelegraphKind, snap.Boss.TelegraphRadius)
	}
	tankBefore, dpsBefore := hp(tank), hp(dps)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	expectHit(t, w, tank, tankBefore, 60)
	expectUntouched(t, dps, dpsBefore)
}

func TestSignatureGaleLanceTargetsTheFarthestPlayer(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	tank, dps := ps[0], ps[1]
	tank.x, tank.z = 0, -3
	dps.x, dps.z = 0, 14
	forceBossCast(t, w, "gale-lance", tank)
	if w.boss.telegraphX != dps.x || w.boss.telegraphZ != dps.z || w.boss.castTotal != w.secToTicks(2.4) {
		t.Fatalf("Gale Lance aimed at (%.1f,%.1f) over %d ticks, want the far DPS at (%.1f,%.1f)", w.boss.telegraphX, w.boss.telegraphZ, w.boss.castTotal, dps.x, dps.z)
	}
	tankBefore, dpsBefore := hp(tank), hp(dps)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	expectHit(t, w, dps, dpsBefore, 54)
	expectUntouched(t, tank, tankBefore)
}

func TestSignaturePermafrostSurgeCoversAlmostTheWholeArena(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 1, data.DiffNormal, 0, 2)
	if ids := rotationIDs(w); !equalIDs(ids, []string{"void-bolt", "solar-nova", "permafrost-surge"}) {
		t.Fatalf("Glacial Sovereign Normal rotation = %v", ids)
	}
	tank, dps := ps[0], ps[1]
	tank.x, tank.z = w.boss.x+2, w.boss.z
	dps.x, dps.z = w.boss.x, w.boss.z+12 // safe from the 10.5 m shockwave, not from the 17 m surge
	forceBossCast(t, w, "permafrost-surge", tank)
	tankBefore, dpsBefore := hp(tank), hp(dps)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	expectHit(t, w, dps, dpsBefore, 48)
	expectUntouched(t, tank, tankBefore)
}

func TestSignatureArbiterCoresDetonateUnlessKilled(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 2, data.DiffNormal, 0, 2)
	tank := ps[0]
	countCores := func() (n int, last *addState) {
		for _, a := range w.adds {
			if a.mechanicID == "arbiter-cores" && a.sheet.Value("health") > 0 {
				n++
				last = a
			}
		}
		return n, last
	}
	forceBossCast(t, w, "arbiter-cores", tank)
	if w.Snapshot().Boss.TelegraphKind != protocol.TelegraphNone {
		t.Fatal("a summon cast must not draw a ground telegraph")
	}
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	n, core := countCores()
	if n != 2 || core.explosiveTicks != w.secToTicks(8) || core.explodeDamage != 40 || core.name != "仲裁星核" {
		t.Fatalf("cores = %d, last %+v", n, core)
	}
	for range 3 {
		forceBossCast(t, w, "arbiter-cores", tank)
		w.resolveBossCast(w.sortedPeerIDs(), tank)
	}
	if n, _ := countCores(); n != 4 {
		t.Fatalf("ignored cores = %d, want capped at 4", n)
	}
	w.events = w.events[:0]
	before := hp(tank)
	w.detonateExplosiveOrb(core, w.sortedPeerIDs())
	expectHit(t, w, tank, before, 40)
}

func TestSignatureAbyssalThrallsAddPressureWithoutShieldingTheBoss(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 3, data.DiffNormal, 0, 1, 2)
	tank := ps[0]
	if !w.hardMechanicsActive() {
		t.Fatal("raid encounters always run hard mechanics")
	}
	forceBossCast(t, w, "abyssal-thralls", tank)
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	thralls := 0
	for _, a := range w.adds {
		if a.mechanicID == "abyssal-thralls" {
			thralls++
			if a.shieldsBoss || a.explosiveTicks != 0 || a.name != "深渊爪牙" {
				t.Fatalf("thrall %+v", a)
			}
			if want := math.Round(180 * w.difficultyHPScale()); a.maxHP != want {
				t.Fatalf("thrall HP %.0f, want %.0f", a.maxHP, want)
			}
		}
	}
	if thralls != 2 || w.hasAliveAdds() {
		t.Fatalf("thralls = %d, boss shielded = %v", thralls, w.hasAliveAdds())
	}
}

func TestSignatureTwinFlameMeteorNeedsFourSoakers(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 4, data.DiffNormal, 0, 1, 2, 2, 2)
	tank := ps[0]
	place := func(soakers int) {
		for i, p := range ps {
			if i < soakers {
				p.x, p.z = 6, 6
			} else {
				p.x, p.z = -10, -4
			}
			_ = p.sheet.SetBase("health", p.maxHealth)
		}
	}
	snapshotHP := func() []float64 {
		out := make([]float64, len(ps))
		for i, p := range ps {
			out[i] = hp(p)
		}
		return out
	}

	place(2)
	forceBossCast(t, w, "twin-flame-meteor", ps[1])
	w.boss.telegraphX, w.boss.telegraphZ = 6, 6
	before := snapshotHP()
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	for i, p := range ps {
		expectHit(t, w, p, before[i], 90)
	}

	place(4)
	forceBossCast(t, w, "twin-flame-meteor", ps[1])
	w.boss.telegraphX, w.boss.telegraphZ = 6, 6
	before = snapshotHP()
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	for i, p := range ps {
		if i < 4 {
			expectHit(t, w, p, before[i], 75)
		} else {
			expectUntouched(t, p, before[i])
		}
	}
}

func TestSignatureEclipseJudgmentHitsTheRaidUnlessInterrupted(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 5, data.DiffNormal, 0, 1, 2)
	tank, dps := ps[0], ps[2]
	forceBossCast(t, w, "eclipse-judgment", tank)
	if snap := w.Snapshot(); snap.Boss.Flags&protocol.BossFlagInterruptible == 0 || snap.Boss.CastName != "Eclipse Judgment" {
		t.Fatalf("Eclipse Judgment snapshot flags %d name %q", snap.Boss.Flags, snap.Boss.CastName)
	}
	before := []float64{hp(ps[0]), hp(ps[1]), hp(ps[2])}
	w.resolveBossCast(w.sortedPeerIDs(), tank)
	for i, p := range ps {
		expectHit(t, w, p, before[i], 70)
		if !p.sheet.HasTag("status.debuff.curse") {
			t.Fatalf("%s not cursed by Eclipse Judgment", p.name)
		}
	}

	forceBossCast(t, w, "eclipse-judgment", tank)
	if !w.interruptBossCast(dps, 0, "test") {
		t.Fatal("Eclipse Judgment must be interruptible")
	}
	if w.boss.castKind != bossCastNone || w.boss.abilityCooldown != w.secToTicks(3.2) {
		t.Fatalf("after interrupt: cast %d cooldown %d", w.boss.castKind, w.boss.abilityCooldown)
	}
}

// castFails returns the reason codes of every EventCastFail sent to p that is still in the event stream.
func castFails(w *World, p *playerState) []uint8 {
	var out []uint8
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventCastFail && te.ev.SourcePeer == uint32(p.peerID) {
			out = append(out, uint8(te.ev.Value))
		}
	}
	return out
}

// hubTestWorld is a one-player open-world room with p standing at (x, z) outside the town safe zone.
func hubTestWorld(t *testing.T, cls uint8, x, z float32) (*World, *playerState) {
	t.Helper()
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, cls)
	w.returnToHub()
	p := ps[0]
	p.x, p.z = x, z
	p.y = world.GroundHeight(w.terrain, x, z)
	return w, p
}

// wallTerrain is a flat 40 m test heightmap around (200, 200) crossed by a 10 m wall along x = 200.
func wallTerrain() *world3d.Heightmap {
	hm := world3d.NewHeightmap(41, 41, 1.0, 1.0)
	hm.Origin.X, hm.Origin.Z = 180, 180
	for r := range 41 {
		hm.Heights[r*41+20] = 10
	}
	return hm
}

// Every cast failure reason code is produced by the server-side validation it names, and travels in the event's Value with a matching fallback label.
func TestCastValidationReportsEveryReasonCode(t *testing.T) {
	cases := []struct {
		name string
		want uint8
		run  func(t *testing.T) (*World, *playerState)
	}{
		{"generic: non-healer resurrection", protocol.CastFailGeneric, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
			_ = ps[1].sheet.SetBase("health", 0)
			w.resurrectAlly(ps[0])
			return w, ps[0]
		}},
		{"out of range: boss beyond Shield Slam reach", protocol.CastFailOutOfRange, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
			ps[0].x, ps[0].z = w.boss.x+20, w.boss.z
			w.tryCastSlot(ps[0], 1, w.sortedPeerIDs())
			return w, ps[0]
		}},
		{"line of sight: terrain wall between caster and mob", protocol.CastFailLineOfSight, func(t *testing.T) (*World, *playerState) {
			w, p := hubTestWorld(t, 2, 192, 200)
			w.terrain = wallTerrain()
			m := w.wildMobs[0]
			m.x, m.y, m.z = 208, 0, 200
			p.y = 0
			p.targetID, p.targetAuto = m.entityID, false
			w.tryCastSlot(p, 1, w.sortedPeerIDs())
			return w, p
		}},
		{"cooldown: Taunt Roar recast", protocol.CastFailCooldown, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
			p := ps[0]
			p.x, p.z = w.boss.x, w.boss.z-3
			w.tryCastSlot(p, 2, w.sortedPeerIDs())
			p.caster.Update(nil)
			if st, ok := p.caster.Status(p.classDef.Skills[1].ID); !ok || st.Cooldown <= 0 {
				t.Fatalf("Taunt Roar did not go on cooldown: %+v", st)
			}
			w.tryCastSlot(p, 2, w.sortedPeerIDs())
			return w, p
		}},
		{"global cooldown", protocol.CastFailGlobalCooldown, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
			ps[0].gcdTicks = 10
			w.tryCastSlot(ps[0], 1, w.sortedPeerIDs())
			return w, ps[0]
		}},
		{"no mana", protocol.CastFailNoMana, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
			_ = ps[0].sheet.SetBase("mana", 0)
			w.tryCastSlot(ps[0], 1, w.sortedPeerIDs())
			return w, ps[0]
		}},
		{"no energy: burst below 100", protocol.CastFailNoEnergy, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
			ps[0].energy = 0
			w.tryCastSlot(ps[0], 6, w.sortedPeerIDs())
			return w, ps[0]
		}},
		{"dead: cast input while dead", protocol.CastFailDead, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
			_ = ps[0].sheet.SetBase("health", 0)
			w.ApplyInput(ps[0].peerID, protocol.Input{Seq: 1, CastSlot: 1})
			w.Step()
			return w, ps[0]
		}},
		{"stunned", protocol.CastFailStunned, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
			if !w.applyEnemyEffect("test", "cc-stun", ps[0].sheet, ps[0], false) {
				t.Fatal("stun did not land")
			}
			w.tryCastSlot(ps[0], 1, w.sortedPeerIDs())
			return w, ps[0]
		}},
		{"silenced", protocol.CastFailSilenced, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2)
			if !w.applyEnemyEffect("test", "cc-silence", ps[0].sheet, ps[0], false) {
				t.Fatal("silence did not land")
			}
			w.tryCastSlot(ps[0], 1, w.sortedPeerIDs())
			return w, ps[0]
		}},
		{"invalid target: boss already dead", protocol.CastFailInvalidTarget, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
			_ = w.boss.sheet.SetBase("health", 0)
			w.tryCastSlot(ps[0], 1, w.sortedPeerIDs())
			return w, ps[0]
		}},
		{"safe zone: attacking inside Sanctuary Town", protocol.CastFailSafeZone, func(t *testing.T) (*World, *playerState) {
			w, p := hubTestWorld(t, 2, 0, 2)
			w.tryCastSlot(p, 1, w.sortedPeerIDs())
			return w, p
		}},
		{"potion cooldown", protocol.CastFailPotionCooldown, func(t *testing.T) (*World, *playerState) {
			w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
			ps[0].potionCDTicks = 100
			w.ApplyInput(ps[0].peerID, protocol.Input{Seq: 1, Flags: protocol.InputFlagUseHP})
			w.Step()
			return w, ps[0]
		}},
	}
	covered := make(map[uint8]bool)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, p := tc.run(t)
			got := castFails(w, p)
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("cast fail codes = %v, want [%d]", got, tc.want)
			}
			for _, te := range w.events {
				if te.ev.Kind == protocol.EventCastFail && te.ev.Label != castFailLabels[tc.want] {
					t.Fatalf("cast fail label %q, want %q", te.ev.Label, castFailLabels[tc.want])
				}
			}
			if p.cr.lastCastFail != tc.want {
				t.Fatalf("lastCastFail = %d, want %d", p.cr.lastCastFail, tc.want)
			}
		})
		covered[tc.want] = true
	}
	for code := range protocol.CastFailReasonCount {
		if !covered[code] {
			t.Errorf("reason code %d has no validation case", code)
		}
	}
}

// With a clear line of sight the same cast that the wall refuses goes through.
func TestCastValidationPassesWithClearLineOfSight(t *testing.T) {
	w, p := hubTestWorld(t, 2, 192, 200)
	hm := wallTerrain()
	clear(hm.Heights)
	w.terrain = hm
	m := w.wildMobs[0]
	m.x, m.y, m.z = 208, 0, 200
	p.y = 0
	p.targetID, p.targetAuto = m.entityID, false
	if !w.lineOfSight(p.x, p.y, p.z, m.x, m.y, m.z) {
		t.Fatal("flat terrain blocks line of sight")
	}
	w.tryCastSlot(p, 1, w.sortedPeerIDs())
	if got := castFails(w, p); len(got) != 0 {
		t.Fatalf("cast with clear line of sight failed: %v", got)
	}
	w.terrain = wallTerrain()
	if w.lineOfSight(p.x, p.y, p.z, m.x, m.y, m.z) {
		t.Fatal("10 m wall does not block line of sight")
	}
}

// activeEffect returns sheet's active effect name from source ("" = any source).
func activeEffect(sheet *stats.Sheet, name, source string) (stats.ActiveEffect, int) {
	var found stats.ActiveEffect
	n := 0
	for _, ae := range sheet.ActiveEffects() {
		if ae.Name == name && (source == "" || ae.Source == source) {
			found = ae
			n++
		}
	}
	return found, n
}

// Buffs and debuffs follow their stats.yaml stacking rules: stacks stop at the limit, a reapplication at the limit refreshes the duration, and by-source effects keep one stack group per source.
func TestEffectStackingLimitsAndRefresh(t *testing.T) {
	w, _ := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
	sheet := w.boss.sheet
	sunder := w.bundle.Effects["sunder-armor"]
	for range 5 {
		applyStackingEffect(sheet, "a", sunder)
	}
	ae, n := activeEffect(sheet, "sunder-armor", "")
	if n != 1 || ae.Stacks != sunder.Stacking.Limit || ae.Remaining != sunder.Steps {
		t.Fatalf("sunder after 5 applications: %d instances, %d stacks, %d remaining; want 1, %d, %d", n, ae.Stacks, ae.Remaining, sunder.Stacking.Limit, sunder.Steps)
	}
	for range 100 {
		sheet.Step()
	}
	if ae, _ = activeEffect(sheet, "sunder-armor", ""); ae.Remaining != sunder.Steps-100 {
		t.Fatalf("sunder remaining after 100 steps = %d", ae.Remaining)
	}
	// Same-source reapplication at the limit refreshes instead of stacking beyond it (another source too: sunder stacks by target).
	applyStackingEffect(sheet, "b", sunder)
	if ae, n = activeEffect(sheet, "sunder-armor", ""); n != 1 || ae.Stacks != sunder.Stacking.Limit || ae.Remaining != sunder.Steps {
		t.Fatalf("sunder refresh at limit: %d instances, %d stacks, %d remaining", n, ae.Stacks, ae.Remaining)
	}

	// Solar Burn stacks per source: two casters keep two groups of up to 3 stacks.
	burn := w.bundle.Effects["solar-burn"]
	for range 4 {
		applyStackingEffect(sheet, "a", burn)
		applyStackingEffect(sheet, "b", burn)
	}
	for _, src := range []string{"a", "b"} {
		if ae, n := activeEffect(sheet, "solar-burn", src); n != 1 || ae.Stacks != burn.Stacking.Limit {
			t.Fatalf("solar-burn from %s: %d instances, %d stacks, want 1 group of %d", src, n, ae.Stacks, burn.Stacking.Limit)
		}
	}

	// Player buffs (single-stack) refresh rather than duplicate.
	p := w.players[1]
	for range 3 {
		w.applyNamedBuff(p, "self", "aegis-shield")
	}
	if ae, n := activeEffect(p.sheet, "aegis-shield", ""); n != 1 || ae.Stacks != 1 {
		t.Fatalf("aegis-shield applied 3 times: %d instances, %d stacks", n, ae.Stacks)
	}
}

// PvP crowd control diminishes per kind: full, half, quarter duration, then 15 s immunity, and the window resets after resetSec without that kind.
func TestCrowdControlDiminishingReturns(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	victim := ps[1]
	stun := w.bundle.Effects["cc-stun"]
	dr := w.rules.CrowdControl.DiminishingReturns
	stunSteps := func() int {
		ae, n := activeEffect(victim.sheet, "cc-stun", "")
		if n == 0 {
			return 0
		}
		return ae.Remaining
	}
	for i, f := range dr.Factors {
		if !w.applyEnemyEffect("attacker", "cc-stun", victim.sheet, victim, false) {
			t.Fatalf("stun %d did not land", i+1)
		}
		if want := max(1, int(math.Round(float64(stun.Steps)*f))); stunSteps() != want {
			t.Fatalf("stun %d lasts %d steps, want %d (factor %.2f)", i+1, stunSteps(), want, f)
		}
		w.tick += 10
	}
	victim.sheet.RemoveEffectsByTag("status.cc.stun")
	if w.applyEnemyEffect("attacker", "cc-stun", victim.sheet, victim, false) || stunSteps() != 0 {
		t.Fatal("fourth stun inside the DR window must be immune")
	}
	sawImmune := false
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventDodge && te.ev.TargetID == uint32(victim.peerID) && te.ev.Label == "Immune" {
			sawImmune = true
		}
	}
	if !sawImmune {
		t.Fatal("DR immunity was not reported in the combat event stream")
	}
	// Other kinds keep their own DR.
	if !w.applyEnemyEffect("attacker", "cc-root", victim.sheet, victim, false) {
		t.Fatal("root blocked by stun DR")
	}
	if ae, _ := activeEffect(victim.sheet, "cc-root", ""); ae.Remaining != w.bundle.Effects["cc-root"].Steps {
		t.Fatalf("first root lasts %d steps, want full", ae.Remaining)
	}
	// Immunity ends after immunitySec.
	w.tick += uint64(w.secToTicks(dr.ImmunitySec))
	if !w.applyEnemyEffect("attacker", "cc-stun", victim.sheet, victim, false) || stunSteps() != stun.Steps {
		t.Fatalf("stun after the immunity window lasts %d steps, want full %d", stunSteps(), stun.Steps)
	}
	// A second stun after resetSec without stuns is at full duration again.
	w.tick += uint64(w.secToTicks(dr.ResetSec)) + 1
	if !w.applyEnemyEffect("attacker", "cc-stun", victim.sheet, victim, false) || stunSteps() != stun.Steps {
		t.Fatalf("stun after the reset window lasts %d steps, want full %d", stunSteps(), stun.Steps)
	}
	// PvE targets (no victim player) never diminish.
	mobSheet := w.boss.sheet
	for range 5 {
		w.applyCrowdControl("attacker", data.CCKindDef{ID: "stun", Effects: []string{"cc-stun"}}, stun, mobSheet, nil, false)
	}
	if ae, _ := activeEffect(mobSheet, "cc-stun", ""); ae.Remaining != stun.Steps {
		t.Fatalf("PvE stun lasts %d steps, want full", ae.Remaining)
	}
}

// Bosses ignore crowd control except the documented exceptions (slows, interrupts); non-boss enemies are stunned and rooted.
func TestBossesAreImmuneToCrowdControlWithExceptions(t *testing.T) {
	w, _ := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
	for _, kind := range w.rules.CrowdControl.Kinds {
		for _, eff := range kind.Effects {
			w.boss.sheet.RemoveEffectsByTag(kind.Tag)
			landed := w.applyEnemyEffect("attacker", eff, w.boss.sheet, nil, true)
			if want := w.rules.BossCCAllowed(kind.ID); landed != want || w.boss.sheet.HasTag(kind.Tag) != want {
				t.Fatalf("boss %s (%s): landed %v tagged %v, want %v", kind.ID, eff, landed, w.boss.sheet.HasTag(kind.Tag), want)
			}
		}
	}
	if !w.rules.BossCCAllowed("slow") || w.rules.BossCCAllowed("stun") {
		t.Fatal("documented boss exception list changed: slows must land, stuns must not")
	}
	sawBossImmune := false
	for _, te := range w.events {
		if te.ev.Kind == protocol.EventDodge && te.ev.TargetID == BossEntityID {
			if te.ev.Label != protocol.CCImmuneLabelBoss {
				t.Fatalf("boss crowd control immunity labelled %q, want %q", te.ev.Label, protocol.CCImmuneLabelBoss)
			}
			sawBossImmune = true
		}
	}
	if !sawBossImmune {
		t.Fatal("boss crowd control immunity missing from the combat event stream")
	}

	hw, p := hubTestWorld(t, 0, 150, 150)
	m := hw.wildMobs[0]
	if !hw.applyEnemyEffect(p.caster.Source, "cc-stun", m.sheet, nil, false) {
		t.Fatal("stun did not land on a wild mob")
	}
	if stop, _ := hw.enemyCC(m.sheet, &m.x, &m.z); !stop {
		t.Fatal("stunned wild mob still acts")
	}
	m.sheet.RemoveEffectsByTag("status.cc.stun")
	hw.applyEnemyEffect(p.caster.Source, "cc-root", m.sheet, nil, false)
	x, z := m.x, m.z
	stop, restore := hw.enemyCC(m.sheet, &m.x, &m.z)
	m.x += 3
	restore()
	if stop || m.x != x || m.z != z {
		t.Fatal("rooted wild mob moved")
	}
}

// Stuns and roots pin a player in place; roots still allow casting.
func TestCrowdControlBlocksPlayerMovement(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	p := ps[0]
	w.applyEnemyEffect("attacker", "cc-root", p.sheet, p, false)
	x, z := p.x, p.z
	for i := range 5 {
		w.ApplyInput(p.peerID, protocol.Input{Seq: uint32(i + 1), MoveX: 1})
		w.Step()
	}
	if p.x != x || p.z != z {
		t.Fatalf("rooted player moved from (%.2f,%.2f) to (%.2f,%.2f)", x, z, p.x, p.z)
	}
	if w.ccCastBlock(p) != 0 {
		t.Fatal("root must not block casting")
	}
	p.sheet.RemoveEffectsByTag("status.cc.root")
	w.ApplyInput(p.peerID, protocol.Input{Seq: 9, MoveX: 1})
	w.Step()
	if p.x == x {
		t.Fatal("player did not move after the root ended")
	}
}

// Every ordered element pair triggers exactly its combat_rules.yaml reaction, with the reaction's damage multiplier, and each reaction respects its per-target internal cooldown.
func TestElementalReactionsEveryPairAndICD(t *testing.T) {
	w, _ := newEncounterTestWorld(t, 0, data.DiffNormal, 0)
	elems := []uint8{protocol.ElementEmber, protocol.ElementFrost, protocol.ElementStorm, protocol.ElementGale}
	labels := map[string]bool{ReactionSteamburst: false, ReactionFlashfire: false, ReactionBrittlecharge: false, ReactionGalespread: false}
	if len(w.rules.Reactions) < 4 {
		t.Fatalf("%d reactions, want at least 4", len(w.rules.Reactions))
	}
	target := uint32(1000)
	for _, aura := range elems {
		for _, in := range elems {
			target++
			if aura == in {
				if ne, bonus, label, _ := w.reactWithICD(target, aura, in, 100, 1); ne != aura || bonus != 0 || label != "" {
					t.Fatalf("same element %d reacted: %d %.0f %q", aura, ne, bonus, label)
				}
				continue
			}
			_, rule := reactionRuleFor(w.rules, aura, in)
			if rule == nil {
				t.Fatalf("no reaction for %s + %s", elementName(aura), elementName(in))
			}
			ne, bonus, label, eff := w.reactWithICD(target, aura, in, 100, 1)
			if ne != protocol.ElementNone || bonus != math.Round(100*rule.DamageMult) || label != rule.Label || eff != rule.ApplyEffect {
				t.Fatalf("%s + %s = (%d, %.0f, %q, %q), want consumed aura, %.0f, %q, %q", elementName(aura), elementName(in), ne, bonus, label, eff, math.Round(100*rule.DamageMult), rule.Label, rule.ApplyEffect)
			}
			if _, known := labels[label]; !known {
				t.Fatalf("unexpected reaction label %q", label)
			}
			labels[label] = true
			if rule.ICDSec <= 0 {
				t.Fatalf("%s has no internal cooldown", rule.ID)
			}
			// Inside the ICD the same reaction on the same target only re-applies the aura.
			if ne, bonus, _, _ := w.reactWithICD(target, aura, in, 100, 1); bonus != 0 || ne != in {
				t.Fatalf("%s reacted again inside its ICD (aura %d, bonus %.0f)", rule.ID, ne, bonus)
			}
			// Another target is unaffected by this target's ICD.
			if _, bonus, _, _ := w.reactWithICD(target+5000, aura, in, 100, 1); bonus == 0 {
				t.Fatalf("%s ICD leaked to another target", rule.ID)
			}
			w.tick += uint64(w.secToTicks(rule.ICDSec)) - 1
			if _, bonus, _, _ := w.reactWithICD(target, aura, in, 100, 1); bonus != 0 {
				t.Fatalf("%s reacted one tick before its ICD ended", rule.ID)
			}
			w.tick++
			if _, bonus, _, _ := w.reactWithICD(target, aura, in, 100, 1); bonus == 0 {
				t.Fatalf("%s did not react after its ICD", rule.ID)
			}
			w.tick += uint64(w.secToTicks(10))
		}
	}
	for label, seen := range labels {
		if !seen {
			t.Errorf("reaction %s never triggered", label)
		}
	}
	w.pruneReactionICD()
	if len(w.reactionICD) != 0 {
		t.Fatalf("%d expired ICD entries survived pruning", len(w.reactionICD))
	}
}

// A live reaction deals its bonus damage, applies its effect and reaches the combat event stream.
func TestElementalReactionAppearsInTheCombatEventStream(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2)
	p := ps[0]
	w.boss.element = protocol.ElementEmber
	before := w.boss.sheet.Value("health")
	w.applyElementalHit(p, protocol.ElementStorm, elementalTarget{entityID: BossEntityID, x: w.boss.x, z: w.boss.z, sheet: w.boss.sheet, elem: &w.boss.element, elemTicks: &w.boss.elementTicks, hittingBoss: true}, 100)
	var ev *protocol.CombatEvent
	for i := range w.events {
		if w.events[i].ev.Kind == protocol.EventReaction {
			ev = &w.events[i].ev
		}
	}
	if ev == nil || ev.Label != ReactionFlashfire || ev.SourcePeer != uint32(p.peerID) || ev.TargetID != BossEntityID || ev.Value <= 0 {
		t.Fatalf("reaction event = %+v", ev)
	}
	if lost := before - w.boss.sheet.Value("health"); lost != float64(ev.Value) {
		t.Fatalf("boss lost %.0f, event says %d", lost, ev.Value)
	}
	if !w.boss.sheet.HasTag("status.debuff.sunder") || w.boss.element != protocol.ElementNone {
		t.Fatalf("Flashfire did not apply Sunder Armor / consume the aura (aura %d)", w.boss.element)
	}
}

// Tab orders the hostiles inside the camera's front cone nearest first, and falls back to every hostile nearest first when none is in front.
func TestTabTargetOrderPrefersNearestHostileInFrontOfCamera(t *testing.T) {
	// Camera yaw 0 looks down -Z.
	cands := []tabCandidate{
		{id: 4, x: 8, z: -1},  // off to the side (83 degrees from forward)
		{id: 3, x: 0, z: 3},   // behind, though nearest
		{id: 2, x: 0, z: -10}, // in front, far
		{id: 1, x: 0, z: -5},  // in front, near
		{id: 5, x: 3, z: -4},  // in front, same distance as 1: the lower ID first
	}
	cases := []struct {
		name string
		yaw  float32
		want []uint32
	}{
		{"looking down -Z", 0, []uint32{1, 5, 2}},
		{"looking down +Z", math.Pi, []uint32{3}},
		{"nothing in front falls back to nearest first", math.Pi / 2, []uint32{3, 1, 5, 4, 2}},
	}
	for _, tc := range cases {
		got := tabTargetOrder(0, 0, tc.yaw, cands)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: order %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Pressing Tab in the open world steps through the wild mobs in front of the camera, nearest first, and wraps around.
func TestTabTargetCyclesOpenWorldMobsInFrontOfCamera(t *testing.T) {
	w, p := hubTestWorld(t, 0, 150, 150)
	if len(w.wildMobs) < 3 {
		t.Fatalf("need 3 wild mobs, have %d", len(w.wildMobs))
	}
	for _, m := range w.wildMobs {
		m.x, m.z = 500, 500 // out of Tab range
	}
	near, far, behind := w.wildMobs[0], w.wildMobs[1], w.wildMobs[2]
	near.x, near.z = 150, 144
	far.x, far.z = 151, 130
	behind.x, behind.z = 150, 152
	for _, m := range w.wildMobs {
		m.camp.X, m.camp.Z = m.x, m.z // home where placed, so nothing walks back to camp mid-test
	}
	p.targetID = 0
	var seen []uint32
	for i := range 3 {
		w.ApplyInput(p.peerID, protocol.Input{Seq: uint32(i + 1), Yaw: 0, Flags: protocol.InputFlagTabTarget})
		w.Step()
		seen = append(seen, p.targetID)
	}
	if want := []uint32{near.entityID, far.entityID, near.entityID}; !slices.Equal(seen, want) {
		t.Fatalf("Tab targets %v, want %v (near, far, wrap to near; never the mob behind %d)", seen, want, behind.entityID)
	}
}
