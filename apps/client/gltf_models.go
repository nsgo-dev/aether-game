package main

import (
	"embed"
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// embeddedModelsFS holds the login-screen models and animations. Enemy models and wardrobe outfits are zone downloads (resources/zones/, see readModelAsset in scene_loader.go).
//
//go:embed assets/models/*.glb assets/models/wardrobe/*.glb assets/anims/*.bin
var embeddedModelsFS embed.FS

func init() {
	if raw, err := embeddedModelsFS.ReadFile("assets/anims/vrm_mocap.bin"); err == nil {
		if lib, err := toonchar.LoadVRMMocapBytes(raw); err == nil {
			toonchar.SetDefaultVRMMocap(lib)
		}
	}
}

// loadEmbeddedGLBMesh parses a Kiln-exported binary glTF (.glb) asset, embedded or downloaded with its zone (readModelAsset; a zone model not downloaded yet fails with errZoneAssetPending), using NSGo Game's pure-Go pkg/gltf loader and merges its primitives into a single render3d.Mesh ready for toon shading and smooth inverted-hull outlines.
func loadEmbeddedGLBMesh(name string) (render3d.Mesh, error) {
	data, err := readModelAsset(name)
	if err != nil {
		return render3d.Mesh{}, fmt.Errorf("read glb %s: %w", name, err)
	}
	doc, err := gltf.Load(data, nil)
	if err != nil {
		return render3d.Mesh{}, fmt.Errorf("parse glb %s: %w", name, err)
	}
	var out render3d.Mesh
	for _, mesh := range doc.Meshes {
		for _, prim := range mesh.Primitives {
			if len(prim.Positions) == 0 {
				continue
			}
			base := uint32(len(out.Positions))
			out.Positions = append(out.Positions, prim.Positions...)
			if len(prim.Normals) == len(prim.Positions) {
				out.Normals = append(out.Normals, prim.Normals...)
			} else {
				for range prim.Positions {
					out.Normals = append(out.Normals, math3d.Vec3Up())
				}
			}
			if len(prim.TexCoords0) == len(prim.Positions) {
				out.UVs = append(out.UVs, prim.TexCoords0...)
			} else {
				for _, p := range prim.Positions {
					out.UVs = append(out.UVs, math3d.Vec2{X: p.X*0.5 + 0.5, Y: p.Y*0.5 + 0.5})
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
		return render3d.Mesh{}, fmt.Errorf("glb %s contains no triangle geometry", name)
	}
	return out, nil
}
