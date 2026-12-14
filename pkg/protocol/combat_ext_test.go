package protocol_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestCombatStatsExtRoundTripInProfileUpdate(t *testing.T) {
	want := protocol.CombatStatsView{Attack: 135, Healing: 135, MaxHealth: 414, Defense: 60, Mitigation: 0.214, CritChance: 0.21, CritDamage: 1.75, Haste: 0.10, ElementalMastery: 1.15, Dodge: 0.09}
	up := protocol.ProfileUpdate{Level: 3}
	up.Ext = protocol.ExtSet(up.Ext, protocol.ExtTagCombatStats, protocol.AppendCombatStats(nil, want))
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(up))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	payload, ok := protocol.ExtGet(got.Ext, protocol.ExtTagCombatStats)
	if !ok {
		t.Fatal("combat stats ext missing after round trip")
	}
	stats, ok := protocol.DecodeCombatStats(payload)
	if !ok || stats != want {
		t.Fatalf("DecodeCombatStats = %+v, %v; want %+v", stats, ok, want)
	}

	// A profile without the ext keeps its legacy encoding.
	if _, ok := protocol.ExtGet(protocol.ProfileUpdate{}.Ext, protocol.ExtTagCombatStats); ok {
		t.Fatal("empty profile reports a combat stats field")
	}
}

func TestCombatStatsExtRefusesMalformedPayloads(t *testing.T) {
	good := protocol.AppendCombatStats(nil, protocol.CombatStatsView{Attack: 100})
	cases := map[string][]byte{
		"empty":     nil,
		"truncated": good[:len(good)-1],
		"too few":   append([]byte{3}, good[1:13]...),
	}
	nan := append([]byte(nil), good...)
	bits := math.Float32bits(float32(math.NaN()))
	nan[1], nan[2], nan[3], nan[4] = byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24)
	cases["nan"] = nan
	for name, p := range cases {
		if _, ok := protocol.DecodeCombatStats(p); ok {
			t.Errorf("%s payload accepted", name)
		}
	}
	// A newer server may append fields: decoders keep the ones they know.
	longer := append([]byte{11}, good[1:]...)
	longer = append(longer, 0, 0, 0x80, 0x3f)
	if v, ok := protocol.DecodeCombatStats(longer); !ok || v.Attack != 100 {
		t.Errorf("payload with an extra trailing field: %+v %v", v, ok)
	}
}

func TestDeathStateExtRoundTrip(t *testing.T) {
	for _, want := range []protocol.DeathStateView{{}, {Dead: true, AutoReleaseSec: 58}, {ResurrectCDSec: 41}} {
		got, ok := protocol.DecodeDeathState(protocol.AppendDeathState(nil, want))
		if !ok || got != want {
			t.Errorf("death state %+v round-tripped to %+v (%v)", want, got, ok)
		}
	}
	if _, ok := protocol.DecodeDeathState([]byte{2, 0, 0, 0, 0}); ok {
		t.Error("unknown flag bits accepted")
	}
}

func TestCastFailReasonTravelsInEventValue(t *testing.T) {
	snap := protocol.Snapshot{Events: []protocol.CombatEvent{{ID: 7, Kind: protocol.EventCastFail, SourcePeer: 3, TargetID: 3, Value: int32(protocol.CastFailLineOfSight), Label: "视线受阻"}}}
	got, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snap))
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	if len(got.Events) != 1 || uint8(got.Events[0].Value) != protocol.CastFailLineOfSight {
		t.Fatalf("cast fail event = %+v", got.Events)
	}
}

func TestCombatLogEventKindsRoundTrip(t *testing.T) {
	kinds := []uint8{protocol.EventDeath, protocol.EventKill, protocol.EventBuffApplied, protocol.EventDebuffApplied}
	for i, k := range kinds {
		if k != protocol.EventAchievement+1+uint8(i) {
			t.Fatalf("combat log kind %d = %d, want %d (after EventAchievement)", i, k, protocol.EventAchievement+1+uint8(i))
		}
	}
	if protocol.CombatEventKindCount != protocol.EventDebuffApplied+1 {
		t.Fatal("CombatEventKindCount out of date")
	}
	snap := protocol.Snapshot{Events: []protocol.CombatEvent{
		{ID: 1, Kind: protocol.EventDeath, TargetID: 5, Label: "Void Bolt"},
		{ID: 2, Kind: protocol.EventKill, SourcePeer: 2, TargetID: 101},
		{ID: 3, Kind: protocol.EventBuffApplied, SourcePeer: 2, TargetID: 9, Value: 5, Label: "aegis-shield"},
		{ID: 4, Kind: protocol.EventDebuffApplied, SourcePeer: 2, TargetID: 1, Value: 2, Label: "cc-stun"},
	}}
	got, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snap))
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	if len(got.Events) != len(snap.Events) {
		t.Fatalf("events = %+v", got.Events)
	}
	for i := range snap.Events {
		if got.Events[i] != snap.Events[i] {
			t.Fatalf("event %d = %+v, want %+v", i, got.Events[i], snap.Events[i])
		}
	}
}

func TestBuybackHoldsTwelveEntries(t *testing.T) {
	if protocol.MaxBuybackItems != 12 {
		t.Fatalf("MaxBuybackItems = %d, want 12", protocol.MaxBuybackItems)
	}
	if int(protocol.ShopActBuybackBase)+protocol.MaxBuybackItems > int(protocol.ShopActSellJunk) || int(protocol.ShopActBuybackBase)+protocol.MaxBuybackItems > int(protocol.ShopActVendorBuyBase) {
		t.Fatal("buyback sub-actions overlap the next CmdShopAction range")
	}
	var up protocol.ProfileUpdate
	for i := range 13 {
		up.Buyback = append(up.Buyback, protocol.BuybackView{ItemID: fmt.Sprintf("item-%d", i), Count: uint16(i + 1), Price: uint16(10 * (i + 1))})
	}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(up))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	if len(got.Buyback) != 12 {
		t.Fatalf("decoded %d buyback entries, want the newest 12 (13th dropped by the encoder)", len(got.Buyback))
	}
	for i, b := range got.Buyback {
		if b != up.Buyback[i] {
			t.Fatalf("buyback[%d] = %+v, want %+v", i, b, up.Buyback[i])
		}
	}
}

func TestCombatCommandRoundTrip(t *testing.T) {
	for _, cmd := range []protocol.Command{
		{Kind: protocol.CmdCombatAction, Arg: protocol.CombatActRelease},
		{Kind: protocol.CmdCombatAction, Arg: protocol.CombatActResurrect},
		{Kind: protocol.CmdShopAction, Arg: protocol.ShopActVendorBuyBase + 3, Ref: 3},
	} {
		got, err := protocol.DecodeCommand(protocol.EncodeCommand(cmd))
		if err != nil || got != cmd {
			t.Errorf("command %+v round-tripped to %+v (%v)", cmd, got, err)
		}
	}
}
