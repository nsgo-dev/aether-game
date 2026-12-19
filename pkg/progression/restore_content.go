package progression

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo-game/pkg/inventory"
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

// MaxProfileLevel bounds a restored character level. Normal play never gets near it; it only stops a corrupted or hand-edited save from carrying a level that overflows the uint16 protocol fields or grants an absurd talent budget.
const MaxProfileLevel = 999

// RestoreFieldGoldToVault is the ItemRestoreChange.Slot of a numeric change that moved carried gold above MaxGold into the Warehouse Vault (From and To are the vault balance before and after).
const RestoreFieldGoldToVault = "goldToVault"

// RestoreChangeNumeric is the ItemRestoreChange.Container of a numeric field Restore clamped into its valid range (Slot names the field, From and To the saved and restored values).
const RestoreChangeNumeric = "numeric"

func numericRestoreChange(field string, from, to int) ItemRestoreChange {
	return ItemRestoreChange{Container: RestoreChangeNumeric, Slot: field, From: strconv.Itoa(from), To: strconv.Itoa(to), Count: 1}
}

// clampRestoredWallet bounds the restored Crystals, Valor, Honor and Festival Tokens balances to [0, CurrencyCap] and reports every correction. It runs after Restore copied the Economy and Events states.
func (p *Profile) clampRestoredWallet() []ItemRestoreChange {
	var out []ItemRestoreChange
	for _, c := range []struct {
		cur   Currency
		field string
	}{{CurrencyCrystals, "crystals"}, {CurrencyValor, "valor"}, {CurrencyHonor, "honor"}, {CurrencyFestivalTokens, "festivalTokens"}} {
		b := p.balance(c.cur)
		if v := clampCurrency(c.cur, *b); v != *b {
			out = append(out, numericRestoreChange(c.field, *b, v))
			*b = v
		}
	}
	return out
}

// clampRestoredNumbers bounds the numeric fields Restore copied from a save (Gold, BankGold, Level, XP, skill ranks, slot enhancement, talents) to the ranges normal play can produce and reports every correction. savedLevel is the level as stored in the save, before Restore clamped p.Level.
func (p *Profile) clampRestoredNumbers(savedLevel int) []ItemRestoreChange {
	var out []ItemRestoreChange
	if g := clampGold(p.BankGold); g != p.BankGold {
		out = append(out, numericRestoreChange("bankGold", p.BankGold, g))
		p.BankGold = g
	}
	if p.Gold > MaxGold {
		// Carried gold above the cap (a save written before every credit was capped) moves into the Warehouse Vault as far as it has room, instead of being deleted; only what fits nowhere is cut.
		if moved := min(p.Gold-MaxGold, MaxGold-p.BankGold); moved > 0 {
			out = append(out, numericRestoreChange(RestoreFieldGoldToVault, p.BankGold, p.BankGold+moved))
			p.BankGold += moved
		}
	}
	if g := clampGold(p.Gold); g != p.Gold {
		out = append(out, numericRestoreChange("gold", p.Gold, g))
		p.Gold = g
	}
	if savedLevel != p.Level {
		out = append(out, numericRestoreChange("level", savedLevel, p.Level))
	}
	if p.XP < 0 {
		out = append(out, numericRestoreChange("xp", p.XP, 0))
		p.XP = 0
	}
	for _, id := range slices.Sorted(maps.Keys(p.SkillRanks)) {
		if r := p.SkillRanks[id]; r < 1 || r > MaxSkillRank {
			c := min(max(r, 1), MaxSkillRank)
			out = append(out, numericRestoreChange("skillRank:"+id, r, c))
			p.SkillRanks[id] = c
		}
	}
	for i, e := range p.Enhance {
		if e < 0 || e > MaxEnhanceLevel {
			c := min(max(e, 0), MaxEnhanceLevel)
			out = append(out, numericRestoreChange("enhance:"+EquipmentSlotNames[i], e, c))
			p.Enhance[i] = c
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Talents)) {
		if r := p.Talents[id]; r < 0 {
			out = append(out, numericRestoreChange("talent:"+id, r, 0))
			delete(p.Talents, id)
		}
	}
	if p.bundle != nil {
		cls := p.bundle.ClassByIndex(p.Class)
		spent := 0
		for _, td := range p.bundle.TalentsForClass(cls.ID) {
			if r := p.Talents[td.ID]; r > td.MaxRank {
				out = append(out, numericRestoreChange("talent:"+td.ID, r, td.MaxRank))
				p.Talents[td.ID] = td.MaxRank
			}
			spent += p.Talents[td.ID]
		}
		// More points spent than the level grants cannot be repaired rank by rank without guessing the player's build, so the class talents are refunded (the player re-spends them). Saves from before talents.yaml points (one point per level) land here once and get a free refund.
		if spent > p.TalentPointsEarned() {
			out = append(out, numericRestoreChange("talentPoints", spent, 0))
			p.ResetTalents()
		}
	}
	return out
}
