package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/quest"
)

const (
	lootDropTTLSec  = 90
	lootPickupRange = 8.0
)

type worldLootDrop struct {
	dropID     uint32
	zone       uint8
	x, y, z    float32
	itemID     string
	count      uint16
	gold       uint16
	rarity     uint8
	bindKind   uint8
	ownerPeer  netplay.PeerID
	expireTick uint64
}

// SpawnLootDrop places a glowing ground loot drop at (x, z) in the current zone.
func (w *World) SpawnLootDrop(x, z float32, itemID string, count, gold uint16, owner netplay.PeerID) uint32 {
	if itemID == "" && gold == 0 {
		return 0
	}
	w.nextDropID++
	y := float32(0)
	if w.zone == protocol.ZoneHub && w.terrain != nil {
		y = world.GroundHeight(w.terrain, x, z)
	}
	rarity := uint8(0)
	bindKind := progression.BindNone
	if itemID != "" {
		rarity = progression.ItemRarityTier(w.bundle, itemID)
		bindKind = progression.ItemBindKind(w.bundle, itemID)
	} else if gold >= 50 {
		rarity = 2
	}
	d := worldLootDrop{
		dropID:     w.nextDropID,
		zone:       w.zone,
		x:          x,
		y:          y,
		z:          z,
		itemID:     itemID,
		count:      count,
		gold:       gold,
		rarity:     rarity,
		bindKind:   bindKind,
		ownerPeer:  owner,
		expireTick: w.tick + uint64(lootDropTTLSec*max(1, w.tickRate)),
	}
	w.lootDrops = append(w.lootDrops, d)
	if len(w.lootDrops) > protocol.MaxLootDrops {
		w.lootDrops = w.lootDrops[len(w.lootDrops)-protocol.MaxLootDrops:]
	}
	return d.dropID
}

func (w *World) pruneLootDrops() {
	if len(w.lootDrops) == 0 {
		return
	}
	kept := w.lootDrops[:0]
	for _, d := range w.lootDrops {
		if d.expireTick > w.tick {
			kept = append(kept, d)
		}
	}
	w.lootDrops = kept
}

func (w *World) snapshotLootDropsInto(dst []protocol.LootDropSnapshot) []protocol.LootDropSnapshot {
	if len(w.lootDrops) == 0 {
		return dst[:0]
	}
	out := dst[:0]
	for _, d := range w.lootDrops {
		if d.zone != w.zone {
			continue
		}
		out = append(out, protocol.LootDropSnapshot{
			DropID:   d.dropID,
			X:        d.x,
			Y:        d.y,
			Z:        d.z,
			ItemID:   d.itemID,
			Count:    d.count,
			Gold:     d.gold,
			Rarity:   d.rarity,
			BindKind: d.bindKind,
		})
		if len(out) >= protocol.MaxLootDrops {
			break
		}
	}
	return out
}

func (w *World) pickupLootDrops(p *playerState, arg uint8) {
	if p == nil || p.profile == nil {
		return
	}
	var (
		pickedCount   int
		totalGold     int
		overflowCount int
		lastLabel     string
		remaining     = make([]worldLootDrop, 0, len(w.lootDrops))
	)
	zoneIdx := 0
	for _, d := range w.lootDrops {
		if d.zone != w.zone {
			remaining = append(remaining, d)
			continue
		}
		curIdx := zoneIdx
		zoneIdx++
		want := arg == 255 || int(arg) == curIdx
		dist := math.Hypot(float64(p.x-d.x), float64(p.z-d.z))
		if !want || dist > lootPickupRange {
			remaining = append(remaining, d)
			continue
		}
		if d.ownerPeer != 0 && d.ownerPeer != p.peerID {
			remaining = append(remaining, d)
			continue
		}
		claimedGold := int(d.gold)
		if d.itemID != "" && d.count > 0 {
			addedBag, addedBank, err := p.profile.AddItemWithBind(d.itemID, int(d.count), d.bindKind == progression.BindOnPickup)
			if err != nil || (addedBag == 0 && addedBank == 0) {
				// If bag & bank are both full, claim gold at most once and zero it on the remaining drop.
				if d.gold > 0 {
					p.profile.Gold += int(d.gold)
					totalGold += int(d.gold)
					pickedCount++
					d.gold = 0
				}
				remaining = append(remaining, d)
				continue
			}
			overflowCount += addedBank
			p.profile.Quests.Handle(quest.Collected{Item: d.itemID, Amount: addedBag + addedBank}.Event())
			if def, ok := w.bundle.Items.Item(d.itemID); ok && def.Name != "" {
				lastLabel = def.Name
			} else {
				lastLabel = d.itemID
			}
		}
		if d.gold > 0 {
			p.profile.Gold += int(d.gold)
			totalGold += int(d.gold)
			d.gold = 0
		}
		pickedCount++
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        d.x,
			ToZ:        d.z,
			Value:      int32(claimedGold),
			Label:      lastLabel,
		})
	}
	w.lootDrops = remaining
	if pickedCount == 0 {
		w.markProfileDirty(p.peerID, "附近没有可拾取的战利品")
		return
	}
	w.applyProfileStats(p, false)
	w.persistProfile(p)
	notice := fmt.Sprintf("拾取战利品 ×%d", pickedCount)
	if lastLabel != "" && pickedCount == 1 {
		notice = "拾取 " + lastLabel
	}
	if totalGold > 0 {
		notice += fmt.Sprintf(" (+%dG)", totalGold)
	}
	if overflowCount > 0 {
		notice += " · 背包满已自动存仓"
	}
	w.markProfileDirty(p.peerID, notice)
}
