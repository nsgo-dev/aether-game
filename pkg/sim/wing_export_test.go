package sim

import "github.com/nsgo-dev/nsgo-game/pkg/online/netplay"

// skipWingToFinalBoss jumps a wing run straight to its final boss stage (packs and mini-bosses counted as done, nothing paid), for tests about the boss fight itself rather than the route.
func (w *World) skipWingToFinalBoss() {
	route := w.wingRoute()
	if route == nil {
		return
	}
	w.wing.stage = len(route.Stages) - 1
	w.wing.packsCleared = route.PackCount()
	w.wing.bossesDown = route.BossCount() - 1
	w.adds = nil
	w.wing.packAdds = w.wing.packAdds[:0]
	w.rebuildStageBoss()
	w.encounterTicks = 0
}

// SkipWingToFinalBossForTest lets external tests about boss combat skip a wing's trash packs and mini-boss.
func (w *World) SkipWingToFinalBossForTest() { w.skipWingToFinalBoss() }

// DriveLikeCompanionForTest queues the AI companion script's input for a seated real player, so external tests can run a full raid of scripted real players now that AI companions sit raids out.
func (w *World) DriveLikeCompanionForTest(peer netplay.PeerID) {
	if p := w.players[peer]; p != nil {
		w.driveBot(p, w.sortedPeerIDs())
	}
}
