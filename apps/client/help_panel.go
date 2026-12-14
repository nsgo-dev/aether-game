package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
)

// helpUI is the in-game help panel's state: whether it is open and which tab shows (0 = key bindings, then the guides of helpGuides).
type helpUI struct {
	open *core.Signal[bool]
	tab  *core.Signal[int]
}

func newHelpUI(cx *core.Scope) *helpUI {
	return &helpUI{open: core.NewSignal(cx, false), tab: core.NewSignal(cx, 0)}
}

// helpBindingRow is one action of the key binding list: its localized name, its live keyboard key (keybindDisplay, so a rebind shows at once) and its controller button.
func (a *clientApp) helpBindingRow(action string) core.Node {
	chip := func(testID string, text func() string, bg, fg core.Color) core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(118), AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.View{
					Style: core.Style{MinWidth: core.Pt(46), Background: bg, CornerRadius: 7, Padding: core.Symmetric(2, 9), AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.Text{TestID: testID, ContentFunc: text, Style: core.Style{Color: fg, FontSize: 11, FontWeight: core.FontWeightBold}},
					},
				},
			},
		}
	}
	return core.View{
		TestID: "help-row-" + action,
		Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 9, Padding: core.Symmetric(5, 12)},
		Children: []core.Node{
			core.Text{ContentFunc: func() string { return a.tr("keybind." + action) }, Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Color: aeNavy, FontSize: 12}},
			chip("help-key-"+action, func() string { return a.keybindDisplay(action) }, aeNavy, aeGoldText),
			chip("help-pad-"+action, func() string { return padActionHint(a.padKindForDisplay(), action) }, aeCreamPillBg, aeNavy),
		},
	}
}

// helpControlsTab lists every fixed and rebindable action by category with its live key and controller button.
func (a *clientApp) helpControlsTab() core.Node {
	heading := func(key string) core.Node {
		return core.Text{ContentFunc: func() string { return a.tr(key) }, Style: core.Style{Color: aeTextSubOnCr, FontSize: 11, FontWeight: core.FontWeightBold, Padding: core.Edges{Top: 6}}}
	}
	colHead := func(key string, w core.Points) core.Node {
		st := core.Style{Color: aeTextSubOnCr, FontSize: 10.5, FontWeight: core.FontWeightBold}
		if w > 0 {
			st.Width = core.Pt(w)
			st.TextAlign = core.TextAlignCenter
		} else {
			st.FlexGrow = 1
		}
		return core.Text{ContentFunc: func() string { return a.tr(key) }, Style: st}
	}
	nodes := []core.Node{
		core.View{
			Style: core.Style{Direction: core.Row, Padding: core.Symmetric(0, 13)},
			Children: []core.Node{
				colHead("help.col.action", 0),
				colHead("help.col.keyboard", 118),
				colHead("help.col.pad", 118),
			},
		},
		heading("help.cat.basic"),
	}
	for _, fk := range fixedKeybinds {
		nodes = append(nodes, a.helpBindingRow(fk.action))
	}
	lastCat := ""
	for _, kb := range rebindableKeybinds {
		if kb.category != lastCat {
			lastCat = kb.category
			nodes = append(nodes, heading(helpCategoryKeys[kb.category]))
		}
		nodes = append(nodes, a.helpBindingRow(kb.action))
	}
	nodes = append(nodes, core.Text{ContentFunc: func() string { return a.tr("help.rebind") }, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11, Padding: core.Edges{Top: 6}}})
	return core.View{Style: core.Style{Gap: 4}, Children: nodes}
}

// helpGuideTab is guide i of helpGuides, its key placeholders filled with the live controls (inputHint).
func (a *clientApp) helpGuideTab(i int) core.Node {
	guide := helpGuides[i]
	lines := make([]core.Node, 0, len(guide.lines))
	for j, ln := range guide.lines {
		lines = append(lines, core.View{
			Style: core.Style{Direction: core.Row, Gap: 10, Background: aeCreamCard, BorderWidth: 1, BorderColor: aeCreamBorder, CornerRadius: 10, Padding: core.Symmetric(9, 14)},
			Children: []core.Node{
				core.Text{Content: fmt.Sprintf("%d", j+1), Style: core.Style{Color: aeGoldDarkText, FontSize: 13, FontWeight: core.FontWeightBold}},
				core.Text{
					TestID: fmt.Sprintf("help-guide-%d-%d", i, j),
					ContentFunc: func() string {
						args := make([]any, len(ln.actions))
						for k, act := range ln.actions {
							args[k] = a.inputHint(act)
						}
						return a.tr(ln.key, args...)
					},
					Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Color: aeNavy, FontSize: 12.5},
				},
			},
		})
	}
	return core.View{Style: core.Style{Gap: 6}, Children: lines}
}

// helpModal is the help panel (rebindable, F10 by default, also in the settings and the controller command menu): the live key binding list and the combat, dungeon, profession and social guides.
func (a *clientApp) helpModal() core.Node {
	tabKeys := []string{"help.tab.controls"}
	for _, g := range helpGuides {
		tabKeys = append(tabKeys, g.tabKey)
	}
	tabs := make([]creamTabSpec, len(tabKeys))
	bodies := make([]core.Node, len(tabKeys))
	for i, key := range tabKeys {
		tabs[i] = creamTabSpec{
			testID:    fmt.Sprintf("help-tab-%d", i),
			labelFunc: func() string { return a.tr(key) },
			active:    func() bool { return a.help.tab.Get() == i },
			onTap:     func() { a.help.tab.Set(i) },
		}
		bodies[i] = core.Show{
			When: func() bool { return a.help.tab.Get() == i },
			Then: func(*core.Scope) core.Node {
				if i == 0 {
					return a.helpControlsTab()
				}
				return a.helpGuideTab(i - 1)
			},
		}
	}
	return a.creamPanelWindowFunc(
		"help", "help-modal", "help-titlebar", "help-close",
		func() string { return a.tr("help.title") },
		func() string { return a.tr("help.subtitle", a.inputHint("help")) },
		tabs,
		780, 560, core.Point{},
		func() { a.help.open.Set(false) },
		core.View{Style: core.Style{Gap: 8}, Children: bodies},
	)
}
