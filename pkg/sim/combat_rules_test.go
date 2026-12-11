package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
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

// expectHit checks that p lost exactly want health since before, or dodged (dodge rolls are part of the damage pipeline).
func expectHit(t *testing.T, w *World, p *playerState, before, want float64) {
	t.Helper()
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

func TestOpenWorldDeathRevivesAtTheTownGraveyard(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 2)
	p := ps[0]
	w.returnToHub()
	p.x, p.z = 120, 120
	_ = p.sheet.SetBase("health", 0)
	delay := w.secToTicks(hubRespawnSec)
	for range delay {
		w.Step()
	}
	if hp(p) > 0 {
		t.Fatal("open-world death revived before the respawn delay elapsed")
	}
	w.Step()
	if want := math.Round(p.maxHealth * hubRespawnPct); hp(p) != want {
		t.Fatalf("graveyard revive health = %.0f, want %.0f", hp(p), want)
	}
	if p.x != hubGraveyardX || p.z != hubGraveyardZ || !w.inTownSafePoint(p.x, p.z) {
		t.Fatalf("revived at (%.1f,%.1f), want the town graveyard (%.1f,%.1f) inside the safe zone", p.x, p.z, hubGraveyardX, hubGraveyardZ)
	}
}

func TestHubReturnClearsDifficultyAndEnrage(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffMythicPlus, 2)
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
