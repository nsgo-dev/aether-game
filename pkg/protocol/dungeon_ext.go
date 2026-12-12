package protocol

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"
)

// Extension tags of the wave 2 dungeons and ops range (ExtRangeDungeonsOps, 0x40..0x4F).
const (
	// ExtTagWingStage (Snapshot) carries the 5-player wing route progress of the room's run. Payload: AppendWingStage.
	ExtTagWingStage uint8 = ExtRangeDungeonsOps + 0
	// ExtTagInstanceQueue (ProfileUpdate) tells a player their party is waiting for a free instance. Payload: AppendInstanceQueue.
	ExtTagInstanceQueue uint8 = ExtRangeDungeonsOps + 1
)

// Wing route stage kinds (WingStageView.Kind).
const (
	WingStagePack uint8 = 0
	WingStageBoss uint8 = 1
)

// maxWingStageName bounds the names in an ExtTagWingStage payload (bytes of UTF-8).
const maxWingStageName = 64

// WingStageView is a room's progress through a 5-player wing route: the current stage (0-based) of Stages, its kind, the trash packs and bosses done and in total, the adds of the current pack still alive, and the names of that pack and of the boss the stage fights or keeps sealed.
type WingStageView struct {
	Stage        uint8
	Stages       uint8
	Kind         uint8
	PacksCleared uint8
	Packs        uint8
	BossesDown   uint8
	Bosses       uint8
	AddsLeft     uint8
	PackName     string
	BossName     string
}

var errWingStagePayload = errors.New("protocol: malformed wing stage payload")

func appendShortString(buf []byte, s string) []byte {
	if len(s) > maxWingStageName {
		s = s[:maxWingStageName]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	buf = append(buf, uint8(len(s)))
	return append(buf, s...)
}

func readShortString(p []byte) (string, []byte, bool) {
	if len(p) < 1 {
		return "", nil, false
	}
	n := int(p[0])
	if n > maxWingStageName || len(p) < 1+n || !utf8.Valid(p[1:1+n]) {
		return "", nil, false
	}
	return string(p[1 : 1+n]), p[1+n:], true
}

// AppendWingStage appends the ExtTagWingStage payload for v to buf: the eight uint8 counters in field order, then PackName and BossName as uint8 length + UTF-8 bytes (each cut to 64 bytes).
func AppendWingStage(buf []byte, v WingStageView) []byte {
	buf = append(buf, v.Stage, v.Stages, v.Kind, v.PacksCleared, v.Packs, v.BossesDown, v.Bosses, v.AddsLeft)
	buf = appendShortString(buf, v.PackName)
	return appendShortString(buf, v.BossName)
}

// DecodeWingStage parses an ExtTagWingStage payload, refusing a truncated or inconsistent one.
func DecodeWingStage(p []byte) (WingStageView, error) {
	if len(p) < 8 {
		return WingStageView{}, errWingStagePayload
	}
	v := WingStageView{Stage: p[0], Stages: p[1], Kind: p[2], PacksCleared: p[3], Packs: p[4], BossesDown: p[5], Bosses: p[6], AddsLeft: p[7]}
	rest := p[8:]
	var ok bool
	if v.PackName, rest, ok = readShortString(rest); !ok {
		return WingStageView{}, errWingStagePayload
	}
	if v.BossName, rest, ok = readShortString(rest); !ok || len(rest) != 0 {
		return WingStageView{}, errWingStagePayload
	}
	if v.Stage >= v.Stages || v.Kind > WingStageBoss || v.PacksCleared > v.Packs || v.BossesDown > v.Bosses {
		return WingStageView{}, errWingStagePayload
	}
	return v, nil
}

// Instance queue reasons (InstanceQueueView.Reason). Clients localize them.
const (
	// InstanceQueueNone clears a queued state: the party left the queue or moved into its instance.
	InstanceQueueNone uint8 = 0
	// InstanceQueueFull: every instance slot of the server is taken, so the party waits in line for the next free one.
	InstanceQueueFull uint8 = 1
)

// InstanceQueueView tells a player why their party waits before its instance opens, with their party's place in line (1 = next) and how long they have waited in seconds.
type InstanceQueueView struct {
	Reason   uint8
	Position uint16
	WaitSec  uint16
}

var errInstanceQueuePayload = errors.New("protocol: malformed instance queue payload")

// AppendInstanceQueue appends the ExtTagInstanceQueue payload for v to buf: Reason uint8, Position uint16, WaitSec uint16 (little-endian).
func AppendInstanceQueue(buf []byte, v InstanceQueueView) []byte {
	buf = append(buf, v.Reason)
	buf = binary.LittleEndian.AppendUint16(buf, v.Position)
	return binary.LittleEndian.AppendUint16(buf, v.WaitSec)
}

// DecodeInstanceQueue parses an ExtTagInstanceQueue payload.
func DecodeInstanceQueue(p []byte) (InstanceQueueView, error) {
	if len(p) != 5 || p[0] > InstanceQueueFull {
		return InstanceQueueView{}, errInstanceQueuePayload
	}
	return InstanceQueueView{Reason: p[0], Position: binary.LittleEndian.Uint16(p[1:]), WaitSec: binary.LittleEndian.Uint16(p[3:])}, nil
}
