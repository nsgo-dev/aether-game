package protocol_test

import (
	"runtime/debug"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func sampleHubSnapshot() protocol.Snapshot {
	players := make([]protocol.PlayerSnapshot, 5)
	for i := range players {
		players[i] = protocol.PlayerSnapshot{
			PeerID:     netplay.PeerID(i + 1),
			Name:       "星澜冒险者",
			Class:      uint8(i % 3),
			Appearance: protocol.DefaultAppearance(uint8(i % 3)),
			X:          float32(i) * 3.5,
			Z:          float32(i) * -2.1,
			HP:         720,
			MaxHP:      780,
			Mana:       180,
			MaxMana:    200,
			Stamina:    95,
			MaxStamina: 100,
			Energy:     55,
			Buffs: []protocol.BuffView{
				{Kind: protocol.BuffBattlePetAura, Stacks: 5, Flags: protocol.BuffFlagPassive},
				{Kind: protocol.BuffHomesteadRested, Stacks: 1, RemainingSec: 840},
				{Kind: protocol.BuffElixirFury, Stacks: 1, RemainingSec: 210},
			},
		}
	}
	adds := make([]protocol.AddSnapshot, 28)
	for i := range adds {
		adds[i] = protocol.AddSnapshot{
			EntityID: uint32(100 + i),
			Kind:     uint8(1 + i%4),
			Element:  uint8(1 + i%4),
			Level:    uint8(1 + i%8),
			Name:     "风史莱姆",
			X:        float32(i%7)*12 - 36,
			Z:        float32(i/7)*12 - 24,
			HP:       140,
			MaxHP:    180,
		}
	}
	npcs := make([]protocol.NPCSnapshot, 7)
	for i := range npcs {
		npcs[i] = protocol.NPCSnapshot{NPCIdx: uint8(i), X: float32(i) * 4, Z: float32(i) * -3}
	}
	return protocol.Snapshot{
		RoomID:  1,
		Tick:    1200,
		Zone:    protocol.ZoneHub,
		Players: players,
		Adds:    adds,
		NPCs:    npcs,
		WorldEvent: &protocol.WorldEventSnapshot{
			Active: true, EventIdx: 0, X: 30, Z: 0, Radius: 15, Progress: 2, Goal: 3, TimeLeftSec: 120,
		},
	}
}

func BenchmarkEncodeSnapshotHub(b *testing.B) {
	snap := sampleHubSnapshot()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = protocol.EncodeSnapshot(snap)
	}
}

func BenchmarkEncodeSnapshotAppendHub(b *testing.B) {
	snap := sampleHubSnapshot()
	var buf []byte
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		buf = protocol.EncodeSnapshotAppend(buf[:0], snap)
	}
}

func BenchmarkDecodeSnapshotHub(b *testing.B) {
	raw := protocol.EncodeSnapshot(sampleHubSnapshot())
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := protocol.DecodeSnapshot(raw); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecodeSnapshotIntoHub(b *testing.B) {
	raw := protocol.EncodeSnapshot(sampleHubSnapshot())
	var dst protocol.Snapshot
	if err := protocol.DecodeSnapshotInto(raw, &dst); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := protocol.DecodeSnapshotInto(raw, &dst); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkEncodeProfileFull(b *testing.B) {
	prof := protocol.ProfileUpdate{
		Level:      10,
		XP:         450,
		NextXP:     1200,
		Gold:       2500,
		LastNotice: "星穹庄园收获：+180 金币、+4 以太碎片",
		Bag: []protocol.BagItemView{
			{Slot: 0, ItemID: "health-potion", Count: 5},
			{Slot: 1, ItemID: "mana-potion", Count: 5},
			{Slot: 2, ItemID: "aether-shard", Count: 24},
			{Slot: 3, ItemID: "elixir-fury", Count: 4},
		},
		Ops: &protocol.OpsSystemView{
			IsGM:          true,
			Announcements: []protocol.AnnouncementView{{ID: 1, Kind: 0, Title: "星落之夜庆典", Body: "全服双倍掉率开启"}},
			Reports:       []protocol.PlayerReportView{{ID: 1, Reporter: "白芷", Target: "影刃", Reason: "加速异常"}},
			Bans:          []protocol.BanRecordView{{Target: "影刃", Kind: 1, Reason: "刷屏禁言", RemainingMin: 60}},
		},
		Realm: &protocol.RealmSystemView{
			ArenaRating:       1350,
			FactionRep:        [4]uint16{500, 300, 120, 80},
			HomeLevel:         2,
			HomeProsperity:    640,
			CodexUnlockedMask: 0x1f,
		},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = protocol.EncodeProfile(prof)
	}
}

func BenchmarkDecodeProfileFull(b *testing.B) {
	prof := protocol.ProfileUpdate{
		Level:      10,
		XP:         450,
		NextXP:     1200,
		Gold:       2500,
		LastNotice: "星穹庄园收获：+180 金币、+4 以太碎片",
		Bag: []protocol.BagItemView{
			{Slot: 0, ItemID: "health-potion", Count: 5},
			{Slot: 1, ItemID: "mana-potion", Count: 5},
			{Slot: 2, ItemID: "aether-shard", Count: 24},
			{Slot: 3, ItemID: "elixir-fury", Count: 4},
		},
		Ops: &protocol.OpsSystemView{
			IsGM:          true,
			Announcements: []protocol.AnnouncementView{{ID: 1, Kind: 0, Title: "星落之夜庆典", Body: "全服双倍掉率开启"}},
			Reports:       []protocol.PlayerReportView{{ID: 1, Reporter: "白芷", Target: "影刃", Reason: "加速异常"}},
			Bans:          []protocol.BanRecordView{{Target: "影刃", Kind: 1, Reason: "刷屏禁言", RemainingMin: 60}},
		},
		Realm: &protocol.RealmSystemView{
			ArenaRating:       1350,
			FactionRep:        [4]uint16{500, 300, 120, 80},
			HomeLevel:         2,
			HomeProsperity:    640,
			CodexUnlockedMask: 0x1f,
		},
	}
	raw := protocol.EncodeProfile(prof)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := protocol.DecodeProfile(raw); err != nil {
			b.Fatal(err)
		}
	}
}

// fullHubSnapshot is the largest per-observer snapshot of a crowded hub shard: protocol.MaxPlayers players with buffs, protocol.MaxAdds monsters and protocol.MaxEvents combat events.
func fullHubSnapshot() protocol.Snapshot {
	snap := sampleHubSnapshot()
	base := snap.Players[0]
	snap.Players = snap.Players[:0]
	for i := range protocol.MaxPlayers {
		p := base
		p.PeerID = netplay.PeerID(i + 1)
		p.X, p.Z = float32(i%8)*4, float32(i/8)*4
		snap.Players = append(snap.Players, p)
	}
	add := snap.Adds[0]
	snap.Adds = snap.Adds[:0]
	for i := range protocol.MaxAdds {
		a := add
		a.EntityID = uint32(100 + i)
		snap.Adds = append(snap.Adds, a)
	}
	for i := range protocol.MaxEvents {
		snap.Events = append(snap.Events, protocol.CombatEvent{ID: uint32(i + 1), Kind: 1, SourcePeer: 1, TargetID: 100, ToX: 3, ToZ: 4, Value: 120})
	}
	return snap
}

// BenchmarkEncodeSnapshotFullHub encodes the largest hub snapshot into a reused buffer, as the server's snapshot sender does for every observer.
func BenchmarkEncodeSnapshotFullHub(b *testing.B) {
	snap := fullHubSnapshot()
	var buf []byte
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		buf = protocol.EncodeSnapshotAppend(buf[:0], snap)
	}
	b.SetBytes(int64(len(buf)))
}

// BenchmarkSnapshotDeltaFullHub encodes one observer's delta of the largest hub snapshot against the previous one.
func BenchmarkSnapshotDeltaFullHub(b *testing.B) {
	prev := protocol.EncodeSnapshot(fullHubSnapshot())
	next := fullHubSnapshot()
	next.Tick += 3
	for i := range next.Players {
		next.Players[i].X += 0.3
	}
	cur := protocol.EncodeSnapshot(next)
	var enc protocol.DeltaEncoder
	var buf []byte
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		buf = enc.AppendDelta(buf[:0], 1200, prev, cur)
	}
}

// The snapshot encoders are on every observer's path every tick; these ceilings (well above the reference numbers in docs/architecture/server-runtime.md, scaled under -race) make a regression fail CI.
func TestSnapshotEncodeCeilings(t *testing.T) {
	if testing.Short() {
		t.Skip("benchmark ceilings run without -short")
	}
	scale := time.Duration(1)
	if raceEnabled() {
		// The race detector slows the full-hub encode about tenfold on the Windows CI runners (250.3µs and 254µs against a 25µs ceiling), so a 10x scale failed there at random; 20x still catches a twofold regression.
		scale = 20
	}
	for _, c := range []struct {
		name   string
		bench  func(*testing.B)
		perOp  time.Duration
		allocs int64
	}{
		{"encode full hub snapshot", BenchmarkEncodeSnapshotFullHub, 25 * time.Microsecond, 0},
		{"delta-encode full hub snapshot", BenchmarkSnapshotDeltaFullHub, 150 * time.Microsecond, 0},
	} {
		var best testing.BenchmarkResult
		for i := range 3 {
			r := testing.Benchmark(c.bench)
			if i == 0 || r.NsPerOp() < best.NsPerOp() {
				best = r
			}
		}
		perOp := time.Duration(best.NsPerOp())
		t.Logf("%s: %v/op (ceiling %v), %d allocs/op, %d B/op", c.name, perOp, c.perOp*scale, best.AllocsPerOp(), best.AllocedBytesPerOp())
		if perOp > c.perOp*scale {
			t.Errorf("%s: %v per op exceeds the %v ceiling", c.name, perOp, c.perOp*scale)
		}
		if best.AllocsPerOp() > c.allocs {
			t.Errorf("%s: %d allocations per op exceed the ceiling of %d", c.name, best.AllocsPerOp(), c.allocs)
		}
	}
}

// raceEnabled reports whether the test binary was built with -race.
func raceEnabled() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-race" {
			return s.Value == "true"
		}
	}
	return false
}
