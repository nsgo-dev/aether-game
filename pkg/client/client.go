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
	prevSnap    protocol.Snapshot
	hasPrev     bool
	snapshot    protocol.Snapshot
	hasSnapshot bool
	prevTime    time.Time
	currTime    time.Time
	profile     protocol.ProfileUpdate
	hasProfile  bool
	chatLog     []protocol.ChatMessage
	rooms       []protocol.RoomSummary
	seq         uint32
}

// NewSession binds a client session to tr targeting serverPeer.
func NewSession(tr netplay.Transport, serverPeer netplay.PeerID, opts Options) *Session {
	return &Session{
		tr:         tr,
		serverPeer: serverPeer,
		opts:       opts,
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
		switch pkt.Payload[0] {
		case protocol.MsgWelcome:
			if w, err := protocol.DecodeWelcome(pkt.Payload); err == nil {
				s.mu.Lock()
				s.welcome = w
				s.hasWelcome = true
				s.mu.Unlock()
			}
		case protocol.MsgSnapshot:
			if snap, err := protocol.DecodeSnapshot(pkt.Payload); err == nil {
				s.mu.Lock()
				if !s.hasSnapshot || snap.Tick >= s.snapshot.Tick {
					if s.hasSnapshot && snap.Tick > s.snapshot.Tick {
						s.prevSnap = s.snapshot
						s.prevTime = s.currTime
						s.hasPrev = true
					}
					s.snapshot = snap
					s.currTime = now
					s.hasSnapshot = true
				}
				s.mu.Unlock()
			}
		case protocol.MsgProfile:
			if prof, err := protocol.DecodeProfile(pkt.Payload); err == nil {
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
		})
		s.mu.Unlock()
		return sendReliableOrFallback(s.tr, s.serverPeer, joinPayload)
	}
	if !s.hasWelcome {
		s.mu.Unlock()
		return nil
	}
	s.seq++
	in.Seq = s.seq
	s.mu.Unlock()

	payload := protocol.EncodeInput(in)
	return s.tr.Send(s.serverPeer, netplay.ChannelUnreliable, payload)
}

// Welcome returns the server's Welcome parameters once joined.
func (s *Session) Welcome() (protocol.Welcome, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.welcome, s.hasWelcome
}

// Snapshot returns the most recent authoritative room Snapshot.
func (s *Session) Snapshot() (protocol.Snapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot, s.hasSnapshot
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
	return sendReliableOrFallback(s.tr, s.serverPeer, protocol.EncodeCommand(cmd))
}

// SendChat sends a room-scoped party chat message or slash command (e.g. "/roll").
func (s *Session) SendChat(text string) error {
	s.mu.Lock()
	ready := s.hasWelcome
	s.mu.Unlock()
	if !ready || text == "" {
		return nil
	}
	return sendReliableOrFallback(s.tr, s.serverPeer, protocol.EncodeChat(protocol.ChatMessage{Text: text}))
}

// RequestRoomList asks the server for a fresh list of open rooms.
func (s *Session) RequestRoomList() error {
	return sendReliableOrFallback(s.tr, s.serverPeer, protocol.EncodeRoomList(nil))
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasSnapshot {
		return protocol.Snapshot{}, false
	}
	out := s.snapshot
	if !s.hasPrev {
		return out, true
	}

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

	out.Boss.X = lerpF32(s.prevSnap.Boss.X, s.snapshot.Boss.X, alpha)
	out.Boss.Y = lerpF32(s.prevSnap.Boss.Y, s.snapshot.Boss.Y, alpha)
	out.Boss.Z = lerpF32(s.prevSnap.Boss.Z, s.snapshot.Boss.Z, alpha)
	out.Boss.Yaw = lerpAngle(s.prevSnap.Boss.Yaw, s.snapshot.Boss.Yaw, alpha)

	prevByPeer := make(map[netplay.PeerID]protocol.PlayerSnapshot, len(s.prevSnap.Players))
	for _, pp := range s.prevSnap.Players {
		prevByPeer[pp.PeerID] = pp
	}
	players := make([]protocol.PlayerSnapshot, len(s.snapshot.Players))
	copy(players, s.snapshot.Players)
	for i := range players {
		if prev, ok := prevByPeer[players[i].PeerID]; ok {
			players[i].X = lerpF32(prev.X, players[i].X, alpha)
			players[i].Y = lerpF32(prev.Y, players[i].Y, alpha)
			players[i].Z = lerpF32(prev.Z, players[i].Z, alpha)
			players[i].Yaw = lerpAngle(prev.Yaw, players[i].Yaw, alpha)
		}
	}
	out.Players = players
	return out, true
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

func sendReliableOrFallback(tr netplay.Transport, to netplay.PeerID, payload []byte) error {
	err := tr.Send(to, netplay.ChannelReliableOrdered, payload)
	if errors.Is(err, netplay.ErrUnsupportedChannel) {
		return tr.Send(to, netplay.ChannelUnreliable, payload)
	}
	return err
}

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
