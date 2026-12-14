package protocol

import (
	"encoding/binary"
	"errors"
)

// Extension tags of the quests-and-story range (ExtRangeQuestsStory).
const (
	// ExtTagQuestProgress (ProfileUpdate) carries the quests beyond the first MaxQuests of the catalog, which do not fit the fixed ProfileUpdate.Quests list. Payload: AppendQuestProgress.
	ExtTagQuestProgress uint8 = ExtRangeQuestsStory + 0
	// ExtTagAchievements (ProfileUpdate) carries the full 64-bit achievement completed/claimed masks and the progress of achievements beyond the first MaxAchievements, which do not fit the fixed AchievementSystemView. Payload: AppendAchievementExt.
	ExtTagAchievements uint8 = ExtRangeQuestsStory + 1
	// ExtTagEventWindow (ProfileUpdate) carries the server-clock window of the current festival and the server time the view was built at, so the client can show a countdown without trusting its own clock. Payload: AppendEventWindow.
	ExtTagEventWindow uint8 = ExtRangeQuestsStory + 2
)

// Quest command addressing: a CmdQuestAction whose Command.Ref is nonzero addresses the quest at catalog index Ref-1 instead of the index folded into Arg, so catalogs larger than MaxQuests stay addressable. Arg then holds only the sub-action base (QuestActAcceptBase, QuestActAbandonBase, QuestActClaimBase or QuestActTrackBase).

// QuestRef returns the Command.Ref that addresses catalog index idx.
func QuestRef(idx int) uint16 { return uint16(idx + 1) }

// MaxQuestCatalog bounds the catalog index a quest command or ExtTagQuestProgress entry may carry.
const MaxQuestCatalog = 256

// maxQuestObjectives bounds the objectives one ExtTagQuestProgress entry may carry.
const maxQuestObjectives = 16

// QuestProgressEntry is the compact wire form of one quest beyond the fixed list: the client rebuilds its QuestView from the shared quest catalog.
type QuestProgressEntry struct {
	Index    uint16   // catalog index in data/quests.yaml order
	State    uint8    // QuestState*
	Tracked  bool     // pinned on the HUD tracker
	Progress []uint16 // per-objective progress in definition order while State is QuestStateActive, else empty
}

// ErrQuestExt reports a malformed quests-and-story extension payload.
var ErrQuestExt = errors.New("protocol: malformed quest extension payload")

// AppendQuestProgress appends the ExtTagQuestProgress payload: count uint8, then per entry index uint16, state uint8, flags uint8 (bit 0 tracked), objective count uint8 and that many uint16 progress values (all little-endian).
func AppendQuestProgress(buf []byte, entries []QuestProgressEntry) []byte {
	n := min(len(entries), 255)
	buf = append(buf, uint8(n))
	for _, e := range entries[:n] {
		buf = binary.LittleEndian.AppendUint16(buf, e.Index)
		flags := uint8(0)
		if e.Tracked {
			flags |= 1
		}
		objs := e.Progress[:min(len(e.Progress), maxQuestObjectives)]
		buf = append(buf, e.State, flags, uint8(len(objs)))
		for _, v := range objs {
			buf = binary.LittleEndian.AppendUint16(buf, v)
		}
	}
	return buf
}

// DecodeQuestProgress parses an ExtTagQuestProgress payload, rejecting truncated data, out-of-range indexes and states, and trailing bytes.
func DecodeQuestProgress(data []byte) ([]QuestProgressEntry, error) {
	if len(data) < 1 {
		return nil, ErrQuestExt
	}
	n := int(data[0])
	data = data[1:]
	out := make([]QuestProgressEntry, 0, n)
	for range n {
		if len(data) < 5 {
			return nil, ErrQuestExt
		}
		e := QuestProgressEntry{Index: binary.LittleEndian.Uint16(data), State: data[2], Tracked: data[3]&1 != 0}
		objs := int(data[4])
		data = data[5:]
		if int(e.Index) >= MaxQuestCatalog || e.State > QuestStateClaimed || objs > maxQuestObjectives || len(data) < 2*objs {
			return nil, ErrQuestExt
		}
		if objs > 0 {
			e.Progress = make([]uint16, objs)
			for i := range objs {
				e.Progress[i] = binary.LittleEndian.Uint16(data[2*i:])
			}
		}
		data = data[2*objs:]
		out = append(out, e)
	}
	if len(data) != 0 {
		return nil, ErrQuestExt
	}
	return out, nil
}

// AchievementExt is the decoded ExtTagAchievements payload.
type AchievementExt struct {
	Completed uint64           // bit i: achievement catalog index i unlocked
	Claimed   uint64           // bit i: achievement catalog index i reward claimed
	Progress  map[uint8]uint32 // progress of catalog indexes >= MaxAchievements
}

// AppendAchievementExt appends the ExtTagAchievements payload: completed uint64, claimed uint64, count uint8, then per entry index uint8 and progress uint32 (all little-endian). Entries are written in ascending index order.
func AppendAchievementExt(buf []byte, completed, claimed uint64, progress []uint32, firstIdx int) []byte {
	buf = binary.LittleEndian.AppendUint64(buf, completed)
	buf = binary.LittleEndian.AppendUint64(buf, claimed)
	n := min(len(progress), 64)
	buf = append(buf, uint8(n))
	for i, v := range progress[:n] {
		buf = append(buf, uint8(firstIdx+i))
		buf = binary.LittleEndian.AppendUint32(buf, v)
	}
	return buf
}

// DecodeAchievementExt parses an ExtTagAchievements payload.
func DecodeAchievementExt(data []byte) (AchievementExt, error) {
	var out AchievementExt
	if len(data) < 17 {
		return out, ErrQuestExt
	}
	out.Completed = binary.LittleEndian.Uint64(data)
	out.Claimed = binary.LittleEndian.Uint64(data[8:])
	n := int(data[16])
	data = data[17:]
	if n > 64 || len(data) != 5*n {
		return out, ErrQuestExt
	}
	out.Progress = make(map[uint8]uint32, n)
	for i := range n {
		idx := data[5*i]
		if idx >= 64 {
			return out, ErrQuestExt
		}
		out.Progress[idx] = binary.LittleEndian.Uint32(data[5*i+1:])
	}
	return out, nil
}

// EventWindow is the decoded ExtTagEventWindow payload; all times are Unix seconds on the server clock.
type EventWindow struct {
	ServerNow int64 // server time the profile update was built at
	Start     int64 // current or next festival window start
	End       int64 // current or next festival window end (exclusive)
	Festival  uint8 // festival catalog index of the window
	Active    bool  // ServerNow lies inside [Start, End)
}

// AppendEventWindow appends the ExtTagEventWindow payload: server now int64, start int64, end int64, festival uint8, active uint8 (little-endian).
func AppendEventWindow(buf []byte, w EventWindow) []byte {
	buf = binary.LittleEndian.AppendUint64(buf, uint64(w.ServerNow))
	buf = binary.LittleEndian.AppendUint64(buf, uint64(w.Start))
	buf = binary.LittleEndian.AppendUint64(buf, uint64(w.End))
	active := uint8(0)
	if w.Active {
		active = 1
	}
	return append(buf, w.Festival, active)
}

// DecodeEventWindow parses an ExtTagEventWindow payload.
func DecodeEventWindow(data []byte) (EventWindow, error) {
	if len(data) != 26 || data[25] > 1 {
		return EventWindow{}, ErrQuestExt
	}
	return EventWindow{
		ServerNow: int64(binary.LittleEndian.Uint64(data)),
		Start:     int64(binary.LittleEndian.Uint64(data[8:])),
		End:       int64(binary.LittleEndian.Uint64(data[16:])),
		Festival:  data[24],
		Active:    data[25] == 1,
	}, nil
}
