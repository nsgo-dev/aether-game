package sim

import (
	"fmt"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// mountCatalogSize bounds the MountAct select/unlock/summon sub-action ranges (IDs 1..len(MountCatalog)); the ranges are 10 apart so up to 9 mounts fit.
const mountCatalogSize = uint8(len(progression.MountCatalog))

func (p *playerState) mountSpeedMultiplier() float32 {
	if p == nil || p.mountedID == 0 {
		return 1.0
	}
	if m, ok := progression.MountByID(p.mountedID); ok {
		return 1.0 + float32(max(m.SpeedPct, progression.MinMountSpeedPct))/100.0
	}
	return 1.0 + float32(progression.MinMountSpeedPct)/100.0
}

// dismountPlayer takes p off its mount, telling a human player why with notice (empty for silence).
func (w *World) dismountPlayer(p *playerState, notice string) {
	if p == nil || p.mountedID == 0 {
		return
	}
	p.mountedID = 0
	if notice != "" && !p.isBot {
		w.markProfileDirty(p.peerID, notice)
	}
}

func (w *World) mountPlayer(p *playerState, mountID uint8) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	if w.zone != protocol.ZoneHub || w.shard.role == RoleInstance {
		w.markProfileDirty(p.peerID, "Mounts cannot be summoned inside dungeons")
		return
	}
	if p.sheet.Value("health") <= 0 {
		return
	}
	if p.combatTicks > 0 {
		w.markProfileDirty(p.peerID, "战斗中无法召唤坐骑")
		return
	}
	if !p.profile.IsMountUnlocked(mountID) {
		w.markProfileDirty(p.peerID, "Mount is not unlocked yet")
		return
	}
	m, ok := progression.MountByID(mountID)
	if !ok {
		return
	}
	p.mountedID = m.ID
	p.gliding = false
	if m.IsHover && p.swimming {
		p.swimming = false
		p.y += 0.75
	} else if !m.IsHover && p.swimming {
		p.mountedID = 0
		w.markProfileDirty(p.peerID, "深水中无法召唤地面坐骑，请游回岸边或使用飞行坐骑")
		return
	}
	if !m.IsHover {
		p.flying = false
	}
	p.caster.Cancel()
	w.markProfileDirty(p.peerID, fmt.Sprintf("Summoned mount: %s (+%d%% speed)", m.Name, m.SpeedPct))
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventHeal,
		SourcePeer: uint32(p.peerID),
		TargetID:   uint32(p.peerID),
		ToX:        p.x,
		ToZ:        p.z,
		Label:      m.Name,
	})
}

func (w *World) handleMountAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	switch {
	case arg == protocol.MountActToggle:
		if p.mountedID > 0 {
			w.dismountPlayer(p, "Dismounted")
			return
		}
		w.mountPlayer(p, p.profile.ActiveMountDef().ID)

	case arg == protocol.MountActDismount:
		w.dismountPlayer(p, "Dismounted")

	case arg > protocol.MountActSelectBase && arg <= protocol.MountActSelectBase+mountCatalogSize:
		mountID := arg - protocol.MountActSelectBase
		m, err := p.profile.SelectMount(mountID)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		if p.mountedID > 0 && w.zone == protocol.ZoneHub {
			p.mountedID = m.ID
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("Selected mount: %s", m.Name))

	case arg > protocol.MountActUnlockBase && arg <= protocol.MountActUnlockBase+mountCatalogSize:
		mountID := arg - protocol.MountActUnlockBase
		m, err := p.profile.UnlockMount(mountID)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("Unlocked mount: %s", m.Name))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      "解锁坐骑 · " + m.Name,
		})

	case arg > protocol.MountActSummonBase && arg <= protocol.MountActSummonBase+mountCatalogSize:
		mountID := arg - protocol.MountActSummonBase
		if _, err := p.profile.SelectMount(mountID); err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.persistProfile(p)
		w.mountPlayer(p, mountID)
	}
}
