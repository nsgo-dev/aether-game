package main

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/scene3d"
	"github.com/nsgo-dev/nsgo/core"
)

const camTestDT = float32(1.0 / 60.0)

// segmentClear reports whether a player walking from a to b (ground-following, from knee height to a metre above the camera focus) keeps one metre from every prop box of cw. Knee height leaves out the flat paving and floor slabs the player walks on.
func segmentClear(cw *cameraWorld, a, b math3d.Vec3) bool {
	d := math3d.Vec3{X: b.X - a.X, Z: b.Z - a.Z}
	n := max(1, int(d.Len()/0.4))
	for k := 0; k <= n; k++ {
		u := float32(k) / float32(n)
		x, z := a.X+d.X*u, a.Z+d.Z*u
		g := cw.groundAt(x, z)
		body := math3d.AABB{Min: math3d.Vec3{X: x - 1, Y: g + 0.4, Z: z - 1}, Max: math3d.Vec3{X: x + 1, Y: g + cameraLift + 1, Z: z + 1}}
		for _, bx := range cw.boxes {
			if bx.Intersects(body) {
				return false
			}
		}
	}
	return true
}

// camCheck asserts the per-frame camera invariants: the eye is above the ground by the clearance, outside every prop box the player is not standing in, and no farther than the zone's zoom limit.
func camCheck(t *testing.T, label string, cw *cameraWorld, eye, player math3d.Vec3, dist float32) {
	t.Helper()
	if g := cw.groundAt(eye.X, eye.Z); eye.Y < g+camGroundClearance-2e-3 {
		t.Fatalf("%s: eye %v is %.3f m above the ground at %.3f, want >= %.2f", label, eye, eye.Y-g, g, camGroundClearance)
	}
	for i, b := range cw.boxes {
		if b.Contains(eye) && !b.Contains(player) {
			t.Fatalf("%s: eye %v is inside prop box %d %v", label, eye, i, b)
		}
	}
	maxDist := min(camZoomMax, cw.maxDist)
	if dist < 0 || dist > maxDist+1e-3 {
		t.Fatalf("%s: camera distance %.3f outside 0..%.1f", label, dist, maxDist)
	}
}

func TestCameraZoomLimits(t *testing.T) {
	open := &cameraWorld{maxDist: camZoomMax}
	dungeon := &cameraWorld{maxDist: camDungeonZoomMax}
	for _, tc := range []struct {
		cw   *cameraWorld
		want float32
		got  float32
	}{
		{open, 1, camZoomMin},
		{open, 12, 12},
		{open, 40, camZoomMax},
		{dungeon, 40, camDungeonZoomMax},
		{dungeon, 2, camZoomMin},
	} {
		if got := clampZoom(tc.want, tc.cw); got != tc.got {
			t.Errorf("clampZoom(%v, max %v) = %v, want %v", tc.want, tc.cw.maxDist, got, tc.got)
		}
	}
	var rig cameraRig
	focus := math3d.Vec3{Y: cameraLift}
	_, _ = rig.step(focus, 0, 0.3, 40, dungeon, 1, camTestDT)
	if rig.dist != camDungeonZoomMax {
		t.Fatalf("dungeon rig distance = %v, want the dungeon zoom cap %v", rig.dist, camDungeonZoomMax)
	}
}

func TestCameraPullsInFrontOfWallAndEasesOut(t *testing.T) {
	// A wall 5 m behind the player (the camera looks from +Z at yaw 0).
	wall := math3d.AABB{Min: math3d.Vec3{X: -6, Y: 0, Z: 5}, Max: math3d.Vec3{X: 6, Y: 9, Z: 6}}
	cw := &cameraWorld{boxes: []math3d.AABB{wall}, maxDist: camZoomMax}
	focus := math3d.Vec3{Y: cameraLift}
	var rig cameraRig
	eye, _ := rig.step(focus, 0, 0.3, 12, cw, 1, camTestDT)
	camCheck(t, "behind wall", cw, eye, focus, rig.dist)
	if eye.Z >= wall.Min.Z {
		t.Fatalf("eye z %.2f not pulled in front of the wall at z=%.1f", eye.Z, wall.Min.Z)
	}
	if rig.dist > 5.5 {
		t.Fatalf("distance %.2f, want pulled in to the wall (< 5.5)", rig.dist)
	}
	// The player turns the camera away from the wall: the zoom eases back out, critically damped (monotonic, bounded speed, no overshoot).
	prev := rig.dist
	for i := range 240 {
		eye, _ = rig.step(focus, math.Pi, 0.3, 12, cw, 1, camTestDT)
		camCheck(t, "easing out", cw, eye, focus, rig.dist)
		step := rig.dist - prev
		if step < -1e-4 {
			t.Fatalf("frame %d: ease-out moved the camera in by %.4f", i, -step)
		}
		if step > camEaseOutOmega*12*camTestDT {
			t.Fatalf("frame %d: ease-out jumped %.3f m in one frame", i, step)
		}
		if rig.dist > 12+1e-4 {
			t.Fatalf("frame %d: overshot the wanted zoom: %.3f", i, rig.dist)
		}
		prev = rig.dist
	}
	if rig.dist < 11.9 {
		t.Fatalf("after 4 s the zoom only recovered to %.2f of 12", rig.dist)
	}
	// Turning back toward the wall pulls in immediately, in the same frame.
	eye, _ = rig.step(focus, 0, 0.3, 12, cw, 1, camTestDT)
	camCheck(t, "swing back", cw, eye, focus, rig.dist)
	if eye.Z >= wall.Min.Z {
		t.Fatal("swinging back toward the wall left the eye inside it for a frame")
	}
}

func TestCameraIgnoresTheBoxThePlayerStandsIn(t *testing.T) {
	// Loose bounds of an archway the player walks under, and a solid pillar behind it.
	arch := math3d.AABB{Min: math3d.Vec3{X: -3, Y: 0, Z: -3}, Max: math3d.Vec3{X: 3, Y: 5, Z: 3}}
	pillar := math3d.AABB{Min: math3d.Vec3{X: -1, Y: 0, Z: 7}, Max: math3d.Vec3{X: 1, Y: 8, Z: 8}}
	cw := &cameraWorld{boxes: []math3d.AABB{arch, pillar}, maxDist: camZoomMax}
	player := math3d.Vec3{Y: cameraLift}
	var rig cameraRig
	eye, _ := rig.step(player, 0, 0.2, 12, cw, 1, camTestDT)
	if rig.dist < 6 {
		t.Fatalf("the archway around the player pulled the camera in to %.2f", rig.dist)
	}
	if pillar.Contains(eye) || eye.Z >= pillar.Min.Z {
		t.Fatalf("eye %v went into the pillar behind the archway", eye)
	}
	camCheck(t, "archway", cw, eye, player, rig.dist)
}

func TestCameraKeepsDistanceWhenFocusFallsBelowTerrain(t *testing.T) {
	cw := &cameraWorld{floorY: 5, maxDist: camZoomMax}
	var rig cameraRig
	player := math3d.Vec3{X: -5, Z: -17, Y: 2}
	eye, focus := rig.step(player, 0, .25, 10, cw, 0, camTestDT)
	camCheck(t, "stale height", cw, eye, player, rig.dist)
	if eye.Dist(focus) < 2 {
		t.Fatalf("camera collapsed at %v looking at %v", eye, focus)
	}
}

func TestCameraClimbsOverRisingTerrain(t *testing.T) {
	terrain := world.OverworldTerrain()
	cw := &cameraWorld{terrain: terrain, maxDist: camZoomMax}
	// Find the steepest uphill direction around a slope so the camera ray runs into the hillside.
	bestX, bestZ, bestRise, bestYaw := float32(0), float32(0), float32(0), float32(0)
	for x := float32(-300); x <= 300; x += 10 {
		for z := float32(-300); z <= 300; z += 10 {
			g := world.GroundHeight(terrain, x, z)
			for k := range 8 {
				yaw := float32(k) * math.Pi / 4
				d := cameraDir(yaw, 0)
				rise := world.GroundHeight(terrain, x+d.X*10, z+d.Z*10) - g
				if rise > bestRise {
					bestX, bestZ, bestRise, bestYaw = x, z, rise, yaw
				}
			}
		}
	}
	if bestRise < 3 {
		t.Fatalf("overworld has no slope rising 3 m over 10 m (best %.2f)", bestRise)
	}
	player := math3d.Vec3{X: bestX, Y: world.GroundHeight(terrain, bestX, bestZ) + cameraLift, Z: bestZ}
	var rig cameraRig
	eye, _ := rig.step(player, bestYaw, minCamPitch, camZoomMax, cw, 0, camTestDT)
	camCheck(t, "hillside", cw, eye, player, rig.dist)
	if rig.dist >= camZoomMax-0.01 {
		t.Fatalf("camera at %.2f m did not pull in against a hillside rising %.1f m", rig.dist, bestRise)
	}
}

func TestCameraFollowIsSmoothAndSnapsOnTeleport(t *testing.T) {
	cw := &cameraWorld{maxDist: camZoomMax}
	var rig cameraRig
	pos := math3d.Vec3{Y: cameraLift}
	rig.step(pos, 0, 0.3, 10, cw, 1, camTestDT)
	// Sprinting at 9 m/s: the focus trails the player but never by more than camFollowMaxLag.
	for i := range 120 {
		pos.X += 9 * camTestDT
		_, focus := rig.step(pos, 0, 0.3, 10, cw, 1, camTestDT)
		lag := focus.Sub(pos).Len()
		if lag > camFollowMaxLag+1e-4 {
			t.Fatalf("frame %d: focus lags %.3f m, cap %.2f", i, lag, camFollowMaxLag)
		}
		if i == 60 && lag < 0.05 {
			t.Fatalf("focus does not smooth the follow (lag %.4f m at full sprint)", lag)
		}
	}
	// A waypoint teleport snaps instead of gliding across the map.
	pos.X += 120
	_, focus := rig.step(pos, 0, 0.3, 10, cw, 1, camTestDT)
	if focus != pos {
		t.Fatalf("teleport did not snap the focus: %v vs %v", focus, pos)
	}
	// A zone change snaps the zoom too.
	rig.dist = 3
	rig.step(pos, 0, 0.3, 10, cw, 2, camTestDT)
	if rig.dist != 10 {
		t.Fatalf("zone change kept the old zoom %.2f", rig.dist)
	}
}

// TestCameraScriptedPathHubAndDungeon flies the gameplay camera rig along scripted paths through the real collision spaces the renderer builds from the scene props: over the overworld hills, around the Sanctuary Town buildings while the player orbits the camera, and between the pillars of every dungeon wing. Every frame the eye must stay above the heightmap and outside every prop box.
func TestCameraScriptedPathHubAndDungeon(t *testing.T) {
	if testing.Short() {
		t.Skip("needs the renderer's scene props")
	}
	state := startFrameBudgetHub(t)
	r := &state.renderer
	hub := &r.camHub
	if hub.terrain == nil || len(hub.boxes) < 50 {
		t.Fatalf("hub camera world has terrain=%v and %d prop boxes; want the overworld heightmap and the town props", hub.terrain != nil, len(hub.boxes))
	}

	// Town leg: walk 2 m beside each of the 16 tall props nearest the plaza.
	type near struct {
		b math3d.AABB
		d float32
	}
	var props []near
	for _, b := range hub.boxes {
		c := b.Center()
		if b.Size().Y < 1.5 || c.X*c.X+c.Z*c.Z > 70*70 {
			continue
		}
		props = append(props, near{b, c.X*c.X + c.Z*c.Z})
	}
	for i := 1; i < len(props); i++ {
		for j := i; j > 0 && props[j].d < props[j-1].d; j-- {
			props[j], props[j-1] = props[j-1], props[j]
		}
	}
	if len(props) < 8 {
		t.Fatalf("only %d tall props near the plaza", len(props))
	}
	// The player walks only where a person can stand: every leg keeps a metre of air around the body (feet to above the camera focus) from every prop box, so the strict invariant (eye outside every box) applies to every frame.
	// A stop that the last waypoint cannot see in a straight line is reached from the latest earlier waypoint that can: the walk retraces its own clear legs back to that waypoint first, so every leg stays clear while the dense plaza foliage no longer cuts the tour short.
	var town []math3d.Vec3
	stops := 0
	reach := func(p math3d.Vec3) bool {
		if len(town) == 0 {
			if !segmentClear(hub, p, p) {
				return false
			}
			town = append(town, p)
			return true
		}
		for j := len(town) - 1; j >= 0; j-- {
			if !segmentClear(hub, town[j], p) {
				continue
			}
			for k := len(town) - 2; k >= j; k-- {
				town = append(town, town[k])
			}
			town = append(town, p)
			return true
		}
		return false
	}
	for i := 0; i < len(props) && stops < 16; i++ {
		b := props[i].b
		c, half := b.Center(), b.Size().Scale(0.5)
		for _, p := range []math3d.Vec3{
			{X: c.X + half.X + 2, Z: c.Z}, {X: c.X - half.X - 2, Z: c.Z},
			{X: c.X, Z: c.Z + half.Z + 2}, {X: c.X, Z: c.Z - half.Z - 2},
		} {
			if reach(p) {
				stops++
				break
			}
		}
	}
	if stops < 6 {
		t.Fatalf("only %d clear town stops beside the plaza props", stops)
	}
	// Hill leg: up to the highest point within 220 m whose climb and far slope are walkable (no prop on the way) and down that slope.
	hillLeg := func(peak math3d.Vec3) []math3d.Vec3 {
		return []math3d.Vec3{{X: peak.X * 0.8, Z: peak.Z * 0.8}, {X: peak.X, Z: peak.Z}, {X: peak.X * 1.15, Z: peak.Z * 1.15}}
	}
	legClear := func(pts []math3d.Vec3) bool {
		for i := 1; i < len(pts); i++ {
			if !segmentClear(hub, pts[i-1], pts[i]) {
				return false
			}
		}
		return true
	}
	var peak math3d.Vec3
	for x := float32(-220); x <= 220; x += 8 {
		for z := float32(-220); z <= 220; z += 8 {
			if g := world.GroundHeight(hub.terrain, x, z); g > peak.Y && legClear(hillLeg(math3d.Vec3{X: x, Z: z})) {
				peak = math3d.Vec3{X: x, Y: g, Z: z}
			}
		}
	}
	if peak.Y < 10 {
		t.Fatalf("the highest walkable hill peaks at only %.1f m", peak.Y)
	}
	hills := hillLeg(peak)

	pulled, framesInside := 0, 0
	runPath := func(label string, cw *cameraWorld, space uint16, pts []math3d.Vec3, want float32) {
		var rig cameraRig
		yaw := float32(0)
		frame := 0
		for i := 1; i < len(pts); i++ {
			a, b := pts[i-1], pts[i]
			seg := math3d.Vec3{X: b.X - a.X, Z: b.Z - a.Z}
			n := max(1, int(seg.Len()/(6*camTestDT)))
			for k := range n {
				u := float32(k) / float32(n)
				x, z := a.X+seg.X*u, a.Z+seg.Z*u
				player := math3d.Vec3{X: x, Y: cw.groundAt(x, z) + cameraLift, Z: z}
				// The player keeps orbiting the camera while walking: a full turn every 6 s and a pitch sweep across its whole range.
				yaw += 2 * math.Pi / 360
				pitch := minCamPitch + (maxCamPitch-minCamPitch)*0.5*(1+float32(math.Sin(float64(frame)*0.013)))
				eye, focus := rig.step(player, yaw, pitch, want, cw, space, camTestDT)
				camCheck(t, label, cw, eye, focus, rig.dist)
				if rig.dist < clampZoom(want, cw)-0.05 {
					pulled++
				}
				for _, bx := range cw.boxes {
					if bx.Contains(focus) {
						framesInside++
						break
					}
				}
				frame++
			}
		}
	}
	runPath("town", hub, 0, town, camZoomMax)
	townPulled := pulled
	pulled = 0
	runPath("hills", hub, 0, hills, camZoomMax)
	t.Logf("town path: %d waypoints, %d frames pulled in; hill path over the %.1f m peak at (%.0f, %.0f): %d frames pulled in", len(town), townPulled, peak.Y, peak.X, peak.Z, pulled)
	if townPulled == 0 || pulled == 0 {
		t.Fatal("a scripted hub path never brought the camera into contact with props or terrain")
	}

	for wing := range r.camDungeon {
		cw := &r.camDungeon[wing]
		if len(cw.boxes) == 0 {
			t.Fatalf("dungeon wing %d has no prop boxes", wing)
		}
		// Corridor leg: a loop through the arena at the radius of the pillar ring and back across the centre.
		var ring float32
		count := 0
		for _, b := range cw.boxes {
			c := b.Center()
			if d := float32(math.Hypot(float64(c.X), float64(c.Z))); d > 4 && d < sim.DefaultArenaRadius*1.6 && b.Size().Y > 2 {
				ring += d
				count++
			}
		}
		radius := float32(10)
		if count > 0 {
			radius = ring / float32(count)
		}
		// The widest loop inside the pillar ring that the player can walk.
		var loop []math3d.Vec3
		for _, lr := range []float32{radius - 2.5, radius - 3.5, radius - 4.5, radius * 0.6, radius * 0.45} {
			var try []math3d.Vec3
			for k := range 25 {
				ang := float64(k) * 2 * math.Pi / 24
				p := math3d.Vec3{X: float32(math.Cos(ang)) * lr, Z: float32(math.Sin(ang)) * lr}
				if len(try) == 0 && segmentClear(cw, p, p) || len(try) > 0 && segmentClear(cw, try[len(try)-1], p) {
					try = append(try, p)
				}
			}
			if len(try) > len(loop) {
				loop = try
			}
			if len(loop) >= 20 {
				break
			}
		}
		if len(loop) < 12 {
			t.Fatalf("dungeon wing %d: only %d clear points on the loop inside the pillar ring", wing, len(loop))
		}
		pulled = 0
		runPath("dungeon", cw, uint16(protocol.ZoneDungeon)<<8|uint16(wing), loop, camZoomMax)
		t.Logf("dungeon wing %d: %d boxes, pillar ring %.1f m, %d loop points, %d frames pulled in", wing, len(cw.boxes), radius, len(loop), pulled)
		if pulled == 0 {
			t.Fatalf("dungeon wing %d: the loop never brought the camera against the pillars", wing)
		}
	}
	if framesInside != 0 {
		t.Fatalf("%d frames had the camera focus inside a prop box; the scripted paths must keep the player in open air", framesInside)
	}

	// The renderer drives its world camera through the rig: one real frame leaves the eye where the rig put it, clear of the ground.
	now := time.Now()
	snap := crowdedHubSnapshot(1, 0, 1)
	f := r.dev.BeginFrame(now)
	if err := r.draw(f, snap, netplay.PeerID(1), 0, 0.4, 0.34, 40, 0, 0, 0, nil, now, false, 0, false); err != nil {
		t.Fatalf("draw: %v", err)
	}
	r.dev.EndFrame(f)
	if !r.camRig.ready {
		t.Fatal("the world frame did not use the camera rig")
	}
	if r.camRig.dist > camZoomMax {
		t.Fatalf("renderer camera distance %.2f exceeds the zoom limit %.1f (asked for 40)", r.camRig.dist, camZoomMax)
	}
	camCheck(t, "renderer", hub, r.camRig.eye, r.camRig.focus, r.camRig.dist)
}

func TestLobbyCameraFraming(t *testing.T) {
	project := func(vp core.Size, focus math3d.Vec3, dist, yaw, pitch float32, worldPt math3d.Vec3) (scrX, scrY float32) {
		cam := scene3d.NewPerspectiveCamera(math3d.Vec3{}, cameraFOV, float32(vp.Width/vp.Height), cameraNear, cameraFar)
		orbit := scene3d.NewOrbitController(focus, dist)
		orbit.SetAngles(yaw, pitch)
		orbit.Apply(cam)
		vpMat := cam.ViewProj()
		clip := vpMat.MulVec4(math3d.Vec4{X: worldPt.X, Y: worldPt.Y, Z: worldPt.Z, W: 1})
		if clip.W <= 0 {
			t.Fatalf("point %+v behind camera (w=%.3f)", worldPt, clip.W)
		}
		ndcX := clip.X / clip.W
		ndcY := clip.Y / clip.W
		return (ndcX + 1) * 0.5, (1 - ndcY) * 0.5
	}

	viewports := []struct {
		name     string
		vp       core.Size
		maxFootY float32 // bottom clearance: above toolbar on wide screens, above 55% sheet on stacked
	}{
		{"desktop", core.Size{Width: 1280, Height: 760}, 0.90},
		{"compact", core.Size{Width: 844, Height: 390}, 0.89},
		{"edge-wide", core.Size{Width: 700, Height: 760}, 0.90},
		{"audit-360p", core.Size{Width: 640, Height: 360}, 0.44},
		{"phone", core.Size{Width: 390, Height: 844}, 0.44},
	}

	for _, tc := range viewports {
		t.Run(tc.name, func(t *testing.T) {
			for scaleIdx := uint8(0); scaleIdx <= 4; scaleIdx++ {
				heroScale := toonchar.BodyScaleFactor(scaleIdx)
				for _, yaw := range []float32{0.16, 1.4, math.Pi, -1.7} {
					focus, dist, pitch := lobbyCameraPose(math3d.Vec3{}, heroScale, yaw, lobbyCameraDist, tc.vp)
					headX, headY := project(tc.vp, focus, dist, yaw, pitch, math3d.Vec3{Y: 1.75 * heroScale})
					// Idle stance places the front foot up to ~0.25 m forward along the camera axis.
					sn, cs := math.Sincos(float64(yaw))
					frontFoot := math3d.Vec3{X: 0.25 * heroScale * float32(sn), Z: 0.25 * heroScale * float32(cs)}
					_, shoeY := project(tc.vp, focus, dist, yaw, pitch, frontFoot)

					if headY <= 0.02 {
						t.Fatalf("scale=%d yaw=%.2f head too close to top edge: headY=%.3f", scaleIdx, yaw, headY)
					}
					if shoeY >= tc.maxFootY {
						t.Fatalf("scale=%d yaw=%.2f front shoe clipped or behind UI: shoeY=%.3f >= %.2f", scaleIdx, yaw, shoeY, tc.maxFootY)
					}

					// Wide viewports center the hero in the uncovered left stage at every yaw;
					// stacked viewports center horizontally at x=0.5.
					wantX := float32(0.5)
					if tc.vp.Width >= lobbyStackWidth {
						wantX = float32(tc.vp.Width-lobbySheetWidth) / float32(2*tc.vp.Width)
					}
					if diff := math.Abs(float64(headX - wantX)); diff > 0.02 {
						t.Fatalf("scale=%d yaw=%.2f hero X=%.3f drifted from stage center %.3f", scaleIdx, yaw, headX, wantX)
					}
				}
			}

			// Close-up mode stays on the head/upper torso target.
			focus, dist, pitch := lobbyCameraPose(math3d.Vec3{}, 1.0, 0.16, lobbyCloseupDist, tc.vp)
			if tc.vp.Width >= lobbyStackWidth {
				if math.Abs(float64(dist-lobbyCloseupDist)) > 1e-4 || math.Abs(float64(pitch-0.05)) > 1e-4 || math.Abs(float64(focus.Y-1.44)) > 1e-4 {
					t.Fatalf("closeup pose changed unexpectedly: focus=%+v dist=%.3f pitch=%.3f", focus, dist, pitch)
				}
			} else {
				if math.Abs(float64(dist-lobbyCloseupDist*2.25)) > 1e-4 {
					t.Fatalf("stacked closeup dist=%.3f want %.3f", dist, lobbyCloseupDist*2.25)
				}
			}
		})
	}
}
