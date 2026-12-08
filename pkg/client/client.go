// Package client implements the transport-agnostic client session layer used by
// the NSGo 3D client and headless integration tests.
package client

import (
	"errors"
	"sync"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// Options configures how a Session identifies itself to the server upon joining.
type Options struct {
	Room  string
	Name  string
	Class uint8
}

// Session drives Join handshake, per-tick Input transmission, and Snapshot reception.
type Session struct {
	tr         netplay.Transport
	serverPeer netplay.PeerID
	opts       Options

	mu          sync.Mutex
	joinSent    bool
	welcome     protocol.Welcome
	hasWelcome  bool
	snapshot    protocol.Snapshot
	hasSnapshot bool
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
					s.snapshot = snap
					s.hasSnapshot = true
				}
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
		joinPayload := protocol.EncodeJoin(protocol.Join{
			Room:  s.opts.Room,
			Name:  s.opts.Name,
			Class: s.opts.Class,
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
