package toonchar

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

// The wardrobe's T-pose extends the right fingers along -X, palm facing down. Both the curled fingers and the prop use this wrist-local pivot.
var rightGrip = math3d.Vec3{X: -0.063, Y: -0.019, Z: 0.003}

// RightGripMesh makes a held pose for a wardrobe body. The packed VRoid meshes retain hand weights but no individual finger joints. Bend the mesh once at upload and keep the original available for empty hands.
func (base *VRMAvatar) RightGripMesh(mesh render3d.SkinnedMesh) (render3d.SkinnedMesh, bool) {
	if base == nil || base.Rig == nil || base.Scale <= 0 || len(mesh.Normals) != len(mesh.Positions) {
		return mesh, false
	}
	wrist := base.Rig.RestWorld[VRMRightHand].TransformPoint(math3d.Vec3{})
	// The outfits share hand topology but have slightly different rest positions. Register the fingertips, back of hand and little-finger edge to the base hand, fading the correction out at the wrist.
	var hand []int
	var tip, top, edge float32
	for i, joints := range mesh.Joints {
		w := mesh.Weights[i]
		// Several finger joints can map to the same packed hand bone.
		var weight float32
		for k, j := range joints {
			if j == VRMRightHand {
				weight += [4]float32{w.X, w.Y, w.Z, w.W}[k]
			}
		}
		if weight < .8 {
			continue
		}
		hand = append(hand, i)
		p := mesh.Positions[i].Sub(wrist).Scale(1 / base.Scale)
		tip, top, edge = min(tip, p.X), max(top, p.Y), min(edge, p.Z)
	}
	if len(hand) == 0 {
		return mesh, false
	}
	shift := math3d.Vec3{X: -.151 - tip, Y: .013 - top, Z: -.033 - edge}
	mesh.Positions = slices.Clone(mesh.Positions)
	mesh.Normals = slices.Clone(mesh.Normals)
	for _, i := range hand {
		p := mesh.Positions[i].Sub(wrist).Scale(1 / base.Scale)
		p = p.Add(shift.Scale(clamp01(-p.X / .055)))
		n := mesh.Normals[i]
		if p.Z > .038 {
			// Oppose the thumb across the curled index finger.
			a := (p.Z - .036) / .016
			s, c := math.Sincos(float64(a))
			radius := p.Y + .028
			p.Y, p.Z = float32(c)*radius-.028, float32(s)*radius+.036
			n.Y, n.Z = float32(c)*n.Y-float32(s)*n.Z, float32(s)*n.Y+float32(c)*n.Z
		} else if p.X < rightGrip.X {
			// Wrap finger length into an arc, preserving thickness and normals.
			angle := (rightGrip.X - p.X) / .022
			s, c := math.Sincos(float64(angle))
			radius := p.Y - rightGrip.Y
			p.X, p.Y = rightGrip.X-float32(s)*radius, rightGrip.Y+float32(c)*radius
			n.X, n.Y = float32(c)*n.X-float32(s)*n.Y, float32(s)*n.X+float32(c)*n.Y
		}
		mesh.Positions[i] = wrist.Add(p.Scale(base.Scale))
		mesh.Normals[i] = n
	}
	return mesh, true
}
