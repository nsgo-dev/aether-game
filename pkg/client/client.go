// Package client implements the transport-agnostic client session layer used by
// the NSGo 3D client and headless integration tests.
package client

import (
	"errors"
	"math"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// Options configures how a Session identifies itself to the server upon joining.
type Options struct {
	Room       string
	Name       string
	Class      uint8
	Gender     uint8
	Appearance *protocol.Appearance
	AuthToken  string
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
	ring        [3]protocol.Snapshot
	curIdx      int
	prevIdx     int
	freeIdx     int
	hasPrev     bool
	hasSnapshot bool
	prevTime    time.Time
	currTime    time.Time
	profile     protocol.ProfileUpdate
	hasProfile  bool
	chatLog     []protocol.ChatMessage
	chatVer     uint64
	rooms       []protocol.RoomSummary
	seq         uint32
	lastRecv    time.Time
	lastErr     error
	sendErrs    int
	// Snapshot delta bases: the MsgSnapshot encodings of the latest snapshots of the current room, by tick (see protocol.MsgSnapshotDelta).
	raws     [rawKeep]rawSnapshot
	rawNext  int
	deltaDec protocol.DeltaDecoder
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
		prevIdx:    1,
		freeIdx:    2,
	}
}

// Poll drains inbound packets from the transport and updates welcome/snapshot state.
func (s *Session) Poll() {
	now := time.Now()
	for {
		pkt, ok := s.tr.Recv()
		if !ok {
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
				}
				s.welcome = w
				s.hasWelcome = true
				s.hasReject = false
				s.moving = false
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
				s.hasPrev = false
				s.clearRaws()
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
			var ackTick uint64
			dst := &s.ring[s.freeIdx]
			if err := protocol.DecodeSnapshotInto(payload, dst); err == nil {
				// A late snapshot of a previous room is dropped: its tick numbering is unrelated to the current room's.
				staleRoom := s.hasWelcome && s.welcome.RoomID != 0 && dst.RoomID != s.welcome.RoomID
				if !staleRoom {
					s.keepRaw(dst.Tick, payload)
					ackTick = dst.Tick
				}
				switch {
				case staleRoom:
				case !s.hasSnapshot:
					s.curIdx, s.freeIdx = s.freeIdx, s.curIdx
					s.currTime = now
					s.hasSnapshot = true
				case dst.Tick > s.ring[s.curIdx].Tick:
					oldPrev := s.prevIdx
					s.prevIdx = s.curIdx
					s.curIdx = s.freeIdx
					s.freeIdx = oldPrev
					s.prevTime = s.currTime
					s.currTime = now
					s.hasPrev = true
				case dst.Tick == s.ring[s.curIdx].Tick:
					s.curIdx, s.freeIdx = s.freeIdx, s.curIdx
					s.currTime = now
				}
			}
			s.mu.Unlock()
			if ackTick != 0 {
				// The acknowledgement lets the server send the following snapshots as deltas against this one; servers that predate deltas ignore it.
				_ = s.tr.Send(s.serverPeer, netplay.ChannelUnreliable, protocol.EncodeSnapshotAck(ackTick))
			}
		case protocol.MsgProfile:
			if prof, err := protocol.DecodeProfile(pkt.Payload); err == nil {
				mergeQuestExt(&prof)
				s.mu.Lock()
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

// Step sends the initial Join handshake if needed, drains incoming packets, and
// transmits one Input frame once seated in a room.
func (s *Session) Step(in protocol.Input) error {
	s.Poll()

	s.mu.Lock()
	if !s.joinSent {
		s.joinSent = true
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
	s.mu.Unlock()

	payload := protocol.EncodeInput(in)
	err := s.tr.Send(s.serverPeer, netplay.ChannelUnreliable, payload)
	s.recordSendErr(err)
	return err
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

// InterpolatedSnapshot returns a copy of the latest snapshot with Boss and
// Player positions/rotations smoothly blended between the previous and current
// authoritative snapshots for jitter-free high-refresh rendering.
func (s *Session) InterpolatedSnapshot(now time.Time) (protocol.Snapshot, bool) {
	var out protocol.Snapshot
	ok := s.InterpolatedSnapshotInto(&out, now)
	return out, ok
}

// InterpolatedSnapshotInto fills dst with an interpolated copy of the latest
// snapshot, reusing dst's slice backing arrays for zero steady-state allocations
// on 60Hz render frames.
func (s *Session) InterpolatedSnapshotInto(dst *protocol.Snapshot, now time.Time) bool {
	if dst == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasSnapshot {
		return false
	}
	cur := &s.ring[s.curIdx]
	protocol.CloneSnapshotInto(dst, cur)
	if !s.hasPrev {
		return true
	}
	prev := &s.ring[s.prevIdx]

	tickDur := time.Second / 30
	if s.welcome.TickRate > 0 {
		tickDur = time.Second / time.Duration(s.welcome.TickRate)
	}
	span := s.currTime.Sub(s.prevTime)
	if span <= 0 || span > 250*time.Millisecond {
		span = tickDur
	}
	alpha := float32(now.Sub(s.currTime).Seconds() / span.Seconds())
	if alpha < 0 {
		alpha = 0
	}
	if alpha > 1 {
		alpha = 1
	}

	dst.Boss.X = lerpF32(prev.Boss.X, cur.Boss.X, alpha)
	dst.Boss.Y = lerpF32(prev.Boss.Y, cur.Boss.Y, alpha)
	dst.Boss.Z = lerpF32(prev.Boss.Z, cur.Boss.Z, alpha)
	dst.Boss.Yaw = lerpAngle(prev.Boss.Yaw, cur.Boss.Yaw, alpha)

	// Players are sorted by ascending PeerID; use an O(N) two-pointer scan with
	// linear fallback if an unsorted snapshot ever arrives.
	players := dst.Players
	prevPlayers := prev.Players
	pj := 0
	for i := range players {
		pid := players[i].PeerID
		for pj < len(prevPlayers) && prevPlayers[pj].PeerID < pid {
			pj++
		}
		if pj < len(prevPlayers) && prevPlayers[pj].PeerID == pid {
			pp := &prevPlayers[pj]
			players[i].X = lerpF32(pp.X, players[i].X, alpha)
			players[i].Y = lerpF32(pp.Y, players[i].Y, alpha)
			players[i].Z = lerpF32(pp.Z, players[i].Z, alpha)
			players[i].Yaw = lerpAngle(pp.Yaw, players[i].Yaw, alpha)
			pj++
			continue
		}
		for j := range prevPlayers {
			if prevPlayers[j].PeerID == pid {
				pp := &prevPlayers[j]
				players[i].X = lerpF32(pp.X, players[i].X, alpha)
				players[i].Y = lerpF32(pp.Y, players[i].Y, alpha)
				players[i].Z = lerpF32(pp.Z, players[i].Z, alpha)
				players[i].Yaw = lerpAngle(pp.Yaw, players[i].Yaw, alpha)
				break
			}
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
