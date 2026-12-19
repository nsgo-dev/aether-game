package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// DrainJoinReason is the join rejection a draining server (BeginDrain) sends to new logins.
const DrainJoinReason = "服务器正在停机维护，暂不接受新的登录，请稍后重新连接"

// Instance room queue tuning (Config.MaxInstanceRooms).
const (
	// instanceQueueRetry is how often the Host loop retries the queue for a free instance room.
	instanceQueueRetry = 250 * time.Millisecond
	// instanceQueueNoteEvery is how often a queued party's source world is told it is still queued; it must stay well below the world's 10 s transfer timeout, which each note re-arms.
	instanceQueueNoteEvery = 2 * time.Second
	// InstanceQueueMaxWait is how long a party may wait for a free instance room before its request is cancelled with a reason, so a party is never held indefinitely.
	InstanceQueueMaxWait = 5 * time.Minute
)

// queuedInstance is a party's instance request waiting for a free instance room.
type queuedInstance struct {
	job   transferJob
	since time.Time
	noted time.Time
	pos   int // 1-based queue position last reported to the party
}

// queueNote is a queue notice waiting for the source world of a queued party.
type queueNote struct {
	peers  []netplay.PeerID
	notice string
}

type liveRoom struct {
	beat       atomic.Int64
	match      *gameserver.Match
	queueSaves func() error
}

// QueueOnlineSaves asks each occupied room to snapshot its players on the match goroutine. The caller flushes the shared queue after every transport has reached this point.
func (s *Server) QueueOnlineSaves(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	rooms := make(map[uint64]*liveRoom)
	for _, id := range s.seatedIn {
		rooms[id] = s.liveRooms[id]
	}
	s.mu.Unlock()

	// Wait concurrently so the backup doesn't take one full tick per instance. Never hold s.mu while waiting for a room.
	var wg sync.WaitGroup
	errs := make(chan error, len(rooms))
	for id, room := range rooms {
		wg.Go(func() {
			if room == nil {
				errs <- fmt.Errorf("room %d unavailable during backup", id)
			} else if err := room.match.Call(ctx, room.queueSaves); err != nil {
				errs <- fmt.Errorf("snapshot room %d: %w", id, err)
			}
		})
	}
	wg.Wait()
	close(errs)
	var failures []error
	for err := range errs {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

// StalledRoom returns a running room whose loop has not started a tick within maxStall of now: a room stuck in a long step, a store call or a deadlock. Rooms that ended or closed are ignored. /readyz fails while any room is stalled.
func (s *Server) StalledRoom(now time.Time, maxStall time.Duration) (uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, live := range s.liveRooms {
		if now.Sub(time.Unix(0, live.beat.Load())) <= maxStall {
			continue
		}
		room, ok := s.Rooms.Get(id)
		if !ok || room.State() == gameserver.RoomEnded {
			continue
		}
		return id, true
	}
	return 0, false
}

// PlayersOnline returns how many characters this server's worlds have seated.
func (s *Server) PlayersOnline() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.seatedIn)
}

// SnapshotBytesSent returns the bytes of snapshot packets handed to the transport since the server started.
func (s *Server) SnapshotBytesSent() uint64 { return s.snapBytes.Load() }

// InstanceQueueLen returns how many parties wait for a free instance room.
func (s *Server) InstanceQueueLen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.instanceQueue)
}

// BeginDrain starts a graceful shutdown: from now on new logins are refused with DrainJoinReason, while players already in the game keep playing (and switching rooms) until Run stops.
func (s *Server) BeginDrain() { s.draining.Store(true) }

// Draining reports whether BeginDrain was called.
func (s *Server) Draining() bool { return s.draining.Load() }

// BroadcastSystem sends text as a system chat line to every logged-in player of this server and returns how many it reached.
func (s *Server) BroadcastSystem(text string) int {
	s.mu.Lock()
	peers := make([]netplay.PeerID, 0, len(s.peerNames))
	for peer := range s.peerNames {
		peers = append(peers, peer)
	}
	s.mu.Unlock()
	raw := protocol.EncodeChat(protocol.ChatMessage{Sender: "系统公告", Text: text, System: true})
	sent := 0
	for _, peer := range peers {
		if err := sendControl(s.Host.Transport, peer, raw); err == nil {
			s.bytesOut.Add(uint64(len(raw)))
			sent++
		}
	}
	return sent
}

// liveInstanceRoomsLocked counts instance rooms that have not ended, including empty ones still inside their grace period; the caller holds s.mu.
func (s *Server) liveInstanceRoomsLocked() int {
	n := 0
	for id, kind := range s.roomKind {
		if kind != roomInstance {
			continue
		}
		if room, ok := s.Rooms.Get(id); ok && room.State() != gameserver.RoomEnded {
			n++
		}
	}
	return n
}

// instanceRoomsFullLocked reports whether Config.MaxInstanceRooms is set and reached; the caller holds s.mu.
func (s *Server) instanceRoomsFullLocked() bool {
	limit := s.cfg.MaxInstanceRooms
	return limit > 0 && s.liveInstanceRoomsLocked() >= limit
}

// queueMoversLocked returns the peers of job still logged in and still in its source room; the caller holds s.mu.
func (s *Server) queueMoversLocked(job transferJob) []netplay.PeerID {
	src, ok := s.Rooms.Get(job.from)
	if !ok {
		return nil
	}
	var movers []netplay.PeerID
	for _, p := range job.t.Peers {
		if _, logged := s.peerNames[p]; logged && roomHasMember(src, p) {
			movers = append(movers, p)
		}
	}
	return movers
}

// queueInstanceLocked puts an instance request behind the parties already waiting, or in an empty queue when the instance room cap is reached, and reports whether it did; the caller holds s.mu.
func (s *Server) queueInstanceLocked(job transferJob, now time.Time) bool {
	if job.t.Kind != protocol.ZoneTransferToInstance || s.cfg.MaxInstanceRooms <= 0 {
		return false
	}
	if len(s.instanceQueue) == 0 && !s.instanceRoomsFullLocked() {
		return false
	}
	movers := s.queueMoversLocked(job)
	if len(movers) == 0 {
		return false
	}
	s.instanceQueue = append(s.instanceQueue, queuedInstance{job: job, since: now})
	s.hasQueue.Store(true)
	s.noteQueuedLocked(&s.instanceQueue[len(s.instanceQueue)-1], len(s.instanceQueue), movers, now)
	return true
}

// serveInstanceQueueLocked moves queued parties into instance rooms freed since the last check, in arrival order, drops parties that left, cancels those that waited InstanceQueueMaxWait and refreshes the queue notices of the rest. It returns the MsgZoneTransfer for every moved peer; the caller holds s.mu.
func (s *Server) serveInstanceQueueLocked(now time.Time) map[netplay.PeerID][]byte {
	if len(s.instanceQueue) == 0 || now.Before(s.queueCheckAt) {
		return nil
	}
	s.queueCheckAt = now.Add(instanceQueueRetry)
	var out map[netplay.PeerID][]byte
	kept := s.instanceQueue[:0]
	blocked := false
	for _, e := range s.instanceQueue {
		movers := s.queueMoversLocked(e.job)
		if len(movers) == 0 {
			continue
		}
		if !blocked && !s.instanceRoomsFullLocked() {
			for peer, raw := range s.executeTransferLocked(e.job) {
				if out == nil {
					out = make(map[netplay.PeerID][]byte)
				}
				out[peer] = raw
			}
			continue
		}
		// Only the head of the queue may take a freed room; everyone behind it keeps its place.
		blocked = true
		if now.Sub(e.since) >= InstanceQueueMaxWait {
			s.cancelLocked(e.job.from, movers, fmt.Sprintf("副本房间已满，排队超过 %d 分钟已取消，请稍后重试", int(InstanceQueueMaxWait/time.Minute)))
			continue
		}
		kept = append(kept, e)
		pos := len(kept)
		if pos != e.pos || now.Sub(e.noted) >= instanceQueueNoteEvery {
			s.noteQueuedLocked(&kept[pos-1], pos, movers, now)
		}
	}
	clear(s.instanceQueue[len(kept):])
	s.instanceQueue = kept
	s.hasQueue.Store(len(kept) > 0)
	return out
}

// noteQueuedLocked records e's queue position and hands its party a queue notice for its source world; the caller holds s.mu.
func (s *Server) noteQueuedLocked(e *queuedInstance, pos int, movers []netplay.PeerID, now time.Time) {
	e.pos = pos
	e.noted = now
	wait := int(now.Sub(e.since) / time.Second)
	notice := fmt.Sprintf("副本房间已满，正在排队：第 %d 位，已等待 %d 秒", pos, wait)
	s.queueNotes[e.job.from] = append(s.queueNotes[e.job.from], queueNote{peers: movers, notice: notice})
}

// takeQueueNotes returns and clears the queue notices for roomID's world.
func (s *Server) takeQueueNotes(roomID uint64) []queueNote {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.queueNotes[roomID]
	delete(s.queueNotes, roomID)
	return out
}

// instanceQueueViews returns the queue state of every queued peer of roomID's world, for the ExtTagInstanceQueue trailer of their profile updates.
func (s *Server) instanceQueueViews(roomID uint64) map[netplay.PeerID]protocol.InstanceQueueView {
	if !s.hasQueue.Load() {
		return nil
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out map[netplay.PeerID]protocol.InstanceQueueView
	for i, e := range s.instanceQueue {
		if e.job.from != roomID {
			continue
		}
		if out == nil {
			out = make(map[netplay.PeerID]protocol.InstanceQueueView)
		}
		v := protocol.InstanceQueueView{
			Reason:   protocol.InstanceQueueFull,
			Position: uint16(min(i+1, 0xFFFF)),
			WaitSec:  uint16(min(int(now.Sub(e.since)/time.Second), 0xFFFF)),
		}
		for _, p := range e.job.t.Peers {
			out[p] = v
		}
	}
	return out
}

// tickHistogramBounds are the upper bounds of the exported room tick duration histogram; a 30 Hz room has a 33 ms budget.
var tickHistogramBounds = []time.Duration{
	500 * time.Microsecond, time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond, 33 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second,
}

// cumulative returns, for each bound, how many samples fell into buckets whose upper edge is at most that bound, and the total sample count. With 5%-wide buckets a sample just under a bound may be counted under the next bound, never under a smaller one.
func (h *latencyHistogram) cumulative(bounds []time.Duration) ([]uint64, uint64) {
	counts := make([]uint64, len(bounds))
	var total uint64
	for i := range h.buckets {
		c := h.buckets[i].Load()
		if c == 0 {
			continue
		}
		total += c
		upper := latencyUpper(i)
		for j, b := range bounds {
			if upper <= b {
				counts[j] += c
			}
		}
	}
	return counts, total
}

// OpsCollector returns a collector for gameserver.Health.AddCollector that exports, summed over servers: players online (aether_players_online), snapshot bytes sent (aether_snapshot_bytes_sent_total), the room tick duration histogram (aether_room_tick_duration_seconds), parties waiting for an instance room (aether_instance_queue_waiting), and from hub the anti-cheat violations flagged (aether_anticheat_flags_total) and the gold held by online characters (aether_gold_in_circulation). It writes the Prometheus text format directly for the reason given on SaveQueueCollector (https://github.com/nsgo-dev/nsgo-game/issues/3901).
func OpsCollector(hub *sim.LiveOpsHub, servers ...*Server) func(io.Writer) {
	return func(w io.Writer) {
		players, queued := 0, 0
		var snapBytes, tickSum, inputDrops, cmdDrops, afkKicks uint64
		var tickTotal uint64
		buckets := make([]uint64, len(tickHistogramBounds))
		for _, s := range servers {
			if s == nil {
				continue
			}
			players += s.PlayersOnline()
			queued += s.InstanceQueueLen()
			snapBytes += s.SnapshotBytesSent()
			inputDrops += s.InputPacketsDropped()
			cmdDrops += s.CommandPacketsDropped()
			afkKicks += s.AFKKicks()
			counts, total := s.tickHist.cumulative(tickHistogramBounds)
			for i, c := range counts {
				buckets[i] += c
			}
			tickTotal += total
			tickSum += uint64(max(s.tickHist.sum.Load(), 0))
		}
		fmt.Fprintf(w, "# HELP aether_players_online Characters seated in a room of this process.\n")
		fmt.Fprintf(w, "# TYPE aether_players_online gauge\naether_players_online %d\n", players)
		fmt.Fprintf(w, "# HELP aether_snapshot_bytes_sent_total Bytes of world snapshot packets sent to players.\n")
		fmt.Fprintf(w, "# TYPE aether_snapshot_bytes_sent_total counter\naether_snapshot_bytes_sent_total %d\n", snapBytes)
		fmt.Fprintf(w, "# HELP aether_room_tick_duration_seconds Duration of one room tick (input, world step, profile and chat fan-out, snapshots).\n")
		fmt.Fprintf(w, "# TYPE aether_room_tick_duration_seconds histogram\n")
		for i, b := range tickHistogramBounds {
			fmt.Fprintf(w, "aether_room_tick_duration_seconds_bucket{le=\"%g\"} %d\n", b.Seconds(), buckets[i])
		}
		fmt.Fprintf(w, "aether_room_tick_duration_seconds_bucket{le=\"+Inf\"} %d\n", tickTotal)
		fmt.Fprintf(w, "aether_room_tick_duration_seconds_sum %g\naether_room_tick_duration_seconds_count %d\n", time.Duration(tickSum).Seconds(), tickTotal)
		fmt.Fprintf(w, "# HELP aether_instance_queue_waiting Parties waiting for a free dungeon/raid instance room (-max-instance-rooms).\n")
		fmt.Fprintf(w, "# TYPE aether_instance_queue_waiting gauge\naether_instance_queue_waiting %d\n", queued)
		fmt.Fprintf(w, "# HELP aether_input_packets_dropped_total Input packets dropped by the per-connection rate limit (more than %d x the input send rate).\n", InputRateFactor)
		fmt.Fprintf(w, "# TYPE aether_input_packets_dropped_total counter\naether_input_packets_dropped_total %d\n", inputDrops)
		fmt.Fprintf(w, "# HELP aether_command_packets_dropped_total Command packets dropped by the per-command-kind flood limits.\n")
		fmt.Fprintf(w, "# TYPE aether_command_packets_dropped_total counter\naether_command_packets_dropped_total %d\n", cmdDrops)
		fmt.Fprintf(w, "# HELP aether_afk_kicks_total Characters saved and disconnected for idling past the AFK policy.\n")
		fmt.Fprintf(w, "# TYPE aether_afk_kicks_total counter\naether_afk_kicks_total %d\n", afkKicks)
		if hub == nil {
			return
		}
		gold, holders := hub.GoldInCirculation()
		fmt.Fprintf(w, "# HELP aether_anticheat_flags_total Anti-cheat violations flagged on players.\n")
		fmt.Fprintf(w, "# TYPE aether_anticheat_flags_total counter\naether_anticheat_flags_total %d\n", hub.AntiCheatFlags())
		fmt.Fprintf(w, "# HELP aether_anticheat_kicks_total Repeated anti-cheat violations escalated to a temporary kick and lockout.\n")
		fmt.Fprintf(w, "# TYPE aether_anticheat_kicks_total counter\naether_anticheat_kicks_total %d\n", hub.CheatKicks())
		fmt.Fprintf(w, "# HELP aether_reports_open Player reports waiting for a moderator (newest %d kept in memory).\n", sim.MaxReportsInMemory)
		fmt.Fprintf(w, "# TYPE aether_reports_open gauge\naether_reports_open %d\n", hub.OpenReports())
		fmt.Fprintf(w, "# HELP aether_gold_in_circulation Gold (bag and bank) held by the characters currently online, sampled once per second per room.\n")
		fmt.Fprintf(w, "# TYPE aether_gold_in_circulation gauge\naether_gold_in_circulation %d\n", gold)
		fmt.Fprintf(w, "# HELP aether_gold_holders Online characters covered by aether_gold_in_circulation.\n")
		fmt.Fprintf(w, "# TYPE aether_gold_holders gauge\naether_gold_holders %d\n", holders)
	}
}
