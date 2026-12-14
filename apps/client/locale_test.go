package main

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// withLocale runs fn with lang active and restores the previous locale afterwards, since the active locale is process-wide.
func withLocale(t *testing.T, lang string) {
	t.Helper()
	prev := currentLocale()
	if !setCurrentLocale(lang) {
		t.Fatalf("locale %q is not registered", lang)
	}
	t.Cleanup(func() { setCurrentLocale(prev) })
}

func TestLocaleDefaultsToChineseAndKeepsI18nText(t *testing.T) {
	if got := currentLocale(); got != localeZhCN {
		t.Fatalf("default locale = %q, want %q", got, localeZhCN)
	}
	// The tables moved onto the registry render the same Chinese text as before.
	if got := tr("class.vanguard"); got != "圣盾先锋" {
		t.Fatalf("tr(class.vanguard) = %q", got)
	}
	if got := zhItemByID(nil, "zenith-blade"); got != "天穹之刃" {
		t.Fatalf("zhItemByID(zenith-blade) = %q", got)
	}
	if got := zhName("Velo (AI)"); got != "薇洛 (AI)" {
		t.Fatalf("zhName(Velo (AI)) = %q", got)
	}
	if got := zhNotice("Left party"); got != "已离开队伍" {
		t.Fatalf("zhNotice(Left party) = %q", got)
	}
}

// The server's "Difficulty: <label>" notice carries the Chinese data.DifficultyDef label; it used to be rewritten to 普通 for every difficulty.
func TestDifficultyNoticeKeepsChineseLabel(t *testing.T) {
	for raw, want := range map[string]string{
		"Difficulty: 英雄":      "副本难度已切换为：英雄",
		"Difficulty: 史诗秘境 M+": "副本难度已切换为：史诗秘境 M+",
		"Difficulty: Normal":  "副本难度已切换为：普通",
		"Difficulty: Heroic":  "副本难度已切换为：英雄",
	} {
		if got := zhNotice(raw); got != want {
			t.Errorf("zhNotice(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestLocaleRegisterSwitchAndFallback(t *testing.T) {
	RegisterLocaleStrings(localeZhCN, map[string]string{"test.greeting": "你好，%s", "test.zh-only": "仅中文"})
	RegisterLocaleStrings(localeEn, map[string]string{"test.greeting": "Hello, %s"})

	if got := tr("test.greeting", "星璃"); got != "你好，星璃" {
		t.Fatalf("zh-CN tr = %q", got)
	}
	withLocale(t, localeEn)
	if got := tr("test.greeting", "Lumi"); got != "Hello, Lumi" {
		t.Fatalf("en tr = %q", got)
	}
	if got := tr("test.zh-only"); got != "仅中文" {
		t.Fatalf("a key missing in en must fall back to zh-CN, got %q", got)
	}
	if got := tr("test.missing-everywhere"); got != "test.missing-everywhere" {
		t.Fatalf("a key missing everywhere must fall back to itself, got %q", got)
	}
	if got := zhRole("Tank"); got != "Tank" {
		t.Fatalf("en role name = %q, want Tank", got)
	}
	if setCurrentLocale("xx-unknown") {
		t.Fatal("switching to an unregistered locale must be refused")
	}
	if currentLocale() != localeEn {
		t.Fatal("a refused switch must keep the current locale")
	}

	keys := localeKeys(localeEn)
	if !slices.Contains(keys, "test.greeting") || !slices.Contains(keys, "class.vanguard") || slices.Contains(keys, "test.zh-only") {
		t.Fatalf("localeKeys(en) = %v", keys)
	}
	if !slices.IsSorted(keys) {
		t.Fatal("localeKeys must be sorted")
	}
	if !slices.Contains(localeKeys(localeZhCN), "item.zenith-blade") {
		t.Fatal("localeKeys(zh-CN) must list the item table")
	}
}

func TestLocaleSignalRerendersText(t *testing.T) {
	prev := currentLocale()
	t.Cleanup(func() { setCurrentLocale(prev) })

	var a *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = &clientApp{locale: newLocaleSignal(cx)}
		return core.Text{TestID: "locale-probe", ContentFunc: func() string { return a.tr("class.cleric") }}
	}, nsgotest.Size(320, 120), nsgotest.NoGPU())

	if got := app.Find("id:locale-probe").Text; got != "晨曦牧师" {
		t.Fatalf("initial text = %q", got)
	}
	if !a.setLocale(localeEn) {
		t.Fatal("setLocale(en) refused")
	}
	if a.locale.GetUntracked() != localeEn {
		t.Fatal("the locale signal did not change")
	}
	app.Settle()
	if got := app.Find("id:locale-probe").Text; got != "Cleric" {
		t.Fatalf("text after switching to en = %q, want Cleric", got)
	}
	if a.setLocale("xx-unknown") || a.locale.GetUntracked() != localeEn {
		t.Fatal("an unregistered locale must leave the signal unchanged")
	}
}
