package progression

import (
	"fmt"

	"github.com/nsgo-dev/game/pkg/inventory"
)

// ItemRestoreChange records one saved stack that Profile.Restore migrated because the current item catalog no longer defines its ID.
type ItemRestoreChange struct {
	// Container is "bag", "bank" or "equipment".
	Container string
	// Slot is the decimal slot index for bag/bank, or the equipment slot name.
	Slot string
	// From is the item ID the save held.
	From string
	// To is the item ID the stack became, or empty when it was dropped.
	To string
	// Count is the saved stack size (always 1 for equipment).
	Count int
}

// Dropped reports whether the stack was removed rather than renamed.
func (c ItemRestoreChange) Dropped() bool { return c.To == "" }

// contentMigration returns the rename and retire maps used to restore a save against cat. It starts from the catalog's declared renames and retirements and additionally retires every saved ID that, after renames, the catalog does not define, so an item deleted from data/items.yaml without a retirement entry is dropped instead of making the whole profile unloadable. Empty IDs are left alone so the strict validation still rejects them as corrupt.
func contentMigration(cat *inventory.Catalog, saved []string) (map[string]string, map[string]struct{}) {
	renamed := cat.Renamed()
	retired := make(map[string]struct{})
	for _, r := range cat.Retired() {
		if r.Replacement == "" {
			retired[r.ID] = struct{}{}
		}
	}
	for _, id := range saved {
		if id == "" {
			continue
		}
		target := id
		if to, ok := renamed[id]; ok {
			target = to
		}
		if _, drop := retired[target]; drop {
			continue
		}
		if !cat.Has(target) {
			retired[target] = struct{}{}
		}
	}
	return renamed, retired
}

// restoreContainerContent restores st into c, renaming or dropping item IDs the catalog no longer defines. Structural corruption (bad slot index, duplicate slot, invalid count or stack data) still fails and leaves c unchanged.
func restoreContainerContent(c *inventory.Container, st inventory.ContainerState) (inventory.RestoreReport, error) {
	ids := make([]string, 0, len(st.Slots))
	for _, s := range st.Slots {
		// RestoreMigrated silently skips stacks with a non-positive count (its split loop never runs) where the strict Restore reports ErrInvalidCount; keep rejecting them as corruption. Remove once https://github.com/nsgo-dev/nsgo-game/issues/3900 is fixed.
		if s.Count < 1 {
			return inventory.RestoreReport{}, fmt.Errorf("%w: %d %q in slot %d", inventory.ErrInvalidCount, s.Count, s.Item, s.Slot)
		}
		ids = append(ids, s.Item)
	}
	renamed, retired := contentMigration(c.Catalog(), ids)
	return c.RestoreMigrated(st, renamed, retired)
}

// restoreEquipmentContent is restoreContainerContent for the paperdoll.
func restoreEquipmentContent(e *inventory.Equipment, st inventory.EquipmentState) (inventory.RestoreReport, error) {
	ids := make([]string, 0, len(st.Slots))
	for _, s := range st.Slots {
		ids = append(ids, s.Item)
	}
	renamed, retired := contentMigration(e.Catalog(), ids)
	return e.RestoreMigrated(st, renamed, retired)
}

func appendRestoreChanges(dst []ItemRestoreChange, container string, report inventory.RestoreReport) []ItemRestoreChange {
	for _, ch := range report.Changes {
		count := ch.Count
		if count < 1 {
			count = 1
		}
		dst = append(dst, ItemRestoreChange{Container: container, Slot: ch.Slot, From: ch.From, To: ch.To, Count: count})
	}
	return dst
}

// clearEmptyBound resets soulbound flags for slots that are empty after a restore, so a flag left over from a dropped stack cannot bind the next item placed there.
func clearEmptyBound(c *inventory.Container, bound []bool) {
	n := min(len(bound), c.Len())
	for i := range n {
		if bound[i] && c.Slot(i).Empty() {
			bound[i] = false
		}
	}
}
