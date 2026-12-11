package protocol

import "encoding/binary"

// ExtField is one tagged entry of the extension block: a feature adds data to Join, Welcome, ProfileUpdate, Snapshot or Command by picking a tag from its reserved range instead of growing the fixed layout. Decoders keep every field, known or not, so a client or server that does not understand a tag simply ignores it.
type ExtField struct {
	Tag  uint8
	Data []byte
}

// The extension block is the final optional trailer of Join, Welcome, ProfileUpdate, Snapshot and Command: count uint8, then per field tag uint8 + length uint16 (little-endian) + bytes. It is omitted entirely when the message has no fields, so packets without extensions keep their legacy size, and decoders that predate it stop before it.
const (
	// MaxExtFields caps the number of fields in one block.
	MaxExtFields = 32
	// MaxExtBytes caps the encoded size of one block, including the count byte and per-field headers.
	MaxExtBytes = 4096
)

// Reserved tag ranges. Each work stream allocates its tags inside its own range so parallel features never collide; 0x00 and 0xB0..0xFF are reserved for later use.
const (
	ExtRangeWave1        uint8 = 0x01 // 0x01..0x0F wave 1 (data integrity, wallet, mail, gacha, HUD)
	ExtRangeOpenWorld    uint8 = 0x10 // 0x10..0x1F wave 2 open world
	ExtRangeQuestsStory  uint8 = 0x20 // 0x20..0x2F wave 2 quests and story
	ExtRangeCombatRules  uint8 = 0x30 // 0x30..0x3F wave 2 combat rules
	ExtRangeDungeonsOps  uint8 = 0x40 // 0x40..0x4F wave 2 dungeons and ops
	ExtRangeSocial       uint8 = 0x50 // 0x50..0x5F wave 2 social
	ExtRangeCoreLoop     uint8 = 0x60 // 0x60..0x6F wave 3 core loop
	ExtRangeEconomy      uint8 = 0x70 // 0x70..0x7F wave 3 economy
	ExtRangeOpsSocial    uint8 = 0x80 // 0x80..0x8F wave 3 ops and social
	ExtRangeClientUX     uint8 = 0x90 // 0x90..0x9F wave 3 client UX
	ExtRangePresentation uint8 = 0xA0 // 0xA0..0xAF wave 3 presentation quality
)

// Allocated tags.
const (
	// ExtTagAddTargets (Snapshot) lists which player each engaged add or wild monster is attacking, for the target-of-target frame. Payload: AppendAddTargets.
	ExtTagAddTargets uint8 = ExtRangeWave1 + 0
)

// AddTarget pairs an AddSnapshot.EntityID with the PeerID of the player it is attacking.
type AddTarget struct {
	EntityID   uint32
	TargetPeer uint32
}

// maxAddTargets keeps an ExtTagAddTargets payload inside MaxExtBytes with room for other fields.
const maxAddTargets = 256

// AppendAddTargets appends the ExtTagAddTargets payload for targets to buf: count uint16, then per entry EntityID uint32 + TargetPeer uint32 (little-endian). Entries past maxAddTargets are dropped.
func AppendAddTargets(buf []byte, targets []AddTarget) []byte {
	n := min(len(targets), maxAddTargets)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(n))
	for _, t := range targets[:n] {
		buf = binary.LittleEndian.AppendUint32(buf, t.EntityID)
		buf = binary.LittleEndian.AppendUint32(buf, t.TargetPeer)
	}
	return buf
}

// AddTargetOf returns the TargetPeer recorded for entityID in an ExtTagAddTargets payload. A malformed payload (wrong length or count) reports no target.
func AddTargetOf(payload []byte, entityID uint32) (uint32, bool) {
	if len(payload) < 2 {
		return 0, false
	}
	n := int(binary.LittleEndian.Uint16(payload))
	if n > maxAddTargets || len(payload) != 2+8*n {
		return 0, false
	}
	for i := range n {
		off := 2 + 8*i
		if binary.LittleEndian.Uint32(payload[off:]) == entityID {
			return binary.LittleEndian.Uint32(payload[off+4:]), true
		}
	}
	return 0, false
}

// AddTargetFilter narrows a room snapshot's ExtTagAddTargets field to the monsters one observer receives, reusing its buffers between calls. It is not safe for concurrent use.
type AddTargetFilter struct {
	ext []ExtField
	buf []byte
}

// ForObserver returns ext with its ExtTagAddTargets field reduced to the entries whose EntityID is in adds (the monsters in the observer's view); the field is dropped when none remain. ext is not modified; the result is valid until the next call. Without the field, or with a malformed one, ext is returned as is.
func (f *AddTargetFilter) ForObserver(ext []ExtField, adds []AddSnapshot) []ExtField {
	payload, ok := ExtGet(ext, ExtTagAddTargets)
	if !ok || len(payload) < 2 {
		return ext
	}
	n := int(binary.LittleEndian.Uint16(payload))
	if n > maxAddTargets || len(payload) != 2+8*n {
		return ext
	}
	f.buf = append(f.buf[:0], 0, 0)
	kept := 0
	for i := range n {
		entry := payload[2+8*i : 2+8*i+8]
		id := binary.LittleEndian.Uint32(entry)
		for j := range adds {
			if adds[j].EntityID == id {
				f.buf = append(f.buf, entry...)
				kept++
				break
			}
		}
	}
	binary.LittleEndian.PutUint16(f.buf, uint16(kept))
	f.ext = f.ext[:0]
	for _, fld := range ext {
		if fld.Tag != ExtTagAddTargets {
			f.ext = append(f.ext, fld)
		}
	}
	if kept > 0 {
		f.ext = append(f.ext, ExtField{Tag: ExtTagAddTargets, Data: f.buf})
	}
	return f.ext
}

// ExtGet returns the data of the first field with tag. It does not allocate; the returned slice aliases the field.
func ExtGet(ext []ExtField, tag uint8) ([]byte, bool) {
	for i := range ext {
		if ext[i].Tag == tag {
			return ext[i].Data, true
		}
	}
	return nil, false
}

// ExtSet replaces the data of the field with tag, or appends a new field, and returns the updated slice. The data slice is stored as given, not copied.
func ExtSet(ext []ExtField, tag uint8, data []byte) []ExtField {
	for i := range ext {
		if ext[i].Tag == tag {
			ext[i].Data = data
			return ext
		}
	}
	return append(ext, ExtField{Tag: tag, Data: data})
}

// ExtValid reports whether ext fits in one block (at most MaxExtFields fields and MaxExtBytes encoded bytes). Encoders drop the fields that do not fit, so producers should check this before sending data that must arrive.
func ExtValid(ext []ExtField) bool {
	if len(ext) > MaxExtFields {
		return false
	}
	size := 1
	for i := range ext {
		size += 3 + len(ext[i].Data)
	}
	return size <= MaxExtBytes
}

// appendExt appends the extension block, or nothing when ext is empty. Fields beyond MaxExtFields, or that would push the block past MaxExtBytes, are dropped.
func appendExt(buf []byte, ext []ExtField) []byte {
	if len(ext) == 0 {
		return buf
	}
	countAt := len(buf)
	buf = append(buf, 0)
	size, count := 1, 0
	for i := range ext {
		if count == MaxExtFields {
			break
		}
		f := &ext[i]
		if size+3+len(f.Data) > MaxExtBytes {
			continue
		}
		buf = append(buf, f.Tag)
		buf = binary.LittleEndian.AppendUint16(buf, uint16(len(f.Data)))
		buf = append(buf, f.Data...)
		size += 3 + len(f.Data)
		count++
	}
	if count == 0 {
		return buf[:countAt]
	}
	buf[countAt] = uint8(count)
	return buf
}

// readExt decodes an extension block into dst, reusing dst's field array and each field's Data capacity, and copying the bytes out of the packet so the fields stay valid after the packet buffer is reused.
func (r *reader) readExt(dst []ExtField) ([]ExtField, error) {
	count, err := r.readU8()
	if err != nil {
		return dst[:0], err
	}
	if int(count) > MaxExtFields {
		return dst[:0], ErrLimitExceed
	}
	if cap(dst) < int(count) {
		next := make([]ExtField, count)
		copy(next, dst[:cap(dst)])
		dst = next
	} else {
		dst = dst[:count]
	}
	size := 1
	for i := range dst {
		tag, err := r.readU8()
		if err != nil {
			return dst[:0], err
		}
		n, err := r.readU16()
		if err != nil {
			return dst[:0], err
		}
		size += 3 + int(n)
		if size > MaxExtBytes {
			return dst[:0], ErrLimitExceed
		}
		if r.remaining() < int(n) {
			return dst[:0], ErrTruncated
		}
		dst[i].Tag = tag
		dst[i].Data = append(dst[i].Data[:0], r.b[r.pos:r.pos+int(n)]...)
		r.pos += int(n)
	}
	return dst, nil
}

// cloneExtInto deep-copies src into dst, reusing dst's field array and Data capacities.
func cloneExtInto(dst, src []ExtField) []ExtField {
	if len(src) == 0 {
		return dst[:0]
	}
	if cap(dst) < len(src) {
		next := make([]ExtField, len(src))
		copy(next, dst[:cap(dst)])
		dst = next
	} else {
		dst = dst[:len(src)]
	}
	for i := range src {
		dst[i].Tag = src[i].Tag
		dst[i].Data = append(dst[i].Data[:0], src[i].Data...)
	}
	return dst
}
