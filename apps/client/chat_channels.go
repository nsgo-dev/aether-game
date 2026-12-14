package main

import (
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// chatSenderLabel is the sender shown for a player chat line, tagged with its channel: party and world lines carry a channel tag, and whispers show both ends.
func chatSenderLabel(m protocol.ChatMessage) string {
	sender := zhName(m.Sender)
	// Non-whisper lines name their sub-channel in Target (the server's chat tags).
	if m.Channel != protocol.ChatChannelWhisper {
		if key, ok := chatTagLabelKeys[m.Target]; ok {
			return "[" + tr(key) + "] " + sender
		}
	}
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

// chatTagLabelKeys maps the server's sub-channel chat tags (sim.ChatTagYell, ChatTagTrade, ChatTagRaid, ChatTagGuild; the client does not import pkg/sim) to their locale label keys.
var chatTagLabelKeys = map[string]string{
	"#yell":  "social.chat.yell",
	"#trade": "social.chat.trade",
	"#raid":  "social.chat.raid",
	"#guild": "social.chat.guild",
}

// Chat tabs of the HUD chat box.
const (
	chatTabAll    = 0 // 综合
	chatTabParty  = 1 // 小队
	chatTabCombat = 2 // 战斗
)

// chatEmptyHint is the only row an empty chat tab shows, rendered without a channel prefix (chatKindHint).
const (
	chatEmptyHint       = "按 Enter 发言或 /help 查看指令"
	chatKindHint  uint8 = 3
)

// chatTabSendsParty reports whether text typed while tab is active goes to the party channel: plain text in the 小队 tab does, slash commands keep their own routing.
func chatTabSendsParty(tab int, text string) bool {
	return tab == chatTabParty && !strings.HasPrefix(strings.TrimSpace(text), "/")
}

// chatRowsForTab selects the rows a chat tab shows, newest last, capped at limit: 小队 shows party-channel player lines only, 战斗 the combat feed, 综合 everything. An empty tab shows chatEmptyHint.
func chatRowsForTab(tab int, items []chatLineItem, combat []string, limit int) []chatLineItem {
	var rows []chatLineItem
	switch tab {
	case chatTabParty:
		for _, it := range items {
			if it.kind == 1 && it.channel == protocol.ChatChannelParty {
				rows = append(rows, it)
			}
		}
	case chatTabCombat:
		for _, line := range combat {
			rows = append(rows, chatLineItem{kind: 2, text: line})
		}
	default:
		rows = append(rows, items...)
		for _, line := range combat {
			rows = append(rows, chatLineItem{kind: 2, text: line})
		}
	}
	if len(rows) == 0 {
		return []chatLineItem{{kind: chatKindHint, text: chatEmptyHint}}
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[len(rows)-limit:]
	}
	return rows
}

// chatRowText renders one chat row; a player line shows its channel-tagged sender label (chatSenderLabel) and nothing else in front.
func chatRowText(it chatLineItem) string {
	switch it.kind {
	case 0:
		return "[系统] " + it.text
	case 2:
		return "[战斗] " + it.text
	case chatKindHint:
		return it.text
	default:
		return it.sender + "：" + it.text
	}
}
