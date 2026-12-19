package server

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Room kinds. With Config.StartInHub, quick-join rooms are large open-world hub shards and every dungeon or raid runs in its own per-party instance room; tagged rooms stay standalone rooms that switch everyone between the open world and an instance together.
const (
	roomStandalone uint8 = iota
	roomHub
	roomInstance
)

const (
	// DefaultHubCapacity is the default player cap of one hub shard.
	DefaultHubCapacity = 50
	// maxRoomCapacity is the largest capacity a room summary can report.
	maxRoomCapacity = 255
	// hubAOIMinPlayers is the shard population above which snapshots are filtered per observer by HubAOI.
	hubAOIMinPlayers = 12
)

// transferJob is a room move queued by a match goroutine and carried out on the Host goroutine. A rehome job moves every member of a room whose tick panicked (and which has ended) into a fresh hub shard.
type transferJob struct {
	from   uint64
	t      sim.ShardTransfer
	rehome bool
}

func roomKindName(kind uint8) string {
	switch kind {
	case roomHub:
		return "hub"
	case roomInstance:
		return "instance"
	default:
		return "standalone"
	}
}

// evacuate secures peer's character out of a world whose tick panicked: its profile goes to the save queue first, then the world removes it normally (final save, mail and social presence). If the damaged world panics again while removing it, the save already queued stands and the mail ownership the world held is given up, so the next world can load the character.
func (s *Server) evacuate(world *sim.World, peer netplay.PeerID) {
	name := ""
	func() {
		defer func() { _ = recover() }()
		world.EndSessionActions(peer)
		if c, ok := world.CaptureCarry(peer); ok {
			name = c.Name
		}
		world.QueueProfileSave(peer)
	}()
	defer func() {
		if v := recover(); v != nil {
			s.cfg.Logf("server: removing peer %d from a failed room panicked again: %v", peer, v)
			if name != "" {
				func() {
					defer func() { _ = recover() }()
					world.AbandonProfileLoad(name)
				}()
			}
		}
	}()
	world.RemovePlayer(peer)
}

// queueRehome asks the Host goroutine to move every peer of roomID, whose tick panicked, into a fresh hub shard.
func (s *Server) queueRehome(roomID uint64, peers []netplay.PeerID) {
	s.mu.Lock()
	s.transferJobs = append(s.transferJobs, transferJob{from: roomID, rehome: true, t: sim.ShardTransfer{Kind: protocol.ZoneTransferToHub, Peers: peers}})
	s.hasTransfers.Store(true)
	s.mu.Unlock()
}

// freshHubLocked returns the hub shard players rescued from failed room src go to: a newly created shard when the room caps allow one, else any other live hub shard with room for need players; the caller holds s.mu.
func (s *Server) freshHubLocked(src uint64, need int) (*gameserver.Room, error) {
	if err := s.checkRoomCapsLocked(0, nil); err == nil {
		return s.newRoomLocked(roomHub, s.cfg.HubCapacity, false)
	}
	for _, info := range s.Rooms.List() {
		if info.ID == src || s.roomKind[info.ID] != roomHub || info.State == gameserver.RoomEnded || info.Members+need > info.Capacity {
			continue
		}
		if room, ok := s.Rooms.Get(info.ID); ok {
			return room, nil
		}
	}
	return nil, ErrServerFull
}

// transferCancel tells the source world that the server could not move peers.
type transferCancel struct {
	peers  []netplay.PeerID
	reason string
}

// arrivalSpot places a player who moved into a hub shard.
type arrivalSpot struct {
	room uint64
	x, z float32
}

// queueTransfers hands room moves from roomID's world to the Host goroutine.
func (s *Server) queueTransfers(roomID uint64, ts []sim.ShardTransfer) {
	s.mu.Lock()
	for _, t := range ts {
		s.transferJobs = append(s.transferJobs, transferJob{from: roomID, t: t})
	}
	s.hasTransfers.Store(true)
	s.mu.Unlock()
}

// takeCancels returns and clears the transfer cancellations for roomID's world.
func (s *Server) takeCancels(roomID uint64) []transferCancel {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.cancels[roomID]
	delete(s.cancels, roomID)
	return out
}

// takeArrival returns and clears where peer should appear in roomID.
func (s *Server) takeArrival(peer netplay.PeerID, roomID uint64) (arrivalSpot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	spot, ok := s.arrivals[peer]
	if !ok || spot.room != roomID {
		return arrivalSpot{}, false
	}
	delete(s.arrivals, peer)
	return spot, true
}

// runTransfers carries out queued room moves. It runs on the Host goroutine between draining peer events and routing packets (see pumpTransport), so it is serialized with Host.leaveEveryRoom: a peer that disconnected is already out of every room, and one that disconnects later is removed from its new room too.
func (s *Server) runTransfers() {
	if !s.hasTransfers.Load() && !s.hasQueue.Load() {
		return
	}
	s.mu.Lock()
	jobs := s.transferJobs
	s.transferJobs = nil
	s.hasTransfers.Store(false)
	type note struct {
		peer netplay.PeerID
		raw  []byte
	}
	var notes []note
	var stranded []netplay.PeerID
	// Parties already waiting for an instance room are served first, in arrival order, before any new request can take a freed slot.
	for peer, raw := range s.serveInstanceQueueLocked(time.Now()) {
		notes = append(notes, note{peer: peer, raw: raw})
	}
	for _, job := range jobs {
		if job.rehome {
			moved, failed := s.executeRehomeLocked(job)
			for peer, raw := range moved {
				notes = append(notes, note{peer: peer, raw: raw})
			}
			stranded = append(stranded, failed...)
			continue
		}
		if s.queueInstanceLocked(job, time.Now()) {
			continue
		}
		for peer, raw := range s.executeTransferLocked(job) {
			notes = append(notes, note{peer: peer, raw: raw})
		}
	}
	s.mu.Unlock()
	for _, n := range notes {
		if err := sendControl(s.Host.Transport, n.peer, n.raw); err == nil {
			s.bytesOut.Add(uint64(len(n.raw)))
		}
	}
	for _, p := range stranded {
		// No hub shard could take the player (server full): its character is saved, so disconnect it to reconnect later rather than leave it in a dead room.
		const reason = "所在区域发生故障且暂无可用分线，角色已保存，请稍后重新连接"
		s.sendRejectCode(p, protocol.JoinRejectServerFull, reason)
		_ = s.Host.Transport.Kick(p, reason)
	}
}

// executeRehomeLocked moves the members of a room whose tick panicked into a fresh hub shard and returns the MsgZoneTransfer for each moved peer and the peers no shard could take; the caller holds s.mu.
func (s *Server) executeRehomeLocked(job transferJob) (map[netplay.PeerID][]byte, []netplay.PeerID) {
	src, ok := s.Rooms.Get(job.from)
	if !ok {
		return nil, nil
	}
	var movers []netplay.PeerID
	for _, p := range job.t.Peers {
		if roomHasMember(src, p) {
			movers = append(movers, p)
		}
	}
	if len(movers) == 0 {
		return nil, nil
	}
	dst, err := s.freshHubLocked(job.from, len(movers))
	if err != nil {
		for _, p := range movers {
			s.Rooms.Leave(src.ID(), p)
		}
		return nil, movers
	}
	note := protocol.ZoneTransfer{Kind: protocol.ZoneTransferToHub, RoomID: dst.ID(), Tag: s.ensureRoomTagLocked(dst.ID())}
	raw := protocol.EncodeZoneTransfer(note)
	out := make(map[netplay.PeerID][]byte, len(movers))
	var failed []netplay.PeerID
	for _, p := range movers {
		s.Rooms.Leave(src.ID(), p)
		if _, err := s.Rooms.Join(dst.ID(), p); err != nil {
			failed = append(failed, p)
			continue
		}
		out[p] = raw
	}
	if len(out) > 0 {
		if err := s.ensureRunningLocked(dst); err != nil {
			for p := range out {
				s.Rooms.Leave(dst.ID(), p)
				failed = append(failed, p)
			}
			clear(out)
		}
	}
	return out, failed
}

// executeTransferLocked moves job's peers and returns the MsgZoneTransfer to send to each moved peer; the caller holds s.mu.
func (s *Server) executeTransferLocked(job transferJob) map[netplay.PeerID][]byte {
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
	if len(movers) == 0 {
		return nil
	}
	var (
		dst  *gameserver.Room
		err  error
		note protocol.ZoneTransfer
	)
	switch job.t.Kind {
	case protocol.ZoneTransferToInstance:
		dst, err = s.createRoomOfKindLocked(movers[0], roomInstance, max(s.cfg.InstanceCapacity, len(movers)), true)
		if err != nil {
			s.cancelLocked(job.from, movers, "副本开启失败："+err.Error())
			return nil
		}
		s.instanceHome[dst.ID()] = job.from
		note = protocol.ZoneTransfer{Kind: protocol.ZoneTransferToInstance, Wing: job.t.Spec.Wing, Difficulty: job.t.Spec.Difficulty}
	case protocol.ZoneTransferToHub:
		dst, err = s.hubForLocked(movers[0], s.instanceHome[job.from], len(movers))
		if err != nil {
			s.cancelLocked(job.from, movers, "返回主城失败："+err.Error())
			return nil
		}
		note = protocol.ZoneTransfer{Kind: protocol.ZoneTransferToHub}
	default:
		return nil
	}
	note.RoomID = dst.ID()
	// The destination's join tag lets a client that loses its connection rejoin this room (its party's instance, or the same hub shard) instead of whatever room it first logged in to.
	note.Tag = s.ensureRoomTagLocked(dst.ID())
	raw := protocol.EncodeZoneTransfer(note)
	out := make(map[netplay.PeerID][]byte, len(movers))
	var failed []netplay.PeerID
	for _, p := range movers {
		s.Rooms.Leave(src.ID(), p)
		if _, err := s.Rooms.Join(dst.ID(), p); err != nil {
			// The destination refused the join: put the peer back in the slot it just left.
			_, _ = s.Rooms.Join(src.ID(), p)
			failed = append(failed, p)
			continue
		}
		out[p] = raw
		s.movedOut[p] = src.ID()
	}
	if job.t.Kind == protocol.ZoneTransferToInstance {
		// The instance waits only for the party members who actually moved: one who disconnected before the move or whose join was refused must not hold the run for the whole assembly timeout. newMatch reads this spec when ensureRunningLocked starts the room.
		s.instanceSpecs[dst.ID()] = s.movedSpecLocked(job.t.Spec, out)
	}
	if len(out) > 0 {
		if err := s.ensureRunningLocked(dst); err != nil {
			for p := range out {
				s.Rooms.Leave(dst.ID(), p)
				_, _ = s.Rooms.Join(src.ID(), p)
				delete(s.movedOut, p)
				failed = append(failed, p)
			}
			clear(out)
		}
	}
	if len(failed) > 0 {
		s.cancelLocked(job.from, failed, "目标区域已满或无法开启，请稍后重试")
	}
	if job.t.Kind == protocol.ZoneTransferToHub && job.t.HasSpot {
		for p := range out {
			s.arrivals[p] = arrivalSpot{room: dst.ID(), x: job.t.SpotX, z: job.t.SpotZ}
		}
	}
	return out
}

// movedSpecLocked returns spec with Members reduced to the characters of moved peers (compared canonically); the caller holds s.mu.
func (s *Server) movedSpecLocked(spec sim.InstanceSpec, moved map[netplay.PeerID][]byte) sim.InstanceSpec {
	names := make(map[string]bool, len(moved))
	for p := range moved {
		if canon := s.peerNames[p]; canon != "" {
			names[canon] = true
		}
	}
	members := make([]string, 0, len(spec.Members))
	for _, m := range spec.Members {
		if names[progression.CanonicalName(m)] {
			members = append(members, m)
		}
	}
	spec.Members = members
	return spec
}

// absentInstanceMembers returns the names in expected (display names) whose character is not among members, the peers currently in an instance room; such a member disconnected or left before the instance seated it.
func (s *Server) absentInstanceMembers(expected []string, members []netplay.PeerID) []string {
	s.mu.Lock()
	present := make(map[string]bool, len(members))
	for _, m := range members {
		if canon := s.peerNames[m]; canon != "" {
			present[canon] = true
		}
	}
	s.mu.Unlock()
	var out []string
	for _, name := range expected {
		if !present[progression.CanonicalName(name)] {
			out = append(out, name)
		}
	}
	return out
}

func (s *Server) cancelLocked(roomID uint64, peers []netplay.PeerID, reason string) {
	s.cancels[roomID] = append(s.cancels[roomID], transferCancel{peers: append([]netplay.PeerID(nil), peers...), reason: reason})
}

// hubForLocked picks the hub shard players leaving an instance go to: the shard they came from when it still has room, else any open shard with room, else a new shard.
func (s *Server) hubForLocked(peer netplay.PeerID, home uint64, need int) (*gameserver.Room, error) {
	fits := func(id uint64) (*gameserver.Room, bool) {
		if s.roomKind[id] != roomHub {
			return nil, false
		}
		room, ok := s.Rooms.Get(id)
		if !ok || room.State() == gameserver.RoomEnded || len(room.Members())+need > room.Capacity() {
			return nil, false
		}
		return room, true
	}
	if home != 0 {
		if room, ok := fits(home); ok {
			return room, nil
		}
	}
	for _, info := range s.Rooms.List() {
		if room, ok := fits(info.ID); ok {
			return room, nil
		}
	}
	// Returning players must not be stranded by the per-character creation rate, so only the room caps apply here.
	if err := s.checkRoomCapsLocked(peer, nil); err != nil {
		return nil, err
	}
	return s.newRoomLocked(roomHub, s.cfg.HubCapacity, false)
}

// createRoomOfKindLocked creates a room of kind for peer after the room caps and peer's creation rate, and records the creation.
func (s *Server) createRoomOfKindLocked(peer netplay.PeerID, kind uint8, capacity int, private bool) (*gameserver.Room, error) {
	now := time.Now()
	if err := s.checkRoomCreateLocked(peer, nil, now); err != nil {
		return nil, err
	}
	room, err := s.newRoomLocked(kind, capacity, private)
	if err != nil {
		return nil, err
	}
	key := s.rateKeyLocked(peer)
	s.roomCreates[key] = append(s.roomCreates[key], now)
	return room, nil
}

// newRoomLocked creates a room of kind without any limit checks.
func (s *Server) newRoomLocked(kind uint8, capacity int, private bool) (*gameserver.Room, error) {
	room, err := s.Rooms.Create(min(max(capacity, 1), maxRoomCapacity), private)
	if err != nil {
		return nil, err
	}
	s.roomKind[room.ID()] = kind
	switch kind {
	case roomHub:
		room.SetLabel(map[string]string{"kind": "hub"})
	case roomInstance:
		room.SetLabel(map[string]string{"kind": "instance"})
	}
	return room, nil
}

// snapshotSender encodes and sends one room's snapshots, filtering players, combat events and monsters per observer where a shared broadcast would be too large or would show far-away combat.
type snapshotSender struct {
	aoi      *sim.HubAOI
	filtered []protocol.PlayerSnapshot
	capper   nearestCapper
	events   eventPicker
	adds     addPicker
	tele     protocol.TelegraphFilter
	addTgts  protocol.AddTargetFilter
	acks     protocol.InputAckFilter
	emotes   protocol.EmoteFilter
	buf      []byte
	shared   []sharedSnapshot // encodings reused by observers with the same run settings, valid while gen matches
	gen      uint64
	lastTick uint64
	deltas   map[netplay.PeerID]*peerDelta
	denc     protocol.DeltaEncoder
	dbuf     []byte
}

const (
	// eventViewRadius is how far from an observer (in meters, measured to the event's impact point) another player's combat event in the open world still reaches that observer's snapshot. It matches the guaranteed reach of the player AOI (two 32 m cells).
	eventViewRadius = 64.0
	// addViewRadius is how far from an observer an open-world monster is still sent in that observer's snapshot; world bosses and elites (AddSnapshot.Kind >= worldEliteKind) are always sent.
	addViewRadius = 96.0
	// worldEliteKind is the AddSnapshot.Kind of world elites and world bosses.
	worldEliteKind = 4
)

// sharedSnapshot is one tick's broadcast encoding for observers that see identical content.
type sharedSnapshot struct {
	key [3]uint8 // difficulty, keystone level, affix mask
	gen uint64
	buf []byte
}

// maxSharedSnapshots bounds the cached broadcast encodings; distinct run settings beyond it are encoded per observer.
const maxSharedSnapshots = 8

func newSnapshotSender() *snapshotSender {
	return &snapshotSender{aoi: sim.NewHubAOI(32.0, 2), deltas: make(map[netplay.PeerID]*peerDelta)}
}

// hubSnapshotEvery is the snapshot cadence, in ticks, of a hub shard populated enough for AOI filtering (more than hubAOIMinPlayers observers): 10 Hz at the default 30 Hz tick. Clients interpolate between snapshots, combat events stay in the world for eventTTL ticks so none is skipped, and together with delta compression this keeps a full shard inside the downstream budget (docs/architecture/server-runtime.md). Instances and quiet shards keep a snapshot every tick.
const hubSnapshotEvery = 3

// Spread the per-observer encodes and writes across ticks. A peer's phase stays stable when other players join or leave.
func snapshotDue(kind uint8, observers int, tick uint64, peer netplay.PeerID) bool {
	return kind != roomHub || observers <= hubAOIMinPlayers || tick%hubSnapshotEvery == uint64(peer)%hubSnapshotEvery
}

// send delivers full to every target. Players are filtered by HubAOI in a populated open world and capped to the protocol.MaxPlayers nearest the observer (the observer always included); in a hub shard each observer also sees its own run settings from preview. Combat events are picked per observer (its own first, and in the open world only those near it), and open-world monsters are limited to those near the observer plus every world elite, so protocol.MaxEvents and protocol.MaxAdds apply per view. Observers that end up with identical content share one encoding.
func (ss *snapshotSender) send(s *Server, kind uint8, full *protocol.Snapshot, targets []netplay.PeerID, preview func(netplay.PeerID) (uint8, uint8, uint8, bool)) {
	hub := full.Zone == protocol.ZoneHub
	filter := hub && len(full.Players) > hubAOIMinPlayers
	if filter {
		ss.aoi.PreparePlayers(full.Players)
		filter = !ss.aoi.AllMutuallyVisible()
	}
	pickEvents := len(full.Events) > protocol.MaxEvents || (hub && len(full.Events) > 0)
	pickAdds := hub && len(full.Adds) > 0
	perPeer := filter || len(full.Players) > protocol.MaxPlayers || pickEvents || pickAdds
	ss.gen++
	ss.lastTick = full.Tick
	for _, m := range targets {
		if !snapshotDue(kind, len(targets), full.Tick, m) {
			continue
		}
		peerSnap := *full
		if preview != nil {
			if d, k, a, ok := preview(m); ok {
				peerSnap.Difficulty, peerSnap.KeystoneLevel, peerSnap.AffixMask = d, k, a
			}
		}
		var raw []byte
		if perPeer {
			ox, oz, located := observerPos(m, full.Players)
			if pickEvents {
				peerSnap.Events = ss.events.pick(m, ox, oz, hub && located, full.Events)
			}
			if pickAdds && located {
				peerSnap.Adds = ss.adds.pick(ox, oz, full.Adds)
				// Only the telegraphs of monsters in this observer's view (and those aimed at it) are sent, and only those monsters' attack targets.
				peerSnap.Ext = ss.tele.ForObserver(full.Ext, uint32(m), peerSnap.Adds)
				peerSnap.Ext = ss.addTgts.ForObserver(peerSnap.Ext, peerSnap.Adds)
			}
			// Each client reconciles only its own inputs, so a per-observer snapshot carries only that observer's input acknowledgement.
			peerSnap.Ext = ss.acks.ForObserver(peerSnap.Ext, uint32(m))
			players := full.Players
			if filter {
				ss.filtered = ss.aoi.FilterPlayersInto(ss.filtered[:0], m, players)
				players = ss.filtered
			}
			peerSnap.Players = ss.capper.capFor(m, players)
			// An emote only reaches the observers that receive the emoting player.
			peerSnap.Ext = ss.emotes.ForObserver(peerSnap.Ext, peerSnap.Players)
			ss.buf = protocol.EncodeSnapshotAppend(ss.buf[:0], peerSnap)
			raw = ss.buf
		} else {
			raw = ss.sharedEncoding(&peerSnap)
		}
		out := ss.packFor(m, full.Tick, raw)
		if err := s.Host.Transport.Send(m, netplay.ChannelUnreliable, out); err == nil {
			s.roomSent.Add(1)
			s.snapBytes.Add(uint64(len(out)))
			s.bytesOut.Add(uint64(len(out)))
		}
	}
	ss.pruneDeltas(targets)
}

// deltaRing is how many recently sent snapshot encodings are kept per observer as delta bases; an acknowledgement older than the ring (a long stall or heavy loss) falls back to a full snapshot.
const deltaRing = 8

// peerDelta holds the encodings recently sent to one observer and its newest receipt from MsgSnapshotAck or MsgInput. A peer receives full snapshots until its first receipt.
type peerDelta struct {
	ticks   [deltaRing]uint64
	bufs    [deltaRing][]byte
	next    int
	acked   uint64
	capable bool
	seen    uint64
}

// ack records that peer decoded the snapshot of tick.
func (ss *snapshotSender) ack(peer netplay.PeerID, tick uint64) {
	// A delayed packet from the previous room must not pin the new room's base to a tick it has never sent.
	if tick == 0 || tick > ss.lastTick {
		return
	}
	pd := ss.deltas[peer]
	if pd == nil {
		pd = &peerDelta{}
		ss.deltas[peer] = pd
	}
	pd.capable = true
	pd.acked = max(pd.acked, tick)
}

// packFor returns what to send peer for the snapshot of tick whose full encoding is raw: a MsgSnapshotDelta against the newest acknowledged encoding still in the peer's ring when that is smaller, else raw. It records raw as a future base.
func (ss *snapshotSender) packFor(peer netplay.PeerID, tick uint64, raw []byte) []byte {
	pd := ss.deltas[peer]
	if pd == nil {
		return raw
	}
	pd.seen = ss.gen
	out := raw
	if pd.acked != 0 {
		for i := range deltaRing {
			if pd.ticks[i] == pd.acked && pd.bufs[i] != nil {
				ss.dbuf = ss.denc.AppendDelta(ss.dbuf[:0], pd.acked, pd.bufs[i], raw)
				if len(ss.dbuf) < len(raw) {
					out = ss.dbuf
				}
				break
			}
		}
	}
	pd.ticks[pd.next] = tick
	pd.bufs[pd.next] = append(pd.bufs[pd.next][:0], raw...)
	pd.next = (pd.next + 1) % deltaRing
	return out
}

// pruneDeltas drops the delta state of peers that are no longer observers of this room.
func (ss *snapshotSender) pruneDeltas(targets []netplay.PeerID) {
	if len(ss.deltas) <= len(targets) {
		return
	}
	for peer, pd := range ss.deltas {
		if pd.seen != ss.gen && !slices.Contains(targets, peer) {
			delete(ss.deltas, peer)
		}
	}
}

// sharedEncoding returns this tick's encoding of snap, encoding it once per distinct run-settings key.
func (ss *snapshotSender) sharedEncoding(snap *protocol.Snapshot) []byte {
	key := [3]uint8{snap.Difficulty, snap.KeystoneLevel, snap.AffixMask}
	free := -1
	for i := range ss.shared {
		e := &ss.shared[i]
		if e.key == key {
			if e.gen != ss.gen {
				e.buf = protocol.EncodeSnapshotAppend(e.buf[:0], *snap)
				e.gen = ss.gen
			}
			return e.buf
		}
		if free < 0 && e.gen != ss.gen {
			free = i
		}
	}
	switch {
	case len(ss.shared) < maxSharedSnapshots:
		ss.shared = append(ss.shared, sharedSnapshot{key: key})
		free = len(ss.shared) - 1
	case free < 0:
		ss.buf = protocol.EncodeSnapshotAppend(ss.buf[:0], *snap)
		return ss.buf
	}
	e := &ss.shared[free]
	e.key, e.gen = key, ss.gen
	e.buf = protocol.EncodeSnapshotAppend(e.buf[:0], *snap)
	return e.buf
}

// nearestCapper keeps the protocol.MaxPlayers players nearest an observer, the observer first in priority, preserving input order.
type nearestCapper struct {
	idx  []int
	dist []float32
	out  []protocol.PlayerSnapshot
}

func (c *nearestCapper) capFor(observer netplay.PeerID, players []protocol.PlayerSnapshot) []protocol.PlayerSnapshot {
	if len(players) <= protocol.MaxPlayers {
		return players
	}
	var ox, oz float32
	for i := range players {
		if players[i].PeerID == observer {
			ox, oz = players[i].X, players[i].Z
			break
		}
	}
	c.idx = c.idx[:0]
	c.dist = c.dist[:0]
	for i := range players {
		c.idx = append(c.idx, i)
		d := float32(-1)
		if players[i].PeerID != observer {
			dx, dz := players[i].X-ox, players[i].Z-oz
			d = dx*dx + dz*dz
		}
		c.dist = append(c.dist, d)
	}
	slices.SortFunc(c.idx, func(a, b int) int { return cmp.Or(cmp.Compare(c.dist[a], c.dist[b]), cmp.Compare(a, b)) })
	keep := c.idx[:protocol.MaxPlayers]
	slices.Sort(keep)
	c.out = c.out[:0]
	for _, i := range keep {
		c.out = append(c.out, players[i])
	}
	return c.out
}

// observerPos returns where observer stands in players; ok is false when the observer is not among them.
func observerPos(observer netplay.PeerID, players []protocol.PlayerSnapshot) (x, z float32, ok bool) {
	for i := range players {
		if players[i].PeerID == observer {
			return players[i].X, players[i].Z, true
		}
	}
	return 0, 0, false
}

// eventPicker chooses the at most protocol.MaxEvents combat events one observer receives, preserving their order.
type eventPicker struct {
	keep []bool
	out  []protocol.CombatEvent
}

// combatLogOnlyEvent reports whether kind only feeds the combat log and draws nothing in the world (a buff or debuff starting). In the open world such an event goes only to the player who caused or received it, so a crowded hub does not spend every bystander's downstream budget on other players' effect starts.
func combatLogOnlyEvent(kind uint8) bool {
	return kind == protocol.EventBuffApplied || kind == protocol.EventDebuffApplied
}

// pick returns the events of events for observer: the newest events the observer caused or received come first, then the newest other events. With nearOnly, another player's event only qualifies when its impact point (ToX, ToZ) lies within eventViewRadius of (ox, oz) and it is not a combatLogOnlyEvent.
func (p *eventPicker) pick(observer netplay.PeerID, ox, oz float32, nearOnly bool, events []protocol.CombatEvent) []protocol.CombatEvent {
	id := uint32(observer)
	const r2 = eventViewRadius * eventViewRadius
	near := func(e *protocol.CombatEvent) bool {
		dx, dz := e.ToX-ox, e.ToZ-oz
		return dx*dx+dz*dz <= r2
	}
	// TargetID holds peer IDs and monster entity IDs alike (adds from 10, wild mobs from 100, while peer IDs grow with every connection), so a TargetID equal to the observer's peer ID only marks the observer's own event when its impact point, which the sim sets to the target's position, is near the observer; otherwise a hit on a far-away monster that shares the number would take the observer's own events' priority.
	involved := func(e *protocol.CombatEvent) bool {
		return e.SourcePeer == id || (e.TargetID == id && (!nearOnly || near(e)))
	}
	p.keep = slices.Grow(p.keep[:0], len(events))[:len(events)]
	clear(p.keep)
	n := 0
	for i := len(events) - 1; i >= 0 && n < protocol.MaxEvents; i-- {
		if involved(&events[i]) {
			p.keep[i] = true
			n++
		}
	}
	for i := len(events) - 1; i >= 0 && n < protocol.MaxEvents; i-- {
		e := &events[i]
		if p.keep[i] {
			continue
		}
		if nearOnly && (!near(e) || combatLogOnlyEvent(e.Kind)) {
			continue
		}
		p.keep[i] = true
		n++
	}
	p.out = p.out[:0]
	for i := range events {
		if p.keep[i] {
			p.out = append(p.out, events[i])
		}
	}
	return p.out
}

// addPicker chooses the open-world monsters one observer receives: every world elite, then the nearest others within addViewRadius, at most protocol.MaxAdds in all, preserving their order.
type addPicker struct {
	idx  []int
	dist []float32
	out  []protocol.AddSnapshot
}

func (p *addPicker) pick(ox, oz float32, adds []protocol.AddSnapshot) []protocol.AddSnapshot {
	const r2 = addViewRadius * addViewRadius
	p.idx = p.idx[:0]
	p.dist = slices.Grow(p.dist[:0], len(adds))[:len(adds)]
	for i := range adds {
		a := &adds[i]
		dx, dz := a.X-ox, a.Z-oz
		d := dx*dx + dz*dz
		if a.Kind >= worldEliteKind {
			d = -1 // always kept, ahead of every regular monster
		} else if d > r2 {
			continue
		}
		p.dist[i] = d
		p.idx = append(p.idx, i)
	}
	if len(p.idx) > protocol.MaxAdds {
		slices.SortFunc(p.idx, func(a, b int) int { return cmp.Or(cmp.Compare(p.dist[a], p.dist[b]), cmp.Compare(a, b)) })
		p.idx = p.idx[:protocol.MaxAdds]
		slices.Sort(p.idx)
	}
	p.out = p.out[:0]
	for _, i := range p.idx {
		p.out = append(p.out, adds[i])
	}
	return p.out
}

// routeChat delivers a chat line from peer by its channel: the room for say, the party roster, everyone on the chat hub for world, and the named character for a whisper (echoed back to the sender). A whisper-channel system line is a private reply to peer.
func (s *Server) routeChat(world *sim.World, peer netplay.PeerID, members []netplay.PeerID, out protocol.ChatMessage) {
	raw := protocol.EncodeChat(out)
	toPeer := func(dst netplay.PeerID, payload []byte) {
		if err := sendControl(s.Host.Transport, dst, payload); err == nil {
			s.bytesOut.Add(uint64(len(payload)))
		}
	}
	switch out.Channel {
	case protocol.ChatChannelParty:
		delivered := false
		for _, name := range world.PartyRoster(peer) {
			if s.chat.deliver(name, raw) {
				delivered = true
			}
		}
		if !delivered {
			toPeer(peer, raw)
		}
	case protocol.ChatChannelWorld:
		if s.chat.broadcast(raw) == 0 {
			toPeer(peer, raw)
		}
	case protocol.ChatChannelWhisper:
		if out.System {
			toPeer(peer, raw)
			return
		}
		if !s.chat.deliver(out.Target, raw) {
			toPeer(peer, protocol.EncodeChat(protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("%s 不在线", out.Target), System: true, Channel: protocol.ChatChannelWhisper, Target: out.Sender}))
			return
		}
		toPeer(peer, raw)
	default:
		for _, dst := range members {
			toPeer(dst, raw)
		}
	}
}
