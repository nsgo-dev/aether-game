package main

import (
	"embed"
	"fmt"
	"image"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
)

// embeddedModelsFS holds the login-screen models, the Kiln field scenery and district relief details, and animations. Enemy models, bosses, pets and wardrobe outfits are zone downloads (resources/zones/, see readModelAsset in scene_loader.go).
//
//go:embed assets/models/*.glb assets/models/field/*.glb assets/models/relief/*.glb assets/models/wardrobe/*.glb assets/anims/*.bin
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
	doc, err := embeddedGLB(name)
	if err != nil {
		return render3d.Mesh{}, err
	}
	return modelMesh(name, doc)
}

// embeddedGLB parses the model at name (relative to assets/models), embedded or downloaded with its zone (readModelAsset).
func embeddedGLB(name string) (*gltf.Document, error) {
	data, err := readModelAsset(name)
	if err != nil {
		return nil, fmt.Errorf("read glb %s: %w", name, err)
	}
	doc, err := gltf.Load(data, nil)
	if err != nil {
		return nil, fmt.Errorf("parse glb %s: %w", name, err)
	}
	return doc, nil
}

// Kiln's palette-atlas mode stores the colours of every CAD part in one base texture.
func paletteModel(name string) (render3d.Mesh, image.Image, error) {
	doc, err := embeddedGLB(name)
	if err != nil {
		return render3d.Mesh{}, nil, err
	}
	if len(doc.Meshes) != 1 || len(doc.Meshes[0].Primitives) != 1 || len(doc.Materials) != 1 || doc.Meshes[0].Primitives[0].Material != 0 || doc.Materials[0].BaseColorTexture == nil {
		return render3d.Mesh{}, nil, fmt.Errorf("%s: expected a single Kiln palette primitive", name)
	}
	ti := doc.Materials[0].BaseColorTexture.TextureIndex
	if ti < 0 || ti >= len(doc.Textures) {
		return render3d.Mesh{}, nil, fmt.Errorf("%s: invalid palette texture", name)
	}
	img, err := doc.DecodeImage(doc.Textures[ti].Source)
	if err != nil {
		return render3d.Mesh{}, nil, fmt.Errorf("%s: decode palette: %w", name, err)
	}
	mesh, err := modelMesh(name, doc)
	if err == nil {
		mesh.LinearColors = doc.Meshes[0].Primitives[0].Colors0
	}
	return mesh, img, err
}

func modelMesh(name string, doc *gltf.Document) (render3d.Mesh, error) {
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
