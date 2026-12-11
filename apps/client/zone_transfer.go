package main

import "github.com/nsgo-dev/aether-game/pkg/protocol"

// zoneTransferLine is the loading-screen text for a server-driven room switch.
func zoneTransferLine(zt protocol.ZoneTransfer) string {
	if zt.Kind == protocol.ZoneTransferToInstance {
		return "正在进入副本：" + dungeonWingDisplayName(zt.Wing) + " · " + dungeonDifficultyLabel(zt.Difficulty) + "……"
	}
	return "正在返回主城……"
}
