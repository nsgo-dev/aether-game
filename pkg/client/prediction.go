package client

import (
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// InterpolationDelay is how far behind the newest server time the session draws everything it does not predict: other players, the boss and monsters. Entities are blended between the two buffered snapshots around (estimated server time - InterpolationDelay). At the default 30 Hz tick rate 100 ms spans three snapshot intervals, so one or two late or lost snapshots still leave a pair to blend between instead of freezing or extrapolating.
const InterpolationDelay = 100 * time.Millisecond

const (
	// Retain sequence history independently of the much shorter distance we can safely predict without server feedback.
	maxPendingInputs  = 64
	maxPredictionLead = 300 * time.Millisecond
	// interpFrames is how many snapshots the interpolation buffer keeps (400 ms at 30 Hz).
	interpFrames = 12
	// correctionTau is the time constant (seconds) of the exponential decay that blends a reconciliation error away instead of snapping the local player.
	correctionTau = 0.1
	// snapDistance is the reconciliation error (meters) past which the local player snaps to the corrected position: a teleport, a knockback or a respawn, not a prediction drift.
	snapDistance = 6.0
	// moveDeadZone mirrors the server: a move input shorter than this does not move the player.
	moveDeadZone = 0.05
)

// pendingMove is one sent but not yet acknowledged input: its sequence number and its move direction (length at most 1, zero below the dead zone).
type pendingMove struct {
	seq    uint32
	dx, dz float32
}

// predictor projects recent unacknowledged horizontal moves from the last server position. Vertical motion stays authoritative.
type predictor struct {
	moves          [maxPendingInputs]pendingMove
	head, n        int
	active         bool // the server acknowledges this player's inputs
	ackSeq         uint32
	mergedFraction float32
	speed          float32
	dt             float32
	predX          float32 // predicted position after the bounded replay
	predZ          float32
	prevX          float32 // predicted position before the newest pending input, for blending between input ticks
	prevZ          float32
	stepAt         time.Time
	errX, errZ     float32 // reconciliation error still being blended away, as of errAt
	errAt          time.Time
}

func (p *predictor) reset() { *p = predictor{} }

func newer(seq, than uint32) bool { return int32(seq-than) > 0 }

func moveDir(mx, mz float32) (float32, float32) {
	if !finite32(mx) || !finite32(mz) {
		return 0, 0
	}
	mag := float32(math.Hypot(float64(mx), float64(mz)))
	if mag <= moveDeadZone {
		return 0, 0
	}
	if mag > 1 {
		return mx / mag, mz / mag
	}
	return mx, mz
}

func finite32(v float32) bool { return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) }

// leadTicks bounds both incremental motion and replay, even after the input history wraps.
func (p *predictor) leadTicks() int {
	if p.dt <= 0 {
		return 0
	}
	return min(maxPendingInputs-1, max(1, int(math.Round(maxPredictionLead.Seconds()/float64(p.dt)))))
}

// push continues recording stops and turns during an outage, but freezes movement once the prediction budget is spent.
func (p *predictor) push(seq uint32, mx, mz float32, dt float32, now time.Time) {
	dx, dz := moveDir(mx, mz)
	if p.n == maxPendingInputs {
		p.head = (p.head + 1) % maxPendingInputs
		p.n--
	}
	p.moves[(p.head+p.n)%maxPendingInputs] = pendingMove{seq: seq, dx: dx, dz: dz}
	p.n++
	p.dt = dt
	if !p.active || p.n > p.leadTicks() {
		return
	}
	p.prevX, p.prevZ = p.predX, p.predZ
	p.predX += dx * p.speed * dt
	p.predZ += dz * p.speed * dt
	p.stepAt = now
}

// observeReceipts estimates skipped inputs over roughly 16 commands. A room applies at most one movement per tick, so a sequence advance larger than the elapsed ticks proves that some moves were skipped or merged.
func (p *predictor) observeReceipts(seq uint32, elapsed uint64) {
	count := int32(seq - p.ackSeq)
	if !p.active || count <= 0 || int(count) > min(p.n, p.leadTicks()) || elapsed == 0 || elapsed > uint64(p.leadTicks()) {
		return
	}
	skipped := float32(max(0, int(count)-int(elapsed))) / float32(count)
	weight := min(1, float32(count)/16)
	p.mergedFraction = min(0.35, p.mergedFraction+weight*(skipped-p.mergedFraction))
}

// reconcile drops acknowledged inputs and replays only the newest window. This keeps recent turns and stops ahead of movement sent before a network stall.
func (p *predictor) reconcile(ack protocol.InputAck, x, z float32, now time.Time) {
	var oldX, oldZ float32
	wasActive := p.active
	if wasActive {
		oldX, oldZ = p.display(now)
	}
	for p.n > 0 && !newer(p.moves[p.head].seq, ack.Seq) {
		p.head = (p.head + 1) % maxPendingInputs
		p.n--
	}
	p.active = true
	p.ackSeq = ack.Seq
	p.speed = ack.Speed
	p.predX, p.predZ = x, z
	p.prevX, p.prevZ = x, z
	// Discount only replayed moves, and only by 0.4 of the estimated loss. A full discount can leave the display trailing the server after release, while too little brings back the forward correction when a burst is not actually merged. Fresh input in push always gets a full step.
	step := p.speed * p.dt * (1 - 0.4*p.mergedFraction)
	for i := max(0, p.n-p.leadTicks()); i < p.n; i++ {
		m := p.moves[(p.head+i)%maxPendingInputs]
		p.prevX, p.prevZ = p.predX, p.predZ
		p.predX += m.dx * step
		p.predZ += m.dz * step
	}
	p.errX, p.errZ = 0, 0
	p.errAt = now
	if !wasActive {
		return
	}
	newX, newZ := p.display(now)
	ex, ez := oldX-newX, oldZ-newZ
	if math.Hypot(float64(ex), float64(ez)) < snapDistance {
		p.errX, p.errZ = ex, ez
	}
}

// display is the position to draw the local player at: the prediction blended across the current input tick plus the decaying reconciliation error.
func (p *predictor) display(now time.Time) (float32, float32) {
	alpha := float32(1)
	if p.dt > 0 && !p.stepAt.IsZero() {
		alpha = clamp01(float32(now.Sub(p.stepAt).Seconds()) / p.dt)
	}
	x := lerpF32(p.prevX, p.predX, alpha)
	z := lerpF32(p.prevZ, p.predZ, alpha)
	if p.errX != 0 || p.errZ != 0 {
		decay := float32(math.Exp(-math.Max(0, now.Sub(p.errAt).Seconds()) / correctionTau))
		x += p.errX * decay
		z += p.errZ * decay
	}
	return x, z
}

// yaw reports the facing of the newest pending input that moves the player (the server turns the player toward its move direction).
func (p *predictor) yaw() (float32, bool) {
	for i, start := p.n-1, max(0, p.n-p.leadTicks()); i >= start; i-- {
		m := p.moves[(p.head+i)%maxPendingInputs]
		if m.dx != 0 || m.dz != 0 {
			return float32(math.Atan2(float64(m.dx), float64(m.dz))), true
		}
	}
	return 0, false
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ---- interpolation buffer ----

type entPos struct {
	id      uint32
	x, y, z float32
	yaw     float32
}

// posFrame is the positions of one buffered snapshot.
type posFrame struct {
	tick    uint64
	boss    entPos
	players []entPos
	adds    []entPos
}

// interpBuffer keeps the positions of the latest snapshots and an estimate of the server clock, and blends entities at (server time - InterpolationDelay).
type interpBuffer struct {
	frames   [interpFrames]posFrame
	next, n  int
	epoch    time.Time
	clockOff float64 // seconds: local receive time minus server tick time, tracking the fastest delivery seen
	hasClock bool
}

func (b *interpBuffer) reset() {
	for i := range b.frames {
		b.frames[i].tick = 0
		b.frames[i].players = b.frames[i].players[:0]
		b.frames[i].adds = b.frames[i].adds[:0]
	}
	b.next, b.n = 0, 0
	b.hasClock = false
}

// record buffers snap, received at now, and updates the server clock estimate. tickDur is the room's tick length.
func (b *interpBuffer) record(snap *protocol.Snapshot, now time.Time, tickDur time.Duration) {
	if b.n > 0 {
		if newest := b.frames[(b.next+interpFrames-1)%interpFrames].tick; snap.Tick <= newest {
			return
		}
	}
	if b.epoch.IsZero() {
		b.epoch = now
	}
	off := now.Sub(b.epoch).Seconds() - float64(snap.Tick)*tickDur.Seconds()
	switch {
	case !b.hasClock || off < b.clockOff:
		// The fastest delivery so far bounds the latency from below.
		b.clockOff = off
		b.hasClock = true
	default:
		// Drift slowly toward later deliveries so a lasting latency increase or clock skew is followed without chasing single late packets.
		b.clockOff += (off - b.clockOff) / 64
	}
	f := &b.frames[b.next]
	f.tick = snap.Tick
	f.boss = entPos{id: snap.Boss.EntityID, x: snap.Boss.X, y: snap.Boss.Y, z: snap.Boss.Z, yaw: snap.Boss.Yaw}
	f.players = f.players[:0]
	for i := range snap.Players {
		pl := &snap.Players[i]
		f.players = append(f.players, entPos{id: uint32(pl.PeerID), x: pl.X, y: pl.Y, z: pl.Z, yaw: pl.Yaw})
	}
	f.adds = f.adds[:0]
	for i := range snap.Adds {
		a := &snap.Adds[i]
		f.adds = append(f.adds, entPos{id: a.EntityID, x: a.X, y: a.Y, z: a.Z, yaw: a.Yaw})
	}
	b.next = (b.next + 1) % interpFrames
	b.n = min(b.n+1, interpFrames)
}

// bracket returns the two buffered frames around the render time of now and the blend factor between them. With a single frame, or a render time outside the buffer, both frames are the nearest one.
func (b *interpBuffer) bracket(now time.Time, tickDur time.Duration) (*posFrame, *posFrame, float32, bool) {
	if b.n == 0 || !b.hasClock {
		return nil, nil, 0, false
	}
	renderSec := now.Sub(b.epoch).Seconds() - b.clockOff - InterpolationDelay.Seconds()
	renderTick := renderSec / tickDur.Seconds()
	oldest := &b.frames[(b.next+interpFrames-b.n)%interpFrames]
	if renderTick <= float64(oldest.tick) {
		return oldest, oldest, 0, true
	}
	for i := 1; i < b.n; i++ {
		from := &b.frames[(b.next+interpFrames-b.n+i-1)%interpFrames]
		to := &b.frames[(b.next+interpFrames-b.n+i)%interpFrames]
		if renderTick <= float64(to.tick) {
			span := float64(to.tick - from.tick)
			return from, to, float32((renderTick - float64(from.tick)) / span), true
		}
	}
	newest := &b.frames[(b.next+interpFrames-1)%interpFrames]
	return newest, newest, 0, true
}

func findPos(list []entPos, id uint32) (entPos, bool) {
	for i := range list {
		if list[i].id == id {
			return list[i], true
		}
	}
	return entPos{}, false
}

// blend returns the position of entity id at alpha between frames a and b. An entity missing from a takes its position in b; missing from both, ok is false.
func blend(a, b []entPos, id uint32, alpha float32) (entPos, bool) {
	pb, okB := findPos(b, id)
	pa, okA := findPos(a, id)
	switch {
	case okA && okB:
		return entPos{id: id, x: lerpF32(pa.x, pb.x, alpha), y: lerpF32(pa.y, pb.y, alpha), z: lerpF32(pa.z, pb.z, alpha), yaw: lerpAngle(pa.yaw, pb.yaw, alpha)}, true
	case okB:
		return pb, true
	case okA:
		return pa, true
	}
	return entPos{}, false
}
