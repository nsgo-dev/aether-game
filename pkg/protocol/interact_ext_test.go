package protocol_test

import (
	"reflect"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// TestWelcomeServerTimeIsOptional round-trips a Welcome carrying the server clock and checks a Welcome from an older server (no ext block) still decodes, reporting no server time.
func TestWelcomeServerTimeIsOptional(t *testing.T) {
	const ms = int64(1797037350123)
	w := protocol.Welcome{RoomID: 7, PeerID: 3, TickRate: 30, ArenaRadius: 40, Ext: []protocol.ExtField{{Tag: protocol.ExtTagServerTime, Data: protocol.AppendServerTime(nil, ms)}}}
	got, err := protocol.DecodeWelcome(protocol.EncodeWelcome(w))
	if err != nil {
		t.Fatalf("DecodeWelcome: %v", err)
	}
	if v, ok := protocol.WelcomeServerTime(got); !ok || v != ms {
		t.Fatalf("server time = %d ok=%v, want %d", v, ok, ms)
	}
	old, err := protocol.DecodeWelcome(protocol.EncodeWelcome(protocol.Welcome{RoomID: 7, PeerID: 3, TickRate: 30, ArenaRadius: 40}))
	if err != nil {
		t.Fatalf("legacy DecodeWelcome: %v", err)
	}
	if _, ok := protocol.WelcomeServerTime(old); ok {
		t.Fatal("a Welcome without the field must report no server time")
	}
	if _, ok := protocol.DecodeServerTime([]byte{1, 2, 3}); ok {
		t.Fatal("a truncated server time must be refused")
	}
}

// TestMailDetailsCarrySixAttachments encodes a letter with six item stacks (one in MailView, five in the detail) and expiry, and refuses a detail with more than MaxMailAttachments-1 extra stacks.
func TestMailDetailsCarrySixAttachments(t *testing.T) {
	extra := []protocol.MailItemView{{ItemID: "mana-potion", Count: 5}, {ItemID: "elixir-fury", Count: 2}, {ItemID: "scroll-haste", Count: 1}, {ItemID: "aether-shard", Count: 30}, {ItemID: "zenith-blade", Count: 1, Bound: true}}
	in := []protocol.MailDetail{{ID: 101, ExpiresAt: 1799629350, Flags: protocol.MailFlagPlayer, Extra: extra}}
	got, err := protocol.DecodeMailDetails(protocol.AppendMailDetails(nil, in))
	if err != nil || !reflect.DeepEqual(got, in) {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
	all := protocol.MailAttachments(protocol.MailView{ID: 101, ItemID: "health-potion", ItemCount: 3}, got[0])
	if len(all) != protocol.MaxMailAttachments || all[0].ItemID != "health-potion" || all[5].ItemID != "zenith-blade" || !all[5].Bound {
		t.Fatalf("attachments = %+v", all)
	}
	// A hand-built payload with six extra stacks (seven in total) is refused.
	bad := []byte{1, 101, 0, 0, 0, 0, 0, 0, protocol.MaxMailAttachments}
	for range protocol.MaxMailAttachments {
		bad = append(bad, 1, 'x', 1, 0, 0)
	}
	if _, err := protocol.DecodeMailDetails(bad); err == nil {
		t.Fatal("a letter with more than six attachments must be refused")
	}
}

// TestEmoteFilterKeepsOnlyObservedPlayers trims the snapshot's emote list to the players an observer receives.
func TestEmoteFilterKeepsOnlyObservedPlayers(t *testing.T) {
	ext := []protocol.ExtField{
		{Tag: protocol.ExtTagEmotes, Data: protocol.AppendEmotes(nil, []protocol.EmoteState{{PeerID: 1, Emote: protocol.EmoteWave}, {PeerID: 2, Emote: protocol.EmoteDance, ElapsedDsc: 30}})},
		{Tag: protocol.ExtTagInputAck, Data: []byte{0}},
	}
	var f protocol.EmoteFilter
	near := f.ForObserver(ext, []protocol.PlayerSnapshot{{PeerID: netplay.PeerID(2)}, {PeerID: netplay.PeerID(3)}})
	if s, ok := protocol.EmoteOf(near, 2); !ok || s.Emote != protocol.EmoteDance || s.ElapsedDsc != 30 {
		t.Fatalf("observed dancer = %+v ok=%v", s, ok)
	}
	if _, ok := protocol.EmoteOf(near, 1); ok {
		t.Fatal("an emote of a player outside the observer's view must be dropped")
	}
	if _, ok := protocol.ExtGet(near, protocol.ExtTagInputAck); !ok {
		t.Fatal("other ext fields must be kept")
	}
	far := f.ForObserver(ext, []protocol.PlayerSnapshot{{PeerID: netplay.PeerID(9)}})
	if _, ok := protocol.ExtGet(far, protocol.ExtTagEmotes); ok {
		t.Fatal("the emote field must be dropped when no emoting player is in view")
	}
	if _, err := protocol.DecodeEmotes(protocol.AppendEmotes(nil, []protocol.EmoteState{{PeerID: 1, Emote: protocol.EmoteCount}})); err == nil {
		t.Fatal("an unknown emote must be refused")
	}
	if protocol.EmoteCount-1 < 10 {
		t.Fatalf("at least 10 emotes are required, have %d", protocol.EmoteCount-1)
	}
}

// TestInspectAndLootRollPayloads round-trips an inspect answer and a loot roll list and refuses malformed ones.
func TestInspectAndLootRollPayloads(t *testing.T) {
	res := protocol.InspectResult{PeerID: 4, Status: protocol.InspectOK, Name: "岚羽", Class: 1, Level: 42, ItemLevel: 310, TalentRanks: [6]uint8{5, 4, 3, 2, 1}}
	res.Gear[0] = protocol.InspectGear{ItemID: "zenith-blade", Enhance: 10}
	got, err := protocol.DecodeInspectResult(protocol.AppendInspectResult(nil, res))
	if err != nil || !reflect.DeepEqual(got, res) {
		t.Fatalf("inspect round trip = %+v, %v", got, err)
	}
	refused := protocol.InspectResult{PeerID: 4, Status: protocol.InspectOutOfRange}
	if got, err := protocol.DecodeInspectResult(protocol.AppendInspectResult(nil, refused)); err != nil || got != refused {
		t.Fatalf("refused inspect round trip = %+v, %v", got, err)
	}
	if _, err := protocol.DecodeInspectResult([]byte{4, 0, 0, 0, protocol.InspectStatusCount}); err == nil {
		t.Fatal("an unknown inspect status must be refused")
	}
	rolls := protocol.LootRolls{
		Open:    []protocol.LootRollView{{ID: 1, ItemID: "glacier-blade", Count: 1, CanNeed: true, SecondsLeft: 60}},
		Results: []protocol.LootRollResult{{ID: 0, ItemID: "mana-potion", Count: 2, Winner: "星澜", Choice: protocol.LootChoiceGreed, Roll: 64}},
	}
	gotRolls, err := protocol.DecodeLootRolls(protocol.AppendLootRolls(nil, rolls))
	if err != nil || !reflect.DeepEqual(gotRolls, rolls) {
		t.Fatalf("loot roll round trip = %+v, %v", gotRolls, err)
	}
	bad := protocol.AppendLootRolls(nil, rolls)
	if _, err := protocol.DecodeLootRolls(append(bad, 0)); err == nil {
		t.Fatal("trailing bytes must be refused")
	}
}
