package main

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/nsgo/core"
)

type floatingCombatText struct {
	x, y, z   float32
	text      string
	color     core.Color
	size      core.Points
	startedAt time.Time
	duration  time.Duration
}

type floatingFrame struct {
	items    []floatingCombatText
	viewProj math3d.Mat4
	hasVP    bool
	now      time.Time
}

func (a *clientApp) spawnFloatingText(ev protocol.CombatEvent, now time.Time) {
	groundY := float32(0)
	if a.hasSnap && a.lastSnap.Zone == protocol.ZoneHub && a.terrain != nil {
		groundY = world.GroundHeight(a.terrain, ev.ToX, ev.ToZ)
	}
	y := groundY + 2.2
	// Deterministic slight horizontal jitter so simultaneous hits don't overlap.
	jx := float32(int(ev.ID%5)-2) * 0.28

	switch ev.Kind {
	case protocol.EventCastHit:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx, y: y, z: ev.ToZ,
			text:      fmt.Sprintf("%d", ev.Value),
			color:     core.RGB(0xf8fafc),
			size:      14,
			startedAt: now,
			duration:  850 * time.Millisecond,
		})
	case protocol.EventCritHit:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx, y: y + 0.35, z: ev.ToZ,
			text:      fmt.Sprintf("暴击 %d!", ev.Value),
			color:     core.RGB(0xfde047),
			size:      18,
			startedAt: now,
			duration:  1050 * time.Millisecond,
		})
	case protocol.EventReaction:
		label := zhReactionName(ev.Label)
		txt := label
		if ev.Value > 0 {
			txt = fmt.Sprintf("%s %d!", label, ev.Value)
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX - jx, y: y + 0.7, z: ev.ToZ,
			text:      txt,
			color:     reactionColor(ev.Label),
			size:      19,
			startedAt: now,
			duration:  1150 * time.Millisecond,
		})
	case protocol.EventHeal:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx, y: y, z: ev.ToZ,
			text:      fmt.Sprintf("+%d", ev.Value),
			color:     core.RGB(0x4ade80),
			size:      15,
			startedAt: now,
			duration:  900 * time.Millisecond,
		})
	case protocol.EventInterrupt:
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX, y: y + 0.9, z: ev.ToZ,
			text:      "打断成功!",
			color:     core.RGB(0x38bdf8),
			size:      17,
			startedAt: now,
			duration:  1100 * time.Millisecond,
		})
	}
	if len(a.floats) > 24 {
		a.floats = a.floats[len(a.floats)-24:]
	}
}

func (a *clientApp) pruneFloatingTexts(now time.Time) {
	if len(a.floats) == 0 {
		return
	}
	kept := a.floats[:0]
	for _, f := range a.floats {
		if now.Sub(f.startedAt) < f.duration {
			kept = append(kept, f)
		}
	}
	a.floats = kept
}

func zhReactionName(label string) string {
	switch label {
	case "Melt":
		return "融化"
	case "Overload":
		return "超载"
	case "Superconduct":
		return "超导"
	case "Swirl":
		return "扩散"
	default:
		return label
	}
}

func reactionColor(label string) core.Color {
	switch label {
	case "Melt":
		return core.RGB(0xfb923c)
	case "Overload":
		return core.RGB(0xf472b6)
	case "Superconduct":
		return core.RGB(0x67e8f9)
	case "Swirl":
		return core.RGB(0x34d399)
	default:
		return core.RGB(0xfde047)
	}
}

func (a *clientApp) floatingTextLayer() core.Node {
	return core.Canvas{
		TestID: "floating-combat-text",
		Style: core.Style{
			Position:      core.Absolute,
			Top:           core.Pt(0),
			Right:         core.Pt(0),
			Bottom:        core.Pt(0),
			Left:          core.Pt(0),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			ff := a.floatSig.Get()
			if ff == nil || !ff.hasVP || len(ff.items) == 0 || size.Width <= 0 || size.Height <= 0 {
				return
			}
			w := float32(size.Width)
			h := float32(size.Height)
			for _, item := range ff.items {
				u := float32(ff.now.Sub(item.startedAt).Seconds() / item.duration.Seconds())
				if u < 0 || u > 1 {
					continue
				}
				wy := item.y + u*1.5
				sx, sy, ok := projectToScreen(ff.viewProj, item.x, wy, item.z, w, h)
				if !ok {
					continue
				}
				font := core.Font{Size: item.size, Weight: core.FontWeightBold}
				// Crisp shadow pass + bright foreground text.
				d.SetFillColor(core.RGBA(0x020617, 0.85)).FillText(item.text, sx+1.5, sy+1.5, font)
				d.SetFillColor(item.color).FillText(item.text, sx, sy, font)
			}
		},
	}
}

func projectToScreen(vp math3d.Mat4, x, y, z, w, h float32) (float32, float32, bool) {
	// Column-major Mat4 * vec4(x, y, z, 1)
	cx := vp[0]*x + vp[4]*y + vp[8]*z + vp[12]
	cy := vp[1]*x + vp[5]*y + vp[9]*z + vp[13]
	cz := vp[2]*x + vp[6]*y + vp[10]*z + vp[14]
	cw := vp[3]*x + vp[7]*y + vp[11]*z + vp[15]
	if cw <= 0.1 {
		return 0, 0, false
	}
	nx := cx / cw
	ny := cy / cw
	nz := cz / cw
	if nz < -1 || nz > 1 || nx < -1.1 || nx > 1.1 || ny < -1.1 || ny > 1.1 {
		return 0, 0, false
	}
	sx := (nx*0.5 + 0.5) * w
	sy := (0.5 - ny*0.5) * h
	return sx, sy, true
}
