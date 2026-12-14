package main

import (
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"instancequeue.full": "副本房间已满，正在排队：第 %d 位，已等待 %d 秒",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"instancequeue.full": "All dungeon instances are full. Queued at position %d (waited %ds)",
	})
}

// instanceQueueNotice returns the localized notice of a profile update whose party waits for a free instance room (the server's ExtTagInstanceQueue trailer), or "" when the update carries no queue state.
func instanceQueueNotice(ext []protocol.ExtField) string {
	raw, ok := protocol.ExtGet(ext, protocol.ExtTagInstanceQueue)
	if !ok {
		return ""
	}
	v, err := protocol.DecodeInstanceQueue(raw)
	if err != nil || v.Reason != protocol.InstanceQueueFull {
		return ""
	}
	return tr("instancequeue.full", int(v.Position), int(v.WaitSec))
}

// showLocalNotice surfaces an already localized notice the way showServerNotice surfaces a server one: a short HUD toast and a system chat line.
func (a *clientApp) showLocalNotice(text string, now time.Time) {
	a.noticeToastText = text
	a.noticeToastUntil = now.Add(noticeToastDuration)
	a.appendLocalSystemChat(text)
}
