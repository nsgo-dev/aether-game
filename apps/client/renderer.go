package main

import (
	"fmt"
	"math"
	"time"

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
	cameraDistance = 14.0
	cameraPitch    = 0.48
	cameraLift     = 1.5
)

type activeVFX struct {
	ev        protocol.CombatEvent
	startedAt time.Time
	duration  time.Duration
}

type toonRenderer struct {
	toon     *render3d.ToonRenderer
	camera   *render3d.CameraBuffer
	defaults *render3d.MaterialDefaults

	boxMesh       *render3d.GPUMesh
	boxOutline    *render3d.GPUMesh
	discMesh      *render3d.GPUMesh
	sphereMesh    *render3d.GPUMesh
	sphereOutline *render3d.GPUMesh

	matFloor       *render3d.GPUToonMaterial
	matFloorInner  *render3d.GPUToonMaterial
	matPillar      *render3d.GPUToonMaterial
	matBossP1      *render3d.GPUToonMaterial
	matBossP2      *render3d.GPUToonMaterial
	matBossCast    *render3d.GPUToonMaterial
	matBossExposed *render3d.GPUToonMaterial
	matAvoid       *render3d.GPUToonMaterial
	matStack       *render3d.GPUToonMaterial
	matShield      *render3d.GPUToonMaterial
	matCurse       *render3d.GPUToonMaterial
	matHealFX      *render3d.GPUToonMaterial
	matArcaneFX    *render3d.GPUToonMaterial
	matGoldFX      *render3d.GPUToonMaterial
	matSkin        *render3d.GPUToonMaterial
	matClasses     [3]*render3d.GPUToonMaterial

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
		InitialCapacity: 128,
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
		m.RimColor = [3]float32{0.58, 0.80, 0.98}
		m.RimThreshold = 0.70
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

	if r.matFloor, err = makeMat("floor", [3]float32{0.62, 0.79, 0.60}, [3]float32{0.42, 0.56, 0.50}, 0); err != nil {
		return err
	}
	if r.matFloorInner, err = makeMat("floor.inner", [3]float32{0.82, 0.84, 0.79}, [3]float32{0.58, 0.62, 0.68}, 0); err != nil {
		return err
	}
	if r.matPillar, err = makeMat("pillar", [3]float32{0.88, 0.87, 0.82}, [3]float32{0.56, 0.59, 0.69}, 0.004); err != nil {
		return err
	}
	if r.matBossP1, err = makeMat("boss.p1", [3]float32{0.78, 0.24, 0.30}, [3]float32{0.35, 0.14, 0.28}, 0.008); err != nil {
		return err
	}
	if r.matBossP2, err = makeMat("boss.p2", [3]float32{0.58, 0.20, 0.78}, [3]float32{0.26, 0.10, 0.42}, 0.009); err != nil {
		return err
	}
	if r.matBossCast, err = makeMat("boss.cast", [3]float32{0.96, 0.48, 0.18}, [3]float32{0.52, 0.20, 0.16}, 0.010); err != nil {
		return err
	}
	if r.matBossExposed, err = makeMat("boss.exposed", [3]float32{0.98, 0.86, 0.42}, [3]float32{0.68, 0.52, 0.22}, 0.010); err != nil {
		return err
	}
	if r.matAvoid, err = makeMat("telegraph.avoid", [3]float32{0.94, 0.22, 0.22}, [3]float32{0.78, 0.14, 0.16}, 0); err != nil {
		return err
	}
	if r.matStack, err = makeMat("telegraph.stack", [3]float32{0.96, 0.82, 0.24}, [3]float32{0.76, 0.60, 0.16}, 0); err != nil {
		return err
	}
	if r.matShield, err = makeMat("shield", [3]float32{0.42, 0.86, 1.0}, [3]float32{0.24, 0.52, 0.78}, 0.006); err != nil {
		return err
	}
	if r.matCurse, err = makeMat("curse", [3]float32{0.68, 0.22, 0.92}, [3]float32{0.34, 0.10, 0.52}, 0.005); err != nil {
		return err
	}
	if r.matHealFX, err = makeMat("fx.heal", [3]float32{0.34, 0.94, 0.62}, [3]float32{0.20, 0.64, 0.42}, 0); err != nil {
		return err
	}
	if r.matArcaneFX, err = makeMat("fx.arcane", [3]float32{0.94, 0.46, 0.86}, [3]float32{0.58, 0.24, 0.62}, 0); err != nil {
		return err
	}
	if r.matGoldFX, err = makeMat("fx.gold", [3]float32{0.98, 0.84, 0.34}, [3]float32{0.66, 0.50, 0.16}, 0); err != nil {
		return err
	}
	if r.matSkin, err = makeMat("skin", [3]float32{0.98, 0.87, 0.79}, [3]float32{0.76, 0.61, 0.58}, 0.005); err != nil {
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

func (r *toonRenderer) draw(frame *gpu.Frame, snap protocol.Snapshot, localPeer netplay.PeerID, allyTarget netplay.PeerID, camYaw float32, vfx []activeVFX, now time.Time) error {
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
	animT := float32(snap.Tick) / float32(sim.DefaultTickRate)

	// Stylized sanctuary arena: grass outer ring + stone inner circle + perimeter pillars.
	arenaR := sim.DefaultArenaRadius
	r.draws = append(r.draws,
		render3d.ToonDraw{
			Mesh:      r.discMesh,
			Material:  r.matFloor,
			Transform: math3d.Scale(math3d.Vec3{X: arenaR, Y: 1, Z: arenaR}),
		},
		render3d.ToonDraw{
			Mesh:      r.discMesh,
			Material:  r.matFloorInner,
			Transform: math3d.Translate(math3d.Vec3{Y: 0.015}).Mul(math3d.Scale(math3d.Vec3{X: arenaR * 0.62, Y: 1, Z: arenaR * 0.62})),
		},
	)
	const pillarCount = 8
	for i := range pillarCount {
		ang := float64(i) * (2 * math.Pi / pillarCount)
		px := float32(math.Cos(ang)) * (arenaR - 0.6)
		pz := float32(math.Sin(ang)) * (arenaR - 0.6)
		r.draws = append(r.draws, render3d.ToonDraw{
			Mesh:        r.boxMesh,
			OutlineMesh: r.boxOutline,
			Material:    r.matPillar,
			Transform:   math3d.Translate(math3d.Vec3{X: px, Y: 1.9, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 3.8, Z: 1.0})),
		})
	}

	// Boss floor telegraph: red Avoid circle (Solar Nova) or gold Stack circle (Aether Convergence).
	if snap.Boss.TelegraphRadius > 0 && snap.Boss.TelegraphKind != protocol.TelegraphNone {
		teleMat := r.matAvoid
		if snap.Boss.TelegraphKind == protocol.TelegraphStack {
			teleMat = r.matStack
		}
		// Outer full-radius boundary disc + inner growing fill disc.
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  teleMat,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.04, Z: snap.Boss.TelegraphZ}).Mul(math3d.Scale(math3d.Vec3{X: snap.Boss.TelegraphRadius, Y: 1, Z: snap.Boss.TelegraphRadius})),
			},
		)
		innerR := snap.Boss.TelegraphRadius * (0.15 + 0.85*snap.Boss.TelegraphProgress)
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.TelegraphX, Y: 0.06, Z: snap.Boss.TelegraphZ}).Mul(math3d.Scale(math3d.Vec3{X: innerR, Y: 1, Z: innerR})),
			},
		)
	}

	// Boss multi-part sentinel silhouette with Phase 1/2, cast, and exposed visual states.
	if snap.Boss.HP > 0 {
		bossMat := r.matBossP1
		if snap.Boss.Phase >= 2 {
			bossMat = r.matBossP2
		}
		if snap.Boss.CastName != "" {
			bossMat = r.matBossCast
		}
		if snap.Boss.Flags&protocol.BossFlagExposed != 0 {
			bossMat = r.matBossExposed
		}
		bob := float32(math.Sin(float64(animT*2.8))) * 0.14
		bossBase := math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: snap.Boss.Y, Z: snap.Boss.Z}).Mul(math3d.RotateY(snap.Boss.Yaw))
		r.draws = append(r.draws,
			// Target indicator ring under boss.
			render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matAvoid,
				Transform: math3d.Translate(math3d.Vec3{X: snap.Boss.X, Y: 0.03, Z: snap.Boss.Z}).Mul(math3d.Scale(math3d.Vec3{X: 2.3, Y: 1, Z: 2.3})),
			},
			// Torso
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    bossMat,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 1.65 + bob})).Mul(math3d.Scale(math3d.Vec3{X: 2.1, Y: 2.6, Z: 1.5})),
			},
			// Pauldrons
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    r.matGoldFX,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{X: -1.4, Y: 2.55 + bob})).Mul(math3d.Scale(math3d.Vec3{X: 0.75, Y: 0.75, Z: 0.9})),
			},
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    r.matGoldFX,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{X: 1.4, Y: 2.55 + bob})).Mul(math3d.Scale(math3d.Vec3{X: 0.75, Y: 0.75, Z: 0.9})),
			},
			// Floating crown core
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    bossMat,
				Transform:   bossBase.Mul(math3d.Translate(math3d.Vec3{Y: 3.55 + bob*1.5})).Mul(math3d.Scale(math3d.Vec3{X: 0.85, Y: 0.85, Z: 0.85})),
			},
		)
	}

	// Party members (human + AI companions) rendered as stylized multi-part anime rigs.
	for _, p := range snap.Players {
		clsMat := r.matClasses[int(p.Class)%len(r.matClasses)]
		bodyMat := clsMat
		if p.Flags&protocol.PlayerFlagShielded != 0 {
			bodyMat = r.matShield
		}
		hScale := float32(1.0)
		if p.Flags&protocol.PlayerFlagDown != 0 {
			hScale = 0.35
		}
		castPulse := float32(1.0)
		if p.CastingSlot > 0 {
			castPulse = 1.0 + 0.14*float32(math.Sin(float64(animT*14)))
		}
		base := math3d.Translate(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z}).Mul(math3d.RotateY(p.Yaw))

		// Friendly target ring when selected by local player (e.g. for Cleric heals).
		if allyTarget != 0 && p.PeerID == allyTarget {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matHealFX,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: 0.035, Z: p.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.15, Y: 1, Z: 1.15})),
			})
		}
		// Shield aura ring under shielded player.
		if p.Flags&protocol.PlayerFlagShielded != 0 {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: p.X, Y: 0.03, Z: p.Z}).Mul(math3d.Scale(math3d.Vec3{X: 1.0, Y: 1, Z: 1.0})),
			})
		}

		// Outfit torso + head + role weapon silhouette.
		r.draws = append(r.draws,
			render3d.ToonDraw{
				Mesh:        r.boxMesh,
				OutlineMesh: r.boxOutline,
				Material:    bodyMat,
				Transform:   base.Mul(math3d.Translate(math3d.Vec3{Y: 0.72 * hScale})).Mul(math3d.Scale(math3d.Vec3{X: 0.72, Y: 1.28 * hScale, Z: 0.50})),
			},
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    r.matSkin,
				Transform:   base.Mul(math3d.Translate(math3d.Vec3{Y: 1.66 * hScale})).Mul(math3d.Scale(math3d.Vec3{X: 0.36, Y: 0.36, Z: 0.36})),
			},
			// Hair crown accent
			render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    clsMat,
				Transform:   base.Mul(math3d.Translate(math3d.Vec3{Y: 1.82 * hScale, Z: -0.06})).Mul(math3d.Scale(math3d.Vec3{X: 0.39, Y: 0.30, Z: 0.39})),
			},
		)

		// Role-distinct equipment silhouette.
		switch p.Class {
		case 0: // Vanguard shield + blade
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.boxMesh,
					OutlineMesh: r.boxOutline,
					Material:    r.matGoldFX,
					Transform:   base.Mul(math3d.Translate(math3d.Vec3{X: -0.58, Y: 0.9 * hScale, Z: 0.25})).Mul(math3d.Scale(math3d.Vec3{X: 0.16, Y: 0.95 * hScale, Z: 0.65})),
				},
			)
		case 1: // Cleric holy staff orb
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.sphereMesh,
					OutlineMesh: r.sphereOutline,
					Material:    r.matHealFX,
					Transform:   base.Mul(math3d.Translate(math3d.Vec3{X: 0.56, Y: 1.45 * hScale, Z: 0.2})).Mul(math3d.Scale(math3d.Vec3{X: 0.22 * castPulse, Y: 0.22 * castPulse, Z: 0.22 * castPulse})),
				},
			)
		default: // Arcanist floating grimoire / star orb
			r.draws = append(r.draws,
				render3d.ToonDraw{
					Mesh:        r.sphereMesh,
					OutlineMesh: r.sphereOutline,
					Material:    r.matArcaneFX,
					Transform:   base.Mul(math3d.Translate(math3d.Vec3{X: 0.62, Y: 1.35 * hScale, Z: 0.25})).Mul(math3d.Scale(math3d.Vec3{X: 0.24 * castPulse, Y: 0.24 * castPulse, Z: 0.24 * castPulse})),
				},
			)
		}

		// Cursed debuff warning orb hovering above cursed ally (signals Cleric to Purify).
		if p.Flags&protocol.PlayerFlagCursed != 0 {
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:        r.sphereMesh,
				OutlineMesh: r.sphereOutline,
				Material:    r.matCurse,
				Transform:   math3d.Translate(math3d.Vec3{X: p.X, Y: 2.45 + 0.12*float32(math.Sin(float64(animT*8))), Z: p.Z}).Mul(math3d.Scale(math3d.Vec3{X: 0.28, Y: 0.28, Z: 0.28})),
			})
		}
	}

	// Short-lived 3D combat VFX (projectiles, heal pillars, interrupt bursts, taunt rings).
	for _, fx := range vfx {
		u := float32(now.Sub(fx.startedAt).Seconds() / fx.duration.Seconds())
		if u < 0 || u > 1 {
			continue
		}
		switch fx.ev.Kind {
		case protocol.EventCastHit:
			px := fx.ev.FromX + (fx.ev.ToX-fx.ev.FromX)*u
			pz := fx.ev.FromZ + (fx.ev.ToZ-fx.ev.FromZ)*u
			py := 1.2 + float32(math.Sin(float64(u)*math.Pi))*0.9
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.sphereMesh,
				Material:  r.matArcaneFX,
				Transform: math3d.Translate(math3d.Vec3{X: px, Y: py, Z: pz}).Mul(math3d.Scale(math3d.Vec3{X: 0.34, Y: 0.34, Z: 0.34})),
			})
		case protocol.EventHeal, protocol.EventDispel:
			scaleR := 0.8 + 0.7*u
			height := 2.8 * (1.0 - 0.5*u)
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.boxMesh,
				Material:  r.matHealFX,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: height * 0.5, Z: fx.ev.ToZ}).Mul(math3d.Scale(math3d.Vec3{X: 0.35 * scaleR, Y: height, Z: 0.35 * scaleR})),
			})
		case protocol.EventInterrupt, protocol.EventPhaseChange:
			burst := 0.6 + 1.8*u
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.sphereMesh,
				Material:  r.matGoldFX,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.ToX, Y: 2.6, Z: fx.ev.ToZ}).Mul(math3d.Scale(math3d.Vec3{X: burst, Y: burst, Z: burst})),
			})
		case protocol.EventTaunt:
			rad := 1.0 + 3.2*u
			r.draws = append(r.draws, render3d.ToonDraw{
				Mesh:      r.discMesh,
				Material:  r.matShield,
				Transform: math3d.Translate(math3d.Vec3{X: fx.ev.FromX, Y: 0.08, Z: fx.ev.FromZ}).Mul(math3d.Scale(math3d.Vec3{X: rad, Y: 1, Z: rad})),
			})
		}
	}

	light := render3d.ToonLight{
		Key: render3d.DirectionalLight{
			Direction: math3d.Vec3{X: -0.45, Y: -0.82, Z: -0.35}.Norm(),
			Color:     math3d.Vec3{X: 1.0, Y: 0.97, Z: 0.92},
			Intensity: 1.05,
		},
		Ambient: render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.25, Y: 0.31, Z: 0.44},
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
		m.Indices = append(m.Indices, 0, i+1, i)
	}
	return m
}
