package protocol

import (
	"reflect"
	"testing"
)

func TestQuestProgressExtRoundTripsThroughAProfileUpdate(t *testing.T) {
	entries := []QuestProgressEntry{
		{Index: 24, State: QuestStateActive, Tracked: true, Progress: []uint16{3, 0, 65535}},
		{Index: 25, State: QuestStateReadyClaim},
		{Index: 56, State: QuestStateClaimed},
	}
	pu := ProfileUpdate{Ext: ExtSet(nil, ExtTagQuestProgress, AppendQuestProgress(nil, entries))}
	dec, err := DecodeProfile(EncodeProfile(pu))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	raw, ok := ExtGet(dec.Ext, ExtTagQuestProgress)
	if !ok {
		t.Fatal("ExtTagQuestProgress lost on the wire")
	}
	got, err := DecodeQuestProgress(raw)
	if err != nil {
		t.Fatalf("DecodeQuestProgress: %v", err)
	}
	if !reflect.DeepEqual(got, entries) {
		t.Fatalf("round trip = %+v, want %+v", got, entries)
	}
}

func TestQuestProgressExtRejectsMalformedPayloads(t *testing.T) {
	good := AppendQuestProgress(nil, []QuestProgressEntry{{Index: 30, State: QuestStateActive, Progress: []uint16{1, 2}}})
	cases := map[string][]byte{
		"empty":           nil,
		"truncated entry": good[:4],
		"truncated objs":  good[:len(good)-1],
		"trailing bytes":  append(append([]byte(nil), good...), 0),
		"bad state":       {1, 30, 0, QuestStateClaimed + 1, 0, 0},
		"index too large": {1, 0, 1, QuestStateActive, 0, 0},
		"too many objs":   {1, 30, 0, QuestStateActive, 0, maxQuestObjectives + 1},
	}
	for name, data := range cases {
		if _, err := DecodeQuestProgress(data); err == nil {
			t.Errorf("%s: DecodeQuestProgress accepted %v", name, data)
		}
	}
}

func TestAchievementExtRoundTrip(t *testing.T) {
	payload := AppendAchievementExt(nil, 1<<40|1<<3, 1<<3, []uint32{7, 0, 123456}, 24)
	got, err := DecodeAchievementExt(payload)
	if err != nil {
		t.Fatalf("DecodeAchievementExt: %v", err)
	}
	if got.Completed != 1<<40|1<<3 || got.Claimed != 1<<3 {
		t.Fatalf("masks = %x/%x", got.Completed, got.Claimed)
	}
	want := map[uint8]uint32{24: 7, 25: 0, 26: 123456}
	if !reflect.DeepEqual(got.Progress, want) {
		t.Fatalf("progress = %v, want %v", got.Progress, want)
	}
	if _, err := DecodeAchievementExt(payload[:len(payload)-1]); err == nil {
		t.Fatal("truncated achievement payload accepted")
	}
	if _, err := DecodeAchievementExt(AppendAchievementExt(nil, 0, 0, []uint32{1}, 64)); err == nil {
		t.Fatal("achievement index 64 accepted")
	}
}

func TestEventWindowExtRoundTrip(t *testing.T) {
	w := EventWindow{ServerNow: 1_781_000_000, Start: 1_780_000_000, End: 1_782_000_000, Festival: 2, Active: true}
	got, err := DecodeEventWindow(AppendEventWindow(nil, w))
	if err != nil || got != w {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, w)
	}
	if _, err := DecodeEventWindow(AppendEventWindow(nil, w)[:25]); err == nil {
		t.Fatal("truncated event window accepted")
	}
}

func TestQuestRefAddressesCatalogIndexes(t *testing.T) {
	cmd := Command{Kind: CmdQuestAction, Arg: QuestActClaimBase, Ref: QuestRef(40)}
	dec, err := DecodeCommand(EncodeCommand(cmd))
	if err != nil {
		t.Fatalf("DecodeCommand: %v", err)
	}
	if dec.Ref != 41 || dec.Arg != QuestActClaimBase {
		t.Fatalf("decoded %+v, want Ref 41 Arg %d", dec, QuestActClaimBase)
	}
}
