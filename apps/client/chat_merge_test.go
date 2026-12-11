package main

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// A chat command that replies in chat and also sets the same text as its notice (for example /trade or /accept) shows one system line, whichever of the two arrives first; different local notices still show.
func TestLocalNoticeMatchingServerReplyShowsOnce(t *testing.T) {
	reply := "已向玩家 Bennett 发送交易请求，等待对方接受"
	server := buildChatItems([]protocol.ChatMessage{{Sender: "System", Text: reply, System: true}})
	local := []chatLineItem{{kind: 0, text: zhNotice(reply)}, {kind: 0, text: "收到 1 封新邮件"}}
	got := mergeLocalSystemChat(server, local)
	if len(got) != 2 || got[0].text != zhChatText(reply, true) || got[1].text != "收到 1 封新邮件" {
		t.Fatalf("merged chat = %+v, want the reply once and the other notice", got)
	}
	// Before the server reply arrives the local notice is shown.
	if got := mergeLocalSystemChat(nil, local[:1]); len(got) != 1 {
		t.Fatalf("a notice without a matching reply must show, got %+v", got)
	}
}
