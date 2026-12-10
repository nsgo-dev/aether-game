package sim

import (
	"math"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

var botNames = [3]string{
	"Noelle (AI)",
	"Barbara (AI)",
	"Mona (AI)",
}

func botPeerForClass(classIdx uint8) netplay.PeerID {
	return BotPeerBase + netplay.PeerID(classIdx+1)
}

// syncBots ensures the encounter maintains either the leader's custom-formed
// party companions (when Party.Active && len(Party.Members) > 0) or a default
// 3-role trinity (Tank/Healer/DPS) when fillBots is enabled in a dungeon.
func (w *World) syncBots() {
	if w.HumanCount() == 0 || w.zone != protocol.ZoneDungeon {
		for id, p := range w.players {
			if p.isBot {
				delete(w.players, id)
				if w.boss.targetPeer == id {
					w.boss.targetPeer = 0
				}
			}
		}
		return
	}

	// Check if a human player has an active formed party with recruited companions.
	var customLeader *playerState
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if !p.isBot && p.profile != nil && p.profile.Party.Active && len(p.profile.Party.Members) > 0 {
			customLeader = p
			break
		}
	}
	if customLeader != nil {
		want := make(map[netplay.PeerID]bool, len(customLeader.profile.Party.Members))
		for i, m := range customLeader.profile.Party.Members {
			botID := BotPeerBase + netplay.PeerID(10+i)
			want[botID] = true
			if cur, exists := w.players[botID]; !exists || cur.name != m.Name || cur.classIdx != m.Class%3 {
				delete(w.players, botID)
				ap := protocol.DefaultAppearance(m.Class % 3)
				ap.HairColor = uint8((int(m.Class)*2 + i) % 8)
				ap.OutfitColor = uint8((int(m.Class)*2 + i) % 6)
				_ = w.addParticipant(botID, m.Name, m.Class%3, protocol.GenderFemale, ap, true)
			}
		}
		for id, p := range w.players {
			if p.isBot && !want[id] {
				delete(w.players, id)
				if w.boss.targetPeer == id {
					w.boss.targetPeer = 0
				}
			}
		}
		return
	}

	if !w.fillBots {
		for id, p := range w.players {
			if p.isBot {
				delete(w.players, id)
				if w.boss.targetPeer == id {
					w.boss.targetPeer = 0
				}
			}
		}
		return
	}

	// Remove any leftover custom party bots before restoring default 3-role bots.
	for id, p := range w.players {
		if p.isBot && id >= BotPeerBase+10 {
			delete(w.players, id)
			if w.boss.targetPeer == id {
				w.boss.targetPeer = 0
			}
		}
	}

	humans := w.HumanCount()
	coveredClass := [3]bool{}
	for _, p := range w.players {
		if !p.isBot && int(p.classIdx) < len(coveredClass) {
			coveredClass[p.classIdx] = true
		}
	}

	// If 3+ humans are already in the room, dismiss all bots.
	for cls := uint8(0); cls < 3; cls++ {
		botID := botPeerForClass(cls)
		needBot := humans < 3 && !coveredClass[cls]
		_, exists := w.players[botID]
		if needBot && !exists {
			_ = w.addParticipant(botID, botNames[cls], cls, protocol.GenderFemale, protocol.DefaultAppearance(cls), true)
		} else if !needBot && exists {
			delete(w.players, botID)
			if w.boss.targetPeer == botID {
				w.boss.targetPeer = 0
			}
		}
	}
}

func (w *World) driveBot(p *playerState, peerIDs []netplay.PeerID) {
	if p.sheet.Value("health") <= 0 || w.boss.sheet.Value("health") <= 0 {
		return
	}

	in := protocol.Input{TargetID: BossEntityID}
	// AI DPS prioritizes shattering active Frost Crystals to strip the boss's 50% frost shield.
	if p.classIdx == 2 {
		for _, a := range w.adds {
			if a.sheet.Value("health") > 0 {
				in.TargetID = a.entityID
				break
			}
		}
	}

	// 1. High-priority mechanic positioning: dodge red Nova circle or soak gold Stack circle.
	if w.boss.castKind == bossCastSolarNova && w.boss.castTotal > 0 {
		dx := p.x - w.boss.telegraphX
		dz := p.z - w.boss.telegraphZ
		dist := float32(math.Hypot(float64(dx), float64(dz)))
		if dist < bossNovaRadius+0.9 {
			if dist < 0.05 {
				dx, dz = 1, 0
			}
			in.MoveX = dx
			in.MoveZ = dz
			p.pendingInput = in
			p.hasInput = true
			return
		}
	} else if w.boss.castKind == bossCastStack && w.boss.castTotal > 0 {
		dx := w.boss.telegraphX - p.x
		dz := w.boss.telegraphZ - p.z
		dist := float32(math.Hypot(float64(dx), float64(dz)))
		if dist > bossStackRadius*0.55 {
			in.MoveX = dx
			in.MoveZ = dz
		}
	}

	// 2. Role positioning when not already moving for mechanics.
	dxBoss := w.boss.x - p.x
	dzBoss := w.boss.z - p.z
	distBoss := float32(math.Hypot(float64(dxBoss), float64(dzBoss)))
	if in.MoveX == 0 && in.MoveZ == 0 {
		switch p.classIdx {
		case 0: // Vanguard (Tank): stay in melee range
			if distBoss > 3.2 {
				in.MoveX = dxBoss
				in.MoveZ = dzBoss
			}
		case 1: // Cleric (Healer): keep mid-range ~9m
			if distBoss > 12.0 {
				in.MoveX = dxBoss
				in.MoveZ = dzBoss
			} else if distBoss < 6.0 {
				in.MoveX = -dxBoss
				in.MoveZ = -dzBoss
			}
		default: // Arcanist (DPS): keep ranged ~11m
			if distBoss > 13.0 {
				in.MoveX = dxBoss
				in.MoveZ = dzBoss
			} else if distBoss < 7.0 {
				in.MoveX = -dxBoss
				in.MoveZ = -dzBoss
			}
		}
	}

	// Do not override movement while repositioning; wait until planted before starting cast-time skills.
	moving := math.Hypot(float64(in.MoveX), float64(in.MoveZ)) > 0.05

	switch p.classIdx {
	case 0: // Tank rotation: interrupt Void Bolt > Taunt if boss targets someone else > Shield when low/stacking > Shield Slam
		if w.boss.castKind == bossCastVoidBolt && distBoss <= 4.6 && w.botSkillReady(p, 3) {
			in.CastSlot = 4 // Disrupt Bash
		} else if w.boss.targetPeer != 0 && w.boss.targetPeer != p.peerID && w.botSkillReady(p, 1) {
			in.CastSlot = 2 // Taunt Roar
		} else if (p.sheet.Value("health")/p.classDef.MaxHealth < 0.70 || w.boss.castKind == bossCastStack) && w.botSkillReady(p, 2) {
			in.CastSlot = 3 // Aegis Ward
		} else if distBoss <= 4.4 && w.botSkillReady(p, 0) {
			in.CastSlot = 1 // Shield Slam
		}

	case 1: // Healer rotation: Dispel curse > Sanctuary on stack/party damage > Holy Mend lowest ally > Radiant Bolt
		cursed := w.findCursedAlly(peerIDs)
		lowest, lowestRatio := w.findLowestAlly(peerIDs)
		if cursed != nil && w.botSkillReady(p, 2) {
			in.AllyTarget = uint32(cursed.peerID)
			in.CastSlot = 3 // Purify Pulse
		} else if (w.boss.castKind == bossCastStack || lowestRatio < 0.55) && w.botSkillReady(p, 3) {
			in.CastSlot = 4 // Sanctuary
		} else if lowest != nil && lowestRatio < 0.84 && !moving && w.botSkillReady(p, 1) {
			in.AllyTarget = uint32(lowest.peerID)
			in.CastSlot = 2 // Holy Mend
		} else if !moving && distBoss <= 15.5 && w.botSkillReady(p, 0) {
			in.CastSlot = 1 // Radiant Bolt
		}

	default: // DPS rotation: Counterspell Void Bolt > Solar Burn > Starfall > Arcane Bolt
		if w.boss.castKind == bossCastVoidBolt && distBoss <= 16.0 && w.botSkillReady(p, 2) {
			in.CastSlot = 3 // Counterspell
		} else if distBoss <= 16.0 && w.botSkillReady(p, 1) {
			in.CastSlot = 2 // Solar Burn (instant)
		} else if !moving && distBoss <= 16.0 && w.botSkillReady(p, 3) {
			in.CastSlot = 4 // Starfall
		} else if !moving && distBoss <= 16.0 && w.botSkillReady(p, 0) {
			in.CastSlot = 1 // Arcane Bolt
		}
	}

	p.pendingInput = in
	p.hasInput = true
}

func (w *World) botSkillReady(p *playerState, idx int) bool {
	if idx < 0 || idx >= len(p.classDef.Skills) {
		return false
	}
	sk := p.classDef.Skills[idx]
	if p.sheet.Value("mana") < sk.ManaCost {
		return false
	}
	if _, _, _, active := p.caster.Active(); active {
		return false
	}
	st, ok := p.caster.Status(sk.ID)
	return ok && st.Ready()
}

func (w *World) findCursedAlly(peerIDs []netplay.PeerID) *playerState {
	for _, id := range peerIDs {
		ally := w.players[id]
		if ally.sheet.Value("health") > 0 && ally.sheet.HasTag("status.debuff.curse") {
			return ally
		}
	}
	return nil
}

func (w *World) findLowestAlly(peerIDs []netplay.PeerID) (*playerState, float64) {
	var best *playerState
	bestRatio := 2.0
	for _, id := range peerIDs {
		ally := w.players[id]
		hp := ally.sheet.Value("health")
		if hp <= 0 {
			continue
		}
		r := hp / ally.classDef.MaxHealth
		if best == nil || r < bestRatio {
			best = ally
			bestRatio = r
		}
	}
	return best, bestRatio
}
