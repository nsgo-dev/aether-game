package sim

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const rewardTestFightTicks = 600

func TestVictoryWaitsForPartySave(t *testing.T) {
	w, ps := newEncounterTestWorld(t, 0, data.DiffNormal, 0, 2)
	store := &batchFailStore{MemoryStore: progression.NewMemoryStore()}
	q := progression.NewSaveQueue(store)
	w.SetStore(q)
	q.Hold(ps[1].name)
	t.Cleanup(func() {
		q.Release(ps[1].name)
		_ = q.Close()
	})
	w.encounterTicks = rewardTestFightTicks
	for _, p := range ps {
		fullParticipation(p)
	}
	_ = w.boss.sheet.SetBase("health", 0)
	w.Step()
	if !q.Queued(ps[0].name) || !q.Queued(ps[1].name) {
		t.Fatal("the whole party must be queued on the kill tick")
	}
	leader := ps[0].peerID
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdReturnHub})
	for i := 1; i <= w.tickRate*3; i++ {
		w.ApplyInput(leader, protocol.Input{Seq: uint32(i), MoveX: 1, Flags: protocol.InputFlagRestart})
		w.Step()
		snap := w.Snapshot()
		if snap.Zone != protocol.ZoneDungeon || snap.EncounterState == protocol.EncounterVictory || snap.Boss.HP != 0 || len(w.DrainProfileUpdates()) != 0 {
			t.Fatal("published or reset the victory before the party save")
		}
		for _, ev := range snap.Events {
			if ev.Kind == protocol.EventLootDrop {
				t.Fatal("published loot before the party save")
			}
		}
		if ack, ok := snapshotAck(t, w, leader); !ok || ack.Seq != uint32(i) || ack.Speed != 0 {
			t.Fatalf("input stalled during settlement: %+v", ack)
		}
	}
	if got := len(w.DrainDirectChats()); got != len(ps) {
		t.Fatalf("slow save notices = %d, want one per player", got)
	}
	if _, ok, err := store.Load(ps[0].name); err != nil || ok {
		t.Fatalf("partial party write: found=%v err=%v", ok, err)
	}
	store.setFail(100)
	q.Release(ps[1].name)
	if err := q.Flush(); err == nil {
		t.Fatal("expected the party batch to fail")
	}
	w.Step()
	if w.Snapshot().EncounterState == protocol.EncounterVictory || len(w.DrainProfileUpdates()) != 0 {
		t.Fatal("published the victory after a failed write")
	}
	store.setFail(0)
	if err := q.Flush(); err != nil {
		t.Fatal(err)
	}
	w.Step()
	updates := w.DrainProfileUpdates()
	loot := make(map[uint32]int)
	for _, ev := range w.Snapshot().Events {
		if ev.Kind == protocol.EventLootDrop {
			loot[ev.SourcePeer]++
		}
	}
	for _, p := range ps {
		saved, ok, err := store.Load(p.name)
		if err != nil || !ok || saved.Clears != 1 || updates[p.peerID].LastClear == nil || loot[uint32(p.peerID)] != 1 {
			t.Fatalf("incomplete settlement for %s: saved=%v clears=%d err=%v", p.name, ok, saved.Clears, err)
		}
	}
	q.Hold(ps[1].name)
	w.persistProfileNow(ps[1])
	for range w.tickRate {
		w.Step()
		if w.Snapshot().EncounterState != protocol.EncounterVictory {
			t.Fatal("a later save hid the settlement")
		}
	}
	// Other updates (including achievement unlocks) can legitimately follow a clear.
	for _, p := range ps {
		if p.profile.Clears != 1 || p.profile.Gold != int(updates[p.peerID].Gold) || p.profile.XP != int(updates[p.peerID].XP) {
			t.Fatalf("replayed rewards for %s", p.name)
		}
	}
	for _, ev := range w.Snapshot().Events {
		if ev.Kind == protocol.EventLootDrop {
			t.Fatal("replayed loot after the original events expired")
		}
	}
}

// fullParticipation marks p as present, alive and contributing for the whole rewardTestFightTicks fight.
func fullParticipation(p *playerState) {
	p.part = encounterParticipation{presentTicks: rewardTestFightTicks, aliveTicks: rewardTestFightTicks}
	p.damageDone = 500
}

// forceBossKill ends the current encounter in victory after a rewardTestFightTicks fight, after setup has adjusted participation, and pays out rewards.
func forceBossKill(w *World, setup func()) {
	w.encounterTicks = rewardTestFightTicks
	for _, p := range w.players {
		fullParticipation(p)
	}
	if setup != nil {
		setup()
	}
	_ = w.boss.sheet.SetBase("health", 0)
	w.encounterState = protocol.EncounterVictory
	w.awardVictoryRewards()
}

func enterInstance(w *World, peer netplay.PeerID, arg uint8) {
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: arg})
}

func TestRaidBossLootGatedByWeeklyLockout(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader]

	enterInstance(w, leader, protocol.InstanceActEnterRaidBase+0*4+data.DiffNormal)
	if w.Zone() != protocol.ZoneDungeon || w.EncounterIndex() != data.RaidWingStart {
		t.Fatalf("expected Raid Boss 1, zone=%d enc=%d", w.Zone(), w.EncounterIndex())
	}
	gold := p.profile.Gold
	forceBossKill(w, nil)
	if p.profile.Gold <= gold || p.lastClear == nil || p.lastClear.GoldGained == 0 || len(p.lastClear.Drops) == 0 {
		t.Fatalf("first kill should pay gold and loot: gold %d->%d clear=%+v", gold, p.profile.Gold, p.lastClear)
	}
	if p.profile.RaidDefeatedCount(data.DiffNormal) != 1 {
		t.Fatal("first kill should save the boss to the weekly lockout")
	}
	weekly := p.profile.Instance.WeeklyClears

	// Retry re-kills the same boss: no loot, no gold, no weekly progress, only the shard token.
	_ = w.resetEncounter()
	gold = p.profile.Gold
	valor := p.profile.Economy.Valor
	forceBossKill(w, nil)
	if p.profile.Gold != gold || p.profile.Economy.Valor != valor || p.profile.Instance.WeeklyClears != weekly {
		t.Fatalf("repeat kill must not pay gold/currency/weekly progress: gold %d->%d valor %d->%d weekly %d->%d", gold, p.profile.Gold, valor, p.profile.Economy.Valor, weekly, p.profile.Instance.WeeklyClears)
	}
	if len(p.lastClear.Drops) != 1 || p.lastClear.Drops[0].ItemID != "aether-shard" || p.lastClear.GoldGained != 0 {
		t.Fatalf("repeat kill should show only the shard token, got %+v", p.lastClear)
	}

	// Entry follows the same lockout: the killed boss cannot be re-entered, the next one can.
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdReturnHub})
	enterInstance(w, leader, protocol.InstanceActEnterRaidBase+0*4+data.DiffNormal)
	if w.Zone() != protocol.ZoneHub || !strings.Contains(rendered(w.dirtyProfiles[leader]), "已锁定") {
		t.Fatalf("locked boss entry must be refused, zone=%d notice=%q", w.Zone(), w.dirtyProfiles[leader])
	}
	enterInstance(w, leader, protocol.InstanceActEnterRaidBase+0*4+data.DiffHeroic)
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatal("the lockout is per difficulty: Heroic Boss 1 must be open")
	}
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdReturnHub})
	enterInstance(w, leader, protocol.InstanceActEnterRaidResumeBase+data.DiffNormal)
	if w.Zone() != protocol.ZoneDungeon || w.EncounterIndex() != data.RaidWingStart+1 {
		t.Fatalf("resume should open the first unkilled boss, zone=%d enc=%d", w.Zone(), w.EncounterIndex())
	}
}

func TestRaidLockoutResetIsPaidAndCapped(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader]
	enterInstance(w, leader, protocol.InstanceActEnterRaidBase+0*4+data.DiffNormal)
	forceBossKill(w, nil)

	p.profile.Gold = progression.RaidLockoutResetCost - 1
	enterInstance(w, leader, protocol.InstanceActResetRaid)
	if p.profile.RaidDefeatedCount(data.DiffNormal) != 1 {
		t.Fatal("reset without enough gold must keep the lockout")
	}
	p.profile.Gold = progression.RaidLockoutResetCost
	enterInstance(w, leader, protocol.InstanceActResetRaid)
	if p.profile.RaidDefeatedCount(data.DiffNormal) != 0 || p.profile.Gold != 0 {
		t.Fatalf("paid reset should clear the lockout and charge gold, count=%d gold=%d", p.profile.RaidDefeatedCount(data.DiffNormal), p.profile.Gold)
	}
	_ = w.resetEncounter()
	forceBossKill(w, nil)
	p.profile.Gold = progression.RaidLockoutResetCost * 2
	enterInstance(w, leader, protocol.InstanceActResetRaid)
	if p.profile.RaidDefeatedCount(data.DiffNormal) != 1 {
		t.Fatal("a second reset in the same week must be refused")
	}
}

func TestBossRewardsRequireParticipation(t *testing.T) {
	const leader, late, dead, idle netplay.PeerID = 1, 2, 3, 4
	w := newLeaderTestWorld(t, leader, late, dead, idle)
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatal("expected to enter wing 0")
	}
	gold := map[netplay.PeerID]int{}
	for id, p := range w.players {
		gold[id] = p.profile.Gold
	}
	forceBossKill(w, func() {
		w.players[late].part.presentTicks = rewardTestFightTicks / 10 // joined in the last tenth of the fight
		w.players[dead].part.aliveTicks = rewardTestFightTicks / 10   // dead for 90% of the fight
		w.players[idle].damageDone = 0                                // seated and alive but did nothing
		w.players[idle].damageTaken = 400                             // standing in boss swings is not a contribution
	})
	if w.players[leader].profile.Gold <= gold[leader] {
		t.Fatal("the participating leader should be rewarded")
	}
	for _, id := range []netplay.PeerID{late, dead, idle} {
		p := w.players[id]
		if p.profile.Gold != gold[id] || p.profile.DungeonClears["aether-spire:0"] != 0 {
			t.Fatalf("peer %d leeched rewards: gold %d->%d clears=%d", id, gold[id], p.profile.Gold, p.profile.DungeonClears["aether-spire:0"])
		}
		if p.lastClear == nil || p.lastClear.GoldGained != 0 || !strings.Contains(rendered(w.dirtyProfiles[id]), "未获得首领奖励") {
			t.Fatalf("peer %d should see an empty settlement and the reason, clear=%+v notice=%q", id, p.lastClear, w.dirtyProfiles[id])
		}
	}
}

func TestParticipationTrackedDuringFight(t *testing.T) {
	const leader, late netplay.PeerID = 1, 2
	w := newLeaderTestWorld(t, leader)
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	for range 40 {
		w.Step()
	}
	if err := w.AddPlayer(late, "迟到者", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	for range 10 {
		w.Step()
	}
	lp, pp := w.players[leader], w.players[late]
	if lp.part.presentTicks != w.encounterTicks || pp.part.presentTicks != 10 {
		t.Fatalf("present ticks leader=%d late=%d encounter=%d", lp.part.presentTicks, pp.part.presentTicks, w.encounterTicks)
	}
	pp.damageDone = 100
	if ok, _ := w.rewardEligible(pp); ok {
		t.Fatal("a player seated for 10 of 50 ticks must not be eligible")
	}
}

func TestAscentRequiresOwnedKeystoneForThatDungeon(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader]

	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+1*4+data.DiffAscent)
	if w.Zone() != protocol.ZoneHub || !strings.Contains(rendered(w.dirtyProfiles[leader]), "钥石") {
		t.Fatalf("M+ without a keystone must be refused, zone=%d notice=%q", w.Zone(), w.dirtyProfiles[leader])
	}
	enterInstance(w, leader, protocol.InstanceActSelectKeyBase+15)
	if p.profile.ActiveKeystoneLevel() != 0 {
		t.Fatal("selecting a keystone level must not create a keystone")
	}

	p.profile.GrantKeystone(6, 2)
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+1*4+data.DiffAscent)
	if w.Zone() != protocol.ZoneHub {
		t.Fatal("a keystone only opens its own dungeon")
	}
	enterInstance(w, leader, protocol.InstanceActSelectKeyBase+15)
	if p.profile.ActiveKeystoneLevel() != 6 {
		t.Fatalf("selection must cap at the owned +6, got %d", p.profile.ActiveKeystoneLevel())
	}
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+2*4+data.DiffAscent)
	if w.Zone() != protocol.ZoneDungeon || w.keystoneLevel != 6 || !w.rewards.run.active {
		t.Fatalf("owned keystone should start a +6 run, zone=%d key=%d run=%+v", w.Zone(), w.keystoneLevel, w.rewards.run)
	}
	if snap := w.Snapshot(); !snap.KeystoneRun || snap.KeystoneLimit == 0 {
		t.Fatalf("snapshot should carry the keystone timer, got run=%v limit=%d", snap.KeystoneRun, snap.KeystoneLimit)
	}

	// Portal / difficulty switching cannot bypass the rules either.
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdReturnHub})
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: data.DiffAscent})
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if w.Zone() != protocol.ZoneHub {
		t.Fatal("entering another dungeon on M+ difficulty must be refused")
	}
}

func TestKeystoneTimedClearUpgradesAndRetryPaysNothing(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader]
	p.profile.GrantKeystone(5, 0)
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffAscent)
	if !w.rewards.run.active {
		t.Fatal("expected an active keystone run")
	}
	gold := p.profile.Gold
	forceBossKill(w, nil) // the kill lands at once, well inside 60% of the timer
	if lvl, _, _ := p.profile.Keystone(); lvl != 8 {
		t.Fatalf("a fast timed clear should upgrade +5 by 3 to +8, got +%d", lvl)
	}
	if p.profile.Instance.BestKeyLevel != 5 || p.profile.Gold <= gold {
		t.Fatalf("timed clear should record +5 and pay loot, best=%d gold %d->%d", p.profile.Instance.BestKeyLevel, gold, p.profile.Gold)
	}

	_ = w.resetEncounter()
	gold = p.profile.Gold
	forceBossKill(w, nil)
	if p.profile.Gold != gold {
		t.Fatalf("re-killing after the run finished must not pay M+ loot, gold %d->%d", gold, p.profile.Gold)
	}
	if lvl, _, _ := p.profile.Keystone(); lvl != 8 {
		t.Fatalf("a finished run must not settle the key twice, got +%d", lvl)
	}
}

// The keystone timer is a margin over the boss's effective (Mythic Ascent-scaled) enrage, not over the unscaled base enrage, so running over the timer is reachable before the enrage settles the fight.
func TestKeystoneTimerTracksTheScaledEnrage(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	w.players[leader].profile.GrantKeystone(5, 0)
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffAscent)
	r := w.rewards.run
	if !r.active {
		t.Fatal("expected an active keystone run")
	}
	enrage := w.bossEnrageLimitSec()
	base := float64(w.currentEncounter().EnrageSec)
	// The wing's trash packs and mini-boss add a fixed allowance per stage on top of the final boss's margin.
	route := wingRouteTimerSec(w.currentEncounter())
	if route <= 0 {
		t.Fatal("a 5-player wing should add a route allowance to the keystone timer")
	}
	if want := math.Round(enrage*keystoneTimerMult + route); r.limitSec != want {
		t.Fatalf("keystone limit %.0fs, want %.0fs (1.15x the %.0fs scaled enrage + %.0fs route)", r.limitSec, want, enrage, route)
	}
	if boss := r.limitSec - route; boss <= enrage || boss >= base {
		t.Fatalf("keystone boss share %.0fs should sit just above the %.0fs scaled enrage, below the %.0fs base", boss, enrage, base)
	}
}

// Retry (InputFlagRestart) after a won fight must not re-open a boss the kill just locked, or a keystone run that already settled: each re-kill would pay locked-kill shards and boss-kill quest credit again.
func TestRetryRefusedOnLockedBossAndSettledKeystone(t *testing.T) {
	const leader netplay.PeerID = 1
	restart := func(w *World) {
		if w.Snapshot().Players[0].CombatFlags&protocol.CombatFlagRetryLocked == 0 {
			t.Fatal("the settlement must tell the leader that retry is locked")
		}
		w.ApplyInput(leader, protocol.Input{Flags: protocol.InputFlagRestart})
		w.Step()
	}

	w := newLeaderTestWorld(t, leader)
	enterInstance(w, leader, protocol.InstanceActEnterRaidBase+0*4+data.DiffNormal)
	forceBossKill(w, nil)
	restart(w)
	if w.encounterState != protocol.EncounterVictory {
		t.Fatal("a raid boss locked by the kill must not be reset for another kill")
	}

	w = newLeaderTestWorld(t, leader)
	w.players[leader].profile.GrantKeystone(5, 0)
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffAscent)
	forceBossKill(w, nil)
	restart(w)
	if w.encounterState != protocol.EncounterVictory {
		t.Fatal("a settled keystone run must not be reset for another kill")
	}
}

func TestKeystoneOvertimeAndAbandonDeplete(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader]

	p.profile.GrantKeystone(5, 0)
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffAscent)
	w.tick += uint64(w.rewards.run.limitSec+5) * uint64(w.tickRate)
	forceBossKill(w, nil)
	if lvl, _, _ := p.profile.Keystone(); lvl != 4 || p.profile.Instance.BestKeyLevel != 0 {
		t.Fatalf("an over-time clear should deplete +5 to +4 without a timed record, got +%d best=%d", lvl, p.profile.Instance.BestKeyLevel)
	}

	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdReturnHub})
	p.profile.GrantKeystone(7, 1)
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+1*4+data.DiffAscent)
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdReturnHub})
	if lvl, wing, _ := p.profile.Keystone(); lvl != 6 || wing != 1 {
		t.Fatalf("recalling out of a run should deplete +7 to +6 and keep the dungeon, got +%d wing %d", lvl, wing)
	}

	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+1*4+data.DiffAscent)
	w.RemovePlayer(leader)
	snap, ok, err := w.store.Load(p.name)
	if err != nil || !ok || snap.Instance.KeystoneLevel != 5 {
		t.Fatalf("the owner leaving mid-run should persist a depleted +5 key, ok=%v err=%v key=%d", ok, err, snap.Instance.KeystoneLevel)
	}
}

func TestMythicDungeonClearGrantsStarterKeystoneAndLocks(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader]
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffMythic)
	forceBossKill(w, nil)
	if lvl, _, ok := p.profile.Keystone(); !ok || lvl != progression.MinKeystoneLevel {
		t.Fatalf("a Mythic clear should grant a +2 keystone, got +%d ok=%v", lvl, ok)
	}
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdReturnHub})
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffMythic)
	if w.Zone() != protocol.ZoneHub {
		t.Fatal("a looted Mythic dungeon is locked for the rest of the week")
	}
	enterInstance(w, leader, protocol.InstanceActEnterDungeonBase+0*4+data.DiffHeroic)
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatal("Heroic dungeons have no weekly lockout")
	}
}

func TestCyclesRollOverForOnlinePlayers(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader]
	now := time.Now()
	w.SetClock(func() time.Time { return now })

	p.profile.Instance.RaidBossMask[data.DiffNormal] = 0b011
	p.profile.Instance.RaidChestClaimed = true
	p.profile.Instance.RaidResetsUsed = 1
	p.profile.DailyRandomClaimed = true
	p.profile.DailyBonusClaimed = true
	p.profile.EnsureRealmWeeklyCycle(now)
	p.profile.Realm.WeeklyRankClaimed = true

	interval := DefaultTickRate * cycleCheckIntervalSec
	for range interval {
		w.Step()
	}
	if p.profile.Instance.RaidBossMask[data.DiffNormal] == 0 || !p.profile.Realm.WeeklyRankClaimed {
		t.Fatal("nothing may reset before the clock rolls over")
	}

	now = now.AddDate(0, 0, 1)
	for range interval {
		w.Step()
	}
	if p.profile.DailyRandomClaimed || p.profile.DailyBonusClaimed {
		t.Fatal("daily claims should reset at UTC midnight while online")
	}

	now = now.AddDate(0, 0, 7)
	_ = w.DrainProfileUpdates()
	for range interval {
		w.Step()
	}
	in := p.profile.Instance
	if in.RaidBossMask != [4]uint8{} || in.RaidChestClaimed || in.RaidResetsUsed != 0 || p.profile.Realm.WeeklyRankClaimed {
		t.Fatalf("weekly state should reset while online: instance=%+v rankClaimed=%v", in, p.profile.Realm.WeeklyRankClaimed)
	}
	up, ok := w.DrainProfileUpdates()[leader]
	if !ok || !strings.Contains(up.LastNotice, "新的一周") {
		t.Fatalf("the player should be told about the weekly reset, got ok=%v notice=%q", ok, up.LastNotice)
	}
}

func TestWeeklyLeaderboardClaimFreesUpNextWeek(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	p := w.players[leader].profile
	if _, _, err := p.ClaimWeeklyLeaderboardReward(3); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if _, _, err := p.ClaimWeeklyLeaderboardReward(3); err == nil {
		t.Fatal("second claim in the same week must fail")
	}
	if !p.EnsureRealmWeeklyCycle(time.Now().AddDate(0, 0, 7)) || p.Realm.WeeklyRankClaimed {
		t.Fatal("the claim should clear on the next ISO week")
	}
}

func TestWildKillCreditSharedWithTaggersAndParty(t *testing.T) {
	const tagger, finisher, partyMate, bystander, farTagger netplay.PeerID = 1, 2, 3, 4, 5
	w := newLeaderTestWorld(t, tagger, finisher, partyMate, bystander)
	if err := w.AddPlayer(farTagger, "远方旅人", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	m := w.wildMobs[0]
	for _, p := range w.players {
		p.x, p.z = m.x+3, m.z+3
	}
	w.players[farTagger].x = m.x + wildKillCreditRange + 20
	// A real party lists each other as human members on both rosters.
	w.players[tagger].profile.CreateParty(0, 0)
	w.players[tagger].profile.Party.Members = append(w.players[tagger].profile.Party.Members, progression.PartyMemberRecord{Name: w.players[partyMate].name, Human: true})
	w.players[partyMate].profile.CreateParty(0, 0)
	w.players[partyMate].profile.Party.Members = append(w.players[partyMate].profile.Party.Members, progression.PartyMemberRecord{Name: w.players[tagger].name, Human: true})
	m.threat = map[netplay.PeerID]float64{tagger: 40, finisher: 15, farTagger: 30}
	m.lastAttacker = finisher

	gold := map[netplay.PeerID]int{}
	for id, p := range w.players {
		gold[id] = p.profile.Gold
	}
	w.awardWildMobKill(m)
	for _, id := range []netplay.PeerID{tagger, finisher, partyMate} {
		if w.players[id].profile.Gold < gold[id]+m.camp.Gold {
			t.Fatalf("peer %d should share kill credit: gold %d->%d", id, gold[id], w.players[id].profile.Gold)
		}
	}
	for _, id := range []netplay.PeerID{bystander, farTagger} {
		if w.players[id].profile.Gold != gold[id] {
			t.Fatalf("peer %d must not get credit: gold %d->%d", id, gold[id], w.players[id].profile.Gold)
		}
	}
}

// TestWildKillCreditIgnoresOneSidedAndCompanionLinks covers the leech paths: a stranger named like the tagger's AI companion, and a kicked member whose own roster still lists the tagger, get no share of the kill.
func TestWildKillCreditIgnoresOneSidedAndCompanionLinks(t *testing.T) {
	const tagger, namesake, kicked netplay.PeerID = 1, 2, 3
	w := newLeaderTestWorld(t, tagger, namesake, kicked)
	m := w.wildMobs[0]
	for _, p := range w.players {
		p.x, p.z = m.x+3, m.z+3
	}
	tp := w.players[tagger].profile
	tp.CreateParty(0, 0)
	// The tagger recruited an AI companion whose display name matches the namesake's character.
	tp.Party.Members = append(tp.Party.Members, progression.PartyMemberRecord{Name: w.players[namesake].name, Realm: progression.AICompanionRealm})
	np := w.players[namesake].profile
	np.CreateParty(0, 0)
	np.Party.Members = append(np.Party.Members, progression.PartyMemberRecord{Name: w.players[tagger].name, Human: true})
	// The kicked player's roster still names the tagger, but the tagger's roster no longer names them.
	kp := w.players[kicked].profile
	kp.CreateParty(0, 0)
	kp.Party.Members = append(kp.Party.Members, progression.PartyMemberRecord{Name: w.players[tagger].name, Human: true})
	m.threat = map[netplay.PeerID]float64{tagger: 40}
	m.lastAttacker = tagger

	gold := map[netplay.PeerID]int{}
	for id, p := range w.players {
		gold[id] = p.profile.Gold
	}
	w.awardWildMobKill(m)
	if w.players[tagger].profile.Gold < gold[tagger]+m.camp.Gold {
		t.Fatalf("tagger should be credited: gold %d->%d", gold[tagger], w.players[tagger].profile.Gold)
	}
	for _, id := range []netplay.PeerID{namesake, kicked} {
		if w.players[id].profile.Gold != gold[id] {
			t.Fatalf("peer %d must not leech the kill: gold %d->%d", id, gold[id], w.players[id].profile.Gold)
		}
	}
}

func TestWorldBossRespawnsAfterMinutes(t *testing.T) {
	const leader netplay.PeerID = 1
	w := newLeaderTestWorld(t, leader)
	var boss, regular *wildMobState
	for _, m := range w.wildMobs {
		switch {
		case isWorldBossCamp(m.camp) && boss == nil:
			boss = m
		case m.camp.Kind != 4 && regular == nil:
			regular = m
		}
	}
	if boss == nil || regular == nil {
		t.Fatal("expected a world boss and a regular camp")
	}
	for _, m := range []*wildMobState{boss, regular} {
		_ = m.sheet.SetBase("health", 0)
		m.fullHP = false
		m.threat = map[netplay.PeerID]float64{leader: 1}
	}
	w.Step()
	if boss.respawnTicks < w.secToTicks(300) {
		t.Fatalf("world boss should respawn after minutes, got %d ticks", boss.respawnTicks)
	}
	if regular.respawnTicks != w.secToTicks(wildMobRespawnSec) {
		t.Fatalf("regular mobs keep the short respawn, got %d ticks", regular.respawnTicks)
	}
}
