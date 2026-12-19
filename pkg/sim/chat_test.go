package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const chatAmber, chatBennett netplay.PeerID = 1, 2

func newChatTestWorld(t *testing.T) (*World, *LiveOpsHub) {
	t.Helper()
	hub := NewLiveOpsHub()
	w := newSharedWorld(t, 961, progression.NewMemoryStore(), hub)
	w.SetFillBots(false)
	if err := w.AddPlayer(chatAmber, "Amber", 2); err != nil {
		t.Fatalf("AddPlayer Amber: %v", err)
	}
	if err := w.AddPlayer(chatBennett, "Bennett", 1); err != nil {
		t.Fatalf("AddPlayer Bennett: %v", err)
	}
	_ = w.DrainDirectChats()
	return w, hub
}

// isPrivateTo reports whether msg is a system line the server delivers only to name.
func isPrivateTo(msg protocol.ChatMessage, name string) bool {
	return msg.System && msg.Channel == protocol.ChatChannelWhisper && msg.Target == name
}

// A returned chat line without a channel is broadcast to the whole room by the server, so replies that only concern the asker (report, mail, help, mute notice, usage errors, GM grants, realm stats) must come back as whispers to the asker or not at all.
func TestAskerOnlyChatRepliesArePrivate(t *testing.T) {
	w, hub := newChatTestWorld(t)
	w.players[chatAmber].profile.Gold = 500
	hub.AddGMName("Amber")
	for _, line := range []string{
		"/report Bennett 外挂",
		"/mail Bennett 5",
		"/mail Bennett",
		"/help",
		"/duel",
		"/pvp",
		"/rep",
		"/trade nobody",
		"/leader",
		"/leader nobody",
		"/redeem NOT-A-CODE",
		"/gm",
		"/gm gold 10",
		"/gm heal",
		"/gm mute Nobody",
		"/gm nonsense",
		"/w Bennett",
	} {
		stepSecond(w)
		out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: line})
		if ok && !isPrivateTo(out, "Amber") {
			t.Fatalf("%q reply would be broadcast to the room: %+v", line, out)
		}
	}
	for _, dc := range w.DrainDirectChats() {
		if dc.Peer != chatAmber && strings.Contains(dc.Msg.Text, "外挂") {
			t.Fatalf("the report reason reached %d: %+v", dc.Peer, dc.Msg)
		}
	}

	// The /gm announce broadcast stays public.
	stepSecond(w)
	out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/gm announce 维护通知"})
	if !ok || out.Channel != protocol.ChatChannelSay || out.Target != "" {
		t.Fatalf("/gm announce must stay a room broadcast, got %+v ok=%v", out, ok)
	}
}

func TestMutedNoticeAndBroadcastCommandsStayPrivate(t *testing.T) {
	w, hub := newChatTestWorld(t)
	hub.MutePlayer("Amber", "刷屏", 30)
	for _, line := range []string{"hello", "/ready", "/roll", "/leader Bennett", "/duel Bennett", "/p hi", "/world hi"} {
		stepSecond(w)
		out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: line})
		if !ok || !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "禁言") {
			t.Fatalf("muted %q must get a private mute notice, got %+v ok=%v", line, out, ok)
		}
		if line == "hello" && !strings.Contains(rendered(out.Text), "刷屏") {
			t.Fatalf("the mute notice should tell the muted player the reason, got %q", out.Text)
		}
	}
	if w.LeaderPeer() != chatAmber {
		t.Fatalf("a muted /leader must not hand over leadership, leader=%d", w.LeaderPeer())
	}
	// Purely private commands still work while muted.
	stepSecond(w)
	out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/help"})
	if !ok || !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "/roll") {
		t.Fatalf("muted /help = %+v ok=%v, want the private command list", out, ok)
	}
}

func TestRollAndReadyGoToThePartyWhenGrouped(t *testing.T) {
	w, _ := newChatTestWorld(t)
	out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/roll"})
	if !ok || out.Channel != protocol.ChatChannelSay || !strings.Contains(rendered(out.Text), "掷出") {
		t.Fatalf("solo /roll = %+v ok=%v, want a room line", out, ok)
	}
	if _, err := w.players[chatAmber].profile.InvitePartyMember("Bennett", 0, 10); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"/roll 20", "/ready"} {
		out, ok = w.HandleChat(chatAmber, protocol.ChatMessage{Text: line})
		if !ok || out.Channel != protocol.ChatChannelParty || !out.System {
			t.Fatalf("grouped %q = %+v ok=%v, want a party-channel system line", line, out, ok)
		}
	}
}

// The flood limit allows chatFloodLines lines per chatFloodWindowSec; the next line inside the window mutes the player for chatFloodMuteSec. (This replaces the old token bucket that refilled one line per second and never muted.)
func TestChatFloodLimitMutesForThirtySeconds(t *testing.T) {
	w, _ := newChatTestWorld(t)
	for i := range chatFloodLines {
		out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "spam"})
		if !ok || out.System || out.Text != "spam" {
			t.Fatalf("line %d inside the window = %+v ok=%v", i+1, out, ok)
		}
	}
	_ = w.DrainProfileUpdates()
	out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "spam"})
	if !ok || !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "禁言") {
		t.Fatalf("sixth line inside 5 s = %+v ok=%v, want a private mute notice", out, ok)
	}
	// The mute is pushed in the next profile update, so the chat box can count it down.
	upd, sent := w.DrainProfileUpdates()[chatAmber]
	raw, hasChat := protocol.ExtGet(upd.Ext, protocol.ExtTagChatState)
	if !sent || !hasChat {
		t.Fatalf("the mute must trigger a profile update with the chat state (sent %v)", sent)
	}
	if st, err := protocol.DecodeChatState(raw); err != nil || st.MutedSec != uint16(chatFloodMuteSec) {
		t.Fatalf("chat state = %+v %v, want %d s muted", st, err, int(chatFloodMuteSec))
	}
	// Another player's limit is independent.
	if out, _ := w.HandleChat(chatBennett, protocol.ChatMessage{Text: "hi"}); out.System {
		t.Fatalf("Bennett was throttled by Amber's flood: %+v", out)
	}
	for sec := 1; sec < int(chatFloodMuteSec); sec++ {
		stepSecond(w)
		if sec%5 != 0 {
			continue
		}
		for _, line := range []string{"still here", "/roll", "/ready"} {
			if out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: line}); !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "禁言") {
				t.Fatalf("%q %d s into the mute = %+v, want the private mute notice", line, sec, out)
			}
		}
	}
	if left := w.chatMuteLeft(w.players[chatAmber]); left != 1 {
		t.Fatalf("mute left after 29 s = %d, want 1", left)
	}
	stepSecond(w)
	if out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "back"}); out.System || out.Text != "back" {
		t.Fatalf("after the 30 s mute chat must work again, got %+v", out)
	}
}

// Lines spread over more than the 5 s window never trip the flood limit.
func TestChatFloodWindowSlides(t *testing.T) {
	w, _ := newChatTestWorld(t)
	for i := range 20 {
		if out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "steady"}); out.System {
			t.Fatalf("line %d at one per second was refused: %+v", i+1, out)
		}
		stepSecond(w)
	}
}

func TestChatRejectsOverlongAndControlCharacters(t *testing.T) {
	w, _ := newChatTestWorld(t)
	long := strings.Repeat("a", chatMaxRunes+1)
	if out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: long}); !ok || !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "255") {
		t.Fatalf("256-rune line = %+v ok=%v, want a private refusal", out, ok)
	}
	if problem := chatTextProblem(strings.Repeat("字", chatMaxRunes)); problem != "" {
		t.Fatalf("255 runes must be allowed, got %q", problem)
	}
	for _, bad := range []string{"bell\a", "new\nline", "tab\there", "esc\x1b[31m", "rtl" + string(rune(0x202E)) + "override", "iso" + string(rune(0x2066)) + "late"} {
		if out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: bad}); !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "控制字符") {
			t.Fatalf("%q = %+v, want a control character refusal", bad, out)
		}
		stepSecond(w)
	}
}

func TestChatMasksProfanity(t *testing.T) {
	w, _ := newChatTestWorld(t)
	out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "you shit 傻逼"})
	if strings.Contains(rendered(out.Text), "shit") || strings.Contains(rendered(out.Text), "傻逼") || !strings.Contains(rendered(out.Text), "****") || !strings.Contains(rendered(out.Text), "you") {
		t.Fatalf("say line = %q, want the profanity masked", out.Text)
	}
	out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/world 傻逼"})
	if out.Channel != protocol.ChatChannelWorld || out.Text != "**" {
		t.Fatalf("world line = %+v, want a masked world line", out)
	}
}

func TestWhisperPerTargetCooldown(t *testing.T) {
	w, _ := newChatTestWorld(t)
	out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/w Bennett one"})
	if out.Channel != protocol.ChatChannelWhisper || out.System || out.Target != "Bennett" {
		t.Fatalf("first whisper = %+v", out)
	}
	out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/w bennett two"})
	if !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "频繁") {
		t.Fatalf("second whisper to the same target inside the cooldown = %+v, want a private refusal", out)
	}
	out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "@Bennett three"})
	if !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "频繁") {
		t.Fatalf("@whisper shares the per-target cooldown, got %+v", out)
	}
	stepSecond(w)
	out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/w Bennett four"})
	if out.System || out.Target != "Bennett" {
		t.Fatalf("whisper after the cooldown = %+v", out)
	}
}

// Say reaches only players within sayRange in the open world; when everyone is in range it is one room broadcast.
func TestSayIsRangeLimitedInTheHub(t *testing.T) {
	w, _ := newChatTestWorld(t)
	a, b := w.players[chatAmber], w.players[chatBennett]
	a.x, a.z = 0, 0
	b.x, b.z = sayRange+5, 0
	out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "anyone near?"})
	if ok || out.Text != "" {
		t.Fatalf("an out-of-range say must not be broadcast, got %+v ok=%v", out, ok)
	}
	got := w.DrainDirectChats()
	heardByA, heardByB := false, false
	for _, c := range got {
		if c.Msg.Text == "anyone near?" {
			heardByA = heardByA || c.Peer == chatAmber
			heardByB = heardByB || c.Peer == chatBennett
		}
	}
	if !heardByA || heardByB {
		t.Fatalf("say delivery: speaker %v, far player %v (want true, false)", heardByA, heardByB)
	}
	b.x = sayRange - 5
	stepSecond(w)
	out, ok = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "hello there"})
	if !ok || out.Text != "hello there" || out.Channel != protocol.ChatChannelSay {
		t.Fatalf("an in-range say = %+v ok=%v, want the room broadcast", out, ok)
	}
	// A yell ignores range.
	b.x = sayRange * 4
	stepSecond(w)
	out, ok = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/y over here"})
	if !ok || out.Target != ChatTagYell || out.Text != "over here" || out.Channel != protocol.ChatChannelSay {
		t.Fatalf("yell = %+v ok=%v", out, ok)
	}
}

func TestChatChannelRoutingTagsTradeRaidAndGuild(t *testing.T) {
	w, hub := newChatTestWorld(t)
	social := hub.Social()
	out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/2 WTS iron ore"})
	if out.Channel != protocol.ChatChannelWorld || out.Target != ChatTagTrade || out.Text != "WTS iron ore" {
		t.Fatalf("trade = %+v", out)
	}
	for range 3 {
		stepSecond(w)
	}
	if out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/world hi all"}); out.Channel != protocol.ChatChannelWorld || out.Target != "" {
		t.Fatalf("world = %+v", out)
	}
	stepSecond(w)
	// Party and raid need a group; raid needs a raid group.
	if out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/p hi"}); !isPrivateTo(out, "Amber") {
		t.Fatalf("party chat without a party = %+v", out)
	}
	if _, err := social.InviteToParty("Amber", "Bennett"); err != nil {
		t.Fatal(err)
	}
	w.HandleChat(chatBennett, protocol.ChatMessage{Text: "/accept"})
	stepSecond(w)
	if out, _ = w.HandleChat(chatBennett, protocol.ChatMessage{Text: "/p pull?"}); out.Channel != protocol.ChatChannelParty || out.Target != "" {
		t.Fatalf("party chat = %+v", out)
	}
	stepSecond(w)
	if out, _ = w.HandleChat(chatBennett, protocol.ChatMessage{Text: "/ra pull?"}); !isPrivateTo(out, "Bennett") {
		t.Fatalf("raid chat in a 5-player party = %+v, want a private refusal", out)
	}
	if err := social.SetPartyRaid("Amber", true); err != nil {
		t.Fatal(err)
	}
	stepSecond(w)
	if out, _ = w.HandleChat(chatBennett, protocol.ChatMessage{Text: "/raid pull!"}); out.Channel != protocol.ChatChannelParty || out.Target != ChatTagRaid || out.Text != "pull!" {
		t.Fatalf("raid chat = %+v", out)
	}
	stepSecond(w)
	// Guild chat reaches online guild members through the shared hub.
	if _, err := social.RegisterGuild("Amber", "晨曦议会", "DAWN", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := social.JoinGuildByName("Bennett", "晨曦议会"); err != nil {
		t.Fatal(err)
	}
	_ = w.DrainDirectChats()
	if out, ok := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/g raid at eight"}); ok && out.Text != "" && !out.System {
		t.Fatalf("guild chat must not be broadcast to the room, got %+v", out)
	}
	stepSecond(w)
	var guildLine *protocol.ChatMessage
	for _, c := range w.DrainDirectChats() {
		if c.Peer == chatBennett && c.Msg.Text == "raid at eight" {
			guildLine = &c.Msg
		}
	}
	if guildLine == nil || guildLine.Target != ChatTagGuild || guildLine.Sender != "Amber" {
		t.Fatalf("guild line to Bennett = %+v", guildLine)
	}
}

func TestWhisperReplyAndOfflineError(t *testing.T) {
	w, _ := newChatTestWorld(t)
	if out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/r hi"}); !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "无法回复") {
		t.Fatalf("/r with nobody to answer = %+v", out)
	}
	if out, _ := w.HandleChat(chatBennett, protocol.ChatMessage{Text: "/w Amber need a healer?"}); out.Channel != protocol.ChatChannelWhisper || out.Target != "Amber" || out.Sender != "Bennett" {
		t.Fatalf("whisper = %+v", out)
	}
	out, _ := w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/r yes, inviting"})
	if out.Channel != protocol.ChatChannelWhisper || out.Target != "Bennett" || out.Text != "yes, inviting" || out.System {
		t.Fatalf("/r = %+v, want a whisper back to the last whisperer", out)
	}
	stepSecond(w)
	out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/w Nobody hello"})
	if !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "密语失败") {
		t.Fatalf("whisper to an offline player = %+v, want a private error", out)
	}
	stepSecond(w)
	w.RemovePlayer(chatBennett)
	stepSecond(w)
	if out, _ = w.HandleChat(chatAmber, protocol.ChatMessage{Text: "/r still there?"}); !isPrivateTo(out, "Amber") || !strings.Contains(rendered(out.Text), "密语失败") {
		t.Fatalf("/r to a player who logged off = %+v, want a private error", out)
	}
}
