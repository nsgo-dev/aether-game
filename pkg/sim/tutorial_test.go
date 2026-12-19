package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// tutorialDriver sends input frames for one player with fresh sequence numbers and checks its tutorial step.
type tutorialDriver struct {
	t   *testing.T
	w   *World
	p   *playerState
	seq uint32
}

func (d *tutorialDriver) input(in protocol.Input) {
	d.seq++
	in.Seq = d.seq
	d.w.ApplyInput(d.p.peerID, in)
	d.w.Step()
}

func (d *tutorialDriver) step() uint8 { return d.p.profile.Tutorial.Step }

// expectStep fails unless the profile's tutorial is at step and the latest ProfileUpdate shows the same step to the client.
func (d *tutorialDriver) expectStep(step uint8, why string) {
	d.t.Helper()
	if got := d.step(); got != step {
		d.t.Fatalf("%s: tutorial at step %d, want %d", why, got, step)
	}
	d.w.markProfileDirty(d.p.peerID, "")
	upd := d.w.DrainProfileUpdates()[d.p.peerID]
	payload, ok := protocol.ExtGet(upd.Ext, protocol.ExtTagTutorial)
	if !ok {
		d.t.Fatalf("%s: ProfileUpdate carries no tutorial state", why)
	}
	v, ok := protocol.DecodeTutorial(payload)
	if !ok || v.Step != step {
		d.t.Fatalf("%s: client sees tutorial %+v, want step %d", why, v, step)
	}
}

// acceptableQuest returns a quest index p can accept now that is not idx skip.
func acceptableQuest(t *testing.T, w *World, p *playerState, skip int) int {
	t.Helper()
	for i, q := range w.bundle.Quests.Quests {
		if i == skip || i >= protocol.MaxQuests {
			continue
		}
		if p.profile.QuestStateOf(q.ID) != protocol.QuestStateActive && p.profile.Quests.CanStart(q.ID) {
			return i
		}
	}
	t.Fatal("no acceptable quest")
	return -1
}

func TestTutorialAdvancesOnlyOnObservedActionsInOrder(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	d := &tutorialDriver{t: t, w: w, p: p}
	d.expectStep(protocol.TutorialStepMove, "a new character")

	// Time alone, out-of-order actions and a teleport never advance it.
	for range w.secToTicks(5) {
		d.input(protocol.Input{Yaw: 2.5})
	}
	d.input(protocol.Input{CastSlot: 1})
	w.TeleportPlayerForTest(p.peerID, 10, -10)
	w.Step()
	w.Step()
	d.expectStep(protocol.TutorialStepMove, "idle time, a camera turn, a cast and a teleport")

	// Walking a few meters completes the movement step.
	for range w.secToTicks(6) {
		if d.step() != protocol.TutorialStepMove {
			break
		}
		d.input(protocol.Input{MoveX: 1, Yaw: 2.5})
	}
	d.expectStep(protocol.TutorialStepCamera, "after walking")

	// Turning the camera completes the camera step.
	for i := range w.secToTicks(3) {
		if d.step() != protocol.TutorialStepCamera {
			break
		}
		d.input(protocol.Input{Yaw: 2.5 + float32(i)*0.1})
	}
	d.expectStep(protocol.TutorialStepBasicAttack, "after turning the camera")

	// A skill other than the normal attack does not count for the attack step; the normal attack does.
	m := wildMobByCamp(t, w, "mob-mage-w1")
	w.TeleportPlayerForTest(p.peerID, m.x+1.5, m.z)
	w.Step()
	w.noteTutorialAbility(p, 2)
	d.expectStep(protocol.TutorialStepBasicAttack, "a skill cast during the attack step")
	for range w.secToTicks(4) {
		if d.step() != protocol.TutorialStepBasicAttack {
			break
		}
		_ = p.sheet.SetBase("health", p.maxHealth)
		d.input(protocol.Input{CastSlot: 1, TargetID: m.entityID})
	}
	d.expectStep(protocol.TutorialStepSkill, "after a normal attack")

	for i := range w.secToTicks(8) {
		if d.step() != protocol.TutorialStepSkill {
			break
		}
		_ = p.sheet.SetBase("health", p.maxHealth)
		_ = p.sheet.SetBase("mana", p.maxMana)
		d.input(protocol.Input{CastSlot: uint8(2 + i%4), TargetID: m.entityID})
	}
	d.expectStep(protocol.TutorialStepLoot, "after casting a skill")

	// Back in town: picking up with nothing in reach does not count; picking up a real drop does.
	w.TeleportPlayerForTest(p.peerID, 0, -6)
	w.Step()
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	d.expectStep(protocol.TutorialStepLoot, "a pickup with nothing in reach")
	w.SpawnLootDrop(p.x+0.5, p.z, "iron-ore", 2, 0, p.peerID)
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	d.expectStep(protocol.TutorialStepEquip, "after looting")

	// Equipping a real item completes the equip step.
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: 47})
	d.expectStep(protocol.TutorialStepEquip, "a failed equip")
	if _, err := p.profile.Bag.Add("windsong-signet", 1); err != nil {
		t.Fatalf("Bag.Add: %v", err)
	}
	slot := -1
	for i := range p.profile.Bag.Len() {
		if p.profile.Bag.Slot(i).Item == "windsong-signet" {
			slot = i
		}
	}
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: uint8(slot)})
	d.expectStep(protocol.TutorialStepQuestFromNPC, "after equipping")

	// An accept away from every town NPC is refused by the server (quests are accepted only at their giver) and does not count; accepting one next to its giver finishes the tutorial.
	w.TeleportPlayerForTest(p.peerID, 60, 60)
	w.Step()
	quest := acceptableQuest(t, w, p, -1)
	questID := w.bundle.Quests.Quests[quest].ID
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, quest))
	if p.profile.QuestStateOf(questID) == protocol.QuestStateActive {
		t.Fatal("a quest was accepted far from its giver")
	}
	d.expectStep(protocol.TutorialStepQuestFromNPC, "a quest accept refused far from any NPC")
	standByNPC(t, w, p, data.MetaForQuest(questID).GiverNPC)
	w.Step()
	w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, quest))
	if p.profile.QuestStateOf(questID) != protocol.QuestStateActive {
		t.Fatalf("the quest was not accepted next to its giver (notice %q)", w.dirtyProfiles[p.peerID])
	}
	if !p.profile.Tutorial.Done || p.profile.Tutorial.Active() {
		t.Fatalf("tutorial must be finished, got %+v", p.profile.Tutorial)
	}
	d.expectStep(protocol.TutorialStepCount, "after the NPC quest")
}

func TestTutorialResumesAfterRelogAndNeverReturnsOnceSkipped(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 1)
	p := ps[0]
	d := &tutorialDriver{t: t, w: w, p: p}
	for range w.secToTicks(6) {
		if d.step() != protocol.TutorialStepMove {
			break
		}
		d.input(protocol.Input{MoveZ: -1})
	}
	d.expectStep(protocol.TutorialStepCamera, "after walking")

	relog := func() {
		t.Helper()
		w.RemovePlayer(p.peerID)
		if err := w.AddPlayer(p.peerID, p.name, p.classIdx); err != nil {
			t.Fatalf("re-seat: %v", err)
		}
		p = w.players[p.peerID]
		d.p = p
	}
	relog()
	d.expectStep(protocol.TutorialStepCamera, "after a relog")

	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdProfessionAction, Arg: protocol.ProfActTutorialSkip})
	if !p.profile.Tutorial.Skipped || p.profile.Tutorial.Active() {
		t.Fatalf("skip must end the tutorial, got %+v", p.profile.Tutorial)
	}
	upd := w.DrainProfileUpdates()[p.peerID]
	payload, _ := protocol.ExtGet(upd.Ext, protocol.ExtTagTutorial)
	if v, ok := protocol.DecodeTutorial(payload); !ok || v.Active() || v.Flags&protocol.TutorialFlagSkipped == 0 {
		t.Fatalf("client must see a skipped tutorial, got %+v %v", v, ok)
	}
	relog()
	for i := range w.secToTicks(3) {
		d.input(protocol.Input{MoveX: 1, Yaw: float32(i) * 0.2})
	}
	if p.profile.Tutorial.Active() || !p.profile.Tutorial.Skipped {
		t.Fatalf("a skipped tutorial must never come back, got %+v", p.profile.Tutorial)
	}
}

// TestTutorialLootStepKillAlwaysLeavesAPickup covers the loot step's guarantee: any overworld kill credited to a player at that step, even a pack follower's (which never rolls loot), leaves a ground drop owned by that player next to the corpse, and picking it up completes the step. Players past or before the step get no extra drop.
func TestTutorialLootStepKillAlwaysLeavesAPickup(t *testing.T) {
	w, ps := newOpenWorldTestWorld(t, 2)
	p, other := ps[0], ps[1]
	var follower *wildMobState
	for _, m := range w.wildMobs {
		if m.packFollower && !isWorldBossCamp(m.camp) {
			follower = m
			break
		}
	}
	if follower == nil {
		t.Fatal("no pack follower in the open world")
	}
	kill := func(m *wildMobState, who *playerState) {
		t.Helper()
		who.x, who.z = m.x+2, m.z+2
		m.threat = map[netplay.PeerID]float64{who.peerID: 10}
		m.lastAttacker = who.peerID
		w.awardWildMobKill(m)
	}
	ownedDrops := func(who *playerState) []worldLootDrop {
		var out []worldLootDrop
		for _, d := range w.lootDrops {
			if d.ownerPeer == who.peerID {
				out = append(out, d)
			}
		}
		return out
	}

	// A player still at the move step gets nothing from a follower kill.
	if other.profile.Tutorial.Step != protocol.TutorialStepMove {
		t.Fatalf("a new character starts at step %d", other.profile.Tutorial.Step)
	}
	kill(follower, other)
	if got := ownedDrops(other); len(got) != 0 {
		t.Fatalf("a follower kill before the loot step dropped %+v", got)
	}

	// At the loot step the same kill leaves one pickup next to the corpse.
	p.profile.Tutorial = progression.TutorialState{Step: protocol.TutorialStepLoot}
	kill(follower, p)
	got := ownedDrops(p)
	if len(got) != 1 {
		t.Fatalf("a follower kill at the loot step left %d drops for the player, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.itemID != tutorialLootItem || d.count != 1 || d.gold < tutorialLootMinGold {
		t.Fatalf("tutorial drop is %+v, want one %s and at least %d gold", d, tutorialLootItem, tutorialLootMinGold)
	}
	if dist := math.Hypot(float64(d.x-follower.x), float64(d.z-follower.z)); dist > lootPickupRange/2 {
		t.Fatalf("tutorial drop lies %.1f m from the corpse", dist)
	}
	found := false
	for _, s := range w.snapshotLootDropsInto(nil) {
		found = found || s.DropID == d.dropID
	}
	if !found {
		t.Fatal("the tutorial drop is not in the room snapshot")
	}
	potions := p.profile.Bag.Count(tutorialLootItem)
	p.x, p.z = d.x, d.z
	w.ApplyCommand(p.peerID, protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	if p.profile.Tutorial.Step != protocol.TutorialStepEquip {
		t.Fatalf("picking up the tutorial drop left the tutorial at step %d", p.profile.Tutorial.Step)
	}
	if p.profile.Bag.Count(tutorialLootItem) != potions+1 {
		t.Fatalf("pickup did not deliver the %s", tutorialLootItem)
	}

	// Past the loot step, follower kills are back to paying no loot.
	kill(follower, p)
	if got := ownedDrops(p); len(got) != 0 {
		t.Fatalf("a follower kill after the loot step dropped %+v", got)
	}
}

func TestExistingCharactersSkipTheTutorialOnMigration(t *testing.T) {
	w, _ := newOpenWorldTestWorld(t, 0)
	p, err := progression.NewProfile(w.bundle, "老玩家", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	snap := p.Snapshot()
	snap.Version = 4
	snap.Level = 12
	snap.Tutorial = progression.TutorialState{}
	migrated, err := progression.MigrateSnapshot(snap)
	if err != nil {
		t.Fatalf("MigrateSnapshot: %v", err)
	}
	if !migrated.Tutorial.Done || migrated.Tutorial.Active() {
		t.Fatalf("a v4 Lv.12 character must not get the tutorial, got %+v", migrated.Tutorial)
	}
}
