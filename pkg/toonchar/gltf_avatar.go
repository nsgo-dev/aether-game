package toonchar

import (
	"fmt"
	"image"
	"image/draw"
	"os"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// CustomAvatar holds an externally loaded glTF/GLB character mesh (and optional
// embedded diffuse texture) normalized to stand at Y=0 (~1.75m tall) so users
// can drop any high-poly VRM/glTF anime hero model into Aether via -avatar.
type CustomAvatar struct {
	Mesh   render3d.SkinnedMesh
	Albedo *image.RGBA
}

// LoadCustomAvatarGLB reads a binary .glb file from disk via NSGo Game's pure-Go
// pkg/gltf loader, normalizes its scale/grounding to humanoid height (1.75m),
// preserves skin joints/weights (or binds rigidly to JointHips when static),
// and decodes the first embedded base-color image when present.
func LoadCustomAvatarGLB(path string) (*CustomAvatar, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("toonchar: read avatar %s: %w", path, err)
	}
	return LoadCustomAvatarBytes(raw)
}

// LoadCustomAvatarBytes decodes a .glb byte slice into a CustomAvatar.
func LoadCustomAvatarBytes(raw []byte) (*CustomAvatar, error) {
	doc, err := gltf.Load(raw, nil)
	if err != nil {
		return nil, fmt.Errorf("toonchar: parse avatar glb: %w", err)
	}
	var out render3d.SkinnedMesh
	out.JointCount = JointCount

	minY := float32(1e9)
	maxY := float32(-1e9)
	for _, mesh := range doc.Meshes {
		for _, prim := range mesh.Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			base := uint32(len(out.Positions))
			for i, p := range prim.Positions {
				if p.Y < minY {
					minY = p.Y
				}
				if p.Y > maxY {
					maxY = p.Y
				}
				out.Positions = append(out.Positions, p)
				if i < len(prim.Normals) {
					out.Normals = append(out.Normals, prim.Normals[i])
				} else {
					out.Normals = append(out.Normals, math3d.Vec3Up())
				}
				if i < len(prim.TexCoords0) {
					out.UVs = append(out.UVs, prim.TexCoords0[i])
				} else {
					out.UVs = append(out.UVs, math3d.Vec2{X: p.X*0.5 + 0.5, Y: p.Y*0.5 + 0.5})
				}
				if i < len(prim.Joints0) && i < len(prim.Weights0) {
					j := prim.Joints0[i]
					for k := range 4 {
						if int(j[k]) >= JointCount {
							j[k] = JointHips
						}
					}
					out.Joints = append(out.Joints, j)
					out.Weights = append(out.Weights, prim.Weights0[i])
				} else {
					out.Joints = append(out.Joints, [4]uint16{JointHips, 0, 0, 0})
					out.Weights = append(out.Weights, math3d.Vec4{X: 1})
				}
			}
			if len(prim.Indices) > 0 {
				for _, idx := range prim.Indices {
					out.Indices = append(out.Indices, base+idx)
				}
			} else {
				for i := range prim.Positions {
					out.Indices = append(out.Indices, base+uint32(i))
				}
			}
		}
	}
	if len(out.Positions) == 0 || len(out.Indices) == 0 {
		return nil, fmt.Errorf("toonchar: avatar glb has no geometry")
	}

	// Normalize height to 1.75m grounded at Y=0 so any external glTF/VRM scales naturally.
	height := maxY - minY
	if height > 1e-4 {
		sc := float32(1.75) / height
		for i, p := range out.Positions {
			out.Positions[i] = math3d.Vec3{
				X: p.X * sc,
				Y: (p.Y - minY) * sc,
				Z: p.Z * sc,
			}
		}
	}

	var albedo *image.RGBA
	for idx := range doc.Images {
		if decoded, err := doc.DecodeImage(idx); err == nil && decoded != nil {
			b := decoded.Bounds()
			rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			draw.Draw(rgba, rgba.Bounds(), decoded, b.Min, draw.Src)
			albedo = rgba
			break
		}
	}
	return &CustomAvatar{Mesh: out, Albedo: albedo}, nil
}
