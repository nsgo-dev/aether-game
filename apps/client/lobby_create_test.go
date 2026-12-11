package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestCreateClassesMatchClassTable(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(aeloriaClasses) != len(bundle.Classes.Classes) {
		t.Fatalf("character creation offers %d classes but data/classes.yaml defines %d", len(aeloriaClasses), len(bundle.Classes.Classes))
	}
	for i, c := range aeloriaClasses {
		if want := vrmWeaponForClass(uint8(i), -1); c.weapon != want {
			t.Fatalf("class %d preview weapon %q differs from the in-world class weapon %q", i, c.weapon, want)
		}
	}
}

func TestCharacterCreationOffersOnlyRealClasses(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "create-test", name: "Traveler", classIdx: 0, showLobby: true, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 760), nsgotest.NoGPU())

	for i := range aeloriaClasses {
		if app.Find(fmt.Sprintf("id:lobby-class-%d", i)) == nil {
			t.Fatalf("missing class tile %d", i)
		}
	}
	if len(app.Query(fmt.Sprintf("id:lobby-class-%d", len(aeloriaClasses)))) != 0 {
		t.Fatal("character creation shows a class that data/classes.yaml does not define")
	}
	if len(app.Query("id:create-faction-0")) != 0 || len(app.Query("id:create-race-0")) != 0 {
		t.Fatal("faction and race choices must not be offered: the server ignores them")
	}

	app.Press("id:lobby-class-2")
	if state.lobbyClass.Get() != 2 {
		t.Fatalf("expected protocol class 2 selected, got %d", state.lobbyClass.Get())
	}
	def := state.bundle.ClassByIndex(2)
	if name := app.Find("id:lobby-class-name"); name == nil || name.Text != zhClass(def) {
		t.Fatalf("expected class title %q, got %+v", zhClass(def), name)
	}
	skills := app.Find("id:lobby-skills-preview")
	if skills == nil {
		t.Fatal("missing skills preview")
	}
	for _, sk := range def.Skills {
		if !strings.Contains(skills.Text, zhSkill(sk)) {
			t.Fatalf("skills preview %q is missing the real skill %q", skills.Text, zhSkill(sk))
		}
	}
}
