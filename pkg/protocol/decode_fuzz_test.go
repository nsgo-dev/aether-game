package protocol_test

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Native Go fuzz targets for every decoder in pkg/protocol. Each target is seeded from the matching encoder (fuzzSeeds below, also committed under testdata/fuzz by TestWriteFuzzSeedCorpus) and checks three properties on any input: the decoder never panics, a successful decode holds no NaN/Inf float and no list longer than its wire cap, and a successful decode survives a round trip (encode(decode(x)) decodes to the same value and re-encodes to the same bytes). TestFuzzTargetsCoverEveryDecoder fails when a Decode function is added without a target here.
//
// CI runs each target for 30 s on main and briefly on pull requests through scripts/fuzz-protocol.sh.

// assertFinite fails when any float reachable from v is NaN or infinite.
func assertFinite(t *testing.T, v any) {
	t.Helper()
	var walk func(path string, rv reflect.Value)
	walk = func(path string, rv reflect.Value) {
		switch rv.Kind() {
		case reflect.Float32, reflect.Float64:
			f := rv.Float()
			if math.IsNaN(f) || math.IsInf(f, 0) {
				t.Fatalf("decoded non-finite float at %s: %v", path, f)
			}
		case reflect.Pointer, reflect.Interface:
			if !rv.IsNil() {
				walk(path, rv.Elem())
			}
		case reflect.Struct:
			for i := range rv.NumField() {
				walk(path+"."+rv.Type().Field(i).Name, rv.Field(i))
			}
		case reflect.Slice, reflect.Array:
			for i := range rv.Len() {
				walk(path+"[]", rv.Index(i))
			}
		case reflect.Map:
			it := rv.MapRange()
			for it.Next() {
				walk(path+"{}", it.Value())
			}
		}
	}
	walk("", reflect.ValueOf(v))
}

// assertMaxLen fails when a decoded list exceeds its wire cap.
func assertMaxLen(t *testing.T, what string, n, limit int) {
	t.Helper()
	if n > limit {
		t.Fatalf("decoded %s holds %d entries, over the cap of %d", what, n, limit)
	}
}

// roundTrip checks that a decoded value re-encodes to bytes that decode to the same value and re-encode identically.
func roundTrip[T any](t *testing.T, v T, enc func(T) []byte, dec func([]byte) (T, error)) {
	t.Helper()
	b1 := enc(v)
	v2, err := dec(b1)
	if err != nil {
		t.Fatalf("re-encoded value no longer decodes: %v\nvalue: %#v", err, v)
	}
	if !reflect.DeepEqual(v, v2) {
		t.Fatalf("round trip changed the value at %s", firstDiff("", reflect.ValueOf(v), reflect.ValueOf(v2)))
	}
	if b2 := enc(v2); !bytes.Equal(b1, b2) {
		t.Fatalf("round trip is not stable\nfirst:  %x\nsecond: %x", b1, b2)
	}
}

// firstDiff describes the first field path where a and b differ, for readable round-trip failures.
func firstDiff(path string, a, b reflect.Value) string {
	if a.Kind() != b.Kind() {
		return path + ": kind differs"
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Interface:
		if a.IsNil() || b.IsNil() {
			if a.IsNil() != b.IsNil() {
				return fmt.Sprintf("%s: nil %v vs %v", path, a.IsNil(), b.IsNil())
			}
			return ""
		}
		return firstDiff(path, a.Elem(), b.Elem())
	case reflect.Struct:
		for i := range a.NumField() {
			if d := firstDiff(path+"."+a.Type().Field(i).Name, a.Field(i), b.Field(i)); d != "" {
				return d
			}
		}
		return ""
	case reflect.Slice, reflect.Array:
		if a.Kind() == reflect.Slice && (a.IsNil() != b.IsNil()) {
			return fmt.Sprintf("%s: nil slice %v vs %v (len %d vs %d)", path, a.IsNil(), b.IsNil(), a.Len(), b.Len())
		}
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: len %d vs %d", path, a.Len(), b.Len())
		}
		for i := range a.Len() {
			if d := firstDiff(fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i)); d != "" {
				return d
			}
		}
		return ""
	default:
		if a.CanInterface() && b.CanInterface() && !reflect.DeepEqual(a.Interface(), b.Interface()) {
			return fmt.Sprintf("%s: %#v vs %#v", path, a.Interface(), b.Interface())
		}
		return ""
	}
}

// fuzzSeeds returns the seed inputs of each fuzz target, built from the encoders, including values the encoder must clamp (non-finite floats, oversize lists and strings).
func fuzzSeeds() map[string][][]byte {
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	longName := string(bytes.Repeat([]byte("n"), 300))

	hub := sampleHubSnapshot()
	full := fullHubSnapshot()
	withExt := sampleHubSnapshot()
	withExt.Ext = protocol.ExtSet(withExt.Ext, protocol.ExtTagTelegraphs, protocol.AppendTelegraphs(nil, []protocol.Telegraph{
		{EntityID: 7, Shape: protocol.TelegraphAvoid, X: 12.5, Z: -3, Radius: 6, ImpactTick: 900, TotalSec: 2.5},
		{EntityID: 8, Shape: protocol.TelegraphShockwave, X: 0, Z: 0, Radius: 14, InnerRadius: 5, ImpactTick: 920},
		{EntityID: 9, TargetPeer: 3, Shape: protocol.TelegraphTargeted, X: 4, Z: 4, ImpactTick: 930, TotalSec: 1.5},
	}))
	withExt.Ext = protocol.ExtSet(withExt.Ext, protocol.ExtTagAddTargets, protocol.AppendAddTargets(nil, []protocol.AddTarget{{EntityID: 7, TargetPeer: 2}}))
	nanSnap := sampleHubSnapshot()
	if len(nanSnap.Players) > 0 {
		nanSnap.Players[0].X = nan
	}
	nanSnap.Boss.Z = inf

	prof := protocol.ProfileUpdate{
		Level: 10, XP: 450, NextXP: 1200, Gold: 2500,
		LastNotice: "星穹庄园收获：+180 金币",
		Bag:        []protocol.BagItemView{{Slot: 0, ItemID: "health-potion", Count: 5}, {Slot: 2, ItemID: "aether-shard", Count: 24, Flags: 1}},
		Ops:        &protocol.OpsSystemView{IsGM: true, Announcements: []protocol.AnnouncementView{{ID: 1, Title: "庆典", Body: "双倍掉率"}}},
		Realm:      &protocol.RealmSystemView{ArenaRating: 1350, FactionRep: [4]uint16{500, 300, 120, 80}, HomeLevel: 2},
	}
	prof.Ext = protocol.ExtSet(prof.Ext, protocol.ExtTagCombatStats, protocol.AppendCombatStats(nil, protocol.CombatStatsView{Attack: 120, Healing: 100, MaxHealth: 900, CritChance: 0.1, CritDamage: 1.5}))
	prof.Ext = protocol.ExtSet(prof.Ext, protocol.ExtTagQuestProgress, protocol.AppendQuestProgress(nil, []protocol.QuestProgressEntry{{Index: 1, State: 1, Tracked: true, Progress: []uint16{2, 0}}}))
	prof.Ext = protocol.ExtSet(prof.Ext, protocol.ExtTagEventWindow, protocol.AppendEventWindow(nil, protocol.EventWindow{ServerNow: 1_700_000_000, Start: 1_699_990_000, End: 1_700_090_000, Active: true}))
	oversizeBag := protocol.ProfileUpdate{Level: 1}
	for i := range protocol.MaxBagItems + 8 {
		oversizeBag.Bag = append(oversizeBag.Bag, protocol.BagItemView{Slot: uint8(i), ItemID: "aether-shard", Count: 1})
	}

	var rooms []protocol.RoomSummary
	for i := range protocol.MaxRoomsList + 4 {
		rooms = append(rooms, protocol.RoomSummary{RoomID: uint64(i + 1), Tag: "spire", Members: 3, Capacity: 5, Kind: uint8(i % 3)})
	}

	var deltaEnc protocol.DeltaEncoder
	base := protocol.EncodeSnapshot(hub)
	cur := protocol.EncodeSnapshot(withExt)
	delta := deltaEnc.AppendDelta(nil, hub.Tick, base, cur)

	var friends protocol.FriendPage
	friends.Total = 30
	for range protocol.MaxFriendPageRows + 3 {
		friends.Rows = append(friends.Rows, protocol.FriendRow{Name: "白芷", Class: 1, Level: 20, Zone: "风起平原", Online: true, Affinity: 40})
	}
	friends.Blocked = []string{"影刃"}
	var board protocol.LeaderboardPage
	board.Total = 40
	for i := range protocol.MaxBoardPageRows + 2 {
		board.Rows = append(board.Rows, protocol.LeaderboardPageRow{Rank: uint16(i + 1), Name: "星落", Class: 2, Score: uint32(1000 - i)})
	}
	guild := protocol.GuildDetail{MyRank: 1, Level: 4, XP: 300, NextXP: 900, MOTD: "周三团本", BankGold: 5000, GoldLeft: 200, ItemsLeft: 3,
		Bank: []protocol.GuildBankSlotView{{ItemID: "aether-shard", Count: 40}},
		Log:  []protocol.GuildLogView{{At: 1_700_000_000, Member: "白芷", Withdraw: true, ItemID: "", Count: 100}},
	}
	party := protocol.PartyDetail{Leader: "Vanguard", Raid: false, Cap: 5, ReadyLeft: 12,
		Members: []protocol.PartyMemberDetail{{Name: "Vanguard", Class: 0, Level: 12, Online: true, Zone: "hub", Ready: 1}, {Name: "Cleric", Class: 1, Level: 11, Online: false}},
	}

	return map[string][][]byte{
		"FuzzDecodeJoin": {
			protocol.EncodeJoin(protocol.Join{Room: "spire-01", Name: "Vanguard", Class: 0}),
			protocol.EncodeJoin(protocol.Join{Room: longName, Name: longName, Class: 2, Gender: 1, AuthToken: "tok"}),
			protocol.EncodeJoin(protocol.Join{Name: "Cleric", Class: 1, Ext: protocol.ExtSet(nil, protocol.ExtTagTutorial, protocol.AppendTutorial(nil, protocol.TutorialView{Step: 1}))}),
		},
		"FuzzDecodeWelcome": {
			protocol.EncodeWelcome(protocol.Welcome{RoomID: 9, PeerID: 2, TickRate: 30, ArenaRadius: 22}),
			protocol.EncodeWelcome(protocol.Welcome{RoomID: 1, PeerID: 1, TickRate: 30, ArenaRadius: nan}),
		},
		"FuzzDecodeInput": {
			protocol.EncodeInput(protocol.Input{Seq: 4, MoveX: 0.7, MoveZ: -0.7, Yaw: 1.2, TargetID: 9, CastSlot: 2, Flags: 1}),
			protocol.EncodeInput(protocol.Input{Seq: 5, MoveX: nan, MoveZ: inf, Yaw: -inf}),
			protocol.EncodeInput(protocol.Input{Seq: 6, MoveX: 4, MoveZ: -4}),
			protocol.EncodeInputRepeat(protocol.Input{Seq: 8, MoveX: 1, SnapshotAck: 12}, protocol.Input{Seq: 7, MoveZ: 1}),
		},
		"FuzzDecodeSnapshot": {
			protocol.EncodeSnapshot(hub),
			protocol.EncodeSnapshot(full),
			protocol.EncodeSnapshot(withExt),
			protocol.EncodeSnapshot(nanSnap),
		},
		"FuzzDecodeSnapshotInto": {
			protocol.EncodeSnapshot(hub),
			protocol.EncodeSnapshot(withExt),
		},
		"FuzzDecodeCommand": {
			protocol.EncodeCommand(protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: 3}),
			protocol.EncodeCommand(protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: 1, Ref: 513}),
			protocol.EncodeCommand(protocol.Command{Kind: protocol.CmdEquipBagSlot, Ref: 2, Ext: &[]protocol.ExtField{{Tag: protocol.ExtTagSocialCmd, Data: protocol.AppendSocialCmd(nil, protocol.SocialCmd{Op: 1, A: 2, Name: "白芷", Text: "hi"})}}}),
		},
		"FuzzDecodeProfile": {
			protocol.EncodeProfile(prof),
			protocol.EncodeProfile(oversizeBag),
			protocol.EncodeProfile(protocol.ProfileUpdate{}),
		},
		"FuzzDecodeNotice": {
			// Literal wire forms (a coded notice, a joined pair with a nested reason, malformed separators, free text) so the committed corpus does not depend on template hashes.
			[]byte("@1x2y3z\x1faether-shard\x1f3"),
			[]byte("@1x2y3z\x1f2\x1e@r.trade.27\x1f@r.trade.19"),
			[]byte("@\x1f\x1e@zz\x1d\x1f"),
			[]byte("plain text"),
		},
		"FuzzDecodeChat": {
			protocol.EncodeChat(protocol.ChatMessage{Sender: "Vanguard", Text: "/roll"}),
			protocol.EncodeChat(protocol.ChatMessage{Sender: longName, Text: longName, System: true, Channel: 2, Target: "Cleric"}),
		},
		"FuzzDecodeRoomList": {
			protocol.EncodeRoomList(nil),
			protocol.EncodeRoomList(rooms),
		},
		"FuzzDecodeJoinReject": {
			protocol.EncodeJoinReject(protocol.JoinReject{Code: 2, Reason: "realm full"}),
			protocol.EncodeJoinReject(protocol.JoinReject{Code: 255, Reason: longName}),
		},
		"FuzzDecodeSnapshotAck": {
			protocol.EncodeSnapshotAck(0),
			protocol.EncodeSnapshotAck(math.MaxUint64),
		},
		"FuzzDeltaDecoderDecode": {
			delta,
			deltaEnc.AppendDelta(nil, hub.Tick, nil, cur),
		},
		"FuzzDecodeZoneTransfer": {
			protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: 1, RoomID: 77, Wing: 2, Difficulty: 3, Tag: "inst-77"}),
			protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: 0, RoomID: 1}),
		},
		"FuzzDecodeCombatStats": {
			protocol.AppendCombatStats(nil, protocol.CombatStatsView{Attack: 120, Healing: 100, MaxHealth: 900, Defense: 40, Mitigation: 0.2, CritChance: 0.15, CritDamage: 1.6, Haste: 0.1, ElementalMastery: 1.2, Dodge: 0.05}),
			protocol.AppendCombatStats(nil, protocol.CombatStatsView{Attack: nan, MaxHealth: inf}),
		},
		"FuzzDecodeDeathState": {
			protocol.AppendDeathState(nil, protocol.DeathStateView{Dead: true, AutoReleaseSec: 30, ResurrectCDSec: 120}),
			protocol.AppendDeathState(nil, protocol.DeathStateView{}),
		},
		"FuzzDecodeWingStage": {
			protocol.AppendWingStage(nil, protocol.WingStageView{Stage: 1, Stages: 3, Kind: 1, PacksCleared: 2, Packs: 4, Bosses: 1, AddsLeft: 5, PackName: "Frost Wardens", BossName: "Glacial Sovereign"}),
		},
		"FuzzDecodeInstanceQueue": {
			protocol.AppendInstanceQueue(nil, protocol.InstanceQueueView{Reason: 1, Position: 3, WaitSec: 45}),
		},
		"FuzzDecodeTutorial": {
			protocol.AppendTutorial(nil, protocol.TutorialView{Step: 2, Flags: 0}),
			protocol.AppendTutorial(nil, protocol.TutorialView{Step: 255, Flags: 255}),
		},
		"FuzzDecodeExplored": {
			protocol.AppendExplored(nil, nil),
			protocol.AppendExplored(nil, bytes.Repeat([]byte{0xA5}, protocol.ExploredMaskBytes)),
		},
		"FuzzDecodeExploredAdd": {
			protocol.AppendExploredAdd(nil, []uint16{0, 33, 1023}),
			protocol.AppendExploredAdd(nil, nil),
		},
		"FuzzDecodeWorldClock": {
			protocol.AppendWorldClock(nil, protocol.WorldClockView{DayLengthSec: 2880, Phase: 32768, Weather: []uint8{protocol.WeatherRain, protocol.WeatherSnow, protocol.WeatherClear, protocol.WeatherStorm}}),
			protocol.AppendWorldClock(nil, protocol.WorldClockView{DayLengthSec: 60}),
		},
		"FuzzDecodeQuestObjectives": {
			protocol.AppendQuestObjectives(nil, []protocol.QuestObjectiveArea{
				{QuestIndex: 3, Objective: 1, Tracked: true, X: 120.5, Z: -88, Radius: 8},
				{QuestIndex: 9, Objective: protocol.QuestObjectiveTurnIn, X: -4, Z: 6.5, Radius: 5},
			}),
			protocol.AppendQuestObjectives(nil, nil),
		},
		"FuzzDecodeTelegraphs": {
			protocol.AppendTelegraphs(nil, []protocol.Telegraph{
				{EntityID: 7, Shape: protocol.TelegraphAvoid, X: 12.5, Z: -3, Radius: 6, ImpactTick: 900, TotalSec: 2.5},
				{EntityID: 8, Shape: protocol.TelegraphShockwave, Radius: 14, InnerRadius: 5, ImpactTick: 920},
				{EntityID: 9, TargetPeer: 3, Shape: protocol.TelegraphTargeted, X: 4, Z: 4, ImpactTick: 930, TotalSec: 1.5},
				{EntityID: 10, TargetPeer: 2, Shape: protocol.TelegraphStack, Radius: 3, ImpactTick: 940, TotalSec: 4},
			}),
			protocol.AppendTelegraphs(nil, make([]protocol.Telegraph, protocol.MaxTelegraphs+5)),
			protocol.AppendTelegraphs(nil, []protocol.Telegraph{{EntityID: 1, Shape: protocol.TelegraphAvoid, X: nan, Radius: inf}}),
		},
		"FuzzDecodeProfessionSkills": {
			protocol.AppendProfessionSkills(nil, []protocol.ProfessionSkill{{Level: 40, XP: 120, Spec: 1}, {Level: 3}}),
			protocol.AppendProfessionSkills(nil, make([]protocol.ProfessionSkill, protocol.MaxProfessionSkills+3)),
		},
		"FuzzDecodeQuestProgress": {
			protocol.AppendQuestProgress(nil, []protocol.QuestProgressEntry{{Index: 0, State: 1, Tracked: true, Progress: []uint16{1, 2}}, {Index: 5, State: 2}}),
			protocol.AppendQuestProgress(nil, nil),
		},
		"FuzzDecodeAchievementExt": {
			protocol.AppendAchievementExt(nil, 0b1011, 0b0001, []uint32{4, 9, 0}, protocol.MaxAchievements),
			protocol.AppendAchievementExt(nil, 0, 0, nil, 0),
		},
		"FuzzDecodeEventWindow": {
			protocol.AppendEventWindow(nil, protocol.EventWindow{ServerNow: 1_700_000_000, Start: 1_699_990_000, End: 1_700_090_000, Festival: 2, Active: true}),
		},
		"FuzzDecodeSocialCmd": {
			protocol.AppendSocialCmd(nil, protocol.SocialCmd{Op: 3, A: 1, B: 2, Name: "白芷", Text: "公会招新"}),
			protocol.AppendSocialCmd(nil, protocol.SocialCmd{Op: 1, Name: longName, Text: string(bytes.Repeat([]byte("t"), protocol.MaxSocialText+40))}),
		},
		"FuzzDecodeFriendPage": {
			protocol.AppendFriendPage(nil, friends),
			protocol.AppendFriendPage(nil, protocol.FriendPage{}),
		},
		"FuzzDecodeLeaderboardPage": {
			protocol.AppendLeaderboardPage(nil, board),
		},
		"FuzzDecodeGuildDetail": {
			protocol.AppendGuildDetail(nil, guild),
			protocol.AppendGuildDetail(nil, protocol.GuildDetail{}),
		},
		"FuzzDecodeRoleQueue": {
			protocol.AppendRoleQueue(nil, protocol.RoleQueueView{State: 1, Roles: 7, Wing: 1, Difficulty: 2, WaitedSec: 30, EstWaitSec: 90, Queued: [3]uint16{1, 2, 6}}),
			protocol.AppendRoleQueue(nil, protocol.RoleQueueView{}),
		},
		"FuzzDecodePartyDetail": {
			protocol.AppendPartyDetail(nil, party),
		},
		"FuzzDecodeChatState": {
			protocol.AppendChatState(nil, protocol.ChatState{MutedSec: 20, ReplyTo: "Cleric"}),
			protocol.AppendChatState(nil, protocol.ChatState{}),
		},
		"FuzzAddTargetOf": {
			protocol.AppendAddTargets(nil, []protocol.AddTarget{{EntityID: 7, TargetPeer: 2}, {EntityID: 9, TargetPeer: 3}}),
			protocol.AppendAddTargets(nil, nil),
		},
		"FuzzDecodeCoreLoop": {
			protocol.AppendCoreLoop(nil, protocol.CoreLoopView{
				LevelCap: 30, TalentPointsEarned: 7, TalentPointsSpent: 5, RespecCost: 70,
				Durability:         protocol.DurabilityView{Cur: [protocol.EquipSlots]uint8{80, 100}, Max: [protocol.EquipSlots]uint8{100, 100}, RepairCost: 12},
				EndgameDungeonLeft: 3,
				Cooldowns:          []protocol.ItemCooldownView{{Category: "potion", RemainingDsc: 150}, {Category: "food", RemainingDsc: 9}},
			}),
			protocol.AppendCoreLoop(nil, protocol.CoreLoopView{}),
		},
		"FuzzDecodeInputAcks": {
			protocol.AppendInputAcks(nil, []protocol.InputAck{{PeerID: 1, Seq: 42, Speed: 6.5}, {PeerID: 9, Seq: 7, Speed: inf}}),
			protocol.AppendInputAcks(nil, nil),
		},
		"FuzzDecodeServerTime": {
			protocol.AppendServerTime(nil, 1797037350123),
			protocol.AppendServerTime(nil, 0),
		},
		"FuzzDecodeMailDetails": {
			protocol.AppendMailDetails(nil, []protocol.MailDetail{
				{ID: 100, ExpiresAt: 1799629350, Flags: protocol.MailFlagPlayer, Extra: []protocol.MailItemView{{ItemID: "mana-potion", Count: 5}, {ItemID: "zenith-blade", Count: 1, Bound: true}}},
				{ID: 101, ExpiresAt: 1799629351, Flags: protocol.MailFlagReturned},
			}),
			protocol.AppendMailDetails(nil, nil),
		},
		"FuzzDecodeEmotes": {
			protocol.AppendEmotes(nil, []protocol.EmoteState{{PeerID: 1, Emote: protocol.EmoteWave, ElapsedDsc: 12}, {PeerID: 7, Emote: protocol.EmoteDance}}),
			protocol.AppendEmotes(nil, nil),
		},
		"FuzzDecodeInspectRequest": {
			protocol.AppendInspectRequest(nil, 42),
		},
		"FuzzDecodeInspectResult": {
			protocol.AppendInspectResult(nil, protocol.InspectResult{PeerID: 3, Status: protocol.InspectOK, Name: "岚羽", Class: 2, Level: 30, ItemLevel: 245, Gear: [protocol.EquipSlots]protocol.InspectGear{{ItemID: "zenith-blade", Enhance: 7}, {ItemID: "knight-cuirass"}}, TalentRanks: [6]uint8{3, 2, 1}}),
			protocol.AppendInspectResult(nil, protocol.InspectResult{PeerID: 9, Status: protocol.InspectOutOfRange}),
		},
		"FuzzDecodeLootRolls": {
			protocol.AppendLootRolls(nil, protocol.LootRolls{
				Open:    []protocol.LootRollView{{ID: 4, ItemID: "glacier-blade", Count: 1, CanNeed: true, SecondsLeft: 55}, {ID: 5, ItemID: "mana-potion", Count: 3, MyChoice: protocol.LootChoiceGreed, SecondsLeft: 10}},
				Results: []protocol.LootRollResult{{ID: 2, ItemID: "frostweave-mantle", Count: 1, Winner: "星澜", Choice: protocol.LootChoiceNeed, Roll: 87}, {ID: 3, ItemID: "aether-shard", Count: 2, Choice: protocol.LootChoicePass}},
			}),
			protocol.AppendLootRolls(nil, protocol.LootRolls{}),
		},
		"FuzzDecodeAuctionQuery": {
			protocol.AppendAuctionQuery(nil, protocol.AuctionQuery{Name: "风之剑", IDs: []string{"iron-sword", "aether-shard"}, Slot: "weapon", Rarity: 3, MinLevel: 10, MaxLevel: 40, Sort: protocol.AuctionSortPriceAsc, Page: 2}),
			protocol.AppendAuctionQuery(nil, protocol.DefaultAuctionQuery()),
			protocol.AppendAuctionQuery(nil, protocol.AuctionQuery{Name: longName, MinLevel: 50, MaxLevel: 5, Sort: 200, Rarity: 9}),
		},
		"FuzzDecodeAuctionResult": {
			protocol.AppendAuctionResult(nil, protocol.AuctionResult{Query: protocol.AuctionQuery{Slot: protocol.AuctionSlotGear, Rarity: protocol.AuctionRarityAny, Sort: protocol.AuctionSortLevelDesc}, Pages: 4, Total: 61}),
			protocol.AppendAuctionResult(nil, protocol.AuctionResult{Query: protocol.DefaultAuctionQuery()}),
		},
	}
}

// addSeeds registers the encoder-built seeds of target name.
func addSeeds(f *testing.F, name string) {
	seeds, ok := fuzzSeeds()[name]
	if !ok || len(seeds) == 0 {
		f.Fatalf("no seeds for %s", name)
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Add([]byte{})
}

func FuzzDecodeJoin(f *testing.F) {
	addSeeds(f, "FuzzDecodeJoin")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeJoin(data)
		if err != nil {
			return
		}
		assertFinite(t, v)
		assertMaxLen(t, "join room", len(v.Room), protocol.MaxRoomLen)
		assertMaxLen(t, "join name", len(v.Name), protocol.MaxNameLen)
		assertMaxLen(t, "join token", len(v.AuthToken), protocol.MaxAuthTokenLen)
		assertMaxLen(t, "join ext", len(v.Ext), protocol.MaxExtFields)
		roundTrip(t, v, protocol.EncodeJoin, protocol.DecodeJoin)
	})
}

func FuzzDecodeWelcome(f *testing.F) {
	addSeeds(f, "FuzzDecodeWelcome")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeWelcome(data)
		if err != nil {
			return
		}
		assertFinite(t, v)
		assertMaxLen(t, "welcome ext", len(v.Ext), protocol.MaxExtFields)
		roundTrip(t, v, protocol.EncodeWelcome, protocol.DecodeWelcome)
	})
}

func FuzzDecodeInput(f *testing.F) {
	addSeeds(f, "FuzzDecodeInput")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeInput(data)
		if err != nil {
			return
		}
		assertFinite(t, v)
		encode := func(m protocol.Input) []byte {
			if m.HasPrev {
				return protocol.EncodeInputRepeat(m, m.Prev.Input())
			}
			return protocol.EncodeInput(m)
		}
		roundTrip(t, v, encode, protocol.DecodeInput)
	})
}

func checkSnapshot(t *testing.T, v protocol.Snapshot) {
	t.Helper()
	assertFinite(t, v)
	assertMaxLen(t, "snapshot players", len(v.Players), protocol.MaxPlayers)
	assertMaxLen(t, "snapshot adds", len(v.Adds), protocol.MaxAdds)
	assertMaxLen(t, "snapshot events", len(v.Events), protocol.MaxEvents)
	assertMaxLen(t, "snapshot drops", len(v.Drops), protocol.MaxLootDrops)
	assertMaxLen(t, "snapshot npcs", len(v.NPCs), protocol.MaxNPCs)
	assertMaxLen(t, "snapshot pets", len(v.Pets), protocol.MaxPetEntities)
	assertMaxLen(t, "snapshot ext", len(v.Ext), protocol.MaxExtFields)
	for _, p := range v.Players {
		assertMaxLen(t, "player buffs", len(p.Buffs), protocol.MaxPlayerBuffs)
	}
	assertMaxLen(t, "boss buffs", len(v.Boss.Buffs), protocol.MaxBossBuffs)
}

func FuzzDecodeSnapshot(f *testing.F) {
	addSeeds(f, "FuzzDecodeSnapshot")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeSnapshot(data)
		if err != nil {
			return
		}
		checkSnapshot(t, v)
		roundTrip(t, v, protocol.EncodeSnapshot, protocol.DecodeSnapshot)
	})
}

func FuzzDecodeSnapshotInto(f *testing.F) {
	addSeeds(f, "FuzzDecodeSnapshotInto")
	// A destination reused across inputs, as the client does, must never leak state from an earlier decode.
	var reused protocol.Snapshot
	f.Fuzz(func(t *testing.T, data []byte) {
		fresh, errFresh := protocol.DecodeSnapshot(data)
		errInto := protocol.DecodeSnapshotInto(data, &reused)
		if (errFresh == nil) != (errInto == nil) {
			t.Fatalf("DecodeSnapshot err %v but DecodeSnapshotInto err %v", errFresh, errInto)
		}
		if errInto != nil {
			return
		}
		checkSnapshot(t, reused)
		if a, b := protocol.EncodeSnapshot(fresh), protocol.EncodeSnapshot(reused); !bytes.Equal(a, b) {
			t.Fatalf("decoding into a reused snapshot differs from a fresh decode")
		}
	})
}

func FuzzDecodeCommand(f *testing.F) {
	addSeeds(f, "FuzzDecodeCommand")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeCommand(data)
		if err != nil {
			return
		}
		assertFinite(t, v)
		if v.Ext != nil {
			assertMaxLen(t, "command ext", len(*v.Ext), protocol.MaxExtFields)
		}
		roundTrip(t, v, protocol.EncodeCommand, protocol.DecodeCommand)
	})
}

func FuzzDecodeProfile(f *testing.F) {
	addSeeds(f, "FuzzDecodeProfile")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeProfile(data)
		if err != nil {
			return
		}
		assertFinite(t, v)
		assertMaxLen(t, "profile bag", len(v.Bag), protocol.MaxBagItems)
		assertMaxLen(t, "profile bank", len(v.Bank), protocol.MaxBankItems)
		assertMaxLen(t, "profile quests", len(v.Quests), protocol.MaxQuests)
		assertMaxLen(t, "profile buyback", len(v.Buyback), protocol.MaxBuybackItems)
		assertMaxLen(t, "profile ext", len(v.Ext), protocol.MaxExtFields)
		roundTrip(t, v, protocol.EncodeProfile, protocol.DecodeProfile)
	})
}

func FuzzDecodeChat(f *testing.F) {
	addSeeds(f, "FuzzDecodeChat")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeChat(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "chat sender", len(v.Sender), protocol.MaxNameLen)
		assertMaxLen(t, "chat text", len(v.Text), protocol.MaxChatLen)
		assertMaxLen(t, "chat target", len(v.Target), protocol.MaxNameLen)
		roundTrip(t, v, protocol.EncodeChat, protocol.DecodeChat)
	})
}

func FuzzDecodeNotice(f *testing.F) {
	addSeeds(f, "FuzzDecodeNotice")
	f.Fuzz(func(t *testing.T, data []byte) {
		s := string(data)
		parts, ok := protocol.DecodeNotice(s)
		if ok != protocol.IsCodedNotice(s) {
			t.Fatalf("DecodeNotice ok=%v for IsCodedNotice=%v: %q", ok, protocol.IsCodedNotice(s), s)
		}
		if ok && len(parts) == 0 {
			t.Fatalf("coded notice %q decoded to no parts", s)
		}
		// Rendering arbitrary input must not panic.
		_ = protocol.RenderNotice(s)
	})
}

func FuzzDecodeRoomList(f *testing.F) {
	addSeeds(f, "FuzzDecodeRoomList")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeRoomList(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "room list", len(v), protocol.MaxRoomsList)
		roundTrip(t, v, protocol.EncodeRoomList, protocol.DecodeRoomList)
	})
}

func FuzzDecodeJoinReject(f *testing.F) {
	addSeeds(f, "FuzzDecodeJoinReject")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeJoinReject(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "reject reason", len(v.Reason), protocol.MaxChatLen)
		roundTrip(t, v, protocol.EncodeJoinReject, protocol.DecodeJoinReject)
	})
}

func FuzzDecodeSnapshotAck(f *testing.F) {
	addSeeds(f, "FuzzDecodeSnapshotAck")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeSnapshotAck(data)
		if err != nil {
			return
		}
		roundTrip(t, v, protocol.EncodeSnapshotAck, protocol.DecodeSnapshotAck)
	})
}

func FuzzDeltaDecoderDecode(f *testing.F) {
	hub := protocol.EncodeSnapshot(sampleHubSnapshot())
	for _, s := range fuzzSeeds()["FuzzDeltaDecoderDecode"] {
		f.Add(s, hub)
		f.Add(s, []byte{})
	}
	var dec protocol.DeltaDecoder
	var enc protocol.DeltaEncoder
	f.Fuzz(func(t *testing.T, data, base []byte) {
		out, err := dec.Decode(data, base)
		if err != nil {
			return
		}
		assertMaxLen(t, "delta output bytes", len(out), protocol.MaxSnapshotBytes)
		got := bytes.Clone(out)
		tick, err := protocol.DeltaBaseTick(data)
		if err != nil {
			t.Fatalf("decodable delta has no base tick: %v", err)
		}
		again, err := dec.Decode(enc.AppendDelta(nil, tick, base, got), base)
		if err != nil {
			t.Fatalf("re-encoded delta no longer decodes: %v", err)
		}
		if !bytes.Equal(again, got) {
			t.Fatalf("delta round trip changed the snapshot bytes")
		}
	})
}

func FuzzDecodeZoneTransfer(f *testing.F) {
	addSeeds(f, "FuzzDecodeZoneTransfer")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeZoneTransfer(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "zone transfer tag", len(v.Tag), protocol.MaxRoomLen)
		roundTrip(t, v, protocol.EncodeZoneTransfer, protocol.DecodeZoneTransfer)
	})
}

// okDecoder adapts a (value, ok) extension decoder to the error form roundTrip takes.
func okDecoder[T any](dec func([]byte) (T, bool)) func([]byte) (T, error) {
	return func(b []byte) (T, error) {
		v, ok := dec(b)
		if !ok {
			return v, errMalformed
		}
		return v, nil
	}
}

type malformedError struct{}

func (malformedError) Error() string { return "malformed" }

var errMalformed error = malformedError{}

// appendOnly adapts an Append* extension encoder to the encode form roundTrip takes.
func appendOnly[T any](app func([]byte, T) []byte) func(T) []byte {
	return func(v T) []byte { return app(nil, v) }
}

func FuzzDecodeCombatStats(f *testing.F) {
	addSeeds(f, "FuzzDecodeCombatStats")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeCombatStats(data)
		if !ok {
			return
		}
		assertFinite(t, v)
		roundTrip(t, v, appendOnly(protocol.AppendCombatStats), okDecoder(protocol.DecodeCombatStats))
	})
}

func FuzzDecodeDeathState(f *testing.F) {
	addSeeds(f, "FuzzDecodeDeathState")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeDeathState(data)
		if !ok {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendDeathState), okDecoder(protocol.DecodeDeathState))
	})
}

func FuzzDecodeWingStage(f *testing.F) {
	addSeeds(f, "FuzzDecodeWingStage")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeWingStage(data)
		if err != nil {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendWingStage), protocol.DecodeWingStage)
	})
}

func FuzzDecodeInstanceQueue(f *testing.F) {
	addSeeds(f, "FuzzDecodeInstanceQueue")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeInstanceQueue(data)
		if err != nil {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendInstanceQueue), protocol.DecodeInstanceQueue)
	})
}

func FuzzDecodeTutorial(f *testing.F) {
	addSeeds(f, "FuzzDecodeTutorial")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeTutorial(data)
		if !ok {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendTutorial), okDecoder(protocol.DecodeTutorial))
	})
}

func FuzzDecodeExplored(f *testing.F) {
	addSeeds(f, "FuzzDecodeExplored")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeExplored(data)
		if !ok {
			return
		}
		enc := func(m [protocol.ExploredMaskBytes]byte) []byte { return protocol.AppendExplored(nil, m[:]) }
		roundTrip(t, v, enc, okDecoder(protocol.DecodeExplored))
	})
}

func FuzzDecodeExploredAdd(f *testing.F) {
	addSeeds(f, "FuzzDecodeExploredAdd")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeExploredAdd(data)
		if !ok {
			return
		}
		assertMaxLen(t, "added cells", len(v), protocol.MaxExploredAdd)
		roundTrip(t, v, appendOnly(protocol.AppendExploredAdd), okDecoder(protocol.DecodeExploredAdd))
	})
}

func FuzzDecodeWorldClock(f *testing.F) {
	addSeeds(f, "FuzzDecodeWorldClock")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeWorldClock(data)
		if !ok {
			return
		}
		assertMaxLen(t, "weather", len(v.Weather), protocol.MaxWorldClockBiomes)
		roundTrip(t, v, appendOnly(protocol.AppendWorldClock), okDecoder(protocol.DecodeWorldClock))
	})
}

func FuzzDecodeQuestObjectives(f *testing.F) {
	addSeeds(f, "FuzzDecodeQuestObjectives")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeQuestObjectives(data)
		if !ok {
			return
		}
		assertFinite(t, v)
		assertMaxLen(t, "objectives", len(v), protocol.MaxQuestObjectiveAreas)
		roundTrip(t, v, appendOnly(protocol.AppendQuestObjectives), okDecoder(protocol.DecodeQuestObjectives))
	})
}

func FuzzDecodeTelegraphs(f *testing.F) {
	addSeeds(f, "FuzzDecodeTelegraphs")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeTelegraphs(nil, data)
		if err != nil {
			return
		}
		assertFinite(t, v)
		assertMaxLen(t, "telegraphs", len(v), protocol.MaxTelegraphs)
		dec := func(b []byte) ([]protocol.Telegraph, error) { return protocol.DecodeTelegraphs(nil, b) }
		roundTrip(t, v, appendOnly(protocol.AppendTelegraphs), dec)
	})
}

func FuzzDecodeProfessionSkills(f *testing.F) {
	addSeeds(f, "FuzzDecodeProfessionSkills")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeProfessionSkills(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "profession skills", len(v), protocol.MaxProfessionSkills)
		roundTrip(t, v, appendOnly(protocol.AppendProfessionSkills), protocol.DecodeProfessionSkills)
	})
}

func FuzzDecodeQuestProgress(f *testing.F) {
	addSeeds(f, "FuzzDecodeQuestProgress")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeQuestProgress(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "quest progress entries", len(v), protocol.MaxQuestCatalog)
		roundTrip(t, v, appendOnly(protocol.AppendQuestProgress), protocol.DecodeQuestProgress)
	})
}

func FuzzDecodeAchievementExt(f *testing.F) {
	addSeeds(f, "FuzzDecodeAchievementExt")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeAchievementExt(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "achievement progress", len(v.Progress), 64)
		// The encoder writes a dense run from firstIdx, so re-encode each sparse entry on its own and merge.
		again := protocol.AchievementExt{Completed: v.Completed, Claimed: v.Claimed, Progress: map[uint8]uint32{}}
		for idx, p := range v.Progress {
			one, err := protocol.DecodeAchievementExt(protocol.AppendAchievementExt(nil, v.Completed, v.Claimed, []uint32{p}, int(idx)))
			if err != nil {
				t.Fatalf("re-encoded achievement entry %d no longer decodes: %v", idx, err)
			}
			if one.Completed != v.Completed || one.Claimed != v.Claimed {
				t.Fatalf("achievement masks changed in the round trip")
			}
			for k, x := range one.Progress {
				again.Progress[k] = x
			}
		}
		if len(v.Progress) > 0 && !reflect.DeepEqual(v, again) {
			t.Fatalf("achievement round trip changed the value\nfirst:  %#v\nsecond: %#v", v, again)
		}
	})
}

func FuzzDecodeEventWindow(f *testing.F) {
	addSeeds(f, "FuzzDecodeEventWindow")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeEventWindow(data)
		if err != nil {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendEventWindow), protocol.DecodeEventWindow)
	})
}

func FuzzDecodeSocialCmd(f *testing.F) {
	addSeeds(f, "FuzzDecodeSocialCmd")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeSocialCmd(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "social name", len(v.Name), protocol.MaxNameLen)
		assertMaxLen(t, "social text", len(v.Text), protocol.MaxSocialText)
		roundTrip(t, v, appendOnly(protocol.AppendSocialCmd), protocol.DecodeSocialCmd)
	})
}

func FuzzDecodeFriendPage(f *testing.F) {
	addSeeds(f, "FuzzDecodeFriendPage")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeFriendPage(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "friend rows", len(v.Rows), protocol.MaxFriendPageRows)
		assertMaxLen(t, "blocked rows", len(v.Blocked), protocol.MaxBlockPageRows)
		roundTrip(t, v, appendOnly(protocol.AppendFriendPage), protocol.DecodeFriendPage)
	})
}

func FuzzDecodeLeaderboardPage(f *testing.F) {
	addSeeds(f, "FuzzDecodeLeaderboardPage")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeLeaderboardPage(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "leaderboard rows", len(v.Rows), protocol.MaxBoardPageRows)
		roundTrip(t, v, appendOnly(protocol.AppendLeaderboardPage), protocol.DecodeLeaderboardPage)
	})
}

func FuzzDecodeGuildDetail(f *testing.F) {
	addSeeds(f, "FuzzDecodeGuildDetail")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeGuildDetail(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "guild bank", len(v.Bank), protocol.MaxGuildBankView)
		assertMaxLen(t, "guild log", len(v.Log), protocol.MaxGuildLogView)
		roundTrip(t, v, appendOnly(protocol.AppendGuildDetail), protocol.DecodeGuildDetail)
	})
}

func FuzzDecodeRoleQueue(f *testing.F) {
	addSeeds(f, "FuzzDecodeRoleQueue")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeRoleQueue(data)
		if err != nil {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendRoleQueue), protocol.DecodeRoleQueue)
	})
}

func FuzzDecodePartyDetail(f *testing.F) {
	addSeeds(f, "FuzzDecodePartyDetail")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodePartyDetail(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "party members", len(v.Members), protocol.MaxPartyDetailMembers)
		roundTrip(t, v, appendOnly(protocol.AppendPartyDetail), protocol.DecodePartyDetail)
	})
}

func FuzzDecodeChatState(f *testing.F) {
	addSeeds(f, "FuzzDecodeChatState")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeChatState(data)
		if err != nil {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendChatState), protocol.DecodeChatState)
	})
}

func FuzzAddTargetOf(f *testing.F) {
	addSeeds(f, "FuzzAddTargetOf")
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 2 {
			if _, ok := protocol.AddTargetOf(data, 0); ok {
				t.Fatalf("a payload shorter than its count reported a target")
			}
			return
		}
		// Every entry the payload lists must be found again; a malformed payload must report nothing.
		n := int(data[0]) | int(data[1])<<8
		valid := len(data) == 2+8*n && n <= 256
		for i := range min(n, (len(data)-2)/8) {
			off := 2 + 8*i
			id := uint32(data[off]) | uint32(data[off+1])<<8 | uint32(data[off+2])<<16 | uint32(data[off+3])<<24
			_, ok := protocol.AddTargetOf(data, id)
			if ok != valid {
				t.Fatalf("AddTargetOf(entity %d) ok=%v, payload valid=%v", id, ok, valid)
			}
		}
	})
}

func FuzzDecodeCoreLoop(f *testing.F) {
	addSeeds(f, "FuzzDecodeCoreLoop")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeCoreLoop(data)
		if !ok {
			return
		}
		assertMaxLen(t, "item cooldowns", len(v.Cooldowns), protocol.MaxItemCooldowns)
		roundTrip(t, v, appendOnly(protocol.AppendCoreLoop), okDecoder(protocol.DecodeCoreLoop))
	})
}

func FuzzDecodeInputAcks(f *testing.F) {
	addSeeds(f, "FuzzDecodeInputAcks")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeInputAcks(data)
		if err != nil {
			return
		}
		assertFinite(t, v)
		assertMaxLen(t, "input acks", len(v), protocol.MaxInputAcks)
		roundTrip(t, v, appendOnly(protocol.AppendInputAcks), protocol.DecodeInputAcks)
	})
}

func FuzzDecodeAuctionQuery(f *testing.F) {
	addSeeds(f, "FuzzDecodeAuctionQuery")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeAuctionQuery(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "auction query ids", len(v.IDs), protocol.MaxAuctionQueryIDs)
		roundTrip(t, v, appendOnly(protocol.AppendAuctionQuery), protocol.DecodeAuctionQuery)
	})
}

func FuzzDecodeAuctionResult(f *testing.F) {
	addSeeds(f, "FuzzDecodeAuctionResult")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeAuctionResult(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "auction query ids", len(v.Query.IDs), protocol.MaxAuctionQueryIDs)
		roundTrip(t, v, appendOnly(protocol.AppendAuctionResult), protocol.DecodeAuctionResult)
	})
}
