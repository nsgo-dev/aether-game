package main

import "github.com/nsgo-dev/aether-game/pkg/protocol"

// chatSenderLabel is the sender shown for a player chat line, tagged with its channel: party and world lines carry a channel tag, and whispers show both ends.
func chatSenderLabel(m protocol.ChatMessage) string {
	sender := zhName(m.Sender)
	switch m.Channel {
	case protocol.ChatChannelParty:
		return "[队伍] " + sender
	case protocol.ChatChannelWorld:
		return "[世界] " + sender
	case protocol.ChatChannelWhisper:
		if m.Target != "" {
			return "[密语] " + sender + " → " + zhName(m.Target)
		}
		return "[密语] " + sender
	}
	return sender
}
