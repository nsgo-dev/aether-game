package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// queryText is the text of the first view matching selector, or "" when none shows.
func queryText(app *nsgotest.App, selector string) (string, bool) {
	vs := app.Query(selector)
	if len(vs) == 0 {
		return "", false
	}
	return vs[0].Text, true
}

// rawLocaleString is key's own text in lang, without the zh-CN fallback tr applies.
func rawLocaleString(lang, key string) string {
	ns, k, ok := strings.Cut(key, ".")
	if !ok {
		ns, k = "", key
	}
	localeMu.RLock()
	defer localeMu.RUnlock()
	return localeTables[lang][ns][k]
}

// The help panel lists the live key map: a rebind shows in its key column at once, and the guides quote the rebound key.
func TestHelpPanelReadsTheLiveKeymap(t *testing.T) {
	restoreGlobals(t)
	state, app, waitFor := startOpenWorldTestApp(t, "help-keymap-room")
	waitFor(func() bool { return state.hasSnap }, "the first snapshot")
	step := func() { app.Advance(time.Second / 30) }

	app.KeyDown("f10")
	step()
	app.KeyUp("f10")
	step()
	if !state.help.open.Get() {
		t.Fatal("F10 must open the help panel")
	}
	if got, ok := queryText(app, "id:help-key-bag"); !ok || got != state.keybindDisplay("bag") || got != "B" {
		t.Fatalf("bag key = %q (shown %v), want B", got, ok)
	}
	if got, _ := queryText(app, "id:help-pad-skill1"); got != "X" {
		t.Fatalf("skill1 controller button = %q, want the Xbox X glyph", got)
	}
	if got, _ := queryText(app, "id:help-pad-bag"); !strings.HasSuffix(got, "▸") {
		t.Fatalf("bag has no button of its own, so the help must point at the command menu, got %q", got)
	}

	if res := state.rebindAction("bag", "f12"); !res.OK {
		t.Fatalf("rebind bag to F12 refused: %+v", res)
	}
	step()
	if got, _ := queryText(app, "id:help-key-bag"); got != "F12" {
		t.Fatalf("after the rebind the help lists bag as %q, want F12", got)
	}
	if res := state.rebindAction("skill1", "j"); !res.OK {
		t.Fatalf("rebind skill1 to J refused: %+v", res)
	}
	state.help.tab.Set(1)
	step()
	if got, _ := queryText(app, "id:help-guide-0-0"); !strings.HasPrefix(got, "J ") || strings.Contains(got, "%s") {
		t.Fatalf("the combat guide must quote the rebound attack key J, got %q", got)
	}

	// The panel and its guides follow the language.
	state.updateSettings(func(s *gameSettings) { s.Language = localeEn })
	step()
	if got, _ := queryText(app, "id:help-tab-1-label"); got != "Combat" {
		t.Fatalf("en combat tab = %q", got)
	}
	if got, _ := queryText(app, "id:help-guide-0-0"); !strings.Contains(got, "basic attack") || !strings.HasPrefix(got, "J ") {
		t.Fatalf("en combat guide = %q", got)
	}
	state.updateSettings(func(s *gameSettings) { s.Language = localeZhCN })
	step()
	if got, _ := queryText(app, "id:help-tab-1-label"); got != "战斗" {
		t.Fatalf("zh combat tab = %q", got)
	}

	app.KeyDown("escape")
	step()
	app.KeyUp("escape")
	step()
	if state.help.open.Get() || state.settingsOpen.Get() {
		t.Fatalf("Esc must close the help panel without opening settings (help %v, settings %v)", state.help.open.Get(), state.settingsOpen.Get())
	}
}

// Every guide tab has text in both locales for each of its lines, and the social guide lists the slash commands /help prints.
func TestHelpGuidesCoverEveryTopicInBothLocales(t *testing.T) {
	topics := map[string]bool{}
	for _, g := range helpGuides {
		topics[g.tabKey] = true
		if len(g.lines) < 4 {
			t.Errorf("%s has %d lines, want a real guide", g.tabKey, len(g.lines))
		}
		for _, ln := range g.lines {
			for _, lang := range []string{localeZhCN, localeEn} {
				s := rawLocaleString(lang, ln.key)
				if s == "" {
					t.Errorf("%s: %s missing", lang, ln.key)
					continue
				}
				if n := strings.Count(s, "%s"); n != len(ln.actions) {
					t.Errorf("%s: %s has %d %%s for %d actions", lang, ln.key, n, len(ln.actions))
				}
			}
		}
	}
	for _, want := range []string{"help.tab.combat", "help.tab.dungeons", "help.tab.prof", "help.tab.social"} {
		if !topics[want] {
			t.Errorf("no %s guide", want)
		}
	}
	social := ""
	for _, g := range helpGuides {
		if g.tabKey == "help.tab.social" {
			for _, ln := range g.lines {
				social += rawLocaleString(localeZhCN, ln.key)
			}
		}
	}
	for _, cmd := range []string{"/help", "/roll", "/ready"} {
		if !strings.Contains(social, cmd) {
			t.Errorf("the social guide does not mention %s", cmd)
		}
	}
}
