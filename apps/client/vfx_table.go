package main

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/particles"
	"github.com/nsgo-dev/nsgo/core"
)

// vfxShape is the emission silhouette of a skill or reaction effect.
type vfxShape uint8

const (
	vfxSpark  vfxShape = iota + 1 // radial impact sparks around the target
	vfxRing                       // flat ground ring sweeping outward
	vfxCone                       // forward blast cone from the caster toward the target
	vfxColumn                     // vertical pillar of light rising from the ground
	vfxDome                       // hemispherical shell settling around the target
	vfxSpiral                     // orbiting motes climbing in a helix
	vfxMeteor                     // streaks falling from the sky onto the target
	vfxNova                       // fast spherical shockwave from the target
	vfxBeam                       // trail of motes along the caster-to-target line
)

// vfxDef is one skill or reaction effect: its silhouette, two-tone color (bright core fading to the edge color), particle count and size, and whether particles stretch into motion trails.
type vfxDef struct {
	Shape  vfxShape
	Core   uint32
	Edge   uint32
	Count  int
	Radius float32
	Trail  bool
}

// skillVFX holds one effect per ability id in data/classes.yaml. Every entry has its own color pair, and within a class no two skills share a silhouette and color; TestSkillVFXTableCoversEverySkillAndReaction keeps the table in step with the data.
var skillVFX = map[string]vfxDef{
	// Vanguard (tank)
	"shield-slam":       {Shape: vfxSpark, Core: 0xe0f2fe, Edge: 0x0ea5e9, Count: 34, Radius: 0.4, Trail: true},
	"taunt-roar":        {Shape: vfxRing, Core: 0xfef08a, Edge: 0xf59e0b, Count: 42, Radius: 1.2, Trail: true},
	"aegis-ward":        {Shape: vfxDome, Core: 0xdbeafe, Edge: 0x3b82f6, Count: 40, Radius: 1.1},
	"disrupt-bash":      {Shape: vfxCone, Core: 0xfae8ff, Edge: 0xc026d3, Count: 30, Radius: 0.5, Trail: true},
	"gale-shatter":      {Shape: vfxNova, Core: 0xd1fae5, Edge: 0x10b981, Count: 80, Radius: 0.6, Trail: true},
	"celestial-bastion": {Shape: vfxColumn, Core: 0xfff7ed, Edge: 0xf97316, Count: 96, Radius: 2.2},
	// Cleric (healer)
	"radiant-bolt":       {Shape: vfxBeam, Core: 0xfefce8, Edge: 0xeab308, Count: 30, Radius: 0.25},
	"holy-mend":          {Shape: vfxSpiral, Core: 0xf0fdf4, Edge: 0x22c55e, Count: 40, Radius: 0.8},
	"purify-pulse":       {Shape: vfxRing, Core: 0xecfeff, Edge: 0x06b6d4, Count: 44, Radius: 1.0, Trail: true},
	"sanctuary-barrier":  {Shape: vfxDome, Core: 0xfef9c3, Edge: 0x84cc16, Count: 64, Radius: 2.4},
	"radiant-bloom":      {Shape: vfxNova, Core: 0xe0e7ff, Edge: 0x818cf8, Count: 76, Radius: 0.7},
	"astral-benediction": {Shape: vfxColumn, Core: 0xfdf4ff, Edge: 0xe879f9, Count: 96, Radius: 2.6},
	// Arcanist (damage)
	"arcane-bolt":         {Shape: vfxBeam, Core: 0xf3e8ff, Edge: 0x9333ea, Count: 30, Radius: 0.22, Trail: true},
	"solar-burn":          {Shape: vfxSpark, Core: 0xfef3c7, Edge: 0xdc2626, Count: 38, Radius: 0.5},
	"frost-interrupt":     {Shape: vfxCone, Core: 0xf0f9ff, Edge: 0x38bdf8, Count: 30, Radius: 0.45, Trail: true},
	"starfall-burst":      {Shape: vfxMeteor, Core: 0xede9fe, Edge: 0x7c3aed, Count: 40, Radius: 1.4},
	"storm-nova":          {Shape: vfxNova, Core: 0xfaf5ff, Edge: 0xa855f7, Count: 90, Radius: 0.8, Trail: true},
	"celestial-cataclysm": {Shape: vfxMeteor, Core: 0xffedd5, Edge: 0xea580c, Count: 72, Radius: 2.6, Trail: true},
}

// reactionVFX holds one effect per elemental reaction id in data/combat_rules.yaml.
var reactionVFX = map[string]vfxDef{
	"steamburst":    {Shape: vfxNova, Core: 0xffffff, Edge: 0x94a3b8, Count: 70, Radius: 0.9},
	"flashfire":     {Shape: vfxSpark, Core: 0xfff1f2, Edge: 0xf43f5e, Count: 60, Radius: 0.6, Trail: true},
	"brittlecharge": {Shape: vfxSpiral, Core: 0xe0f2fe, Edge: 0x8b5cf6, Count: 56, Radius: 0.9, Trail: true},
	"galespread":    {Shape: vfxRing, Core: 0xccfbf1, Edge: 0x14b8a6, Count: 60, Radius: 1.6, Trail: true},
}

// vfxIndex maps the labels the server puts on combat events (data/classes.yaml skill labels and combat_rules.yaml reaction labels) to the ability or reaction id the tables above are keyed by.
type vfxIndex struct {
	skillByLabel    map[string]string
	reactionByLabel map[string]string
	dispelSkill     string
}

var vfxLabels = sync.OnceValue(func() vfxIndex {
	idx := vfxIndex{skillByLabel: map[string]string{}, reactionByLabel: map[string]string{}}
	if b, err := data.Load(); err == nil {
		for _, c := range b.Classes.Classes {
			for _, sk := range c.Skills {
				idx.skillByLabel[sk.Label] = sk.ID
				if sk.Kind == data.SkillDispel && idx.dispelSkill == "" {
					idx.dispelSkill = sk.ID
				}
			}
		}
	}
	if rules, err := data.LoadCombatRules(); err == nil {
		for _, r := range rules.Reactions {
			idx.reactionByLabel[r.Label] = r.ID
		}
	}
	return idx
})

// vfxForEvent returns the effect for a combat event carrying a player skill or reaction label, and the table key it came from. Monster casts, ticks and loot keep their generic effects (ok is false).
func vfxForEvent(ev protocol.CombatEvent) (vfxDef, string, bool) {
	idx := vfxLabels()
	switch ev.Kind {
	case protocol.EventReaction:
		id, ok := idx.reactionByLabel[ev.Label]
		if !ok {
			return vfxDef{}, "", false
		}
		def, ok := reactionVFX[id]
		return def, id, ok
	case protocol.EventCastHit, protocol.EventCritHit, protocol.EventSkillBurst, protocol.EventHeal, protocol.EventCritHeal,
		protocol.EventDispel, protocol.EventAbsorb, protocol.EventTaunt, protocol.EventInterrupt:
		// The third hit of a combo is labelled "<skill> III"; a dispel that removed effects is labelled "Dispelled xN".
		label := strings.TrimSuffix(ev.Label, " III")
		id, ok := idx.skillByLabel[label]
		if !ok && ev.Kind == protocol.EventDispel {
			id, ok = idx.dispelSkill, idx.dispelSkill != ""
		}
		if !ok {
			return vfxDef{}, "", false
		}
		def, ok := skillVFX[id]
		return def, id, ok
	}
	return vfxDef{}, "", false
}

// vfxEmitterConfig builds the one-shot particle emitter of def for ev. Taunts and self-centered effects play at the caster; everything else at the target.
func vfxEmitterConfig(def vfxDef, ev protocol.CombatEvent, crit bool, seed uint64) particles.Emitter3DConfig {
	at := math3d.Vec3{X: ev.ToX, Y: 1.1, Z: ev.ToZ}
	if ev.Kind == protocol.EventTaunt {
		at = math3d.Vec3{X: ev.FromX, Y: 1.1, Z: ev.FromZ}
	}
	dx, dz := ev.ToX-ev.FromX, ev.ToZ-ev.FromZ
	count := def.Count
	sizeScale := float32(1)
	if crit {
		count = count * 3 / 2
		sizeScale = 1.3
	}
	cfg := particles.Emitter3DConfig{
		Position:     at,
		Direction:    math3d.Vec3{Y: 1},
		Blend:        particles.BlendAdditive,
		MaxParticles: count + 8,
		LifetimeMin:  320 * time.Millisecond,
		LifetimeMax:  700 * time.Millisecond,
		SpeedMin:     2.0,
		SpeedMax:     5.0,
		Spread:       math.Pi,
		Drag:         2.4,
		SizeMin:      0.08 * sizeScale,
		SizeMax:      0.18 * sizeScale,
		SizeCurve:    particles.FloatCurve{{T: 0, Value: 1.1}, {T: 1, Value: 0.05}},
		ColorCurve: particles.ColorCurve{
			{T: 0.0, Color: core.RGBA(0xffffff, 0.95)},
			{T: 0.3, Color: core.RGBA(def.Core, 0.92)},
			{T: 0.75, Color: core.RGBA(def.Edge, 0.7)},
			{T: 1.0, Color: core.RGBA(def.Edge, 0.0)},
		},
		Seed: seed,
	}
	switch def.Shape {
	case vfxSpark:
		cfg.Shape = particles.Sphere(def.Radius)
		cfg.Gravity = math3d.Vec3{Y: -4}
		cfg.SpeedMin, cfg.SpeedMax = 3, 7.5
	case vfxRing:
		cfg.Position.Y = 0.3
		cfg.Shape = particles.Ring3D(def.Radius)
		cfg.Direction = math3d.Vec3{Y: 0.15}
		cfg.Spread = 1.45
		cfg.SpeedMin, cfg.SpeedMax = 4, 8
	case vfxCone:
		at = math3d.Vec3{X: ev.FromX, Y: 1.2, Z: ev.FromZ}
		cfg.Position = at
		cfg.Shape = particles.Cone(def.Radius, 0.35)
		cfg.Direction = math3d.Vec3{X: dx, Y: 0.1, Z: dz}
		if dx*dx+dz*dz < 1e-4 {
			cfg.Direction = math3d.Vec3{Z: 1}
		}
		cfg.Spread = 0.35
		cfg.SpeedMin, cfg.SpeedMax = 6, 11
		cfg.LifetimeMin, cfg.LifetimeMax = 180*time.Millisecond, 380*time.Millisecond
	case vfxColumn:
		cfg.Position.Y = 0.05
		cfg.Shape = particles.Box(def.Radius, 0.1, def.Radius)
		cfg.Spread = 0.12
		cfg.Drag = 0.6
		cfg.SpeedMin, cfg.SpeedMax = 5, 10
		cfg.LifetimeMin, cfg.LifetimeMax = 600*time.Millisecond, 1200*time.Millisecond
	case vfxDome:
		cfg.Position.Y = 0.1
		cfg.Shape = particles.Hemisphere(def.Radius)
		cfg.Spread = 0.4
		cfg.SpeedMin, cfg.SpeedMax = 0.4, 1.1
		cfg.OrbitVelocity = particles.FloatCurve{{T: 0, Value: 1.8}, {T: 1, Value: 0.6}}
		cfg.LifetimeMin, cfg.LifetimeMax = 700*time.Millisecond, 1300*time.Millisecond
	case vfxSpiral:
		cfg.Position.Y = 0.25
		cfg.Shape = particles.Ring3D(def.Radius)
		cfg.Spread = 0.3
		cfg.SpeedMin, cfg.SpeedMax = 1.4, 2.8
		cfg.OrbitVelocity = particles.FloatCurve{{T: 0, Value: 3.4}, {T: 1, Value: 1.2}}
		cfg.LifetimeMin, cfg.LifetimeMax = 800*time.Millisecond, 1400*time.Millisecond
	case vfxMeteor:
		cfg.Position.Y = 7.5
		cfg.Shape = particles.Box(def.Radius, 0.5, def.Radius)
		cfg.Direction = math3d.Vec3{X: 0.18, Y: -1, Z: 0.1}
		cfg.Spread = 0.18
		cfg.Gravity = math3d.Vec3{Y: -14}
		cfg.Drag = 0.2
		cfg.SpeedMin, cfg.SpeedMax = 9, 14
		cfg.LifetimeMin, cfg.LifetimeMax = 420*time.Millisecond, 640*time.Millisecond
	case vfxNova:
		cfg.Position.Y = 0.8
		cfg.Shape = particles.Sphere(def.Radius)
		cfg.SpeedMin, cfg.SpeedMax = 7, 13
		cfg.Drag = 3.4
	case vfxBeam:
		const steps = 10
		pts := make([]math3d.Vec3, 0, steps+1)
		for i := range steps + 1 {
			f := float32(i) / steps
			pts = append(pts, math3d.Vec3{X: ev.FromX + dx*f, Y: 1.25, Z: ev.FromZ + dz*f})
		}
		cfg.Position = math3d.Vec3{}
		cfg.Shape = particles.Points3D(pts)
		cfg.Spread = math.Pi
		cfg.SpeedMin, cfg.SpeedMax = 0.3, 1.2
		cfg.LifetimeMin, cfg.LifetimeMax = 220*time.Millisecond, 420*time.Millisecond
	}
	if def.Trail {
		cfg.Billboard = particles.BillboardStretched
		cfg.StretchFactor = 0.06
	}
	return cfg
}

// groundDecal is one telegraph drawn on the ground: a filled disc of Radius (a ring between InnerRadius and Radius for a donut) centered on X, Z, with Fill the share of the warning time already elapsed.
type groundDecal struct {
	EntityID    uint32
	Shape       uint8
	X, Z        float32
	Radius      float32
	InnerRadius float32
	Fill        float32
}

// decalGeometry is the ground-plane geometry of one telegraph decal: the unit disc and ring meshes scaled to the radii below.
type decalGeometry struct {
	Disc, Edge, Progress, Safe                         math3d.Mat4
	HasDisc, HasSafe                                   bool
	DiscRadius, EdgeRadius, ProgressRadius, SafeRadius float32
}

// decalGeometryFor sizes a decal from its telegraph: the danger disc and the edge ring at Radius, the safe ring of a donut at InnerRadius, and a progress ring that closes in on the edge (from the inner radius for a donut) as Fill reaches 1. A targeted ability without splash only marks its target with the edge ring.
func decalGeometryFor(d groundDecal, y float32) decalGeometry {
	g := decalGeometry{EdgeRadius: d.Radius}
	g.Edge = groundRingMat4(d.X, y+0.10, d.Z, d.Radius, 0)
	if d.Shape != protocol.TelegraphTargeted {
		g.HasDisc = true
		g.DiscRadius = d.Radius
		g.Disc = translateScaleMat4(d.X, y+0.045, d.Z, d.Radius, 1, d.Radius)
	}
	start := d.Radius * 0.18
	if d.Shape == protocol.TelegraphShockwave && d.InnerRadius > 0 && d.InnerRadius < d.Radius {
		g.HasSafe = true
		g.SafeRadius = d.InnerRadius
		g.Safe = groundRingMat4(d.X, y+0.11, d.Z, d.InnerRadius, 0)
		start = d.InnerRadius
	}
	g.ProgressRadius = start + (d.Radius-start)*d.Fill
	g.Progress = groundRingMat4(d.X, y+0.12, d.Z, g.ProgressRadius, 0)
	return g
}

// hasDecalFor reports whether decals holds a telegraph cast by entityID.
func hasDecalFor(decals []groundDecal, entityID uint32) bool {
	for i := range decals {
		if decals[i].EntityID == entityID {
			return true
		}
	}
	return false
}

// targetedMarkerRadius is the marker ring under a player that an ability without splash (Radius 0) is locked onto.
const targetedMarkerRadius = 1.2

// telegraphDecals converts the snapshot's ExtTagTelegraphs entries into ground decals with the server's shape and radii: ground telegraphs stay at their X, Z; telegraphs locked onto a player follow that player's snapshot position (a telegraph whose target is not in the snapshot is skipped). Fill grows from 0 to 1 over the announced warning time; a warning without a fixed length (TotalSec 0) shows half filled.
func telegraphDecals(dst []groundDecal, tgs []protocol.Telegraph, players []protocol.PlayerSnapshot, snapTick uint64, tickRate uint16) []groundDecal {
	for _, t := range tgs {
		d := groundDecal{EntityID: t.EntityID, Shape: t.Shape, X: t.X, Z: t.Z, Radius: t.Radius, InnerRadius: t.InnerRadius, Fill: 0.5}
		if t.TargetPeer != 0 {
			found := false
			for i := range players {
				if uint32(players[i].PeerID) == t.TargetPeer {
					d.X, d.Z = players[i].X, players[i].Z
					found = true
					break
				}
			}
			if !found {
				continue
			}
			if d.Radius <= 0 {
				d.Radius = targetedMarkerRadius
			}
		}
		if d.Radius <= 0 {
			continue
		}
		if t.TotalSec > 0 {
			left := t.SecondsToImpact(snapTick, tickRate)
			d.Fill = min(float32(1), max(float32(0), 1-left/t.TotalSec))
		}
		dst = append(dst, d)
	}
	return dst
}
