package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

var skyColor = core.RGB(0x88c5f7)

const (
	cameraFOV      = 0.92
	cameraNear     = 0.1
	cameraFar      = 160.0
	cameraDistance = 13.5
	cameraPitch    = 0.48
	cameraLift     = 1.5
)

type toonRenderer struct {
	toon     *render3d.ToonRenderer
	camera   *render3d.CameraBuffer
	defaults *render3d.MaterialDefaults

	boxMesh       *render3d.GPUMesh
	boxOutline    *render3d.GPUMesh
	discMesh      *render3d.GPUMesh
	sphereMesh    *render3d.GPUMesh
	sphereOutline *render3d.GPUMesh

	matFloor     *render3d.GPUToonMaterial
	matPillar    *render3d.GPUToonMaterial
	matBoss      *render3d.GPUToonMaterial
	matBossCast  *render3d.GPUToonMaterial
	matTelegraph *render3d.GPUToonMaterial
	matShield    *render3d.GPUToonMaterial
	matClasses   [3]*render3d.GPUToonMaterial

	draws  []render3d.ToonDraw
	frames int
}

func (r *toonRenderer) setup(cx *core.Scope, dev *gpu.Device) error {
	*r = toonRenderer{}

	cam, err := render3d.NewCameraBuffer(cx, dev)
	if err != nil {
		return fmt.Errorf("camera buffer: %w", err)
	}
	defaults, err := render3d.NewMaterialDefaults(cx, dev, render3d.MaterialDefaultsOptions{Retained: true})
	if err != nil {
		return fmt.Errorf("material defaults: %w", err)
	}
	toon, err := render3d.NewToonRenderer(cx, dev, render3d.ToonRendererOptions{
		Label:           "aether.toon",
		CameraLayout:    cam.Layout(),
		DepthFormat:     gpu.FormatDepth24Plus,
		InitialCapacity: 64,
		Retained:        true,
	})
	if err != nil {
		return fmt.Errorf("toon renderer: %w", err)
	}

	rawBox := unitCubeMesh()
	smoothBox, err := render3d.SmoothOutlineNormals(rawBox)
	if err != nil {
		return fmt.Errorf("smooth cube normals: %w", err)
	}
	boxMesh, err := render3d.UploadMesh(cx, dev, rawBox, render3d.MeshUpload{Label: "aether.box", Retained: true})
	if err != nil {
		return fmt.Errorf("upload box: %w", err)
	}
	boxOutline, err := render3d.UploadMesh(cx, dev, smoothBox, render3d.MeshUpload{Label: "aether.box.outline", Retained: true})
	if err != nil {
		return fmt.Errorf("upload box outline: %w", err)
	}

	rawSphere := unitSphereMesh(14, 20)
	smoothSphere, err := render3d.SmoothOutlineNormals(rawSphere)
	if err != nil {
		return fmt.Errorf("smooth sphere normals: %w", err)
	}
	sphereMesh, err := render3d.UploadMesh(cx, dev, rawSphere, render3d.MeshUpload{Label: "aether.sphere", Retained: true})
	if err != nil {
		return fmt.Errorf("upload sphere: %w", err)
	}
	sphereOutline, err := render3d.UploadMesh(cx, dev, smoothSphere, render3d.MeshUpload{Label: "aether.sphere.outline", Retained: true})
	if err != nil {
		return fmt.Errorf("upload sphere outline: %w", err)
	}

	discMesh, err := render3d.UploadMesh(cx, dev, unitDiscMesh(36), render3d.MeshUpload{Label: "aether.disc", Retained: true})
	if err != nil {
		return fmt.Errorf("upload disc: %w", err)
	}

	makeMat := func(label string, base [3]float32, shadow [3]float32, outline float32) (*render3d.GPUToonMaterial, error) {
		m := render3d.DefaultToonMaterial()
		m.BaseColorFactor = [4]float32{base[0], base[1], base[2], 1}
		m.ShadowColor = shadow
		m.Bands = 3
		m.BandSmoothness = 0.04
		m.SpecularColor = [3]float32{0.35, 0.36, 0.42}
		m.SpecularThreshold = 0.65
		m.RimColor = [3]float32{0.55, 0.78, 0.98}
		m.RimThreshold = 0.7
		m.OutlineColor = [4]float32{0.08, 0.09, 0.16, 1}
		m.OutlineWidth = outline
		m.OutlineClipSpace = outline > 0
		return toon.NewMaterial(cx, dev, defaults, m, label)
	}

	r.toon = toon
	r.camera = cam
	r.defaults = defaults
	r.boxMesh = boxMesh
	r.boxOutline = boxOutline
	r.sphereMesh = sphereMesh
	r.sphereOutline = sphereOutline
	r.discMesh = discMesh

	if r.matFloor, err = makeMat("floor", [3]float32{0.62, 0.78, 0.60}, [3]float32{0.42, 0.56, 0.50}, 0); err != nil {
		return err
	}
	if r.matPillar, err = makeMat("pillar", [3]float32{0.86, 0.85, 0.80}, [3]float32{0.55, 0.58, 0.68}, 0.004); err != nil {
		return err
	}
	if r.matBoss, err = makeMat("boss", [3]float32{0.78, 0.24, 0.30}, [3]float32{0.35, 0.14, 0.28}, 0.008); err != nil {
		return err
	}
	if r.matBossCast, err = makeMat("boss.cast", [3]float32{0.96, 0.48, 0.18}, [3]float32{0.52, 0.20, 0.16}, 0.01); err != nil {
		return err
	}
	if r.matTelegraph, err = makeMat("telegraph", [3]float32{0.94, 0.22, 0.22}, [3]float32{0.78, 0.14, 0.16}, 0); err != nil {
		return err
	}
	if r.matShield, err = makeMat("shield", [3]float32{0.42, 0.86, 1.0}, [3]float32{0.24, 0.52, 0.78}, 0.007); err != nil {
		return err
	}
	if r.matClasses[0], err = makeMat("class.vanguard", [3]float32{0.25, 0.68, 0.96}, [3]float32{0.15, 0.36, 0.62}, 0.006); err != nil {
		return err
	}
	if r.matClasses[1], err = makeMat("class.cleric", [3]float32{0.32, 0.84, 0.56}, [3]float32{0.18, 0.48, 0.36}, 0.006); err != nil {
		return err
	}
	if r.matClasses[2], err = makeMat("class.arcanist", [3]float32{0.92, 0.42, 0.72}, [3]float32{0.48, 0.22, 0.46}, 0.006); err != nil {
		return err
	}
	return nil
}

func (r *toonRenderer) ready() bool {
	return r.toon != nil && r.toon.Valid()
}

func (r *toonRenderer) draw(frame *gpu.Frame, snap protocol.Snapshot, localPeer netplay.PeerID, camYaw float32) error {
	if !r.ready() {
		return nil
	}
	dev := frame.Device()
	w, h := frame.Size()
	if w <= 0 || h <= 0 {
		return nil
	}

	focus := math3d.Vec3{Y: cameraLift}
	for _, p := range snap.Players {
		if p.PeerID == localPeer {
			focus = math3d.Vec3{X: p.X, Y: p.Y + cameraLift, Z: p.Z}
			break
		}
	}

	orbit := scene3d.NewOrbitController(focus, cameraDistance)
	orbit.SetAngles(camYaw, cameraPitch)
	cam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, cameraFOV, float32(w)/float32(h), cameraNear, cameraFar)
	orbit.Apply(cam)
	r.camera.WriteCamera(cam)

	r.draws = r.draws[:0]

	// Circular stylized sanctuary arena floor and perimeter pillars.
	arenaR := sim.DefaultArenaRadius
	r.draws = append(r.draws, render3d.ToonDraw{
		Mesh:      r.discMesh,
		Material:  r.matFloor,
		Transform: math3d.Scale(math3d.Vec3{X: arenaR, Y: 1, Z: arenaR}),
	})
	const pillarCount = 8
	for i := range pillarCount {
		ang := float64(i) * (2 * math.Pi / pillarCount)
		px := float32(math.Cos(ang)) * (arenaR - 0.6)
		pz := float32(math.Sin(ang)) * (arenaR - 0.6)
		r.draws = append(r.draws, render3d.ToonDraw{
			Mesh:        r.boxMesh,
			OutlineMesh: r.boxOutline,
			Material:    r.matPillar,
			Transform:   math3d.Translate(math3d.Vec3{X: px, Y: 1.8, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 3.6, Z: 1.0})),
		})
	}

	// Boss AOE telegraph ring on the ground when casting Solar Nova.
	if snap.Boss.TelegraphRadius > 0 {
		pulse := 0.25 + 0.75*snap.Boss.TelegraphProgress
		rad := snap.Boss.TelegraphRadius * pulse
		r.draws = append(r.draws, render3d.ToonDraw{
			Mesh:      r.discMesh,
			Material:  r.matTelegraph,
			Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.05, Z: snap.Boss.TelegraphZ}).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: 1, Z: rad})),
		})
	}

	// Boss stylized sentinel silhouette (torso + floating core).
	if snap.Boss.HP > 0 {
		bossMat := r.matBoss
		if snap.Boss.CastName != "" {
			bossMat = r.matBossCast
		}
		bossBase := math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: snap.Boss.Y, Z: snap.Boss.Z}).Mul(math3d.RotateY(snap.Boss.Yaw))
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    bossMat,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 1.6})).Mul(math3d.Scale(math3d.Vec3{X: 2.0, Y: 2.6, Z: 1.5})),
			},
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    bossMat,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 3.4})).Mul(math3d.Scale(math3d.Vec3{X: 0.85, Y: 0.85, Z: 0.85})),
			},
		)
	}

	// Party members rendered as cel-shaded stylized rigs (body + head).
	for _, p := range snap.Players {
		mat := r.matClasses[int(p.Class)%len(r.matClasses)]
		if p.Flags&protocol.PlayerFlagShielded != 0 {
			mat = r.matShield
		}
		heightScale := float32(1.0)
		if p.Flags&protocol.PlayerFlagDown != 0 {
			heightScale = 0.35
		}
		base := math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z}).Mul(math3d.RotateY(p.Yaw))
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    mat,
				Transform:   base.Mul(math3d.Translate(math3d.Vec3{Y: 0.75 * heightScale})).Mul(math3d.Scale(math3d.Vec3{X: 0.75, Y: 1.3 * heightScale, Z: 0.55})),
			},
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    mat,
				Transform:   base.Mul(math3d.Translate(math3d.Vec3{Y: 1.72 * heightScale})).Mul(math3d.Scale(math3d.Vec3{X: 0.42, Y: 0.42, Z: 0.42})),
			},
		)
	}

	light := render3d.ToonLight{
		Key: render3d.DirectionalLight{
			Direction: math3d.Vec3{X: -0.45, Y: -0.82, Z: -0.35}.Norm(),
			Color:     math3d.Vec3{X: 1.0, Y: 0.97, Z: 0.92},
			Intensity: 1.05,
		},
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.24, Y: 0.30, Z: 0.42},
			Intensity: 1.0,
		},
	}

	r.toon.Begin()
	pass := frame.BeginRenderPass(gpu.RenderPassDesc{Label: "aether.toon.pass"})
	pass.ClearColor(skyColor)
	pass.ClearDepth(1)
	if err := r.toon.Draw(dev, pass, r.camera.BindGroup(), light, r.draws...); err != nil {
		pass.End()
		return err
	}
	pass.End()
	frame.Submit()
	r.frames++
	return nil
}

func unitCubeMesh() render3d.Mesh {
	var m render3d.Mesh
	faces := []struct{ n, u, v math3d.Vec3 }{
		{n: math3d.Vec3{X: 1}, u: math3d.Vec3{Z: -1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{X: -1}, u: math3d.Vec3{Z: 1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{Y: 1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Z: -1}},
		{n: math3d.Vec3{Y: -1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Z: 1}},
		{n: math3d.Vec3{Z: 1}, u: math3d.Vec3{X: 1}, v: math3d.Vec3{Y: 1}},
		{n: math3d.Vec3{Z: -1}, u: math3d.Vec3{X: -1}, v: math3d.Vec3{Y: 1}},
	}
	for _, f := range faces {
		base := uint32(len(m.Positions))
		for _, c := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			p := f.n.Add(f.u.Scale(c[0])).Add(f.v.Scale(c[1])).Scale(0.5)
			m.Positions = append(m.Positions, p)
			m.Normals = append(m.Normals, f.n)
			m.UVs = append(m.UVs, math3d.Vec2{X: (c[0] + 1) / 2, Y: (1 - c[1]) / 2})
		}
		m.Indices = append(m.Indices, base, base+1, base+2, base, base+2, base+3)
	}
	return m
}

func unitSphereMesh(stacks, slices int) render3d.Mesh {
	var m render3d.Mesh
	for iy := 0; iy <= stacks; iy++ {
		v := float32(iy) / float32(stacks)
		theta := float64(v) * math.Pi
		sinT, cosT := math.Sin(theta), math.Cos(theta)
		for ix := 0; ix <= slices; ix++ {
			u := float32(ix) / float32(slices)
			phi := float64(u) * 2 * math.Pi
			sinP, cosP := math.Sin(phi), math.Cos(phi)
			n := math3d.Vec3{
				X: float32(sinT * cosP),
				Y: float32(cosT),
				Z: float32(sinT * sinP),
			}
			m.Positions = append(m.Positions, n)
			m.Normals = append(m.Normals, n)
			m.UVs = append(m.UVs, math3d.Vec2{X: u, Y: v})
		}
	}
	stride := uint32(slices + 1)
	for iy := uint32(0); iy < uint32(stacks); iy++ {
		for ix := uint32(0); ix < uint32(slices); ix++ {
			a := iy*stride + ix
			b := a + stride
			c := b + 1
			d := a + 1
			m.Indices = append(m.Indices, a, c, b, a, d, c)
		}
	}
	return m
}

func unitDiscMesh(segments int) render3d.Mesh {
	up := math3d.Vec3Up()
	m := render3d.Mesh{
		Positions: []math3d.Vec3{{}},
		Normals:   []math3d.Vec3{up},
		UVs:       []math3d.Vec2{{X: 0.5, Y: 0.5}},
	}
	for i := 0; i <= segments; i++ {
		ang := float64(i) * (2 * math.Pi / float64(segments))
		x := float32(math.Cos(ang))
		z := float32(math.Sin(ang))
		m.Positions = append(m.Positions, math3d.Vec3{X: x, Z: z})
		m.Normals = append(m.Normals, up)
		m.UVs = append(m.UVs, math3d.Vec2{X: 0.5 + x*0.5, Y: 0.5 + z*0.5})
	}
	for i := uint32(1); i <= uint32(segments); i++ {
		// Counter-clockwise when viewed from +Y.
		m.Indices = append(m.Indices, 0, i+1, i)
	}
	return m
}
