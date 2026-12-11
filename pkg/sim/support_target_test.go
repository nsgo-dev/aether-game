package sim

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func targetName(p *playerState) string {
	if p == nil {
		return "<nil>"
	}
	return p.name
}

// In a hub shard the automatic heal/dispel target must come from the caster's own group in range: a hurt stranger across the map is never picked (the cast would fail out of range), and a party member next to the caster is.
func TestFriendlyTargetFallbackStaysInGroupAndRange(t *testing.T) {
	const cleric, stranger, mate = 1, 2, 3
	w := newLeaderTestWorld(t, cleric, stranger, mate)
	c, s, m := w.players[cleric], w.players[stranger], w.players[mate]
	w.teleportPlayer(c, 200, 200, "test")
	w.teleportPlayer(s, -200, -200, "test")
	w.teleportPlayer(m, 203, 200, "test")
	_ = s.sheet.SetBase("health", s.maxHealth*0.6)

	if got := w.resolveFriendlyTarget(c, w.sortedPeerIDs(), true, 30); got != c {
		t.Fatalf("with no group member hurt the caster must target itself, got %v", targetName(got))
	}
	if got := w.resolveFriendlyTarget(c, w.sortedPeerIDs(), false, 30); got != c {
		t.Fatalf("a hurt stranger across the map must not be picked, got %v", targetName(got))
	}

	c.profile.CreateParty(0, 0)
	c.profile.Party.Members = append(c.profile.Party.Members, progression.PartyMemberRecord{Name: m.name, Human: true})
	m.profile.CreateParty(0, 0)
	m.profile.Party.Members = append(m.profile.Party.Members, progression.PartyMemberRecord{Name: c.name, Human: true})
	_ = m.sheet.SetBase("health", m.maxHealth*0.5)
	if got := w.resolveFriendlyTarget(c, w.sortedPeerIDs(), false, 30); got != m {
		t.Fatalf("the hurt party member in range must be picked, got %v", targetName(got))
	}
}
