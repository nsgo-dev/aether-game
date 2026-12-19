// Package client implements the transport-agnostic client session layer used by
// the NSGo 3D client and headless integration tests.
package client

import (
	"errors"
	"math"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Options configures how a Session identifies itself to the server upon joining.
type Options struct {
	Room       string
	Name       string
	Class      uint8
	Gender     uint8
	Appearance *protocol.Appearance
	AuthToken  string
	// Locale is the display locale ("zh-CN" or "en") announced on Join so server texts sent at login arrive in it; empty leaves the server default.
	Locale string
}

// Session drives Join handshake, per-tick Input transmission, Snapshot reception,
// and client-side render interpolation between the two most recent snapshots.
type Session struct {
	tr         netplay.Transport
	serverPeer netplay.PeerID
	opts       Options

	mu          sync.Mutex
	joinSent    bool
	welcome     protocol.Welcome
	hasWelcome  bool
	transfer    protocol.ZoneTransfer // latest server-driven room switch
	moving      bool                  // a room switch is in progress: waiting for the destination room's Welcome
	reject      protocol.JoinReject
	hasReject   bool
	ring        [2]protocol.Snapshot // the newest snapshot and the decode buffer for the next one
	curIdx      int
	freeIdx     int
	hasSnapshot bool
	profile     protocol.ProfileUpdate
	hasProfile  bool
	notices     []string
	chatLog     []protocol.ChatMessage
	chatVer     uint64
	rooms       []protocol.RoomSummary
	seq         uint32
	lastRecv    time.Time
	lastErr     error
	sendErrs    int
	// Snapshot delta bases: the MsgSnapshot encodings of the latest snapshots of the current room, by tick (see protocol.MsgSnapshotDelta).
	raws               [rawKeep]rawSnapshot
	rawNext            int
	deltaDec           protocol.DeltaDecoder
	ackOnInput         bool
	pendingSnapshotAck uint64
	lastInputAt        time.Time
	repeatInput        bool // the server accepts the previous input echoed in each MsgInput (ExtTagInputRepeatOnInput)
	lastInput          protocol.Input
	lastInputValid     bool
	worldProgressAt    time.Time
	// pred predicts the local player's position from the inputs the server has not acknowledged yet; interp buffers snapshot positions to draw everything else InterpolationDelay behind the server.
	pred   predictor
	interp interpBuffer
	// clock is the session's time source; tests replace it to simulate network latency deterministically.
	clock func() time.Time
	// serverOffset is the server clock minus the local clock, measured when the last Welcome carrying protocol.ExtTagServerTime arrived (hasServerTime).
	serverOffset  time.Duration
	hasServerTime bool
	// worldClock is the latest time of day and weather the server announced (Welcome or snapshot, protocol.ExtTagWorldClock), received at worldClockAt on the local clock (worldclock.go).
	worldClock    protocol.WorldClockView
	worldClockAt  time.Time
	hasWorldClock bool
	// explored and objectives are the world map state the server sends only when it changes (worldstate.go); every profile the session hands out carries the latest of both.
	explored      [protocol.ExploredMaskBytes]byte
	hasExplored   bool
	objectives    []byte
	hasObjectives bool
}

// ServerOffset returns the server clock minus the local clock, measured from the last Welcome's protocol.ExtTagServerTime; ok is false before such a Welcome (an older server), when the offset is 0.
func (s *Session) ServerOffset() (offset time.Duration, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.serverOffset, s.hasServerTime
}

// ServerNow is the local clock shifted by ServerOffset: the server's UTC clock as best known, which reset and expiry timers count against. Before a Welcome with the server time it is the local clock in UTC.
func (s *Session) ServerNow() time.Time {
	off, _ := s.ServerOffset()
	return s.now().Add(off).UTC()
}

func (s *Session) now() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

// tickDur is the room's simulation tick length; the caller holds s.mu.
func (s *Session) tickDur() time.Duration {
	if s.welcome.TickRate > 0 {
		return time.Second / time.Duration(s.welcome.TickRate)
	}
	return time.Second / 30
}

// reconcileOwn rebases the local player's prediction on snap, the newest snapshot, using the server's acknowledgement of this session's inputs. Without one (a server predating acknowledgements, or more players than one snapshot acknowledges) the player is drawn at its authoritative position. The caller holds s.mu.
func (s *Session) reconcileOwn(snap *protocol.Snapshot, now time.Time) {
	own := s.welcome.PeerID
	payload, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagInputAck)
	if !ok {
		s.pred.active = false
		return
	}
	ack, ok := protocol.InputAckFor(payload, uint32(own))
	if !ok {
		s.pred.active = false
		return
	}
	for i := range snap.Players {
		if snap.Players[i].PeerID == own {
			s.pred.observeReceipts(ack.Seq, snap.Tick-s.ring[s.curIdx].Tick)
			s.pred.reconcile(ack, snap.Players[i].X, snap.Players[i].Z, now)
			return
		}
	}
	s.pred.active = false
}

// rawKeep is how many snapshot encodings the session keeps as delta bases; it is twice the server's window, so a base the server may still use is always held.
const rawKeep = 16

type rawSnapshot struct {
	tick uint64
	buf  []byte
}

// keepRaw stores the encoding of the snapshot of tick as a delta base; the caller holds s.mu.
func (s *Session) keepRaw(tick uint64, raw []byte) {
	r := &s.raws[s.rawNext]
	r.tick = tick
	r.buf = append(r.buf[:0], raw...)
	s.rawNext = (s.rawNext + 1) % rawKeep
}

// rawBase returns the stored encoding a delta payload refers to, or nil; the caller holds s.mu.
func (s *Session) rawBase(delta []byte) []byte {
	tick, err := protocol.DeltaBaseTick(delta)
	if err != nil || tick == 0 {
		return nil
	}
	for i := range s.raws {
		if s.raws[i].tick == tick && len(s.raws[i].buf) > 0 {
			return s.raws[i].buf
		}
	}
	return nil
}

// clearRaws forgets every delta base (the room changed, so its ticks no longer apply); the caller holds s.mu.
func (s *Session) clearRaws() {
	s.pendingSnapshotAck = 0
	s.lastInputAt = time.Time{}
	s.lastInputValid = false
	for i := range s.raws {
		s.raws[i].tick = 0
		s.raws[i].buf = s.raws[i].buf[:0]
	}
}

// NewSession binds a client session to tr targeting serverPeer.
func NewSession(tr netplay.Transport, serverPeer netplay.PeerID, opts Options) *Session {
	return &Session{
		tr:         tr,
		serverPeer: serverPeer,
		opts:       opts,
		curIdx:     0,
		freeIdx:    1,
	}
}

// Poll drains inbound packets from the transport and updates welcome/snapshot state.
func (s *Session) Poll() {
	s.poll(false)
}

func (s *Session) poll(sendingInput bool) {
	now := s.now()
	for {
		pkt, ok := s.tr.Recv()
		if !ok {
			// Share a packet with the next input while the client is stepping. Flush separately for older servers and poll-only clients, including a final receipt when input stops.
			s.mu.Lock()
			var ackTick uint64
			if s.pendingSnapshotAck != 0 && (!s.ackOnInput || (!sendingInput && now.Sub(s.lastInputAt) >= 2*s.tickDur())) {
				ackTick, s.pendingSnapshotAck = s.pendingSnapshotAck, 0
			}
			s.mu.Unlock()
			if ackTick != 0 {
				_ = s.tr.Send(s.serverPeer, netplay.ChannelUnreliable, protocol.EncodeSnapshotAck(ackTick))
			}
			return
		}
		if len(pkt.Payload) == 0 {
			continue
		}
		s.mu.Lock()
		s.lastRecv = now
		s.lastErr = nil
		s.mu.Unlock()
		switch pkt.Payload[0] {
		case protocol.MsgWelcome:
			if w, err := protocol.DecodeWelcome(pkt.Payload); err == nil {
				s.mu.Lock()
				if w.RoomID != s.welcome.RoomID {
					s.clearRaws()
					s.interp.reset()
				}
				// A new seat starts a new input stream for the server: nothing sent before it will be acknowledged.
				s.pred.reset()
				s.lastInputValid = false
				s.welcome = w
				_, s.ackOnInput = protocol.ExtGet(w.Ext, protocol.ExtTagSnapshotAckOnInput)
				_, s.repeatInput = protocol.ExtGet(w.Ext, protocol.ExtTagInputRepeatOnInput)
				s.hasWelcome = true
				s.hasReject = false
				s.moving = false
				if ms, ok := protocol.WelcomeServerTime(w); ok {
					s.serverOffset = time.UnixMilli(ms).Sub(now)
					s.hasServerTime = true
				}
				s.noteWorldClock(w.Ext, now)
				s.mu.Unlock()
			}
		case protocol.MsgZoneTransfer:
			if zt, err := protocol.DecodeZoneTransfer(pkt.Payload); err == nil {
				s.mu.Lock()
				// The old room's world has let go of this character: drop its snapshots (the new room's ticks start over) and hold input until the destination room welcomes us.
				s.transfer = zt
				if zt.Tag != "" {
					// Room now names where the server moved us, so a reconnect rejoins this room rather than the one first logged in to.
					s.opts.Room = zt.Tag
				}
				s.moving = true
				s.hasWelcome = false
				s.hasSnapshot = false
				s.worldProgressAt = now
				s.clearRaws()
				s.pred.reset()
				s.interp.reset()
				s.mu.Unlock()
			}
		case protocol.MsgJoinReject:
			if rej, err := protocol.DecodeJoinReject(pkt.Payload); err == nil {
				s.mu.Lock()
				// A reject counts until the first snapshot: the server may still refuse the seat right after Welcome if the world cannot load the character. Stray rejects once playing are ignored.
				if !s.hasSnapshot {
					s.reject = rej
					s.hasReject = true
					s.hasWelcome = false
					s.welcome = protocol.Welcome{}
				}
				s.mu.Unlock()
			}
		case protocol.MsgSnapshot, protocol.MsgSnapshotDelta:
			s.mu.Lock()
			if s.moving {
				// In-flight snapshots of the room we just left.
				s.mu.Unlock()
				continue
			}
			payload := pkt.Payload
			if payload[0] == protocol.MsgSnapshotDelta {
				// A delta against a snapshot we acknowledged; one whose base we no longer hold is skipped, and the server falls back to a full snapshot once that base leaves its own window.
				base := s.rawBase(payload)
				if base == nil {
					s.mu.Unlock()
					continue
				}
				raw, err := s.deltaDec.Decode(payload, base)
				if err != nil {
					s.mu.Unlock()
					continue
				}
				payload = raw
			}
			dst := &s.ring[s.freeIdx]
			if err := protocol.DecodeSnapshotInto(payload, dst); err == nil {
				// A late snapshot of a previous room is dropped: its tick numbering is unrelated to the current room's.
				staleRoom := s.hasWelcome && s.welcome.RoomID != 0 && dst.RoomID != s.welcome.RoomID
				if !staleRoom {
					s.keepRaw(dst.Tick, payload)
					s.pendingSnapshotAck = max(s.pendingSnapshotAck, dst.Tick)
				}
				fresh := !staleRoom && (!s.hasSnapshot || dst.Tick > s.ring[s.curIdx].Tick)
				if fresh {
					s.interp.record(dst, now, s.tickDur())
					pending := s.pred.active && s.pred.n > 0
					previous := s.pred.ackSeq
					s.reconcileOwn(dst, now)
					// Older servers only send ticks. When input receipts are available, a live downlink alone cannot prove the server is receiving our moves.
					if !pending || !s.pred.active || newer(s.pred.ackSeq, previous) {
						s.worldProgressAt = now
					}
					s.noteWorldClock(dst.Ext, now)
				}
				switch {
				case staleRoom:
				case !s.hasSnapshot:
					s.curIdx, s.freeIdx = s.freeIdx, s.curIdx
					s.hasSnapshot = true
				case dst.Tick >= s.ring[s.curIdx].Tick:
					// Older snapshots are dropped; positions for interpolation live in s.interp.
					s.curIdx, s.freeIdx = s.freeIdx, s.curIdx
				}
			}
			s.mu.Unlock()
		case protocol.MsgProfile:
			if prof, err := protocol.DecodeProfile(pkt.Payload); err == nil {
				mergeQuestExt(&prof)
				s.mu.Lock()
				s.mergeWorldMapState(&prof)
				if prof.LastNotice != "" {
					s.notices = append(s.notices, prof.LastNotice)
					if len(s.notices) > 32 {
						s.notices = s.notices[len(s.notices)-32:]
					}
				}
				s.profile = prof
				s.hasProfile = true
				s.mu.Unlock()
			}
		case protocol.MsgChat:
			if msg, err := protocol.DecodeChat(pkt.Payload); err == nil {
				s.mu.Lock()
				s.chatLog = append(s.chatLog, msg)
				if len(s.chatLog) > 32 {
					s.chatLog = s.chatLog[len(s.chatLog)-32:]
				}
				s.chatVer++
				s.mu.Unlock()
			}
		case protocol.MsgRoomList:
			if list, err := protocol.DecodeRoomList(pkt.Payload); err == nil {
				s.mu.Lock()
				s.rooms = list
				s.mu.Unlock()
			}
		}
	}
}

// Step sends the initial Join handshake if needed, drains incoming packets and transmits one Input frame once seated in a room. When the server advertises ExtTagInputRepeatOnInput and the previous input carried movement or an action, that input is echoed inside the new frame so losing one unreliable packet does not drop its command.
func (s *Session) Step(in protocol.Input) error {
	s.poll(true)

	s.mu.Lock()
	if !s.joinSent {
		s.joinSent = true
		s.worldProgressAt = s.now()
		ap := protocol.DefaultAppearance(s.opts.Class)
		if s.opts.Appearance != nil {
			ap = s.opts.Appearance.Normalize()
		}
		joinPayload := protocol.EncodeJoin(protocol.Join{
			Room:       s.opts.Room,
			Name:       s.opts.Name,
			Class:      s.opts.Class,
			Gender:     s.opts.Gender % 2,
			Appearance: ap,
			AuthToken:  s.opts.AuthToken,
			// The protocol version handshake (and the locale) ride the Join's extension block.
			Ext: protocol.ClientJoinExt(s.opts.Locale),
		})
		s.mu.Unlock()
		err := s.tr.Send(s.serverPeer, netplay.ChannelReliableOrdered, joinPayload)
		s.recordSendErr(err)
		return err
	}
	if !s.hasWelcome {
		s.mu.Unlock()
		return nil
	}
	s.seq++
	in.Seq = s.seq
	in.SnapshotAck, s.pendingSnapshotAck = s.pendingSnapshotAck, 0
	s.lastInputAt = s.now()
	if s.hasSnapshot && !s.moving {
		s.pred.push(in.Seq, in.MoveX, in.MoveZ, float32(s.tickDur().Seconds()), s.lastInputAt)
	}
	payload := protocol.EncodeInput(in)
	if s.repeatInput && s.lastInputValid && inputWorthRepeating(s.lastInput) {
		payload = protocol.EncodeInputRepeat(in, s.lastInput)
	}
	s.lastInput = in
	s.lastInputValid = true
	s.mu.Unlock()

	err := s.tr.Send(s.serverPeer, netplay.ChannelUnreliable, payload)
	s.recordSendErr(err)
	return err
}

// inputWorthRepeating reports whether an input carries movement or an action whose loss would drop a step or a press.
func inputWorthRepeating(in protocol.Input) bool {
	return in.MoveX != 0 || in.MoveZ != 0 || in.Yaw != 0 || in.TargetID != 0 || in.AllyTarget != 0 || in.CastSlot != 0 || in.Flags != 0
}

func (s *Session) recordSendErr(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	s.lastErr = err
	s.sendErrs++
	s.mu.Unlock()
}

// WorldStalled reports a join or transfer missing its first snapshot, or a seated player no longer receiving fresh world updates. Chat and duplicate packets do not extend either deadline.
func (s *Session) WorldStalled(now time.Time, joinTimeout, playTimeout time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	limit := joinTimeout
	if s.hasSnapshot {
		limit = playTimeout
	}
	return !s.worldProgressAt.IsZero() && now.Sub(s.worldProgressAt) > limit
}

// LastRecvTime reports the timestamp of the most recent inbound packet received from the server.
func (s *Session) LastRecvTime() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastRecv
}

// LastError returns the most recent transport Send error observed by this Session.
func (s *Session) LastError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

// Welcome returns the server's Welcome parameters once joined.
func (s *Session) Welcome() (protocol.Welcome, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.welcome, s.hasWelcome
}

// JoinRejected reports the server's MsgJoinReject for the pending Join, if one arrived before any Welcome.
func (s *Session) JoinRejected() (protocol.JoinReject, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reject, s.hasReject
}

// HasSnapshot reports whether at least one authoritative Snapshot has been received on this Session.
func (s *Session) HasSnapshot() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hasSnapshot
}

// RetryJoin clears a received rejection so the next Step re-sends the Join handshake on the same transport. It is a no-op once seated (Welcome received and not rejected).
func (s *Session) RetryJoin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasWelcome || s.hasSnapshot {
		return
	}
	s.joinSent = false
	s.hasReject = false
	s.reject = protocol.JoinReject{}
}

// Snapshot returns a safe copy of the most recent authoritative room Snapshot.
func (s *Session) Snapshot() (protocol.Snapshot, bool) {
	var out protocol.Snapshot
	ok := s.SnapshotInto(&out)
	return out, ok
}

// SnapshotInto copies the most recent authoritative room Snapshot into dst,
// reusing dst's slice backing arrays with zero steady-state heap allocations.
func (s *Session) SnapshotInto(dst *protocol.Snapshot) bool {
	if dst == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasSnapshot {
		return false
	}
	protocol.CloneSnapshotInto(dst, &s.ring[s.curIdx])
	return true
}

// ChatVersion returns a monotonic counter incremented on each received chat message.
func (s *Session) ChatVersion() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chatVer
}

// DrainNotices delivers the last 32 pending profile notices once in arrival order. Poll can advance through several profiles before a frame is drawn.
func (s *Session) DrainNotices() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.notices
	s.notices = nil
	return out
}

// Profile returns the most recent authoritative character ProfileUpdate.
func (s *Session) Profile() (protocol.ProfileUpdate, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profile, s.hasProfile
}

// SendCommand transmits a reliable low-frequency command (equip, enter dungeon, return hub, craft).
func (s *Session) SendCommand(cmd protocol.Command) error {
	s.mu.Lock()
	ready := s.hasWelcome
	s.mu.Unlock()
	if !ready {
		return nil
	}
	err := s.tr.Send(s.serverPeer, netplay.ChannelReliableOrdered, protocol.EncodeCommand(cmd))
	s.recordSendErr(err)
	return err
}

// SendChat sends a room-scoped party chat message or slash command (e.g. "/roll").
func (s *Session) SendChat(text string) error {
	s.mu.Lock()
	ready := s.hasWelcome
	s.mu.Unlock()
	if !ready || text == "" {
		return nil
	}
	return s.tr.Send(s.serverPeer, netplay.ChannelReliableOrdered, protocol.EncodeChat(protocol.ChatMessage{Text: text}))
}

// SendChannelChat sends text on a chat channel (protocol.ChatChannel*); target names the recipient of a whisper.
func (s *Session) SendChannelChat(channel uint8, target, text string) error {
	s.mu.Lock()
	ready := s.hasWelcome
	s.mu.Unlock()
	if !ready || text == "" {
		return nil
	}
	return s.tr.Send(s.serverPeer, netplay.ChannelReliableOrdered, protocol.EncodeChat(protocol.ChatMessage{Text: text, Channel: channel, Target: target}))
}

// Transferring reports whether the server is moving this session to another room (a dungeon instance or a hub shard), with the announced destination. It turns false once the destination room's Welcome arrives.
func (s *Session) Transferring() (protocol.ZoneTransfer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.transfer, s.moving
}

// RequestRoomList asks the server for a fresh list of open rooms.
func (s *Session) RequestRoomList() error {
	return s.tr.Send(s.serverPeer, netplay.ChannelReliableOrdered, protocol.EncodeRoomList(nil))
}

// ErrRoomListTimeout is returned by ProbeRoomList when the server does not answer in time.
var ErrRoomListTimeout = errors.New("client: room list request timed out")

// ProbeRoomList asks the server behind tr for its open rooms without joining and returns them with the measured request round-trip time. It consumes every packet tr receives meanwhile, so use a transport dedicated to the probe.
func ProbeRoomList(tr netplay.Transport, serverPeer netplay.PeerID, timeout time.Duration) ([]protocol.RoomSummary, time.Duration, error) {
	start := time.Now()
	if err := tr.Send(serverPeer, netplay.ChannelReliableOrdered, protocol.EncodeRoomList(nil)); err != nil {
		return nil, 0, err
	}
	deadline := start.Add(timeout)
	for time.Now().Before(deadline) {
		for {
			pkt, ok := tr.Recv()
			if !ok {
				break
			}
			if len(pkt.Payload) == 0 || pkt.Payload[0] != protocol.MsgRoomList {
				continue
			}
			list, err := protocol.DecodeRoomList(pkt.Payload)
			if err != nil {
				return nil, 0, err
			}
			return list, time.Since(start), nil
		}
		time.Sleep(2 * time.Millisecond)
	}
	return nil, 0, ErrRoomListTimeout
}

// Rooms returns the most recently received room browser list.
func (s *Session) Rooms() []protocol.RoomSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rooms) == 0 {
		return nil
	}
	out := make([]protocol.RoomSummary, len(s.rooms))
	copy(out, s.rooms)
	return out
}

// ChatLog returns a copy of the most recent room chat messages (up to 32).
func (s *Session) ChatLog() []protocol.ChatMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.chatLog) == 0 {
		return nil
	}
	out := make([]protocol.ChatMessage, len(s.chatLog))
	copy(out, s.chatLog)
	return out
}

// InterpolatedSnapshot returns a copy of the latest snapshot for rendering at now: the boss, other players and monsters are blended between the buffered snapshots around InterpolationDelay behind the estimated server time, and the local player is drawn at its predicted position (see InterpolatedSnapshotInto).
func (s *Session) InterpolatedSnapshot(now time.Time) (protocol.Snapshot, bool) {
	var out protocol.Snapshot
	ok := s.InterpolatedSnapshotInto(&out, now)
	return out, ok
}

// InterpolatedSnapshotInto fills dst with a render copy of the latest snapshot, reusing dst's slice backing arrays for zero steady-state allocations on 60 Hz render frames.
//
// Remote entities are interpolated InterpolationDelay behind the server using buffered snapshots. The local player projects recent unacknowledged moves for at most maxPredictionLead and blends out corrections over about 100 ms. Servers without input receipts use interpolation for every player.
func (s *Session) InterpolatedSnapshotInto(dst *protocol.Snapshot, now time.Time) bool {
	if dst == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasSnapshot {
		return false
	}
	protocol.CloneSnapshotInto(dst, &s.ring[s.curIdx])
	own := s.welcome.PeerID
	predicting := s.pred.active
	if a, b, alpha, ok := s.interp.bracket(now, s.tickDur()); ok {
		if a.boss.id == dst.Boss.EntityID && b.boss.id == dst.Boss.EntityID {
			dst.Boss.X = lerpF32(a.boss.x, b.boss.x, alpha)
			dst.Boss.Y = lerpF32(a.boss.y, b.boss.y, alpha)
			dst.Boss.Z = lerpF32(a.boss.z, b.boss.z, alpha)
			dst.Boss.Yaw = lerpAngle(a.boss.yaw, b.boss.yaw, alpha)
		}
		for i := range dst.Players {
			pl := &dst.Players[i]
			if predicting && pl.PeerID == own {
				continue
			}
			if p, ok := blend(a.players, b.players, uint32(pl.PeerID), alpha); ok {
				pl.X, pl.Y, pl.Z, pl.Yaw = p.x, p.y, p.z, p.yaw
			}
		}
		for i := range dst.Adds {
			ad := &dst.Adds[i]
			if p, ok := blend(a.adds, b.adds, ad.EntityID, alpha); ok {
				ad.X, ad.Y, ad.Z, ad.Yaw = p.x, p.y, p.z, p.yaw
			}
		}
	}
	if predicting {
		// The local player is drawn where its own inputs put it now, not where the newest snapshot (one round trip old) or the interpolation buffer (older still) has it; its height stays authoritative.
		for i := range dst.Players {
			pl := &dst.Players[i]
			if pl.PeerID != own {
				continue
			}
			pl.X, pl.Z = s.pred.display(now)
			if yaw, ok := s.pred.yaw(); ok {
				pl.Yaw = yaw
			}
			break
		}
	}
	return true
}

// PeerID returns the server-assigned PeerID (or 0 before Welcome).
func (s *Session) PeerID() netplay.PeerID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.welcome.PeerID
}

// RoomID returns the assigned room ID (or 0 before Welcome).
func (s *Session) RoomID() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.welcome.RoomID
}

// Close closes the underlying transport.
func (s *Session) Close() error { return s.tr.Close() }

func lerpF32(a, b, t float32) float32 {
	return a + (b-a)*t
}

func lerpAngle(a, b, t float32) float32 {
	diff := b - a
	for diff > math.Pi {
		diff -= 2 * math.Pi
	}
	for diff < -math.Pi {
		diff += 2 * math.Pi
	}
	return a + diff*t
}
