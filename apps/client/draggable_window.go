package main

import (
	"github.com/nsgo-dev/nsgo/core"
)

// windowDragState tracks a single floating WoW-style window's open flag,
// dragged offset relative to viewport center, and measured logical size.
type windowDragState struct {
	isOpen   func() bool
	offX     *core.Signal[float32]
	offY     *core.Signal[float32]
	dragging bool
	startX   float32
	startY   float32
	w, h     float32
}

func (a *clientApp) newWindowDrag(cx *core.Scope, isOpen func() bool, defaultW, defaultH float32) *windowDragState {
	st := &windowDragState{
		isOpen: isOpen,
		offX:   core.NewSignal(cx, float32(0)),
		offY:   core.NewSignal(cx, float32(0)),
		w:      defaultW,
		h:      defaultH,
	}
	a.windows = append(a.windows, st)
	return st
}

func (a *clientApp) windowOrigin(st *windowDragState) (float32, float32) {
	lw := a.logicalW
	lh := a.logicalH
	if lw <= 0 {
		lw = windowWidth
	}
	if lh <= 0 {
		lh = windowHeight
	}
	w, h := st.w, st.h
	left := (lw-w)*0.5 + st.offX.Get()
	top := (lh-h)*0.5 + st.offY.Get()
	maxLeft := max(float32(0), lw-w)
	maxTop := max(float32(0), lh-h)
	if left < 0 {
		left = 0
	} else if left > maxLeft {
		left = maxLeft
	}
	if top < 0 {
		top = 0
	} else if top > maxTop {
		top = maxTop
	}
	return left, top
}

func (a *clientApp) setWindowOffset(st *windowDragState, nx, ny float32) {
	lw := a.logicalW
	lh := a.logicalH
	if lw <= 0 {
		lw = windowWidth
	}
	if lh <= 0 {
		lh = windowHeight
	}
	maxX := max(float32(0), (lw-st.w)*0.5)
	maxY := max(float32(0), (lh-st.h)*0.5)
	if nx < -maxX {
		nx = -maxX
	} else if nx > maxX {
		nx = maxX
	}
	if ny < -maxY {
		ny = -maxY
	} else if ny > maxY {
		ny = maxY
	}
	st.offX.Set(nx)
	st.offY.Set(ny)
}

func (a *clientApp) windowTitlePan(st *windowDragState) func(core.PanEvent) {
	return func(ev core.PanEvent) {
		switch ev.Phase {
		case core.GestureBegan:
			st.dragging = true
			a.dragging = false
			st.startX = st.offX.Get()
			st.startY = st.offY.Get()
			a.setWindowOffset(st, st.startX+float32(ev.Translation.X), st.startY+float32(ev.Translation.Y))
		case core.GestureChanged:
			if st.dragging {
				a.setWindowOffset(st, st.startX+float32(ev.Translation.X), st.startY+float32(ev.Translation.Y))
			}
		case core.GestureEnded, core.GestureCancelled:
			st.dragging = false
		}
	}
}

func (a *clientApp) anyWindowDragging() bool {
	for _, st := range a.windows {
		if st.dragging {
			return true
		}
	}
	return false
}

func (a *clientApp) pointInAnyOpenWindow(p core.Point) bool {
	x, y := float32(p.X), float32(p.Y)
	for _, st := range a.windows {
		if !st.isOpen() {
			continue
		}
		left, top := a.windowOrigin(st)
		if x >= left && x <= left+st.w && y >= top && y <= top+st.h {
			return true
		}
	}
	return false
}

// draggableModalFrame wraps any floating game window in a non-blocking transparent
// overlay layer and positions its frame by st.offX / st.offY so its title bar can
// drag it freely across the screen just like World of Warcraft windows.
func (a *clientApp) draggableModalFrame(modalTestID string, st *windowDragState, frameStyle core.Style, children []core.Node) core.Node {
	return core.View{
		TestID:        modalTestID,
		PointerEvents: core.PointerEventsBoxNone,
		OnLayout: func(b core.Bounds) {
			if b.Size.Width > 0 && b.Size.Height > 0 {
				a.logicalW = float32(b.Size.Width)
				a.logicalH = float32(b.Size.Height)
			}
		},
		Style: core.Style{
			Position: core.Absolute,
			Top:      core.Pt(0),
			Right:    core.Pt(0),
			Bottom:   core.Pt(0),
			Left:     core.Pt(0),
		},
		Children: []core.Node{
			core.View{
				OnLayout: func(b core.Bounds) {
					if b.Size.Width > 0 && b.Size.Height > 0 {
						st.w = float32(b.Size.Width)
						st.h = float32(b.Size.Height)
					}
				},
				StyleFunc: func() core.Style {
					left, top := a.windowOrigin(st)
					s := frameStyle
					s.Position = core.Absolute
					s.Left = core.Pt(core.Points(left))
					s.Top = core.Pt(core.Points(top))
					return s
				},
				Children: children,
			},
		},
	}
}
