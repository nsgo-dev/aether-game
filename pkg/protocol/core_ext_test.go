package protocol

import (
	"reflect"
	"strings"
	"testing"
)

func sampleCoreLoopView() CoreLoopView {
	v := CoreLoopView{
		LevelCap:           30,
		TalentPointsEarned: 14,
		TalentPointsSpent:  9,
		RespecCost:         110,
		EndgameDungeonLeft: 5,
		Cooldowns: []ItemCooldownView{
			{Category: "potion", RemainingDsc: 87},
			{Category: "revive", RemainingDsc: 5999},
		},
	}
	v.Durability.Max[0], v.Durability.Cur[0] = 100, 0
	v.Durability.Max[1], v.Durability.Cur[1] = 100, 24
	v.Durability.RepairCost = 321
	return v
}

func TestCoreLoopRoundTrip(t *testing.T) {
	v := sampleCoreLoopView()
	got, ok := DecodeCoreLoop(AppendCoreLoop(nil, v))
	if !ok || !reflect.DeepEqual(got, v) {
		t.Fatalf("round trip = %+v (ok %v), want %+v", got, ok, v)
	}
	ext := ExtSet(nil, ExtTagCoreLoop, AppendCoreLoop(nil, v))
	if got, ok := CoreLoopOf(ext); !ok || !reflect.DeepEqual(got, v) {
		t.Fatalf("CoreLoopOf = %+v (ok %v)", got, ok)
	}
	if _, ok := CoreLoopOf(nil); ok {
		t.Fatal("an update without the field must report no core-loop view")
	}
	if !v.Durability.SlotLow(1, 0.25) || v.Durability.SlotLow(2, 0.25) || !v.Durability.SlotLow(0, 0.25) {
		t.Fatal("SlotLow must flag worn and broken slots only")
	}
	empty, ok := DecodeCoreLoop(AppendCoreLoop(nil, CoreLoopView{}))
	if !ok || empty.Cooldowns != nil {
		t.Fatalf("empty view = %+v (ok %v)", empty, ok)
	}
}

func TestCoreLoopEncodeDropsInvalidCooldowns(t *testing.T) {
	v := CoreLoopView{}
	v.Cooldowns = append(v.Cooldowns, ItemCooldownView{Category: ""}, ItemCooldownView{Category: strings.Repeat("x", maxCooldownCategoryLen+1)})
	for range MaxItemCooldowns + 4 {
		v.Cooldowns = append(v.Cooldowns, ItemCooldownView{Category: "food", RemainingDsc: 1})
	}
	got, ok := DecodeCoreLoop(AppendCoreLoop(nil, v))
	if !ok || len(got.Cooldowns) != MaxItemCooldowns {
		t.Fatalf("decoded %d cooldowns (ok %v), want %d", len(got.Cooldowns), ok, MaxItemCooldowns)
	}
}

func TestCoreLoopDecodeRejectsMalformed(t *testing.T) {
	good := AppendCoreLoop(nil, sampleCoreLoopView())
	cases := map[string][]byte{
		"empty":      nil,
		"version":    append([]byte{2}, good[1:]...),
		"truncated":  good[:len(good)-1],
		"fixed part": good[:coreLoopFixedLen-1],
		"trailing":   append(append([]byte(nil), good...), 0),
	}
	overCur := append([]byte(nil), good...)
	overCur[8+2] = 101 // Cur[2] above Max[2] (0)
	cases["cur above max"] = overCur
	tooMany := AppendCoreLoop(nil, CoreLoopView{})
	tooMany[len(tooMany)-1] = MaxItemCooldowns + 1
	cases["too many cooldowns"] = tooMany
	zeroName := AppendCoreLoop(nil, CoreLoopView{})
	zeroName[len(zeroName)-1] = 1
	zeroName = append(zeroName, 0, 0, 0)
	cases["empty name"] = zeroName
	for name, payload := range cases {
		if _, ok := DecodeCoreLoop(payload); ok {
			t.Errorf("%s payload must be rejected", name)
		}
	}
}
