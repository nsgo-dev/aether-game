package protocol_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestCommandRefTrailerRoundTripAndLegacyLayout(t *testing.T) {
	legacy := protocol.EncodeCommand(protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimMailBase + 2})
	if len(legacy) != 3 {
		t.Fatalf("a Command without Ref must keep the 3-byte legacy layout, got %d bytes", len(legacy))
	}
	want := protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActPayCODMailBase, Ref: 0xBEEF}
	raw := protocol.EncodeCommand(want)
	if len(raw) != 5 {
		t.Fatalf("a Command with Ref is %d bytes, want 5", len(raw))
	}
	got, err := protocol.DecodeCommand(raw)
	if err != nil || got != want {
		t.Fatalf("DecodeCommand = %+v, %v; want %+v", got, err, want)
	}
	if _, err := protocol.DecodeCommand(raw[:4]); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("a half Ref must be truncated, got %v", err)
	}
	if got, err := protocol.DecodeCommand(legacy); err != nil || got.Ref != 0 {
		t.Fatalf("legacy command decodes with Ref 0, got %+v, %v", got, err)
	}
}

func TestEconActPayCODRangeIsFreeAndBelowClaim(t *testing.T) {
	if protocol.EconActPayCODMailBase < protocol.EconActPostBagBase+48 || protocol.EconActPayCODMailBase+16 > protocol.EconActClaimMailBase {
		t.Fatalf("pay-COD range %d..%d overlaps a neighbouring sub-action range", protocol.EconActPayCODMailBase, protocol.EconActPayCODMailBase+15)
	}
}

func TestRoomListKindTrailer(t *testing.T) {
	rooms := []protocol.RoomSummary{
		{RoomID: 1, Members: 12, Capacity: 50, Kind: protocol.RoomKindHub},
		{RoomID: 2, Tag: "spire-01", Members: 3, Capacity: 5, Kind: protocol.RoomKindStandalone},
		{RoomID: 3, Tag: "room-3", Members: 2, Capacity: 40, Kind: protocol.RoomKindInstance},
	}
	raw := protocol.EncodeRoomList(rooms)
	got, err := protocol.DecodeRoomList(raw)
	if err != nil {
		t.Fatalf("DecodeRoomList: %v", err)
	}
	for i := range rooms {
		if got[i] != rooms[i] {
			t.Fatalf("room %d = %+v, want %+v", i, got[i], rooms[i])
		}
	}

	// An older server sends no kind trailer: every room reads as standalone.
	legacy, err := protocol.DecodeRoomList(raw[:len(raw)-len(rooms)])
	if err != nil {
		t.Fatalf("legacy DecodeRoomList: %v", err)
	}
	for i, r := range legacy {
		if r.Kind != protocol.RoomKindStandalone || r.RoomID != rooms[i].RoomID {
			t.Fatalf("legacy room %d = %+v", i, r)
		}
	}
	if _, err := protocol.DecodeRoomList(raw[:len(raw)-1]); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("a partial kind trailer must be truncated, got %v", err)
	}
	bad := append([]byte(nil), raw...)
	bad[len(bad)-1] = protocol.RoomKindCount
	if _, err := protocol.DecodeRoomList(bad); !errors.Is(err, protocol.ErrBadMessage) {
		t.Fatalf("an unknown room kind must be rejected, got %v", err)
	}
}

func TestZoneTransferTagTrailer(t *testing.T) {
	want := protocol.ZoneTransfer{Kind: protocol.ZoneTransferToInstance, RoomID: 42, Wing: 1, Difficulty: 2, Tag: "room-42"}
	raw := protocol.EncodeZoneTransfer(want)
	got, err := protocol.DecodeZoneTransfer(raw)
	if err != nil || got != want {
		t.Fatalf("DecodeZoneTransfer = %+v, %v; want %+v", got, err, want)
	}
	if n := len(protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToHub, RoomID: 1})); n != 12 {
		t.Fatalf("a transfer without a tag must keep the 12-byte legacy layout, got %d", n)
	}
	if _, err := protocol.DecodeZoneTransfer(raw[:len(raw)-1]); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("a cut tag must be truncated, got %v", err)
	}
	long := protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToHub, RoomID: 1, Tag: strings.Repeat("x", protocol.MaxRoomLen+20)})
	if got, err := protocol.DecodeZoneTransfer(long); err != nil || len(got.Tag) != protocol.MaxRoomLen {
		t.Fatalf("an over-long tag must be clamped to MaxRoomLen, got %q, %v", got.Tag, err)
	}
}

func TestBossTelegraphInnerRadiusTrailer(t *testing.T) {
	base := protocol.Snapshot{RoomID: 7, Tick: 3, Boss: protocol.BossSnapshot{EntityID: 1, HP: 10, MaxHP: 10, TelegraphKind: 2, TelegraphRadius: 9}}
	plain := protocol.EncodeSnapshot(base)
	donut := base
	donut.Boss.TelegraphInnerRadius = 3.5
	raw := protocol.EncodeSnapshot(donut)
	if len(raw) != len(plain)+4 {
		t.Fatalf("the inner radius trailer must add exactly 4 bytes, plain=%d donut=%d", len(plain), len(raw))
	}
	got, err := protocol.DecodeSnapshot(raw)
	if err != nil || got.Boss.TelegraphInnerRadius != 3.5 {
		t.Fatalf("inner radius = %v, %v; want 3.5", got.Boss.TelegraphInnerRadius, err)
	}

	// Reusing a decoded snapshot must clear the radius when the next snapshot has none.
	if err := protocol.DecodeSnapshotInto(plain, &got); err != nil || got.Boss.TelegraphInnerRadius != 0 {
		t.Fatalf("reused decode kept inner radius %v (err %v)", got.Boss.TelegraphInnerRadius, err)
	}

	for _, v := range []float32{float32(math.NaN()), float32(math.Inf(1))} {
		bad := donut
		bad.Boss.TelegraphInnerRadius = v
		if _, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(bad)); !errors.Is(err, protocol.ErrInvalidFloat) {
			t.Fatalf("inner radius %v must be rejected as a non-finite float, got %v", v, err)
		}
	}
	neg := donut
	neg.Boss.TelegraphInnerRadius = -1
	if _, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(neg)); !errors.Is(err, protocol.ErrBadMessage) {
		t.Fatalf("a negative inner radius must be rejected, got %v", err)
	}
	if _, err := protocol.DecodeSnapshot(raw[:len(raw)-1]); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("a cut inner radius must be truncated, got %v", err)
	}
}

func TestSocialViewPartyInviteFrom(t *testing.T) {
	sv := &protocol.SocialView{PartyInviteFrom: "Amber", Transfer: &protocol.RoomTransferView{Seq: 1, Tag: "room-1"}}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(protocol.ProfileUpdate{Level: 3, Social: sv}))
	if err != nil || got.Social == nil || got.Social.PartyInviteFrom != "Amber" || got.Social.Transfer == nil {
		t.Fatalf("PartyInviteFrom round trip = %+v, %v", got.Social, err)
	}
	none, err := protocol.DecodeProfile(protocol.EncodeProfile(protocol.ProfileUpdate{Level: 3, Social: &protocol.SocialView{}}))
	if err != nil || none.Social == nil || none.Social.PartyInviteFrom != "" {
		t.Fatalf("empty PartyInviteFrom round trip = %+v, %v", none.Social, err)
	}
	long := &protocol.SocialView{PartyInviteFrom: strings.Repeat("n", protocol.MaxNameLen+9)}
	clamped, err := protocol.DecodeProfile(protocol.EncodeProfile(protocol.ProfileUpdate{Social: long}))
	if err != nil || len(clamped.Social.PartyInviteFrom) != protocol.MaxNameLen {
		t.Fatalf("PartyInviteFrom must be clamped to MaxNameLen, got %d bytes, %v", len(clamped.Social.PartyInviteFrom), err)
	}
}

func TestJoinCarriesMaxLengthAuthToken(t *testing.T) {
	token := strings.Repeat("a", protocol.MaxAuthTokenLen)
	got, err := protocol.DecodeJoin(protocol.EncodeJoin(protocol.Join{Room: "", Name: "Amber", AuthToken: token}))
	if err != nil || got.AuthToken != token {
		t.Fatalf("a MaxAuthTokenLen token must survive the wire unclipped: len=%d err=%v", len(got.AuthToken), err)
	}
}
