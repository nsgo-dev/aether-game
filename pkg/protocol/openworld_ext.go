package protocol

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Open-world extension fields (tags 0x10..0x1F, ext.go): the server-tracked tutorial, ground telegraphs with time to impact, and the profession levels that do not fit ProfessionView's fixed six slots. Each payload has its own Append/Decode pair; a decoder that predates a tag keeps the field as opaque bytes and ignores it.
const (
	// ExtTagTutorial (ProfileUpdate) carries the character's onboarding tutorial state. Payload: AppendTutorial.
	ExtTagTutorial uint8 = ExtRangeOpenWorld + 0
	// ExtTagTelegraphs (Snapshot) lists every active ground or targeted telegraph in the room: dungeon boss casts, explosive orbs, and open-world monster special attacks. Payload: AppendTelegraphs.
	ExtTagTelegraphs uint8 = ExtRangeOpenWorld + 1
	// ExtTagProfessions (ProfileUpdate) carries the level, XP and specialization of every profession, including the gathering professions past ProfessionView's six slots. Payload: AppendProfessionSkills.
	ExtTagProfessions uint8 = ExtRangeOpenWorld + 2
)

// Tutorial steps, in the order the server requires them. TutorialStepCount means the tutorial is over.
const (
	TutorialStepMove         uint8 = 0 // walk a few meters
	TutorialStepCamera       uint8 = 1 // turn the camera
	TutorialStepBasicAttack  uint8 = 2 // land a normal attack (skill slot 1)
	TutorialStepSkill        uint8 = 3 // cast a class skill (slots 2..6)
	TutorialStepLoot         uint8 = 4 // pick up a ground loot drop
	TutorialStepEquip        uint8 = 5 // equip an item from the bag
	TutorialStepQuestFromNPC uint8 = 6 // talk to a town NPC and accept a quest there
	TutorialStepCount        uint8 = 7
)

// Tutorial flags in TutorialView.Flags.
const (
	TutorialFlagDone    uint8 = 1 << 0 // every step was completed
	TutorialFlagSkipped uint8 = 1 << 1 // the player skipped the rest of the tutorial
)

// TutorialView is the server's tutorial state for one character.
type TutorialView struct {
	Step  uint8 // current step (TutorialStep*); TutorialStepCount once finished or skipped
	Flags uint8
}

// Active reports whether the tutorial still shows a step.
func (v TutorialView) Active() bool {
	return v.Flags&(TutorialFlagDone|TutorialFlagSkipped) == 0 && v.Step < TutorialStepCount
}

// AppendTutorial appends the ExtTagTutorial payload: step uint8, flags uint8.
func AppendTutorial(buf []byte, v TutorialView) []byte {
	return append(buf, v.Step, v.Flags)
}

// DecodeTutorial reads an ExtTagTutorial payload. A payload of the wrong size or with a step past TutorialStepCount reports false.
func DecodeTutorial(payload []byte) (TutorialView, bool) {
	if len(payload) != 2 || payload[0] > TutorialStepCount {
		return TutorialView{}, false
	}
	return TutorialView{Step: payload[0], Flags: payload[1]}, true
}

// Telegraph shapes. TelegraphAvoid..TelegraphShockwave reuse the dungeon boss kinds (protocol.go); TelegraphTargeted marks an ability locked onto one player.
const (
	TelegraphTargeted uint8 = 5
)

// Telegraph describes one warning shown before an ability lands. Every field stays the same for the whole warning, so an active telegraph costs almost nothing in snapshot deltas: the time left is ImpactTick against the snapshot's Tick (SecondsToImpact). A ground telegraph (TargetPeer == 0) is the area at X, Z with Radius. A telegraph locked onto a player (TargetPeer != 0) follows that player's snapshot position: Radius is its splash around the player (0 = the player alone), and X, Z is the caster's position. On the wire positions and radii are rounded to 0.1 m and TotalSec to 0.1 s (at most 25.5 s).
type Telegraph struct {
	EntityID    uint32 // caster: BossEntityID-style boss id, an add, or a wild monster (at most 65535)
	TargetPeer  uint32 // player the ability is locked onto (0 = ground area)
	Shape       uint8  // Telegraph* kind
	X, Z        float32
	Radius      float32
	InnerRadius float32 // safe inner radius of a donut (0 = filled circle)
	// ImpactTick is the low 16 bits of the server tick the ability lands on (Snapshot.Tick clock); warnings are far shorter than the 65536-tick wrap. TotalSec is the full warning time it was announced with (0 when the warning has no fixed length, such as an explosive orb's fuse).
	ImpactTick uint16
	TotalSec   float32
}

// SecondsToImpact returns how long after the snapshot of tick snapTick the ability lands, at tickRate ticks per second (Welcome.TickRate); 0 once it is due.
func (t Telegraph) SecondsToImpact(snapTick uint64, tickRate uint16) float32 {
	d := int16(t.ImpactTick - uint16(snapTick))
	if d <= 0 || tickRate == 0 {
		return 0
	}
	return float32(d) / float32(tickRate)
}

// TelegraphImpactTick returns the Telegraph.ImpactTick value for an ability landing on server tick tick.
func TelegraphImpactTick(tick uint64) uint16 { return uint16(tick) }

// MaxTelegraphs caps one ExtTagTelegraphs payload (at most 21 bytes per entry) so it fits MaxExtBytes beside other fields.
const MaxTelegraphs = 48

// Telegraph entry flags, packed above the shape in the entry's shape byte.
const (
	telegraphShapeMask  = 0x0f
	telegraphHasTarget  = 0x10
	telegraphHasInner   = 0x20
	telegraphHasTotal   = 0x40
	telegraphDecimeters = 10
)

// decimeters rounds meters to an int16 count of 0.1 m, clamped to the int16 range.
func decimeters(m float32) int16 {
	return int16(max(-32768, min(32767, math.Round(float64(m)*telegraphDecimeters))))
}

// udecimeters rounds a non-negative length to a uint16 count of 0.1 m.
func udecimeters(m float32) uint16 {
	return uint16(max(0, min(65535, math.Round(float64(m)*telegraphDecimeters))))
}

// AppendTelegraphs appends the ExtTagTelegraphs payload: count uint8, then per entry EntityID uint16, shape byte (Shape in the low 4 bits, then has-target, has-inner and has-total flags), TargetPeer uint32 if flagged, X and Z int16 decimeters, Radius uint16 decimeters, InnerRadius uint16 decimeters if flagged, ImpactTick uint16, TotalSec uint8 tenths of a second if flagged (little-endian). Entries whose EntityID does not fit 16 bits and entries past MaxTelegraphs are dropped.
func AppendTelegraphs(buf []byte, ts []Telegraph) []byte {
	countAt := len(buf)
	buf = append(buf, 0)
	n := 0
	for _, t := range ts {
		if n == MaxTelegraphs {
			break
		}
		if t.EntityID > math.MaxUint16 {
			continue
		}
		n++
		shape := t.Shape & telegraphShapeMask
		if t.TargetPeer != 0 {
			shape |= telegraphHasTarget
		}
		if t.InnerRadius > 0 {
			shape |= telegraphHasInner
		}
		total := uint8(max(0, min(255, math.Round(float64(t.TotalSec)*10))))
		if total > 0 {
			shape |= telegraphHasTotal
		}
		buf = binary.LittleEndian.AppendUint16(buf, uint16(t.EntityID))
		buf = append(buf, shape)
		if t.TargetPeer != 0 {
			buf = binary.LittleEndian.AppendUint32(buf, t.TargetPeer)
		}
		buf = binary.LittleEndian.AppendUint16(buf, uint16(decimeters(t.X)))
		buf = binary.LittleEndian.AppendUint16(buf, uint16(decimeters(t.Z)))
		buf = binary.LittleEndian.AppendUint16(buf, udecimeters(t.Radius))
		if t.InnerRadius > 0 {
			buf = binary.LittleEndian.AppendUint16(buf, udecimeters(t.InnerRadius))
		}
		buf = binary.LittleEndian.AppendUint16(buf, t.ImpactTick)
		if total > 0 {
			buf = append(buf, total)
		}
	}
	buf[countAt] = uint8(n)
	return buf
}

// DecodeTelegraphs reads an ExtTagTelegraphs payload into dst (reusing its capacity). It rejects truncated or trailing bytes, unknown flag bits, a flagged TargetPeer of 0, and counts past MaxTelegraphs.
func DecodeTelegraphs(dst []Telegraph, payload []byte) ([]Telegraph, error) {
	dst = dst[:0]
	r := reader{b: payload, wire: "telegraphs"}
	n, err := r.readU8()
	if err != nil {
		return dst, err
	}
	if int(n) > MaxTelegraphs {
		return dst, ErrLimitExceed
	}
	u16 := func() uint16 {
		v, e := r.readU16()
		if err == nil {
			err = e
		}
		return v
	}
	for range n {
		var t Telegraph
		t.EntityID = uint32(u16())
		shape, e := r.readU8()
		if err == nil {
			err = e
		}
		if err == nil && shape&0x80 != 0 {
			err = fmt.Errorf("%w: unknown telegraph flags 0x%02x", ErrBadMessage, shape)
		}
		t.Shape = shape & telegraphShapeMask
		if err == nil && shape&telegraphHasTarget != 0 {
			t.TargetPeer, err = r.readU32()
			if err == nil && t.TargetPeer == 0 {
				err = fmt.Errorf("%w: flagged telegraph target is 0", ErrBadMessage)
			}
		}
		t.X = float32(int16(u16())) / telegraphDecimeters
		t.Z = float32(int16(u16())) / telegraphDecimeters
		t.Radius = float32(u16()) / telegraphDecimeters
		if shape&telegraphHasInner != 0 {
			t.InnerRadius = float32(u16()) / telegraphDecimeters
		}
		t.ImpactTick = u16()
		if err == nil && shape&telegraphHasTotal != 0 {
			var total uint8
			total, err = r.readU8()
			t.TotalSec = float32(total) / 10
		}
		if err != nil {
			return dst[:0], err
		}
		dst = append(dst, t)
	}
	if r.remaining() != 0 {
		return dst[:0], fmt.Errorf("%w: %d trailing telegraph bytes", ErrBadMessage, r.remaining())
	}
	return dst, nil
}

// TelegraphFilter narrows a room snapshot's telegraphs to one observer's view, reusing its buffers between calls. It is not safe for concurrent use.
type TelegraphFilter struct {
	ext  []ExtField
	tgs  []Telegraph
	kept []Telegraph
	buf  []byte
}

// ForObserver returns ext with its ExtTagTelegraphs field reduced to the telegraphs an observer needs: those cast by an entity in adds (the monsters in its view) and those locked onto the observer itself. ext is not modified; the result is valid until the next call. Without a telegraph field, or with an undecodable one, ext is returned as is.
func (f *TelegraphFilter) ForObserver(ext []ExtField, observer uint32, adds []AddSnapshot) []ExtField {
	payload, ok := ExtGet(ext, ExtTagTelegraphs)
	if !ok {
		return ext
	}
	var err error
	if f.tgs, err = DecodeTelegraphs(f.tgs, payload); err != nil {
		return ext
	}
	f.kept = f.kept[:0]
	for _, t := range f.tgs {
		keep := t.TargetPeer != 0 && t.TargetPeer == observer
		for i := 0; !keep && i < len(adds); i++ {
			keep = adds[i].EntityID == t.EntityID
		}
		if keep {
			f.kept = append(f.kept, t)
		}
	}
	f.ext = f.ext[:0]
	for _, fld := range ext {
		if fld.Tag != ExtTagTelegraphs {
			f.ext = append(f.ext, fld)
		}
	}
	if len(f.kept) > 0 {
		f.buf = AppendTelegraphs(f.buf[:0], f.kept)
		f.ext = append(f.ext, ExtField{Tag: ExtTagTelegraphs, Data: f.buf})
	}
	return f.ext
}

// ProfessionSkill is one profession's progress in an ExtTagProfessions payload.
type ProfessionSkill struct {
	Level uint16
	XP    uint16
	Spec  uint8
}

// MaxProfessionSkills caps an ExtTagProfessions payload.
const MaxProfessionSkills = 16

// AppendProfessionSkills appends the ExtTagProfessions payload: count uint8, then per profession Level uint16, XP uint16, Spec uint8.
func AppendProfessionSkills(buf []byte, skills []ProfessionSkill) []byte {
	n := min(len(skills), MaxProfessionSkills)
	buf = append(buf, uint8(n))
	for _, s := range skills[:n] {
		buf = binary.LittleEndian.AppendUint16(buf, s.Level)
		buf = binary.LittleEndian.AppendUint16(buf, s.XP)
		buf = append(buf, s.Spec)
	}
	return buf
}

// DecodeProfessionSkills reads an ExtTagProfessions payload; a malformed payload reports an error.
func DecodeProfessionSkills(payload []byte) ([]ProfessionSkill, error) {
	r := reader{b: payload, wire: "professions"}
	n, err := r.readU8()
	if err != nil {
		return nil, err
	}
	if int(n) > MaxProfessionSkills {
		return nil, ErrLimitExceed
	}
	if r.remaining() != int(n)*5 {
		return nil, fmt.Errorf("%w: profession payload is %d bytes for %d entries", ErrBadMessage, r.remaining(), n)
	}
	out := make([]ProfessionSkill, n)
	for i := range out {
		out[i].Level, _ = r.readU16()
		out[i].XP, _ = r.readU16()
		out[i].Spec, _ = r.readU8()
	}
	return out, nil
}

// Open-world sub-actions that extend existing commands. Each value sits in a range of the command's Arg byte that protocol.go leaves unused.
const (
	// ProfActTutorialSkip (CmdProfessionAction) skips the rest of the onboarding tutorial; the server records it on the profile and never shows the tutorial again.
	ProfActTutorialSkip uint8 = 250
	// ProfActCraftHiBase (CmdProfessionAction): 192..207 craft profession recipe 32..47 once, ProfActCraftHi3Base 208..223 three times, ProfActCraftHi5Base 224..239 five times. Recipes 0..31 keep ProfActCraftBase / ProfActCraft3Base / ProfActCraft5Base.
	ProfActCraftHiBase  uint8 = 192
	ProfActCraftHi3Base uint8 = 208
	ProfActCraftHi5Base uint8 = 224
	// ProfActCraftHiCount is how many recipes each high craft range addresses.
	ProfActCraftHiCount = 16
	// ProfActSetSpecHiBase (CmdProfessionAction): 240..245 select a specialization for profession 6 or 7: 240 + (profIdx-6)*3 + spec(0..2). Professions 0..5 keep ProfActSetSpecBase. ProfActTrainBase covers professions 0..7 (130..137).
	ProfActSetSpecHiBase uint8 = 240
)

// ProfessionCraftArg returns the CmdProfessionAction argument that crafts recipe idx (0..47) times 1, 3 or 5 times, and false for an index or batch size no range covers.
func ProfessionCraftArg(idx, times int) (uint8, bool) {
	if idx < 0 || idx >= 32+ProfActCraftHiCount {
		return 0, false
	}
	var lo, hi uint8
	switch times {
	case 1:
		lo, hi = ProfActCraftBase, ProfActCraftHiBase
	case 3:
		lo, hi = ProfActCraft3Base, ProfActCraftHi3Base
	case 5:
		lo, hi = ProfActCraft5Base, ProfActCraftHi5Base
	default:
		return 0, false
	}
	if idx < 32 {
		return lo + uint8(idx), true
	}
	return hi + uint8(idx-32), true
}

// ProfessionCraftFromArg decodes a CmdProfessionAction craft argument into the recipe index and batch size.
func ProfessionCraftFromArg(arg uint8) (idx, times int, ok bool) {
	switch {
	case arg >= ProfActCraftBase && arg < ProfActCraftBase+32:
		return int(arg - ProfActCraftBase), 1, true
	case arg >= ProfActCraft3Base && arg < ProfActCraft3Base+32:
		return int(arg - ProfActCraft3Base), 3, true
	case arg >= ProfActCraft5Base && arg < ProfActCraft5Base+32:
		return int(arg - ProfActCraft5Base), 5, true
	case arg >= ProfActCraftHiBase && arg < ProfActCraftHiBase+ProfActCraftHiCount:
		return 32 + int(arg-ProfActCraftHiBase), 1, true
	case arg >= ProfActCraftHi3Base && arg < ProfActCraftHi3Base+ProfActCraftHiCount:
		return 32 + int(arg-ProfActCraftHi3Base), 3, true
	case arg >= ProfActCraftHi5Base && arg < ProfActCraftHi5Base+ProfActCraftHiCount:
		return 32 + int(arg-ProfActCraftHi5Base), 5, true
	}
	return 0, 0, false
}
