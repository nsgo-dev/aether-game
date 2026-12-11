package protocol_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func TestJoinRejectRoundTrip(t *testing.T) {
	for _, want := range []protocol.JoinReject{
		{Code: protocol.JoinRejectGeneric, Reason: ""},
		{Code: protocol.JoinRejectNameOnline, Reason: "登录被拒绝：角色名已在线，请勿重复登录"},
		{Code: protocol.JoinRejectServerFull, Reason: "server room limit reached (64)"},
		{Code: protocol.JoinRejectRateLimited, Reason: "room creation rate limit"},
		{Code: 200, Reason: "future code"},
	} {
		raw := protocol.EncodeJoinReject(want)
		if raw[0] != protocol.MsgJoinReject {
			t.Fatalf("tag = %d, want %d", raw[0], protocol.MsgJoinReject)
		}
		got, err := protocol.DecodeJoinReject(raw)
		if err != nil {
			t.Fatalf("DecodeJoinReject(%+v): %v", want, err)
		}
		if got != want {
			t.Fatalf("DecodeJoinReject = %+v, want %+v", got, want)
		}
	}
}

func TestJoinRejectClampsLongReasonOnRuneBoundary(t *testing.T) {
	long := strings.Repeat("拒", protocol.MaxChatLen) // 3 bytes per rune, far beyond the wire limit
	got, err := protocol.DecodeJoinReject(protocol.EncodeJoinReject(protocol.JoinReject{Code: 1, Reason: long}))
	if err != nil {
		t.Fatalf("DecodeJoinReject: %v", err)
	}
	if len(got.Reason) > protocol.MaxChatLen || !utf8.ValidString(got.Reason) || got.Reason == "" {
		t.Fatalf("reason not clamped to a valid UTF-8 prefix within %d bytes: len=%d", protocol.MaxChatLen, len(got.Reason))
	}
}

func TestJoinRejectDecodeBounds(t *testing.T) {
	if _, err := protocol.DecodeJoinReject(nil); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("nil payload err = %v, want ErrTruncated", err)
	}
	if _, err := protocol.DecodeJoinReject([]byte{protocol.MsgJoinReject, 1}); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("missing reason err = %v, want ErrTruncated", err)
	}
	if _, err := protocol.DecodeJoinReject([]byte{protocol.MsgChat, 1, 0}); !errors.Is(err, protocol.ErrBadMessage) {
		t.Fatalf("wrong tag err = %v, want ErrBadMessage", err)
	}
	if _, err := protocol.DecodeJoinReject([]byte{protocol.MsgJoinReject, 1, 5, 'a', 'b'}); !errors.Is(err, protocol.ErrTruncated) {
		t.Fatalf("short reason body err = %v, want ErrTruncated", err)
	}
	over := append([]byte{protocol.MsgJoinReject, 1, byte(protocol.MaxChatLen + 1)}, make([]byte, protocol.MaxChatLen+1)...)
	if _, err := protocol.DecodeJoinReject(over); !errors.Is(err, protocol.ErrLimitExceed) {
		t.Fatalf("oversized reason err = %v, want ErrLimitExceed", err)
	}
}
