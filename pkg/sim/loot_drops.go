package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
)

const (
	lootDropTTLSec  = 90
	lootPickupRange = 8.0
	// lootOwnerLockSec is how long only the killer and their party may loot a drop before it is released to everyone.
	lootOwnerLockSec = 30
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
	// releaseTick is when the owner lock lapses and anyone may loot the drop.
	releaseTick uint64
}

// canLootDrop reports whether p may pick up d: unowned drops, the killer, the killer's party members, anyone once the owner lock lapses, or anyone if the owner has left the room.
func (w *World) canLootDrop(p *playerState, d worldLootDrop) bool {
	if d.ownerPeer == 0 || d.ownerPeer == p.peerID || w.tick >= d.releaseTick {
		return true
	}
	owner, ok := w.players[d.ownerPeer]
	if !ok || owner == nil || owner.profile == nil {
		return true
	}
	return inSameParty(owner, p)
}

// inSameParty reports whether humans a and b are in the same party. It uses the same mutual, human-only roster check as shared kill credit (partyLinked), so a stale one-sided roster or an AI companion record named like a character never grants loot rights or group support.
func inSameParty(a, b *playerState) bool {
	return partyLinked(a, b)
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
		dropID:      w.nextDropID,
		zone:        w.zone,
		x:           x,
		y:           y,
		z:           z,
		itemID:      itemID,
		count:       count,
		gold:        gold,
		rarity:      rarity,
		bindKind:    bindKind,
		ownerPeer:   owner,
		expireTick:  w.tick + uint64(lootDropTTLSec*max(1, w.tickRate)),
		releaseTick: w.tick + uint64(lootOwnerLockSec*max(1, w.tickRate)),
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
		leftOnGround  bool
		goldCapped    bool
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
		if !w.canLootDrop(p, d) {
			remaining = append(remaining, d)
			continue
		}
		claimedGold := int(d.gold)
		partial := false
		if d.itemID != "" && d.count > 0 {
			addedBag, addedBank, err := p.profile.AddItemWithBind(d.itemID, int(d.count), d.bindKind == progression.BindOnPickup)
			added := addedBag + addedBank
			if err != nil || added == 0 {
				// If bag & bank are both full, claim gold at most once and zero it on the remaining drop.
				if d.gold > 0 {
					// Credited up to MaxGold; gold above the cap stays on the drop.
					got := p.profile.CreditGold(int(d.gold))
					totalGold += got
					if got > 0 {
						pickedCount++
					}
					d.gold -= uint16(got)
					goldCapped = goldCapped || d.gold > 0
				}
				remaining = append(remaining, d)
				continue
			}
			overflowCount += addedBank
			p.profile.Quests.Handle(quest.Collected{Item: d.itemID, Amount: added}.Event())
			if def, ok := w.bundle.Items.Item(d.itemID); ok && def.Name != "" {
				lastLabel = def.Name
			} else {
				lastLabel = d.itemID
			}
			if added < int(d.count) {
				// Bag and bank filled up mid-stack: leave the rest on the ground (gold is claimed below).
				d.count -= uint16(added)
				partial = true
			}
		}
		if d.gold > 0 {
			// Credited up to MaxGold; gold above the cap stays on the ground instead of being written past the cap that Restore enforces.
			got := p.profile.CreditGold(int(d.gold))
			totalGold += got
			d.gold -= uint16(got)
		}
		switch {
		case partial:
			remaining = append(remaining, d)
			leftOnGround = true
			goldCapped = goldCapped || d.gold > 0
		case d.gold > 0:
			// The item (if any) was picked up in full; only the gold above the cap stays.
			left := d
			left.itemID, left.count = "", 0
			remaining = append(remaining, left)
			goldCapped = true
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
		w.markProfileDirty(p.peerID, protocol.Noticef("附近没有可拾取的战利品"))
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
	if leftOnGround {
		notice += " · 背包与仓库已满，剩余战利品留在地上"
	}
	if goldCapped {
		notice += fmt.Sprintf(" · 携带金币已达上限 %d，剩余金币留在地上", progression.MaxGold)
	}
	w.markProfileDirty(p.peerID, notice)
}
