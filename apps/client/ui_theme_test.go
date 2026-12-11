package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// colorLiteral matches a hard-coded color in Go source.
var colorLiteral = regexp.MustCompile(`core\.RGBA?\(0x[0-9a-fA-F]{6}`)

// legacyPanelColorLiterals is the remaining count of hard-coded colors per panel file from before the shared theme (aeloria_theme.go) was enforced. The counts may only go down: a panel must take its colors from the theme tokens, so new literals fail TestPanelFilesTakeColorsFromTheTheme, and a file that drops below its count must lower it here.
var legacyPanelColorLiterals = map[string]int{
	"achievement_panel.go": 56,
	"auction_panel.go":     2,
	"bag_panel.go":         21,
	"character_panel.go":   33,
	"cross_realm_panel.go": 16,
	"customize_panel.go":   15,
	"dialogue_panel.go":    7,
	"event_panel.go":       42,
	"guild_panel.go":       8,
	"lfg_panel.go":         42,
	"meter_panel.go":       20,
	"mount_panel.go":       29,
	"ops_panel.go":         26,
	"party_panel.go":       20,
	"pet_panel.go":         60,
	"professions_panel.go": 19,
	"quest_panel.go":       40,
	"realm_panel.go":       18,
	"shop_panel.go":        14,
	"skill_panel.go":       27,
	"social_panel.go":      11,
	"trainer_panel.go":     2,
	"economy_tabs.go":      22,
	"instance_tabs.go":     42,
}

func TestPanelFilesTakeColorsFromTheTheme(t *testing.T) {
	var files []string
	for _, pat := range []string{"*_panel.go", "*_tabs.go"} {
		m, err := filepath.Glob(pat)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	sort.Strings(files)
	if len(files) < 20 {
		t.Fatalf("found only %d panel files; is the test running in apps/client?", len(files))
	}
	total := 0
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		n := len(colorLiteral.FindAll(src, -1))
		total += n
		budget := legacyPanelColorLiterals[f]
		switch {
		case n > budget:
			t.Errorf("%s has %d hard-coded colors (allowed %d): use the theme tokens in aeloria_theme.go", f, n, budget)
		case n < budget:
			t.Errorf("%s now has %d hard-coded colors; lower its legacyPanelColorLiterals entry from %d", f, n, budget)
		}
	}
	for f := range legacyPanelColorLiterals {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("legacyPanelColorLiterals lists %s, which no longer exists", f)
		}
	}
	t.Logf("%d legacy hard-coded colors left in %d panel files", total, len(files))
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
