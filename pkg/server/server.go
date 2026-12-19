// Package server hosts authoritative dungeon encounter rooms over any
// gameserver.Transport (WebSocket, UDP, or in-process Loopback).
package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Config configures an authoritative Server instance.
type Config struct {
	RoomCapacity int // players per tagged (standalone) room, and per quick-join room without StartInHub
	// HubCapacity is the player cap of one open-world hub shard (default DefaultHubCapacity). With StartInHub, quick-join fills hub shards, and entering a dungeon moves the party into its own instance room.
	HubCapacity int
	// InstanceCapacity is the player cap of one per-party instance room (default sim.MaxInstanceHumans, a full raid).
	InstanceCapacity int
	// MaxInstanceRooms caps the live per-party dungeon/raid instance rooms separately from MaxRooms (0, the default, leaves instances limited by MaxRooms alone). A party entering a dungeon while the cap is reached stays queued, with an "instances full" reason and its queue position, until an instance room ends.
	MaxInstanceRooms int
	// SimSpeed steps every room that many times faster than real time (values below 1 mean 1, the default). Each world step still advances 1/TickRate seconds of game time, so no game rule changes; only the wall-clock pace does. Headless end-to-end tests use it to play minutes of game time in seconds.
	SimSpeed int
	// Chat routes world chat, party chat and whispers across rooms; share one across Servers of a process (nil creates a private one).
	Chat        *ChatHub
	MaxRooms    int
	TickRate    int
	FillBots    bool
	StartInHub  bool
	Store       progression.Store // character saves; pass one *progression.SaveQueue shared by every Server on the same database (a plain Store gets a private queue that Run flushes on exit)
	Ops         *sim.LiveOpsHub
	GMNames     []string
	RequireAuth bool
	// AuthVerify checks the join token of a connection's first Join. It may block on the store: the server runs it (and AccountCharacters) off the routing loop and seats the peer once it returns. A later Join on the same connection for the name it already holds is not re-verified.
	AuthVerify func(name, token string) error
	// AuthPrecheck, when set, runs on the routing loop before a first Join reserves its name lock: a cheap check without store I/O (the join token's signature and expiry, see auth.JoinTokenPrecheck), so a forged token never holds another character's name while AuthVerify runs.
	AuthPrecheck func(name, token string) error
	// AuthVerifyTimeout bounds one first-Join verification (default DefaultAuthVerifyTimeout); a verification that takes longer is rejected, though its store call keeps its slot until it returns.
	AuthVerifyTimeout time.Duration
	// MaxAuthPending caps the first-Join verifications in flight across all connections (default DefaultMaxAuthPending); a Join past the cap is rejected as rate limited instead of starting another store query.
	MaxAuthPending int
	NameLocks      *NameLocks // online-name registry; share one across Servers backed by the same store (nil creates a private one)
	IdleTimeout    time.Duration
	EmptyTimeout   time.Duration
	HostStep       time.Duration
	Guard          *gameserver.Guard
	Health         *gameserver.Health
	TransportName  string
	OnMatchStart   func(roomID uint64)
	OnMatchStop    func(roomID uint64)

	// AccountCharacters returns every character name on the account that owns name (see auth.AccountCharacters). When set, a ban on any of them refuses the join, so a banned player cannot keep playing on another character. Nil checks only the joining name.
	AccountCharacters func(name string) []string

	// InstanceGrace is how long an instance room whose last player left keeps running before it is torn down, so a party member who disconnected can return to the same run (default DefaultInstanceGrace, at least MinInstanceGrace). New raises EmptyTimeout and IdleTimeout to InstanceGrace plus a margin so the framework never stops an instance first.
	InstanceGrace time.Duration
	// SeatHold is how long a character that disconnected from an instance keeps its seat there and its carried combat state (default DefaultSeatHold).
	SeatHold time.Duration
	// Now is the server clock: every room's resets (daily, weekly, lockouts, festival events, PvP seasons, affix rotation, mail expiry), the shared ops and social hubs, the time announced to clients in the Welcome (protocol.ExtTagServerTime), and the instance grace period, seat holds and carried state. nil uses time.Now; it is always read in UTC.
	Now func() time.Time
	// DayCycle configures the day/night cycle length and the per-biome weather schedule every room derives from Now (the zero value uses sim.DefaultDayLength and sim.DefaultWeatherPeriod). All rooms of the server share it, so every shard shows the same time of day and weather; it is announced in the Welcome and every snapshot (protocol.ExtTagWorldClock).
	DayCycle sim.DayCycle
	// BeforeStep, when set, runs on a room's match goroutine right before every world step with the room's ID and world. It is an instrumentation hook (and the fault-injection point of the room panic tests); a panic in it is handled like a panic in the step.
	BeforeStep func(roomID uint64, world *sim.World)
	// Logf receives room panic reports (room ID, recovered value and stack); nil uses log.Printf.
	Logf func(format string, args ...any)
	// MinClientVersion is the oldest client protocol version (protocol.ExtTagClientVersion) a Join may announce; 0 uses protocol.MinProtocolVersion. Older clients, and clients newer than protocol.ProtocolVersion, are refused with protocol.JoinRejectClientTooOld / JoinRejectClientTooNew.
	MinClientVersion uint16
}

// DefaultGuard enforces per-peer packet and payload limits against abuse.
func DefaultGuard() *gameserver.Guard {
	return &gameserver.Guard{
		Policy: gameserver.LimitDisconnect,
		Limits: gameserver.Limits{
			PacketsPerSecond: 240,
			BytesPerSecond:   32768,
			MaxMessageSize:   512,
		},
	}
}

type peerProfile struct {
	name       string
	class      uint8
	gender     uint8
	appearance protocol.Appearance
	// locale is the display locale the Join announced (protocol.JoinLocale), for the login message.
	locale string
}

// Server manages dungeon rooms and runs one authoritative sim.World per active room.
type Server struct {
	Host  *gameserver.Host
	Rooms *gameserver.Rooms
	Ops   *sim.LiveOpsHub

	cfg          Config
	mu           sync.Mutex
	tagged       map[string]uint64
	roomTag      map[uint64]string
	stoppedEpoch map[uint64]uint64
	profiles     map[netplay.PeerID]peerProfile
	names        *NameLocks
	id           uint64
	// bootTag is this Server's lifetime nonce in automatic room tags: room IDs restart at 1 with the process, so a tag a client kept across a restart must not name a new room that reused the ID.
	bootTag   string
	peerNames map[netplay.PeerID]string // canonical name per peer; present exactly while the peer holds its name lock
	inWorld   map[netplay.PeerID]uint64 // room whose sim.World holds the peer (loading or seated), until that world removes it and queues its final save
	seatedIn  map[netplay.PeerID]uint64 // room whose world has seated the peer and sent its Welcome
	saves     *progression.SaveQueue    // write-behind queue in front of cfg.Store; nil without a store
	ownsSaves bool                      // saves was created for this Server (cfg.Store was a plain Store), so Run flushes it on exit
	// roomCreates holds room-creation timestamps per canonical character name rather than per PeerID, so reconnecting does not reset the limit. The transports expose no remote address to key by IP (see the framework gap noted on rateKeyLocked).
	roomCreates map[string][]time.Time
	// Hub/instance split (shards.go): room kinds, instance run specs and the hub shard each instance came from, room moves queued by matches for the Host goroutine, cancellations for the source worlds, and where moved players appear.
	roomKind      map[uint64]uint8
	instanceSpecs map[uint64]sim.InstanceSpec
	instanceHome  map[uint64]uint64
	transferJobs  []transferJob
	hasTransfers  atomic.Bool
	cancels       map[uint64][]transferCancel
	arrivals      map[netplay.PeerID]arrivalSpot
	// Off-loop join verification (see beginJoinVerify): first Joins whose AuthVerify/AccountCharacters run on a goroutine, by request sequence; the other characters of each logged-in peer's account for in-memory ban checks on later Joins; and finished verifications waiting for the Host goroutine.
	authPending map[netplay.PeerID]uint64
	// authReserved is the canonical name whose lock a pending first-Join verification holds, per connection: the lock is taken before the verification starts, so a character deletion (which refuses while the name is held) can never interleave between the ownership check and the admit.
	authReserved map[netplay.PeerID]string
	// authSlots bounds verifications in flight (Config.MaxAuthPending); authRetryAt is when a connection whose last first Join failed may try again.
	authSlots   chan struct{}
	authRetryAt map[netplay.PeerID]time.Time
	authSeq     uint64
	peerAlts    map[netplay.PeerID][]string
	authMu      sync.Mutex
	authDone    []authResult
	hasAuth     atomic.Bool
	chat        *ChatHub
	running     atomic.Bool
	lastPump    atomic.Int64 // unix nanos of the Host loop's last transport drain
	started     atomic.Int64
	stopped     atomic.Int64
	roomSent    atomic.Int64
	snapBytes   atomic.Uint64 // bytes of snapshot packets handed to the transport
	bytesIn     atomic.Uint64
	bytesOut    atomic.Uint64
	// Runtime (runtime.go): tick and snapshot latency, recovered room panics, combat state carried between worlds by character, instance seats held for disconnected characters, and peers the server moved out of a room (so their removal there is not taken for a disconnect).
	tickHist   latencyHistogram
	snapHist   latencyHistogram
	roomPanics atomic.Uint64
	carries    map[string]carryEntry
	seatHolds  map[string]seatHold
	movedOut   map[netplay.PeerID]uint64
	// Lifecycle (lifecycle.go): each running room's last tick start for readiness, the shutdown drain that refuses new logins, and the parties waiting for a free instance room under Config.MaxInstanceRooms with the queue notices waiting for their source worlds.
	liveRooms     map[uint64]*liveRoom
	draining      atomic.Bool
	instanceQueue []queuedInstance
	queueNotes    map[uint64][]queueNote
	hasQueue      atomic.Bool
	queueCheckAt  time.Time
	// Ops (ops.go): per-connection input and per-command-kind token buckets (Host goroutine only), the connections that already got the login message, and the drop and AFK-kick counters.
	inputBuckets   map[netplay.PeerID]*peerLimits
	motdSent       map[netplay.PeerID]bool
	inputDropped   atomic.Uint64
	commandDropped atomic.Uint64
	afkKicks       atomic.Uint64
}

// New constructs a Server driving transport with cfg.
func New(transport gameserver.Transport, cfg Config) *Server {
	if cfg.RoomCapacity <= 0 {
		cfg.RoomCapacity = 5
	}
	cfg.RoomCapacity = min(cfg.RoomCapacity, maxRoomCapacity)
	if cfg.HubCapacity <= 0 {
		cfg.HubCapacity = DefaultHubCapacity
	}
	cfg.HubCapacity = min(cfg.HubCapacity, maxRoomCapacity)
	if cfg.InstanceCapacity <= 0 {
		cfg.InstanceCapacity = sim.MaxInstanceHumans
	}
	cfg.InstanceCapacity = min(cfg.InstanceCapacity, maxRoomCapacity)
	if cfg.MaxRooms <= 0 {
		cfg.MaxRooms = 64
	}
	if cfg.TickRate <= 0 {
		cfg.TickRate = sim.DefaultTickRate
	}
	if cfg.EmptyTimeout <= 0 {
		cfg.EmptyTimeout = 2 * time.Minute
	}
	if cfg.AuthVerifyTimeout <= 0 {
		cfg.AuthVerifyTimeout = DefaultAuthVerifyTimeout
	}
	if cfg.MaxAuthPending <= 0 {
		cfg.MaxAuthPending = DefaultMaxAuthPending
	}
	if cfg.InstanceGrace <= 0 {
		cfg.InstanceGrace = DefaultInstanceGrace
	}
	cfg.InstanceGrace = max(cfg.InstanceGrace, MinInstanceGrace)
	if cfg.SeatHold <= 0 {
		cfg.SeatHold = DefaultSeatHold
	}
	// An empty instance must outlive its grace period: the framework closes empty rooms after EmptyTimeout and stops idle matches after IdleTimeout, either of which would end the run early.
	cfg.EmptyTimeout = max(cfg.EmptyTimeout, cfg.InstanceGrace+graceMargin)
	idle := cfg.IdleTimeout
	if idle <= 0 {
		idle = gameserver.DefaultIdleTimeout
	}
	cfg.IdleTimeout = max(idle, cfg.InstanceGrace+graceMargin)
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	guard := cfg.Guard
	if guard == nil {
		guard = DefaultGuard()
	}

	rooms := gameserver.NewRooms()
	rooms.EmptyTimeout = cfg.EmptyTimeout
	if cfg.Now != nil {
		// Empty rooms close on the same clock as instance grace periods and seat holds.
		rooms.Now = cfg.Now
	}

	opsHub := cfg.Ops
	if opsHub == nil {
		opsHub = sim.NewLiveOpsHub()
	}
	if len(cfg.GMNames) > 0 {
		opsHub.SetGMNames(cfg.GMNames...)
	}
	if cfg.Now != nil {
		// The hubs are shared by every room, so their clock is set once here, before any room runs; newMatch only sets each World's own clock.
		opsHub.SetClock(cfg.Now)
		opsHub.Social().SetClock(cfg.Now)
	}

	s := &Server{
		Rooms:         rooms,
		Ops:           opsHub,
		cfg:           cfg,
		tagged:        make(map[string]uint64),
		roomTag:       make(map[uint64]string),
		stoppedEpoch:  make(map[uint64]uint64),
		profiles:      make(map[netplay.PeerID]peerProfile),
		names:         cfg.NameLocks,
		id:            serverSeq.Add(1),
		bootTag:       newBootTag(),
		peerNames:     make(map[netplay.PeerID]string),
		inWorld:       make(map[netplay.PeerID]uint64),
		seatedIn:      make(map[netplay.PeerID]uint64),
		roomCreates:   make(map[string][]time.Time),
		roomKind:      make(map[uint64]uint8),
		instanceSpecs: make(map[uint64]sim.InstanceSpec),
		instanceHome:  make(map[uint64]uint64),
		cancels:       make(map[uint64][]transferCancel),
		arrivals:      make(map[netplay.PeerID]arrivalSpot),
		authPending:   make(map[netplay.PeerID]uint64),
		authReserved:  make(map[netplay.PeerID]string),
		authSlots:     make(chan struct{}, cfg.MaxAuthPending),
		authRetryAt:   make(map[netplay.PeerID]time.Time),
		peerAlts:      make(map[netplay.PeerID][]string),
		chat:          cfg.Chat,
		carries:       make(map[string]carryEntry),
		seatHolds:     make(map[string]seatHold),
		movedOut:      make(map[netplay.PeerID]uint64),
		liveRooms:     make(map[uint64]*liveRoom),
		queueNotes:    make(map[uint64][]queueNote),
		inputBuckets:  make(map[netplay.PeerID]*peerLimits),
		motdSent:      make(map[netplay.PeerID]bool),
	}
	if s.chat == nil {
		s.chat = NewChatHub()
	}
	if cfg.Store == nil {
		// Characters move between hub shards and instances, so every room needs the same store even without persistence; a World left without one would keep a private in-memory store and lose the character's progress at the first room switch.
		cfg.Store = progression.NewMemoryStore()
	}
	if cfg.Store != nil {
		_, shared := cfg.Store.(*progression.SaveQueue)
		s.saves = progression.NewSaveQueue(cfg.Store)
		s.ownsSaves = !shared
		s.cfg.Store = s.saves
	}
	if s.names == nil {
		s.names = NewNameLocks()
	}
	// Kick a character the moment it is banned instead of leaving it online until it next reconnects; an anti-cheat escalation lockout carries its own reject code.
	opsHub.OnSanction(func(target string, kind uint8, reason string) {
		if kind == 0 {
			s.kickNameCode(target, banRejectCode(reason), "账号已封禁（"+reason+"）")
		}
	})

	runner := &gameserver.Runner{}
	if cfg.Health != nil {
		runner.Health = cfg.Health
		runner.OnOverrun = cfg.Health.OnOverrun(nil)
		cfg.Health.AddCollector(gameserver.GuardCollector(guard))
		if rep, ok := transport.(netplay.InboxReporter); ok {
			name := cfg.TransportName
			if name == "" {
				name = "aether"
			}
			cfg.Health.AddCollector(gameserver.InboxCollector(name, rep))
		}
	}

	s.Host = &gameserver.Host{
		Transport:   &pumpTransport{Transport: transport, beat: &s.lastPump, idle: s.onHostIdle, routeInput: s.routeSeatedInput},
		Guard:       guard,
		Rooms:       rooms,
		Runner:      runner,
		IdleTimeout: cfg.IdleTimeout,
		Step:        cfg.HostStep,
		OnEvent:     s.onEvent,
		Route:       s.route,
		NewMatch:    s.newMatch,
	}
	return s
}

// Run starts the underlying gameserver.Host loop until ctx is canceled.
func (s *Server) Run(ctx context.Context) error {
	s.lastPump.Store(time.Now().UnixNano())
	s.running.Store(true)
	defer s.running.Store(false)
	err := s.Host.Run(ctx)
	// Host.Run returns after every match's OnStop has removed its players and flushed their saves. A private queue may still hold writes queued from elsewhere (or retries), so flush it; a shared queue is flushed by its owner once every Server has stopped.
	if s.ownsSaves {
		if flushErr := s.saves.Flush(); flushErr != nil {
			err = errors.Join(err, fmt.Errorf("server: flush profile saves: %w", flushErr))
		}
	}
	return err
}

// SaveQueue returns the write-behind queue in front of the character store (nil without a store), for metrics and shutdown flushing.
func (s *Server) SaveQueue() *progression.SaveQueue { return s.saves }

// pumpTransport records every Host loop drain. gameserver.Host offers no loop heartbeat or liveness accessor, and NextEvent is the one call it makes on every step whether or not traffic arrives, so readiness checks wrap the transport to observe it.
//
// The same hook runs idle once per drain, right after the peer events and before packet routing. gameserver.Host also offers no way to run server code on its goroutine, and room moves and verified joins must run there to stay serialized with Host.leaveEveryRoom (a move from a match goroutine could re-add a peer that just disconnected to a room the Host already swept). Remove once https://github.com/nsgo-dev/nsgo-game/issues/3907 is fixed.
type pumpTransport struct {
	gameserver.Transport
	beat       *atomic.Int64
	idle       func()
	routeInput func(netplay.Packet) bool
}

// Recv runs on the Host goroutine. Return the first packet that needs normal routing before reading any more, so joins, transfers and commands stay ordered with movement.
func (p *pumpTransport) Recv() (netplay.Packet, bool) {
	for {
		pkt, ok := p.Transport.Recv()
		if !ok || !p.routeInput(pkt) {
			return pkt, ok
		}
	}
}

// Host.roomOf lists and sorts every room per packet before calling Route. Use the existing seat index for high-rate packets until https://github.com/nsgo-dev/nsgo-game/issues/4021 is resolved.
func (s *Server) routeSeatedInput(pkt netplay.Packet) bool {
	if len(pkt.Payload) == 0 || (pkt.Payload[0] != protocol.MsgInput && pkt.Payload[0] != protocol.MsgSnapshotAck) {
		return false
	}
	s.mu.Lock()
	id, seated := s.seatedIn[pkt.From]
	s.mu.Unlock()
	if !seated {
		return false
	}
	// The simulation may still hold the old seat during a move. Fall back before charging the guard, which must see each packet exactly once.
	room, ok := s.Rooms.Get(id)
	if !ok || !roomHasMember(room, pkt.From) {
		return false
	}
	h := s.Host
	if h.Guard != nil {
		action, err := h.Guard.Check(pkt.From, pkt)
		if action == gameserver.GuardDisconnect {
			_ = h.Transport.Kick(pkt.From, err.Error())
			for _, info := range s.Rooms.List() {
				s.Rooms.Leave(info.ID, pkt.From)
			}
			h.Guard.Reset(pkt.From)
		}
		if action != gameserver.GuardAllow {
			return true
		}
	}
	if h.Route != nil {
		room = h.Route(room, pkt)
	}
	if room != nil {
		_ = room.Deliver(pkt.From, pkt)
	}
	return true
}

func (p *pumpTransport) NextEvent() (netplay.PeerEvent, bool) {
	ev, ok := p.Transport.NextEvent()
	if !ok {
		p.beat.Store(time.Now().UnixNano())
		if p.idle != nil {
			p.idle()
		}
	}
	return ev, ok
}

// Healthy reports whether Run is active, its Host loop drained the transport within maxStall of now, and every running room's loop started a tick within maxStall of now (see StalledRoom).
func (s *Server) Healthy(now time.Time, maxStall time.Duration) bool {
	if !s.running.Load() {
		return false
	}
	if now.Sub(time.Unix(0, s.lastPump.Load())) > maxStall {
		return false
	}
	_, stalled := s.StalledRoom(now, maxStall)
	return !stalled
}

// KickName disconnects every peer logged in as name (compared canonically) after sending reason as a join reject and system notice. It returns how many peers were kicked; the normal leave path then removes and persists the player.
func (s *Server) KickName(name, reason string) int {
	return s.kickNameCode(name, protocol.JoinRejectKicked, reason)
}

// kickNameCode is KickName with the MsgJoinReject code sent before the disconnect.
func (s *Server) kickNameCode(name string, code uint8, reason string) int {
	canon := progression.CanonicalName(name)
	if canon == "" {
		return 0
	}
	s.mu.Lock()
	var peers []netplay.PeerID
	for peer, n := range s.peerNames {
		if n == canon {
			peers = append(peers, peer)
		}
	}
	s.mu.Unlock()
	for _, peer := range peers {
		s.sendRejectCode(peer, code, reason)
		_ = s.Host.Transport.Kick(peer, reason)
	}
	return len(peers)
}

// Metrics returns live peer, room, and byte counters.
func (s *Server) Metrics() gameserver.Metrics {
	return gameserver.Metrics{
		Peers:    len(s.Host.Transport.Peers()),
		Rooms:    len(s.Rooms.List()),
		BytesIn:  s.bytesIn.Load(),
		BytesOut: s.bytesOut.Load(),
	}
}

// SnapshotsSent reports the total number of snapshot packets sent across all rooms.
func (s *Server) SnapshotsSent() int64 { return s.roomSent.Load() }

func (s *Server) onEvent(ev netplay.PeerEvent) {
	if ev.Kind == netplay.PeerLeft || ev.Kind == netplay.PeerDropped {
		// Host has already removed the peer from every room. If a world still holds the player, its match releases the name lock after RemovePlayer has persisted the profile, so a fast reconnect cannot load a stale save.
		s.mu.Lock()
		// Room-creation history is keyed by character, not connection, and must outlive the disconnect; only stale entries are dropped here.
		s.pruneRoomCreatesLocked(time.Now())
		// A join verification still running for this connection is dropped when it finishes, and the name it reserved is free again.
		delete(s.authPending, ev.Peer)
		delete(s.authRetryAt, ev.Peer)
		// onEvent runs on the Host goroutine, the only one touching inputBuckets.
		delete(s.inputBuckets, ev.Peer)
		s.dropAuthReservationLocked(ev.Peer)
		s.releaseIfIdleLocked(ev.Peer)
		s.mu.Unlock()
		s.pruneClosedTags()
	}
}

func (s *Server) owner(peer netplay.PeerID) nameOwner {
	return nameOwner{server: s.id, peer: peer}
}

// releaseLocked drops peer's name lock and profile; the caller holds s.mu.
func (s *Server) releaseLocked(peer netplay.PeerID) {
	delete(s.profiles, peer)
	delete(s.arrivals, peer)
	delete(s.peerAlts, peer)
	delete(s.movedOut, peer)
	delete(s.motdSent, peer)
	if canon, ok := s.peerNames[peer]; ok {
		delete(s.peerNames, peer)
		s.chat.unregister(canon, s.owner(peer))
		s.names.release(canon, s.owner(peer))
	}
}

// releaseIfIdleLocked releases peer's name lock once no world holds the player and it is not a member of any room; the caller holds s.mu.
func (s *Server) releaseIfIdleLocked(peer netplay.PeerID) {
	if _, held := s.inWorld[peer]; held {
		return
	}
	if s.isRoomMemberLocked(peer) {
		return
	}
	s.releaseLocked(peer)
}

func (s *Server) isRoomMemberLocked(peer netplay.PeerID) bool {
	for _, info := range s.Rooms.List() {
		room, ok := s.Rooms.Get(info.ID)
		if !ok || room == nil {
			continue
		}
		if slices.Contains(room.Members(), peer) {
			return true
		}
	}
	return false
}

// claimWorldSeat marks peer as entering roomID's world and returns its join profile. It refuses peers without a held name lock, and defers peers another world still holds until that world has removed and persisted them.
func (s *Server) claimWorldSeat(peer netplay.PeerID, roomID uint64) (peerProfile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.peerNames[peer]; !ok {
		return peerProfile{}, false
	}
	if cur, ok := s.inWorld[peer]; ok && cur != roomID {
		return peerProfile{}, false
	}
	s.inWorld[peer] = roomID
	return s.profiles[peer], true
}

// leaveWorld records that roomID's world no longer holds peer, then releases the name lock if the peer is gone.
func (s *Server) leaveWorld(peer netplay.PeerID, roomID uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inWorld[peer] == roomID {
		delete(s.inWorld, peer)
	}
	if s.seatedIn[peer] == roomID {
		delete(s.seatedIn, peer)
	}
	s.releaseIfIdleLocked(peer)
}

// markSeated records that roomID's world has seated peer, so a repeated Join for that room is answered with a Welcome straight away.
func (s *Server) markSeated(peer netplay.PeerID, roomID uint64) {
	s.mu.Lock()
	s.seatedIn[peer] = roomID
	s.mu.Unlock()
}

func (s *Server) sendWelcome(peer netplay.PeerID, roomID uint64) {
	now := s.now().UTC()
	welcome := protocol.EncodeWelcome(protocol.Welcome{
		RoomID:      roomID,
		PeerID:      peer,
		TickRate:    uint16(s.cfg.TickRate),
		ArenaRadius: sim.DefaultArenaRadius,
		// The server clock every reset runs on (Config.Now), so the client shows reset and expiry timers on it rather than on its own clock; and the time of day and weather derived from it (Config.DayCycle), so the first frame already shows the shard's sky.
		Ext: []protocol.ExtField{
			{Tag: protocol.ExtTagServerTime, Data: protocol.AppendServerTime(nil, now.UnixMilli())},
			{Tag: protocol.ExtTagWorldClock, Data: protocol.AppendWorldClock(nil, sim.WorldClockAt(now, s.cfg.DayCycle))},
			{Tag: protocol.ExtTagSnapshotAckOnInput},
			{Tag: protocol.ExtTagInputRepeatOnInput},
		},
	})
	if err := sendControl(s.Host.Transport, peer, welcome); err == nil {
		s.bytesOut.Add(uint64(len(welcome)))
	}
}

func (s *Server) sendReject(peer netplay.PeerID, text string) {
	s.sendRejectCode(peer, protocol.JoinRejectGeneric, text)
}

// sendRejectCode sends a coded MsgJoinReject so the client can leave its pending-join state, followed by the legacy system chat line that older clients display.
func (s *Server) sendRejectCode(peer netplay.PeerID, code uint8, text string) {
	rej := protocol.EncodeJoinReject(protocol.JoinReject{Code: code, Reason: text})
	if err := sendControl(s.Host.Transport, peer, rej); err == nil {
		s.bytesOut.Add(uint64(len(rej)))
	}
	raw := protocol.EncodeChat(protocol.ChatMessage{
		Sender: "反作弊与运营系统",
		Text:   text,
		System: true,
	})
	if err := sendControl(s.Host.Transport, peer, raw); err == nil {
		s.bytesOut.Add(uint64(len(raw)))
	}
}

// bannedAmong reports an active ban on name or on alts, the other characters of the same account (from Config.AccountCharacters).
func (s *Server) bannedAmong(name string, alts []string) (string, bool) {
	if reason, banned := s.Ops.IsBanned(name); banned {
		return reason, true
	}
	for _, c := range alts {
		if reason, banned := s.Ops.IsBanned(c); banned {
			return reason, true
		}
	}
	return "", false
}

// joinRejectCode maps a seatPeer failure to the MsgJoinReject reason code.
func joinRejectCode(err error) uint8 {
	switch {
	case errors.Is(err, ErrServerFull), errors.Is(err, ErrRoomFull):
		return protocol.JoinRejectServerFull
	case errors.Is(err, ErrRoomCreateRateLimited):
		return protocol.JoinRejectRateLimited
	default:
		return protocol.JoinRejectGeneric
	}
}

func (s *Server) route(room *gameserver.Room, packet netplay.Packet) *gameserver.Room {
	if len(packet.Payload) == 0 {
		return nil
	}
	s.bytesIn.Add(uint64(len(packet.Payload)))

	switch packet.Payload[0] {
	case protocol.MsgJoin:
		req, err := protocol.DecodeJoin(packet.Payload)
		if err != nil {
			// A Join that does not decode comes from a client built against another protocol version.
			s.sendRejectCode(packet.From, protocol.JoinRejectVersionMismatch, "登录被拒绝：客户端版本与服务器不一致，请更新客户端")
			return nil
		}
		// The version handshake runs before anything else: a client without the version field predates it and counts as protocol.ProtocolVersionLegacy, which decodes every optional trailer and is accepted unless an operator raised MinClientVersion.
		ver := protocol.JoinClientVersion(req)
		if code, ok := protocol.VersionCheck(ver, s.cfg.MinClientVersion); !ok {
			s.sendRejectCode(packet.From, code, versionRejectText(code, ver, s.cfg.MinClientVersion, protocol.JoinLocale(req)))
			return nil
		}
		name := strings.TrimSpace(req.Name)
		canon := progression.CanonicalName(name)
		if canon == "" {
			s.sendRejectCode(packet.From, protocol.JoinRejectInvalidName, "登录被拒绝：角色名不能为空")
			return nil
		}
		if s.cfg.RequireAuth && s.cfg.AuthVerify == nil {
			s.sendRejectCode(packet.From, protocol.JoinRejectAuthFailed, "登录被拒绝：服务器未配置账号认证校验")
			return nil
		}
		// This loop routes every packet of every room, so nothing here may wait on the store: the token check of a first Join runs on a goroutine (beginJoinVerify), and the save is loaded by the room's world on a background job after the peer is seated, which only then sends the Welcome (or a reject for an unreadable or corrupt save).
		s.mu.Lock()
		prev, had := s.peerNames[packet.From]
		switch {
		case had && prev != canon:
			// A connection keeps the identity it first logged in with: the world, store and lock all track that name, so a mid-session rename would desync them.
			s.mu.Unlock()
			s.sendRejectCode(packet.From, protocol.JoinRejectSessionInUse, "登录被拒绝：当前连接已登录其他角色，切换角色请重新连接")
			return nil
		case had:
			// A repeated Join (a room switch or a re-sent handshake) from the connection that already holds this name was verified when it logged in, so it is not re-verified: no store round-trip, and a join token that expired since login does not lock the player out of switching rooms. Bans are still checked, in memory.
			alts := s.peerAlts[packet.From]
			s.mu.Unlock()
			if reason, banned := s.bannedAmong(name, alts); banned {
				s.rejectBanned(packet.From, reason)
				return nil
			}
			s.admitJoin(packet.From, req, name, canon, room, nil)
			return nil
		}
		if s.draining.Load() {
			// The server is shutting down (BeginDrain): players already in the game keep playing until it stops, but no new login starts.
			s.mu.Unlock()
			s.sendRejectCode(packet.From, protocol.JoinRejectServerFull, DrainJoinReason)
			return nil
		}
		if _, pending := s.authPending[packet.From]; pending {
			// One verification per connection at a time; a Join re-sent while it runs is dropped.
			s.mu.Unlock()
			return nil
		}
		if until, cooling := s.authRetryAt[packet.From]; cooling && time.Now().Before(until) {
			// A connection whose last first Join failed waits authRetryCooldown before the next one starts another store query.
			s.mu.Unlock()
			s.sendRejectCode(packet.From, protocol.JoinRejectRateLimited, "登录过于频繁，请稍后再试")
			return nil
		}
		if s.cfg.AuthVerify == nil && s.cfg.AccountCharacters == nil {
			// Nothing to look up: admit right away.
			s.mu.Unlock()
			if reason, banned := s.bannedAmong(name, nil); banned {
				s.rejectBanned(packet.From, reason)
				return nil
			}
			s.admitJoin(packet.From, req, name, canon, room, nil)
			return nil
		}
		if pre := s.cfg.AuthPrecheck; pre != nil {
			if err := pre(name, req.AuthToken); err != nil {
				s.authRetryAt[packet.From] = time.Now().Add(authRetryCooldown)
				s.mu.Unlock()
				s.sendRejectCode(packet.From, protocol.JoinRejectAuthFailed, "登录被拒绝：账号凭证验证失败")
				return nil
			}
		}
		select {
		case s.authSlots <- struct{}{}:
		default:
			s.mu.Unlock()
			s.sendRejectCode(packet.From, protocol.JoinRejectRateLimited, "服务器登录繁忙，请稍后再试")
			return nil
		}
		// Reserve the name before verifying: the account service refuses to delete a character whose name is held, so ownership verified on the goroutine still holds when the result is admitted. A name already online is refused here without any store query (a reconnecting client retries this code after its own backoff).
		if !s.names.acquire(canon, s.owner(packet.From)) {
			<-s.authSlots
			s.mu.Unlock()
			s.sendRejectCode(packet.From, protocol.JoinRejectNameOnline, "登录被拒绝：角色名已在线（或正在下线保存），请勿重复登录")
			return nil
		}
		s.authReserved[packet.From] = canon
		s.authSeq++
		s.authPending[packet.From] = s.authSeq
		seq := s.authSeq
		s.mu.Unlock()
		s.beginJoinVerify(authResult{peer: packet.From, seq: seq, req: req, name: name, canon: canon})
		return nil

	case protocol.MsgInput:
		if _, err := protocol.DecodeInput(packet.Payload); err != nil {
			return nil
		}
		if !s.allowInput(packet.From) {
			// Past InputRateFactor × tick rate the packet is dropped (and counted) before it reaches the room.
			return nil
		}
		return room

	case protocol.MsgCommand:
		cmd, err := protocol.DecodeCommand(packet.Payload)
		if err != nil {
			return nil
		}
		if !s.allowCommand(packet.From, cmd.Kind) {
			// Past the kind's CommandRateLimits the command is dropped (and counted) before it reaches the room.
			return nil
		}
		return room

	case protocol.MsgChat:
		if _, err := protocol.DecodeChat(packet.Payload); err != nil {
			return nil
		}
		return room

	case protocol.MsgSnapshotAck:
		if _, err := protocol.DecodeSnapshotAck(packet.Payload); err != nil {
			return nil
		}
		return room

	case protocol.MsgRoomList:
		list := s.roomSummaries()
		raw := protocol.EncodeRoomList(list)
		if err := sendControl(s.Host.Transport, packet.From, raw); err == nil {
			s.bytesOut.Add(uint64(len(raw)))
		}
		return nil

	default:
		return nil
	}
}

// authResult is one first-Join verification: the request, then the verifier's verdict and the other characters of the account, filled in off the routing loop.
type authResult struct {
	peer  netplay.PeerID
	seq   uint64
	req   protocol.Join
	name  string
	canon string
	err   error
	alts  []string
}

const (
	// DefaultAuthVerifyTimeout is Config.AuthVerifyTimeout when unset.
	DefaultAuthVerifyTimeout = 10 * time.Second
	// DefaultMaxAuthPending is Config.MaxAuthPending when unset.
	DefaultMaxAuthPending = 64
	// authRetryCooldown is how long a connection whose first Join failed verification waits before its next first Join is verified.
	authRetryCooldown = time.Second
)

// errAuthVerifyTimeout reports a join verification that did not finish within Config.AuthVerifyTimeout.
var errAuthVerifyTimeout = errors.New("join verification timed out")

// beginJoinVerify runs Config.AuthVerify and Config.AccountCharacters for a first Join on a goroutine, since both may query the store, and queues the result for the Host goroutine (runJoinVerifications). The caller took one authSlots slot; it is freed when the store calls return, even when the verdict already timed out, so a hung store cannot pile up goroutines beyond the cap.
func (s *Server) beginJoinVerify(res authResult) {
	verify, accountChars, timeout := s.cfg.AuthVerify, s.cfg.AccountCharacters, s.cfg.AuthVerifyTimeout
	done := make(chan authResult, 1)
	go func() {
		defer func() { <-s.authSlots }()
		r := res
		if verify != nil {
			r.err = verify(r.name, r.req.AuthToken)
		}
		if r.err == nil && accountChars != nil {
			r.alts = accountChars(r.name)
		}
		done <- r
	}()
	go func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		// out, not res: the verifying goroutine may still be reading res when the timer fires.
		var out authResult
		select {
		case out = <-done:
		case <-timer.C:
			out = res
			out.err = errAuthVerifyTimeout
		}
		s.authMu.Lock()
		s.authDone = append(s.authDone, out)
		s.hasAuth.Store(true)
		s.authMu.Unlock()
	}()
}

// dropAuthReservationLocked frees the name lock a pending first-Join verification of peer reserved, unless the peer was admitted under it meanwhile; the caller holds s.mu.
func (s *Server) dropAuthReservationLocked(peer netplay.PeerID) {
	canon, ok := s.authReserved[peer]
	if !ok {
		return
	}
	delete(s.authReserved, peer)
	if s.peerNames[peer] != canon {
		s.names.release(canon, s.owner(peer))
	}
}

// onHostIdle is the pumpTransport hook on the Host goroutine: it seats peers whose join verification finished, then carries out queued room moves.
func (s *Server) onHostIdle() {
	s.runJoinVerifications()
	s.runTransfers()
}

// runJoinVerifications admits or rejects peers whose first-Join verification finished. It runs on the Host goroutine after the peer events were drained, so a peer that disconnected meanwhile has already lost its pending entry and its result is dropped.
func (s *Server) runJoinVerifications() {
	if !s.hasAuth.Load() {
		return
	}
	s.authMu.Lock()
	done := s.authDone
	s.authDone = nil
	s.hasAuth.Store(false)
	s.authMu.Unlock()
	for _, res := range done {
		s.mu.Lock()
		seq, ok := s.authPending[res.peer]
		if !ok || seq != res.seq {
			s.mu.Unlock()
			continue
		}
		delete(s.authPending, res.peer)
		// The ban check runs here, on the Host goroutine right before admitting, so a ban issued while the verification ran (whose kick found no seated peer) still refuses the join.
		reason, banned := s.bannedAmong(res.name, res.alts)
		if res.err != nil || banned {
			s.dropAuthReservationLocked(res.peer)
			if res.err != nil {
				s.authRetryAt[res.peer] = time.Now().Add(authRetryCooldown)
			}
			s.mu.Unlock()
			if res.err != nil {
				// Do not echo verifier internals (expiry vs. signature) back to the client.
				s.sendRejectCode(res.peer, protocol.JoinRejectAuthFailed, "登录被拒绝：账号凭证验证失败")
			} else {
				s.rejectBanned(res.peer, reason)
			}
			continue
		}
		// admitJoin takes over the reserved lock (acquire succeeds for the same owner) and keeps it in peerNames, or releases it when seating fails.
		delete(s.authReserved, res.peer)
		s.mu.Unlock()
		s.admitJoin(res.peer, res.req, res.name, res.canon, s.roomOfPeer(res.peer), res.alts)
	}
}

// roomOfPeer returns the room peer is a member of, or nil; the same lookup gameserver.Host does before routing a packet.
func (s *Server) roomOfPeer(peer netplay.PeerID) *gameserver.Room {
	for _, info := range s.Rooms.List() {
		if room, ok := s.Rooms.Get(info.ID); ok && room != nil && slices.Contains(room.Members(), peer) {
			return room
		}
	}
	return nil
}

// admitJoin takes the name lock for a verified Join and seats the peer in the requested room; current is the room the peer is in now (nil if none). alts, when non-nil, records the account's other characters for the ban checks of later Joins. It runs on the Host goroutine.
func (s *Server) admitJoin(peer netplay.PeerID, req protocol.Join, name, canon string, current *gameserver.Room, alts []string) {
	s.mu.Lock()
	if prev, had := s.peerNames[peer]; had && prev != canon {
		s.mu.Unlock()
		s.sendRejectCode(peer, protocol.JoinRejectSessionInUse, "登录被拒绝：当前连接已登录其他角色，切换角色请重新连接")
		return
	}
	if !s.names.acquire(canon, s.owner(peer)) {
		s.mu.Unlock()
		// Coded as name-online so a reconnecting client retries after backoff while the previous connection is still being removed and saved.
		s.sendRejectCode(peer, protocol.JoinRejectNameOnline, "登录被拒绝：角色名已在线（或正在下线保存），请勿重复登录")
		return
	}
	s.peerNames[peer] = canon
	if alts != nil {
		s.peerAlts[peer] = alts
	}
	s.chat.register(canon, s.owner(peer), func(raw []byte) bool {
		if err := sendControl(s.Host.Transport, peer, raw); err != nil {
			return false
		}
		s.bytesOut.Add(uint64(len(raw)))
		return true
	})
	s.profiles[peer] = peerProfile{
		name:       name,
		class:      req.Class,
		gender:     req.Gender % 2,
		appearance: req.Appearance.Normalize(),
		locale:     protocol.JoinLocale(req),
	}
	s.mu.Unlock()

	joined, err := s.seatPeer(peer, req.Room, current)
	if err != nil {
		// Room caps are checked before leaving the current room, so a rejected room switch keeps the peer seated. Keep the lock while the peer is still in a room or a world still holds the player (its match releases it after RemovePlayer); otherwise the name is free again.
		s.mu.Lock()
		s.releaseIfIdleLocked(peer)
		s.mu.Unlock()
		s.sendRejectCode(peer, joinRejectCode(err), "登录被拒绝：加入房间失败（"+err.Error()+"）")
		return
	}
	// A peer already seated in this room's world (a repeated Join) is welcomed again now; otherwise the room sends the Welcome once its world has loaded and seated the character.
	s.mu.Lock()
	seated := s.seatedIn[peer] == joined.ID()
	s.mu.Unlock()
	if seated {
		s.sendWelcome(peer, joined.ID())
	}
}

func (s *Server) seatPeer(peer netplay.PeerID, tag string, current *gameserver.Room) (*gameserver.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if current != nil {
		if s.roomTag[current.ID()] == tag {
			_ = s.ensureRunningLocked(current)
			return current, nil
		}
	}
	tag = s.resolveAutoTagLocked(tag)
	if tag == "" && current == nil {
		// A character that disconnected from an instance within Config.SeatHold goes back to its seat there, even when the reconnecting client lost the instance's tag.
		if held := s.heldInstanceTagLocked(s.peerNames[peer]); held != "" {
			tag = held
		}
	}
	if tag != "" && s.instanceRefusesLocked(tag, peer) {
		return nil, ErrInstancePrivate
	}
	if id, full := s.fullTaggedRoomLocked(tag); full {
		if s.roomKind[id] != roomHub {
			// Refuse rather than re-point the tag at a fresh room: the full room keeps its tag, so its players' invites and reconnects still lead to it.
			return nil, ErrRoomFull
		}
		// Hub shards are interchangeable parts of one open world: a full one sends the player to another shard.
		tag = ""
	}
	if tag == "" && current != nil && s.roomKind[current.ID()] == roomHub {
		// The destination closed (or is a full shard) and the peer already stands in the open world.
		_ = s.ensureRunningLocked(current)
		return current, nil
	}
	// Check room caps before leaving the current room so a rejected switch does not strand the peer outside every room.
	if s.needsNewRoomLocked(tag) {
		if err := s.checkRoomCreateLocked(peer, current, time.Now()); err != nil {
			return nil, err
		}
	}
	if current != nil {
		s.Rooms.Leave(current.ID(), peer)
	}

	var room *gameserver.Room
	var err error
	if tag != "" {
		room, err = s.joinTaggedLocked(tag, peer)
	} else {
		room, err = s.joinQuickLocked(peer)
	}
	if err != nil {
		return nil, err
	}
	if err := s.ensureRunningLocked(room); err != nil {
		// Do not leave a rejected peer parked in a room that will never seat it.
		s.Rooms.Leave(room.ID(), peer)
		return nil, err
	}
	if canon := s.peerNames[peer]; canon != "" {
		delete(s.seatHolds, canon)
	}
	return room, nil
}

func (s *Server) ensureRunningLocked(room *gameserver.Room) error {
	state := room.State()
	if state == gameserver.RoomWaiting {
		return room.Start()
	}
	if state == gameserver.RoomRunning {
		if stopped, ok := s.stoppedEpoch[room.ID()]; ok && stopped == room.Epoch() {
			return room.Start()
		}
	}
	return nil
}

// joinTaggedLocked seats peer in the live room registered for tag, or creates one when the tag names no live room. A live room that refuses the peer (full) keeps its tag: re-pointing the tag at a new room would leave the old room's reverse mapping behind and send its players' invites and reconnects to a stranger's room.
func (s *Server) joinTaggedLocked(tag string, peer netplay.PeerID) (*gameserver.Room, error) {
	if id, ok := s.tagged[tag]; ok {
		existing, exists := s.Rooms.Get(id)
		if exists && existing.State() != gameserver.RoomEnded {
			join, err := s.Rooms.Join(id, peer)
			if errors.Is(err, gameserver.ErrRoomFull) {
				return nil, ErrRoomFull
			}
			if err != nil {
				return nil, err
			}
			return join.Room, nil
		}
		delete(s.roomTag, id)
		delete(s.tagged, tag)
	}
	room, err := s.createRoomLocked(peer)
	if err != nil {
		return nil, err
	}
	room.SetLabel(map[string]string{"tag": tag})
	s.tagged[tag] = room.ID()
	s.roomTag[room.ID()] = tag
	join, err := s.Rooms.Join(room.ID(), peer)
	if err != nil {
		return nil, err
	}
	return join.Room, nil
}

func (s *Server) joinQuickLocked(peer netplay.PeerID) (*gameserver.Room, error) {
	for _, info := range s.Rooms.List() {
		if info.Private || info.HasPassword || info.State == gameserver.RoomEnded {
			continue
		}
		if info.Label["tag"] != "" || info.Members >= info.Capacity {
			continue
		}
		join, err := s.Rooms.Join(info.ID, peer)
		if err == nil {
			return join.Room, nil
		}
	}
	room, err := s.createQuickRoomLocked(peer)
	if err != nil {
		return nil, err
	}
	join, err := s.Rooms.Join(room.ID(), peer)
	if err != nil {
		return nil, err
	}
	return join.Room, nil
}

// Room creation limits. Live rooms (with members, not ended) are capped at MaxRooms; empty rooms whose match still runs (and holds its world) while they wait for EmptyTimeout count toward a hard cap of maxTotalRoomsFactor×MaxRooms so join/leave churn cannot pile up unbounded worlds. Ended rooms (a torn-down instance, a room stopped after a panic) have stopped their match and saved and dropped their players, so they are left out, otherwise instance churn would fill the hard cap with dead rooms for EmptyTimeout and refuse every new dungeon run (gameserver.Rooms cannot close one ended room at once: https://github.com/nsgo-dev/nsgo-game/issues/3933). Each peer may create at most roomCreateBurst rooms per roomCreateWindow.
const (
	maxTotalRoomsFactor = 2
	roomCreateBurst     = 6
	roomCreateWindow    = time.Minute
)

// Sentinel errors returned by seatPeer so join rejections can carry a reason code.
var (
	ErrServerFull            = errors.New("server room limit reached")
	ErrRoomCreateRateLimited = errors.New("room creation rate limit exceeded")
	ErrInstancePrivate       = errors.New("该副本属于其他队伍")
	ErrRoomFull              = errors.New("房间已满")
)

// fullTaggedRoomLocked reports whether tag names a live room that is at capacity, with its ID.
func (s *Server) fullTaggedRoomLocked(tag string) (uint64, bool) {
	if tag == "" {
		return 0, false
	}
	id, ok := s.tagged[tag]
	if !ok {
		return 0, false
	}
	room, exists := s.Rooms.Get(id)
	if !exists || room.State() == gameserver.RoomEnded {
		return 0, false
	}
	return id, len(room.Members()) >= room.Capacity()
}

// instanceRefusesLocked reports whether tag names a running per-party instance room that peer is not listed in. Instances are private to the party that entered them; only a member moved in with the party may rejoin one by its tag.
func (s *Server) instanceRefusesLocked(tag string, peer netplay.PeerID) bool {
	id, ok := s.tagged[tag]
	if !ok || s.roomKind[id] != roomInstance {
		return false
	}
	canon := s.peerNames[peer]
	for _, m := range s.instanceSpecs[id].Members {
		if canon != "" && progression.CanonicalName(m) == canon {
			return false
		}
	}
	return true
}

// needsNewRoomLocked reports whether seating a peer with tag would have to create a room.
func (s *Server) needsNewRoomLocked(tag string) bool {
	if tag != "" {
		id, ok := s.tagged[tag]
		if !ok {
			return true
		}
		existing, exists := s.Rooms.Get(id)
		return !exists || existing.State() == gameserver.RoomEnded || len(existing.Members()) >= existing.Capacity()
	}
	for _, info := range s.Rooms.List() {
		if info.Private || info.HasPassword || info.State == gameserver.RoomEnded {
			continue
		}
		if info.Label["tag"] != "" || info.Members >= info.Capacity {
			continue
		}
		return false
	}
	return true
}

// checkRoomCreateLocked enforces the live-room cap, the total-room hard cap and the per-peer creation rate. leaving is the room the peer is about to vacate (nil if none); if the peer is its only member it no longer counts as live.
func (s *Server) checkRoomCreateLocked(peer netplay.PeerID, leaving *gameserver.Room, now time.Time) error {
	if err := s.checkRoomCapsLocked(peer, leaving); err != nil {
		return err
	}
	if len(s.recentRoomCreatesLocked(s.rateKeyLocked(peer), now)) >= roomCreateBurst {
		return fmt.Errorf("%w (%d per %s)", ErrRoomCreateRateLimited, roomCreateBurst, roomCreateWindow)
	}
	return nil
}

// checkRoomCapsLocked enforces the live-room cap and the total-room hard cap; see checkRoomCreateLocked.
func (s *Server) checkRoomCapsLocked(peer netplay.PeerID, leaving *gameserver.Room) error {
	if limit := s.cfg.MaxRooms; limit > 0 {
		live, total := 0, 0
		for _, info := range s.Rooms.List() {
			if info.State == gameserver.RoomEnded {
				continue
			}
			total++
			if info.Members == 0 {
				continue
			}
			if leaving != nil && info.ID == leaving.ID() && info.Members == 1 && roomHasMember(leaving, peer) {
				continue
			}
			live++
		}
		if live >= limit || total >= maxTotalRoomsFactor*limit {
			return fmt.Errorf("%w (%d)", ErrServerFull, limit)
		}
	}
	return nil
}

// rateKeyLocked is the room-creation rate-limit key for peer: its canonical character name, which survives reconnects. Keying by remote IP would also cover name hopping on anonymous servers, but netplay's server transports (WebSocketServer, UDPServer) expose no per-peer remote address (https://github.com/nsgo-dev/nsgo-game/issues/3906), and authenticated servers already tie names to accounts. Peers without a name lock fall back to a per-connection key; the caller holds s.mu.
func (s *Server) rateKeyLocked(peer netplay.PeerID) string {
	if canon, ok := s.peerNames[peer]; ok {
		return "name:" + canon
	}
	return fmt.Sprintf("peer:%d", peer)
}

// recentRoomCreatesLocked prunes and returns key's room-creation timestamps inside roomCreateWindow.
func (s *Server) recentRoomCreatesLocked(key string, now time.Time) []time.Time {
	stamps := s.roomCreates[key]
	kept := stamps[:0]
	for _, at := range stamps {
		if now.Sub(at) < roomCreateWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		delete(s.roomCreates, key)
		return nil
	}
	s.roomCreates[key] = kept
	return kept
}

// pruneRoomCreatesLocked drops every key whose creations all fell out of roomCreateWindow, bounding the map.
func (s *Server) pruneRoomCreatesLocked(now time.Time) {
	for key := range s.roomCreates {
		s.recentRoomCreatesLocked(key, now)
	}
}

// createRoomLocked creates a room for peer after re-checking the creation limits and records the creation for rate limiting.
func (s *Server) createRoomLocked(peer netplay.PeerID) (*gameserver.Room, error) {
	return s.createRoomOfKindLocked(peer, roomStandalone, s.cfg.RoomCapacity, false)
}

// createQuickRoomLocked creates the room quick-join seats peer in: a hub shard with StartInHub, otherwise a standalone room.
func (s *Server) createQuickRoomLocked(peer netplay.PeerID) (*gameserver.Room, error) {
	if s.cfg.StartInHub {
		return s.createRoomOfKindLocked(peer, roomHub, s.cfg.HubCapacity, false)
	}
	return s.createRoomLocked(peer)
}

func roomHasMember(room *gameserver.Room, peer netplay.PeerID) bool {
	if room == nil {
		return false
	}
	for _, m := range room.Members() {
		if m == peer {
			return true
		}
	}
	return false
}

func (s *Server) pruneClosedTags() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for tag, id := range s.tagged {
		if _, ok := s.Rooms.Get(id); !ok {
			delete(s.tagged, tag)
		}
	}
	for id := range s.roomTag {
		if _, ok := s.Rooms.Get(id); !ok {
			delete(s.roomTag, id)
		}
	}
	for id := range s.stoppedEpoch {
		if _, ok := s.Rooms.Get(id); !ok {
			delete(s.stoppedEpoch, id)
		}
	}
	for id := range s.roomKind {
		if _, ok := s.Rooms.Get(id); !ok {
			delete(s.roomKind, id)
			delete(s.instanceSpecs, id)
			delete(s.instanceHome, id)
			delete(s.cancels, id)
			delete(s.queueNotes, id)
		}
	}
}

func (s *Server) roomSummaries() []protocol.RoomSummary {
	infos := s.Rooms.List()
	out := make([]protocol.RoomSummary, 0, len(infos))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, info := range infos {
		if info.Private || info.State == gameserver.RoomEnded {
			continue
		}
		kind := protocol.RoomKindStandalone
		switch s.roomKind[info.ID] {
		case roomHub:
			kind = protocol.RoomKindHub
		case roomInstance:
			kind = protocol.RoomKindInstance
		}
		out = append(out, protocol.RoomSummary{
			RoomID:   info.ID,
			Tag:      info.Label["tag"],
			Members:  uint8(info.Members),
			Capacity: uint8(info.Capacity),
			Kind:     kind,
		})
	}
	return out
}

// autoRoomTagPrefix starts the join tag ensureRoomTag registers for rooms created without one, "room-<boot>-<id>" with the Server's boot nonce; the "room-" namespace is reserved for those tags.
const autoRoomTagPrefix = "room-"

// newBootTag returns a short nonce for this server lifetime: the start time in milliseconds, base 36 (8 characters), mixed with the process-wide server sequence so two Servers started in the same millisecond differ. It keeps "room-<boot>-<id>" within protocol.MaxRoomTagLen for any realistic room ID.
func newBootTag() string {
	return strconv.FormatUint(uint64(time.Now().UnixMilli())+serverSeq.Load(), 36)
}

// resolveAutoTagLocked returns tag, or "" (quick join) when tag is an automatic "room-<boot>-<id>" tag whose room no longer runs. Social transfers (a party invite, an LFG group, the trip back after a PvP match) name the destination by such a tag, and hub instances end as soon as they empty; recreating the tag would seat the player alone in a fresh standalone room instead of the open world. A tag from an earlier server lifetime (another boot nonce, or the old "room-<id>" form) never names a room of this one, even when the restarted server reused the room ID, so a client reconnecting after a redeploy lands in the open world instead of a stranger's room.
func (s *Server) resolveAutoTagLocked(tag string) string {
	rest, ok := strings.CutPrefix(tag, autoRoomTagPrefix)
	if !ok || rest == "" {
		return tag
	}
	boot, id, hasBoot := strings.Cut(rest, "-")
	if !hasBoot {
		if strings.Trim(rest, "0123456789") == "" {
			return ""
		}
		return tag
	}
	if boot == "" || id == "" || strings.Trim(id, "0123456789") != "" {
		return tag
	}
	if boot != s.bootTag {
		return ""
	}
	if id, tagged := s.tagged[tag]; tagged {
		if room, exists := s.Rooms.Get(id); exists && room.State() != gameserver.RoomEnded {
			return tag
		}
		delete(s.tagged, tag)
		delete(s.roomTag, id)
	}
	return ""
}

// ensureRoomTag returns the join tag of room roomID, registering "room-<id>" for rooms created without one.
func (s *Server) ensureRoomTag(roomID uint64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureRoomTagLocked(roomID)
}

// ensureRoomTagLocked is ensureRoomTag for callers holding s.mu.
func (s *Server) ensureRoomTagLocked(roomID uint64) string {
	if tag := s.roomTag[roomID]; tag != "" {
		return tag
	}
	tag := fmt.Sprintf("%s%s-%d", autoRoomTagPrefix, s.bootTag, roomID)
	if _, taken := s.tagged[tag]; taken {
		return ""
	}
	s.tagged[tag] = roomID
	s.roomTag[roomID] = tag
	return tag
}

func (s *Server) newMatch(room *gameserver.Room) *gameserver.Match {
	roomID := room.ID()
	epoch := room.Epoch()
	world, err := sim.NewWorld(roomID, s.cfg.TickRate)
	if err != nil {
		panic(fmt.Errorf("server: init room %d world: %w", roomID, err))
	}
	if s.cfg.Store != nil {
		world.SetStore(s.cfg.Store)
	}
	world.SetLiveOpsHub(s.Ops)
	if s.cfg.Now != nil {
		// One server clock drives every reset (daily, weekly, lockouts, events, seasons, affixes, mail expiry) as well as instance grace and seat holds.
		world.SetRoomClock(s.cfg.Now)
	}
	world.SetDayCycle(s.cfg.DayCycle)
	s.mu.Lock()
	kind := s.roomKind[roomID]
	spec := s.instanceSpecs[roomID]
	s.mu.Unlock()
	world.SetFillBots(s.cfg.FillBots)
	switch kind {
	case roomHub:
		world.SetRole(sim.RoleHub)
	case roomInstance:
		world.SetInstance(spec)
	default:
		world.SetStartInHub(s.cfg.StartInHub)
		if !s.cfg.StartInHub {
			// A dungeon-only room opens straight into its wing, so it runs the full route (trash packs, mini-boss, final boss) like an instance entered from the hub.
			world.StartWingRoute()
		}
	}

	live := &liveRoom{}
	live.beat.Store(time.Now().UnixNano())
	metricsEvery := uint64(max(1, s.cfg.TickRate))

	s.started.Add(1)
	if s.cfg.OnMatchStart != nil {
		s.cfg.OnMatchStart(roomID)
	}

	seated := make(map[netplay.PeerID]struct{})
	loading := make(map[netplay.PeerID]string) // claimed peers whose save is being loaded by a background job, with the character name
	active := make(map[netplay.PeerID]struct{}, s.cfg.RoomCapacity)
	snaps := newSnapshotSender()
	hadPlayers := false // an instance room ends once the party it was made for has left and InstanceGrace passed
	var emptySince time.Time
	// poisoned is set once a tick of this room panicked: the world's state can no longer be trusted, so it never steps again, its players were saved and are being moved to a fresh hub shard, and the room has ended.
	poisoned := false
	var profBuf []byte
	var fullSnap protocol.Snapshot
	var targets []netplay.PeerID

	var match *gameserver.Match
	// beginLoad reads peer's save on a gameserver job so neither the Host routing loop nor this room's tick waits on the store; the callback runs on this match goroutine before a later Update and seats the player with the loaded profile.
	beginLoad := func(m netplay.PeerID, prof peerProfile) {
		loading[m] = prof.name
		load := world.BeginProfileLoad(prof.name, prof.class)
		gameserver.Go(match, func(context.Context) (*sim.ProfileLoad, error) {
			l := load()
			return l, l.Err()
		}, func(l *sim.ProfileLoad, err error) {
			delete(loading, m)
			if l == nil {
				// The job never ran (match busy or stopping): only the mail claim needs undoing.
				world.AbandonProfileLoad(prof.name)
				s.sendRejectCode(m, protocol.JoinRejectServerFull, "进入世界失败：服务器繁忙，请稍后重试")
				s.Rooms.Leave(roomID, m)
				s.leaveWorld(m, roomID)
				return
			}
			if poisoned || !roomHasMember(room, m) {
				// The peer left (or switched rooms) while its save was loading, or this room's tick panicked meanwhile; nothing was seated or saved.
				world.AbandonProfileLoad(prof.name)
				s.leaveWorld(m, roomID)
				return
			}
			if err := world.AddLoadedPlayer(m, l, prof.gender, prof.appearance); err != nil {
				s.sendRejectCode(m, protocol.JoinRejectSaveUnreadable, "进入世界失败：角色存档读取失败或已损坏，已阻止登录以保护存档")
				s.Rooms.Leave(roomID, m)
				s.leaveWorld(m, roomID)
				return
			}
			if spot, ok := s.takeArrival(m, roomID); ok {
				world.PlaceArrival(m, spot.x, spot.z)
			}
			// Never seat anyone inside a dungeon portal: that would pull them into an instance on their first tick.
			world.SettleHubArrival(m)
			// HP, resources, cooldowns and buffs the character had in the room it came from (or before it disconnected).
			if c, ok := s.takeCarry(prof.name); ok {
				world.ApplyCarry(m, c)
			}
			seated[m] = struct{}{}
			s.markSeated(m, roomID)
			s.sendWelcome(m, roomID)
			s.sendMOTDOnce(m)
		})
	}

	// removeSeated takes peer out of the world (queuing its final save) and records what the next world needs: its carried combat state and, for a disconnect from an instance, its held seat.
	removeSeated := func(m netplay.PeerID) {
		world.EndSessionActions(m)
		name := ""
		if c, ok := world.CaptureCarry(m); ok {
			name = c.Name
			s.storeCarry(c)
		}
		world.RemovePlayer(m)
		delete(seated, m)
		s.noteWorldExit(m, name, roomID, kind)
		s.leaveWorld(m, roomID)
	}
	// onPanic secures and re-homes this room's players after a tick panicked; it runs on the match goroutine inside the recover.
	onPanic := func(v any, stack []byte) {
		poisoned = true
		s.roomPanics.Add(1)
		s.cfg.Logf("server: room %d (%s) tick panicked; saving %d players and moving them to a fresh hub shard: %v\n%s", roomID, roomKindName(kind), len(seated), v, stack)
		for m := range seated {
			s.evacuate(world, m)
			delete(seated, m)
			s.leaveWorld(m, roomID)
		}
		// Players whose save is still loading are released by their load callback, which sees poisoned.
		func() {
			defer func() { _ = recover() }()
			_ = world.FlushSaves()
		}()
		s.queueRehome(roomID, room.Members())
		room.End()
	}

	match = &gameserver.Match{
		Name: fmt.Sprintf("dungeon-%d", roomID),
		Rate: s.cfg.TickRate * max(1, s.cfg.SimSpeed),
		Update: func(time.Duration) {
			tickStart := time.Now()
			live.beat.Store(tickStart.UnixNano())
			if poisoned {
				return
			}
			defer func() {
				if v := recover(); v != nil {
					onPanic(v, debug.Stack())
					return
				}
				s.tickHist.record(time.Since(tickStart))
			}()
			if world.RoomTag() == "" {
				// Every room gets a joinable tag so party invites and LFG groups can send players here (quick-join rooms have none of their own).
				world.SetRoomTag(s.ensureRoomTag(roomID))
			}
			members := room.Members()
			clear(active)
			for _, m := range members {
				active[m] = struct{}{}
				if _, exists := seated[m]; !exists {
					if _, pending := loading[m]; pending {
						continue
					}
					prof, ok := s.claimWorldSeat(m, roomID)
					if !ok {
						// Not logged in, or another room's world has not yet removed this player and queued its save; retry next tick.
						continue
					}
					beginLoad(m, prof)
					continue
				}
				for {
					pkt, ok := room.Recv(m)
					if !ok {
						break
					}
					if len(pkt.Payload) == 0 {
						continue
					}
					switch pkt.Payload[0] {
					case protocol.MsgInput:
						if in, err := protocol.DecodeInput(pkt.Payload); err == nil {
							if in.SnapshotAck != 0 {
								snaps.ack(m, in.SnapshotAck)
							}
							if in.HasPrev {
								// The client echoes its previous input in this packet so one lost packet does not drop its step; apply it first, as if it had arrived on time.
								world.ApplyInput(m, in.Prev.Input())
							}
							world.ApplyInput(m, in)
						}
					case protocol.MsgCommand:
						if cmd, err := protocol.DecodeCommand(pkt.Payload); err == nil {
							world.ApplyCommand(m, cmd)
						}
					case protocol.MsgChat:
						if chat, err := protocol.DecodeChat(pkt.Payload); err == nil {
							if out, ok := world.HandleChat(m, chat); ok {
								s.logPlayerChat(out)
								s.routeChat(world, m, members, out)
							}
						}
					case protocol.MsgSnapshotAck:
						if tick, err := protocol.DecodeSnapshotAck(pkt.Payload); err == nil {
							snaps.ack(m, tick)
						}
					}
				}
			}
			for m := range seated {
				if _, ok := active[m]; !ok {
					removeSeated(m)
				}
			}
			for _, c := range s.takeCancels(roomID) {
				world.CancelTransfer(c.peers, c.reason)
			}
			for _, q := range s.takeQueueNotes(roomID) {
				world.NoteInstanceQueued(q.peers, q.notice)
			}
			if kind == roomInstance && world.InstancePending() {
				// A party member who disconnected or left after the move but before its save loaded here is no longer a room member; stop waiting for it instead of holding the run for the whole assembly timeout.
				if absent := s.absentInstanceMembers(spec.Members, members); len(absent) > 0 {
					world.DropExpected(absent...)
				}
			}

			if hook := s.cfg.BeforeStep; hook != nil {
				hook(roomID, world)
			}
			world.Step()
			stepDone := time.Now()
			room.Advance()
			// Idle players past the AFK policy's KickAfter: take them out of the room and the world, write their saves, then disconnect them with the AFK reason.
			for _, m := range world.StepAFK() {
				if _, ok := seated[m]; !ok {
					continue
				}
				s.Rooms.Leave(roomID, m)
				removeSeated(m)
				if err := world.FlushSaves(); err != nil {
					s.cfg.Logf("server: room %d: saving AFK player %d before disconnecting it: %v", roomID, m, err)
				}
				s.afkKicks.Add(1)
				s.sendRejectCode(m, protocol.JoinRejectAFK, sim.AFKKickReason)
				_ = s.Host.Transport.Kick(m, sim.AFKKickReason)
			}
			if world.Tick()%metricsEvery == 0 {
				world.PublishMetrics()
			}
			if ts := world.DrainTransfers(); len(ts) > 0 {
				s.queueTransfers(roomID, ts)
			}
			if kind == roomInstance {
				switch {
				case len(seated) > 0 || len(members) > 0 || len(loading) > 0:
					if len(seated) > 0 {
						hadPlayers = true
					}
					emptySince = time.Time{}
				case hadPlayers:
					// The party has left. Keep the run for InstanceGrace so a member who disconnected can come back to it (its seat is held, see noteWorldExit), then end the room instead of holding a room slot for EmptyTimeout.
					now := s.now()
					if emptySince.IsZero() {
						emptySince = now
					} else if now.Sub(emptySince) >= s.cfg.InstanceGrace {
						room.End()
						return
					}
				}
			}

			if updates := world.DrainProfileUpdates(); len(updates) > 0 {
				queued := s.instanceQueueViews(roomID)
				for peer, prof := range updates {
					if v, ok := queued[peer]; ok {
						// A party waiting for a free instance room carries its queue state on every update, so a client shows the reason and position until the move or a cancellation (an update without it) arrives.
						// It goes first: the block ends with the large paged social fields, and fields past protocol.MaxExtBytes are dropped.
						prof.Ext = append([]protocol.ExtField{{Tag: protocol.ExtTagInstanceQueue, Data: protocol.AppendInstanceQueue(nil, v)}}, prof.Ext...)
					}
					profBuf = protocol.EncodeProfileAppend(profBuf[:0], prof)
					if err := sendControl(s.Host.Transport, peer, profBuf); err == nil {
						s.bytesOut.Add(uint64(len(profBuf)))
					}
				}
			}
			// Whispers, guild chat and private command replies go to one peer each.
			for _, dc := range world.DrainDirectChats() {
				raw := protocol.EncodeChat(dc.Msg)
				if err := sendControl(s.Host.Transport, dc.Peer, raw); err == nil {
					s.bytesOut.Add(uint64(len(raw)))
				}
			}

			// Snapshots go only to peers the world has seated and welcomed; a member whose save is still loading has no Welcome yet.
			targets = targets[:0]
			for _, m := range members {
				if _, ok := seated[m]; ok {
					targets = append(targets, m)
				}
			}
			if len(targets) == 0 {
				return
			}
			world.FillSnapshot(&fullSnap)
			// Populated open worlds are filtered per observer by netplay.GridInterest (HubAOI) unless everyone is mutually visible, and every observer gets at most the protocol.MaxPlayers players nearest it; a hub shard also shows each player its own run settings.
			var preview func(netplay.PeerID) (uint8, uint8, uint8, bool)
			if kind == roomHub {
				preview = world.HubPreview
			}
			snaps.send(s, kind, &fullSnap, targets, preview)
			s.snapHist.record(time.Since(stepDone))
		},
		OnStop: func() {
			// OnStop runs on the match goroutine after its final tick and after the Runner delivered every pending load callback: remove every player still in this world so their name locks are not leaked, and write their saves before the room is gone.
			for m := range seated {
				removeSeated(m)
			}
			for m, name := range loading {
				// Only reached if the Runner dropped a load callback; undo the claim without saving.
				world.AbandonProfileLoad(name)
				delete(loading, m)
				s.leaveWorld(m, roomID)
			}
			// Failed writes stay in the save queue, which keeps retrying them and reports them through its stats and the final flush at server shutdown.
			_ = world.FlushSaves()
			world.ReleaseMetrics()
			s.mu.Lock()
			s.stoppedEpoch[roomID] = epoch
			if s.liveRooms[roomID] == live {
				delete(s.liveRooms, roomID)
			}
			s.mu.Unlock()
			s.stopped.Add(1)
			if s.cfg.OnMatchStop != nil {
				s.cfg.OnMatchStop(roomID)
			}
		},
	}
	live.match = match
	live.queueSaves = func() error {
		for peer := range seated {
			if !world.QueueProfileSave(peer) {
				return fmt.Errorf("missing profile for seated peer %d", peer)
			}
		}
		return nil
	}
	s.mu.Lock()
	s.liveRooms[roomID] = live
	s.mu.Unlock()
	return match
}

func sendControl(tr netplay.Transport, to netplay.PeerID, payload []byte) error {
	return tr.Send(to, netplay.ChannelReliableOrdered, payload)
}
