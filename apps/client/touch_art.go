package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// Let the input system place, track and announce controls. Its buttons are
// rebuilt on rotation, so attach the painters whenever the layout changes.
func (a *clientApp) styleTouchControls() {
	t := a.touch
	t.Style = input.VirtualStyle{
		BaseFill: aeInk.Faded(.52), BaseStroke: aeFoam.Faded(.68), BaseStrokeWidth: 1.5,
		KnobFill: aeFoam.Faded(.73), KnobActiveFill: aeBrass, KnobRadiusRatio: .36,
		ButtonFill: aeInk.Faded(.83), ButtonPressedFill: aeDeepSea, ButtonStroke: aeFoam.Faded(.65), ButtonStrokeWidth: 1.4,
		LabelColor: aeIvory,
	}
	for id, glyph := range map[string]*core.SVG{
		"menu": lucide.Menu(), "chat": lucide.MessageCircle(), "jump": lucide.ChevronsUp(),
		"dash": lucide.Wind(), "interact": lucide.Hand(), "target": lucide.Crosshair(),
	} {
		b := t.Button(id)
		b.Icon = func(d *core.Drawing, frame core.Bounds, tint core.Color) {
			if b.Pressed() {
				tint = aeBrass
			}
			d.Save()
			d.Translate(float32(frame.Origin.X), float32(frame.Origin.Y))
			glyph.Draw(d, frame.Size, tint)
			d.Restore()
		}
	}
	for slot, id := range [...]string{"attack", "skill2", "skill3", "skill4", "skill5", "skill6", "potion", "mana"} {
		b := t.Button(id)
		b.Icon = func(d *core.Drawing, frame core.Bounds, _ core.Color) {
			x, y := float32(frame.Origin.X+frame.Size.Width/2), float32(frame.Origin.Y+frame.Size.Height/2)
			// VirtualButton insets its icon frame by one quarter on each side.
			radius := float32(frame.Size.Width) - 3
			if b.Pressed() {
				radius -= 2
			}
			var src core.ImageSource
			var label string
			var cooling bool
			ring := aeFoam
			if slot < 6 {
				src = skillIconSource(a.activeClassIdx(), slot)
				vm := a.hud.Get()
				if cd := vm.cooldowns[slot]; cd > .05 {
					cooling = true
					label = fmt.Sprintf("%.1f", cd)
					ring = aeMuted
				} else if slot == 5 {
					label = fmt.Sprintf("%.0f%%", vm.selfEnergy)
					ring = aeBrass
				}
			} else {
				item := "health-potion"
				if id == "mana" {
					item = "mana-potion"
				}
				src = itemIconSource(item)
				label = fmt.Sprint(bagItemCount(a.profileSig.Get(), item))
			}
			if b.Pressed() {
				ring = aeBrass
			}
			d.Save()
			d.BeginPath().Arc(x, y, radius, 0, 2*math.Pi, false).ClosePath().Clip()
			d.DrawImageIn(src, x-radius, y-radius, 2*radius, 2*radius)
			if label != "" {
				cy := y + radius*.44
				if cooling {
					cy = y
					d.SetFillColor(aeInk.Faded(.48)).FillRect(x-radius, y-radius, radius*2, radius*2)
				}
				d.SetFillColor(aeInk.Faded(.82)).FillRect(x-radius, cy-8, radius*2, 16)
				d.SetFillColor(aeIvory).SetTextAlign(core.TextAlignCenter).SetTextBaseline(core.BaselineMiddle).FillText(label, x, cy, core.Font{Size: 11, Weight: core.FontWeightBold})
			}
			d.Restore()
			d.BeginPath().Arc(x, y, radius, 0, 2*math.Pi, false).SetStrokeColor(ring).SetLineWidth(1.2).Stroke()
		}
	}
}
