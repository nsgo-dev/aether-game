package toonchar

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/gltf"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
)

type avatarMorphNode struct {
	node                    int
	rest, previous, current []float32
	deltas                  []avatarDelta
}

type avatarDelta struct {
	vertex, target   int
	position, normal math3d.Vec3
}

type avatarMorphs struct {
	nodes              []*avatarMorphNode
	mesh               render3d.SkinnedMesh
	positions, normals []math3d.Vec3
	first              int
	data               []byte
	dirty              bool
}

// Transform deltas as directions through the same weighted bind pose as the base mesh. Translation must not affect them.
func (m *avatarMorphs) bind(doc *gltf.Document, node int, prim gltf.Primitive, base int, bind []math3d.Mat4, weights []math3d.Vec4) {
	rest := gltf.ResolveWeights(doc, node)
	if len(rest) != len(prim.Targets) {
		return
	}
	n := &avatarMorphNode{node: node, rest: rest, previous: slices.Clone(rest), current: make([]float32, len(rest))}
	for j, t := range prim.Targets {
		for i := range prim.Positions {
			var p, v math3d.Vec3
			if i < len(t.Positions) {
				p = t.Positions[i]
			}
			if i < len(t.Normals) {
				v = t.Normals[i]
			}
			if p == (math3d.Vec3{}) && v == (math3d.Vec3{}) {
				continue
			}
			w := weights[i]
			mat := doc.Nodes[node].WorldMatrix
			if w != (math3d.Vec4{}) {
				mat = math3d.Mat4{}
				for k, a := range [4]float32{w.X, w.Y, w.Z, w.W} {
					if a == 0 {
						continue
					}
					b := bind[prim.Joints0[i][k]]
					for r := range mat {
						mat[r] += a * b[r]
					}
				}
			}
			n.deltas = append(n.deltas, avatarDelta{base + i, j, mat.TransformDir(p), mat.TransformDir(v)})
		}
	}
	if len(n.deltas) > 0 {
		m.nodes = append(m.nodes, n)
	}
}

func (m *avatarMorphs) init(mesh render3d.SkinnedMesh, scale float32) {
	lo, hi := len(mesh.Positions), 0
	for _, n := range m.nodes {
		for i := range n.deltas {
			d := &n.deltas[i]
			lo = min(lo, d.vertex)
			hi = max(hi, d.vertex+1)
			d.position = d.position.Scale(scale)
		}
	}
	m.first = lo
	m.positions = mesh.Positions[lo:hi]
	m.normals = mesh.Normals[lo:hi]
	m.mesh = render3d.SkinnedMesh{Positions: slices.Clone(m.positions), Normals: slices.Clone(m.normals), UVs: mesh.UVs[lo:hi], Joints: mesh.Joints[lo:hi], Weights: mesh.Weights[lo:hi], JointCount: mesh.JointCount}
}

func (m *avatarMorphs) sample(channels []gltf.AnimationChannel, t, fade float32) {
	for _, n := range m.nodes {
		values := n.rest
		for i := range channels {
			if channels[i].TargetNode == n.node {
				if v := channels[i].Sample(t).Weights; len(v) == len(values) {
					values = v
				}
				break
			}
		}
		for i, v := range values {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				v = n.rest[i]
			}
			if fade < 1 {
				v = n.previous[i]*(1-fade) + v*fade
			}
			if v != n.current[i] {
				n.current[i] = v
				m.dirty = true
			}
		}
	}
}

// MorphUpdate returns a byte offset and a borrowed packed vertex range for the most recent Palette call. Unchanged poses require no GPU write.
func (p *AvatarClips) MorphUpdate() (uint64, []byte) {
	if p == nil || !p.morphs.dirty {
		return 0, nil
	}
	m := &p.morphs
	copy(m.mesh.Positions, m.positions)
	copy(m.mesh.Normals, m.normals)
	for _, n := range m.nodes {
		for _, d := range n.deltas {
			w := n.current[d.target]
			i := d.vertex - m.first
			m.mesh.Positions[i] = m.mesh.Positions[i].Add(d.position.Scale(w))
			m.mesh.Normals[i] = m.mesh.Normals[i].Add(d.normal.Scale(w))
		}
	}
	for i, v := range m.mesh.Normals {
		m.mesh.Normals[i] = v.Norm()
	}
	m.dirty = false
	m.data = m.mesh.AppendVertexData(m.data[:0])
	return uint64(m.first) * render3d.SkinnedVertexStride, m.data
}
