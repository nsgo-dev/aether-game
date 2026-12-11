package protocol

import (
	"strings"
	"testing"
)

func TestWingStageRoundTripAndBounds(t *testing.T) {
	v := WingStageView{Stage: 2, Stages: 5, Kind: WingStageBoss, PacksCleared: 2, Packs: 3, BossesDown: 0, Bosses: 2, AddsLeft: 0, PackName: "", BossName: "疾风守望者·赛琳"}
	got, err := DecodeWingStage(AppendWingStage(nil, v))
	if err != nil || got != v {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, v)
	}
	long := WingStageView{Stage: 0, Stages: 1, PackName: strings.Repeat("霜", 40), BossName: "x"}
	got, err = DecodeWingStage(AppendWingStage(nil, long))
	if err != nil || len(got.PackName) > maxWingStageName || !strings.HasPrefix(long.PackName, got.PackName) {
		t.Fatalf("long name = %q, %v", got.PackName, err)
	}
	// Missing names, stage out of range, unknown kind, more packs cleared than exist, trailing byte.
	bad := [][]byte{
		nil,
		{0, 1, 0, 0, 0, 0, 0, 0},
		AppendWingStage(nil, WingStageView{Stage: 3, Stages: 3}),
		AppendWingStage(nil, WingStageView{Stages: 1, Kind: 2}),
		AppendWingStage(nil, WingStageView{Stages: 1, PacksCleared: 2, Packs: 1}),
		append(AppendWingStage(nil, v), 0),
	}
	for i, p := range bad {
		if _, err := DecodeWingStage(p); err == nil {
			t.Errorf("case %d: DecodeWingStage accepted %v", i, p)
		}
	}
}

func TestInstanceQueueRoundTripAndExtTrailer(t *testing.T) {
	v := InstanceQueueView{Reason: InstanceQueueFull, Position: 3, WaitSec: 42}
	got, err := DecodeInstanceQueue(AppendInstanceQueue(nil, v))
	if err != nil || got != v {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
	if _, err := DecodeInstanceQueue([]byte{9, 0, 0, 0, 0}); err == nil {
		t.Fatal("unknown reason accepted")
	}
	if _, err := DecodeInstanceQueue([]byte{1, 0}); err == nil {
		t.Fatal("short payload accepted")
	}
	if ExtTagWingStage < ExtRangeDungeonsOps || ExtTagInstanceQueue > ExtRangeDungeonsOps+0x0F || ExtTagWingStage == ExtTagInstanceQueue {
		t.Fatal("dungeon ext tags outside their range")
	}
	ext := ExtSet(nil, ExtTagInstanceQueue, AppendInstanceQueue(nil, v))
	raw, ok := ExtGet(ext, ExtTagInstanceQueue)
	if !ok {
		t.Fatal("ExtGet missed the instance queue field")
	}
	if got, err := DecodeInstanceQueue(raw); err != nil || got != v {
		t.Fatalf("ext round trip = %+v, %v", got, err)
	}
}
