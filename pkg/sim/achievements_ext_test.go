package sim

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func decodedProfileUpdate(t *testing.T, w *World, p *playerState) protocol.ProfileUpdate {
	t.Helper()
	dec, err := protocol.DecodeProfile(protocol.EncodeProfile(w.buildProfileUpdate(p, "")))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	return dec
}

func achievementExtOf(t *testing.T, pu protocol.ProfileUpdate) protocol.AchievementExt {
	t.Helper()
	raw, ok := protocol.ExtGet(pu.Ext, protocol.ExtTagAchievements)
	if !ok {
		t.Fatal("ProfileUpdate has no ExtTagAchievements field")
	}
	ext, err := protocol.DecodeAchievementExt(raw)
	if err != nil {
		t.Fatalf("DecodeAchievementExt: %v", err)
	}
	return ext
}

func achCmd(arg uint8) protocol.Command {
	return protocol.Command{Kind: protocol.CmdAchievementAction, Arg: arg}
}

// TestExtendedAchievementsTrackClaimAndGrantCosmeticsOnTheServer covers an achievement past the fixed 24-slot view end to end: the server counts progress from persisted state, refuses an early claim, completes it, pays gold plus the outfit or title on claim, and replicates progress and masks through the ExtTagAchievements field.
func TestExtendedAchievementsTrackClaimAndGrantCosmeticsOnTheServer(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 981)
	const duelIdx, arenaIdx = 36, 34
	duel := progression.AchievementCatalog[duelIdx]
	if duel.ID != "duel-5" || duel.RewardOutfit == 0 {
		t.Fatalf("catalog[%d] = %+v, want the duel-5 outfit achievement", duelIdx, duel)
	}

	p.profile.Realm.DuelWins = 4
	w.ApplyCommand(p.peerID, achCmd(protocol.AchActClaimBase+duelIdx))
	if notice := w.dirtyProfiles[p.peerID]; !strings.Contains(notice, "尚未达成") {
		t.Fatalf("early claim notice %q", notice)
	}
	ext := achievementExtOf(t, decodedProfileUpdate(t, w, p))
	if ext.Progress[duelIdx] != 4 || ext.Completed&(1<<duelIdx) != 0 {
		t.Fatalf("4 duel wins: progress %d completed=%v", ext.Progress[duelIdx], ext.Completed&(1<<duelIdx) != 0)
	}

	p.profile.Realm.DuelWins = 5
	gold := p.profile.Gold
	outfitBit := uint16(1) << (duel.RewardOutfit - 1)
	if p.profile.UnlockedOutfits&outfitBit != 0 {
		t.Fatal("reward outfit already unlocked on a fresh character")
	}
	w.ApplyCommand(p.peerID, achCmd(protocol.AchActClaimBase+duelIdx))
	if p.profile.Gold != gold+duel.RewardGold || p.profile.UnlockedOutfits&outfitBit == 0 {
		t.Fatalf("claim: gold %d->%d outfits %#x", gold, p.profile.Gold, p.profile.UnlockedOutfits)
	}
	if notice := w.dirtyProfiles[p.peerID]; !strings.Contains(notice, duel.RewardOutfitName) {
		t.Fatalf("claim notice %q does not name the outfit", notice)
	}
	ext = achievementExtOf(t, decodedProfileUpdate(t, w, p))
	if ext.Completed&(1<<duelIdx) == 0 || ext.Claimed&(1<<duelIdx) == 0 {
		t.Fatalf("ext masks after claim: completed %#x claimed %#x", ext.Completed, ext.Claimed)
	}
	w.ApplyCommand(p.peerID, achCmd(protocol.AchActClaimBase+duelIdx))
	if p.profile.Gold != gold+duel.RewardGold {
		t.Fatal("a claimed achievement paid twice")
	}

	// A title from the new range is unlocked by completion and equipped through the extended equip range.
	arena := progression.AchievementCatalog[arenaIdx]
	p.profile.Realm.ArenaRating = uint16(arena.Target)
	w.ApplyCommand(p.peerID, achCmd(protocol.AchActClaimBase+arenaIdx))
	w.ApplyCommand(p.peerID, achCmd(protocol.AchActEquipTitleBase+arena.UnlockTitleID))
	if p.profile.Achievements.ActiveTitle != arena.UnlockTitleID {
		t.Fatalf("title %d not equipped (active %d, notice %q)", arena.UnlockTitleID, p.profile.Achievements.ActiveTitle, w.dirtyProfiles[p.peerID])
	}
	pu := decodedProfileUpdate(t, w, p)
	if pu.Achievements == nil || pu.Achievements.ActiveTitle != arena.UnlockTitleID || pu.Achievements.CompletedMask>>protocol.MaxAchievements != 0 {
		t.Fatalf("fixed view after the claims: %+v", pu.Achievements)
	}
}

// TestFestivalClaimsUseTheInjectedServerClock checks that festival commands read the world clock: a check-in on the last hour of 冬幕雪祭 pays, the festival quest it readied lapses once the clock passes the window end, and the profile update reports the new window.
func TestFestivalClaimsUseTheInjectedServerClock(t *testing.T) {
	w, p := newCollectorWorld(t, progression.NewMemoryStore(), 982)
	end := time.Date(2031, 3, 1, 0, 0, 0, 0, time.UTC)
	now := end.Add(-time.Hour)
	w.SetClock(func() time.Time { return now })

	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestCheckIn})
	if p.profile.Events.CheckInDays != 1 || p.profile.Events.CheckInDate != "2031-02-28" || p.profile.Events.FestivalID != 2 {
		t.Fatalf("check-in on the injected clock: %+v", p.profile.Events)
	}
	raw, ok := protocol.ExtGet(decodedProfileUpdate(t, w, p).Ext, protocol.ExtTagEventWindow)
	if !ok {
		t.Fatal("ProfileUpdate has no ExtTagEventWindow field")
	}
	win, err := protocol.DecodeEventWindow(raw)
	if err != nil || !win.Active || win.Festival != 2 || win.End != end.Unix() || win.ServerNow != now.Unix() {
		t.Fatalf("event window before the end = %+v err=%v", win, err)
	}

	now = end
	tokens := p.profile.Events.FestivalTokens
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdEventAction, Arg: protocol.EventActFestQuestClaimBase})
	if p.profile.Events.FestivalTokens != tokens || p.profile.Events.FestQuestClaimedMask != 0 {
		t.Fatalf("festival quest of the closed window paid: tokens %d->%d mask %#x", tokens, p.profile.Events.FestivalTokens, p.profile.Events.FestQuestClaimedMask)
	}
	pu := decodedProfileUpdate(t, w, p)
	raw, _ = protocol.ExtGet(pu.Ext, protocol.ExtTagEventWindow)
	if win, err = protocol.DecodeEventWindow(raw); err != nil || win.Festival != 1 || win.Start != end.Unix() {
		t.Fatalf("event window after the end = %+v err=%v", win, err)
	}
	if pu.Events == nil || pu.Events.FestivalID != 1 || pu.Events.CheckInDays != 0 {
		t.Fatalf("event view after the end: %+v", pu.Events)
	}
}
