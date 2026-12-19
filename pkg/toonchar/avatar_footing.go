package toonchar

import (
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
)

type avatarFooting struct {
	solver  footSolver
	indices [2][3]int
	bind    [2][3]math3d.Vec3
	segment []int
	palette []math3d.Mat4
}

// Require two distinct, direct hip-thigh-shin-foot chains. Helpers below each joint inherit its correction.
func (p *AvatarClips) bindFooting(feet [2]int) *avatarFooting {
	f := &avatarFooting{segment: make([]int, len(p.joints)), palette: make([]math3d.Mat4, len(p.joints))}
	segments := map[int]int{}
	for i, node := range feet {
		for j := 2; j >= 0; j-- {
			index := slices.Index(p.joints, node)
			if index < 0 || node == p.hips || segments[node] != 0 {
				return nil
			}
			segments[node] = 1 + i*3 + j
			f.indices[i][j] = index
			v := p.normalize.Mul(p.rest[node].WorldMatrix).TransformPoint(math3d.Vec3{})
			f.bind[i][j] = v
			if j == 2 {
				if !(v.Y > 0 && v.Y < .3) {
					return nil
				}
			} else if !(v.Y-f.bind[i][j+1].Y > .08) {
				return nil
			}
			node = p.rest[node].Parent
		}
		if node != p.hips {
			return nil
		}
	}
	for k, node := range p.joints {
		for depth := 0; node >= 0 && node < len(p.rest) && depth < len(p.rest); depth++ {
			if id := segments[node]; id != 0 {
				f.segment[k] = id
				break
			}
			if node == p.hips {
				break
			}
			node = p.rest[node].Parent
		}
	}
	return f
}

// TerrainPalette fits grounded imported motion after blending. Keep the source palette untouched for the next crossfade.
func (p *AvatarClips) TerrainPalette(procedural []math3d.Mat4, st AnimState, dt time.Duration, root math3d.Mat4, height func(float32, float32) float32) []math3d.Mat4 {
	raw := p.Palette(procedural, st, dt)
	if p == nil || p.terrain == nil {
		return raw
	}
	f := p.terrain
	if !st.OnTerrain || height == nil || st.Airborne || st.Flying || st.Swimming || st.Down || st.MountPose != MountPoseNone || p.active == nil || root[5] <= 0 {
		f.solver = footSolver{}
		return raw
	}
	// Skin matrices express rotation relative to bind, independent of the source rig's local bone axes.
	unit := math3d.Vec3{X: 1, Y: 1, Z: 1}
	hips := math3d.Transform{Scale: unit, Rot: math3d.QuatIdentity()}
	var original, local [2][3]math3d.Transform
	var soles [2]float32
	for i, chain := range f.indices {
		parent := hips
		for j, index := range chain {
			m := raw[index]
			_, rot, _, ok := m.Decompose()
			if !ok {
				f.solver = footSolver{}
				return raw
			}
			pos := m.TransformPoint(f.bind[i][j])
			inverse := parent.Rot.Inverse()
			local[i][j] = math3d.Transform{Pos: inverse.RotateVec3(pos.Sub(parent.Pos)), Rot: inverse.Mul(rot), Scale: unit}
			parent = math3d.Transform{Pos: pos, Rot: rot, Scale: unit}
			original[i][j] = parent
		}
		soles[i] = f.bind[i][2].Y
	}
	f.solver.fit(&hips, [2][]math3d.Transform{local[0][:], local[1][:]}, soles, root, height, float32(max(0, dt.Seconds())), st.YawVel, st.Speed, 0)
	var corrections [7]math3d.Mat4
	corrections[0] = math3d.Translate(hips.Pos)
	for i, chain := range local {
		parent := hips
		for j, joint := range chain {
			parent = parent.Mul(joint)
			from := original[i][j]
			delta := parent.Rot.Mul(from.Rot.Inverse())
			correction := math3d.Transform{Pos: parent.Pos.Sub(delta.RotateVec3(from.Pos)), Rot: delta, Scale: unit}
			corrections[1+i*3+j] = correction.ToMat4()
		}
	}
	for k, m := range raw {
		f.palette[k] = corrections[f.segment[k]].Mul(m)
	}
	if p.step == "left" || p.step == "right" {
		i := 0
		if p.step == "right" {
			i = 1
		}
		ankle := f.indices[i][2]
		p.stepPoint = root.TransformPoint(f.palette[ankle].TransformPoint(f.bind[i][2]))
		p.stepPlaced = true
	}
	return f.palette
}

// FootstepPosition reports the terrain-corrected ankle of a sided strike in world coordinates.
func (p *AvatarClips) FootstepPosition() (math3d.Vec3, bool) {
	if p == nil {
		return math3d.Vec3{}, false
	}
	return p.stepPoint, p.stepPlaced
}
