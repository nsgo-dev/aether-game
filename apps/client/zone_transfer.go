package main

import "github.com/nsgo-dev/aether-game/pkg/protocol"

// zoneTransferLine is the loading-screen text for a server-driven room switch.
func zoneTransferLine(zt protocol.ZoneTransfer) string {
	switch zt.Kind {
	case protocol.ZoneTransferToInstance:
		return "正在进入副本：" + dungeonWingDisplayName(zt.Wing) + " · " + dungeonDifficultyLabel(zt.Difficulty) + "……"
	case protocol.ZoneTransferToHub:
		return "正在返回主城……"
	}
	// A client-side room switch (Session.SwitchRoom: party invite, LFG group, PvP match) carries no zone transfer.
	return "正在切换房间……"
}
