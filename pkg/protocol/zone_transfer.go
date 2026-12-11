package protocol

import (
	"encoding/binary"
	"fmt"
)

// MsgZoneTransfer tells a client the server moved it to another room (a hub shard or a per-party dungeon instance). The client drops the old room's snapshots, shows a loading screen, and waits for the new room's MsgWelcome before sending input again.
const MsgZoneTransfer byte = 21

// Chat channels carried in ChatMessage.Channel.
const (
	// ChatChannelSay reaches everyone in the sender's room (the hub shard or the dungeon instance).
	ChatChannelSay uint8 = 0
	// ChatChannelParty reaches the sender's party members in any room on the server.
	ChatChannelParty uint8 = 1
	// ChatChannelWorld reaches every player online on the server, in hub shards and instances alike.
	ChatChannelWorld uint8 = 2
	// ChatChannelWhisper reaches one named player in any room on the server.
	ChatChannelWhisper uint8 = 3
	// ChatChannelCount is the number of defined chat channels; decoders reject anything at or above it.
	ChatChannelCount uint8 = 4
)

// Zone transfer kinds carried in ZoneTransfer.Kind.
const (
	// ZoneTransferToInstance moves the party from a hub shard into its own dungeon or raid instance.
	ZoneTransferToInstance uint8 = 1
	// ZoneTransferToHub moves players out of an instance (or between shards) into a hub shard.
	ZoneTransferToHub uint8 = 2
)

// ZoneTransfer announces a server-driven room switch.
type ZoneTransfer struct {
	Kind       uint8
	RoomID     uint64 // destination room
	Wing       uint8  // encounter wing for ZoneTransferToInstance
	Difficulty uint8  // difficulty for ZoneTransferToInstance
	// Tag is the destination room's join tag, so a client that reconnects rejoins the room it was moved to. It is an optional trailer (at most MaxRoomLen bytes), sent only when non-empty.
	Tag string
}

// EncodeZoneTransfer serializes a MsgZoneTransfer packet.
func EncodeZoneTransfer(m ZoneTransfer) []byte {
	tag := clampStr(m.Tag, MaxRoomLen)
	buf := make([]byte, 0, 13+len(tag))
	buf = append(buf, MsgZoneTransfer, m.Kind)
	buf = binary.LittleEndian.AppendUint64(buf, m.RoomID)
	buf = append(buf, m.Wing, m.Difficulty)
	if tag != "" {
		buf = appendString(buf, tag)
	}
	return buf
}

// DecodeZoneTransfer parses a MsgZoneTransfer packet.
func DecodeZoneTransfer(b []byte) (ZoneTransfer, error) {
	if len(b) < 12 {
		return ZoneTransfer{}, ErrTruncated
	}
	if b[0] != MsgZoneTransfer {
		return ZoneTransfer{}, fmt.Errorf("%w: got %d want %d", ErrBadMessage, b[0], MsgZoneTransfer)
	}
	r := reader{b: b[1:]}
	var m ZoneTransfer
	var err error
	if m.Kind, err = r.readU8(); err != nil {
		return ZoneTransfer{}, err
	}
	if m.Kind != ZoneTransferToInstance && m.Kind != ZoneTransferToHub {
		return ZoneTransfer{}, fmt.Errorf("%w: zone transfer kind %d", ErrBadMessage, m.Kind)
	}
	if m.RoomID, err = r.readU64(); err != nil {
		return ZoneTransfer{}, err
	}
	if m.Wing, err = r.readU8(); err != nil {
		return ZoneTransfer{}, err
	}
	if m.Difficulty, err = r.readU8(); err != nil {
		return ZoneTransfer{}, err
	}
	if r.remaining() > 0 {
		if m.Tag, err = r.readString(MaxRoomLen); err != nil {
			return ZoneTransfer{}, err
		}
	}
	return m, nil
}
