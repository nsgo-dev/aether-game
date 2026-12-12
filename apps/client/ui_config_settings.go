package main

import (
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
)

// gameSettings is every player option of the settings panel: graphics, audio, controls, language and accessibility. It persists inside the UI config (persistedUIConfig.Settings), which lives in the user config directory on native targets and in localStorage-backed core.Storage on the web.
type gameSettings struct {
	Quality      string `json:"quality"`
	Shadows      bool   `json:"shadows"`
	Bloom        bool   `json:"bloom"`
	SSAO         bool   `json:"ssao"`
	RenderScale  int    `json:"renderScale"`  // percent of the window resolution, 50..100
	ViewDistance int    `json:"viewDistance"` // metres, viewDistanceMin..viewDistanceMax
	VFX          bool   `json:"vfx"`
	FPSCap       int    `json:"fpsCap"`
	Plates       bool   `json:"plates"`
	DmgNumbers   bool   `json:"dmgNumbers"`
	Foliage      bool   `json:"foliage"`
	VSync        bool   `json:"vsync"`

	VolMaster int  `json:"volMaster"`
	VolMusic  int  `json:"volMusic"`
	VolSFX    int  `json:"volSfx"`
	Muted     bool `json:"muted"`

	MouseSensitivity int  `json:"mouseSensitivity"` // percent of the default drag-look rate, 25..300
	InvertY          bool `json:"invertY"`
	CameraShake      bool `json:"cameraShake"`

	Language string `json:"language"`

	UIScale         int    `json:"uiScale"` // percent, 80..150
	Palette         string `json:"palette"` // paletteKeys
	ReducedFlashing bool   `json:"reducedFlashing"`
	ParticlePct     int    `json:"particlePct"` // 0..100
	ToggleHeldKeys  bool   `json:"toggleHeldKeys"`
	ChatTextSize    int    `json:"chatTextSize"`  // points
	CombatTextPct   int    `json:"combatTextPct"` // percent of the default floating combat text size
}

// Graphics and control limits.
const (
	renderScaleMin  = 50
	renderScaleMax  = 100
	viewDistanceMin = 120
	viewDistanceMax = 380
	mouseSensMin    = 25
	mouseSensMax    = 300
)

// Graphics presets, lowest first.
var graphicsPresets = []string{"low", "mid", "high", "ultra"}

func defaultGameSettings() gameSettings {
	s := gameSettings{
		Plates: true, DmgNumbers: true, Foliage: true, VSync: true,
		VolMaster: 80, VolMusic: 60, VolSFX: 70,
		MouseSensitivity: 100,
		CameraShake:      true,
		Language:         defaultLocale,
		UIScale:          100,
		Palette:          paletteKeys[paletteDefault],
		ParticlePct:      100,
		ChatTextSize:     11,
		CombatTextPct:    100,
	}
	applyPreset(&s, "high")
	return s
}

// applyPreset sets the graphics fields of s to preset; it reports false for an unknown preset.
func applyPreset(s *gameSettings, preset string) bool {
	switch preset {
	case "low":
		s.Shadows, s.Bloom, s.SSAO, s.VFX = false, false, false, false
		s.RenderScale, s.ViewDistance, s.FPSCap = 50, 160, 30
	case "mid":
		s.Shadows, s.Bloom, s.SSAO, s.VFX = true, true, false, true
		s.RenderScale, s.ViewDistance, s.FPSCap = 75, 240, 60
	case "high":
		s.Shadows, s.Bloom, s.SSAO, s.VFX = true, true, false, true
		s.RenderScale, s.ViewDistance, s.FPSCap = 100, 320, 60
	case "ultra":
		s.Shadows, s.Bloom, s.SSAO, s.VFX = true, true, true, true
		s.RenderScale, s.ViewDistance, s.FPSCap = 100, viewDistanceMax, 120
	default:
		return false
	}
	s.Quality = preset
	return true
}

// normalized clamps every numeric field into range and replaces unknown enum values, so a hand-edited or older config can never push the renderer out of its limits.
func (s gameSettings) normalized() gameSettings {
	d := defaultGameSettings()
	s.RenderScale = clampInt(s.RenderScale, renderScaleMin, renderScaleMax)
	s.ViewDistance = clampInt(s.ViewDistance, viewDistanceMin, viewDistanceMax)
	if s.FPSCap != 0 && s.FPSCap != 30 && s.FPSCap != 60 && s.FPSCap != 120 {
		s.FPSCap = d.FPSCap
	}
	s.VolMaster = clampInt(s.VolMaster, 0, 100)
	s.VolMusic = clampInt(s.VolMusic, 0, 100)
	s.VolSFX = clampInt(s.VolSFX, 0, 100)
	s.MouseSensitivity = clampInt(s.MouseSensitivity, mouseSensMin, mouseSensMax)
	if s.Language != localeZhCN && s.Language != localeEn {
		s.Language = d.Language
	}
	s.UIScale = clampInt(s.UIScale, uiScaleMin, uiScaleMax)
	s.Palette = paletteKeys[paletteByKey(s.Palette)]
	s.ParticlePct = clampInt(s.ParticlePct, particlePctMin, particlePctMax)
	s.ChatTextSize = clampInt(s.ChatTextSize, chatTextSizeMin, chatTextSizeMax)
	s.CombatTextPct = clampInt(s.CombatTextPct, combatTextPctMin, combatTextPctMax)
	if s.Quality != "custom" {
		known := false
		for _, p := range graphicsPresets {
			known = known || p == s.Quality
		}
		if !known {
			s.Quality = "custom"
		}
	}
	return s
}

// prefsState holds the live settings; every option the panel edits goes through update so the persisted copy and the derived renderer parameters never drift apart.
type prefsState struct {
	settings *core.Signal[gameSettings]
}

func newPrefsState(cx *core.Scope) *prefsState {
	return &prefsState{settings: core.NewSignal(cx, defaultGameSettings())}
}

// renderSettings is what the 3D renderer reads each frame: the graphics options plus the accessibility multipliers that affect drawing.
type renderSettings struct {
	Shadows           bool
	Bloom             bool
	SSAO              bool
	VFX               bool
	RenderScale       float32 // 0.5..1 of the window resolution
	ViewDistance      float32 // metres; far plane and draw-distance culling
	ParticleIntensity float32 // 0..1
	FlashIntensity    float32 // 1, lowered with reduced flashing
	Palette           colorPalette
}

func resolveRenderSettings(s gameSettings) renderSettings {
	ap := resolveA11yParams(s)
	return renderSettings{
		Shadows:           s.Shadows,
		Bloom:             s.Bloom,
		SSAO:              s.SSAO,
		VFX:               s.VFX,
		RenderScale:       float32(clampInt(s.RenderScale, renderScaleMin, renderScaleMax)) / 100,
		ViewDistance:      float32(clampInt(s.ViewDistance, viewDistanceMin, viewDistanceMax)),
		ParticleIntensity: ap.ParticleIntensity,
		FlashIntensity:    ap.FlashIntensity,
		Palette:           ap.Palette,
	}
}

// scaledRenderSize is the offscreen scene size for a w×h window at scale (0.5..1), at least 1×1.
func scaledRenderSize(w, h int, scale float32) (int, int) {
	scale = max(float32(renderScaleMin)/100, min(1, scale))
	return max(1, int(float32(w)*scale+0.5)), max(1, int(float32(h)*scale+0.5))
}

// scaledBurstCount scales a particle burst of n by intensity k (0..1), keeping at least one particle of a non-empty burst; n <= 0 (a continuous emitter) is returned unchanged.
func scaledBurstCount(n int, k float32) int {
	if n <= 0 {
		return n
	}
	return max(1, int(float32(n)*min(1, k)+0.5))
}

// activeRender is the latest renderSettings, published for the renderer, particle and VFX code, which run on the frame callback and read it with activeRenderSettings.
var activeRender atomic.Pointer[renderSettings]

// activeRenderSettings returns the renderer parameters of the current settings (the defaults before any settings were applied).
func activeRenderSettings() renderSettings {
	if p := activeRender.Load(); p != nil {
		return *p
	}
	return resolveRenderSettings(defaultGameSettings())
}

// settingsSnapshot returns the current settings without subscribing the caller.
func (a *clientApp) settingsSnapshot() gameSettings {
	if a.prefs == nil {
		return defaultGameSettings()
	}
	return a.prefs.settings.GetUntracked()
}

// updateSettings applies fn to a copy of the settings, normalizes it, pushes it to the legacy per-option signals, the renderer, audio and language, and saves the UI config.
func (a *clientApp) updateSettings(fn func(*gameSettings)) {
	s := a.settingsSnapshot()
	fn(&s)
	a.applySettings(s.normalized(), true)
}

// applySettings makes s live; save also persists it.
func (a *clientApp) applySettings(s gameSettings, save bool) {
	if a.prefs == nil {
		return
	}
	a.prefs.settings.Set(s)
	rs := resolveRenderSettings(s)
	activeRender.Store(&rs)
	if a.setQuality != nil {
		a.setQuality.Set(s.Quality)
		a.setShadows.Set(s.Shadows)
		a.setShowVFX.Set(s.VFX)
		a.setShowPlates.Set(s.Plates)
		a.setShowDmg.Set(s.DmgNumbers)
		a.setFoliage.Set(s.Foliage)
		a.setVSync.Set(s.VSync)
		a.setFPSCap.Set(s.FPSCap)
		a.setVolMaster.Set(s.VolMaster)
		a.setVolMusic.Set(s.VolMusic)
		a.setVolSFX.Set(s.VolSFX)
		a.mutedSig.Set(s.Muted)
	}
	a.renderer.shadowsOff = !s.Shadows
	a.renderer.vfxOff = !s.VFX
	if a.setFPSFn != nil {
		a.setFPSFn(s.FPSCap)
	}
	if a.sfx != nil {
		a.sfx.SetVolumes(float32(s.VolMaster)/100, float32(s.VolMusic)/100, float32(s.VolSFX)/100)
		if a.sfx.Muted() != s.Muted {
			a.sfx.SetMuted(s.Muted)
		}
	}
	if a.locale != nil && (currentLocale() != s.Language || a.locale.GetUntracked() != s.Language) {
		a.setLocale(s.Language)
	}
	if save {
		a.saveUIConfig()
	}
}

// mouseLookRates returns the yaw and pitch drag rates (radians per point) for the sensitivity and invert-Y settings.
func mouseLookRates(s gameSettings) (yaw, pitch float32) {
	k := float32(clampInt(s.MouseSensitivity, mouseSensMin, mouseSensMax)) / 100
	yaw, pitch = dragTurnRate*k, dragPitchRate*k
	if s.InvertY {
		pitch = -pitch
	}
	return yaw, pitch
}
