package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Restore reports clamped numbers through RestoreChanges too; the login notice must count them apart from migrated items.
func TestRestoreNoticeCountsNumericCorrectionsApartFromItems(t *testing.T) {
	item := progression.ItemRestoreChange{Container: "bag", Slot: "3", From: "old-sword", To: "new-sword", Count: 1}
	num := progression.ItemRestoreChange{Container: progression.RestoreChangeNumeric, Slot: "gold", From: "-5", To: "0", Count: 1}
	cases := []struct {
		changes []progression.ItemRestoreChange
		want    string
	}{
		{nil, ""},
		{[]progression.ItemRestoreChange{item, item}, "存档中有 2 件已下架或改名的物品已自动迁移"},
		{[]progression.ItemRestoreChange{num, num, num}, "存档中有 3 项超出范围的数值已修正"},
		{[]progression.ItemRestoreChange{item, num, num}, "存档中有 1 件已下架或改名的物品已自动迁移，2 项超出范围的数值已修正"},
		{[]progression.ItemRestoreChange{{Container: progression.RestoreChangeNumeric, Slot: progression.RestoreFieldGoldToVault, From: "100", To: "400", Count: 1}}, "携带金币超出上限 2000000000，超出的 300 金已存入仓库"},
	}
	for _, c := range cases {
		if got := rendered(restoreNotice(c.changes)); got != c.want {
			t.Fatalf("restoreNotice(%d changes) = %q, want %q", len(c.changes), got, c.want)
		}
	}
}

// A Join request may not wear a wardrobe outfit the character has not unlocked: CmdSetOutfit refuses it, so the join path must too.
func TestJoinAppearanceRespectsOutfitUnlocks(t *testing.T) {
	store := progression.NewMemoryStore()
	w := newSharedWorld(t, 971, store, NewLiveOpsHub())
	w.SetFillBots(false)
	locked := protocol.Appearance{HairColor: 5, EyeColor: 4, OutfitColor: 11, EyeSize: 2, BodyScale: 2, CosmeticFlags: protocol.CosmeticOutfitTransmog | protocol.CosmeticHideHelm}

	// A brand-new save only owns the default outfits.
	if err := w.AddPlayerWithAppearance(1, "Amber", 2, 0, locked); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[1]
	if p.appearance.OutfitColor == 11 || p.appearance.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0 {
		t.Fatalf("new save wears locked outfit: %+v", p.appearance)
	}
	if protocol.DefaultUnlockedOutfits&(1<<p.appearance.OutfitColor) == 0 {
		t.Fatalf("new save outfit %d is not a default outfit", p.appearance.OutfitColor)
	}
	if p.appearance.HairColor != 5 || p.appearance.EyeColor != 4 || p.appearance.CosmeticFlags&protocol.CosmeticHideHelm == 0 {
		t.Fatalf("face, hair and visibility choices must pass through: %+v", p.appearance)
	}
	if p.profile.Appearance != p.appearance {
		t.Fatalf("profile appearance %+v differs from the seated look %+v", p.profile.Appearance, p.appearance)
	}

	// Wear an unlocked outfit, then rejoin asking for one that is still locked: the saved outfit stays.
	p.profile.UnlockedOutfits |= 1 << 6
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdSetOutfit, Arg: 6})
	w.RemovePlayer(1)
	if err := w.AddPlayerWithAppearance(1, "Amber", 2, 0, locked); err != nil {
		t.Fatalf("rejoin: %v", err)
	}
	p = w.players[1]
	if p.appearance.OutfitColor != 6 || p.appearance.CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 {
		t.Fatalf("existing save must keep its saved outfit 6 with transmog, got %+v", p.appearance)
	}

	// Once outfit 11 is unlocked, the join request may pick it.
	p.profile.UnlockedOutfits |= 1 << 11
	w.RemovePlayer(1)
	if err := w.AddPlayerWithAppearance(1, "Amber", 2, 0, locked); err != nil {
		t.Fatalf("rejoin: %v", err)
	}
	p = w.players[1]
	if p.appearance.OutfitColor != 11 || p.appearance.CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 {
		t.Fatalf("unlocked outfit 11 must be kept on join, got %+v", p.appearance)
	}
	snap := w.Snapshot()
	found := false
	for _, e := range snap.Players {
		if e.PeerID == 1 {
			found = true
			if e.Appearance.OutfitColor != 11 {
				t.Fatalf("snapshot outfit = %d, want 11", e.Appearance.OutfitColor)
			}
		}
	}
	if !found {
		t.Fatal("Amber missing from the snapshot")
	}
}

func TestJoinAppearanceFallsBackWhenSavedOutfitIsLocked(t *testing.T) {
	saved := protocol.Appearance{OutfitColor: 9, CosmeticFlags: protocol.CosmeticOutfitTransmog}
	got := joinAppearance(protocol.Appearance{OutfitColor: 10, CosmeticFlags: protocol.CosmeticOutfitTransmog}, saved, protocol.DefaultUnlockedOutfits)
	if got.OutfitColor != 0 || got.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0 {
		t.Fatalf("locked request over a locked save = %+v, want outfit 0 following gear", got)
	}
	got = joinAppearance(protocol.Appearance{OutfitColor: 2, CosmeticFlags: protocol.CosmeticOutfitTransmog}, saved, protocol.DefaultUnlockedOutfits)
	if got.OutfitColor != 2 || got.CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 {
		t.Fatalf("an unlocked transmog request passes through as asked, got %+v", got)
	}
	// Without the transmog flag the world draws the equipped armor, so the creation preview color is kept as is.
	got = joinAppearance(protocol.Appearance{OutfitColor: 7}, saved, protocol.DefaultUnlockedOutfits)
	if got.OutfitColor != 7 || got.CosmeticFlags&protocol.CosmeticOutfitTransmog != 0 {
		t.Fatalf("a preview outfit without transmog = %+v, want it kept and still following gear", got)
	}
}

// Party auto-fill adds AI companions, so its notice must not claim that real players from other realms joined.
func TestPartyAutoFillNoticeNamesAICompanions(t *testing.T) {
	w, _ := newChatTestWorld(t)
	w.ApplyCommand(chatAmber, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActXRealmFill})
	notice := rendered(w.dirtyProfiles[chatAmber])
	if !strings.Contains(notice, "AI") || strings.Contains(notice, "跨服冒险者") {
		t.Fatalf("auto-fill notice = %q, want it to name AI companions", notice)
	}
}
