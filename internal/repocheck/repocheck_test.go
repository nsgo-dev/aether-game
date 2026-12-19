package repocheck

import (
	"os"
	"path/filepath"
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
		{`- id: winter-veil`, []string{"winter-veil"}},
		{`Name: "冬幕雪祭", Token: "风花徽章"`, []string{"冬幕", "风花"}},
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
		t.Errorf("%s:%d: denied name %q (Aether is an original setting, see Naming in ARCHITECTURE.md): %s", h.File, h.Line, h.Term, h.Text)
	}
}

// The scan has no allowlist beyond the save-migration exceptions: a denied word anywhere else in a covered file is reported.
func TestScanDenylistReportsEveryCoveredFile(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("pkg/sim/instances.go", "// enter at Mythic+ difficulty\n")
	write("pkg/sim/shards_test.go", "name := \"Chongyun\"\n")
	write("pkg/progression/legacy_ids.go", "\"skyward-blade\": \"zenith-blade\",\n")
	write("data/items.yaml", "renamed:\n  skyward-blade: zenith-blade\nitems:\n  - name: Skyward Pride\n")
	hits, err := ScanDenylist(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, h := range hits {
		got[h.File+":"+h.Term] = true
	}
	for _, want := range []string{"pkg/sim/instances.go:mythic+", "pkg/sim/shards_test.go:chongyun", "data/items.yaml:skyward"} {
		if !got[want] {
			t.Errorf("ScanDenylist missed %s; hits %v", want, hits)
		}
	}
	if len(hits) != 3 {
		t.Errorf("ScanDenylist = %v, want exactly the 3 hits outside the save-migration exceptions", hits)
	}
}
