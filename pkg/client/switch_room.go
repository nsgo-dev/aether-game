package client

import "github.com/nsgo-dev/aether-game/pkg/protocol"

// SwitchRoom re-sends the Join handshake for room tag on the next Step, keeping the transport and character. The server moves the peer to that room (a Join with another room tag on the same connection seats it there) and answers with a new Welcome.
func (s *Session) SwitchRoom(tag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opts.Room = tag
	s.joinSent = false
	s.hasWelcome = false
	s.welcome = protocol.Welcome{}
	s.hasReject = false
	s.reject = protocol.JoinReject{}
	s.hasSnapshot = false
	s.worldProgressAt = s.now()
	s.clearRaws()
	s.pred.reset()
	s.interp.reset()
	// Snapshots the old room already sent are still in flight; drop them until the destination room's Welcome, since that room's ticks start over. Transferring reports this switch with a zero ZoneTransfer.
	s.transfer = protocol.ZoneTransfer{}
	s.moving = true
}

// Room reports the room tag the session joins (empty = quick join into any public room).
func (s *Session) Room() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opts.Room
}

// FollowRoomTransfer moves the session to the room named by the latest profile's pending transfer (a found PvP match, LFG group or accepted party invite) once per transfer Seq. It reports the transfer it followed.
func (s *Session) FollowRoomTransfer(lastSeq *uint32) (protocol.RoomTransferView, bool) {
	s.mu.Lock()
	t := (*protocol.RoomTransferView)(nil)
	if s.hasProfile && s.profile.Social != nil {
		t = s.profile.Social.Transfer
	}
	if t == nil || t.Tag == "" || t.Seq == *lastSeq || t.Tag == s.opts.Room {
		s.mu.Unlock()
		return protocol.RoomTransferView{}, false
	}
	*lastSeq = t.Seq
	view := *t
	s.mu.Unlock()
	s.SwitchRoom(view.Tag)
	return view, true
}
