package server

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Downstream budget of one client in a full hub shard (docs/architecture/server-runtime.md), in decimal kilobytes so the check holds under either reading of "KB".
const (
	budgetBytesPerSec = 12_000
	budgetMaxSnapshot = 16_000
)

// meterTransport counts what the server sends to each peer and plays each peer's client side of snapshot delivery: it decodes every snapshot (expanding deltas against the snapshots it acknowledged, like client.Session) and queues the acknowledgement the client would send. Only Send is used by the paths under test.
type meterTransport struct {
	gameserver.Transport
	tb        testing.TB
	mu        sync.Mutex
	bytes     map[netplay.PeerID]int
	snapshots int
	deltas    int
	snapBytes int
	maxSnap   int
	bases     map[netplay.PeerID]map[uint64][]byte
	acks      map[netplay.PeerID]uint64
	dec       protocol.DeltaDecoder
}

func newMeter(tb testing.TB) *meterTransport {
	return &meterTransport{tb: tb, bytes: make(map[netplay.PeerID]int), bases: make(map[netplay.PeerID]map[uint64][]byte), acks: make(map[netplay.PeerID]uint64)}
}

func (m *meterTransport) Send(to netplay.PeerID, ch netplay.Channel, payload []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bytes[to] += len(payload)
	if len(payload) == 0 || (payload[0] != protocol.MsgSnapshot && payload[0] != protocol.MsgSnapshotDelta) {
		return nil
	}
	m.snapshots++
	m.snapBytes += len(payload)
	m.maxSnap = max(m.maxSnap, len(payload))
	raw := payload
	if payload[0] == protocol.MsgSnapshotDelta {
		m.deltas++
		baseTick, err := protocol.DeltaBaseTick(payload)
		if err != nil {
			m.tb.Fatal(err)
		}
		base, ok := m.bases[to][baseTick]
		if !ok {
			m.tb.Fatalf("delta for peer %d against tick %d, which the client never acknowledged", to, baseTick)
		}
		if raw, err = m.dec.Decode(payload, base); err != nil {
			m.tb.Fatalf("delta does not decode: %v", err)
		}
	}
	snap, err := protocol.DecodeSnapshot(raw)
	if err != nil {
		m.tb.Fatalf("snapshot does not decode: %v", err)
	}
	if m.bases[to] == nil {
		m.bases[to] = make(map[uint64][]byte)
	}
	m.bases[to][snap.Tick] = append([]byte(nil), raw...)
	m.acks[to] = snap.Tick
	return nil
}

// deliverAcks hands the queued acknowledgements to the sender, as the room's next tick would.
func (m *meterTransport) deliverAcks(ss *snapshotSender) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for peer, tick := range m.acks {
		ss.ack(peer, tick)
	}
	clear(m.acks)
}

// hubScene seats players humans in one hub shard spread the way a busy shard looks: a crowd in the Sanctuary Town plaza and the rest in small groups out in the open world, everyone moving, fighting and chatting through the normal command paths.
func hubScene(tb testing.TB, players int) (*sim.World, []netplay.PeerID) {
	tb.Helper()
	w, err := sim.NewWorld(77, sim.DefaultTickRate)
	if err != nil {
		tb.Fatal(err)
	}
	w.SetFillBots(false)
	w.SetStore(progression.NewMemoryStore())
	w.SetRole(sim.RoleHub)
	rng := rand.New(rand.NewPCG(7, 11))
	town := players * 2 / 5
	var peers []netplay.PeerID
	for i := range players {
		peer := netplay.PeerID(1000 + i)
		if err := w.AddPlayer(peer, fmt.Sprintf("冒险者%02d", i), uint8(i%3)); err != nil {
			tb.Fatal(err)
		}
		var x, z float64
		if i < town {
			r, a := 25*math.Sqrt(rng.Float64()), rng.Float64()*2*math.Pi
			x, z = r*math.Cos(a), r*math.Sin(a)
		} else {
			// Groups of four around camps 80..250 m out.
			g := (i - town) / 4
			ga := float64(g) * 2.39996 // golden angle spreads the camps
			gr := 80 + float64(g%5)*42
			x, z = gr*math.Cos(ga)+rng.NormFloat64()*6, gr*math.Sin(ga)+rng.NormFloat64()*6
		}
		w.PlaceArrival(peer, float32(x), float32(z))
		peers = append(peers, peer)
	}
	return w, peers
}

// driveHub applies one tick of realistic input: everyone walks in slow circles, and the open-world groups cast their skills at the nearest wild monster.
func driveHub(w *sim.World, peers []netplay.PeerID, tick int) {
	for i, p := range peers {
		a := float64(tick)*0.05 + float64(i)
		in := protocol.Input{MoveX: float32(math.Cos(a)) * 0.5, MoveZ: float32(math.Sin(a)) * 0.5}
		if i >= len(peers)*2/5 && (tick+i)%20 == 0 {
			in.CastSlot = uint8((tick/20+i)%4 + 1)
		}
		w.ApplyInput(p, in)
	}
}

// A 50-player hub shard under AOI filtering stays inside the downstream budget: everything the room sends a client (the per-client snapshots the real snapshotSender encodes at the room's snapshot cadence, as deltas against acknowledged snapshots, plus the profile updates the world sends) averages at most 12 KB/s per client, and no single snapshot exceeds 16 KB. Every delta is decoded against the client's acknowledged snapshot to prove the bytes counted are a working stream.
func TestHubShardDownstreamBandwidthBudget(t *testing.T) {
	const players = DefaultHubCapacity
	w, peers := hubScene(t, players)
	meter := newMeter(t)
	s := &Server{Host: &gameserver.Host{Transport: meter}}
	snaps := newSnapshotSender()
	var full protocol.Snapshot
	var profBuf []byte

	// Warm up past the join burst (every player's first full profile), then measure 10 seconds.
	const warm, measure = 3 * sim.DefaultTickRate, 10 * sim.DefaultTickRate
	for tick := range warm + measure {
		if tick == warm {
			meter.mu.Lock()
			clear(meter.bytes)
			meter.snapshots, meter.deltas, meter.snapBytes, meter.maxSnap = 0, 0, 0, 0
			meter.mu.Unlock()
		}
		meter.deliverAcks(snaps)
		driveHub(w, peers, tick)
		w.Step()
		for peer, prof := range w.DrainProfileUpdates() {
			profBuf = protocol.EncodeProfileAppend(profBuf[:0], prof)
			_ = meter.Send(peer, netplay.ChannelReliableOrdered, profBuf)
		}
		w.FillSnapshot(&full)
		before := meter.snapshots
		snaps.send(s, roomHub, &full, peers, w.HubPreview)
		if sent := meter.snapshots - before; sent < players/hubSnapshotEvery || sent > (players+hubSnapshotEvery-1)/hubSnapshotEvery {
			t.Fatalf("tick %d sent %d snapshots for %d consecutive peer IDs", w.Tick(), sent, players)
		}
	}

	seconds := float64(measure) / float64(sim.DefaultTickRate)
	total, worst := 0, 0
	for _, p := range peers {
		total += meter.bytes[p]
		worst = max(worst, meter.bytes[p])
	}
	avgPerClient := float64(total) / float64(len(peers)) / seconds
	t.Logf("%d players, %.0f s: avg %.0f B/s per client (worst client %.0f B/s), %d snapshots (%d deltas) avg %d B, max %d B", players, seconds, avgPerClient, float64(worst)/seconds, meter.snapshots, meter.deltas, meter.snapBytes/max(1, meter.snapshots), meter.maxSnap)
	if want := len(peers) * measure / hubSnapshotEvery; meter.snapshots < want*9/10 {
		t.Fatalf("only %d snapshots were sent, want about %d; the scene did not run", meter.snapshots, want)
	}
	if meter.deltas < meter.snapshots/2 {
		t.Fatalf("only %d of %d snapshots went out as deltas", meter.deltas, meter.snapshots)
	}
	if avgPerClient > budgetBytesPerSec {
		t.Fatalf("average downstream %.0f B/s per client, budget %d B/s", avgPerClient, budgetBytesPerSec)
	}
	if meter.maxSnap > budgetMaxSnapshot {
		t.Fatalf("largest snapshot %d B, budget %d B", meter.maxSnap, budgetMaxSnapshot)
	}
}
