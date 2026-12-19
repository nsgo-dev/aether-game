package server

import (
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// LoopbackTransport adapts an in-memory netplay.LoopbackHub endpoint into a
// gameserver.Transport so the exact same authoritative Server runs in-process
// for single-player / local dev and over WebSocket/UDP in production.
type LoopbackTransport struct {
	hub      *netplay.LoopbackHub
	server   *netplay.LoopbackTransport
	mu       sync.Mutex
	events   []netplay.PeerEvent
	kicked   map[netplay.PeerID]string
	clients  map[netplay.PeerID]*netplay.LoopbackTransport
	nextPeer netplay.PeerID
}

// NewLoopbackTransport creates an in-memory hub and server transport.
// The server holds PeerID 1; clients added via Dial receive IDs starting at 2.
func NewLoopbackTransport(cfg netplay.LoopbackConfig) *LoopbackTransport {
	hub := netplay.NewLoopbackHub(cfg)
	srv := hub.AddPeer(1)
	return &LoopbackTransport{
		hub:      hub,
		server:   srv,
		kicked:   make(map[netplay.PeerID]string),
		clients:  make(map[netplay.PeerID]*netplay.LoopbackTransport),
		nextPeer: 2,
	}
}

// Hub returns the underlying LoopbackHub for deterministic latency simulation in tests.
func (l *LoopbackTransport) Hub() *netplay.LoopbackHub { return l.hub }

// Dial adds a new in-process client peer and queues a PeerJoined event for Host.
func (l *LoopbackTransport) Dial() *netplay.LoopbackTransport {
	l.mu.Lock()
	defer l.mu.Unlock()
	id := l.nextPeer
	l.nextPeer++
	tr := l.hub.AddPeer(id)
	l.clients[id] = tr
	l.events = append(l.events, netplay.PeerEvent{Kind: netplay.PeerJoined, Peer: id})
	return tr
}

// Disconnect removes a client peer and queues a PeerLeft event for Host.
func (l *LoopbackTransport) Disconnect(peer netplay.PeerID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.clients[peer]; !ok {
		return
	}
	delete(l.clients, peer)
	l.hub.RemovePeer(peer)
	l.events = append(l.events, netplay.PeerEvent{Kind: netplay.PeerLeft, Peer: peer})
}

// Send implements netplay.Transport.
func (l *LoopbackTransport) Send(to netplay.PeerID, ch netplay.Channel, payload []byte) error {
	return l.server.Send(to, ch, payload)
}

// Recv implements netplay.Transport.
func (l *LoopbackTransport) Recv() (netplay.Packet, bool) { return l.server.Recv() }

// LocalID implements netplay.Transport.
func (l *LoopbackTransport) LocalID() netplay.PeerID { return l.server.LocalID() }

// Peers implements netplay.Transport.
func (l *LoopbackTransport) Peers() []netplay.PeerID {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]netplay.PeerID, 0, len(l.clients))
	for id := range l.clients {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// Close implements netplay.Transport.
func (l *LoopbackTransport) Close() error { return l.server.Close() }

// NextEvent implements gameserver.Transport.
func (l *LoopbackTransport) NextEvent() (netplay.PeerEvent, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.events) == 0 {
		return netplay.PeerEvent{}, false
	}
	ev := l.events[0]
	l.events = l.events[1:]
	return ev, true
}

// Kick implements gameserver.Transport.
func (l *LoopbackTransport) Kick(peer netplay.PeerID, reason string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kicked[peer] = reason
	if _, ok := l.clients[peer]; !ok {
		return netplay.ErrUnknownPeer
	}
	delete(l.clients, peer)
	l.hub.RemovePeer(peer)
	l.events = append(l.events, netplay.PeerEvent{Kind: netplay.PeerLeft, Peer: peer, Reason: reason})
	return nil
}

var _ gameserver.Transport = (*LoopbackTransport)(nil)
