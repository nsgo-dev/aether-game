package data

import (
	"strings"
	"testing"
)

func TestWordFilterLoadsZhAndEnEntries(t *testing.T) {
	f, err := LoadWordFilter()
	if err != nil {
		t.Fatalf("LoadWordFilter: %v", err)
	}
	if len(f.zh) == 0 || len(f.en) == 0 {
		t.Fatalf("filter needs zh and en entries, got %d zh and %d en", len(f.zh), len(f.en))
	}
	if Filter() != f {
		t.Fatal("Filter must return the loaded filter")
	}
}

func TestWordFilterMasksChat(t *testing.T) {
	f := Filter()
	cases := []struct{ in, want string }{
		{"你是傻逼吗", "你是**吗"},
		{"what the fuck", "what the ****"},
		{"FUCKING hell", "****ING hell"},
		{"ｆｕｃｋ", "****"},
		{"Scunthorpe is a town", "Scunthorpe is a town"},
		{"shiitake mushrooms", "shiitake mushrooms"},
		{"good game", "good game"},
	}
	for _, c := range cases {
		got, hit := f.Mask(c.in)
		if got != c.want {
			t.Errorf("Mask(%q) = %q, want %q", c.in, got, c.want)
		}
		if hit != (got != c.in) || f.Contains(c.in) != hit {
			t.Errorf("Mask(%q) hit=%v Contains=%v, want both %v", c.in, hit, f.Contains(c.in), got != c.in)
		}
	}
}

func TestWordFilterNameProfanityFoldsConfusables(t *testing.T) {
	f := Filter()
	for _, name := range []string{"xXfuckXx", "FuCk", "Fu" + string(rune(0x0441)) + "k", "大傻逼王", "sh1t", "f u c k", "Big_Shit", "大傻 逼", "fu" + string(rune(0x200B)) + "ck"} {
		if !f.NameHasProfanity(name) {
			t.Errorf("NameHasProfanity(%q) = false, want true", name)
		}
	}
	// A listed word that only appears across a word break, not at a word start, is a false positive ("night watch" folds to "nightwatch").
	for _, name := range []string{"Aster", "星澜客", "Glasgow", "Night Watch", "Night_Watch"} {
		if f.NameHasProfanity(name) {
			t.Errorf("NameHasProfanity(%q) = true, want false", name)
		}
	}
}

func TestWordFilterReservedNames(t *testing.T) {
	f := Filter()
	for _, name := range []string{"GM", "g m", "Ｇ・Ｍ", "GM_Lily", "Admin", "ADMlN", "administrator", "系统", "管理员小王", "艾琳娜", "星谕使者·艾琳娜", "System"} {
		if !f.Reserved(name) {
			t.Errorf("Reserved(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"Aster", "Gemma", "Admiral", "星澜客"} {
		if f.Reserved(name) {
			t.Errorf("Reserved(%q) = true, want false", name)
		}
	}
	// npc.yarn speakers are reserved without being listed in filter.yaml.
	speakers := npcSpeakerNames()
	if len(speakers) == 0 {
		t.Fatal("npc.yarn must provide speaker names")
	}
	for _, s := range speakers {
		if !f.Reserved(s) {
			t.Errorf("npc.yarn speaker %q must be reserved", s)
		}
	}
}

func TestWordFilterSkeletonMakesLookAlikesEqual(t *testing.T) {
	f := Filter()
	groups := [][]string{
		{"Alice", "ALICE", "AIice", "A1ice", "Ａｌｉｃｅ", "Al ice"},
		{"Bob", "B0b", "BOB"},
		{"Ramen", "Rarnen"},
		{"Willow", "VVillow"},
		{"Cyra", string(rune(0x0421)) + "yra"},
	}
	for _, g := range groups {
		want := f.Skeleton(g[0])
		for _, n := range g[1:] {
			if got := f.Skeleton(n); got != want {
				t.Errorf("Skeleton(%q) = %q, want %q like %q", n, got, want, g[0])
			}
		}
	}
	if f.Skeleton("Aster") == f.Skeleton("Ester") {
		t.Fatal("different names must keep different skeletons")
	}
	if strings.ContainsAny(f.Skeleton("Al ice"), " ·") {
		t.Fatal("separators must be dropped from skeletons")
	}
}
