package progression

import (
	"errors"
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Durability belongs to an equipment slot, like slot enhancement (data.DurabilityRules): Profile.DurabilityLoss[i] is how many points slot i has lost, so 0 is a fully repaired slot and the zero value of an old save is full durability. Swapping the item in a slot neither repairs nor damages it.

// durabilityRules returns the durability section of data/stats.yaml.
func durabilityRules() data.DurabilityRules { return data.CoreLoop().Durability }

// slotDurable reports whether equipment slot i has durability.
func slotDurable(i int) bool {
	return i >= 0 && i < len(EquipmentSlotNames) && durabilityRules().Durable(EquipmentSlotNames[i])
}

// equippedAt returns the item worn in equipment slot i, or "".
func (p *Profile) equippedAt(i int) string {
	if p.Equip == nil || i < 0 || i >= len(EquipmentSlotNames) {
		return ""
	}
	id, ok := p.Equip.Equipped(EquipmentSlotNames[i])
	if !ok {
		return ""
	}
	return id
}

// SlotDurability returns the current and maximum durability of equipment slot i; durable is false for slots that never wear.
func (p *Profile) SlotDurability(i int) (cur, maxDur int, durable bool) {
	if !slotDurable(i) {
		return 0, 0, false
	}
	maxDur = durabilityRules().Max
	return max(0, maxDur-int(p.DurabilityLoss[i])), maxDur, true
}

// SlotBroken reports whether the item worn in equipment slot i is broken (its slot is at 0 durability): it then grants no stats.
func (p *Profile) SlotBroken(i int) bool {
	cur, _, durable := p.SlotDurability(i)
	return durable && cur == 0 && p.equippedAt(i) != ""
}

// SlotDurabilityLow reports whether the item worn in slot i is at or under the low durability warning threshold (data.DurabilityRules.LowPct), broken included.
func (p *Profile) SlotDurabilityLow(i int) bool {
	cur, maxDur, durable := p.SlotDurability(i)
	return durable && p.equippedAt(i) != "" && float64(cur) <= float64(maxDur)*durabilityRules().LowPct
}

// LowDurabilitySlots lists the equipment slots whose worn item is at or under the low durability threshold.
func (p *Profile) LowDurabilitySlots() []int {
	var out []int
	for i := range EquipmentSlotNames {
		if p.SlotDurabilityLow(i) {
			out = append(out, i)
		}
	}
	return out
}

// wearSlots takes points of durability from every durable slot that holds an item. It returns the slots that broke because of it and invalidates the gear stat cache when any did.
func (p *Profile) wearSlots(points int) (broke []int) {
	if points <= 0 {
		return nil
	}
	maxDur := durabilityRules().Max
	for i := range EquipmentSlotNames {
		if !slotDurable(i) || p.equippedAt(i) == "" {
			continue
		}
		before := int(p.DurabilityLoss[i])
		if before >= maxDur {
			continue
		}
		after := min(maxDur, before+points)
		p.DurabilityLoss[i] = uint8(after)
		p.DurabilityIlvl[i] = uint16(min(max(int(p.DurabilityIlvl[i]), p.slotItemLevel(i)), math.MaxUint16))
		if after >= maxDur {
			broke = append(broke, i)
		}
	}
	if len(broke) > 0 {
		p.equipCacheValid = false
	}
	return broke
}

// WearFromUse wears one point off every occupied durable slot; the server calls it every data.DurabilityRules.WearEveryHits combat hits. It returns the slots that broke.
func (p *Profile) WearFromUse() []int { return p.wearSlots(1) }

// ApplyDeathDurabilityLoss takes data.DurabilityRules.DeathLossPct of the maximum durability from every occupied durable slot when the character dies. It returns the slots that broke.
func (p *Profile) ApplyDeathDurabilityLoss() []int {
	r := durabilityRules()
	return p.wearSlots(int(math.Ceil(float64(r.Max) * r.DeathLossPct)))
}

// slotItemLevel returns the item level of the item worn in slot i, or 1 for an empty slot.
func (p *Profile) slotItemLevel(i int) int {
	if id := p.equippedAt(i); id != "" {
		if m, ok := p.bundle.ItemMeta(id); ok {
			return m.ItemLevel
		}
	}
	return 1
}

// repairItemLevel is the item level slot i's repair is priced at: the higher of the item worn now and the highest item level the slot wore while losing durability since its last repair (DurabilityIlvl). Durability belongs to the slot, so without the recorded level a player could unequip raid gear (or slot in a level-1 item) and repair the slot for almost nothing before putting the raid gear back on.
func (p *Profile) repairItemLevel(i int) int {
	return max(p.slotItemLevel(i), int(p.DurabilityIlvl[i]))
}

// SlotRepairCost returns the gold price of fully repairing slot i: ceil(missing points x repairItemLevel x repairGoldPerPointIlvl), at least 1 gold when anything is missing.
func (p *Profile) SlotRepairCost(i int) int {
	if !slotDurable(i) {
		return 0
	}
	missing := int(p.DurabilityLoss[i])
	if missing <= 0 {
		return 0
	}
	cost := int(math.Ceil(float64(missing) * float64(p.repairItemLevel(i)) * durabilityRules().RepairGoldPerPointIlvl))
	return max(1, cost)
}

// RepairAllCost returns the gold price of repairing every slot.
func (p *Profile) RepairAllCost() int {
	total := 0
	for i := range EquipmentSlotNames {
		total += p.SlotRepairCost(i)
	}
	return total
}

// Repair errors.
var (
	ErrNothingToRepair = errors.New("progression: nothing needs repair")
	ErrRepairGold      = errors.New("progression: not enough gold to repair")
)

// RepairSlot fully repairs equipment slot i for SlotRepairCost gold. It fails, changing nothing, when the slot needs no repair (ErrNothingToRepair) or the gold is short (ErrRepairGold).
func (p *Profile) RepairSlot(i int) (int, error) {
	if i < 0 || i >= len(EquipmentSlotNames) {
		return 0, fmt.Errorf("progression: invalid equip slot %d", i)
	}
	cost := p.SlotRepairCost(i)
	if cost == 0 {
		return 0, ErrNothingToRepair
	}
	if p.Gold < cost {
		return cost, ErrRepairGold
	}
	p.Gold -= cost
	p.DurabilityLoss[i] = 0
	p.DurabilityIlvl[i] = 0
	p.equipCacheValid = false
	return cost, nil
}

// RepairAll repairs every slot for RepairAllCost gold, all or nothing.
func (p *Profile) RepairAll() (int, error) {
	cost := p.RepairAllCost()
	if cost == 0 {
		return 0, ErrNothingToRepair
	}
	if p.Gold < cost {
		return cost, ErrRepairGold
	}
	p.Gold -= cost
	p.DurabilityLoss = [protocol.EquipSlots]uint8{}
	p.DurabilityIlvl = [protocol.EquipSlots]uint16{}
	p.equipCacheValid = false
	return cost, nil
}

// clampDurabilityIlvl bounds restored repair item levels to data.MaxItemLevel and clears them on slots with nothing to repair.
func clampDurabilityIlvl(ilvl [protocol.EquipSlots]uint16, loss [protocol.EquipSlots]uint8) [protocol.EquipSlots]uint16 {
	for i := range ilvl {
		if loss[i] == 0 {
			ilvl[i] = 0
			continue
		}
		ilvl[i] = uint16(min(int(ilvl[i]), data.MaxItemLevel))
	}
	return ilvl
}

// clampDurabilityLoss bounds restored durability loss to the rules' maximum and clears it on slots without durability.
func clampDurabilityLoss(loss [protocol.EquipSlots]uint8) [protocol.EquipSlots]uint8 {
	maxDur := durabilityRules().Max
	for i := range loss {
		if !slotDurable(i) {
			loss[i] = 0
			continue
		}
		loss[i] = uint8(min(int(loss[i]), maxDur))
	}
	return loss
}

// DurabilityView packs every slot's durability and the full repair price for the ProfileUpdate core-loop extension.
func (p *Profile) DurabilityView() protocol.DurabilityView {
	var v protocol.DurabilityView
	for i := range EquipmentSlotNames {
		cur, maxDur, durable := p.SlotDurability(i)
		if !durable {
			continue
		}
		v.Cur[i] = uint8(cur)
		v.Max[i] = uint8(maxDur)
	}
	v.RepairCost = uint32(p.RepairAllCost())
	return v
}
