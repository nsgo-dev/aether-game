package main

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/render3d"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
)

// Third-person world camera: zoom limits, terrain and prop collision, a tighter frame in dungeons, and critically damped follow. Everything here is pure CPU math so it runs and is tested without a GPU.
const (
	// camZoomMin and camZoomMax bound the mouse-wheel zoom distance in the open world.
	camZoomMin float32 = 6.5
	camZoomMax float32 = 18.0
	// camDungeonZoomMax is the farthest the camera sits in a dungeon, where pillars and boss geometry crowd the arena.
	camDungeonZoomMax float32 = 11.0
	// camGroundClearance is the height the eye keeps above the terrain (or a lake surface); it is well above the near plane's half extent (cameraNear * tan(fov/2) * aspect, about 0.13 m), so the near plane never cuts the ground.
	camGroundClearance float32 = 0.55
	// camPropMargin is the gap the eye keeps from prop bounds when the camera is pulled in front of an obstruction.
	camPropMargin float32 = 0.35
	// camRayStep is the terrain sampling step along the camera ray, in metres.
	camRayStep float32 = 0.2
	// camEaseOutOmega is the natural frequency of the critically damped zoom-out after an obstruction clears (about 1.3 s to settle); pull-in is immediate so the eye never passes through geometry.
	camEaseOutOmega float32 = 3.5
	// camFollowOmega is the natural frequency of the critically damped focus follow.
	camFollowOmega float32 = 14.0
	// camFollowMaxLag caps how far the smoothed focus may trail the player.
	camFollowMaxLag float32 = 0.8
	// camSnapDist is a focus jump (teleport, waypoint, zone change) past which the rig snaps instead of gliding.
	camSnapDist float32 = 8.0
)

// cameraWorld is the collision geometry the camera keeps clear of in one zone.
type cameraWorld struct {
	// terrain is the overworld heightmap; nil means a flat floor at floorY (dungeon arenas).
	terrain *world3d.Heightmap
	floorY  float32
	// boxes are the world-space bounds of the zone's solid props.
	boxes []math3d.AABB
	// maxDist caps the zoom distance in this zone.
	maxDist float32
}

// groundAt is the height the eye must stay above at (x, z): the terrain, or a lake's surface where the terrain dips below it.
func (cw *cameraWorld) groundAt(x, z float32) float32 {
	if cw.terrain == nil {
		return cw.floorY
	}
	g := world.GroundHeight(cw.terrain, x, z)
	if surf, _, in := world.WaterSurfaceAt(cw.terrain, x, z); in && surf > g {
		g = surf
	}
	return g
}

// cameraDir is the unit vector from the focus toward the eye for an orbit at yaw and pitch, matching scene3d.OrbitController.
func cameraDir(yaw, pitch float32) math3d.Vec3 {
	sp, cp := math.Sincos(float64(pitch))
	sy, cy := math.Sincos(float64(yaw))
	return math3d.Vec3{X: float32(cp * sy), Y: float32(sp), Z: float32(cp * cy)}
}

func expandAABB(b math3d.AABB, m float32) math3d.AABB {
	d := math3d.Vec3{X: m, Y: m, Z: m}
	return math3d.AABB{Min: b.Min.Sub(d), Max: b.Max.Add(d)}
}

// eyeValid reports whether eye keeps the ground clearance and lies outside every box that does not contain focus. A box that contains the focus (the player stands inside a prop's loose bounds, such as under an arch) cannot be escaped by pulling the camera in, so it is not an obstruction.
func (cw *cameraWorld) eyeValid(eye, focus math3d.Vec3) bool {
	if eye.Y < cw.groundAt(eye.X, eye.Z)+camGroundClearance-1e-3 {
		return false
	}
	for _, b := range cw.boxes {
		if b.Contains(eye) && !b.Contains(focus) {
			return false
		}
	}
	return true
}

// solveCameraDistance returns the largest distance up to want at which the eye, on the orbit ray from focus at yaw and pitch, stays clear of the terrain and the props.
func solveCameraDistance(focus math3d.Vec3, yaw, pitch, want float32, cw *cameraWorld) float32 {
	if want <= 0 {
		return 0
	}
	dir := cameraDir(yaw, pitch)
	ray := math3d.Ray{Origin: focus, Dir: dir}
	limit := want
	for _, b := range cw.boxes {
		if b.Contains(focus) {
			continue
		}
		e := expandAABB(b, camPropMargin)
		tMin, _, hit := ray.IntersectAABB(e)
		if !hit || tMin >= limit {
			continue
		}
		if tMin > 0 {
			limit = tMin
			continue
		}
		// The focus is within the margin of this box: stop just short of the box itself.
		if rMin, _, rHit := ray.IntersectAABB(b); rHit && rMin < limit {
			limit = max(0, rMin-0.05)
		}
	}
	// March the terrain along the ray and refine the first crossing of the clearance surface.
	prev := float32(0)
	for t := camRayStep; ; t += camRayStep {
		if t > limit {
			t = limit
		}
		p := ray.At(t)
		if p.Y < cw.groundAt(p.X, p.Z)+camGroundClearance {
			lo, hi := prev, t
			for range 8 {
				mid := (lo + hi) * 0.5
				q := ray.At(mid)
				if q.Y < cw.groundAt(q.X, q.Z)+camGroundClearance {
					hi = mid
				} else {
					lo = mid
				}
			}
			limit = lo
			break
		}
		prev = t
		if t >= limit {
			break
		}
	}
	// Final guard for the cases the analytic pass approximates (box corners and terrain together): step in until the eye is valid.
	for limit > 0 && !cw.eyeValid(ray.At(limit), focus) {
		limit = max(0, limit-0.1)
	}
	return limit
}

// cameraRig is the smoothed world camera state carried across frames.
type cameraRig struct {
	ready    bool
	space    uint16
	focus    math3d.Vec3
	focusVel math3d.Vec3
	dist     float32
	distVel  float32
	eye      math3d.Vec3
}

// reset drops the smoothing state so the next step snaps to the player.
func (c *cameraRig) reset() { c.ready = false }

// critDamp advances a critically damped spring at x (offset from its rest point) with velocity v by dt at natural frequency omega, using the exact solution so large frames stay stable.
func critDamp(x, v, omega, dt float32) (float32, float32) {
	e := float32(math.Exp(float64(-omega * dt)))
	tmp := (v + omega*x) * dt
	return (x + tmp) * e, (v - omega*tmp) * e
}

// clampZoom bounds a requested zoom distance to the zone's zoom limits.
func clampZoom(want float32, cw *cameraWorld) float32 {
	hi := camZoomMax
	if cw.maxDist > 0 {
		hi = min(hi, cw.maxDist)
	}
	return min(max(want, camZoomMin), hi)
}

// step advances the rig by dt toward the player's focus target and the requested zoom want, in collision space cw (identified by space, so a zone change snaps), and returns the eye and the smoothed look-at point.
func (c *cameraRig) step(target math3d.Vec3, yaw, pitch, want float32, cw *cameraWorld, space uint16, dt float32) (eye, focus math3d.Vec3) {
	want = clampZoom(want, cw)
	pitch = clampCamPitch(pitch)
	dt = min(max(dt, 0), 0.1)
	// A predicted horizontal position can reach higher ground before the authoritative height arrives.
	target.Y = max(target.Y, cw.groundAt(target.X, target.Z)+camGroundClearance+0.05)

	off := c.focus.Sub(target)
	if !c.ready || c.space != space || off.Len() > camSnapDist {
		c.focus, c.focusVel = target, math3d.Vec3{}
		off = math3d.Vec3{}
	} else {
		var vx, vy, vz float32
		off.X, vx = critDamp(off.X, c.focusVel.X, camFollowOmega, dt)
		off.Y, vy = critDamp(off.Y, c.focusVel.Y, camFollowOmega, dt)
		off.Z, vz = critDamp(off.Z, c.focusVel.Z, camFollowOmega, dt)
		c.focusVel = math3d.Vec3{X: vx, Y: vy, Z: vz}
		if l := off.Len(); l > camFollowMaxLag {
			off = off.Scale(camFollowMaxLag / l)
		}
	}
	c.focus = target.Add(off)
	// The smoothed focus trails the player through open air, but it must never sit inside the clearance band or a prop the player is not in.
	if !cw.eyeValid(c.focus, target) {
		c.focus, c.focusVel = target, math3d.Vec3{}
	}

	limit := solveCameraDistance(c.focus, yaw, pitch, want, cw)
	switch {
	case !c.ready || c.space != space:
		c.dist, c.distVel = limit, 0
	case limit < c.dist:
		c.dist, c.distVel = limit, 0
	default:
		x, v := critDamp(c.dist-limit, c.distVel, camEaseOutOmega, dt)
		c.dist, c.distVel = min(limit+x, limit), v
	}
	c.ready, c.space = true, space
	c.eye = c.focus.Add(cameraDir(yaw, pitch).Scale(c.dist))
	return c.eye, c.focus
}

// propCollisionBoxes returns the world-space bounds of the solid (opaque) props, measured from their CPU meshes. Translucent and additive draws (soft shadows, water, glow) are not solid; a prop whose mesh has no CPU copy is skipped because its bounds are unknown.
func propCollisionBoxes(dst []math3d.AABB, props []staticProp, cpuMeshes map[*render3d.GPUMesh]render3d.Mesh) []math3d.AABB {
	for i := range props {
		d := &props[i].draw
		if d.Blend != toonchar.EnvOpaque || d.Mesh == nil {
			continue
		}
		m, ok := cpuMeshes[d.Mesh]
		if !ok {
			continue
		}
		b := m.Bounds()
		if b.Empty() {
			continue
		}
		wb := b.Transform(d.Transform)
		if !wb.IsFinite() || wb.Empty() {
			continue
		}
		dst = append(dst, wb)
	}
	return dst
}

// waypointModel returns the field model a waypoint stands on (the keeper statue under a statue waypoint) and its transform on the ground at wy.
func waypointModel(wp world.WaypointDef, wy float32) (string, math3d.Mat4) {
	name := "waypoint"
	if wp.IsStatue {
		name = "keeper"
	}
	return name, trsYMat4(wp.X, wy, wp.Z, 0, 1, 1, 1)
}

// chestPropXf places treasure chest i on the ground at (x, y, z).
func chestPropXf(i int, x, y, z float32) math3d.Mat4 {
	return trsYMat4(x, y, z, float32(i)*0.7, 1, 1, 1)
}

// buildCameraWorlds measures the camera collision spaces of the hub and the three dungeon wings from the scene props, the waypoint columns and the treasure chests.
func (r *toonRenderer) buildCameraWorlds(cpuMeshes map[*render3d.GPUMesh]render3d.Mesh) {
	boxes := propCollisionBoxes(nil, r.hubStaticProps, cpuMeshes)
	boxes = propCollisionBoxes(boxes, r.hubFountainProps, cpuMeshes)
	for i, wp := range world.Waypoints {
		if i < len(r.waypointY) {
			name, xf := waypointModel(wp, r.waypointY[i])
			boxes = worldPropBoxes(boxes, r.field[name], xf, cpuMeshes)
		}
	}
	for i, ch := range world.Chests {
		if i < len(r.chestY) {
			boxes = worldPropBoxes(boxes, r.propChest, chestPropXf(i, ch.X, r.chestY[i], ch.Z), cpuMeshes)
		}
	}
	r.camHub = cameraWorld{terrain: r.terrain, boxes: boxes, maxDist: camZoomMax}
	for wing := range r.camDungeon {
		r.camDungeon[wing] = cameraWorld{boxes: propCollisionBoxes(nil, r.dungeonStaticProps[wing], cpuMeshes), maxDist: camDungeonZoomMax}
	}
}

// cameraWorldFor returns the collision space of a zone and its key; any zone other than the hub uses the dungeon wing of its encounter index.
func (r *toonRenderer) cameraWorldFor(zone, wing uint8) (*cameraWorld, uint16) {
	if zone == protocol.ZoneHub {
		return &r.camHub, uint16(zone) << 8
	}
	w := int(wing) % len(r.camDungeon)
	return &r.camDungeon[w], uint16(zone)<<8 | uint16(w)
}

// worldPropBoxes appends the world-space bounds of every part of a multi-part prop placed at xf.
func worldPropBoxes(dst []math3d.AABB, prop *worldPropGPU, xf math3d.Mat4, cpuMeshes map[*render3d.GPUMesh]render3d.Mesh) []math3d.AABB {
	if prop == nil {
		return dst
	}
	for _, p := range prop.parts {
		m, ok := cpuMeshes[p.mesh]
		if !ok {
			continue
		}
		if b := m.Bounds(); !b.Empty() {
			if wb := b.Transform(xf); wb.IsFinite() && !wb.Empty() {
				dst = append(dst, wb)
			}
		}
	}
	return dst
}
