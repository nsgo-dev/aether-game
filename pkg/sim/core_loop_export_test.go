package sim

import "github.com/nsgo-dev/nsgo-game/pkg/online/netplay"

// SetLevelForTest sets a player's character level and rebuilds its combat stats, so external tests can reach talent points and level-gated gear without grinding XP.
func (w *World) SetLevelForTest(peer netplay.PeerID, level int) {
	p := w.players[peer]
	if p == nil || p.profile == nil {
		return
	}
	p.profile.Level = level
	if p.profile.AtLevelCap() {
		p.profile.XP = 0
	}
	w.applyProfileStats(p, false)
}
