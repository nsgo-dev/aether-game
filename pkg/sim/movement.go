package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

const (
	walkSpeedScale        = 0.38
	sprintSpeedScale      = 1.30
	sprintStaminaPerSec   = 12.0
	doubleJumpStaminaCost = 12.0
	swimBaseSpeed         = 5.2
	swimSprintSpeed       = 7.6
	swimDepthEnter        = 0.50
	swimDepthExit         = 0.38
	swimSurfaceOffset     = 0.55
	flyBaseSpeed          = 11.5
	flyAscendSpeed        = 6.8
	flyDescendSpeed       = 7.5
	flyMaxAltitude        = 42.0
	flyBoostScale         = 1.35
	flyBoostStaminaPerSec = 10.0
	recallCooldownSec     = 30.0
)

// dashSpeedScale is the Dodge-Dash speed multiplier.
const dashSpeedScale = 2.1

// moveSpeedCap is the stats.yaml move_speed maximum: no stack of speed buffs can raise the base run speed above it.
func (w *World) moveSpeedCap() float32 {
	for _, d := range w.bundle.Stats.Stats {
		if d.Name == "move_speed" && d.Max != nil {
			return float32(*d.Max)
		}
	}
	return 20
}

// maxHorizontalSpeed is the fastest horizontal speed p's current movement mode allows: the move_speed cap through the same mode multipliers stepPlayer applies (mount, flight boost, glide floor, dash, sprint), so no legitimate state can exceed it.
func (w *World) maxHorizontalSpeed(p *playerState) float32 {
	run := w.moveSpeedCap()
	switch {
	case p.flying:
		fly := max(run*p.mountSpeedMultiplier()*1.15, flyBaseSpeed)
		return fly * flyBoostScale
	case p.swimming:
		return swimSprintSpeed
	}
	run *= p.mountSpeedMultiplier()
	return max(run*dashSpeedScale, run*sprintSpeedScale, 9.4)
}

// enforceSpeedLimit validates p's horizontal move this tick from (fromX, fromZ): a step faster than maxHorizontalSpeed by more than combat_rules.yaml movement.speedTolerance is clamped back to the maximum speed and flagged to anti-cheat. It reports whether the move was clamped.
func (w *World) enforceSpeedLimit(p *playerState, fromX, fromZ, dt float32) bool {
	if dt <= 0 {
		return false
	}
	dx, dz := p.x-fromX, p.z-fromZ
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	limit := w.maxHorizontalSpeed(p) * dt
	if dist <= limit*float32(1+w.rules.Movement.SpeedTolerance) {
		return false
	}
	scale := limit / dist
	p.x = fromX + dx*scale
	p.z = fromZ + dz*scale
	p.cr.speedFlags++
	if !p.isBot {
		// Classified as overspeed or teleport (a jump far past the legal step) in ops.go.
		w.recordMovementViolation(p, dist, limit, dt)
	}
	return true
}

func (p *playerState) computeMoveMode(moving bool) uint8 {
	if p.flying {
		if p.mountedID > 0 {
			return protocol.MoveModeMountFly
		}
		return protocol.MoveModeFly
	}
	if p.swimming {
		return protocol.MoveModeSwim
	}
	if p.gliding {
		return protocol.MoveModeGlide
	}
	if p.mountedID > 0 {
		return protocol.MoveModeMountGround
	}
	if p.y > 0.15 && p.vy != 0 {
		if p.doubleJumped {
			return protocol.MoveModeDoubleJump
		}
		return protocol.MoveModeJump
	}
	if p.sprinting && moving {
		return protocol.MoveModeSprint
	}
	if p.walking && moving {
		return protocol.MoveModeWalk
	}
	return protocol.MoveModeGround
}

func (w *World) teleportPlayer(p *playerState, x, z float32, label string) {
	if p == nil {
		return
	}
	// A queued input belongs to the departure point, including any second move from the same network burst.
	p.discardInput()
	if w.shard.role == RoleInstance {
		// Only p leaves the instance; the server places it at the destination in a hub shard.
		w.exitInstance(p, x, z, label)
		return
	}
	// Departure warp burst at old position.
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventLootDrop,
		SourcePeer: uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Label:      "传送出发",
	})
	if w.zone != protocol.ZoneHub {
		w.returnToHub()
	}
	p.x = clampF32(x, -world.OverworldHalfExtent, world.OverworldHalfExtent)
	p.z = clampF32(z, -world.OverworldHalfExtent, world.OverworldHalfExtent)
	p.vy = 0
	p.gliding = false
	p.flying = false
	p.doubleJumped = false
	p.sprinting = false
	p.dashTicks = 0
	p.caster.Cancel()

	if waterY, depth, inWater := world.WaterSurfaceAt(w.terrain, p.x, p.z); inWater && depth >= swimDepthEnter {
		p.y = waterY - swimSurfaceOffset
		p.swimming = true
		if m, ok := progression.MountByID(p.mountedID); ok && !m.IsHover {
			p.mountedID = 0
		}
		p.moveMode = protocol.MoveModeSwim
	} else {
		p.y = world.GroundHeight(w.terrain, p.x, p.z)
		p.swimming = false
		if p.mountedID > 0 {
			p.moveMode = protocol.MoveModeMountGround
		} else {
			p.moveMode = protocol.MoveModeGround
		}
	}

	// Arrival warp burst at destination.
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventLootDrop,
		SourcePeer: uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Label:      "传送 · " + label,
	})
	w.markProfileDirty(p.peerID, "已传送至 "+label)
}

func (w *World) handleMovementAction(p *playerState, arg uint8) {
	if p == nil || p.isBot || p.sheet.Value("health") <= 0 {
		return
	}
	switch {
	case arg == protocol.MoveActToggleFly:
		if w.zone != protocol.ZoneHub {
			w.markProfileDirty(p.peerID, "秘境副本内无法自由飞行")
			return
		}
		if p.flying {
			p.flying = false
			p.gliding = false
			w.markProfileDirty(p.peerID, "已结束飞行")
			return
		}
		// Ground-only mounts dismount to spread Celestial Wings; Hover/Flying mounts soar in 3D!
		if p.mountedID > 0 {
			if m, ok := progression.MountByID(p.mountedID); !ok || !m.IsHover {
				p.mountedID = 0
			}
		}
		groundY := world.GroundHeight(w.terrain, p.x, p.z)
		if roof, ok := world.DistrictRoof(w.terrain, p.x, p.z); ok {
			groundY = max(groundY, roof)
		}
		minTakeoffY := groundY + 2.6
		if waterY, _, inWater := world.WaterSurfaceAt(w.terrain, p.x, p.z); inWater && waterY+2.8 > minTakeoffY {
			minTakeoffY = waterY + 2.8
		}
		p.flying = true
		p.swimming = false
		p.gliding = false
		p.doubleJumped = false
		p.vy = 0
		if p.y < minTakeoffY {
			p.y = minTakeoffY
		}
		p.caster.Cancel()
		if p.mountedID > 0 {
			p.moveMode = protocol.MoveModeMountFly
			w.markProfileDirty(p.peerID, "御空飞行已开启（Space 爬升 · X 下降 · Shift 加速）")
		} else {
			p.moveMode = protocol.MoveModeFly
			w.markProfileDirty(p.peerID, "圣光展翼飞行已开启（Space 爬升 · X 下降 · Shift 加速）")
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      "展翼起飞",
		})

	case arg == protocol.MoveActRecall:
		if p.recallCDTicks > 0 {
			sec := float64(p.recallCDTicks) / float64(max(1, w.tickRate))
			w.markProfileDirty(p.peerID, fmt.Sprintf("回城传送冷却中 (%.0fs)", math.Ceil(sec)))
			return
		}
		// Checked before arming the cooldown so a refused recall does not burn it.
		if !w.allowRoomWideHubReturn(p, "副本中仅队长可全队传送回主城") {
			return
		}
		p.recallCDTicks = w.secToTicks(recallCooldownSec)
		spot := world.FastTravelSpots[0]
		w.teleportPlayer(p, spot.X, spot.Z, spot.Name)

	case arg >= protocol.MoveActFastTravelBase && int(arg-protocol.MoveActFastTravelBase) < len(world.FastTravelSpots):
		if !w.allowRoomWideHubReturn(p, "副本中仅队长可全队传送回主城") {
			return
		}
		spot := world.FastTravelSpots[int(arg-protocol.MoveActFastTravelBase)]
		w.teleportPlayer(p, spot.X, spot.Z, spot.Name)
	}
}
