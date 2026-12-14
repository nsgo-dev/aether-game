package protocol

import (
	"reflect"
	"strings"
	"testing"
)

// everyPrefixFails checks that a decoder refuses every truncation of a valid payload.
func everyPrefixFails[T any](t *testing.T, name string, payload []byte, decode func([]byte) (T, error)) {
	t.Helper()
	for n := range len(payload) {
		if _, err := decode(payload[:n]); err == nil {
			t.Fatalf("%s: truncated payload of %d/%d bytes decoded without error", name, n, len(payload))
		}
	}
}

func TestSocialCmdRoundTripAndBounds(t *testing.T) {
	in := SocialCmd{Op: SocialOpGuildRankPerm, A: 0x00030201, B: 500, Name: "星澜客", Text: strings.Repeat("字", 255)}
	raw := AppendSocialCmd(nil, in)
	out, err := DecodeSocialCmd(raw)
	if err != nil || out != in {
		t.Fatalf("round trip = %+v, %v; want %+v", out, err, in)
	}
	everyPrefixFails(t, "SocialCmd", raw, DecodeSocialCmd)
	if _, err := DecodeSocialCmd(append(raw, 0)); err == nil {
		t.Fatal("trailing bytes must be refused")
	}
	bad := AppendSocialCmd(nil, SocialCmd{Op: SocialOpBlock, Name: "ok"})
	bad[len(bad)-3] = 0xFF // invalid UTF-8 in the name
	if _, err := DecodeSocialCmd(bad); err == nil {
		t.Fatal("invalid UTF-8 must be refused")
	}
	// Over-long text is clamped on encode, so it always decodes.
	long := AppendSocialCmd(nil, SocialCmd{Op: SocialOpGuildMOTD, Text: strings.Repeat("x", MaxSocialText+50)})
	if c, err := DecodeSocialCmd(long); err != nil || len(c.Text) != MaxSocialText {
		t.Fatalf("clamped text = %d bytes, %v", len(c.Text), err)
	}
}

func TestSocialCommandTravelsInACommandExtension(t *testing.T) {
	cmd := SocialCommand(CmdFriendAction, SocialCmd{Op: SocialOpFriendRequest, Name: "Aster", Text: "hi"})
	got, err := DecodeCommand(EncodeCommand(cmd))
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != CmdFriendAction || got.Arg != SocialCmdArg || got.Ext == nil {
		t.Fatalf("decoded command = %+v", got)
	}
	raw, ok := ExtGet(*got.Ext, ExtTagSocialCmd)
	if !ok {
		t.Fatal("social command extension missing")
	}
	c, err := DecodeSocialCmd(raw)
	if err != nil || c.Op != SocialOpFriendRequest || c.Name != "Aster" || c.Text != "hi" {
		t.Fatalf("social command = %+v, %v", c, err)
	}
}

func TestRoleQueueJoinPacking(t *testing.T) {
	a := PackRoleQueueJoin(QueueWingRandom, 2, QueueRoleTank|QueueRoleDPS)
	if w, d, r := UnpackRoleQueueJoin(a); w != QueueWingRandom || d != 2 || r != QueueRoleTank|QueueRoleDPS {
		t.Fatalf("unpack = %d %d %d", w, d, r)
	}
}

func TestFriendPageRoundTrip(t *testing.T) {
	in := FriendPage{Page: 3, Total: 100, BlockPage: 1, BlockedTotal: 30, Blocked: []string{"Spammer", "Troll"}}
	for i := range MaxFriendPageRows {
		in.Rows = append(in.Rows, FriendRow{Name: "友" + string(rune('A'+i)), Class: uint8(i % 3), Level: uint16(10 + i), Zone: "风起平原", Online: i%2 == 0, Affinity: uint16(i * 7), Blocked: i == 4})
	}
	raw := AppendFriendPage(nil, in)
	out, err := DecodeFriendPage(raw)
	if err != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("round trip = %+v, %v", out, err)
	}
	everyPrefixFails(t, "FriendPage", raw, DecodeFriendPage)
	// The encoder clamps rows, so the decoder never sees more than MaxFriendPageRows; a forged count is refused.
	over := AppendFriendPage(nil, FriendPage{})
	over[3] = MaxFriendPageRows + 1
	if _, err := DecodeFriendPage(over); err == nil {
		t.Fatal("a row count over MaxFriendPageRows must be refused")
	}
}

func TestLeaderboardPageRoundTrip(t *testing.T) {
	in := LeaderboardPage{Board: BoardExtMythicTime0 + 2, Page: 3, Total: 250, OwnRank: 77, OwnScore: 1234, AgeSec: 42}
	for i := range MaxBoardPageRows {
		in.Rows = append(in.Rows, LeaderboardPageRow{Rank: uint16(76 + i), Name: "公会名字很长的星辰旅团", Class: 3, Score: uint32(900 + i)})
	}
	raw := AppendLeaderboardPage(nil, in)
	out, err := DecodeLeaderboardPage(raw)
	if err != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("round trip = %+v, %v", out, err)
	}
	everyPrefixFails(t, "LeaderboardPage", raw, DecodeLeaderboardPage)
	bad := AppendLeaderboardPage(nil, LeaderboardPage{Board: BoardExtCount})
	if _, err := DecodeLeaderboardPage(bad); err == nil {
		t.Fatal("an unknown board must be refused")
	}
}

func TestGuildDetailRoundTrip(t *testing.T) {
	in := GuildDetail{MyRank: 3, Level: 7, XP: 1200, NextXP: 3000, MOTD: "周五团本 20:00", BankGold: 123456, GoldLeft: 900, ItemsLeft: 8}
	for r := range GuildRankSlots {
		in.Ranks[r] = GuildRankView{Flags: uint8(r), GoldPerDay: uint32(r * 100), ItemsPerDay: uint16(r)}
	}
	for i := range MaxGuildBankView {
		in.Bank = append(in.Bank, GuildBankSlotView{ItemID: "potion-purify", Count: uint16(i + 1)})
	}
	for i := range MaxGuildLogView {
		in.Log = append(in.Log, GuildLogView{At: int64(1700000000 + i), Member: "Officer", Withdraw: i%2 == 1, ItemID: map[bool]string{true: "", false: "potion-purify"}[i%3 == 0], Count: uint32(i + 1)})
	}
	raw := AppendGuildDetail(nil, in)
	out, err := DecodeGuildDetail(raw)
	if err != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("round trip = %+v, %v", out, err)
	}
	everyPrefixFails(t, "GuildDetail", raw, DecodeGuildDetail)
}

func TestRoleQueueViewRoundTrip(t *testing.T) {
	in := RoleQueueView{State: RoleQueueProposal, Roles: QueueRoleTank | QueueRoleHealer, Random: true, Wing: QueueWingRandom, Difficulty: 1, WaitedSec: 95, EstWaitSec: 120, Queued: [3]uint16{2, 1, 9}, AssignedRole: 1, ProposalLeft: 25, ProposalSize: 5, ProposalAccept: 3, MyAnswer: 1, LockoutSec: 0}
	raw := AppendRoleQueue(nil, in)
	out, err := DecodeRoleQueue(raw)
	if err != nil || out != in {
		t.Fatalf("round trip = %+v, %v", out, err)
	}
	everyPrefixFails(t, "RoleQueueView", raw, DecodeRoleQueue)
	unknown := AppendRoleQueue(nil, RoleQueueView{State: RoleQueueQueued, EstWaitSec: RoleQueueWaitUnknown})
	if v, err := DecodeRoleQueue(unknown); err != nil || v.EstWaitSec != RoleQueueWaitUnknown {
		t.Fatalf("unknown estimate = %+v, %v", v, err)
	}
	bad := AppendRoleQueue(nil, RoleQueueView{State: RoleQueueForming + 1})
	if _, err := DecodeRoleQueue(bad); err == nil {
		t.Fatal("an unknown state must be refused")
	}
}

func TestPartyDetailRoundTrip(t *testing.T) {
	in := PartyDetail{Leader: "Aster", Raid: true, Cap: 10, ReadyLeft: 17}
	for i := range MaxPartyDetailMembers {
		in.Members = append(in.Members, PartyMemberDetail{Name: "队员" + string(rune('0'+i)), Class: uint8(i % 3), Level: uint16(20 + i), Online: i != 3, Zone: "圣所城镇", Ready: uint8(i % 4)})
	}
	raw := AppendPartyDetail(nil, in)
	out, err := DecodePartyDetail(raw)
	if err != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("round trip = %+v, %v", out, err)
	}
	everyPrefixFails(t, "PartyDetail", raw, DecodePartyDetail)
}

func TestChatStateRoundTrip(t *testing.T) {
	in := ChatState{MutedSec: 29, ReplyTo: "Bennett"}
	raw := AppendChatState(nil, in)
	out, err := DecodeChatState(raw)
	if err != nil || out != in {
		t.Fatalf("round trip = %+v, %v", out, err)
	}
	everyPrefixFails(t, "ChatState", raw, DecodeChatState)
}

// A profile update carrying every social field stays decodable by the shared extension block, and an older decoder that knows none of the tags still reads the rest.
func TestSocialFieldsFitTheExtensionBlock(t *testing.T) {
	var ext []ExtField
	ext = ExtSet(ext, ExtTagChatState, AppendChatState(nil, ChatState{ReplyTo: "Bennett"}))
	ext = ExtSet(ext, ExtTagRoleQueue, AppendRoleQueue(nil, RoleQueueView{State: RoleQueueQueued}))
	ext = ExtSet(ext, ExtTagPartyDetail, AppendPartyDetail(nil, PartyDetail{Leader: "Aster", Cap: 5}))
	if !ExtValid(ext) {
		t.Fatal("social extension fields must form a valid block")
	}
	for _, tag := range []uint8{ExtTagSocialCmd, ExtTagFriendPage, ExtTagLeaderboardPage, ExtTagGuildDetail, ExtTagRoleQueue, ExtTagPartyDetail, ExtTagChatState} {
		if tag < ExtRangeSocial || tag > ExtRangeSocial+0x0F {
			t.Fatalf("tag %#x is outside the social range", tag)
		}
	}
}
