package protocol_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestSocialViewRoundTrip(t *testing.T) {
	sv := &protocol.SocialView{
		GuildMembers:   []protocol.GuildMemberView{{Name: "星澜", Class: 1, Level: 20, Rank: 4, Online: true, Zone: "主城·room-1"}, {Name: "岚羽", Class: 2, Level: 18, Rank: 0, Zone: "离线"}},
		GuildDirectory: []protocol.GuildDirectoryView{{Name: "星辰旅团", Tag: "STAR", Level: 3, Members: 2, Open: true}},
		GuildInvites:   []string{"霜誓"},
		BoardRanks:     [protocol.LeaderboardCount]uint16{1, 0, 3, 700},
		DuelCandidates: []string{"Rival"},
		DuelFrom:       "Rival",
		PvPQueue:       2,
		PvPQueueSec:    45,
		PvPPractice:    true,
		PvPMatch:       "2v2 战场 对阵 A、B · 剩余 90 秒",
		LFGHumans:      []string{"Tank", "Healer"},
		AuctionPage:    1,
		AuctionPages:   3,
		Transfer:       &protocol.RoomTransferView{Seq: 7, Tag: "pvp-3", Reason: "PvP 匹配成功"},
	}
	sv.Leaderboards[0] = []protocol.LeaderboardRowView{{Name: "星澜", Class: 1, Score: 20}, {Name: "岚羽", Class: 2, Score: 18}}
	sv.Leaderboards[3] = []protocol.LeaderboardRowView{{Name: "Key", Class: 0, Score: 12}}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(protocol.ProfileUpdate{Level: 5, Social: sv}))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	if !reflect.DeepEqual(got.Social, sv) {
		t.Fatalf("Social round trip:\ngot  %+v\nwant %+v", got.Social, sv)
	}

	// Without a Social section the field stays nil.
	if got, err := protocol.DecodeProfile(protocol.EncodeProfile(protocol.ProfileUpdate{Level: 5})); err != nil || got.Social != nil {
		t.Fatalf("nil Social round trip: social=%+v err=%v", got.Social, err)
	}
}

func TestSocialViewEncoderClampsLists(t *testing.T) {
	sv := &protocol.SocialView{Transfer: &protocol.RoomTransferView{Tag: strings.Repeat("t", protocol.MaxRoomTagLen+10)}}
	for i := range protocol.MaxGuildRoster + 5 {
		sv.GuildMembers = append(sv.GuildMembers, protocol.GuildMemberView{Name: string(rune('A' + i%26))})
	}
	for range protocol.MaxLeaderboardRows + 5 {
		sv.Leaderboards[1] = append(sv.Leaderboards[1], protocol.LeaderboardRowView{Name: "x", Score: 1})
	}
	for range protocol.MaxLFGHumans + 5 {
		sv.LFGHumans = append(sv.LFGHumans, "h")
	}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(protocol.ProfileUpdate{Social: sv}))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	s := got.Social
	if len(s.GuildMembers) != protocol.MaxGuildRoster || len(s.Leaderboards[1]) != protocol.MaxLeaderboardRows || len(s.LFGHumans) != protocol.MaxLFGHumans || len(s.Transfer.Tag) > protocol.MaxRoomTagLen {
		t.Fatalf("encoder must clamp: roster=%d rows=%d lfg=%d tag=%d", len(s.GuildMembers), len(s.Leaderboards[1]), len(s.LFGHumans), len(s.Transfer.Tag))
	}
}

// socialTail replaces the empty Social section (a single 0 flag byte at the end of the profile encoding) with tail.
func socialTail(tail ...byte) []byte {
	raw := protocol.EncodeProfile(protocol.ProfileUpdate{Level: 1})
	return append(raw[:len(raw)-1:len(raw)-1], tail...)
}

func TestSocialViewDecoderRejectsOversizedLists(t *testing.T) {
	cases := map[string][]byte{
		"roster":      socialTail(1, protocol.MaxGuildRoster+1),
		"directory":   socialTail(1, 0, protocol.MaxGuildDirectory+1),
		"invites":     socialTail(1, 0, 0, protocol.MaxGuildInvites+1),
		"leaderboard": socialTail(1, 0, 0, 0, protocol.MaxLeaderboardRows+1),
	}
	for name, raw := range cases {
		if _, err := protocol.DecodeProfile(raw); !errors.Is(err, protocol.ErrLimitExceed) {
			t.Fatalf("%s: expected ErrLimitExceed, got %v", name, err)
		}
	}
	// A truncated Social section is an error, never a panic.
	full := protocol.EncodeProfile(protocol.ProfileUpdate{Social: &protocol.SocialView{GuildInvites: []string{"abc"}, Transfer: &protocol.RoomTransferView{Seq: 1, Tag: "room-1"}}})
	base := len(protocol.EncodeProfile(protocol.ProfileUpdate{})) - 1
	for cut := base + 1; cut < len(full); cut++ {
		if _, err := protocol.DecodeProfile(full[:cut]); err == nil {
			t.Fatalf("truncated social section at %d/%d must fail", cut, len(full))
		}
	}
}
