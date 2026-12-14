package main

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Every social UI string exists in both locales.
func TestSocialLocaleStringsExistInBothLocales(t *testing.T) {
	zh := map[string]bool{}
	for _, k := range localeKeys(localeZhCN) {
		if strings.HasPrefix(k, "social.") {
			zh[k] = true
		}
	}
	en := map[string]bool{}
	for _, k := range localeKeys(localeEn) {
		if strings.HasPrefix(k, "social.") {
			en[k] = true
		}
	}
	if len(zh) < 50 {
		t.Fatalf("only %d social zh-CN strings registered", len(zh))
	}
	for k := range zh {
		if !en[k] {
			t.Errorf("%s has no en string", k)
		}
	}
	for k := range en {
		if !zh[k] {
			t.Errorf("%s has no zh-CN string", k)
		}
	}
}

// Sub-channel chat tags from the server show as channel labels; a whisper's Target stays the recipient.
func TestChatSenderLabelShowsSubChannelTags(t *testing.T) {
	cases := []struct {
		msg  protocol.ChatMessage
		want string
	}{
		{protocol.ChatMessage{Sender: "Rowan", Target: "#yell"}, "[大喊]"},
		{protocol.ChatMessage{Sender: "Rowan", Channel: protocol.ChatChannelWorld, Target: "#trade"}, "[交易]"},
		{protocol.ChatMessage{Sender: "Rowan", Channel: protocol.ChatChannelParty, Target: "#raid"}, "[团队]"},
		{protocol.ChatMessage{Sender: "Rowan", Target: "#guild"}, "[公会]"},
		{protocol.ChatMessage{Sender: "Rowan", Channel: protocol.ChatChannelParty}, "[队伍]"},
		{protocol.ChatMessage{Sender: "Rowan", Channel: protocol.ChatChannelWhisper, Target: "#guild"}, "[密语]"},
	}
	for _, c := range cases {
		if got := chatSenderLabel(c.msg); !strings.HasPrefix(got, c.want) {
			t.Errorf("chatSenderLabel(%+v) = %q, want prefix %q", c.msg, got, c.want)
		}
	}
	withLocale(t, localeEn)
	if got := chatSenderLabel(protocol.ChatMessage{Sender: "Rowan", Target: "#yell"}); !strings.HasPrefix(got, "[Yell]") {
		t.Fatalf("en yell label = %q", got)
	}
}

func TestPageCount(t *testing.T) {
	for _, c := range []struct{ total, per, want int }{{0, 25, 1}, {1, 25, 1}, {25, 25, 1}, {26, 25, 2}, {100, 25, 4}} {
		if got := pageCount(c.total, c.per); got != c.want {
			t.Errorf("pageCount(%d, %d) = %d, want %d", c.total, c.per, got, c.want)
		}
	}
}
