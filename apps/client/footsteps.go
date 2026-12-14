package main

import (
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

func (r *toonRenderer) stepSurface(zone uint8, x, z float32) sfx.CueKind {
	if zone != protocol.ZoneHub || x*x+z*z <= plazaRadius*plazaRadius {
		return sfx.CueStepStone
	}
	if i := world.DistrictAt(x, z); i >= 0 {
		s := world.FastTravelSpots[i]
		for _, obj := range world.DistrictLayouts[s.ID] {
			dx, dz := float32(math.Abs(float64(x-s.X-obj.X))), float32(math.Abs(float64(z-s.Z-obj.Z)))
			switch obj.Model {
			case "timber_quay":
				if dx <= 5 && dz <= 2 {
					return sfx.CueStepWood
				}
			case "moon_bridge":
				if dx <= 6 && dz <= 1.45 {
					return sfx.CueStepStone
				}
			default:
				if strings.HasSuffix(obj.Model, "_walk") && dx <= pavingHalfWidth(obj.Model) && dz <= 2.5 {
					if obj.Model == "wood_walk" {
						return sfx.CueStepWood
					}
					return sfx.CueStepStone
				}
			}
		}
	}
	if _, _, wet := world.WaterSurfaceAt(r.terrain, x, z); wet {
		return sfx.CueStepWater
	}
	switch world.BiomeAt(x, z).ID {
	case world.BiomeDragonfrost:
		return sfx.CueStepSnow
	case world.BiomeAmberCanyon:
		return sfx.CueStepSand
	}
	return sfx.CueStepGrass
}

type stepClock struct {
	phase    float32
	tracking bool
	last     float32
}

func (c *stepClock) cross(phase float32) string {
	prev, tracking := c.phase, c.tracking
	c.phase, c.tracking = phase, true
	if !tracking {
		return ""
	}
	delta := phase - prev
	if delta < -.5 {
		delta++
	}
	if delta <= 0 || delta > .5 {
		return ""
	}
	if phase < prev {
		return "left"
	}
	if prev < .5 && phase >= .5 {
		return "right"
	}
	return ""
}

func (r *toonRenderer) localFootstep(a *peerAnimState, p protocol.PlayerSnapshot, zone uint8, airborne bool, now float32) {
	c := &a.steps
	if airborne || p.MountID != 0 || p.MoveMode > protocol.MoveModeSprint || p.Flags&(protocol.PlayerFlagDown|protocol.PlayerFlagGliding|protocol.PlayerFlagDashing) != 0 || a.smoothSpeed <= .35 {
		c.tracking = false
		return
	}
	if a.sampleSpeed <= .35 {
		// Keep the last phase for one frame so a coalesced update can still cross the strike.
		if a.gapDT == 0 {
			c.tracking = false
		}
		return
	}
	var side string
	x, z := p.X, p.Z
	if r.customAvatarMesh != nil && r.customAvatarMat != nil {
		var baked bool
		side, baked = r.avatarClips.Footstep()
		if baked {
			c.tracking = false
			if foot, ok := r.avatarClips.FootstepPosition(); ok {
				x, z = foot.X, foot.Z
			}
		} else {
			side = c.cross(a.animator.StepPhase())
		}
	} else if a.vrmAnim != nil {
		side = c.cross(a.vrmAnim.StepPhase())
		if side != "" {
			joint := toonchar.VRMLeftFoot
			if side == "right" {
				joint = toonchar.VRMRightFoot
			}
			foot := a.vrmAnim.JointWorld(joint)
			x, z = foot[12], foot[14]
		}
	}
	// Coalesce coincident graph layers and clip switches.
	if side == "" || now-c.last < .115 {
		return
	}
	c.last = now
	pace := min(1, a.smoothSpeed/7)
	rate := .93 + .11*pace
	if side == "right" {
		rate += .045
	}
	r.stepSound = sfx.EventSound{Cue: r.stepSurface(zone, x, z), Volume: .23 + .22*pace, Rate: rate}
}
