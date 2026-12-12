package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// colorLiteral matches a hard-coded color in Go source: core.RGB / core.RGBA / core.Color over a numeric literal, an image/color struct literal, or a bare 0xRRGGBB literal handed to a helper that builds the color later.
var colorLiteral = regexp.MustCompile(`core\.(?:RGBA?|Color)\(\s*(?:0[xX][0-9a-fA-F]+|[0-9]+)|color\.N?RGBA(?:64)?\{|\b0[xX][0-9a-fA-F]{6}(?:[0-9a-fA-F]{2})?\b`)

// themeModule is the one file allowed to spell out colors; every panel takes its colors from the tokens declared there.
const themeModule = "aeloria_theme.go"

// panelSourceFiles lists the panel and tab files the theme rule covers: every *_panel.go and *_tabs.go plus the panel-chrome files that are not named that way.
func panelSourceFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pat := range []string{"*_panel.go", "*_tabs.go", "ui_addons.go", "death_prompt.go", "tutorial_hud.go", "core_loop_ui.go", "help_locale.go", "gamepad_focus.go", "glyphs.go"} {
		m, err := filepath.Glob(pat)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range m {
			if !strings.HasSuffix(f, "_test.go") {
				files = append(files, f)
			}
		}
	}
	sort.Strings(files)
	return files
}

// No panel file hard-codes a color: all of them draw from the theme tokens in aeloria_theme.go, so a new literal anywhere in a panel fails here.
func TestPanelFilesTakeColorsFromTheTheme(t *testing.T) {
	files := panelSourceFiles(t)
	if len(files) < 25 {
		t.Fatalf("found only %d panel files; is the test running in apps/client?", len(files))
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if colorLiteral.MatchString(line) {
				t.Errorf("%s:%d hard-codes a color (%s): add or reuse a token in %s", f, i+1, strings.TrimSpace(line), themeModule)
			}
		}
	}
}

// The literal scanner catches every spelling of a hard-coded color and leaves theme token uses alone, so TestPanelFilesTakeColorsFromTheTheme cannot pass by a change of spelling.
func TestColorLiteralScannerCatchesEverySpelling(t *testing.T) {
	for _, bad := range []string{
		"Background: core.RGB(0x7c3aed),",
		"BorderColor: core.RGBA(0xffffff, 0.14),",
		"c := core.RGBA( 0x0f172a, 0.9)",
		"c := core.Color(0x112233ff)",
		"c := core.RGB(16777215)",
		"img.Set(0, 0, color.RGBA{1, 2, 3, 255})",
		"img.Set(0, 0, color.NRGBA{1, 2, 3, 255})",
		`pouchSlot("bag_pouch_0.jpg", 0xb8a070),`,
		"{id: AddonCleanUI, color: 0x0d9488},",
	} {
		if !colorLiteral.MatchString(bad) {
			t.Errorf("scanner misses %q", bad)
		}
	}
	for _, good := range []string{
		"Background: aeViolet600,",
		"BorderColor: aeWhite.Faded(0.14),",
		"col := core.RGB(progression.FestivalCatalog[fID].ColorRGB)",
		"Color: creamRarityColor(rar),",
	} {
		if colorLiteral.MatchString(good) {
			t.Errorf("scanner flags the token use %q", good)
		}
	}
}

// The theme module itself declares the semantic roles panels and the controller focus ring use, each distinct from its neighbours.
func TestThemeDeclaresSemanticRoles(t *testing.T) {
	roles := map[string]core.Color{
		"success": aeStatusSuccess, "warning": aeStatusWarning, "danger": aeStatusDanger, "info": aeStatusInfo,
		"health": aeResourceHealth, "mana": aeResourceMana, "xp": aeResourceXP,
		"legendary": aeRarityLegendary, "epic": aeRarityEpic, "rare": aeRarityRare, "uncommon": aeRarityUncommon, "common": aeRarityCommon,
		"focus": aeFocusRing,
	}
	seen := map[core.Color]string{}
	for name, c := range roles {
		if c == (core.Color(0)) {
			t.Errorf("role %s is unset", name)
		}
		if prev, dup := seen[c]; dup && !(name == "focus" || prev == "focus") {
			t.Errorf("roles %s and %s share one color", prev, name)
		}
		seen[c] = name
	}
}

// Every panel opens as a window with a close button and closes on Esc.
func TestEveryPanelHasACloseButtonAndClosesOnEscape(t *testing.T) {
	state, app, waitFor := startOpenWorldTestApp(t, "panel-chrome-room")
	waitFor(func() bool { return state.hasSnap }, "the first snapshot")
	step := func() { app.Advance(time.Second / 30) }
	panels := []struct {
		name    string
		open    *core.Signal[bool]
		closeID string
		titleID string
	}{
		{"bag", state.bagOpen, "bag-close", ""},
		{"character", state.charOpen, "character-close", ""},
		{"quest", state.questOpen, "quest-close", ""},
		{"skills", state.skillOpen, "skill-close", ""},
		{"talents", state.talentOpen, "talent-close", ""},
		{"shop", state.shopOpen, "shop-close", ""},
		{"meter", state.meterOpen, "meter-close", ""},
		{"combat log", state.combatUI.logOpen, "combat-log-close", ""},
		{"social", state.socialOpen, "social-close", ""},
		{"guild", state.guildOpen, "guild-close", ""},
		{"party", state.partyOpen, "party-close", ""},
		{"auction", state.auctionOpen, "auction-close", ""},
		{"professions", state.profOpen, "prof-close", ""},
		{"pets", state.petOpen, "pet-close", ""},
		{"achievements", state.achOpen, "ach-close", ""},
		{"events", state.eventOpen, "event-close", ""},
		{"add-ons", state.addonOpen, "addon-close", ""},
		{"ops", state.opsOpen, "ops-close", ""},
		{"realm", state.realmOpen, "realm-close", ""},
		{"group finder", state.lfgOpen, "lfg-close", ""},
		{"mounts", state.mountOpen, "mount-close", ""},
		{"settings", state.settingsOpen, "settings-close", "settings-titlebar"},
	}
	for _, p := range panels {
		state.closeAllModals()
		step()
		p.open.Set(true)
		step()
		if !app.Exists("id:" + p.closeID) {
			t.Errorf("%s: no close button %q", p.name, p.closeID)
			continue
		}
		if p.titleID != "" && !app.Exists("id:"+p.titleID) {
			t.Errorf("%s: no title bar", p.name)
		}
		app.KeyDown("escape")
		step()
		app.KeyUp("escape")
		step()
		if p.open.Get() {
			t.Errorf("%s: Esc did not close the panel", p.name)
		}
		if state.settingsOpen.Get() && p.name != "settings" {
			t.Errorf("%s: Esc opened settings instead of closing the panel", p.name)
		}
	}
}
