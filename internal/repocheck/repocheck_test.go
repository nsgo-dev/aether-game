package repocheck

import (
	"slices"
	"testing"
)

func TestDeniedTermsMatchesWordsAndIdentifiers(t *testing.T) {
	cases := []struct {
		line string
		want []string
	}{
		{`protocol.ElementPyro`, []string{"pyro"}},
		{`"item_skyward_blade.jpg"`, []string{"skyward"}},
		{`prof.OculiMask`, []string{"oculi"}},
		{`// classic WoW keybind badge`, []string{"wow"}},
		{`Name: "Diluc"`, []string{"diluc"}},
		{`difficulty Mythic+ only`, []string{"mythic+"}},
		{`Collect 12 Anemoculi`, []string{"anemoculi"}},
		{`8 Statues of The Seven`, []string{"statues of the seven"}},
		{`收集风神瞳并在七天神像前祈祷`, []string{"风神瞳", "七天神像"}},
		{`"技能槽 6（元素爆发）"`, []string{"元素爆发"}},
	}
	for _, c := range cases {
		got := DeniedTerms(c.line)
		for _, w := range c.want {
			if !slices.Contains(got, w) {
				t.Errorf("DeniedTerms(%q) = %v, want it to contain %q", c.line, got, w)
			}
		}
	}
}

func TestDeniedTermsIgnoresOrdinaryWords(t *testing.T) {
	for _, line := range []string{
		`pyrotechnic electromagnetic hydroplane geometry binoculars`,
		`Mythic Ascent keystone with rotating affixes`,
		`ElementEmber ElementFrost ElementStorm ElementGale`,
		`Steamburst Flashfire Brittlecharge Galespread`,
		`以太方尖碑 灵种 秘境钥石 奥义爆发 秘法战技 滑翔翼 归乡石`,
		`Sanctuary Homestone`,
		`moral moratorium`,
	} {
		if got := DeniedTerms(line); len(got) != 0 {
			t.Errorf("DeniedTerms(%q) = %v, want none", line, got)
		}
	}
}

func TestRepositoryHasNoDeniedNames(t *testing.T) {
	root, err := RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	hits, err := ScanDenylist(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		t.Errorf("%s:%d: denied name %q (Aether is an original setting, see Naming in README.md): %s", h.File, h.Line, h.Term, h.Text)
	}
	stale, err := StaleAllowlist(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stale {
		t.Errorf("TemporaryAllowlist entry no longer matches, remove it: %s", s)
	}
}
