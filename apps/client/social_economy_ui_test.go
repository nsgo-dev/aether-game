package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestMailCommandCarriesUpToSixSlots(t *testing.T) {
	if got := mailCommand("岚羽", 20, nil); got != "/mail 岚羽 20" {
		t.Fatalf("gold only = %q", got)
	}
	if got := mailCommand("岚羽", 0, []int{3, 0, 17}); got != "/mail 岚羽 0 3,0,17" {
		t.Fatalf("three slots = %q", got)
	}
	if got := mailCommand("岚羽", 5, []int{1, 2, 3, 4, 5, 6, 7}); got != "/mail 岚羽 5 1,2,3,4,5,6" {
		t.Fatalf("more than six slots must be capped, got %q", got)
	}
}

func TestMailExpiryLineUsesServerClock(t *testing.T) {
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	player := protocol.MailDetail{ExpiresAt: uint32(now.Add(29*24*time.Hour + 3*time.Hour).Unix()), Flags: protocol.MailFlagPlayer}
	if got := mailExpiryLine(player, now); got != "未领取将在 29 天 3 小时 后退回寄件人" {
		t.Fatalf("player letter = %q", got)
	}
	system := protocol.MailDetail{ExpiresAt: uint32(now.Add(90 * time.Minute).Unix())}
	if got := mailExpiryLine(system, now); got != "将在 1 小时 30 分 后过期删除" {
		t.Fatalf("system letter = %q", got)
	}
	if got := mailExpiryLine(system, now.Add(2*time.Hour)); got != "已过期" {
		t.Fatalf("expired letter = %q", got)
	}
	if mailExpiryLine(protocol.MailDetail{}, now) != "" {
		t.Fatal("a letter without expiry shows no line")
	}
}

func TestLootRollStateCountdownAndResultFade(t *testing.T) {
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	rolls := protocol.LootRolls{Open: []protocol.LootRollView{{ID: 4, ItemID: "glacier-blade", Count: 1, SecondsLeft: 60}}}
	ext := []protocol.ExtField{{Tag: protocol.ExtTagLootRolls, Data: protocol.AppendLootRolls(nil, rolls)}}
	st := nextLootRollState(nil, ext, now)
	if len(st.open) != 1 || st.secondsLeft(4, now) != 60 || st.secondsLeft(4, now.Add(59500*time.Millisecond)) != 1 || st.secondsLeft(4, now.Add(time.Minute)) != 0 {
		t.Fatalf("countdown: %+v", st)
	}
	rolls = protocol.LootRolls{Results: []protocol.LootRollResult{{ID: 4, ItemID: "glacier-blade", Count: 1, Winner: "星澜", Choice: protocol.LootChoiceGreed, Roll: 77}}}
	ext = []protocol.ExtField{{Tag: protocol.ExtTagLootRolls, Data: protocol.AppendLootRolls(nil, rolls)}}
	st = nextLootRollState(st, ext, now.Add(10*time.Second))
	if len(st.open) != 0 || len(st.visibleResults(now.Add(15*time.Second))) != 1 {
		t.Fatalf("the result must show after the roll closes: %+v", st)
	}
	// A later update repeating the same result keeps its arrival time, so it still fades on schedule.
	st = nextLootRollState(st, ext, now.Add(20*time.Second))
	if len(st.visibleResults(now.Add(10*time.Second+lootResultShowFor))) != 0 {
		t.Fatal("a result must fade lootResultShowFor after it first arrived")
	}
	if st := nextLootRollState(st, nil, now); len(st.open) != 0 || len(st.results) != 0 {
		t.Fatal("an update without the field clears the rolls")
	}
}

func TestEmotePlatesFollowSnapshot(t *testing.T) {
	snap := protocol.Snapshot{Players: []protocol.PlayerSnapshot{{PeerID: 1, X: 2, Y: 1, Z: 3}, {PeerID: 2}}}
	if got := appendEmotePlates(nil, &snap); len(got) != 0 || emoteSignature(&snap) != 0 || peerEmote(&snap, 1) != protocol.EmoteNone {
		t.Fatal("no emote field, no label")
	}
	snap.Ext = []protocol.ExtField{{Tag: protocol.ExtTagEmotes, Data: protocol.AppendEmotes(nil, []protocol.EmoteState{{PeerID: 1, Emote: protocol.EmoteDance, ElapsedDsc: 5}})}}
	plates := appendEmotePlates(nil, &snap)
	if len(plates) != 1 || plates[0].title != "「跳舞」" || plates[0].x != 2 || plates[0].z != 3 || peerEmote(&snap, 1) != protocol.EmoteDance {
		t.Fatalf("emote plates = %+v", plates)
	}
	sig := emoteSignature(&snap)
	snap.Ext = []protocol.ExtField{{Tag: protocol.ExtTagEmotes, Data: protocol.AppendEmotes(nil, []protocol.EmoteState{{PeerID: 1, Emote: protocol.EmoteDance, ElapsedDsc: 40}})}}
	if emoteSignature(&snap) != sig {
		t.Fatal("the elapsed time alone must not change the label signature")
	}
	for id := protocol.EmoteWave; id < protocol.EmoteCount; id++ {
		if emoteLabels[id] == "" {
			t.Fatalf("emote %d has no label", id)
		}
	}
}

// A live hub profile with no rolls clears the fixture. Stop its producer and drain the final packets while keeping the session attached for keyboard input.
func freezeRollProfiles(t *testing.T, state *clientApp) {
	t.Helper()
	state.cancelLocal()
	err := <-state.localDone
	state.cancelLocal, state.localDone = nil, nil
	if err != nil {
		t.Fatalf("stopping the local server: %v", err)
	}
	state.session.Poll()
	state.finishStep()
}

func TestLootRollAndInspectPanelsRender(t *testing.T) {
	state, app, waitFor := startOpenWorldTestApp(t, "roll-room")
	waitFor(func() bool { return state.hasSnap && state.hasLastProfile }, "first snapshot and profile")
	freezeRollProfiles(t, state)

	now := state.serverNow()
	rolls := protocol.LootRolls{Open: []protocol.LootRollView{{ID: 7, ItemID: "glacier-blade", Count: 1, CanNeed: false, SecondsLeft: 45}}}
	state.lootRollSig.Set(nextLootRollState(nil, []protocol.ExtField{{Tag: protocol.ExtTagLootRolls, Data: protocol.AppendLootRolls(nil, rolls)}}, now))
	state.tickServerClock()
	app.Advance(time.Second / 30)
	if app.Find("id:loot-roll-panel") == nil || app.Find("id:loot-roll-row-0") == nil {
		t.Fatal("an open roll must show the loot roll panel")
	}
	if app.Find("id:loot-roll-0-need") == nil || app.Find("id:loot-roll-0-greed") == nil || app.Find("id:loot-roll-0-pass") == nil {
		t.Fatal("need, greed and pass buttons expected")
	}
	if status := app.Find("id:loot-roll-0-status"); status == nil || !strings.Contains(status.Text, "不可需求") || !strings.Contains(status.Text, "秒后自动放弃") {
		t.Fatalf("the status must count down and say need is unavailable, got %+v", status)
	}

	res := protocol.InspectResult{PeerID: 9, Status: protocol.InspectOK, Name: "岚羽", Class: 1, Level: 24, ItemLevel: 188}
	res.Gear[0] = protocol.InspectGear{ItemID: "zenith-blade", Enhance: 5}
	ext := []protocol.ExtField{{Tag: protocol.ExtTagInspectResult, Data: protocol.AppendInspectResult(nil, res)}}
	state.absorbInspectResult(ext)
	app.Advance(time.Second / 30)
	if app.Find("id:inspect-panel") == nil {
		t.Fatal("an inspect answer must open the inspect panel")
	}
	if s := app.Find("id:inspect-summary"); s == nil || !strings.Contains(s.Text, "Lv.24") || !strings.Contains(s.Text, "188") {
		t.Fatalf("inspect summary = %+v", s)
	}
	app.Press("id:inspect-close")
	app.Advance(time.Second / 30)
	if app.Exists("id:inspect-panel") {
		t.Fatal("closing must hide the inspect panel")
	}
}
