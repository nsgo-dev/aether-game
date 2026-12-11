package progression_test

import (
	"encoding/json"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/game/pkg/inventory"
)

func newRestoreProfile(t *testing.T) (*data.Bundle, *progression.Profile) {
	t.Helper()
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "Archivist", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	return bundle, p
}

func TestRestoreDropsItemsRemovedFromCatalog(t *testing.T) {
	bundle, p := newRestoreProfile(t)
	if _, err := p.Bag.Add("health-potion", 3); err != nil {
		t.Fatalf("add potion: %v", err)
	}
	if _, err := p.Bank.Add("aether-shard", 5); err != nil {
		t.Fatalf("bank add: %v", err)
	}
	p.Gold = 777
	snap := p.Snapshot()

	// Simulate items that a later data/items.yaml release deleted without a retirement entry.
	free := func(c inventory.ContainerState) int {
		used := map[int]bool{}
		for _, s := range c.Slots {
			used[s.Slot] = true
		}
		for i := 0; ; i++ {
			if !used[i] {
				return i
			}
		}
	}
	bagGhost := free(snap.Bag)
	snap.Bag.Slots = append(snap.Bag.Slots, inventory.SlotState{Slot: bagGhost, Item: "retired-sunset-blade", Count: 1})
	snap.BagBound[bagGhost] = true
	bankGhost := free(snap.Bank)
	snap.Bank.Slots = append(snap.Bank.Slots, inventory.SlotState{Slot: bankGhost, Item: "retired-moon-gem", Count: 2})
	snap.Equipment.Slots = append([]inventory.EquippedState(nil), snap.Equipment.Slots...)
	ghostEquipSlot := "neck"
	replaced := false
	for i := range snap.Equipment.Slots {
		if snap.Equipment.Slots[i].Slot == ghostEquipSlot {
			snap.Equipment.Slots[i] = inventory.EquippedState{Slot: ghostEquipSlot, Item: "retired-amulet"}
			replaced = true
		}
	}
	if !replaced {
		snap.Equipment.Slots = append(snap.Equipment.Slots, inventory.EquippedState{Slot: ghostEquipSlot, Item: "retired-amulet"})
	}

	// Round-trip through JSON like the SQL store does.
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var loaded progression.ProfileSnapshot
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	restored, err := progression.NewProfile(bundle, "Archivist", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if err := restored.Restore(loaded); err != nil {
		t.Fatalf("Restore with retired items must succeed, got %v", err)
	}
	if restored.Gold != 777 || restored.Bag.Count("health-potion") < 3 || restored.Bank.Count("aether-shard") != 5 {
		t.Fatalf("known progress lost: gold=%d potions=%d shards=%d", restored.Gold, restored.Bag.Count("health-potion"), restored.Bank.Count("aether-shard"))
	}
	if !restored.Bag.Slot(bagGhost).Empty() || !restored.Bank.Slot(bankGhost).Empty() {
		t.Fatal("unknown items must be dropped from bag and bank")
	}
	if restored.BagBound[bagGhost] {
		t.Fatal("soulbound flag of a dropped stack must be cleared")
	}
	if eq := restored.Snapshot().EquippedIDs(); eq[4] != "" {
		t.Fatalf("unknown equipped item must be dropped, neck=%q", eq[4])
	}
	got := map[string]progression.ItemRestoreChange{}
	for _, ch := range restored.RestoreChanges {
		got[ch.From] = ch
	}
	if len(restored.RestoreChanges) != 3 {
		t.Fatalf("RestoreChanges = %+v, want 3 dropped entries", restored.RestoreChanges)
	}
	for id, container := range map[string]string{"retired-sunset-blade": "bag", "retired-moon-gem": "bank", "retired-amulet": "equipment"} {
		ch, ok := got[id]
		if !ok || ch.Container != container || !ch.Dropped() {
			t.Fatalf("missing/incorrect change for %s: %+v", id, ch)
		}
	}
	if got["retired-moon-gem"].Count != 2 {
		t.Fatalf("bank change count = %d, want 2", got["retired-moon-gem"].Count)
	}

	// A clean save reports no changes.
	clean, _ := progression.NewProfile(bundle, "Archivist", 0)
	if err := clean.Restore(p.Snapshot()); err != nil {
		t.Fatalf("clean Restore: %v", err)
	}
	if len(clean.RestoreChanges) != 0 {
		t.Fatalf("clean save produced RestoreChanges %+v", clean.RestoreChanges)
	}
}

func TestRestoreStillRejectsCorruptSnapshots(t *testing.T) {
	bundle, p := newRestoreProfile(t)
	base := p.Snapshot()
	cases := map[string]func(s *progression.ProfileSnapshot){
		"slot out of range": func(s *progression.ProfileSnapshot) {
			s.Bag.Slots = append(s.Bag.Slots, inventory.SlotState{Slot: progression.BagSize + 3, Item: "health-potion", Count: 1})
		},
		"duplicate slot": func(s *progression.ProfileSnapshot) {
			s.Bag.Slots = []inventory.SlotState{{Slot: 40, Item: "health-potion", Count: 1}, {Slot: 40, Item: "mana-potion", Count: 1}}
		},
		"invalid count": func(s *progression.ProfileSnapshot) {
			s.Bag.Slots = []inventory.SlotState{{Slot: 40, Item: "health-potion", Count: 0}}
		},
		"empty item id": func(s *progression.ProfileSnapshot) {
			s.Bank.Slots = []inventory.SlotState{{Slot: 1, Item: "", Count: 1}}
		},
		"unknown equipment slot": func(s *progression.ProfileSnapshot) {
			s.Equipment.Slots = append(s.Equipment.Slots, inventory.EquippedState{Slot: "tail", Item: "health-potion"})
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			snap := base
			snap.Bag.Slots = append([]inventory.SlotState(nil), base.Bag.Slots...)
			snap.Bank.Slots = append([]inventory.SlotState(nil), base.Bank.Slots...)
			snap.Equipment.Slots = append([]inventory.EquippedState(nil), base.Equipment.Slots...)
			mutate(&snap)
			fresh, err := progression.NewProfile(bundle, "Archivist", 0)
			if err != nil {
				t.Fatalf("NewProfile: %v", err)
			}
			if err := fresh.Restore(snap); err == nil {
				t.Fatal("corrupt snapshot must still fail Restore")
			}
		})
	}
}

// The schema is at v5 since the tutorial, LastZone and the split gathering professions landed; older saves migrate forward and newer ones are refused.
func TestSnapshotVersionV3MigratesToCurrent(t *testing.T) {
	_, p := newRestoreProfile(t)
	if progression.SnapshotVersion != 5 {
		t.Fatalf("SnapshotVersion = %d, want 5", progression.SnapshotVersion)
	}
	snap := p.Snapshot()
	if snap.Version != 5 {
		t.Fatalf("new snapshots must be written as v5, got %d", snap.Version)
	}
	v3 := snap
	v3.Version = 3
	mig, err := progression.MigrateSnapshot(v3)
	if err != nil {
		t.Fatalf("MigrateSnapshot(v3): %v", err)
	}
	if mig.Version != 5 {
		t.Fatalf("v3 migrated to %d, want 5", mig.Version)
	}
	v6 := snap
	v6.Version = 6
	if _, err := progression.MigrateSnapshot(v6); err == nil {
		t.Fatal("a v6 save from a newer binary must be rejected")
	}
}
