package sim

import "github.com/nsgo-dev/nsgo-game/pkg/online/netplay"

// TeleportPlayerForTest moves a player to (x, z) the way a waypoint teleport does, so external tests can stand next to range-checked world objects.
func (w *World) TeleportPlayerForTest(peer netplay.PeerID, x, z float32) {
	if p := w.players[peer]; p != nil {
		w.teleportPlayer(p, x, z, "test")
	}
}

// GrantForTest adds gold and items (bag first, then warehouse) to a player's profile for external test setup.
func (w *World) GrantForTest(peer netplay.PeerID, gold int, items map[string]int) {
	p := w.players[peer]
	if p == nil || p.profile == nil {
		return
	}
	p.profile.Gold += gold
	for id, n := range items {
		_, _, _ = p.profile.AddItemWithBind(id, n, false)
	}
}

// GrantKeystoneForTest gives a player's profile an owned Mythic Ascent keystone of level for 5-player wing.
func (w *World) GrantKeystoneForTest(peer netplay.PeerID, level, wing uint8) {
	if p := w.players[peer]; p != nil && p.profile != nil {
		p.profile.GrantKeystone(level, wing)
	}
}

// SetFriendAffinityForTest sets the affinity of a player's real friend name and rebuilds the combat sheet, so external tests can reach friend bond tiers without a week of gifts.
func (w *World) SetFriendAffinityForTest(peer netplay.PeerID, name string, affinity uint16) bool {
	p := w.players[peer]
	if p == nil || p.profile == nil {
		return false
	}
	i := p.profile.FriendIndex(name)
	if i < 0 {
		return false
	}
	p.profile.Friends[i].Affinity = affinity
	w.applyProfileStats(p, false)
	return true
}
