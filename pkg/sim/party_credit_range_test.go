package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// TestPartyMembersShareWildKillCreditWithinPartyCreditRange checks the party rule for overworld kills: a party member who did not touch the monster gets its XP and kill quest credit when within PartyCreditRange (50 m) of the kill, and nothing from 55 m away.
func TestPartyMembersShareWildKillCreditWithinPartyCreditRange(t *testing.T) {
	const tagger, near, far netplay.PeerID = 1, 2, 3
	w := newLeaderTestWorld(t, tagger, near, far)
	m := wildMobByCamp(t, w, "mob-slime-e1")
	if m.packFollower || isWorldBossCamp(m.camp) {
		t.Fatal("mob-slime-e1's first monster must be its pack leader")
	}
	w.players[tagger].x, w.players[tagger].z = m.x+3, m.z
	w.players[near].x, w.players[near].z = m.x, m.z+45
	w.players[far].x, w.players[far].z = m.x, m.z-55

	// One real party: the tagger's roster names both members and each member's roster names the tagger.
	tp := w.players[tagger].profile
	tp.CreateParty(0, 0)
	for _, id := range []netplay.PeerID{near, far} {
		tp.Party.Members = append(tp.Party.Members, progression.PartyMemberRecord{Name: w.players[id].name, Human: true})
		mp := w.players[id].profile
		mp.CreateParty(0, 0)
		mp.Party.Members = append(mp.Party.Members, progression.PartyMemberRecord{Name: w.players[tagger].name, Human: true})
	}

	const patrol = "daily-wild-patrol"
	type before struct{ level, xp, kills int }
	was := map[netplay.PeerID]before{}
	for _, id := range []netplay.PeerID{tagger, near, far} {
		prof := w.players[id].profile
		if err := prof.Quests.Start(patrol); err != nil {
			t.Fatalf("start %s for peer %d: %v", patrol, id, err)
		}
		was[id] = before{prof.Level, prof.XP, prof.QuestProgress(patrol)[0]}
	}
	m.threat = map[netplay.PeerID]float64{tagger: 50}
	m.lastAttacker = tagger
	w.awardWildMobKill(m)

	gained := func(id netplay.PeerID) (xp bool, credit bool) {
		prof := w.players[id].profile
		b := was[id]
		xp = prof.Level > b.level || prof.XP > b.xp
		prog := prof.QuestProgress(patrol)
		credit = len(prog) > 0 && prog[0] > b.kills
		return xp, credit
	}
	for _, id := range []netplay.PeerID{tagger, near} {
		if xp, credit := gained(id); !xp || !credit {
			t.Fatalf("peer %d (within %.0f m) must get XP and quest credit: xp=%v credit=%v", id, PartyCreditRange, xp, credit)
		}
	}
	if xp, credit := gained(far); xp || credit {
		t.Fatalf("a party member 55 m from the kill must get nothing beyond PartyCreditRange: xp=%v credit=%v", xp, credit)
	}
}
