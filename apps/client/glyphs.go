package main

import (
	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo/gamepad"
)

// Controller glyphs are drawn as text in the theme's fonts (no raster button art): each brand's face buttons, shoulders, triggers, centre buttons, stick clicks and d-pad get the label printed on that pad.

// padGlyphNames holds one brand's button labels, indexed by gamepad.Button.
type padGlyphNames [gamepad.ButtonDPadRight + 1]string

var (
	xboxGlyphs = padGlyphNames{
		gamepad.ButtonSouth: "A", gamepad.ButtonEast: "B", gamepad.ButtonWest: "X", gamepad.ButtonNorth: "Y",
		gamepad.ButtonLB: "LB", gamepad.ButtonRB: "RB", gamepad.ButtonLT: "LT", gamepad.ButtonRT: "RT",
		gamepad.ButtonBack: "View", gamepad.ButtonStart: "Menu", gamepad.ButtonLeftStick: "LS", gamepad.ButtonRightStick: "RS",
		gamepad.ButtonDPadUp: "D↑", gamepad.ButtonDPadDown: "D↓", gamepad.ButtonDPadLeft: "D←", gamepad.ButtonDPadRight: "D→",
	}
	playStationGlyphs = padGlyphNames{
		gamepad.ButtonSouth: "×", gamepad.ButtonEast: "○", gamepad.ButtonWest: "□", gamepad.ButtonNorth: "△",
		gamepad.ButtonLB: "L1", gamepad.ButtonRB: "R1", gamepad.ButtonLT: "L2", gamepad.ButtonRT: "R2",
		gamepad.ButtonBack: "Create", gamepad.ButtonStart: "Options", gamepad.ButtonLeftStick: "L3", gamepad.ButtonRightStick: "R3",
		gamepad.ButtonDPadUp: "D↑", gamepad.ButtonDPadDown: "D↓", gamepad.ButtonDPadLeft: "D←", gamepad.ButtonDPadRight: "D→",
	}
	// Nintendo pads print the face letters mirrored: the bottom button is B and the right one A.
	nintendoGlyphs = padGlyphNames{
		gamepad.ButtonSouth: "B", gamepad.ButtonEast: "A", gamepad.ButtonWest: "Y", gamepad.ButtonNorth: "X",
		gamepad.ButtonLB: "L", gamepad.ButtonRB: "R", gamepad.ButtonLT: "ZL", gamepad.ButtonRT: "ZR",
		gamepad.ButtonBack: "−", gamepad.ButtonStart: "+", gamepad.ButtonLeftStick: "LS", gamepad.ButtonRightStick: "RS",
		gamepad.ButtonDPadUp: "D↑", gamepad.ButtonDPadDown: "D↓", gamepad.ButtonDPadLeft: "D←", gamepad.ButtonDPadRight: "D→",
	}
	steamDeckGlyphs = padGlyphNames{
		gamepad.ButtonSouth: "A", gamepad.ButtonEast: "B", gamepad.ButtonWest: "X", gamepad.ButtonNorth: "Y",
		gamepad.ButtonLB: "L1", gamepad.ButtonRB: "R1", gamepad.ButtonLT: "L2", gamepad.ButtonRT: "R2",
		gamepad.ButtonBack: "View", gamepad.ButtonStart: "Menu", gamepad.ButtonLeftStick: "L3", gamepad.ButtonRightStick: "R3",
		gamepad.ButtonDPadUp: "D↑", gamepad.ButtonDPadDown: "D↓", gamepad.ButtonDPadLeft: "D←", gamepad.ButtonDPadRight: "D→",
	}
)

// padGlyph is the label printed on button b of a pad of kind; a generic pad uses the Xbox labels, the layout the W3C standard mapping follows.
func padGlyph(kind input.DeviceKind, b gamepad.Button) string {
	names := &xboxGlyphs
	switch kind {
	case input.DeviceGamepadPlayStation:
		names = &playStationGlyphs
	case input.DeviceGamepadNintendo:
		names = &nintendoGlyphs
	case input.DeviceGamepadSteamDeck:
		names = &steamDeckGlyphs
	}
	if int(b) < len(names) {
		return names[b]
	}
	return ""
}

// padStickHints names the left-stick direction that drives each movement action, which has no button.
var padStickHints = map[string]string{
	"forward":  "LS↑",
	"backward": "LS↓",
	"left":     "LS←",
	"right":    "LS→",
}

// padActionHint is what a pad of kind shows for action: its own button, the left-stick direction for movement, or the command menu button followed by "▸" for an action reached through the command menu (padMenuActions).
func padActionHint(kind input.DeviceKind, action string) string {
	if bs := gamepadButtonBindings[action]; len(bs) > 0 {
		return padGlyph(kind, bs[0])
	}
	if s, ok := padStickHints[action]; ok {
		return s
	}
	return padGlyph(kind, gamepad.ButtonStart) + " ▸"
}

// gamepadActive reports whether the player last used a controller; reading it subscribes the caller, so hints swap the moment the player picks up the pad or touches the keyboard again.
func (a *clientApp) gamepadActive() bool {
	return a.pad != nil && a.pad.devices.LastDevice().IsGamepad()
}

// inputHint is the control shown for action in every key hint (action bar, prompts, tooltips, panel subtitles, the help panel): the controller glyph while a pad is the active device, else the live keyboard binding (keybindDisplay), so a rebind shows at once.
func (a *clientApp) inputHint(action string) string {
	if a.pad != nil {
		if kind := a.pad.devices.LastDevice(); kind.IsGamepad() {
			return padActionHint(kind, action)
		}
	}
	return a.keybindDisplay(action)
}

func (a *clientApp) controlLabel(title, action string) string {
	if a.touch != nil && !a.gamepadActive() {
		return title
	}
	return title + " " + a.inputHint(action)
}

func (a *clientApp) pressPrompt(action, what string) string {
	if a.touch != nil && !a.gamepadActive() {
		return what
	}
	return "按 " + a.inputHint(action) + " " + what
}

// padKindForDisplay is the brand the help panel's controller column shows: the active pad's, else the last pad seen, else the standard (Xbox) labels.
func (a *clientApp) padKindForDisplay() input.DeviceKind {
	if a.pad == nil {
		return input.DeviceGamepadXbox
	}
	if kind := a.pad.devices.LastDevice(); kind.IsGamepad() {
		return kind
	}
	if k := a.pad.lastPadKind.Get(); k.IsGamepad() {
		return k
	}
	return input.DeviceGamepadXbox
}
