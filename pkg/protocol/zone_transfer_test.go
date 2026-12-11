package protocol_test

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestZoneTransferRoundTrip(t *testing.T) {
	for _, want := range []protocol.ZoneTransfer{
		{Kind: protocol.ZoneTransferToInstance, RoomID: 1<<40 + 7, Wing: 4, Difficulty: 3},
		{Kind: protocol.ZoneTransferToHub, RoomID: 2},
	} {
		raw := protocol.EncodeZoneTransfer(want)
		if raw[0] != protocol.MsgZoneTransfer {
			t.Fatalf("tag = %d, want %d", raw[0], protocol.MsgZoneTransfer)
		}
		got, err := protocol.DecodeZoneTransfer(raw)
		if err != nil {
			t.Fatalf("DecodeZoneTransfer(%+v): %v", want, err)
		}
		if got != want {
			t.Fatalf("DecodeZoneTransfer = %+v, want %+v", got, want)
		}
	}
}

func TestZoneTransferRejectsBadInput(t *testing.T) {
	raw := protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToHub, RoomID: 9})
	if _, err := protocol.DecodeZoneTransfer(raw[:len(raw)-1]); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("truncated err = %v, want ErrTruncated", err)
	}
	bad := append([]byte(nil), raw...)
	bad[1] = 99
	if _, err := protocol.DecodeZoneTransfer(bad); !errors.Is(err, protocol.ErrBadMessage) {
		t.Fatalf("unknown kind err = %v, want ErrBadMessage", err)
	}
	if _, err := protocol.DecodeZoneTransfer(protocol.EncodeChat(protocol.ChatMessage{Text: "hello world!"})); !errors.Is(err, protocol.ErrBadMessage) {
		t.Fatalf("wrong tag err = %v, want ErrBadMessage", err)
	}
}

func TestChatChannelTrailerRoundTripAndLegacyLayout(t *testing.T) {
	for _, want := range []protocol.ChatMessage{
		{Sender: "Lumine", Text: "LFG spire", Channel: protocol.ChatChannelWorld},
		{Sender: "Lumine", Text: "on my way", Channel: protocol.ChatChannelParty},
		{Sender: "Lumine", Text: "psst", Channel: protocol.ChatChannelWhisper, Target: "Aether"},
	} {
		got, err := protocol.DecodeChat(protocol.EncodeChat(want))
		if err != nil {
			t.Fatalf("DecodeChat(%+v): %v", want, err)
		}
		if got != want {
			t.Fatalf("DecodeChat = %+v, want %+v", got, want)
		}
	}
	// A say-channel line keeps the pre-channel wire layout: flag, sender, text and nothing after.
	say := protocol.EncodeChat(protocol.ChatMessage{Sender: "A", Text: "hi"})
	if len(say) != 1+1+2+3 {
		t.Fatalf("say-channel chat is %d bytes, want the legacy 7-byte layout", len(say))
	}
	bad := protocol.EncodeChat(protocol.ChatMessage{Sender: "A", Text: "hi", Channel: protocol.ChatChannelWorld})
	bad[len(bad)-2] = protocol.ChatChannelCount
	if _, err := protocol.DecodeChat(bad); !errors.Is(err, protocol.ErrBadMessage) {
		t.Fatalf("unknown channel err = %v, want ErrBadMessage", err)
	}
}
