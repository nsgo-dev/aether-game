package server

import (
	"fmt"
	"io"
	"math"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const (
	// DefaultInstanceGrace is Config.InstanceGrace when unset: how long an instance room whose last player left keeps running, so a party member who disconnected can come back to the same run.
	DefaultInstanceGrace = 90 * time.Second
	// MinInstanceGrace is the shortest instance grace period New accepts.
	MinInstanceGrace = 60 * time.Second
	// DefaultSeatHold is Config.SeatHold when unset: how long a character that disconnected from an instance keeps its seat there (a quick-join reconnect leads back into the instance) and how long its carried combat state waits for its next login.
	DefaultSeatHold = 5 * time.Minute
	// graceMargin keeps the framework's own empty-room and idle-match timers (Rooms.EmptyTimeout, Host.IdleTimeout) longer than the instance grace, so the grace period, not an earlier framework timeout, decides when an empty instance ends.
	graceMargin = 30 * time.Second
)

// latencyHistogram is a lock-free log-scale histogram of durations from 1µs to about 30s with buckets 5% apart, so a percentile it reports is within 5% of the true value.
type latencyHistogram struct {
	buckets [latencyBuckets]atomic.Uint64
	count   atomic.Uint64
	sum     atomic.Int64 // nanoseconds
	max     atomic.Int64 // nanoseconds
}

const (
	latencyBuckets = 360
	latencyBase    = float64(time.Microsecond)
	latencyRatio   = 1.05
)

var latencyLogRatio = math.Log(latencyRatio)

func latencyBucket(d time.Duration) int {
	if float64(d) <= latencyBase {
		return 0
	}
	i := int(math.Ceil(math.Log(float64(d)/latencyBase) / latencyLogRatio))
	return min(max(i, 0), latencyBuckets-1)
}

// latencyUpper is the upper bound of bucket i.
func latencyUpper(i int) time.Duration {
	return time.Duration(latencyBase * math.Pow(latencyRatio, float64(i)))
}

func (h *latencyHistogram) record(d time.Duration) {
	if d < 0 {
		d = 0
	}
	h.buckets[latencyBucket(d)].Add(1)
	h.count.Add(1)
	h.sum.Add(int64(d))
	for {
		cur := h.max.Load()
		if int64(d) <= cur || h.max.CompareAndSwap(cur, int64(d)) {
			break
		}
	}
}

func (h *latencyHistogram) reset() {
	for i := range h.buckets {
		h.buckets[i].Store(0)
	}
	h.count.Store(0)
	h.sum.Store(0)
	h.max.Store(0)
}

// LatencyStats summarizes a duration histogram: Count samples, their mean and maximum, and the 50th, 95th and 99th percentiles (each the upper bound of its 5%-wide bucket, capped at Max).
type LatencyStats struct {
	Count uint64
	Mean  time.Duration
	P50   time.Duration
	P95   time.Duration
	P99   time.Duration
	Max   time.Duration
}

func (h *latencyHistogram) stats() LatencyStats {
	var counts [latencyBuckets]uint64
	var total uint64
	for i := range h.buckets {
		counts[i] = h.buckets[i].Load()
		total += counts[i]
	}
	st := LatencyStats{Count: total, Max: time.Duration(h.max.Load())}
	if total == 0 {
		return st
	}
	if n := h.count.Load(); n > 0 {
		st.Mean = time.Duration(h.sum.Load() / int64(n))
	}
	quantile := func(q float64) time.Duration {
		rank := uint64(math.Ceil(q * float64(total)))
		var seen uint64
		for i, c := range counts {
			seen += c
			if seen >= rank {
				return min(latencyUpper(i), st.Max)
			}
		}
		return st.Max
	}
	st.P50, st.P95, st.P99 = quantile(0.50), quantile(0.95), quantile(0.99)
	return st
}

// TickStats returns the distribution of room tick durations (one sample per room per tick: input handling, the world step, profile and chat fan-out and snapshot encoding and sending) since the Server started or ResetLatencyStats last ran.
func (s *Server) TickStats() LatencyStats { return s.tickHist.stats() }

// SnapshotStats returns the distribution of snapshot fan-out latency since the Server started or ResetLatencyStats last ran: per room tick, the time from the end of the world step (the state the snapshots describe) until the last observer's snapshot was handed to the transport, i.e. how old a snapshot's state is when it leaves the server.
func (s *Server) SnapshotStats() LatencyStats { return s.snapHist.stats() }

// ResetLatencyStats clears the tick and snapshot histograms, so a load test can measure one window.
func (s *Server) ResetLatencyStats() {
	s.tickHist.reset()
	s.snapHist.reset()
}

// RoomPanics returns how many room ticks panicked and were recovered (see the room panic isolation in docs/architecture/server-runtime.md).
func (s *Server) RoomPanics() uint64 { return s.roomPanics.Load() }

// RuntimeCollector returns a collector for gameserver.Health.AddCollector that exports, summed over servers, the recovered room panics as aether_room_panics_total, the live rooms by kind as aether_rooms{kind=...}, and the tick and snapshot fan-out latency quantiles as aether_room_tick_seconds and aether_snapshot_fanout_seconds summaries (quantiles of the busiest server). It writes the Prometheus text format directly for the reason given on SaveQueueCollector (https://github.com/nsgo-dev/nsgo-game/issues/3901).
func RuntimeCollector(servers ...*Server) func(io.Writer) {
	return func(w io.Writer) {
		var panics uint64
		var kinds [3]int
		var tick, snap LatencyStats
		for _, s := range servers {
			if s == nil {
				continue
			}
			panics += s.RoomPanics()
			k := s.RoomCounts()
			kinds[roomStandalone] += k.Standalone
			kinds[roomHub] += k.Hub
			kinds[roomInstance] += k.Instance
			tick = mergeWorst(tick, s.TickStats())
			snap = mergeWorst(snap, s.SnapshotStats())
		}
		fmt.Fprintf(w, "# HELP aether_room_panics_total Room ticks that panicked; each was recovered, its players saved and moved to a fresh hub shard.\n")
		fmt.Fprintf(w, "# TYPE aether_room_panics_total counter\naether_room_panics_total %d\n", panics)
		fmt.Fprintf(w, "# HELP aether_rooms Live rooms by kind.\n# TYPE aether_rooms gauge\n")
		fmt.Fprintf(w, "aether_rooms{kind=\"standalone\"} %d\naether_rooms{kind=\"hub\"} %d\naether_rooms{kind=\"instance\"} %d\n", kinds[roomStandalone], kinds[roomHub], kinds[roomInstance])
		writeSummary(w, "aether_room_tick_seconds", "Duration of one room tick.", tick)
		writeSummary(w, "aether_snapshot_fanout_seconds", "Time from the end of a room's world step until its last snapshot was sent.", snap)
	}
}

// mergeWorst combines two servers' stats for export: counts add up and each quantile keeps the larger value, so the exported tail never hides the slower server.
func mergeWorst(a, b LatencyStats) LatencyStats {
	if a.Count == 0 {
		return b
	}
	if b.Count == 0 {
		return a
	}
	mean := time.Duration((float64(a.Mean)*float64(a.Count) + float64(b.Mean)*float64(b.Count)) / float64(a.Count+b.Count))
	return LatencyStats{Count: a.Count + b.Count, Mean: mean, P50: max(a.P50, b.P50), P95: max(a.P95, b.P95), P99: max(a.P99, b.P99), Max: max(a.Max, b.Max)}
}

func writeSummary(w io.Writer, name, help string, st LatencyStats) {
	fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s summary\n", name, help, name)
	for _, q := range []struct {
		label string
		v     time.Duration
	}{{"0.5", st.P50}, {"0.95", st.P95}, {"0.99", st.P99}} {
		fmt.Fprintf(w, "%s{quantile=%q} %g\n", name, q.label, q.v.Seconds())
	}
	fmt.Fprintf(w, "%s_sum %g\n%s_count %d\n", name, (st.Mean * time.Duration(st.Count)).Seconds(), name, st.Count)
}

// RoomCounts is the number of live (not ended) rooms of each kind.
type RoomCounts struct {
	Standalone int
	Hub        int
	Instance   int
}

// Total is the number of live rooms.
func (c RoomCounts) Total() int { return c.Standalone + c.Hub + c.Instance }

// RoomCounts returns the live rooms of each kind.
func (s *Server) RoomCounts() RoomCounts {
	infos := s.Rooms.List()
	s.mu.Lock()
	defer s.mu.Unlock()
	var c RoomCounts
	for _, info := range infos {
		if info.State == gameserver.RoomEnded {
			continue
		}
		switch s.roomKind[info.ID] {
		case roomHub:
			c.Hub++
		case roomInstance:
			c.Instance++
		default:
			c.Standalone++
		}
	}
	return c
}

// now is the clock of the instance grace period and seat holds.
func (s *Server) now() time.Time {
	if s.cfg.Now != nil {
		return s.cfg.Now()
	}
	return time.Now()
}

// carryEntry is a character's combat state captured when a world removed it, waiting for the next world that seats it.
type carryEntry struct {
	state sim.CarryState
	at    time.Time
}

// storeCarry keeps c for the next world that seats the same character, for at most Config.SeatHold.
func (s *Server) storeCarry(c sim.CarryState) {
	canon := progression.CanonicalName(c.Name)
	if canon == "" {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.carries {
		if now.Sub(e.at) > s.cfg.SeatHold {
			delete(s.carries, k)
		}
	}
	s.carries[canon] = carryEntry{state: c, at: now}
}

// takeCarry returns and clears the carried state of character name when it is still fresh.
func (s *Server) takeCarry(name string) (sim.CarryState, bool) {
	canon := progression.CanonicalName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.carries[canon]
	if !ok {
		return sim.CarryState{}, false
	}
	delete(s.carries, canon)
	if s.now().Sub(e.at) > s.cfg.SeatHold {
		return sim.CarryState{}, false
	}
	return e.state, true
}

// seatHold is the instance a character that disconnected from it may rejoin until expiry.
type seatHold struct {
	room  uint64
	until time.Time
}

// noteWorldExit runs when roomID's world removed peer. A peer that the server did not move out of an instance (it disconnected or its connection is being replaced) keeps its seat there for Config.SeatHold; the caller holds no lock.
func (s *Server) noteWorldExit(peer netplay.PeerID, name string, roomID uint64, kind uint8) {
	s.mu.Lock()
	defer s.mu.Unlock()
	moved := s.movedOut[peer] == roomID
	delete(s.movedOut, peer)
	canon := progression.CanonicalName(name)
	if kind != roomInstance || moved || canon == "" {
		return
	}
	s.seatHolds[canon] = seatHold{room: roomID, until: s.now().Add(s.cfg.SeatHold)}
}

// heldInstanceTagLocked returns the join tag of the live instance canon holds a seat in, or ""; the caller holds s.mu.
func (s *Server) heldInstanceTagLocked(canon string) string {
	hold, ok := s.seatHolds[canon]
	if !ok {
		return ""
	}
	if s.now().After(hold.until) || s.roomKind[hold.room] != roomInstance {
		delete(s.seatHolds, canon)
		return ""
	}
	room, exists := s.Rooms.Get(hold.room)
	if !exists || room.State() == gameserver.RoomEnded {
		delete(s.seatHolds, canon)
		return ""
	}
	return s.ensureRoomTagLocked(hold.room)
}
