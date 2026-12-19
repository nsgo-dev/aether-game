package protocol_test

import (
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestJoinRoundTrip(t *testing.T) {
	want := protocol.Join{Room: "spire-01", Name: "Lumine", Class: 2}
	got, err := protocol.DecodeJoin(protocol.EncodeJoin(want))
	if err != nil {
		t.Fatalf("DecodeJoin error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DecodeJoin = %+v, want %+v", got, want)
	}
}

func TestWelcomeRoundTrip(t *testing.T) {
	want := protocol.Welcome{RoomID: 42, PeerID: netplay.PeerID(7), TickRate: 30, ArenaRadius: 18.5}
	got, err := protocol.DecodeWelcome(protocol.EncodeWelcome(want))
	if err != nil {
		t.Fatalf("DecodeWelcome error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DecodeWelcome = %+v, want %+v", got, want)
	}
}

func TestInputRoundTripAndRejectNaN(t *testing.T) {
	want := protocol.Input{
		Seq:        99,
		MoveX:      -0.5,
		MoveZ:      1.0,
		Yaw:        1.25,
		TargetID:   1,
		AllyTarget: 3,
		CastSlot:   2,
		Flags:      protocol.InputFlagTabTarget | protocol.InputFlagRestart,
	}
	got, err := protocol.DecodeInput(protocol.EncodeInput(want))
	if err != nil {
		t.Fatalf("DecodeInput error: %v", err)
	}
	if got != want {
		t.Fatalf("DecodeInput = %+v, want %+v", got, want)
	}
	legacy := protocol.EncodeInput(want)
	want.SnapshotAck = 1<<40 + 19
	raw := protocol.EncodeInput(want)
	if len(legacy) != 27 || len(raw) != 35 || !reflect.DeepEqual(raw[:27], legacy) {
		t.Fatalf("snapshot receipt changed the input prefix: %x -> %x", legacy, raw)
	}
	if got, err := protocol.DecodeInput(raw); err != nil || got != want {
		t.Fatalf("input with receipt = %+v, %v", got, err)
	}
	for n := 28; n < 35; n++ {
		if _, err := protocol.DecodeInput(raw[:n]); !errors.Is(err, protocol.ErrTruncated) {
			t.Fatalf("partial snapshot receipt at length %d: %v", n, err)
		}
	}

	bad := protocol.EncodeInput(protocol.Input{MoveX: float32(math.NaN())})
	if _, err := protocol.DecodeInput(bad); !errors.Is(err, protocol.ErrInvalidFloat) {
		t.Fatalf("NaN input error = %v, want ErrInvalidFloat", err)
	}
}

func TestInputRepeatRoundTrip(t *testing.T) {
	cur := protocol.Input{
		Seq:         100,
		MoveX:       1,
		Yaw:         0.5,
		TargetID:    4,
		CastSlot:    2,
		Flags:       protocol.InputFlagDash,
		SnapshotAck: 19,
	}
	prev := protocol.Input{
		Seq:        99,
		MoveZ:      -0.8,
		AllyTarget: 7,
		Flags:      protocol.InputFlagJump,
	}
	raw := protocol.EncodeInputRepeat(cur, prev)
	if len(raw) != 61 {
		t.Fatalf("EncodeInputRepeat length = %d, want 61", len(raw))
	}
	got, err := protocol.DecodeInput(raw)
	if err != nil {
		t.Fatalf("DecodeInput repeat error: %v", err)
	}
	want := cur
	want.HasPrev = true
	want.Prev = protocol.InputEcho{
		Seq: prev.Seq, MoveX: prev.MoveX, MoveZ: prev.MoveZ, Yaw: prev.Yaw,
		TargetID: prev.TargetID, AllyTarget: prev.AllyTarget, CastSlot: prev.CastSlot, Flags: prev.Flags,
	}
	if got != want {
		t.Fatalf("DecodeInput repeat = %+v, want %+v", got, want)
	}
	if echo := got.Prev.Input(); echo != prev {
		t.Fatalf("InputEcho.Input() = %+v, want %+v", echo, prev)
	}
	cur.SnapshotAck = 0
	if raw := protocol.EncodeInputRepeat(cur, prev); len(raw) != 61 {
		t.Fatalf("EncodeInputRepeat without a receipt length = %d, want 61", len(raw))
	} else if got, err := protocol.DecodeInput(raw); err != nil || got.HasPrev != true || got.SnapshotAck != 0 {
		t.Fatalf("DecodeInput repeat without a receipt = %+v, %v", got, err)
	}
	for n := 36; n < 61; n++ {
		if _, err := protocol.DecodeInput(raw[:n]); !errors.Is(err, protocol.ErrTruncated) {
			t.Fatalf("partial repeat at length %d: %v", n, err)
		}
	}
	bad := protocol.EncodeInputRepeat(cur, prev)
	binary.LittleEndian.PutUint32(bad[39:43], math.Float32bits(float32(math.NaN())))
	if _, err := protocol.DecodeInput(bad); !errors.Is(err, protocol.ErrInvalidFloat) {
		t.Fatalf("non-finite echoed movement error = %v, want ErrInvalidFloat", err)
	}
	gap := protocol.EncodeInputRepeat(cur, protocol.Input{Seq: 97, MoveZ: 1})
	if _, err := protocol.DecodeInput(gap); !errors.Is(err, protocol.ErrBadMessage) {
		t.Fatalf("non-consecutive echoed sequence error = %v, want ErrBadMessage", err)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	want := protocol.Snapshot{
		RoomID:         7,
		Tick:           1234,
		Zone:           protocol.ZoneDungeon,
		EncounterIndex: 1,
		EncounterState: protocol.EncounterActive,
		EncounterSec:   41.5,
		Boss: protocol.BossSnapshot{
			EntityID:          1,
			X:                 1.5,
			Y:                 0,
			Z:                 -3.25,
			Yaw:               0.75,
			HP:                840,
			MaxHP:             2200,
			TargetPeer:        2,
			Phase:             2,
			Flags:             protocol.BossFlagInterruptible | protocol.BossFlagExposed | protocol.BossFlagShielded,
			CastName:          "Void Bolt",
			CastProgress:      0.6,
			TelegraphKind:     protocol.TelegraphStack,
			TelegraphX:        2.0,
			TelegraphZ:        -2.0,
			TelegraphRadius:   4.2,
			TelegraphProgress: 0.6,
		},
		Adds: []protocol.AddSnapshot{
			{EntityID: 10, Name: "Frost Crystal", X: -6.5, Y: 0, Z: -3.0, HP: 180, MaxHP: 240},
		},
		Players: []protocol.PlayerSnapshot{
			{
				PeerID:       2,
				Name:         "Vanguard",
				Class:        0,
				Gender:       protocol.GenderMale,
				Appearance:   protocol.Appearance{HairStyle: 1, HairColor: 3, EyeColor: 1, EyeStyle: 3, EyeSize: 3, SkinTone: 1, OutfitColor: 4, BodyScale: 3},
				X:            -4.0,
				Y:            0,
				Z:            5.0,
				Yaw:          -0.5,
				HP:           310,
				MaxHP:        360,
				Mana:         85,
				MaxMana:      100,
				Energy:       74.5,
				ComboStep:    2,
				TargetID:     1,
				AllyTarget:   3,
				CastingSlot:  1,
				CastProgress: 0.4,
				Cooldowns:    [protocol.AbilitySlots]float32{0.5, 2.0, 0, 1.25, 3.5, 0},
				Threat:       420,
				DamageDone:   510,
				HealingDone:  120,
				Shield:       78,
				GCD:          0.25,
				PotionCD:     8.5,
				DamageTaken:  245,
				Overhealing:  44,
				CritHits:     7,
				TotalHits:    19,
				ThreatPct:    100,
				CombatFlags:  protocol.CombatFlagInCombat | protocol.CombatFlagHasAggro,
				Flags:        protocol.PlayerFlagShielded | protocol.PlayerFlagCursed | protocol.PlayerFlagBot,
			},
		},
		Events: []protocol.CombatEvent{
			{
				ID:         11,
				Kind:       protocol.EventInterrupt,
				SourcePeer: 2,
				TargetID:   1,
				FromX:      -4.0,
				FromZ:      5.0,
				ToX:        1.5,
				ToZ:        -3.25,
				Value:      18,
				Label:      "Disrupt Bash",
			},
		},
	}

	got, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(want))
	if err != nil {
		t.Fatalf("DecodeSnapshot error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DecodeSnapshot = %+v, want %+v", got, want)
	}
}

func TestCommandAndProfileRoundTrip(t *testing.T) {
	cmd := protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: 3}
	gotCmd, err := protocol.DecodeCommand(protocol.EncodeCommand(cmd))
	if err != nil {
		t.Fatalf("DecodeCommand: %v", err)
	}
	if gotCmd != cmd {
		t.Fatalf("DecodeCommand = %+v, want %+v", gotCmd, cmd)
	}

	chat := protocol.ChatMessage{Sender: "Lumine", Text: "Ready to pull Frostspire!", System: false}
	gotChat, err := protocol.DecodeChat(protocol.EncodeChat(chat))
	if err != nil {
		t.Fatalf("DecodeChat: %v", err)
	}
	if gotChat != chat {
		t.Fatalf("DecodeChat = %+v, want %+v", gotChat, chat)
	}

	sysChat := protocol.ChatMessage{Sender: "System", Text: "Lumine rolls 87 (1-100)", System: true}
	gotSys, err := protocol.DecodeChat(protocol.EncodeChat(sysChat))
	if err != nil {
		t.Fatalf("DecodeChat system: %v", err)
	}
	if gotSys != sysChat {
		t.Fatalf("DecodeChat system = %+v, want %+v", gotSys, sysChat)
	}

	rooms := []protocol.RoomSummary{
		{RoomID: 1, Tag: "spire-01", Members: 3, Capacity: 5},
		{RoomID: 2, Tag: "astral-mythic", Members: 5, Capacity: 5},
	}
	gotRooms, err := protocol.DecodeRoomList(protocol.EncodeRoomList(rooms))
	if err != nil {
		t.Fatalf("DecodeRoomList: %v", err)
	}
	if !reflect.DeepEqual(gotRooms, rooms) {
		t.Fatalf("DecodeRoomList = %+v, want %+v", gotRooms, rooms)
	}

	var eq [protocol.EquipSlots]string
	eq[0] = "aether-relic-blade"
	eq[1] = "knight-cuirass"
	eq[3] = "starlight-helm"
	prof := protocol.ProfileUpdate{
		Level:      3,
		XP:         110,
		NextXP:     390,
		Clears:     4,
		BonusHP:    160,
		BonusPower: 42,
		BonusSpeed: 0.6,
		Equipped:   eq,
		Bag: []protocol.BagItemView{
			{Slot: 0, ItemID: "aether-shard", Count: 18},
			{Slot: 1, ItemID: "windsong-signet", Count: 1},
		},
		Quests: []protocol.QuestView{
			{ID: "slay-sentinel", Category: 0, Title: "Silence the Sentinel", Summary: "Defeat Aether Sentinel 1/1", State: protocol.QuestStateClaimed, Completed: true, Tracked: true},
			{ID: "daily-wild-patrol", Category: 2, Title: "风起草原巡逻", Summary: "击败 3 只野外怪物 (2/3)", State: protocol.QuestStateActive, Completed: false, Tracked: true},
			{ID: "world-dragonfrost-boss", Category: 4, Title: "龙脊寒霜巨兽", Summary: "击败龙脊雪原世界首领 (1/1)", State: protocol.QuestStateReadyClaim, Completed: false, Tracked: false},
		},
		DailyBonusClaimed: true,
		LastNotice:        "Loot: Aether Relic",
	}
	gotProf, err := protocol.DecodeProfile(protocol.EncodeProfile(prof))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	if !reflect.DeepEqual(gotProf, prof) {
		t.Fatalf("DecodeProfile = %+v, want %+v", gotProf, prof)
	}

	// Verify dungeon clear matrix and victory settlement payload round-trip.
	prof.WingClears[0][0] = 3
	prof.WingClears[1][2] = 1
	prof.WingBestSec[0][0] = 42
	prof.WingBestSec[1][2] = 118
	prof.LastClear = &protocol.DungeonClearView{
		Wing:       1,
		Difficulty: 2,
		ClearSec:   118,
		GoldGained: 360,
		XPGained:   520,
		NewBest:    true,
		Drops: []protocol.BagItemView{
			{ItemID: "frost-crown", Count: 1},
			{ItemID: "aether-shard", Count: 5},
		},
	}
	gotProf2, err := protocol.DecodeProfile(protocol.EncodeProfile(prof))
	if err != nil {
		t.Fatalf("DecodeProfile with LastClear: %v", err)
	}
	if !reflect.DeepEqual(gotProf2, prof) {
		t.Fatalf("DecodeProfile with LastClear = %+v, want %+v", gotProf2, prof)
	}

	// Verify GuildView round-trip inside ProfileUpdate.
	prof.Guild = &protocol.GuildView{
		Name:           "晨星守望",
		Tag:            "晨星",
		Notice:         "今晚 20:00 开荒寒霜圣殿！",
		Rank:           4,
		Level:          3,
		XP:             140,
		NextXP:         480,
		Funds:          310,
		Contrib:        260,
		CheckInCount:   5,
		CheckedInToday: true,
		PerkLevels:     [4]uint8{2, 1, 1, 0},
	}
	gotProf3, err := protocol.DecodeProfile(protocol.EncodeProfile(prof))
	if err != nil {
		t.Fatalf("DecodeProfile with Guild: %v", err)
	}
	if !reflect.DeepEqual(gotProf3, prof) {
		t.Fatalf("DecodeProfile with Guild = %+v, want %+v", gotProf3, prof)
	}

	// Verify Friends + FriendRequests round-trip (both with and without Guild).
	prof.FriendAffinityTotal = 325
	prof.Friends = []protocol.FriendView{
		{Name: "岚雀", Class: 2, Level: 12, Zone: "风鸣群岛", Online: true, Affinity: 195, GiftPending: true},
		{Name: "霜刃", Class: 0, Level: 8, Zone: "离线", Online: false, Affinity: 30, Blocked: true},
	}
	prof.FriendRequests = []protocol.FriendRequestView{
		{Name: "琥珀糖", Class: 2, Level: 9, Message: "一起刷英雄本？"},
	}
	gotProf4, err := protocol.DecodeProfile(protocol.EncodeProfile(prof))
	if err != nil {
		t.Fatalf("DecodeProfile with Friends: %v", err)
	}
	if !reflect.DeepEqual(gotProf4, prof) {
		t.Fatalf("DecodeProfile with Friends = %+v, want %+v", gotProf4, prof)
	}
	// Also verify Friends decode cleanly when Guild is nil!
	prof.Guild = nil
	gotProf5, err := protocol.DecodeProfile(protocol.EncodeProfile(prof))
	if err != nil {
		t.Fatalf("DecodeProfile with Friends and nil Guild: %v", err)
	}
	if !reflect.DeepEqual(gotProf5, prof) {
		t.Fatalf("DecodeProfile with Friends and nil Guild = %+v, want %+v", gotProf5, prof)
	}

	// Verify PartyView round-trip inside ProfileUpdate.
	prof.Party = &protocol.PartyView{
		Name:       "寒霜圣殿 · 英雄开荒队",
		TargetWing: 1,
		TargetDiff: 1,
		LootMode:   1,
		ReadyCheck: true,
		HasTrinity: true,
		Members: []protocol.PartyMemberView{
			{Name: "薇洛", Class: 0, Level: 12, Ready: true},
			{Name: "塞拉菲", Class: 1, Level: 12, Ready: true},
			{Name: "星璃", Class: 2, Level: 12, Ready: true},
		},
	}
	gotProf6, err := protocol.DecodeProfile(protocol.EncodeProfile(prof))
	if err != nil {
		t.Fatalf("DecodeProfile with Party: %v", err)
	}
	if !reflect.DeepEqual(gotProf6, prof) {
		t.Fatalf("DecodeProfile with Party = %+v, want %+v", gotProf6, prof)
	}
}

func TestGearVisualFromEquippedArmorTiersAndTransmogFlag(t *testing.T) {
	cases := []struct {
		armor    string
		wantTier uint16
		hasChest bool
	}{
		{"", protocol.GearArmorNone, false},
		{"starter-cuirass", protocol.GearArmorStarter, true},
		{"knight-cuirass", protocol.GearArmorKnight, true},
		{"starweave-robe", protocol.GearArmorStarweave, true},
		{"frostweave-mantle", protocol.GearArmorFrostweave, true},
		{"aether-aegis-plate", protocol.GearArmorAetherAegis, true},
		{"astral-plate", protocol.GearArmorAstralPlate, true},
	}
	for _, tc := range cases {
		var eq [protocol.EquipSlots]string
		eq[1] = tc.armor
		vis := protocol.GearVisualFromEquipped(eq, 0)
		gotHasChest := vis&protocol.GearVisHasChest != 0
		gotTier := (vis & protocol.GearVisArmorTierMask) >> protocol.GearVisArmorTierShift
		if gotHasChest != tc.hasChest || gotTier != tc.wantTier {
			t.Fatalf("armor %q: hasChest=%v tier=%d, want hasChest=%v tier=%d", tc.armor, gotHasChest, gotTier, tc.hasChest, tc.wantTier)
		}
	}

	weaponCases := []struct {
		weapon string
		want   uint16
	}{
		{"", protocol.GearWeaponNone},
		{"starter-blade", protocol.GearWeaponDagger},
		{"zenith-blade", protocol.GearWeaponSword},
		{"celestial-staff", protocol.GearWeaponStaff},
		{"glacier-blade", protocol.GearWeaponFrostBlade},
		{"aether-relic-blade", protocol.GearWeaponHammer},
		{"astral-greatsword", protocol.GearWeaponAstralBlade},
	}
	for _, tc := range weaponCases {
		for cls := uint8(0); cls < 3; cls++ {
			var eq [protocol.EquipSlots]string
			eq[0] = tc.weapon
			got := protocol.GearVisualFromEquipped(eq, cls) & protocol.GearVisWeaponMask
			if got != tc.want {
				t.Fatalf("weapon %q (cls=%d): got=%d want=%d", tc.weapon, cls, got, tc.want)
			}
		}
	}

	ap := protocol.Appearance{
		OutfitColor:   4,
		CosmeticFlags: protocol.CosmeticHideHelm | protocol.CosmeticOutfitTransmog,
		WeaponSkin:    3,
	}.Normalize()
	if ap.CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 {
		t.Fatalf("Normalize cleared CosmeticOutfitTransmog: %+v", ap)
	}
	joinWire := protocol.EncodeJoin(protocol.Join{Room: "r", Name: "N", Appearance: ap})
	gotJoin, err := protocol.DecodeJoin(joinWire)
	if err != nil {
		t.Fatalf("DecodeJoin: %v", err)
	}
	if gotJoin.Appearance != ap {
		t.Fatalf("DecodeJoin appearance = %+v, want %+v", gotJoin.Appearance, ap)
	}

	offhandCases := []struct {
		item string
		want uint16
	}{
		{"", protocol.GearOffhandNone},
		{"astral-aegis-shield", protocol.GearOffhandRoundShield},
		{"radiant-aegis", protocol.GearOffhandRadiantAegis},
		{"aether-grimoire", protocol.GearOffhandGrimoire},
	}
	for _, tc := range offhandCases {
		var eq [protocol.EquipSlots]string
		eq[17] = tc.item
		vis := protocol.GearVisualFromEquipped(eq, 0)
		got := (vis & protocol.GearVisOffhandMask) >> protocol.GearVisOffhandShift
		if got != tc.want {
			t.Fatalf("offhand %q: got=%d want=%d", tc.item, got, tc.want)
		}
	}

	var accEq [protocol.EquipSlots]string
	accEq[11] = "obsidian-belt"
	accEq[9] = "mithril-bracers"
	accEq[12] = "sanctum-greaves"
	accVis := protocol.GearVisualFromEquipped(accEq, 0)
	if accVis&protocol.GearVisHasBelt == 0 || accVis&protocol.GearVisHasArms == 0 || accVis&protocol.GearVisHasLower == 0 {
		t.Fatalf("expected belt/arms/lower bits set, got 0x%x", accVis)
	}
}

func TestDungeonQueueProtocolRoundTrip(t *testing.T) {
	for wing := uint8(0); wing <= protocol.QueueWingRandom; wing++ {
		for diff := uint8(0); diff < 3; diff++ {
			for mask := uint8(1); mask <= 7; mask++ {
				packed := protocol.PackQueueJoin(wing, diff, mask)
				gw, gd, gm, ok := protocol.UnpackQueueJoin(packed)
				if !ok || gw != wing || gd != diff || gm != mask {
					t.Fatalf("PackQueueJoin(%d,%d,%d)=%d -> (%d,%d,%d,%v)", wing, diff, mask, packed, gw, gd, gm, ok)
				}
			}
		}
	}
	if _, _, _, ok := protocol.UnpackQueueJoin(protocol.QueueActCancel); ok {
		t.Fatal("expected QueueActCancel not to unpack as join arg")
	}

	want := protocol.ProfileUpdate{
		Level:              8,
		RandomClears:       5,
		DailyRandomClaimed: true,
		LastClear: &protocol.DungeonClearView{
			Wing:         2,
			Difficulty:   1,
			ClearSec:     42,
			GoldGained:   380,
			XPGained:     310,
			NewBest:      true,
			RandomBonus:  true,
			RandomGold:   210,
			RandomXP:     195,
			RandomShards: 5,
			Drops:        []protocol.BagItemView{{ItemID: "aether-shard", Count: 5}},
		},
		Queue: &protocol.DungeonQueueView{
			State:        protocol.QueueStateReady,
			Random:       true,
			Wing:         1,
			Difficulty:   1,
			RoleMask:     protocol.QueueRoleTank | protocol.QueueRoleDPS,
			AssignedRole: 0,
			ElapsedSec:   3,
			ReadyLeftSec: 22,
			TanksFound:   1,
			HealersFound: 1,
			DPSFound:     3,
			CallToArms:   protocol.QueueRoleTank | protocol.QueueRoleHealer,
			BonusGold:    270,
			BonusXP:      210,
			BonusShards:  6,
			Matched: []protocol.PartyMemberView{
				{Name: "白芷", Class: 1, Level: 10, Ready: true},
				{Name: "星璃", Class: 2, Level: 12, Ready: true},
				{Name: "岚雀", Class: 2, Level: 12, Ready: true},
				{Name: "绯音", Class: 2, Level: 9, Ready: true},
			},
		},
	}
	wire := protocol.EncodeProfile(want)
	got, err := protocol.DecodeProfile(wire)
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	if got.RandomClears != want.RandomClears || !got.DailyRandomClaimed {
		t.Fatalf("RandomClears/Daily mismatch: got (%d,%v) want (%d,%v)", got.RandomClears, got.DailyRandomClaimed, want.RandomClears, want.DailyRandomClaimed)
	}
	if got.LastClear == nil || !got.LastClear.RandomBonus || got.LastClear.RandomGold != 210 || got.LastClear.RandomXP != 195 || got.LastClear.RandomShards != 5 {
		t.Fatalf("LastClear random bonus mismatch: %+v", got.LastClear)
	}
	if got.Queue == nil || got.Queue.State != protocol.QueueStateReady || !got.Queue.Random || got.Queue.Wing != 1 || got.Queue.ReadyLeftSec != 22 || len(got.Queue.Matched) != 4 || got.Queue.BonusGold != 270 {
		t.Fatalf("Queue round-trip mismatch: %+v", got.Queue)
	}
}

func TestSnapshotBuffViewRoundTrip(t *testing.T) {
	want := protocol.Snapshot{
		RoomID: 7,
		Tick:   123,
		Zone:   protocol.ZoneDungeon,
		Boss: protocol.BossSnapshot{
			EntityID: 1,
			HP:       800,
			MaxHP:    1000,
			Buffs: []protocol.BuffView{
				{Kind: protocol.BuffBossExposed, Stacks: 1, Flags: protocol.BuffFlagDebuff, RemainingSec: 4},
				{Kind: protocol.BuffSolarBurn, Stacks: 3, Flags: protocol.BuffFlagDebuff, RemainingSec: 5},
			},
		},
		Players: []protocol.PlayerSnapshot{
			{
				PeerID: 1,
				Name:   "星澜",
				HP:     500,
				MaxHP:  600,
				Buffs: []protocol.BuffView{
					{Kind: protocol.BuffElixirFury, Stacks: 1, Flags: 0, RemainingSec: 295},
					{Kind: protocol.BuffPartyTrinity, Stacks: 1, Flags: protocol.BuffFlagPassive, RemainingSec: 0},
					{Kind: protocol.BuffAbyssalCurse, Stacks: 2, Flags: protocol.BuffFlagDebuff, RemainingSec: 7},
				},
			},
		},
	}
	wire := protocol.EncodeSnapshot(want)
	got, err := protocol.DecodeSnapshot(wire)
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	if len(got.Boss.Buffs) != 2 || got.Boss.Buffs[1].Kind != protocol.BuffSolarBurn || got.Boss.Buffs[1].Stacks != 3 {
		t.Fatalf("Boss.Buffs mismatch: %+v", got.Boss.Buffs)
	}
	if len(got.Players) != 1 || len(got.Players[0].Buffs) != 3 || got.Players[0].Buffs[0].RemainingSec != 295 || got.Players[0].Buffs[2].Stacks != 2 {
		t.Fatalf("Player.Buffs mismatch: %+v", got.Players[0].Buffs)
	}

	// Verify MountID in Snapshot and UnlockedMounts/SelectedMount in ProfileUpdate round-trip cleanly.
	want.Players[0].MountID = 4
	gotM, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(want))
	if err != nil || gotM.Players[0].MountID != 4 {
		t.Fatalf("MountID round-trip failed: err=%v got=%+v", err, gotM.Players)
	}
	pWant := protocol.ProfileUpdate{
		Level:            5,
		UnlockedMounts:   0x15,
		SelectedMount:    5,
		BonusCritPct:     38,
		BonusCDRPct:      14,
		BonusReactionPct: 27,
	}
	pWant.Enchants[0] = 3
	pWant.Enchants[1] = 5
	pWant.Gems[0] = 6
	pWant.Gems[14] = 4
	pGot, err := protocol.DecodeProfile(protocol.EncodeProfile(pWant))
	if err != nil || pGot.UnlockedMounts != 0x15 || pGot.SelectedMount != 5 ||
		pGot.Enchants != pWant.Enchants || pGot.Gems != pWant.Gems ||
		pGot.BonusCritPct != 38 || pGot.BonusCDRPct != 14 || pGot.BonusReactionPct != 27 {
		t.Fatalf("Profile craft/mount fields round-trip failed: err=%v got=%+v", err, pGot)
	}
	for slot := uint8(0); slot < protocol.EquipSlots; slot++ {
		for id := uint8(1); id <= 8; id++ {
			packed := protocol.PackSlotArg(slot, id)
			gotSlot, gotID, ok := protocol.UnpackSlotArg(packed)
			if !ok || gotSlot != slot || gotID != id {
				t.Fatalf("PackSlotArg(%d,%d) -> %d -> (%d,%d,%v)", slot, id, packed, gotSlot, gotID, ok)
			}
		}
	}

	// Verify Warehouse (Bank + BankGold), Item Flags, and World Ground Loot Drops round-trip cleanly.
	pWant.BankGold = 450
	pWant.Bag = []protocol.BagItemView{{Slot: 0, ItemID: "knight-cuirass", Count: 1, Flags: protocol.ItemFlagBound | (2 << 1)}}
	pWant.Bank = []protocol.BagItemView{{Slot: 2, ItemID: "gem-diamond", Count: 3, Flags: 3 << 1}}
	pGot2, err := protocol.DecodeProfile(protocol.EncodeProfile(pWant))
	if err != nil || pGot2.BankGold != 450 || len(pGot2.Bank) != 1 || pGot2.Bank[0] != pWant.Bank[0] || pGot2.Bag[0] != pWant.Bag[0] {
		t.Fatalf("Profile bank/flags round-trip failed: err=%v got=%+v", err, pGot2)
	}
	want.Drops = []protocol.LootDropSnapshot{
		{DropID: 11, X: 3.5, Y: 0.2, Z: -4.1, ItemID: "aether-relic-blade", Count: 1, Gold: 85, Rarity: 4, BindKind: 1},
	}
	want.Players[0].MoveMode = protocol.MoveModeMountFly
	want.Adds = []protocol.AddSnapshot{
		{EntityID: 101, Kind: 3, Element: protocol.ElementEmber, Level: 5, Name: "VoidCaster", X: 14.2, Y: 0.5, Z: -9.8, Yaw: 1.25, HP: 240, MaxHP: 310, AIState: protocol.MobAICast, CastProgress: 0.65},
	}
	want.NPCs = []protocol.NPCSnapshot{
		{NPCIdx: 5, X: 8.5, Y: 0.0, Z: 2.2, Yaw: -0.75, MoveSpeed: 2.15, State: protocol.NPCStatePatrol},
	}
	gotDrops, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(want))
	if err != nil || len(gotDrops.Drops) != 1 || gotDrops.Drops[0] != want.Drops[0] || gotDrops.Players[0].MoveMode != protocol.MoveModeMountFly {
		t.Fatalf("Snapshot.Drops/MoveMode round-trip failed: err=%v got=%+v", err, gotDrops)
	}
	if len(gotDrops.NPCs) != 1 || gotDrops.NPCs[0] != want.NPCs[0] {
		t.Fatalf("Snapshot.NPCs round-trip failed: got=%+v want=%+v", gotDrops.NPCs, want.NPCs)
	}
	if len(gotDrops.Adds) != 1 || gotDrops.Adds[0].AIState != protocol.MobAICast || gotDrops.Adds[0].CastProgress != 0.65 || gotDrops.Adds[0].Yaw != 1.25 {
		t.Fatalf("Snapshot.Adds AI fields round-trip failed: got=%+v", gotDrops.Adds)
	}
	pWant.Buyback = []protocol.BuybackView{{ItemID: "health-potion", Count: 3, Price: 36}}
	pWant.InstanceProgress = &protocol.InstanceProgressView{
		WingClearsMPlus:     [3]uint16{2, 1, 0},
		WingBestMPlus:       [3]uint16{95, 118, 0},
		RaidBossMask:        [4]uint8{0b111, 0b011, 0b001, 0},
		RaidClears:          [4]uint16{3, 2, 1, 0},
		RaidLockoutID:       48291,
		SelectedKeyLevel:    7,
		BestKeyLevel:        9,
		WeeklyClears:        4,
		RaidChestClaimed:    true,
		DungeonVaultClaimed: false,
		OwnedKeyLevel:       8,
		KeystoneWing:        2,
		DungeonLockMask:     0b101,
		RaidResetsUsed:      1,
	}
	pGot3, err := protocol.DecodeProfile(protocol.EncodeProfile(pWant))
	if err != nil || len(pGot3.Buyback) != 1 || pGot3.Buyback[0] != pWant.Buyback[0] {
		t.Fatalf("Profile.Buyback round-trip failed: err=%v got=%+v", err, pGot3.Buyback)
	}
	if pGot3.InstanceProgress == nil || *pGot3.InstanceProgress != *pWant.InstanceProgress {
		t.Fatalf("Profile.InstanceProgress round-trip failed: got=%+v want=%+v", pGot3.InstanceProgress, pWant.InstanceProgress)
	}
	want.IsRaid = true
	want.RaidBossIdx = 2
	want.KeystoneLevel = 9
	want.AffixMask = 0b111
	want.Boss.EnrageSec = 142
	want.Boss.Flags |= protocol.BossFlagEnraged
	want.Boss.TelegraphKind = protocol.TelegraphShockwave
	gotRaidSnap, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(want))
	if gotRaidSnap.IsRaid != true || gotRaidSnap.Boss.TelegraphKind != protocol.TelegraphShockwave {
		t.Fatalf("unexpected raid snap")
	}
	if gotRaidSnap.KeystoneRun || gotRaidSnap.KeystoneLimit != 0 {
		t.Fatalf("snapshot without a keystone run must not carry a timer, got %+v", gotRaidSnap.KeystoneLimit)
	}
	want.IsRaid = false
	want.KeystoneRun = true
	want.KeystoneLimit = 225
	want.KeystoneElapse = 230
	gotKeySnap, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(want))
	if err != nil || !gotKeySnap.KeystoneRun || gotKeySnap.KeystoneLimit != 225 || gotKeySnap.KeystoneElapse != 230 || gotKeySnap.Boss.EnrageSec != 142 {
		t.Fatalf("keystone timer round-trip failed: err=%v run=%v limit=%d elapsed=%d boss=%+v", err, gotKeySnap.KeystoneRun, gotKeySnap.KeystoneLimit, gotKeySnap.KeystoneElapse, gotKeySnap.Boss)
	}

	// Verify Raid Finder Pack/Unpack (120..231) and 10-player Cross-Realm Party & Queue round-trip!
	for boss := uint8(0); boss <= protocol.QueueRaidRandom; boss++ {
		for diff := uint8(0); diff < 4; diff++ {
			for mask := uint8(1); mask <= 7; mask++ {
				packed := protocol.PackRaidQueueJoin(boss, diff, mask)
				if _, _, _, isDungeon := protocol.UnpackQueueJoin(packed); isDungeon {
					t.Fatalf("Raid queue arg %d collided with dungeon queue space", packed)
				}
				gb, gd, gm, ok := protocol.UnpackRaidQueueJoin(packed)
				if !ok || gb != boss || gd != diff || gm != mask {
					t.Fatalf("PackRaidQueueJoin(%d,%d,%d)=%d -> (%d,%d,%d,%v)", boss, diff, mask, packed, gb, gd, gm, ok)
				}
			}
		}
	}
	xrWant := protocol.ProfileUpdate{
		Level: 10,
		Party: &protocol.PartyView{
			Name:             "星穹深渊 · 跨服英雄团",
			Realm:            "龙脊雪域",
			TargetWing:       4,
			TargetDiff:       1,
			LootMode:         1,
			ReadyCheck:       true,
			HasTrinity:       true,
			CrossRealm:       true,
			IsRaid:           true,
			ListedCrossRealm: true,
			Members: []protocol.PartyMemberView{
				{Name: "薇洛", Realm: "风鸣群岛", Class: 0, Level: 12, Ready: true},
				{Name: "塞拉菲", Realm: "龙脊雪域", Class: 1, Level: 12, Ready: true},
				{Name: "白芷", Realm: "星陨之巅", Class: 1, Level: 11, Ready: true},
				{Name: "星璃", Realm: "翡翠圣域", Class: 2, Level: 13, Ready: true},
				{Name: "岚雀", Realm: "风鸣群岛", Class: 2, Level: 12, Ready: true},
				{Name: "绯音", Realm: "龙脊雪域", Class: 2, Level: 12, Ready: true},
				{Name: "星语", Realm: "星陨之巅", Class: 2, Level: 11, Ready: true},
				{Name: "霁月", Realm: "翡翠圣域", Class: 2, Level: 14, Ready: true},
				{Name: "霜刃", Realm: "晨曦之境", Class: 2, Level: 12, Ready: true},
			},
		},
		Queue: &protocol.DungeonQueueView{
			State:        protocol.QueueStateReady,
			Random:       true,
			IsRaid:       true,
			CrossRealm:   true,
			Wing:         2,
			Difficulty:   1,
			RoleMask:     protocol.QueueRoleTank,
			AssignedRole: 0,
			TanksFound:   2,
			HealersFound: 2,
			DPSFound:     6,
			BonusGold:    360,
			BonusXP:      375,
			BonusShards:  8,
			Matched: []protocol.PartyMemberView{
				{Name: "铁砧", Realm: "龙脊雪域", Class: 0, Level: 12, Ready: true},
				{Name: "塞拉菲", Realm: "风鸣群岛", Class: 1, Level: 12, Ready: true},
				{Name: "白芷", Realm: "星陨之巅", Class: 1, Level: 11, Ready: true},
				{Name: "星璃", Realm: "翡翠圣域", Class: 2, Level: 13, Ready: true},
				{Name: "岚雀", Realm: "风鸣群岛", Class: 2, Level: 12, Ready: true},
				{Name: "绯音", Realm: "龙脊雪域", Class: 2, Level: 12, Ready: true},
				{Name: "星语", Realm: "星陨之巅", Class: 2, Level: 11, Ready: true},
				{Name: "霁月", Realm: "翡翠圣域", Class: 2, Level: 14, Ready: true},
				{Name: "霜刃", Realm: "风鸣群岛", Class: 2, Level: 12, Ready: true},
			},
		},
	}
	xrGot, err := protocol.DecodeProfile(protocol.EncodeProfile(xrWant))
	if err != nil || !reflect.DeepEqual(xrGot.Party, xrWant.Party) || !reflect.DeepEqual(xrGot.Queue, xrWant.Queue) {
		t.Fatalf("Cross-Realm Raid Party/Queue round-trip failed: err=%v\ngotParty=%+v\ngotQueue=%+v", err, xrGot.Party, xrGot.Queue)
	}
}

func TestEconomyViewProtocolRoundTrip(t *testing.T) {
	want := protocol.ProfileUpdate{
		Level:    12,
		Gold:     1480,
		BankGold: 600,
		Economy: &protocol.EconomyView{
			Crystals: 2700,
			Valor:    340,
			Honor:    210,
			Auctions: []protocol.AuctionListingView{
				{ID: 1, ItemID: "astral-greatsword", Count: 1, Seller: "铁砧", Realm: "风鸣群岛", Bid: 360, Buyout: 480, HighestBidder: "星澜", HoursLeft: 18, IsMine: false},
				{ID: 2, ItemID: "aether-shard", Count: 5, Seller: "星澜", Realm: "晨曦之境", Bid: 65, Buyout: 90, HighestBidder: "", HoursLeft: 24, IsMine: true},
			},
			Mails: []protocol.MailView{
				{ID: 10, Sender: "拍卖行", Date: "12/11", Subject: "成交：以太碎片 ×5", Body: "扣除 5% 手续费", Gold: 86, Crystals: 0, Read: true, Claimed: false},
				{ID: 11, Sender: "岚雀", Date: "12/11", Subject: "付费取件：强效药水", Body: "按约定发你", ItemID: "health-potion", ItemCount: 5, CODGold: 50, Read: false, Claimed: false},
			},
			Trade: &protocol.TradeView{
				PartnerName:   "铁砧",
				PartnerRealm:  "风鸣群岛",
				MyGold:        150,
				PartnerGold:   0,
				MyLocked:      true,
				PartnerLocked: true,
				MyItems:       []protocol.TradeItemView{{BagSlot: 2, ItemID: "aether-shard", Count: 3}},
				PartnerItems:  []protocol.TradeItemView{{BagSlot: 0, ItemID: "elixir-fury", Count: 2}},
			},
		},
	}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(want))
	if err != nil {
		t.Fatalf("DecodeProfile(Economy): %v", err)
	}
	if !reflect.DeepEqual(got.Economy, want.Economy) {
		t.Fatalf("EconomyView round-trip mismatch:\ngot  = %+v\nwant = %+v", got.Economy, want.Economy)
	}
}

func TestWishViewProtocolRoundTripAndBounds(t *testing.T) {
	want := protocol.ProfileUpdate{
		Level: 5,
		Economy: &protocol.EconomyView{
			Crystals: 1460,
			Wish: &protocol.WishView{
				Seq:   3,
				Pity5: 41,
				Pity4: 2,
				Pulls: []protocol.WishPullView{{Stars: 5, ItemID: "astral-greatsword", Qty: 1}, {Stars: 3, ItemID: "health-potion", Qty: 2}},
			},
		},
	}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(want))
	if err != nil {
		t.Fatalf("DecodeProfile(Wish): %v", err)
	}
	if !reflect.DeepEqual(got.Economy, want.Economy) {
		t.Fatalf("WishView round-trip mismatch:\ngot  = %+v\nwant = %+v", got.Economy.Wish, want.Economy.Wish)
	}

	noWish := protocol.ProfileUpdate{Level: 5, Economy: &protocol.EconomyView{Crystals: 10}}
	got, err = protocol.DecodeProfile(protocol.EncodeProfile(noWish))
	if err != nil || got.Economy == nil || got.Economy.Wish != nil {
		t.Fatalf("expected nil Wish to stay nil, got err=%v econ=%+v", err, got.Economy)
	}

	// The encoder caps pulls at MaxWishPulls.
	many := make([]protocol.WishPullView, protocol.MaxWishPulls+5)
	for i := range many {
		many[i] = protocol.WishPullView{Stars: 3, ItemID: "aether-shard", Qty: 2}
	}
	capped := protocol.ProfileUpdate{Economy: &protocol.EconomyView{Wish: &protocol.WishView{Seq: 1, Pulls: many}}}
	got, err = protocol.DecodeProfile(protocol.EncodeProfile(capped))
	if err != nil || len(got.Economy.Wish.Pulls) != protocol.MaxWishPulls {
		t.Fatalf("expected %d pulls after capping, got err=%v econ=%+v", protocol.MaxWishPulls, err, got.Economy)
	}

	// The decoder refuses star ratings and pity counters a server never sends.
	for name, bad := range map[string]*protocol.WishView{
		"stars":  {Seq: 1, Pulls: []protocol.WishPullView{{Stars: 9, ItemID: "x", Qty: 1}}},
		"pity5":  {Seq: 1, Pity5: 200},
		"pity4":  {Seq: 1, Pity4: 11},
		"stars0": {Seq: 1, Pulls: []protocol.WishPullView{{Stars: 0, ItemID: "x", Qty: 1}}},
	} {
		if _, err := protocol.DecodeProfile(protocol.EncodeProfile(protocol.ProfileUpdate{Economy: &protocol.EconomyView{Wish: bad}})); !errors.Is(err, protocol.ErrLimitExceed) {
			t.Fatalf("%s: expected ErrLimitExceed, got %v", name, err)
		}
	}
}

func TestProfessionViewProtocolRoundTrip(t *testing.T) {
	want := protocol.ProfileUpdate{
		Level: 10,
		Gold:  880,
		Professions: &protocol.ProfessionView{
			Levels:          [6]uint16{12, 8, 15, 6, 9, 5},
			XPs:             [6]uint16{45, 70, 12, 95, 30, 80},
			Specs:           [6]uint8{1, 2, 1, 2, 1, 2},
			GatheredMask:    0x03A5,
			TotalGathered:   42,
			TotalCrafted:    27,
			GatherResetUsed: true,
		},
	}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(want))
	if err != nil {
		t.Fatalf("DecodeProfile(Professions): %v", err)
	}
	if !reflect.DeepEqual(got.Professions, want.Professions) {
		t.Fatalf("ProfessionView round-trip mismatch:\ngot  = %+v\nwant = %+v", got.Professions, want.Professions)
	}
}

func TestPetSnapshotAndPetSystemViewRoundTrip(t *testing.T) {
	snapWant := protocol.Snapshot{
		RoomID: 7,
		Tick:   99,
		Pets: []protocol.PetSnapshot{
			{EntityID: 50001, OwnerPeer: 1, Kind: protocol.PetKindBattlePet, ModelID: 1, Name: "星光幼狐", X: 1.5, Y: 0.4, Z: 2.0, Yaw: 0.8, HP: 120, MaxHP: 120},
			{EntityID: 50002, OwnerPeer: 1, Kind: protocol.PetKindHunterBeast, ModelID: 2, Name: "岩甲巨熊", X: -2.0, Y: 0, Z: 1.2, Yaw: 1.4, HP: 640, MaxHP: 640, Flags: 1},
			{EntityID: 50003, OwnerPeer: 1, Kind: protocol.PetKindSummon, ModelID: 2, Name: "奥术机枪炮台", X: 3.1, Y: 0, Z: -1.5, Yaw: 2.1, HP: 280, MaxHP: 280, TimeLeftSec: 18, Flags: 1},
		},
	}
	snapGot, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snapWant))
	if err != nil {
		t.Fatalf("DecodeSnapshot(Pets): %v", err)
	}
	if !reflect.DeepEqual(snapGot.Pets, snapWant.Pets) {
		t.Fatalf("Snapshot.Pets mismatch:\ngot  = %+v\nwant = %+v", snapGot.Pets, snapWant.Pets)
	}

	profWant := protocol.ProfileUpdate{
		Level: 8,
		Pets: &protocol.PetSystemView{
			UnlockedBattleMask: 0x07,
			ActiveBattlePet:    1,
			BattleLevels:       [6]uint8{5, 3, 2, 1, 1, 1},
			BattleXPs:          [6]uint8{40, 20, 10, 0, 0, 0},
			DuelWins:           4,
			TamedBeastMask:     0x03,
			ActiveBeast:        2,
			BeastStance:        protocol.BeastStanceDefensive,
			BeastHP:            580,
			BeastMaxHP:         640,
			BeastSpecCD:        7,
			SummonCDs:          [4]uint8{12, 0, 5, 20},
			Duel: &protocol.PetDuelView{
				WildIdx:   1,
				WildName:  "冰原雪兔",
				WildLevel: 6,
				MyHP:      118,
				MyMaxHP:   140,
				WildHP:    82,
				WildMaxHP: 130,
				Turn:      3,
				Outcome:   0,
				LastLog:   "星光幼狐施放元素吐息造成 34 伤害！",
			},
		},
	}
	profGot, err := protocol.DecodeProfile(protocol.EncodeProfile(profWant))
	if err != nil {
		t.Fatalf("DecodeProfile(Pets): %v", err)
	}
	if !reflect.DeepEqual(profGot.Pets, profWant.Pets) {
		t.Fatalf("ProfileUpdate.Pets mismatch:\ngot  = %+v\nwant = %+v", profGot.Pets, profWant.Pets)
	}
}

func TestAchievementSystemViewAndPlayerTitleRoundTrip(t *testing.T) {
	snapWant := protocol.Snapshot{
		RoomID: 9,
		Tick:   120,
		Players: []protocol.PlayerSnapshot{
			{PeerID: 1, Name: "星澜", Class: 0, HP: 780, MaxHP: 800, TitleID: 5, MoveMode: protocol.MoveModeGlide},
		},
	}
	snapGot, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snapWant))
	if err != nil {
		t.Fatalf("DecodeSnapshot(TitleID): %v", err)
	}
	if len(snapGot.Players) != 1 || snapGot.Players[0].TitleID != 5 {
		t.Fatalf("expected PlayerSnapshot.TitleID == 5, got %+v", snapGot.Players)
	}

	var prog [protocol.MaxAchievements]uint32
	prog[0] = 3
	prog[1] = 12
	prog[5] = 10
	prog[16] = 4
	profWant := protocol.ProfileUpdate{
		Level: 6,
		Achievements: &protocol.AchievementSystemView{
			CompletedMask:      0x00010063,
			ClaimedMask:        0x00000041,
			UnlockedTitleMask:  0x0053,
			ActiveTitle:        5,
			VisitedBiomeMask:   0x0f,
			ExploreClaimedMask: 0x13,
			TotalPoints:        115,
			Progress:           prog,
			BiomePct:           [4]uint8{100, 62, 48, 25},
			Stats: protocol.CareerStatsView{
				TotalKills:       42,
				BossKills:        3,
				WorldBossKills:   1,
				TotalDamageDealt: 184520,
				TotalHealingDone: 61200,
				TotalDamageTaken: 29110,
				TotalCrits:       87,
				TotalReactions:   24,
				DistanceMeters:   3840,
				GlideSeconds:     95,
				PlayTimeSec:      1920,
				TotalWishes:      20,
				TotalGoldEarned:  4680,
				GuildDonates:     4,
				MailsClaimed:     6,
			},
		},
	}
	profGot, err := protocol.DecodeProfile(protocol.EncodeProfile(profWant))
	if err != nil {
		t.Fatalf("DecodeProfile(Achievements): %v", err)
	}
	if !reflect.DeepEqual(profGot.Achievements, profWant.Achievements) {
		t.Fatalf("ProfileUpdate.Achievements mismatch:\ngot  = %+v\nwant = %+v", profGot.Achievements, profWant.Achievements)
	}
}

func TestEventSystemViewAndWorldEventSnapshotRoundTrip(t *testing.T) {
	snapWant := protocol.Snapshot{
		RoomID: 11,
		Tick:   204,
		Zone:   protocol.ZoneHub,
		WorldEvent: &protocol.WorldEventSnapshot{
			Active:      true,
			EventIdx:    1,
			X:           36.0,
			Y:           2.5,
			Z:           18.0,
			Radius:      15.0,
			Progress:    3,
			Goal:        5,
			TimeLeftSec: 142,
			Completed:   false,
		},
	}
	snapGot, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snapWant))
	if err != nil {
		t.Fatalf("DecodeSnapshot(WorldEvent): %v", err)
	}
	if !reflect.DeepEqual(snapGot.WorldEvent, snapWant.WorldEvent) {
		t.Fatalf("Snapshot.WorldEvent mismatch:\ngot  = %+v\nwant = %+v", snapGot.WorldEvent, snapWant.WorldEvent)
	}

	profWant := protocol.ProfileUpdate{
		Level: 4,
		Events: &protocol.EventSystemView{
			FestivalID:                 2,
			CheckInDays:                3,
			CheckInClaimedToday:        true,
			FestivalTokens:             145,
			FestQuestProg:              [4]uint16{1, 1, 2, 3},
			FestQuestClaimedMask:       0x05,
			WorldEventsCompleted:       4,
			WorldEventRewardReady:      true,
			SeasonLevel:                6,
			SeasonXP:                   120,
			SeasonRating:               310,
			SeasonPassClaimedMask:      0x001f,
			SeasonChallengeProg:        [4]uint16{4, 5, 3, 2},
			SeasonChallengeClaimedMask: 0x0b,
		},
	}
	profGot, err := protocol.DecodeProfile(protocol.EncodeProfile(profWant))
	if err != nil {
		t.Fatalf("DecodeProfile(Events): %v", err)
	}
	if !reflect.DeepEqual(profGot.Events, profWant.Events) {
		t.Fatalf("ProfileUpdate.Events mismatch:\ngot  = %+v\nwant = %+v", profGot.Events, profWant.Events)
	}
}

func TestOpsSystemViewRoundTrip(t *testing.T) {
	profWant := protocol.ProfileUpdate{
		Level: 5,
		Ops: &protocol.OpsSystemView{
			IsGM:             true,
			Muted:            true,
			Banned:           false,
			BanReason:        "刷屏警告",
			MallBoughtMask:   0x0015,
			GiftRedeemedMask: 0x0b,
			AntiCheatScore:   45,
			AntiCheatFlags:   protocol.AntiCheatFlagInvalid | protocol.AntiCheatFlagFlood,
			AntiCheatAlerts:  []string{"[星澜] 拦截异常非法位移向量注入 (风险 20/100)", "[星澜] 检测到异常高频指令洪泛 (风险 45/100)"},
			Announcements: []protocol.AnnouncementView{
				{ID: 7, Kind: 2, Title: "紧急补偿发放", Body: "输入 AETHER2026 领取 300 结晶"},
				{ID: 6, Kind: 0, Title: "星落庆典", Body: "全服双倍掉率开启"},
			},
			Reports: []protocol.PlayerReportView{
				{ID: 3, Reporter: "星澜", Target: "影刃·零", Reason: "疑似使用外挂 / 加速作弊", Status: 1},
			},
			Bans: []protocol.BanRecordView{
				{Target: "影刃·零", Kind: 0, Reason: "举报核实封禁", RemainingMin: 1440},
				{Target: "霜语·暗星", Kind: 1, Reason: "违规言论禁言", RemainingMin: 60},
			},
		},
	}
	profGot, err := protocol.DecodeProfile(protocol.EncodeProfile(profWant))
	if err != nil {
		t.Fatalf("DecodeProfile(Ops): %v", err)
	}
	if !reflect.DeepEqual(profGot.Ops, profWant.Ops) {
		t.Fatalf("ProfileUpdate.Ops mismatch:\ngot  = %+v\nwant = %+v", profGot.Ops, profWant.Ops)
	}
}

func TestJoinAuthTokenRoundTrip(t *testing.T) {
	want := protocol.Join{
		Room:       "spire-01",
		Name:       "星澜",
		Class:      2,
		Gender:     0,
		Appearance: protocol.DefaultAppearance(2),
		AuthToken:  "1799999999.abcdef0123456789",
	}
	got, err := protocol.DecodeJoin(protocol.EncodeJoin(want))
	if err != nil {
		t.Fatalf("DecodeJoin: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Join mismatch:\ngot  = %+v\nwant = %+v", got, want)
	}
	// Legacy Join packet without trailing AuthToken must still decode cleanly.
	wantNoTok := want
	wantNoTok.AuthToken = ""
	gotNoTok, err := protocol.DecodeJoin(protocol.EncodeJoin(wantNoTok))
	if err != nil {
		t.Fatalf("DecodeJoin(no token): %v", err)
	}
	if !reflect.DeepEqual(gotNoTok, wantNoTok) {
		t.Fatalf("Join(no token) mismatch:\ngot  = %+v\nwant = %+v", gotNoTok, wantNoTok)
	}
}

func TestRealmSystemViewRoundTrip(t *testing.T) {
	profWant := protocol.ProfileUpdate{
		Level: 8,
		Realm: &protocol.RealmSystemView{
			ArenaRating:        1485,
			ArenaWins:          12,
			ArenaLosses:        3,
			ArenaStreak:        4,
			BGWins:             5,
			DuelWins:           7,
			PvPRank:            4,
			HonorBoughtMask:    0x05,
			LastPvPSummary:     "1v1 竞技场击败【莉拉 · 霜火织法】！积分 +30",
			FactionRep:         [4]uint16{950, 420, 310, 1800},
			FactionClaimedMask: 0x0027,
			HomeLevel:          3,
			HomeProsperity:     1280,
			HomeFurniture:      [6]uint8{2, 2, 1, 3, 1, 2},
			HomeHarvestCount:   6,
			WeeklyRankClaimed:  true,
			SelfRanks:          [4]uint8{2, 3, 1, 2},
			PowerScore:         1095,
			CodexUnlockedMask:  0x00ff,
			CodexClaimedMask:   0x001f,
			CodexKills:         [8]uint16{15, 8, 6, 4, 2, 3, 1, 1},
		},
	}
	profGot, err := protocol.DecodeProfile(protocol.EncodeProfile(profWant))
	if err != nil {
		t.Fatalf("DecodeProfile(Realm): %v", err)
	}
	if !reflect.DeepEqual(profGot.Realm, profWant.Realm) {
		t.Fatalf("ProfileUpdate.Realm mismatch:\ngot  = %+v\nwant = %+v", profGot.Realm, profWant.Realm)
	}
}

// A direct trade carries up to MaxTradeItems (6) items per side; the encoder caps longer lists and the decoder refuses a count above the limit.
func TestTradeViewCarriesSixItemsPerSide(t *testing.T) {
	if protocol.MaxTradeItems != 6 {
		t.Fatalf("MaxTradeItems = %d, want 6", protocol.MaxTradeItems)
	}
	if last := protocol.TradeActRemoveOfferBase + protocol.MaxTradeItems - 1; last >= protocol.TradeActAddGold50 {
		t.Fatalf("remove-offer sub-actions 64..%d overlap TradeActAddGold50 (%d)", last, protocol.TradeActAddGold50)
	}
	items := func(n int) []protocol.TradeItemView {
		out := make([]protocol.TradeItemView, n)
		for i := range out {
			out[i] = protocol.TradeItemView{BagSlot: uint8(i), ItemID: "aether-shard", Count: uint16(i + 1)}
		}
		return out
	}
	want := protocol.ProfileUpdate{Level: 30, Economy: &protocol.EconomyView{Trade: &protocol.TradeView{
		PartnerName: "岚羽", MyGold: 10, PartnerGold: 20, MyItems: items(6), PartnerItems: items(6),
	}}}
	got, err := protocol.DecodeProfile(protocol.EncodeProfile(want))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	if !reflect.DeepEqual(got.Economy.Trade, want.Economy.Trade) {
		t.Fatalf("trade round trip:\ngot  %+v\nwant %+v", got.Economy.Trade, want.Economy.Trade)
	}
	over := protocol.ProfileUpdate{Economy: &protocol.EconomyView{Trade: &protocol.TradeView{MyItems: items(9), PartnerItems: items(8)}}}
	got, err = protocol.DecodeProfile(protocol.EncodeProfile(over))
	if err != nil || len(got.Economy.Trade.MyItems) != 6 || len(got.Economy.Trade.PartnerItems) != 6 {
		t.Fatalf("encoder must cap each side at 6 items, got err=%v trade=%+v", err, got.Economy.Trade)
	}
}

func TestInputAcksRoundTripAndBounds(t *testing.T) {
	acks := []protocol.InputAck{{PeerID: 3, Seq: 41, Speed: 6.25}, {PeerID: 9, Seq: 7, Speed: 0}}
	payload := protocol.AppendInputAcks(nil, acks)
	got, err := protocol.DecodeInputAcks(payload)
	if err != nil || !reflect.DeepEqual(got, acks) {
		t.Fatalf("DecodeInputAcks = %+v, %v; want %+v", got, err, acks)
	}
	if a, ok := protocol.InputAckFor(payload, 9); !ok || a.Seq != 7 {
		t.Fatalf("InputAckFor(9) = %+v, %v", a, ok)
	}
	if _, ok := protocol.InputAckFor(payload, 4); ok {
		t.Fatal("InputAckFor must not find an absent peer")
	}
	if _, err := protocol.DecodeInputAcks(payload[:len(payload)-1]); err == nil {
		t.Fatal("truncated payload must be refused")
	}
	if _, ok := protocol.InputAckFor(payload[:len(payload)-1], 3); ok {
		t.Fatal("truncated payload must report no entry")
	}
	many := make([]protocol.InputAck, protocol.MaxInputAcks+10)
	for i := range many {
		many[i] = protocol.InputAck{PeerID: uint32(i + 1), Seq: 1, Speed: float32(math.Inf(1))}
	}
	got, err = protocol.DecodeInputAcks(protocol.AppendInputAcks(nil, many))
	if err != nil || len(got) != protocol.MaxInputAcks || got[0].Speed != 0 {
		t.Fatalf("expected %d capped entries with a non-finite speed sent as 0, got %d (%v) speed=%v", protocol.MaxInputAcks, len(got), err, got[0].Speed)
	}

	// The acks ride the snapshot extension block.
	snap := protocol.Snapshot{Tick: 5, Ext: []protocol.ExtField{{Tag: protocol.ExtTagInputAck, Data: payload}}}
	dec, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(snap))
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	raw, ok := protocol.ExtGet(dec.Ext, protocol.ExtTagInputAck)
	if !ok {
		t.Fatal("snapshot lost the input ack field")
	}
	if a, ok := protocol.InputAckFor(raw, 3); !ok || a.Seq != 41 || a.Speed != 6.25 {
		t.Fatalf("snapshot ack for peer 3 = %+v, %v", a, ok)
	}
}

func TestInputAckFilterKeepsOnlyTheObserversEntry(t *testing.T) {
	acks := []protocol.InputAck{{PeerID: 3, Seq: 41, Speed: 6.25}, {PeerID: 9, Seq: 7, Speed: 3}}
	other := protocol.ExtField{Tag: protocol.ExtTagAddTargets, Data: []byte{0, 0}}
	ext := []protocol.ExtField{other, {Tag: protocol.ExtTagInputAck, Data: protocol.AppendInputAcks(nil, acks)}}
	orig := append([]protocol.ExtField(nil), ext...)
	var f protocol.InputAckFilter
	got := f.ForObserver(ext, 9)
	if len(got) != 2 || got[0].Tag != other.Tag {
		t.Fatalf("filtered ext = %+v, want the other field kept and one ack field", got)
	}
	raw, _ := protocol.ExtGet(got, protocol.ExtTagInputAck)
	dec, err := protocol.DecodeInputAcks(raw)
	if err != nil || len(dec) != 1 || dec[0] != acks[1] {
		t.Fatalf("observer 9 ack = %+v, %v; want only %+v", dec, err, acks[1])
	}
	if !reflect.DeepEqual(ext, orig) {
		t.Fatal("ForObserver modified its input")
	}
	if got := f.ForObserver(ext, 4); len(got) != 1 || got[0].Tag != other.Tag {
		t.Fatalf("an observer without an ack must get no ack field, got %+v", got)
	}
	bad := []protocol.ExtField{{Tag: protocol.ExtTagInputAck, Data: []byte{2, 1}}}
	if got := f.ForObserver(bad, 3); !reflect.DeepEqual(got, bad) {
		t.Fatal("a malformed ack field must be passed through unchanged")
	}
}

func TestAuctionQueryAndResultRoundTrip(t *testing.T) {
	q := protocol.AuctionQuery{Name: "星辉", IDs: []string{"starweave-robe", "astral-plate"}, Slot: "weapon", Rarity: 3, MinLevel: 20, MaxLevel: 60, Sort: protocol.AuctionSortPriceAsc, Page: 2}
	got, err := protocol.DecodeAuctionQuery(protocol.AppendAuctionQuery(nil, q))
	if err != nil || !got.Equal(q) {
		t.Fatalf("DecodeAuctionQuery = %+v, %v; want %+v", got, err, q)
	}
	tooMany := make([]string, protocol.MaxAuctionQueryIDs+4)
	for i := range tooMany {
		tooMany[i] = "aether-shard"
	}
	if got, err := protocol.DecodeAuctionQuery(protocol.AppendAuctionQuery(nil, protocol.AuctionQuery{IDs: tooMany})); err != nil || len(got.IDs) != protocol.MaxAuctionQueryIDs {
		t.Fatalf("the encoder must cap IDs at %d, got %d (%v)", protocol.MaxAuctionQueryIDs, len(got.IDs), err)
	}
	// Out-of-range fields are normalized, never trusted.
	bad := protocol.AuctionQuery{Rarity: 9, MinLevel: 70, MaxLevel: 10, Sort: 99}
	got, err = protocol.DecodeAuctionQuery(protocol.AppendAuctionQuery(nil, bad))
	if err != nil || got.Rarity != protocol.AuctionRarityAny || got.Sort != protocol.AuctionSortNewest || got.MinLevel != 10 || got.MaxLevel != 70 {
		t.Fatalf("normalized query = %+v, %v", got, err)
	}
	if _, err := protocol.DecodeAuctionQuery([]byte{3, 'a'}); err == nil {
		t.Fatal("truncated query must be refused")
	}
	if _, err := protocol.DecodeAuctionQuery(append(protocol.AppendAuctionQuery(nil, q), 0)); err == nil {
		t.Fatal("query with trailing bytes must be refused")
	}
	if _, err := protocol.DecodeAuctionQuery([]byte{2, 0xff, 0xfe, 0, 0, 0, 0, 0, 0, 0}); err == nil {
		t.Fatal("non-UTF-8 query name must be refused")
	}

	// The query travels in the command extension block of EconActSearchAH.
	cmd := protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActSearchAH, Ext: &[]protocol.ExtField{{Tag: protocol.ExtTagAuctionQuery, Data: protocol.AppendAuctionQuery(nil, q)}}}
	dc, err := protocol.DecodeCommand(protocol.EncodeCommand(cmd))
	if err != nil || dc.Ext == nil {
		t.Fatalf("DecodeCommand: %v ext=%v", err, dc.Ext)
	}
	raw, ok := protocol.ExtGet(*dc.Ext, protocol.ExtTagAuctionQuery)
	if !ok {
		t.Fatal("command lost the auction query")
	}
	if got, err := protocol.DecodeAuctionQuery(raw); err != nil || !got.Equal(q) {
		t.Fatalf("command query = %+v, %v", got, err)
	}

	res := protocol.AuctionResult{Query: q, Pages: 4, Total: 57}
	gotRes, err := protocol.DecodeAuctionResult(protocol.AppendAuctionResult(nil, res))
	if err != nil || !reflect.DeepEqual(gotRes, res) {
		t.Fatalf("DecodeAuctionResult = %+v, %v; want %+v", gotRes, err, res)
	}
	if _, err := protocol.DecodeAuctionResult([]byte{1, 2}); err == nil {
		t.Fatal("truncated result must be refused")
	}
}
