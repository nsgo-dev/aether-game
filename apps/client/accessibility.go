package main

import (
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
)

// colorPalette selects the colors of color-coded signals: item rarity and boss floor telegraphs. The two colorblind palettes are built from the Okabe-Ito set, so neighbouring tiers differ in hue and in lightness for deuteranopia/protanopia and for tritanopia.
type colorPalette uint8

const (
	paletteDefault colorPalette = iota
	paletteDeuteranopia
	paletteTritanopia
	paletteCount
)

// paletteKeys are the persisted names of the palettes.
var paletteKeys = [paletteCount]string{"default", "deuteranopia", "tritanopia"}

func paletteByKey(key string) colorPalette {
	for i, k := range paletteKeys {
		if k == key {
			return colorPalette(i)
		}
	}
	return paletteDefault
}

// Rarity tiers, lowest first.
const (
	rarityCommon = iota
	rarityUncommon
	rarityRare
	rarityEpic
	rarityLegendary
	rarityTierCount
)

// Telegraph slots of telegraphColors, in protocol.Telegraph* order after TelegraphNone.
const (
	teleAvoid = iota
	teleStack
	teleTankBuster
	teleShockwave
	teleSlotCount
)

type paletteColors struct {
	rarity    [rarityTierCount]uint32
	telegraph [teleSlotCount]uint32
}

var palettes = [paletteCount]paletteColors{
	paletteDefault: {
		rarity:    [rarityTierCount]uint32{0x94a3b8, 0x22c55e, 0x38bdf8, 0xa855f7, 0xf59e0b},
		telegraph: [teleSlotCount]uint32{0xef4444, 0xfacc15, 0xdc2626, 0x7c3aed},
	},
	// Deuteranopia/protanopia: no red/green pairs; blue, orange, yellow and reddish purple with distinct lightness.
	paletteDeuteranopia: {
		rarity:    [rarityTierCount]uint32{0xa3a3a3, 0x56b4e9, 0x0072b2, 0xcc79a7, 0xe69f00},
		telegraph: [teleSlotCount]uint32{0xe69f00, 0x56b4e9, 0xd55e00, 0xf0e442},
	},
	// Tritanopia: no blue/yellow or blue/green pairs; red, teal, magenta and black/white contrasts.
	paletteTritanopia: {
		rarity:    [rarityTierCount]uint32{0xa3a3a3, 0x009e73, 0x3c3c9c, 0xcc79a7, 0xd55e00},
		telegraph: [teleSlotCount]uint32{0xd55e00, 0x009e73, 0xb00020, 0xcc79a7},
	},
}

// rarityTierLabels are the text cues shown next to every rarity color (the star count reads without color).
var rarityTierStars = [rarityTierCount]string{"1★", "2★", "3★", "4★", "5★"}

// telegraphShapes is the shape cue each telegraph kind draws on top of its fill, so the kinds differ without color: a plain ring, an inward-pointing double ring, a crosshair and concentric dashes.
var telegraphShapes = [teleSlotCount]string{"ring", "double-ring", "crosshair", "dashed-rings"}

// Accessibility limits.
const (
	uiScaleMin        = 80
	uiScaleMax        = 150
	chatTextSizeMin   = 10
	chatTextSizeMax   = 20
	combatTextPctMin  = 70
	combatTextPctMax  = 180
	particlePctMin    = 0
	particlePctMax    = 100
	reducedFlashLevel = 0.25
)

func clampInt(v, lo, hi int) int {
	return max(lo, min(hi, v))
}

// a11yParams are the render parameters the accessibility options resolve to; the HUD, minimap, floating text, camera and particle code read them through a.a11yParams().
type a11yParams struct {
	UIScale           float32 // multiplier on the HUD layout
	ChatFontSize      core.Points
	CombatTextScale   float32
	ParticleIntensity float32 // 0..1 multiplier on particle counts and emissive strength
	FlashIntensity    float32 // 1, or reducedFlashLevel with reduced flashing
	ShakeScale        float32 // camera shake multiplier, 0 when shake is off
	Palette           colorPalette
	ToggleHeldKeys    bool
}

// resolveA11yParams maps the stored options to render parameters.
func resolveA11yParams(s gameSettings) a11yParams {
	p := a11yParams{
		UIScale:           float32(clampInt(s.UIScale, uiScaleMin, uiScaleMax)) / 100,
		ChatFontSize:      core.Points(clampInt(s.ChatTextSize, chatTextSizeMin, chatTextSizeMax)),
		CombatTextScale:   float32(clampInt(s.CombatTextPct, combatTextPctMin, combatTextPctMax)) / 100,
		ParticleIntensity: float32(clampInt(s.ParticlePct, particlePctMin, particlePctMax)) / 100,
		FlashIntensity:    1,
		ShakeScale:        1,
		Palette:           paletteByKey(s.Palette),
		ToggleHeldKeys:    s.ToggleHeldKeys,
	}
	if s.ReducedFlashing {
		p.FlashIntensity = reducedFlashLevel
		p.ParticleIntensity = min(p.ParticleIntensity, 0.5)
		p.ShakeScale = 0.5
	}
	if !s.CameraShake {
		p.ShakeScale = 0
	}
	return p
}

// a11yParams returns the active accessibility render parameters (reactive: reading it subscribes to the settings).
func (a *clientApp) a11yParams() a11yParams {
	if a.prefs == nil {
		return resolveA11yParams(defaultGameSettings())
	}
	return resolveA11yParams(a.prefs.settings.Get())
}

// rarityColor is the active palette's color of a rarity tier.
func (p a11yParams) rarityColor(tier int) core.Color {
	return core.RGB(palettes[p.Palette].rarity[clampInt(tier, 0, rarityTierCount-1)])
}

// telegraphRGB is the active palette's color of a boss floor telegraph kind, as 0xRRGGBB; ok is false for TelegraphNone and unknown kinds. Renderers and the minimap read it so the floor decal, its ring and the minimap marker share the colorblind-safe palette.
func (p a11yParams) telegraphRGB(kind uint8) (uint32, bool) {
	slot, ok := telegraphSlot(kind)
	if !ok {
		return 0, false
	}
	return palettes[p.Palette].telegraph[slot], true
}

// telegraphShape is the shape cue of a telegraph kind (telegraphShapes).
func telegraphShape(kind uint8) string {
	if slot, ok := telegraphSlot(kind); ok {
		return telegraphShapes[slot]
	}
	return ""
}

func telegraphSlot(kind uint8) (int, bool) {
	switch kind {
	case protocol.TelegraphAvoid:
		return teleAvoid, true
	case protocol.TelegraphStack:
		return teleStack, true
	case protocol.TelegraphTankBuster:
		return teleTankBuster, true
	case protocol.TelegraphShockwave:
		return teleShockwave, true
	}
	return 0, false
}

// rarityTierOf maps an item's rarity tag to its tier.
func rarityTierOf(tags func(string) bool) int {
	switch {
	case tags("legendary"):
		return rarityLegendary
	case tags("epic"):
		return rarityEpic
	case tags("rare"):
		return rarityRare
	case tags("uncommon"):
		return rarityUncommon
	default:
		return rarityCommon
	}
}

// heldLatch resolves a held-key action: in hold mode it is active while the key is down; in toggle mode each press flips *latch and the action stays active until the next press.
func heldLatch(pressed, justPressed, toggle bool, latch *bool) bool {
	if !toggle {
		*latch = false
		return pressed || justPressed
	}
	if justPressed {
		*latch = !*latch
	}
	return *latch
}

// heldAction is heldLatch for an input action, honouring the hold-vs-toggle setting.
func (a *clientApp) heldAction(name string) bool {
	if a.heldLatches == nil {
		a.heldLatches = map[string]*bool{}
	}
	l := a.heldLatches[name]
	if l == nil {
		l = new(bool)
		a.heldLatches[name] = l
	}
	toggle := a.prefs != nil && a.prefs.settings.GetUntracked().ToggleHeldKeys
	return heldLatch(a.actions.Pressed(name), a.actions.JustPressed(name), toggle, l)
}

// uiScaleStyle wraps the HUD at the chosen UI scale: the layer is laid out at viewport/scale and scaled back up from its top-left corner, so every HUD element grows or shrinks together and stays anchored to its edge. NSGo has no app-level UI scale yet: https://github.com/nsgo-dev/nsgo/issues/4243
func (a *clientApp) uiScaleStyle() core.Style {
	s := a.a11yParams().UIScale
	topLeft := core.ObjectPosition{X: core.PositionAxis{Offset: core.Pt(0)}, Y: core.PositionAxis{Offset: core.Pt(0)}}
	return core.Style{
		Position:        core.Absolute,
		Top:             core.Pt(0),
		Left:            core.Pt(0),
		Width:           core.Pct(100 / s),
		Height:          core.Pct(100 / s),
		Transform:       core.Transform{Scale: s},
		TransformOrigin: topLeft,
	}
}
