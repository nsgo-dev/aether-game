package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo/gpu"
)

// The silhouette stays in the district batch. Each additional layer is one opaque draw per building, shared by all instances of its model.
type districtRelief struct {
	kit        string
	mid, near  float32
	transforms []math3d.Mat4
}

func buildingRelief(name string) districtRelief {
	var r districtRelief
	place := func(x, y, z, yaw float32) {
		r.transforms = append(r.transforms, math3d.Translate(math3d.Vec3{X: x, Y: y, Z: z}).Mul(math3d.RotateY(yaw)))
	}
	switch name {
	case "canal_house":
		r.kit, r.mid, r.near = "eave", 31, 13
		for i := -5; i <= 5; i++ {
			place(float32(i)*.548, 0, 0, 0)
		}
	case "tea_pavilion":
		r.kit, r.mid, r.near = "pavilion", 32, 15
		place(0, 0, 0, 0)
		place(0, 0, 0, math.Pi)
	case "hill_pagoda":
		r.kit, r.mid, r.near = "pagoda", 42, 17
		for i := range 4 {
			place(0, 0, 0, float32(i)*math.Pi/2)
		}
	case "vermilion_gate":
		r.kit, r.mid, r.near = "crest", 25, 13
		for _, s := range []float32{-1, 1} {
			for i := range 6 {
				x := s * (.68 + float32(i)*.514)
				place(x, 5.41, 0, 0)
				place(x, 5.41, 0, math.Pi)
			}
		}
	case "red_cabin", "timber_hall":
		r.kit, r.mid, r.near = "casement", 31, 14
		w, d := float32(2.8), float32(2.87)
		if name == "timber_hall" {
			w, d = 3.7, 4.15
		}
		for _, s := range []float32{-1, 1} {
			place(s*w*.61, 2.18, d, 0)
			place(s*w*.61, 2.18, -d, math.Pi)
		}
	case "sun_gate":
		r.kit, r.mid, r.near = "pylon", 36, 16
		for _, s := range []float32{-1, 1} {
			place(s*5.29, 0, 0, 0)
		}
	case "sail_mill":
		r.kit, r.mid, r.near = "mill_window", 32, 14
		for i := range 4 {
			place(0, 0, 0, float32(i)*math.Pi/2)
		}
	case "lotus_column":
		r.kit, r.mid, r.near = "lotus", 23, 9
		for i := range 16 {
			place(0, 0, 0, (float32(i)+.5)*math.Pi/8)
		}
	case "white_villa", "azure_dome":
		r.kit, r.mid, r.near = "balcony", 31, 15
		for _, s := range []float32{-1, 1} {
			place(s*1.77, 0, 0, 0)
		}
	}
	return r
}

func (r districtRelief) file(fine bool) string {
	name := r.kit
	if fine {
		name += "_fine"
	}
	return "relief/" + name + ".glb"
}

// Several buildings share a kit. Request both layers just once per kit.
var districtReliefFiles = func() []string {
	var files []string
	seen := make(map[string]bool)
	for _, name := range districtProps {
		kit := buildingRelief(name)
		if kit.kit != "" && !seen[kit.kit] {
			files = append(files, kit.file(false), kit.file(true))
			seen[kit.kit] = true
		}
	}
	return files
}()

// Transform each rigid repeat once at load time. Rotation keeps the encoded ambient visibility in the normal length.
func (r districtRelief) mesh(atlas *landscapeAtlas, fine bool) (render3d.Mesh, error) {
	m, pal, err := paletteModel(r.file(fine))
	if err != nil {
		return render3d.Mesh{}, err
	}
	src, err := atlas.project(r.kit, m, pal)
	if err != nil {
		return render3d.Mesh{}, err
	}
	if len(src.LinearColors) != len(src.Positions) {
		return render3d.Mesh{}, fmt.Errorf("%s: missing relief visibility", r.kit)
	}
	n := len(r.transforms) * len(src.Positions)
	out := render3d.Mesh{
		Positions: make([]math3d.Vec3, 0, n),
		Normals:   make([]math3d.Vec3, 0, n),
		UVs:       make([]math3d.Vec2, 0, n),
		Indices:   make([]uint32, 0, len(src.Indices)*len(r.transforms)),
	}
	for _, xf := range r.transforms {
		offset := uint32(len(out.Positions))
		for i, p := range src.Positions {
			out.Positions = append(out.Positions, xf.TransformPoint(p))
			out.Normals = append(out.Normals, craftNormal(xf.TransformDir(src.Normals[i]), src.LinearColors[i].X))
		}
		out.UVs = append(out.UVs, src.UVs...)
		for _, idx := range src.Indices {
			out.Indices = append(out.Indices, offset+idx)
		}
	}
	return out, nil
}

// Relief draws are distance culled individually, so they can join the hub after
// batching without rebuilding terrain, camera collision or the building meshes.
func (r *toonRenderer) uploadDistrictRelief(dev *gpu.Device) error {
	lt := r.landscape
	add := func(p staticProp) { r.hubStaticProps = append(r.hubStaticProps, p) }
	for _, name := range districtProps {
		placements := lt.pendingRelief[name]
		if len(placements) == 0 {
			continue
		}
		kit := buildingRelief(name)
		obj := r.field[name]
		for level, reach := range []float32{kit.mid, kit.near} {
			detail, err := kit.mesh(lt.atlas, level == 1)
			if err != nil {
				return fmt.Errorf("building %s: %w", name, err)
			}
			mesh, err := render3d.UploadMesh(r.cx, dev, detail, render3d.MeshUpload{Label: fmt.Sprintf("%s.relief.%d", name, level), Retained: true})
			if err != nil {
				return err
			}
			part := worldPropPart{mesh: mesh, mat: obj.parts[0].mat, reach: reach}
			obj.relief = append(obj.relief, part)
			for _, xf := range placements {
				addRelief(add, part, xf)
			}
		}
	}
	return nil
}

type detailRange struct {
	enterSq, exitSq float32
	active          bool
}

func (r *detailRange) visible(distanceSq float32) bool {
	if r.active {
		r.active = distanceSq <= r.exitSq
	} else {
		r.active = distanceSq <= r.enterSq
	}
	return r.active
}

func (p *staticProp) visibleDetail(eye math3d.Vec3) bool {
	if p.detail == nil {
		return true
	}
	dx, dy, dz := p.x-eye.X, p.y-eye.Y, p.z-eye.Z
	return p.detail.visible(dx*dx + dy*dy + dz*dz)
}

func addRelief(add func(staticProp), part worldPropPart, xf math3d.Mat4) {
	// Bound the actual geometry instead of measuring from a tall building's ground-level pivot.
	bounds := part.mesh.Bounds()
	center := xf.TransformPoint(bounds.Center())
	scale := xf.TransformDir(math3d.Vec3{X: 1}).Len()
	distance := part.reach * scale
	p := makeStaticProp(center.X, center.Y, center.Z, bounds.HalfExtents().Len()*scale, 0, part.mesh, part.mat, xf, toonchar.EnvOpaque, false)
	p.detail = &detailRange{enterSq: distance * distance, exitSq: distance * distance * 1.21}
	add(p)
}
