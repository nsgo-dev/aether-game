package main

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/nsgo/core"
)

// WeatherKind identifies one of the 5 atmospheric weather presets.
type WeatherKind uint8

const (
	WeatherClear  WeatherKind = 0 // 晴朗
	WeatherCloudy WeatherKind = 1 // 多云微风
	WeatherRain   WeatherKind = 2 // 细雨
	WeatherStorm  WeatherKind = 3 // 雷暴
	WeatherSnow   WeatherKind = 4 // 飘雪
	weatherCount              = 5
)

type weatherPreset struct {
	kind             WeatherKind
	name             string
	shortName        string
	sunDir           math3d.Vec3
	sunColor         [3]float32
	sunIntensity     float32
	skyAmbient       [3]float32
	groundAmbient    [3]float32
	fogColor         [3]float32
	fogSunColor      [3]float32
	fogDensity       float32
	fogStart         float32
	charKeyColor     [3]float32
	charKeyIntensity float32
	charAmbColor     [3]float32
	charAmbIntensity float32
	shadowStrength   float32
	skyClearColor    core.Color
	rainIntensity    float32
	snowIntensity    float32
	windStrength     float32
	storminess       float32
	accentColor      core.Color
}

var weatherPresets = [weatherCount]weatherPreset{
	WeatherClear: {
		kind:             WeatherClear,
		name:             "晴朗",
		shortName:        "晴",
		sunDir:           math3d.Vec3{X: -0.45, Y: -0.68, Z: -0.56}.Norm(),
		sunColor:         [3]float32{1.00, 0.96, 0.88},
		sunIntensity:     1.15,
		skyAmbient:       [3]float32{0.34, 0.48, 0.70},
		groundAmbient:    [3]float32{0.28, 0.36, 0.24},
		fogColor:         [3]float32{0.66, 0.86, 0.98},
		fogSunColor:      [3]float32{1.00, 0.94, 0.80},
		fogDensity:       0.0150,
		fogStart:         11.0,
		charKeyColor:     [3]float32{1.00, 0.97, 0.91},
		charKeyIntensity: 1.05,
		charAmbColor:     [3]float32{0.36, 0.42, 0.56},
		charAmbIntensity: 0.95,
		shadowStrength:   0.85,
		skyClearColor:    core.RGB(0x7ac4fa),
		rainIntensity:    0.0,
		snowIntensity:    0.0,
		windStrength:     0.85,
		storminess:       0.0,
		accentColor:      core.RGB(0xfbbf24),
	},
	WeatherCloudy: {
		kind:             WeatherCloudy,
		name:             "多云",
		shortName:        "阴",
		sunDir:           math3d.Vec3{X: -0.35, Y: -0.78, Z: -0.52}.Norm(),
		sunColor:         [3]float32{0.88, 0.91, 0.96},
		sunIntensity:     0.86,
		skyAmbient:       [3]float32{0.38, 0.46, 0.58},
		groundAmbient:    [3]float32{0.26, 0.30, 0.28},
		fogColor:         [3]float32{0.62, 0.71, 0.80},
		fogSunColor:      [3]float32{0.84, 0.88, 0.92},
		fogDensity:       0.0108,
		fogStart:         16.0,
		charKeyColor:     [3]float32{0.90, 0.93, 0.98},
		charKeyIntensity: 0.90,
		charAmbColor:     [3]float32{0.40, 0.45, 0.55},
		charAmbIntensity: 1.02,
		shadowStrength:   0.52,
		skyClearColor:    core.RGB(0x8ea7be),
		rainIntensity:    0.0,
		snowIntensity:    0.0,
		windStrength:     1.35,
		storminess:       0.0,
		accentColor:      core.RGB(0x94a3b8),
	},
	WeatherRain: {
		kind:             WeatherRain,
		name:             "细雨",
		shortName:        "雨",
		sunDir:           math3d.Vec3{X: -0.30, Y: -0.82, Z: -0.48}.Norm(),
		sunColor:         [3]float32{0.72, 0.82, 0.95},
		sunIntensity:     0.66,
		skyAmbient:       [3]float32{0.28, 0.38, 0.54},
		groundAmbient:    [3]float32{0.20, 0.25, 0.30},
		fogColor:         [3]float32{0.44, 0.55, 0.68},
		fogSunColor:      [3]float32{0.60, 0.70, 0.82},
		fogDensity:       0.0148,
		fogStart:         12.0,
		charKeyColor:     [3]float32{0.78, 0.86, 0.98},
		charKeyIntensity: 0.82,
		charAmbColor:     [3]float32{0.34, 0.42, 0.58},
		charAmbIntensity: 1.08,
		shadowStrength:   0.35,
		skyClearColor:    core.RGB(0x5a7490),
		rainIntensity:    0.72,
		snowIntensity:    0.0,
		windStrength:     1.65,
		storminess:       0.0,
		accentColor:      core.RGB(0x38bdf8),
	},
	WeatherStorm: {
		kind:             WeatherStorm,
		name:             "雷暴",
		shortName:        "雷",
		sunDir:           math3d.Vec3{X: -0.25, Y: -0.85, Z: -0.46}.Norm(),
		sunColor:         [3]float32{0.54, 0.62, 0.82},
		sunIntensity:     0.48,
		skyAmbient:       [3]float32{0.20, 0.26, 0.44},
		groundAmbient:    [3]float32{0.14, 0.17, 0.24},
		fogColor:         [3]float32{0.28, 0.34, 0.48},
		fogSunColor:      [3]float32{0.46, 0.54, 0.72},
		fogDensity:       0.0185,
		fogStart:         10.0,
		charKeyColor:     [3]float32{0.68, 0.76, 0.96},
		charKeyIntensity: 0.72,
		charAmbColor:     [3]float32{0.28, 0.34, 0.54},
		charAmbIntensity: 1.10,
		shadowStrength:   0.25,
		skyClearColor:    core.RGB(0x354260),
		rainIntensity:    1.0,
		snowIntensity:    0.0,
		windStrength:     2.40,
		storminess:       1.0,
		accentColor:      core.RGB(0xa78bfa),
	},
	WeatherSnow: {
		kind:             WeatherSnow,
		name:             "飘雪",
		shortName:        "雪",
		sunDir:           math3d.Vec3{X: -0.42, Y: -0.70, Z: -0.57}.Norm(),
		sunColor:         [3]float32{0.92, 0.96, 1.00},
		sunIntensity:     0.84,
		skyAmbient:       [3]float32{0.44, 0.56, 0.76},
		groundAmbient:    [3]float32{0.38, 0.44, 0.54},
		fogColor:         [3]float32{0.76, 0.85, 0.95},
		fogSunColor:      [3]float32{0.92, 0.96, 1.00},
		fogDensity:       0.0135,
		fogStart:         13.5,
		charKeyColor:     [3]float32{0.94, 0.97, 1.00},
		charKeyIntensity: 0.94,
		charAmbColor:     [3]float32{0.46, 0.54, 0.70},
		charAmbIntensity: 1.04,
		shadowStrength:   0.50,
		skyClearColor:    core.RGB(0xb4cde6),
		rainIntensity:    0.0,
		snowIntensity:    1.0,
		windStrength:     1.20,
		storminess:       0.0,
		accentColor:      core.RGB(0x7dd3fc),
	},
}

func weatherPresetFor(k WeatherKind) weatherPreset {
	if int(k) < len(weatherPresets) {
		return weatherPresets[k]
	}
	return weatherPresets[WeatherClear]
}

// weatherBlend holds the smoothly interpolated atmospheric parameters consumed
// each frame by toonRenderer (skybox, sun, fog, character lighting, precipitation).
type weatherBlend struct {
	activeSkyKind    WeatherKind
	sunDir           math3d.Vec3
	sunColor         [3]float32
	sunIntensity     float32
	skyAmbient       [3]float32
	groundAmbient    [3]float32
	fogColor         [3]float32
	fogSunColor      [3]float32
	fogDensity       float32
	fogStart         float32
	charKeyColor     [3]float32
	charKeyIntensity float32
	charAmbColor     [3]float32
	charAmbIntensity float32
	shadowStrength   float32
	skyClearColor    core.Color
	rainIntensity    float32
	snowIntensity    float32
	windStrength     float32
	stormFlash       float32
}

// weatherSystem manages automatic biome/zone/time-driven weather cycling, manual override selection, smooth parameter interpolation, lightning timing, and the in-game world clock. The clock and the automatic weather are derived from UTC wall time, so every client in the same place shows the same hour and the same weather; a manual override stays local to this client.
type weatherSystem struct {
	auto           bool
	target         WeatherKind
	current        weatherBlend
	hasContext     bool
	flashTimer     float32          // seconds until next storm lightning bolt
	flashPhase     float32          // active bolt animation phase (0 = inactive)
	gameClockMin   float32          // in-game minutes since 00:00, derived from now
	transitionText string           // brief notice set when auto weather changes
	now            func() time.Time // wall clock the world clock and the auto weather follow (time.Now outside tests)
}

const (
	// weatherCyclePeriodSec is how long one automatic weather cycle lasts in real seconds.
	weatherCyclePeriodSec = 72
	// weatherStartMin is the in-game time at the Unix epoch (14:32 afternoon).
	weatherStartMin = 14*60 + 32
	// weatherRealSecPerGameMin is how many real seconds one in-game minute lasts.
	weatherRealSecPerGameMin = 4.0
	// weatherBiomeOffset staggers the cycle of each biome (and dungeon wing), so neighboring regions do not all change weather in the same instant.
	weatherBiomeOffset = 5
)

func newWeatherSystem() *weatherSystem {
	ws := &weatherSystem{
		auto:       true,
		target:     WeatherClear,
		flashTimer: 4.5,
		now:        time.Now,
	}
	ws.gameClockMin = gameClockMinAt(ws.now())
	ws.snapTo(WeatherClear)
	return ws
}

// gameClockMinAt returns the in-game minute of the day at wall time t: one in-game minute per weatherRealSecPerGameMin real seconds, counted from weatherStartMin at the Unix epoch.
func gameClockMinAt(t time.Time) float32 {
	sec := float64(t.UTC().UnixMilli()) / 1000
	m := math.Mod(sec/weatherRealSecPerGameMin+weatherStartMin, 24*60)
	if m < 0 {
		m += 24 * 60
	}
	return float32(m)
}

// autoWeatherStep returns the automatic weather cycle index at wall time t for a region: the number of whole weatherCyclePeriodSec periods since the Unix epoch, offset by the biome (in the open world) or the dungeon wing.
func autoWeatherStep(t time.Time, zone, wing uint8, biome world.BiomeID) uint32 {
	region := uint32(biome)
	if zone == protocol.ZoneDungeon {
		region = uint32(wing)
	}
	sec := t.UTC().Unix()
	period := sec / weatherCyclePeriodSec
	if sec < 0 && sec%weatherCyclePeriodSec != 0 {
		period--
	}
	return uint32(period) + region*weatherBiomeOffset
}

func (ws *weatherSystem) snapTo(k WeatherKind) {
	p := weatherPresetFor(k)
	ws.target = k
	ws.current = weatherBlend{
		activeSkyKind:    k,
		sunDir:           p.sunDir,
		sunColor:         p.sunColor,
		sunIntensity:     p.sunIntensity,
		skyAmbient:       p.skyAmbient,
		groundAmbient:    p.groundAmbient,
		fogColor:         p.fogColor,
		fogSunColor:      p.fogSunColor,
		fogDensity:       p.fogDensity,
		fogStart:         p.fogStart,
		charKeyColor:     p.charKeyColor,
		charKeyIntensity: p.charKeyIntensity,
		charAmbColor:     p.charAmbColor,
		charAmbIntensity: p.charAmbIntensity,
		shadowStrength:   p.shadowStrength,
		skyClearColor:    p.skyClearColor,
		rainIntensity:    p.rainIntensity,
		snowIntensity:    p.snowIntensity,
		windStrength:     p.windStrength,
	}
}

// SetManual locks the weather to k and disables auto adjustment.
func (ws *weatherSystem) SetManual(k WeatherKind) {
	if int(k) >= weatherCount {
		k = WeatherClear
	}
	ws.auto = false
	ws.target = k
	ws.transitionText = ""
}

// SetAuto toggles automatic biome/zone/time weather adjustment.
func (ws *weatherSystem) SetAuto(enabled bool, zone, wing uint8, biome world.BiomeID) {
	ws.auto = enabled
	if enabled {
		ws.hasContext = true
		ws.target = ws.pickAutoWeather(zone, wing, biome, autoWeatherStep(ws.now(), zone, wing, biome))
	}
}

// ClockString returns the formatted in-game HH:MM world clock.
func (ws *weatherSystem) ClockString() string {
	totalMin := int(ws.gameClockMin) % (24 * 60)
	if totalMin < 0 {
		totalMin += 24 * 60
	}
	return fmt.Sprintf("%02d:%02d", totalMin/60, totalMin%60)
}

// DrainNotice returns and clears any pending automatic weather change notification.
func (ws *weatherSystem) DrainNotice() string {
	n := ws.transitionText
	ws.transitionText = ""
	return n
}

// pickAutoWeather chooses a biome- and zone-appropriate weather kind for cycle step. Consecutive steps walk a per-biome table without repeating a kind back to back, unless a biome strongly defines one signature climate (such as Dragonfrost snow).
func (ws *weatherSystem) pickAutoWeather(zone, wing uint8, biome world.BiomeID, step uint32) WeatherKind {
	if zone == protocol.ZoneDungeon {
		switch wing % 3 {
		case 1: // Frostspire Sanctum (and the Abyssal Sanctum - Frostfire Twins raid wing)
			return WeatherSnow
		case 2: // Astral Citadel (and the Abyssal Sanctum - Eclipse Emperor raid wing)
			return WeatherClear
		default: // Aether Spire (and the Abyssal Sanctum - Warden raid wing)
			if step%2 == 0 {
				return WeatherRain
			}
			return WeatherCloudy
		}
	}

	var table []WeatherKind
	switch biome {
	case world.BiomeDragonfrost:
		table = []WeatherKind{WeatherSnow, WeatherSnow, WeatherCloudy, WeatherSnow}
	case world.BiomeWetlands:
		table = []WeatherKind{WeatherRain, WeatherStorm, WeatherCloudy, WeatherRain}
	case world.BiomeAmberCanyon:
		table = []WeatherKind{WeatherClear, WeatherCloudy, WeatherClear, WeatherStorm}
	default: // BiomeWindrise (Sanctuary Hub & Mondstadt meadow)
		table = []WeatherKind{WeatherClear, WeatherCloudy, WeatherRain, WeatherClear, WeatherStorm, WeatherClear, WeatherSnow}
	}
	return table[int(step)%len(table)]
}

// Step advances the world clock, automatic weather scheduler, smooth visual
// interpolation, and thunderstorm lightning flash envelope.
func (ws *weatherSystem) Step(dt float32, zone, wing uint8, biome world.BiomeID) {
	if dt <= 0 {
		return
	}
	if dt > 0.25 {
		dt = 0.25
	}
	// The world clock (~1 in-game minute per 4 real seconds) and the automatic weather both follow UTC wall time, so they agree across clients.
	t := ws.now()
	ws.gameClockMin = gameClockMinAt(t)

	if ws.auto {
		next := ws.pickAutoWeather(zone, wing, biome, autoWeatherStep(t, zone, wing, biome))
		if !ws.hasContext {
			ws.hasContext = true
			ws.target = next
		} else if next != ws.target {
			ws.target = next
			ws.transitionText = fmt.Sprintf("天气自动切换：%s", weatherPresetFor(next).name)
		}
	}

	// Smooth exponential blend toward target preset (~1.5s perceptual transition).
	tgt := weatherPresetFor(ws.target)
	alpha := float32(1.0 - math.Exp(float64(-dt*1.65)))
	lerpF := func(a, b float32) float32 { return a + (b-a)*alpha }
	lerp3 := func(a, b [3]float32) [3]float32 {
		return [3]float32{
			a[0] + (b[0]-a[0])*alpha,
			a[1] + (b[1]-a[1])*alpha,
			a[2] + (b[2]-a[2])*alpha,
		}
	}

	c := &ws.current
	c.sunDir = math3d.Vec3{
		X: lerpF(c.sunDir.X, tgt.sunDir.X),
		Y: lerpF(c.sunDir.Y, tgt.sunDir.Y),
		Z: lerpF(c.sunDir.Z, tgt.sunDir.Z),
	}.Norm()
	c.sunColor = lerp3(c.sunColor, tgt.sunColor)
	c.sunIntensity = lerpF(c.sunIntensity, tgt.sunIntensity)
	c.skyAmbient = lerp3(c.skyAmbient, tgt.skyAmbient)
	c.groundAmbient = lerp3(c.groundAmbient, tgt.groundAmbient)
	c.fogColor = lerp3(c.fogColor, tgt.fogColor)
	c.fogSunColor = lerp3(c.fogSunColor, tgt.fogSunColor)
	c.fogDensity = lerpF(c.fogDensity, tgt.fogDensity)
	c.fogStart = lerpF(c.fogStart, tgt.fogStart)
	c.charKeyColor = lerp3(c.charKeyColor, tgt.charKeyColor)
	c.charKeyIntensity = lerpF(c.charKeyIntensity, tgt.charKeyIntensity)
	c.charAmbColor = lerp3(c.charAmbColor, tgt.charAmbColor)
	c.charAmbIntensity = lerpF(c.charAmbIntensity, tgt.charAmbIntensity)
	c.shadowStrength = lerpF(c.shadowStrength, tgt.shadowStrength)
	c.rainIntensity = lerpF(c.rainIntensity, tgt.rainIntensity)
	c.snowIntensity = lerpF(c.snowIntensity, tgt.snowIntensity)
	c.windStrength = lerpF(c.windStrength, tgt.windStrength)
	c.skyClearColor = lerpCoreColor(c.skyClearColor, tgt.skyClearColor, alpha)
	c.activeSkyKind = ws.target

	// Natural double-flicker lightning envelope during WeatherStorm.
	if tgt.storminess > 0.5 {
		if ws.flashPhase > 0 {
			ws.flashPhase -= dt
			if ws.flashPhase <= 0 {
				ws.flashPhase = 0
				c.stormFlash = 0
			} else {
				// 0.36s double-strike flash curve.
				u := 1.0 - ws.flashPhase/0.36
				switch {
				case u < 0.18:
					c.stormFlash = u / 0.18
				case u < 0.38:
					c.stormFlash = 1.0 - (u-0.18)/0.20*0.75
				case u < 0.56:
					c.stormFlash = 0.25 + (u-0.38)/0.18*0.65
				default:
					c.stormFlash = 0.90 * (1.0 - (u-0.56)/0.44)
				}
			}
		} else {
			c.stormFlash = 0
			ws.flashTimer -= dt
			if ws.flashTimer <= 0 {
				ws.flashPhase = 0.36
				ws.flashTimer = 6.5 + float32((autoWeatherStep(t, zone, wing, biome)*37+uint32(ws.gameClockMin))%7)
			}
		}
	} else {
		ws.flashPhase = 0
		c.stormFlash = lerpF(c.stormFlash, 0)
	}
}

func lerpCoreColor(a, b core.Color, t float32) core.Color {
	ar := float32((uint32(a) >> 24) & 0xff)
	ag := float32((uint32(a) >> 16) & 0xff)
	ab := float32((uint32(a) >> 8) & 0xff)
	br := float32((uint32(b) >> 24) & 0xff)
	bg := float32((uint32(b) >> 16) & 0xff)
	bb := float32((uint32(b) >> 8) & 0xff)
	r := uint32(math.Round(float64(ar + (br-ar)*t)))
	g := uint32(math.Round(float64(ag + (bg-ag)*t)))
	bl := uint32(math.Round(float64(ab + (bb-ab)*t)))
	return core.RGB((r << 16) | (g << 8) | bl)
}

func weatherHash01(seed uint32) float32 {
	h := seed*747796405 + 2891336453
	h = ((h >> ((h >> 28) + 4)) ^ h) * 277803737
	h ^= h >> 22
	return float32(h&0xffffff) / float32(0xffffff)
}

func wrapCentered(v, center, span float32) float32 {
	half := span * 0.5
	rel := float32(math.Mod(float64(v-center+half), float64(span)))
	if rel < 0 {
		rel += span
	}
	return center - half + rel
}

// appendWeatherParticles appends zero-allocation camera-wrapped 3D rain streaks,
// ground splash ripples, and swirling snowflakes into r.envDraws.
func (r *toonRenderer) appendWeatherParticles(focus math3d.Vec3, camYaw, elapsedSec float32, inHub bool) {
	wb := r.weather

	// 1. Slanted 3D raindrop streaks & ground splashes (Rain & Storm).
	if wb.rainIntensity > 0.03 && r.matRainStreak != nil && r.vDiscMesh != nil {
		const maxRainDrops = 170
		count := int(float32(maxRainDrops) * min(float32(1), wb.rainIntensity))
		const boxXZ float32 = 26.0
		const boxY float32 = 16.0
		windX := 2.2 * wb.windStrength
		windZ := 1.1 * wb.windStrength
		tiltZ := -0.10 * wb.windStrength
		baseY := focus.Y + 5.5

		for i := range count {
			s := uint32(i*3 + 17)
			ox := weatherHash01(s) * boxXZ
			oy := weatherHash01(s+1) * boxY
			oz := weatherHash01(s+2) * boxXZ
			speed := 15.0 + weatherHash01(s+7)*7.0

			wx := wrapCentered(ox+elapsedSec*windX, focus.X, boxXZ)
			wz := wrapCentered(oz+elapsedSec*windZ, focus.Z, boxXZ)
			wy := wrapCentered(oy-elapsedSec*speed, baseY, boxY)

			hLen := (0.72 + weatherHash01(s+11)*0.48) * (0.75 + 0.35*wb.rainIntensity)
			wThick := 0.042 + weatherHash01(s+13)*0.018
			mat := math3d.Translate(math3d.Vec3{X: wx, Y: wy, Z: wz}).
				Mul(math3d.RotateY(camYaw)).
				Mul(math3d.RotateZ(tiltZ)).
				Mul(math3d.Scale(math3d.Vec3{X: wThick, Y: hLen, Z: 1}))

			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.vDiscMesh,
				Material:  r.matRainStreak,
				Transform: mat,
				Blend:     toonchar.EnvAlpha,
			})
		}

		// Subtle expanding splash ripples on the plaza / dungeon floor.
		if wb.rainIntensity > 0.18 && r.matRainSplash != nil && r.thinRingMesh != nil {
			const maxSplashes = 22
			sCount := int(float32(maxSplashes) * min(float32(1), wb.rainIntensity))
			for i := range sCount {
				phase := float32(math.Mod(float64(elapsedSec*2.6+weatherHash01(uint32(900+i))*3.0), 1.0))
				cell := uint32(math.Floor(float64(elapsedSec*2.6+weatherHash01(uint32(900+i))*3.0)))*131 + uint32(i)*19
				sx := focus.X + (weatherHash01(cell)-0.5)*18.0
				sz := focus.Z + (weatherHash01(cell+5)-0.5)*18.0
				gy := float32(0)
				if inHub && r.terrain != nil {
					gy = world.GroundHeight(r.terrain, sx, sz)
				}
				rad := 0.06 + phase*0.24
				mat := math3d.Translate(math3d.Vec3{X: sx, Y: gy + 0.05, Z: sz}).
					Mul(math3d.RotateX(math.Pi / 2)).
					Mul(math3d.Scale(math3d.Vec3{X: rad, Y: rad, Z: 1}))
				r.envDraws = append(r.envDraws, toonchar.EnvDraw{
					Mesh:      r.thinRingMesh,
					Material:  r.matRainSplash,
					Transform: mat,
					Blend:     toonchar.EnvAlpha,
				})
			}
		}
	}

	// 2. Gently swirling luminous 3D snowflakes (Snow).
	if wb.snowIntensity > 0.03 && r.matSnowflake != nil && r.vDiscMesh != nil {
		const maxFlakes = 210
		count := int(float32(maxFlakes) * min(float32(1), wb.snowIntensity))
		const boxXZ float32 = 25.0
		const boxY float32 = 13.5
		baseY := focus.Y + 4.5

		for i := range count {
			s := uint32(i*5 + 401)
			ox := weatherHash01(s) * boxXZ
			oy := weatherHash01(s+1) * boxY
			oz := weatherHash01(s+2) * boxXZ
			fallSpd := 1.45 + weatherHash01(s+3)*1.35
			swayFreq := 0.9 + weatherHash01(s+4)*1.1
			swayPhase := weatherHash01(s+9) * 6.28

			driftX := float32(math.Sin(float64(elapsedSec*swayFreq+swayPhase)))*1.1 + elapsedSec*0.55*wb.windStrength
			driftZ := float32(math.Cos(float64(elapsedSec*swayFreq*0.85+swayPhase)))*0.9 + elapsedSec*0.35*wb.windStrength
			wx := wrapCentered(ox+driftX, focus.X, boxXZ)
			wz := wrapCentered(oz+driftZ, focus.Z, boxXZ)
			wy := wrapCentered(oy-elapsedSec*fallSpd, baseY, boxY)

			sz := (0.14 + weatherHash01(s+11)*0.14) * (0.65 + 0.35*wb.snowIntensity)
			mat := math3d.Translate(math3d.Vec3{X: wx, Y: wy, Z: wz}).
				Mul(math3d.RotateY(camYaw)).
				Mul(math3d.Scale(math3d.Vec3{X: sz, Y: sz, Z: sz}))

			r.envDraws = append(r.envDraws, toonchar.EnvDraw{
				Mesh:      r.vDiscMesh,
				Material:  r.matSnowflake,
				Transform: mat,
				Blend:     toonchar.EnvAdditive,
			})
		}
	}
}

func (a *clientApp) currentWeatherContext() (zone, wing uint8, biome world.BiomeID) {
	zone = protocol.ZoneHub
	biome = world.BiomeWindrise
	if a.hasSnap {
		zone = a.lastSnap.Zone
		wing = a.lastSnap.EncounterIndex
		if zone == protocol.ZoneHub && a.session != nil {
			localPeer := a.session.PeerID()
			for _, pl := range a.lastSnap.Players {
				if pl.PeerID == localPeer {
					biome = world.BiomeAt(pl.X, pl.Z).ID
					break
				}
			}
		}
	}
	return zone, wing, biome
}

func (a *clientApp) setWeatherAuto(enabled bool) {
	if a.weather == nil {
		return
	}
	zone, wing, biome := a.currentWeatherContext()
	a.weather.SetAuto(enabled, zone, wing, biome)
	a.weatherAutoSig.Set(enabled)
	a.weatherKindSig.Set(a.weather.target)
	if enabled {
		a.appendLocalSystemChat(fmt.Sprintf("已开启天气自动调节（当前：%s）", weatherPresetFor(a.weather.target).name))
	} else {
		a.appendLocalSystemChat(fmt.Sprintf("已锁定当前天气：%s", weatherPresetFor(a.weather.target).name))
	}
}

func (a *clientApp) setWeatherManual(k WeatherKind) {
	if a.weather == nil {
		return
	}
	a.weather.SetManual(k)
	a.weatherAutoSig.Set(false)
	a.weatherKindSig.Set(a.weather.target)
	a.appendLocalSystemChat(fmt.Sprintf("已切换天气：%s（手动模式）", weatherPresetFor(a.weather.target).name))
}
