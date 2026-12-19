package toonchar

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

// BossAnimState is the action a boss model plays. The client derives it from the authoritative boss snapshot (apps/client/anim_states.go): a cast in progress, a phase change, a blow it just landed, zero health.
type BossAnimState uint8

const (
	BossAnimIdle   BossAnimState = iota // hovering or standing between actions
	BossAnimAttack                      // a melee blow (wind-up, strike, recovery)
	BossAnimCast                        // channelling a named spell (BossSnapshot.CastName)
	BossAnimPhase                       // the burst of a phase transition (BossSnapshot.Phase changed, or a World Boss enraging)
	BossAnimDeath                       // collapse at zero health
	BossAnimStateCount
)

// String names the state for logs and test failures.
func (s BossAnimState) String() string {
	switch s {
	case BossAnimIdle:
		return "idle"
	case BossAnimAttack:
		return "attack"
	case BossAnimCast:
		return "cast"
	case BossAnimPhase:
		return "phase"
	case BossAnimDeath:
		return "death"
	}
	return "unknown"
}

// BossPartRole is what a movable part of a boss model is, which decides how each clip moves it. Paired roles name the side: L is the part on +X, R the part on -X.
type BossPartRole uint8

const (
	BossPartHead  BossPartRole = iota // head, hood or neck and head
	BossPartArmL                      // arm, weapon arm or held prop on +X
	BossPartArmR                      // arm, weapon arm or held prop on -X
	BossPartWingL                     // wing, vane, fin or shoulder spire on +X
	BossPartWingR                     // wing, vane, fin or shoulder spire on -X
	BossPartTail                      // tail behind the body
	BossPartLegL                      // leg or legs on +X
	BossPartLegR                      // leg or legs on -X
	BossPartBase                      // robe hem, train or pedestal that sways
	BossPartSpire                     // the spinning spire a construct hovers on
	BossPartHalo                      // a disc or ring behind the head that turns about its face
	BossPartRoleCount
)

// BossPartDesc is one movable part of a boss model. Region and Pivot are in coordinates normalized to the model's bounds: 0 is the minimum and 1 the maximum of the mesh on each axis (X right, Y up, Z front), so a descriptor survives the -center and -ground recentering of `kiln sculpt`.
type BossPartDesc struct {
	Role BossPartRole
	// Vertices inside [Min, Max] follow the part fully; the weight falls to zero over Feather (normalized) outside it. In a BossRigDesc.RigidPieces rig the region instead takes the connected pieces of the mesh that lie wholly inside it.
	Min, Max math3d.Vec3
	Feather  float32
	// Pivot is the joint the part turns about.
	Pivot math3d.Vec3
	// Swing scales how far the clips move the part (rotation and offset); zero means 1. A part fused into the body's surface by a narrow joint swings less so the joint bends instead of tearing. Leave it at 1 for a spire or halo: their looping clips spin whole turns.
	Swing float32
}

// BossRigDesc describes how a boss model moves: its parts and the point it topples about when it dies.
type BossRigDesc struct {
	// Parts lists the moving parts; parts with the same Role, Pivot and Swing are regions of one part and drive one bone.
	Parts []BossPartDesc
	// RootPivot (normalized) is where the whole body turns about; the death collapse rotates about it.
	RootPivot math3d.Vec3
	// FallSideways makes the death clip roll the body onto its side instead of toppling it forward, for long four-legged bodies.
	FallSideways bool
	// RigidPieces skins every connected piece of the mesh wholly to the first part whose region holds the whole piece, or to the body: for models assembled from separate closed pieces (Kiln CAD), where no triangle should ever straddle two bones.
	RigidPieces bool
	// Blend is the half-width, as a fraction of the model's height and measured along the surface, of the band where a part's weight blends into the body across its region's boundary: vertices farther inside follow the part fully, those farther outside not at all. On a model sculpted as one surface it spreads each joint's bend over the joint instead of over the one ring of triangles the boundary cuts, without bleeding into nearby geometry the way a wider Feather does.
	Blend float32
}

// BossMaxParts caps the parts of one boss rig; with the body bone the skin palette holds BossMaxParts+1 joints.
const BossMaxParts = 8

// BossRig is a boss model's skeleton: bone 0 is the body, then one bone per distinct part (parts sharing role, pivot and swing share a bone), in the order they first appear in Parts. Pivots are in mesh coordinates.
type BossRig struct {
	Desc      BossRigDesc
	pivots    []math3d.Vec3
	roles     []BossPartRole
	swings    []float32
	rootPivot math3d.Vec3
	height    float32
}

// JointCount is the number of skin joints the rig drives.
func (r *BossRig) JointCount() int { return 1 + len(r.roles) }

// Height is the model's height in mesh units; clip translations are fractions of it.
func (r *BossRig) Height() float32 { return r.height }

// HasRole reports whether some part of the rig plays role.
func (r *BossRig) HasRole(role BossPartRole) bool {
	for _, x := range r.roles {
		if x == role {
			return true
		}
	}
	return false
}

// ClipFor returns the clip the rig plays for state; every state has one.
func (r *BossRig) ClipFor(state BossAnimState) *BossClip {
	if state == BossAnimDeath && r.Desc.FallSideways {
		return bossClipDeathSide
	}
	if int(state) < len(bossClips) {
		return bossClips[state]
	}
	return bossClips[BossAnimIdle]
}

// NewBossRig builds the rig of desc for a model whose vertices are positions, drawn as the triangle list indices (nil for a point cloud), and returns it with the per-vertex skin joints and weights (four influences, the body last).
//
// Kiln CAD models are assemblies of separate closed pieces (a shard, a ring, an arm plate): with desc.RigidPieces each piece turns rigidly with one bone, so no piece is ever pulled apart. Sculpted models are one welded surface; there the region weights blend across each joint over desc.Blend along the surface.
func NewBossRig(desc BossRigDesc, positions []math3d.Vec3, indices []uint32) (*BossRig, [][4]uint16, []math3d.Vec4) {
	if len(desc.Parts) > BossMaxParts {
		desc.Parts = desc.Parts[:BossMaxParts]
	}
	lo := math3d.Vec3{X: float32(math.MaxFloat32), Y: float32(math.MaxFloat32), Z: float32(math.MaxFloat32)}
	hi := lo.Neg()
	for _, p := range positions {
		lo, hi = lo.Min(p), hi.Max(p)
	}
	if len(positions) == 0 {
		lo, hi = math3d.Vec3{}, math3d.Vec3{X: 1, Y: 1, Z: 1}
	}
	size := hi.Sub(lo)
	size = math3d.Vec3{X: max(size.X, 1e-4), Y: max(size.Y, 1e-4), Z: max(size.Z, 1e-4)}
	denorm := func(n math3d.Vec3) math3d.Vec3 { return lo.Add(n.Mul(size)) }

	rig := &BossRig{Desc: desc, rootPivot: denorm(desc.RootPivot), height: size.Y}
	// partBone is the bone (0-based, before the body) each part drives. Parts with the same role, pivot and swing are one bone: an odd-shaped part (an arm and the staff it holds) is listed as several regions.
	partBone := make([]int, len(desc.Parts))
	var firstPart []int
	for pi, p := range desc.Parts {
		partBone[pi] = -1
		for b, fp := range firstPart {
			if q := desc.Parts[fp]; q.Role == p.Role && q.Pivot == p.Pivot && q.Swing == p.Swing {
				partBone[pi] = b
				break
			}
		}
		if partBone[pi] >= 0 {
			continue
		}
		partBone[pi] = len(firstPart)
		firstPart = append(firstPart, pi)
		rig.pivots = append(rig.pivots, denorm(p.Pivot))
		rig.roles = append(rig.roles, p.Role)
		swing := p.Swing
		if swing == 0 {
			swing = 1
		}
		rig.swings = append(rig.swings, swing)
	}

	// Weld the vertices material and UV seams split (same position, one surface point), then join the welded vertices of every triangle into pieces.
	weld := make([]int32, len(positions))
	firstAt := make(map[math3d.Vec3]int32, len(positions))
	for vi, p := range positions {
		w, ok := firstAt[p]
		if !ok {
			w = int32(vi)
			firstAt[p] = w
		}
		weld[vi] = w
	}
	piece := make([]int32, len(positions))
	for i := range piece {
		piece[i] = int32(i)
	}
	root := func(x int32) int32 {
		for piece[x] != x {
			piece[x] = piece[piece[x]]
			x = piece[x]
		}
		return x
	}
	var tris [][3]int32
	for t := 0; t+2 < len(indices); t += 3 {
		a, b, c := indices[t], indices[t+1], indices[t+2]
		if int(max(a, b, c)) >= len(positions) {
			continue
		}
		tri := [3]int32{weld[a], weld[b], weld[c]}
		tris = append(tris, tri)
		ra := root(tri[0])
		piece[root(tri[1])] = ra
		piece[root(tri[2])] = ra
	}
	norm := func(vi int) math3d.Vec3 { return positions[vi].Sub(lo).Div(size) }
	// rigidPart maps a piece (its root vertex) to the first part whose region holds the whole piece; pieces no region holds stay with the body.
	rigidPart := map[int32]int{}
	if desc.RigidPieces {
		pieceLo, pieceHi := map[int32]math3d.Vec3{}, map[int32]math3d.Vec3{}
		for vi := range positions {
			r, n := root(weld[vi]), norm(vi)
			if l, ok := pieceLo[r]; ok {
				pieceLo[r], pieceHi[r] = l.Min(n), pieceHi[r].Max(n)
			} else {
				pieceLo[r], pieceHi[r] = n, n
			}
		}
		for r, l := range pieceLo {
			h := pieceHi[r]
			for pi, part := range desc.Parts {
				if l.X >= part.Min.X && l.Y >= part.Min.Y && l.Z >= part.Min.Z && h.X <= part.Max.X && h.Y <= part.Max.Y && h.Z <= part.Max.Z {
					rigidPart[r] = pi
					break
				}
			}
		}
	}

	// Bone weights of every welded vertex (a bone takes the strongest of its regions), then blended along the surface across each region's boundary (desc.Blend).
	np := len(firstPart)
	pw := make([]float32, len(positions)*np)
	for vi := range positions {
		if weld[vi] != int32(vi) {
			continue
		}
		if desc.RigidPieces {
			if pi, ok := rigidPart[root(int32(vi))]; ok {
				pw[vi*np+partBone[pi]] = 1
			}
			continue
		}
		n := norm(vi)
		for pi, part := range desc.Parts {
			k := vi*np + partBone[pi]
			pw[k] = max(pw[k], boxFalloff(n, part.Min, part.Max, part.Feather))
		}
	}
	if half := desc.Blend * size.Y; half > 0 && np > 0 && len(tris) > 0 {
		type edge struct {
			a, b int32
			l    float32
		}
		edges := make([]edge, 0, 3*len(tris))
		for _, tri := range tris {
			for e := range 3 {
				a, b := tri[e], tri[(e+1)%3]
				edges = append(edges, edge{a, b, positions[a].Dist(positions[b])})
			}
		}
		dist := make([]float32, len(positions))
		inside := make([]bool, len(positions))
		for b := range np {
			// dist is the distance along the surface to the region's boundary, which crosses every edge between an inside and an outside vertex half way, measured out to the band's half-width on both sides.
			for v := range dist {
				dist[v] = half
				inside[v] = pw[v*np+b] >= 0.5
			}
			for _, e := range edges {
				if inside[e.a] != inside[e.b] {
					dist[e.a] = min(dist[e.a], e.l/2)
					dist[e.b] = min(dist[e.b], e.l/2)
				}
			}
			for changed := true; changed; {
				changed = false
				for _, e := range edges {
					if inside[e.a] != inside[e.b] {
						continue
					}
					if d := dist[e.a] + e.l; d < dist[e.b] {
						dist[e.b], changed = d, true
					} else if d := dist[e.b] + e.l; d < dist[e.a] {
						dist[e.a], changed = d, true
					}
				}
			}
			// Across the band the weight rises evenly from none half a band outside the boundary to full half a band inside it.
			for v := range dist {
				if dist[v] >= half {
					continue
				}
				s := dist[v]
				if !inside[v] {
					s = -s
				}
				pw[v*np+b] = smoothstep01(-half, half, s)
			}
		}
	}

	joints := make([][4]uint16, len(positions))
	weights := make([]math3d.Vec4, len(positions))
	for vi := range positions {
		src := int(weld[vi]) * np
		// The three strongest bones share the vertex with the body.
		var top [3]struct {
			bone uint16
			w    float32
		}
		for pi := range np {
			w := pw[src+pi]
			if w <= 1e-3 {
				continue
			}
			for k := range top {
				if w > top[k].w {
					copy(top[k+1:], top[k:len(top)-1])
					top[k].bone, top[k].w = uint16(pi+1), w
					break
				}
			}
		}
		sum := top[0].w + top[1].w + top[2].w
		if sum > 1 {
			for k := range top {
				top[k].w /= sum
			}
			sum = 1
		}
		joints[vi] = [4]uint16{top[0].bone, top[1].bone, top[2].bone, 0}
		weights[vi] = math3d.Vec4{X: top[0].w, Y: top[1].w, Z: top[2].w, W: 1 - sum}
	}
	return rig, joints, weights
}

// boxFalloff is 1 inside [lo, hi] and falls smoothly to 0 at feather outside it on any axis.
func boxFalloff(n, lo, hi math3d.Vec3, feather float32) float32 {
	axis := func(v, a, b float32) float32 {
		d := float32(0)
		if v < a {
			d = a - v
		} else if v > b {
			d = v - b
		}
		if d <= 0 {
			return 1
		}
		if feather <= 0 {
			return 0
		}
		return 1 - smoothstep01(0, feather, d)
	}
	return axis(n.X, lo.X, hi.X) * axis(n.Y, lo.Y, hi.Y) * axis(n.Z, lo.Z, hi.Z)
}

// BossJointKey is one joint's offset in a clip key: Euler rotation (radians, applied X then Y then Z about the joint's pivot) and translation as a fraction of the model's height.
type BossJointKey struct {
	Rot [3]float32
	Pos [3]float32
}

// BossKey is one keyframe of a boss clip: the body (Root) and every part role at time T seconds.
type BossKey struct {
	T     float32
	Root  BossJointKey
	Parts [BossPartRoleCount]BossJointKey
}

// BossClip is a keyframed boss animation, linearly interpolated between keys. A looping clip's last key matches its first.
type BossClip struct {
	Name     string
	Duration float32
	Loop     bool
	Keys     []BossKey
}

// bossPose is a sampled clip: the body and one offset per role.
type bossPose struct {
	root  BossJointKey
	parts [BossPartRoleCount]BossJointKey
}

func lerpJointKey(a, b BossJointKey, t float32) BossJointKey {
	var out BossJointKey
	for i := range 3 {
		out.Rot[i] = a.Rot[i] + (b.Rot[i]-a.Rot[i])*t
		out.Pos[i] = a.Pos[i] + (b.Pos[i]-a.Pos[i])*t
	}
	return out
}

func lerpBossPose(a, b bossPose, t float32) bossPose {
	out := bossPose{root: lerpJointKey(a.root, b.root, t)}
	for i := range out.parts {
		out.parts[i] = lerpJointKey(a.parts[i], b.parts[i], t)
	}
	return out
}

// sample evaluates the clip at tSec seconds, wrapping a looping clip and holding a one-shot clip's last key.
func (c *BossClip) sample(tSec float32) bossPose {
	if c == nil || len(c.Keys) == 0 {
		return bossPose{}
	}
	if c.Loop && c.Duration > 0 {
		tSec -= c.Duration * float32(math.Floor(float64(tSec/c.Duration)))
	}
	keys := c.Keys
	if tSec <= keys[0].T {
		return bossPose{root: keys[0].Root, parts: keys[0].Parts}
	}
	for i := 1; i < len(keys); i++ {
		if tSec <= keys[i].T {
			a, b := keys[i-1], keys[i]
			f := (tSec - a.T) / max(b.T-a.T, 1e-5)
			return lerpBossPose(bossPose{root: a.Root, parts: a.Parts}, bossPose{root: b.Root, parts: b.Parts}, f)
		}
	}
	last := keys[len(keys)-1]
	return bossPose{root: last.Root, parts: last.Parts}
}

// Sample reports the clip's offset for role at tSec, for tests and tools.
func (c *BossClip) Sample(role BossPartRole, tSec float32) BossJointKey {
	return c.sample(tSec).parts[role]
}

// SampleRoot reports the clip's body offset at tSec.
func (c *BossClip) SampleRoot(tSec float32) BossJointKey {
	return c.sample(tSec).root
}

// bossCrossfadeSec is how long a boss blends from the pose it was in to a new state's clip.
const bossCrossfadeSec = 0.25

// BossAnimator plays a boss rig's clips and writes its skin matrices.
type BossAnimator struct {
	rig       *BossRig
	state     BossAnimState
	started   bool
	last      bossPose
	from      bossPose
	fadeT     float32
	skin      []math3d.Mat4
	lastClip  *BossClip
	lastState float32
}

// NewBossAnimator allocates an animator for rig.
func NewBossAnimator(rig *BossRig) *BossAnimator {
	return &BossAnimator{rig: rig, skin: make([]math3d.Mat4, rig.JointCount()), fadeT: bossCrossfadeSec}
}

// Clip is the clip the animator played on its last Update.
func (a *BossAnimator) Clip() *BossClip { return a.lastClip }

// Update plays state, stateSec seconds after it began, and returns the world-space skin matrices of the rig for a model placed by world.
func (a *BossAnimator) Update(state BossAnimState, stateSec float32, dt time.Duration, world math3d.Mat4) []math3d.Mat4 {
	clip := a.rig.ClipFor(state)
	pose := clip.sample(stateSec)
	if !a.started {
		a.started, a.state, a.from = true, state, pose
		a.fadeT = bossCrossfadeSec
	} else if state != a.state {
		a.state, a.from, a.fadeT = state, a.last, 0
	}
	if a.fadeT < bossCrossfadeSec {
		a.fadeT += max(float32(dt.Seconds()), 0)
		pose = lerpBossPose(a.from, pose, smoothstep01(0, bossCrossfadeSec, a.fadeT))
	}
	a.last, a.lastClip, a.lastState = pose, clip, stateSec
	a.rig.skinMatrices(pose, world, a.skin)
	return a.skin
}

// jointMat is T(pos) · T(pivot) · R · T(-pivot) for one joint key; positions scale by the model height h.
func jointMat(k BossJointKey, pivot math3d.Vec3, h float32) math3d.Mat4 {
	rot := math3d.QuatFromEulerXYZ(k.Rot[0], k.Rot[1], k.Rot[2]).ToMat4()
	off := math3d.Vec3{X: k.Pos[0] * h, Y: k.Pos[1] * h, Z: k.Pos[2] * h}
	return math3d.Translate(off.Add(pivot)).Mul(rot).Mul(math3d.Translate(pivot.Neg()))
}

func (r *BossRig) skinMatrices(p bossPose, world math3d.Mat4, dst []math3d.Mat4) {
	body := world.Mul(jointMat(p.root, r.rootPivot, r.height))
	dst[0] = body
	for i, role := range r.roles {
		k := p.parts[role]
		for a := range 3 {
			k.Rot[a] *= r.swings[i]
			k.Pos[a] *= r.swings[i]
		}
		dst[i+1] = body.Mul(jointMat(k, r.pivots[i], r.height))
	}
}

// SkinMatrices returns the mesh-space skin matrices of the rig posed by clip at tSec (world = identity), for tests and tools.
func (r *BossRig) SkinMatrices(clip *BossClip, tSec float32) []math3d.Mat4 {
	out := make([]math3d.Mat4, r.JointCount())
	r.skinMatrices(clip.sample(tSec), math3d.Mat4Identity(), out)
	return out
}

// BossClips returns the clip of every state for a rig that topples forward, indexed by BossAnimState.
func BossClips() [BossAnimStateCount]*BossClip { return bossClips }

// ---- Clip authoring ----

// bk is one authored key: the body offset and the offsets of the roles it moves.
type bk struct {
	t     float32
	root  BossJointKey
	parts map[BossPartRole]BossJointKey
}

func rot(x, y, z float32) BossJointKey { return BossJointKey{Rot: [3]float32{x, y, z}} }

func rotPos(x, y, z, px, py, pz float32) BossJointKey {
	return BossJointKey{Rot: [3]float32{x, y, z}, Pos: [3]float32{px, py, pz}}
}

func buildBossClip(name string, loop bool, keys ...bk) *BossClip {
	c := &BossClip{Name: name, Loop: loop}
	for _, k := range keys {
		key := BossKey{T: k.t, Root: k.root}
		for role, jk := range k.parts {
			key.Parts[role] = jk
		}
		c.Keys = append(c.Keys, key)
	}
	c.Duration = keys[len(keys)-1].t
	return c
}

const twoPi = 2 * math.Pi

var (
	bossClipIdle = buildBossClip("boss_idle", true,
		bk{0, rot(0, 0, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, 0, 0), BossPartArmL: rot(0, 0, 0.05), BossPartArmR: rot(0, 0, -0.05), BossPartTail: rot(0.05, 0, 0)}},
		bk{0.75, rotPos(0.02, 0, 0, 0, 0.012, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, 0.12, 0), BossPartArmL: rot(-0.06, 0, 0.1), BossPartArmR: rot(0.06, 0, 0), BossPartWingL: rot(0, 0, 0.15), BossPartWingR: rot(0, 0, -0.15), BossPartTail: rot(0.05, 0.25, 0), BossPartBase: rot(0, 0, 0.03), BossPartSpire: rot(0, math.Pi/2, 0), BossPartHalo: rot(0, 0, math.Pi/2)}},
		bk{1.5, rot(0, 0, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, 0, 0), BossPartArmL: rot(0, 0, 0.05), BossPartArmR: rot(0, 0, -0.05), BossPartTail: rot(0.05, 0, 0), BossPartSpire: rot(0, math.Pi, 0), BossPartHalo: rot(0, 0, math.Pi)}},
		bk{2.25, rotPos(0, 0, 0, 0, -0.008, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, -0.12, 0), BossPartArmL: rot(0.06, 0, 0), BossPartArmR: rot(-0.06, 0, -0.1), BossPartWingL: rot(0, 0, -0.08), BossPartWingR: rot(0, 0, 0.08), BossPartTail: rot(0.05, -0.25, 0), BossPartBase: rot(0, 0, -0.03), BossPartSpire: rot(0, 1.5*math.Pi, 0), BossPartHalo: rot(0, 0, 1.5*math.Pi)}},
		bk{3.0, rot(0, 0, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, 0, 0), BossPartArmL: rot(0, 0, 0.05), BossPartArmR: rot(0, 0, -0.05), BossPartTail: rot(0.05, 0, 0), BossPartSpire: rot(0, twoPi, 0), BossPartHalo: rot(0, 0, twoPi)}},
	)
	// The attack winds up (body back, arms and tail raised), strikes (body lunges forward, arms slam down and forward, head snaps down) and recovers.
	bossClipAttack = buildBossClip("boss_attack", false,
		bk{0, rot(0, 0, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, 0, 0), BossPartArmL: rot(0, 0, 0.05), BossPartArmR: rot(0, 0, -0.05), BossPartTail: rot(0.05, 0, 0)}},
		bk{0.35, rotPos(-0.1, 0, 0, 0, 0.01, -0.02), map[BossPartRole]BossJointKey{BossPartHead: rot(-0.25, 0, 0), BossPartArmL: rot(0.4, 0, 0.9), BossPartArmR: rot(0.4, 0, -0.9), BossPartWingL: rot(0, 0, 0.4), BossPartWingR: rot(0, 0, -0.4), BossPartTail: rot(0.4, 0.5, 0), BossPartLegL: rotPos(0.15, 0, 0, 0, 0.03, 0), BossPartLegR: rot(-0.1, 0, 0), BossPartBase: rot(-0.05, 0, 0), BossPartSpire: rot(0, 2.0, 0), BossPartHalo: rot(0, 0, 0.5)}},
		bk{0.55, rotPos(0.18, 0, 0, 0, -0.01, 0.07), map[BossPartRole]BossJointKey{BossPartHead: rot(0.3, 0, 0), BossPartArmL: rot(-1.3, 0, 0.3), BossPartArmR: rot(-1.3, 0, -0.3), BossPartWingL: rot(0, 0, -0.2), BossPartWingR: rot(0, 0, 0.2), BossPartTail: rot(-0.1, -0.6, 0), BossPartLegL: rot(-0.3, 0, 0), BossPartLegR: rot(0.2, 0, 0), BossPartBase: rot(0.1, 0, 0), BossPartSpire: rot(0, 5.5, 0), BossPartHalo: rot(0, 0, 2.5)}},
		bk{0.8, rotPos(0.08, 0, 0, 0, 0, 0.04), map[BossPartRole]BossJointKey{BossPartHead: rot(0.12, 0, 0), BossPartArmL: rot(-0.5, 0, 0.15), BossPartArmR: rot(-0.5, 0, -0.15), BossPartTail: rot(0.1, -0.2, 0), BossPartLegL: rot(-0.1, 0, 0), BossPartLegR: rot(0.05, 0, 0), BossPartBase: rot(0.04, 0, 0), BossPartSpire: rot(0, 6.0, 0), BossPartHalo: rot(0, 0, 3.0)}},
		bk{1.1, rot(0, 0, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, 0, 0), BossPartArmL: rot(0, 0, 0.05), BossPartArmR: rot(0, 0, -0.05), BossPartTail: rot(0.05, 0, 0), BossPartSpire: rot(0, twoPi, 0), BossPartHalo: rot(0, 0, math.Pi)}},
	)
	// The cast lifts the body off the ground, raises both arms and the wings wide and throws the head back while the spire and halo spin fast.
	bossClipCast = buildBossClip("boss_cast", true,
		bk{0, rotPos(-0.08, 0, 0, 0, 0.04, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(-0.3, 0, 0), BossPartArmL: rot(-0.4, 0, 1.1), BossPartArmR: rot(-0.4, 0, -1.1), BossPartWingL: rot(0, 0, 0.5), BossPartWingR: rot(0, 0, -0.5), BossPartTail: rot(0.35, 0, 0)}},
		bk{0.4, rotPos(-0.08, 0, 0, 0, 0.055, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(-0.34, 0, 0), BossPartArmL: rot(-0.4, 0, 1.25), BossPartArmR: rot(-0.4, 0, -1.25), BossPartWingL: rot(0, 0, 0.65), BossPartWingR: rot(0, 0, -0.65), BossPartTail: rot(0.45, 0, 0), BossPartBase: rot(0, 0, 0.04), BossPartSpire: rot(0, math.Pi, 0), BossPartHalo: rot(0, 0, math.Pi/2)}},
		bk{0.8, rotPos(-0.08, 0, 0, 0, 0.04, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(-0.3, 0, 0), BossPartArmL: rot(-0.4, 0, 1.1), BossPartArmR: rot(-0.4, 0, -1.1), BossPartWingL: rot(0, 0, 0.5), BossPartWingR: rot(0, 0, -0.5), BossPartTail: rot(0.35, 0, 0), BossPartSpire: rot(0, twoPi, 0), BossPartHalo: rot(0, 0, math.Pi)}},
		bk{1.2, rotPos(-0.08, 0, 0, 0, 0.055, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(-0.34, 0, 0), BossPartArmL: rot(-0.4, 0, 1.25), BossPartArmR: rot(-0.4, 0, -1.25), BossPartWingL: rot(0, 0, 0.65), BossPartWingR: rot(0, 0, -0.65), BossPartTail: rot(0.45, 0, 0), BossPartBase: rot(0, 0, -0.04), BossPartSpire: rot(0, 3*math.Pi, 0), BossPartHalo: rot(0, 0, 1.5*math.Pi)}},
		bk{1.6, rotPos(-0.08, 0, 0, 0, 0.04, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(-0.3, 0, 0), BossPartArmL: rot(-0.4, 0, 1.1), BossPartArmR: rot(-0.4, 0, -1.1), BossPartWingL: rot(0, 0, 0.5), BossPartWingR: rot(0, 0, -0.5), BossPartTail: rot(0.35, 0, 0), BossPartSpire: rot(0, 2*twoPi, 0), BossPartHalo: rot(0, 0, twoPi)}},
	)
	// The phase transition crouches, then bursts upward with a full turn, arms flung wide, wings flared and head thrown back, and settles.
	bossClipPhase = buildBossClip("boss_phase", false,
		bk{0, rot(0, 0, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, 0, 0), BossPartArmL: rot(0, 0, 0.05), BossPartArmR: rot(0, 0, -0.05), BossPartTail: rot(0.05, 0, 0)}},
		bk{0.4, rotPos(0.22, 0, 0, 0, -0.05, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.35, 0, 0), BossPartArmL: rot(-0.5, 0, -0.1), BossPartArmR: rot(-0.5, 0, 0.1), BossPartWingL: rot(0, 0, -0.3), BossPartWingR: rot(0, 0, 0.3), BossPartTail: rot(-0.1, 0, 0), BossPartLegL: rot(-0.2, 0, 0), BossPartLegR: rot(-0.2, 0, 0), BossPartBase: rot(0.1, 0, 0), BossPartSpire: rot(0, 1.0, 0), BossPartHalo: rot(0, 0, 0.5)}},
		bk{0.75, rotPos(-0.25, math.Pi, 0, 0, 0.09, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(-0.5, 0, 0), BossPartArmL: rot(0.2, 0, 1.45), BossPartArmR: rot(0.2, 0, -1.45), BossPartWingL: rot(0, 0, 0.9), BossPartWingR: rot(0, 0, -0.9), BossPartTail: rot(0.6, 0, 0), BossPartLegL: rot(0.15, 0, 0), BossPartLegR: rot(0.15, 0, 0), BossPartBase: rot(-0.1, 0, 0), BossPartSpire: rot(0, twoPi, 0), BossPartHalo: rot(0, 0, 4.0)}},
		bk{1.1, rotPos(-0.1, twoPi, 0, 0, 0.06, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(-0.3, 0, 0), BossPartArmL: rot(0.1, 0, 1.2), BossPartArmR: rot(0.1, 0, -1.2), BossPartWingL: rot(0, 0, 0.7), BossPartWingR: rot(0, 0, -0.7), BossPartTail: rot(0.4, 0, 0), BossPartSpire: rot(0, 2*twoPi, 0), BossPartHalo: rot(0, 0, 6.0)}},
		bk{1.8, rot(0, twoPi, 0), map[BossPartRole]BossJointKey{BossPartHead: rot(0.04, 0, 0), BossPartArmL: rot(0, 0, 0.05), BossPartArmR: rot(0, 0, -0.05), BossPartTail: rot(0.05, 0, 0), BossPartSpire: rot(0, 2*twoPi, 0), BossPartHalo: rot(0, 0, twoPi)}},
	)
	bossDeathParts = []map[BossPartRole]BossJointKey{
		{BossPartHead: rot(0.04, 0, 0), BossPartArmL: rot(0, 0, 0.05), BossPartArmR: rot(0, 0, -0.05), BossPartTail: rot(0.05, 0, 0)},
		{BossPartHead: rot(-0.4, 0, 0), BossPartArmL: rot(0.3, 0, 0.6), BossPartArmR: rot(0.3, 0, -0.6), BossPartWingL: rot(0, 0, 0.3), BossPartWingR: rot(0, 0, -0.3), BossPartTail: rot(0.3, 0, 0), BossPartLegL: rot(0.2, 0, 0), BossPartLegR: rot(-0.2, 0, 0), BossPartBase: rot(-0.05, 0, 0), BossPartSpire: rot(0, 1.0, 0), BossPartHalo: rot(0, 0, 0.2)},
		{BossPartHead: rot(0.2, 0, 0), BossPartArmL: rot(-0.6, 0, 0.2), BossPartArmR: rot(-0.6, 0, -0.2), BossPartWingL: rot(0, 0, -0.4), BossPartWingR: rot(0, 0, 0.4), BossPartTail: rot(-0.2, 0, 0), BossPartLegL: rot(-0.4, 0, 0), BossPartLegR: rot(-0.5, 0, 0), BossPartBase: rot(0.1, 0, 0), BossPartSpire: rot(0, 1.6, 0), BossPartHalo: rotPos(0, 0, 0.3, 0, -0.02, 0)},
		{BossPartHead: rot(0.6, 0, 0), BossPartArmL: rot(-1.0, 0, -0.1), BossPartArmR: rot(-1.0, 0, 0.1), BossPartWingL: rot(0, 0, -0.7), BossPartWingR: rot(0, 0, 0.7), BossPartTail: rot(-0.4, 0, 0), BossPartLegL: rot(-0.8, 0, 0), BossPartLegR: rot(-0.9, 0, 0), BossPartBase: rot(0.2, 0, 0), BossPartSpire: rot(0, 1.8, 0), BossPartHalo: rotPos(0, 0, 0.3, 0, -0.06, 0)},
		{BossPartHead: rot(0.65, 0, 0), BossPartArmL: rot(-1.0, 0, -0.15), BossPartArmR: rot(-1.0, 0, 0.15), BossPartWingL: rot(0, 0, -0.75), BossPartWingR: rot(0, 0, 0.75), BossPartTail: rot(-0.45, 0, 0), BossPartLegL: rot(-0.8, 0, 0), BossPartLegR: rot(-0.9, 0, 0), BossPartBase: rot(0.2, 0, 0), BossPartSpire: rot(0, 1.8, 0), BossPartHalo: rotPos(0, 0, 0.3, 0, -0.08, 0)},
	}
	// The death staggers back, then the body topples forward about the rig's root pivot and sinks while the limbs go limp.
	bossClipDeath = buildBossClip("boss_death", false,
		bk{0, rot(0, 0, 0), bossDeathParts[0]},
		bk{0.35, rotPos(-0.18, 0, 0, 0, 0.01, 0), bossDeathParts[1]},
		bk{0.9, rotPos(0.5, 0, 0, 0, -0.03, 0.05), bossDeathParts[2]},
		bk{1.6, rotPos(1.35, 0, 0, 0, -0.12, 0.1), bossDeathParts[3]},
		bk{2.6, rotPos(1.4, 0, 0, 0, -0.2, 0.1), bossDeathParts[4]},
	)
	// The sideways death rolls a long four-legged body onto its flank instead.
	bossClipDeathSide = buildBossClip("boss_death_side", false,
		bk{0, rot(0, 0, 0), bossDeathParts[0]},
		bk{0.35, rotPos(-0.1, 0, 0.15, 0, 0.01, 0), bossDeathParts[1]},
		bk{0.9, rotPos(0.05, 0, -0.5, 0, -0.03, 0), bossDeathParts[2]},
		bk{1.6, rotPos(0.1, 0, -1.35, 0, -0.12, 0), bossDeathParts[3]},
		bk{2.6, rotPos(0.1, 0, -1.45, 0, -0.2, 0), bossDeathParts[4]},
	)
	bossClips = [BossAnimStateCount]*BossClip{
		BossAnimIdle:   bossClipIdle,
		BossAnimAttack: bossClipAttack,
		BossAnimCast:   bossClipCast,
		BossAnimPhase:  bossClipPhase,
		BossAnimDeath:  bossClipDeath,
	}
)
