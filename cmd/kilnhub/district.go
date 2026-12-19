package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/resource"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo-game/pkg/sceneformat"
	"github.com/nsgo-dev/nsgo-game/pkg/scenemodel"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
)

// Camera offsets are relative to the corresponding fast travel spot and face north down the main approach.
type districtView struct{ x, y, z, pitch, yaw, fov float32 }

var districtViews = map[string]districtView{
	"canal":  {1, 6, 13, -.156, .045, 49},
	"shrine": {-1, 4.2, 15, -.042, -.035, 50},
	"fjord":  {0, 4.8, 11, -.073, 0, 51},
	"sun":    {-2, 4.5, 12, -.045, -.06, 54},
	"azure":  {1, 6.2, 13, -.044, .08, 52},
}

func districtScene(doc *sceneformat.SceneDoc, hm *world3d.Heightmap, id, root, folder string, write func(string, []byte) error, writePNG func(string, image.Image) error) error {
	var spot world.FastTravelSpot
	for _, s := range world.FastTravelSpots[world.FirstDistrict:] {
		if s.ID == id {
			spot = s
			break
		}
	}
	view, ok := districtViews[id]
	if !ok || spot.ID == "" {
		return fmt.Errorf("unknown district %q", id)
	}
	var objects []sceneformat.ObjectDoc
	for _, l := range doc.Layers {
		for _, obj := range l.Objects {
			switch obj.ID {
			case "sun_light":
				objects = append(objects, obj)
			case "main_camera":
				if obj.Camera == nil {
					return fmt.Errorf("main_camera has no camera settings")
				}
				obj.X, obj.PosZ = spot.X+view.x, spot.Z+view.z
				obj.Y = world.GroundHeight(hm, spot.X, spot.Z) + view.y
				obj.RotX, obj.RotY = view.pitch, view.yaw
				obj.Camera.FOV = &view.fov
				objects = append(objects, obj)
			}
		}
	}
	leaves, err := os.ReadFile(filepath.Join(root, "resources", "zones", "landscape", "leaf.png"))
	if err != nil {
		return err
	}
	atlas, err := png.Decode(bytes.NewReader(leaves))
	if err != nil {
		return err
	}
	crowns := map[string]string{}
	place := func(name string, x, y, z, pitch, yaw, sx, sy, sz float32) {
		obj := sceneformat.ObjectDoc{ID: fmt.Sprintf("%s_%d", name, len(objects)), Model: "assets/models/field/" + name + ".glb", X: x, Y: y, PosZ: z, RotX: pitch, RotY: yaw, ScaleX: &sx, ScaleY: &sy, ScaleZ: &sz}
		objects = append(objects, obj)
	}
	for _, props := range [][]world.DistrictProp{world.StreetDetails[id], world.DistrictLayouts[id]} {
		for _, p := range props {
			x, z := spot.X+p.X, spot.Z+p.Z
			if strings.HasSuffix(p.Model, "_walk") {
				for _, seg := range world.PavingSegments(hm, x, z, world.PavingHalfWidth(p.Model)) {
					place(p.Model, x, seg.Y, seg.Z, seg.Pitch, 0, 1, 1, seg.ScaleZ)
				}
				continue
			}
			y := world.DistrictPropHeight(hm, spot, p)
			s := p.Scale
			place(p.Model, x, y, z, 0, p.Yaw, s, s, s)
			path, known := crowns[p.Model]
			if !known {
				mesh := toonchar.BotanicalMesh(p.Model)
				if len(mesh.Indices) > 0 {
					path = folder + "/" + p.Model + "-leaves.glb"
					data, err := crownGLB(mesh, atlas)
					if err != nil {
						return err
					}
					if err = write(path, data); err != nil {
						return err
					}
				}
				crowns[p.Model] = path
			}
			if path != "" {
				crown := objects[len(objects)-1]
				crown.ID += "_leaves"
				crown.Model = path
				crown.Properties = map[string]any{"animeKind": "gouache_foliage"}
				objects = append(objects, crown)
			}
			if p.Model == "sail_mill" {
				sin, cos := math.Sincos(float64(p.Yaw))
				place("sail_rotor", x+float32(sin)*s*world.MillHubForward, y+s*world.MillHubHeight, z+float32(cos)*s*world.MillHubForward, 0, p.Yaw, s, s, s)
			}
		}
	}
	for _, body := range world.WaterBodies {
		if math.Hypot(float64(body.X-spot.X), float64(body.Z-spot.Z)) > float64(body.Radius)+80 {
			continue
		}
		surface := lakeTexture(hm, body)
		tex := folder + "/" + body.ID + ".png"
		if err := writePNG(tex, surface); err != nil {
			return err
		}
		material, err := resource.Encode(&resource.Material{Header: resource.NewHeader(resource.KindMaterial), Texture: tex, Alpha: resource.AlphaSettings{Mode: "cutout"}})
		if err != nil {
			return err
		}
		path := folder + "/" + body.ID + ".material.yaml"
		if err = write(path, material); err != nil {
			return err
		}
		d := 2 * body.Radius
		objects = append(objects, sceneformat.ObjectDoc{ID: body.ID, Mesh: "plane", X: body.X, Y: body.Surface, PosZ: body.Z, ScaleX: &d, ScaleZ: &d, Material: path, CastShadow: "off", Properties: map[string]any{"animeKind": "cel_subject"}})
	}
	doc.Name = spot.Name
	doc.Layers = []sceneformat.LayerDoc{{Name: "District", Objects: objects}}
	return nil
}

func crownGLB(mesh render3d.Mesh, atlas image.Image) ([]byte, error) {
	built, err := scenemodel.Build(&sceneformat.SceneDoc{Version: sceneformat.CurrentVersion, Layers: []sceneformat.LayerDoc{{Name: "world"}}}, scene3d.NewScene().Root(), nil)
	if err != nil {
		return nil, err
	}
	node := scene3d.NewNode("leaves")
	if err = built.Layers["world"].AddChild(node); err != nil {
		return nil, err
	}
	built.Objects["leaves"] = node
	mat := scenemodel.Material{BaseColor: math3d.Vec4{X: .82, Y: .87, Z: .8, W: 1}, BaseColorTexture: &scenemodel.Texture{Name: "leaves", Image: atlas}, AlphaMode: render3d.AlphaMask, AlphaCutoff: .36, DoubleSided: true, Roughness: 1}
	built.Drawables = []*scenemodel.Drawable{{Node: node, Object: "leaves", Parts: []scenemodel.Part{{Mesh: mesh, MeshID: 1, MaterialID: 1, Material: mat}}}}
	var buf bytes.Buffer
	err = scenemodel.ExportGLB(built, &buf, scenemodel.ExportOptions{})
	return buf.Bytes(), err
}

func lakeTexture(hm *world3d.Heightmap, body world.WaterBodyDef) *image.NRGBA {
	const side = 512
	surface := image.NewNRGBA(image.Rect(0, 0, side, side))
	for row := range side {
		for col := range side {
			u, v := (float32(col)+.5)*2/side-1, (float32(row)+.5)*2/side-1
			if u*u+v*v > 1 {
				continue
			}
			x, z := body.X+body.Radius*u, body.Z+body.Radius*v
			depth := min(max(float64(body.Surface-world.GroundHeight(hm, x, z))*.55, 0), 1)
			// Freeze the two world-space waves from the client's lake shader at t=0.
			rx, rz := .88*float64(x), 3.4*float64(z)
			wave := math.Sin(rz+1.91*math.Sin(rx)) + .51*math.Sin(rz*2.39+math.Sin(rx*3.4))
			glint := min(1, max(0, (wave-1.34)/.17))
			light := 12*wave + 86*glint*glint*(3-2*glint)
			surface.SetNRGBA(col, row, color.NRGBA{R: uint8(102 - 64*depth + light), G: uint8(min(255, 206-68*depth+light)), B: uint8(min(255, 205-27*depth+light)), A: 255})
		}
	}
	return surface
}
