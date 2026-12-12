package sim

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// The profile update's extension block is shared by four feature groups and the encoder drops the fields past protocol.MaxExtBytes, so the small state fields (quests, achievements, tutorial, professions, combat stats, death state) must come before the large paged social lists, and all of them must survive an encode and decode.
func TestProfileUpdateExtPutsPagedSocialFieldsLast(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	w.markProfileDirty(p.peerID, "")
	upd, ok := w.DrainProfileUpdates()[p.peerID]
	if !ok {
		t.Fatal("no profile update was drained")
	}
	tags := make([]uint8, len(upd.Ext))
	for i, f := range upd.Ext {
		tags[i] = f.Tag
	}
	small := []uint8{protocol.ExtTagAchievements, protocol.ExtTagTutorial, protocol.ExtTagProfessions, protocol.ExtTagCombatStats, protocol.ExtTagDeathState}
	paged := []uint8{protocol.ExtTagLeaderboardPage, protocol.ExtTagFriendPage}
	firstPaged := len(tags)
	for _, tag := range paged {
		i := slices.Index(tags, tag)
		if i < 0 {
			t.Fatalf("paged social field 0x%02x missing from %x", tag, tags)
		}
		firstPaged = min(firstPaged, i)
	}
	for _, tag := range small {
		i := slices.Index(tags, tag)
		if i < 0 {
			t.Fatalf("state field 0x%02x missing from %x", tag, tags)
		}
		if i > firstPaged {
			t.Fatalf("state field 0x%02x comes after a paged social field: %x", tag, tags)
		}
	}
	got, err := protocol.DecodeProfile(protocol.EncodeProfileAppend(nil, upd))
	if err != nil {
		t.Fatalf("DecodeProfile: %v", err)
	}
	for _, tag := range append(small, paged...) {
		if _, ok := protocol.ExtGet(got.Ext, tag); !ok {
			t.Fatalf("field 0x%02x lost on the wire", tag)
		}
	}
}
