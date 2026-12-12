package protocol

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Snapshot delta compression. A client that acknowledges the snapshots it decoded (MsgSnapshotAck) may receive MsgSnapshotDelta instead of MsgSnapshot: the new snapshot's MsgSnapshot encoding, XORed byte for byte with the encoding of an earlier snapshot the client acknowledged (the base) and deflated. Unchanged bytes XOR to zero runs that deflate to almost nothing, so a crowded hub shard costs a fraction of the full encoding. A server only sends deltas to a peer after that peer's first acknowledgement, so older clients (which never acknowledge) keep receiving plain snapshots, and older servers ignore the acknowledgements of newer clients.
const (
	// MsgSnapshotDelta carries one snapshot as a delta against an acknowledged base: [MsgSnapshotDelta][base tick u64][snapshot length u32][deflate(encoding XOR base)].
	MsgSnapshotDelta byte = 22
	// MsgSnapshotAck acknowledges one decoded snapshot: [MsgSnapshotAck][tick u64].
	MsgSnapshotAck byte = 23
)

// MaxSnapshotBytes bounds the MsgSnapshot encoding a delta may expand to.
const MaxSnapshotBytes = 64 << 10

const snapshotDeltaHeader = 1 + 8 + 4

var (
	errSnapshotAck   = errors.New("protocol: malformed snapshot ack")
	errSnapshotDelta = errors.New("protocol: malformed snapshot delta")
	// ErrDeltaBaseMissing reports a delta whose base snapshot the decoder does not hold (it was lost or already evicted); the snapshot is skipped and the next one the server sends against an acknowledged base decodes again.
	ErrDeltaBaseMissing = errors.New("protocol: snapshot delta base not held")
)

// EncodeSnapshotAck encodes the acknowledgement of the snapshot of tick.
func EncodeSnapshotAck(tick uint64) []byte {
	buf := make([]byte, 9)
	buf[0] = MsgSnapshotAck
	binary.LittleEndian.PutUint64(buf[1:], tick)
	return buf
}

// DecodeSnapshotAck decodes a MsgSnapshotAck payload.
func DecodeSnapshotAck(data []byte) (uint64, error) {
	if len(data) != 9 || data[0] != MsgSnapshotAck {
		return 0, errSnapshotAck
	}
	return binary.LittleEndian.Uint64(data[1:]), nil
}

// DeltaEncoder builds MsgSnapshotDelta payloads, reusing its compressor and buffers across calls. It is not safe for concurrent use.
type DeltaEncoder struct {
	fw  *flate.Writer
	out bytes.Buffer
	x   []byte
}

// AppendDelta appends to dst the MsgSnapshotDelta of cur, a MsgSnapshot encoding, against base, the MsgSnapshot encoding of tick baseTick.
func (e *DeltaEncoder) AppendDelta(dst []byte, baseTick uint64, base, cur []byte) []byte {
	e.x = append(e.x[:0], cur...)
	for i := range min(len(cur), len(base)) {
		e.x[i] ^= base[i]
	}
	e.out.Reset()
	if e.fw == nil {
		// BestSpeed: the XOR stream is mostly zero runs, where the faster levels lose little and the per-observer cost stays low.
		e.fw, _ = flate.NewWriter(&e.out, flate.BestSpeed)
	} else {
		e.fw.Reset(&e.out)
	}
	_, _ = e.fw.Write(e.x)
	_ = e.fw.Close()
	dst = append(dst, MsgSnapshotDelta)
	dst = binary.LittleEndian.AppendUint64(dst, baseTick)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(cur)))
	return append(dst, e.out.Bytes()...)
}

// DeltaBaseTick returns the base tick a MsgSnapshotDelta payload refers to.
func DeltaBaseTick(data []byte) (uint64, error) {
	if len(data) < snapshotDeltaHeader || data[0] != MsgSnapshotDelta {
		return 0, errSnapshotDelta
	}
	return binary.LittleEndian.Uint64(data[1:9]), nil
}

// DeltaDecoder expands MsgSnapshotDelta payloads, reusing its decompressor and output buffer across calls. It is not safe for concurrent use.
type DeltaDecoder struct {
	fr  io.ReadCloser
	src bytes.Reader
	out []byte
}

// Decode expands data, a MsgSnapshotDelta payload, against base (the MsgSnapshot encoding of the delta's base tick) and returns the reconstructed MsgSnapshot encoding. The result aliases the decoder's buffer and is valid until the next call.
func (d *DeltaDecoder) Decode(data, base []byte) ([]byte, error) {
	if len(data) < snapshotDeltaHeader || data[0] != MsgSnapshotDelta {
		return nil, errSnapshotDelta
	}
	n := int(binary.LittleEndian.Uint32(data[9:13]))
	if n <= 0 || n > MaxSnapshotBytes {
		return nil, fmt.Errorf("%w: length %d", errSnapshotDelta, n)
	}
	d.src.Reset(data[snapshotDeltaHeader:])
	if d.fr == nil {
		d.fr = flate.NewReader(&d.src)
	} else if err := d.fr.(flate.Resetter).Reset(&d.src, nil); err != nil {
		return nil, err
	}
	if cap(d.out) < n {
		d.out = make([]byte, n)
	}
	d.out = d.out[:n]
	if _, err := io.ReadFull(d.fr, d.out); err != nil {
		return nil, fmt.Errorf("%w: %v", errSnapshotDelta, err)
	}
	// The stream must end exactly at the declared length.
	var probe [1]byte
	if k, err := d.fr.Read(probe[:]); k != 0 || (err != nil && err != io.EOF) {
		return nil, fmt.Errorf("%w: trailing data", errSnapshotDelta)
	}
	for i := range min(n, len(base)) {
		d.out[i] ^= base[i]
	}
	if d.out[0] != MsgSnapshot {
		return nil, fmt.Errorf("%w: not a snapshot", errSnapshotDelta)
	}
	return d.out, nil
}
