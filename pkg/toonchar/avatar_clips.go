package toonchar

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/anim3d"
	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// AvatarClips samples one local avatar's baked animation in the same grounded coordinates as its mesh. A nil player uses the procedural palette.
type AvatarClips struct {
	rest                       []gltf.Node
	terrain                    *avatarFooting
	morphs                     avatarMorphs
	weights                    map[*gltf.Animation][]gltf.AnimationChannel
	pose                       gltf.Document
	clips                      map[string]*gltf.Animation
	joints                     []int
	hips                       int
	travel                     math3d.Vec3
	stride                     map[*gltf.Animation]float32
	steps                      map[*gltf.Animation][]anim3d.ClipEvent
	step                       string
	stepPoint                  math3d.Vec3
	stepPlaced                 bool
	normalize                  math3d.Mat4
	inverse, palette, previous []math3d.Mat4
	fallback                   []uint16
	active                     *gltf.Animation
	elapsed, fade              float32
	initialized                bool
	localSource                []math3d.Transform
	offset, sourceOffset       math3d.Vec3
	poseReady, localFade       bool
}

func newAvatarClips(doc *gltf.Document, mapped []uint16, normalize math3d.Mat4) (*AvatarClips, []uint16) {
	if len(doc.Skins) != 1 || len(doc.Animations) == 0 {
		return nil, nil
	}
	joints := doc.Skins[0].Joints
	if len(joints) == 0 || len(joints) > render3d.MaxSkinJoints {
		return nil, nil
	}
	p := &AvatarClips{normalize: normalize, hips: -1, joints: joints, clips: make(map[string]*gltf.Animation)}
	humanoid, feet := vrmHumanoidNodes(doc)
	indices := make([]uint16, len(doc.Nodes))
	for i, j := range joints {
		if j < 0 || j >= len(doc.Nodes) {
			return nil, nil
		}
		inv, ok := normalize.Mul(doc.Nodes[j].WorldMatrix).Inverse()
		if !ok {
			return nil, nil
		}
		p.inverse = append(p.inverse, inv)
		p.fallback = append(p.fallback, mapped[j])
		indices[j] = uint16(i)
		kind, _ := classifyBoneName(doc.Nodes[j].Name)
		if humanoid[j] == boneHips || (p.hips < 0 && kind == boneHips) {
			p.hips = j
		}
	}
	if p.hips < 0 {
		return nil, nil
	}
	for i := range doc.Animations {
		a := &doc.Animations[i]
		name := strings.ToLower(strings.TrimSpace(a.Name))
		switch name {
		case "idle", "walk", "run", "swim", "jump", "cast", "down", "fly":
		default:
			continue
		}
		if a.Duration <= 0 || math.IsNaN(float64(a.Duration)) || math.IsInf(float64(a.Duration), 0) || !slices.ContainsFunc(a.Channels, func(ch gltf.AnimationChannel) bool {
			return ch.Path != gltf.PathWeights && slices.Contains(joints, ch.TargetNode)
		}) {
			continue
		}
		// Keep only transform tracks. glTF morph channels write into the node weights shared with the bind pose.
		clip := *a
		clip.Channels = slices.DeleteFunc(slices.Clone(a.Channels), func(ch gltf.AnimationChannel) bool { return ch.Path == gltf.PathWeights })
		p.clips[name] = &clip
		if name == "walk" || name == "run" {
			if p.steps == nil {
				p.steps = make(map[*gltf.Animation][]anim3d.ClipEvent)
			}
			if len(a.Extras) > 0 {
				if source, err := anim3d.ClipFromGLTF(doc, i); err == nil {
					for _, e := range source.Events {
						if e.Name == "footstep" && e.Time >= 0 && e.Time <= clip.Duration {
							p.steps[&clip] = append(p.steps[&clip], e)
						}
					}
				}
			}
			if len(p.steps[&clip]) == 0 {
				// Unmarked cycles conventionally start on the left foot.
				p.steps[&clip] = []anim3d.ClipEvent{{Payload: "left"}, {Time: clip.Duration / 2, Payload: "right"}}
			}
		}
		for _, ch := range a.Channels {
			if ch.Path == gltf.PathWeights {
				if p.weights == nil {
					p.weights = make(map[*gltf.Animation][]gltf.AnimationChannel)
				}
				p.weights[&clip] = append(p.weights[&clip], ch)
			}
		}
	}
	if len(p.clips) == 0 {
		return nil, nil
	}
	p.rest = doc.Nodes
	p.pose.Nodes = slices.Clone(doc.Nodes)
	p.measureStrides(feet)
	p.palette = make([]math3d.Mat4, len(joints))
	p.previous = make([]math3d.Mat4, len(joints))
	return p, indices
}

func (p *AvatarClips) selectClip(st AnimState) (*gltf.Animation, bool) {
	switch {
	case st.Down:
		return p.clips["down"], false
	case st.Casting:
		return p.clips["cast"], false
	case st.MountPose != MountPoseNone:
		return nil, false
	case st.Swimming:
		return p.clips["swim"], true
	case st.Flying:
		return p.clips["fly"], true
	case st.Airborne:
		return p.clips["jump"], false
	case st.Speed <= .35:
		return p.clips["idle"], true
	case p.clips["run"] != nil && (st.Speed >= 4 || (p.active == p.clips["run"] && st.Speed >= 3.7)):
		return p.clips["run"], true
	case p.clips["walk"] != nil:
		return p.clips["walk"], true
	default:
		return p.clips["run"], true
	}
}

func (p *AvatarClips) applyLocal(clip *gltf.Animation, t float32) {
	copy(p.pose.Nodes, p.rest)
	clip.Apply(&p.pose, t)
}

func (p *AvatarClips) sample(clip *gltf.Animation, t float32) bool {
	p.applyLocal(clip, t)
	return p.pose.ComputeWorldMatrices() == nil
}

func (p *AvatarClips) sampleFrame(clip *gltf.Animation) bool {
	p.applyLocal(clip, p.elapsed)
	// The server moves the avatar. Remove net ground travel in model space, including animated ancestors, but keep cyclic sway.
	p.offset = p.travel.Scale(-p.elapsed / clip.Duration)
	blend := p.localFade && p.fade < 1
	if clip == p.clips["jump"] {
		// Measure the unblended hip height before removing the airborne arc. Keep the crouch.
		if p.pose.ComputeWorldMatrices() != nil {
			return false
		}
		p.offset.Y = min(0, p.rest[p.hips].WorldMatrix[13]-p.pose.Nodes[p.hips].WorldMatrix[13])
		if !blend {
			return true
		}
	}
	if blend {
		// Blend joint transforms before inverse bind matrices so a rotation stays centered on its authored pivot.
		for i := range p.pose.Nodes {
			n := &p.pose.Nodes[i]
			if n.HasMatrix {
				continue
			}
			to := math3d.Transform{Pos: n.Translation, Rot: n.Rotation, Scale: n.Scale}
			local := p.localSource[i].Lerp(to, p.fade)
			n.Translation, n.Rotation, n.Scale = local.Pos, local.Rot, local.Scale
		}

		p.offset = p.sourceOffset.Lerp(p.offset, p.fade)
	}
	return p.pose.ComputeWorldMatrices() == nil
}

func (p *AvatarClips) measureStrides(feet [2]int) {
	if len(p.rest) > 4096 {
		return
	}
	for i, foot := range feet {
		if foot >= 0 {
			continue
		}
		for _, j := range p.joints {
			name := strings.ToLower(p.rest[j].Name)
			kind, side := classifyBoneName(name)
			if kind != boneLeg || side != 2*i-1 || strings.Contains(name, "toe") || strings.Contains(name, "ik") || !(strings.Contains(name, "foot") || strings.Contains(name, "ankle")) {
				continue
			}
			if feet[i] >= 0 {
				return
			}
			feet[i] = j
		}
		if feet[i] < 0 {
			return
		}
	}
	p.terrain = p.bindFooting(feet)
	p.stride = make(map[*gltf.Animation]float32)
	for _, clip := range []*gltf.Animation{p.clips["walk"], p.clips["run"]} {
		if clip == nil || len(clip.Channels) > 1024 || !p.sample(clip, 0) {
			continue
		}
		start := p.pose.Nodes[p.hips].WorldMatrix
		if !p.sample(clip, clip.Duration) {
			continue
		}
		end := p.pose.Nodes[p.hips].WorldMatrix
		if p.normalize.TransformDir(math3d.Vec3{X: end[12] - start[12], Z: end[14] - start[14]}).Len() >= .1 {
			continue
		}
		p.stride[clip] = p.contactStride(clip, feet)
	}
}

// Estimate metres per cycle from the median horizontal velocity during alternate low ankle passes. Reject disagreements between feet and discontinuous loops.
func (p *AvatarClips) contactStride(clip *gltf.Animation, feet [2]int) float32 {
	const steps = 60
	var paths [2][steps + 1]math3d.Vec3
	low := [2]float32{math.MaxFloat32, math.MaxFloat32}
	for k := 0; k <= steps; k++ {
		if !p.sample(clip, clip.Duration*(float32(k)/steps)) {
			return 0
		}
		for i, j := range feet {
			v := p.normalize.Mul(p.pose.Nodes[j].WorldMatrix).TransformPoint(math3d.Vec3{})
			paths[i][k] = v
			low[i] = min(low[i], v.Y)
		}
	}
	var stride [2]math3d.Vec3
	for i, path := range paths {
		if path[steps].Sub(path[0]).Len() > .05 {
			return 0
		}
		var x, z []float32
		for k := 1; k <= steps; k++ {
			a, b := path[k-1], path[k]
			if max(a.Y, b.Y) > low[i]+.015 || paths[1-i][k].Y < low[1-i]+.025 {
				continue
			}
			d := b.Sub(a).Scale(steps)
			x = append(x, d.X)
			z = append(z, d.Z)
		}
		if len(x) < 5 {
			return 0
		}
		slices.Sort(x)
		slices.Sort(z)
		stride[i] = math3d.Vec3{X: x[len(x)/2], Z: z[len(z)/2]}
	}
	distance := stride[0].Add(stride[1]).Len() / 2
	if distance >= .1 && distance <= 5 && stride[0].Sub(stride[1]).Len() <= .25*distance {
		return distance
	}
	return 0
}

func (p *AvatarClips) gait(clip *gltf.Animation) bool {
	return clip != nil && (clip == p.clips["walk"] || clip == p.clips["run"])
}

// Footstep returns the latest strike and whether the baked gait owns the footstep clock.
func (p *AvatarClips) Footstep() (string, bool) {
	if p == nil || !p.gait(p.active) {
		return "", false
	}
	return p.step, true
}

// Palette retains the source joint order even when an action falls back to the procedural rig.
func (p *AvatarClips) Palette(procedural []math3d.Mat4, st AnimState, dt time.Duration) []math3d.Mat4 {
	if p == nil {
		return procedural
	}
	clip, loop := p.selectClip(st)
	if !p.initialized || p.active != clip {
		// A procedural palette has no matching local hierarchy. Preserve its displayed matrices through an interrupted fallback fade.
		p.localFade = p.poseReady && clip != nil
		if p.localFade {
			if p.localSource == nil {
				p.localSource = make([]math3d.Transform, len(p.pose.Nodes))
			}
			for i, n := range p.pose.Nodes {
				p.localSource[i] = math3d.Transform{Pos: n.Translation, Rot: n.Rotation, Scale: n.Scale}
			}
			p.sourceOffset = p.offset
		} else {
			copy(p.previous, p.palette)
		}
		for _, m := range p.morphs.nodes {
			copy(m.previous, m.current)
		}
		p.fade = 0
		if !p.initialized {
			p.fade = 1
		}
		p.initialized = true
		phase := float32(0)
		if p.gait(clip) && p.gait(p.active) {
			phase = p.elapsed / p.active.Duration
		}
		p.active = clip
		p.elapsed = 0
		p.travel = math3d.Vec3{}
		if clip != nil {
			p.elapsed = phase * clip.Duration
		}
		if clip != nil && p.sample(clip, 0) {
			start := p.pose.Nodes[p.hips].WorldMatrix
			if p.sample(clip, clip.Duration) {
				end := p.pose.Nodes[p.hips].WorldMatrix
				p.travel = math3d.Vec3{X: end[12] - start[12], Z: end[14] - start[14]}
			}
		}
	}
	seconds := float32(max(0, dt.Seconds()))
	normalize := p.normalize
	// Only measured hip travel is removed below. Inferred stride affects the clock alone.
	advance := seconds
	if p.gait(clip) {
		scale := st.BodyScale
		if scale <= 0 {
			scale = 1
		}
		distance := p.normalize.TransformDir(p.travel).Len() * scale
		if distance < .1 {
			distance = p.stride[clip] * scale
		}
		if distance >= .1 {
			advance *= min(3, st.Speed*clip.Duration/distance)
		}
	}
	p.step = ""
	p.stepPlaced = false
	if p.gait(clip) && advance > 0 {
		// Bound catch-up work for unusually short user clips. Only one strike can sound per draw.
		events := anim3d.CollectClipEvents(p.steps[clip], p.elapsed, p.elapsed+min(advance, clip.Duration), clip.Duration, true)
		if len(events) > 0 {
			p.step = events[len(events)-1].Payload
			if p.step == "" {
				p.step = "both"
			}
		}
	}
	p.elapsed += advance
	p.fade = min(1, p.fade+seconds/.15)
	if clip != nil {
		if loop {
			p.elapsed = float32(math.Mod(float64(p.elapsed), float64(clip.Duration)))
		} else {
			p.elapsed = min(p.elapsed, clip.Duration)
		}
		if !p.sampleFrame(clip) {
			clip = nil
		} else {
			normalize = normalize.Mul(math3d.Translate(p.offset))
		}
	}
	p.poseReady = clip != nil && (p.localFade || p.fade >= 1)
	p.morphs.sample(p.weights[clip], p.elapsed, p.fade)
	for i, j := range p.joints {
		m := procedural[p.fallback[i]]
		if clip != nil {
			m = normalize.Mul(p.pose.Nodes[j].WorldMatrix).Mul(p.inverse[i])
		}
		if p.fade < 1 && !p.localFade {
			a, ra, sa, okA := p.previous[i].Decompose()
			b, rb, sb, okB := m.Decompose()
			if okA && okB {
				from := math3d.Transform{Pos: a, Rot: ra, Scale: sa}
				to := math3d.Transform{Pos: b, Rot: rb, Scale: sb}
				m = from.Lerp(to, p.fade).ToMat4()
			}
		}
		p.palette[i] = m
	}
	return p.palette
}
