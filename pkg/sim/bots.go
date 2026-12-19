package sim

import (
	"math"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// noBossMechanic stands in for the active cast's parameters while the boss is idle, so bot positioning reads zero radii instead of a nil pointer.
var noBossMechanic data.BossMechanic

var botNames = [3]string{
	"Velo (AI)",
	"Seraphy (AI)",
	"Lumi (AI)",
}

func botPeerForClass(classIdx uint8) netplay.PeerID {
	return BotPeerBase + netplay.PeerID(classIdx+1)
}

type raidBotPreset struct {
	name   string
	class  uint8
	gender uint8
	hair   uint8
	outfit uint8
}

var raidBotRoster = []raidBotPreset{
	{name: "薇洛", class: 0, gender: protocol.GenderFemale, hair: 0, outfit: 0},
	{name: "铁砧", class: 0, gender: protocol.GenderMale, hair: 1, outfit: 1},
	{name: "塞拉菲", class: 1, gender: protocol.GenderFemale, hair: 1, outfit: 2},
	{name: "白芷", class: 1, gender: protocol.GenderFemale, hair: 3, outfit: 3},
	{name: "星璃", class: 2, gender: protocol.GenderFemale, hair: 2, outfit: 4},
	{name: "岚雀", class: 2, gender: protocol.GenderFemale, hair: 4, outfit: 5},
	{name: "绯音", class: 2, gender: protocol.GenderFemale, hair: 5, outfit: 1},
	{name: "星语", class: 2, gender: protocol.GenderFemale, hair: 6, outfit: 2},
	{name: "霁月", class: 2, gender: protocol.GenderFemale, hair: 7, outfit: 3},
	{name: "霜刃", class: 2, gender: protocol.GenderMale, hair: 0, outfit: 4},
}

func (w *World) syncRaidOrFiveManBots(targetTanks, targetHealers, targetDPS int) {
	w.peersDirty = true
	var curRole [3]int
	for _, p := range w.players {
		if !p.isBot {
			curRole[p.classIdx%3]++
		}
	}
	need := [3]int{
		max(0, targetTanks-curRole[0]),
		max(0, targetHealers-curRole[1]),
		max(0, targetDPS-curRole[2]),
	}
	want := make(map[netplay.PeerID]bool, targetTanks+targetHealers+targetDPS)
	slot := 0
	for _, preset := range raidBotRoster {
		c := preset.class % 3
		if need[c] <= 0 {
			continue
		}
		need[c]--
		botID := BotPeerBase + netplay.PeerID(20+slot)
		slot++
		want[botID] = true
		if cur, exists := w.players[botID]; !exists || cur.name != preset.name || cur.classIdx != c {
			delete(w.players, botID)
			ap := protocol.DefaultAppearance(c)
			ap.HairColor = preset.hair
			ap.OutfitColor = preset.outfit
			_ = w.addParticipant(botID, preset.name, c, preset.gender, ap, true)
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
}

// syncBots ensures the encounter maintains either a 10-player Raid roster (2T/2H/6D),
// a 5-player Dungeon Trinity roster (1T/1H/3D), custom formed party companions,
// or the default 3-role solo Trinity companions.
func (w *World) syncBots() {
	w.peersDirty = true
	disabled := w.zone == protocol.ZoneDungeon && w.companionsDisabled()
	if w.HumanCount() == 0 || w.zone != protocol.ZoneDungeon || disabled {
		if disabled {
			// Tell a leader whose party lists AI companions why they stayed behind.
			for _, id := range w.sortedPeerIDs() {
				if p := w.players[id]; !p.isBot && p.profile != nil && p.profile.Party.Active && slices.ContainsFunc(p.profile.Party.Members, func(m progression.PartyMemberRecord) bool { return !m.Human }) {
					w.markProfileDirty(p.peerID, "AI 同伴不参与团队副本与秘境钥石挑战，仅真人玩家进入")
				}
			}
		}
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

	// 10-Player Raid ("星穹深渊圣殿"): use the player's formed/matched Raid squad if
	// present (topping up any open seats to 10), otherwise fill default 2T/2H/6D roster.
	if w.currentEncounter().IsRaid {
		if customLeader != nil && customLeader.profile.Party.IsRaid {
			want := make(map[netplay.PeerID]bool, 9)
			var curRole [3]int
			for _, p := range w.players {
				if !p.isBot {
					curRole[p.classIdx%3]++
				}
			}
			slot := 0
			for _, m := range customLeader.profile.Party.Members {
				if slot >= 9 {
					break
				}
				if m.Human || w.humanSeated(m.Name) {
					// Real players join as themselves, and a member who is here in person needs no AI stand-in; only AI companions get a bot body.
					continue
				}
				c := m.Class % 3
				botID := BotPeerBase + netplay.PeerID(10+slot)
				slot++
				curRole[c]++
				want[botID] = true
				if cur, exists := w.players[botID]; !exists || cur.name != m.Name || cur.classIdx != c {
					delete(w.players, botID)
					ap := protocol.DefaultAppearance(c)
					ap.HairColor = uint8((int(c)*2 + slot) % 8)
					ap.OutfitColor = uint8((int(c)*2 + slot) % 6)
					_ = w.addParticipant(botID, m.Name, c, protocol.GenderFemale, ap, true)
				}
			}
			// Top up remaining seats to 10 total players (2T/2H/6D).
			need := [3]int{max(0, 2-curRole[0]), max(0, 2-curRole[1]), max(0, 6-curRole[2])}
			for _, preset := range raidBotRoster {
				if slot >= 9 {
					break
				}
				c := preset.class % 3
				if need[c] <= 0 {
					continue
				}
				need[c]--
				botID := BotPeerBase + netplay.PeerID(10+slot)
				slot++
				want[botID] = true
				if cur, exists := w.players[botID]; !exists || cur.name != preset.name || cur.classIdx != c {
					delete(w.players, botID)
					ap := protocol.DefaultAppearance(c)
					ap.HairColor = preset.hair
					ap.OutfitColor = preset.outfit
					_ = w.addParticipant(botID, preset.name, c, preset.gender, ap, true)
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
		w.syncRaidOrFiveManBots(2, 2, 6)
		return
	}

	if customLeader != nil {
		limit := min(4, len(customLeader.profile.Party.Members))
		want := make(map[netplay.PeerID]bool, limit)
		for i := range limit {
			m := customLeader.profile.Party.Members[i]
			if m.Human || w.humanSeated(m.Name) {
				// Real players join as themselves, and a member who is here in person needs no AI stand-in; only AI companions get a bot body.
				continue
			}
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

	// Direct 5-Player Dungeon entry (from Dungeon Finder UI): fill full 1T / 1H / 3D party!
	if w.forceFiveMan {
		w.syncRaidOrFiveManBots(1, 1, 3)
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

// companionsDisabled reports whether AI companions sit this encounter out: raids and Mythic Ascent (M+) keystone runs are for real players only, so syncBots seats no bots there.
func (w *World) companionsDisabled() bool {
	return w.currentEncounter().IsRaid || w.difficulty == data.DiffAscent
}

// botTrashFocus picks the trash add the companions fight while the boss is sealed behind a pack: the first living add in spawn order, so the whole party focuses one target. loose is a living melee add hitting someone other than tank (nil when tank is nil or none is loose), for the tank to taunt back.
func (w *World) botTrashFocus(tank *playerState) (focus, loose *addState) {
	for _, a := range w.adds {
		if a.sheet.Value("health") <= 0 {
			continue
		}
		if focus == nil {
			focus = a
		}
		if tank != nil && loose == nil && a.meleeDamage > 0 && a.targetPeer != 0 && a.targetPeer != tank.peerID {
			loose = a
		}
	}
	return focus, loose
}

func (w *World) driveBot(p *playerState, peerIDs []netplay.PeerID) {
	if p.sheet.Value("health") <= 0 || w.boss.sheet.Value("health") <= 0 {
		return
	}

	in := protocol.Input{TargetID: BossEntityID}
	// While a trash pack keeps the boss sealed, the party fights the pack: everyone focuses one add, positioned around it instead of the boss, and the tank taunts any add that peels off onto someone else.
	sealed := w.bossSealed()
	focusX, focusZ := w.boss.x, w.boss.z
	var loose *addState
	if sealed {
		var tank *playerState
		if p.classIdx == 0 {
			tank = p
		}
		focus, l := w.botTrashFocus(tank)
		if focus == nil {
			p.pendingInput = protocol.Input{}
			p.hasInput = true
			return
		}
		loose = l
		in.TargetID = focus.entityID
		focusX, focusZ = focus.x, focus.z
	}
	// AI DPS prioritizes shattering Explosive Orbs first, then Frost Crystals / Shield Adds.
	if p.classIdx == 2 && !sealed {
		for _, a := range w.adds {
			if a.explosiveTicks > 0 && a.sheet.Value("health") > 0 {
				in.TargetID = a.entityID
				break
			}
		}
		if in.TargetID == BossEntityID {
			for _, a := range w.adds {
				if a.sheet.Value("health") > 0 {
					in.TargetID = a.entityID
					break
				}
			}
		}
	}

	// 1. High-priority mechanic positioning: dodge red Nova circle, soak gold Stack circle, or tuck inside Shockwave safe ring.
	mech := w.boss.castMech
	if mech == nil || w.boss.castTotal <= 0 {
		mech = &noBossMechanic
	}
	if w.boss.castKind == bossCastSolarNova && w.boss.castTotal > 0 {
		dx := p.x - w.boss.telegraphX
		dz := p.z - w.boss.telegraphZ
		dist := float32(math.Hypot(float64(dx), float64(dz)))
		if dist < float32(mech.Radius)+0.9 {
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
		if dist > float32(mech.Radius)*0.55 {
			in.MoveX = dx
			in.MoveZ = dz
		}
	} else if w.boss.castKind == bossCastShockwave && w.boss.castTotal > 0 {
		dx := w.boss.x - p.x
		dz := w.boss.z - p.z
		dist := float32(math.Hypot(float64(dx), float64(dz)))
		if dist >= float32(mech.InnerRadius)-0.4 && dist <= float32(mech.Radius)+0.5 {
			in.MoveX = dx
			in.MoveZ = dz
		}
	}

	// 2. Role positioning when not already moving for mechanics, around the boss or the trash add in focus.
	dxBoss := focusX - p.x
	dzBoss := focusZ - p.z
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
	case 0: // Tank rotation: interrupt Void Bolt > Defensive CD on Tank Buster > Tank Swap Taunt > Shield Slam
		needTankSwap := false
		if curTgt, ok := w.players[w.boss.targetPeer]; ok && curTgt.peerID != p.peerID {
			if curTgt.classIdx != 0 || curTgt.sheet.HasTag("status.debuff.sunder") {
				needTankSwap = true
			}
		}
		if loose != nil && w.botSkillReady(p, 1) && (p.classDef.Skills[1].Range <= 0 || math.Hypot(float64(loose.x-p.x), float64(loose.z-p.z)) <= p.classDef.Skills[1].Range) {
			in.TargetID = loose.entityID
			in.CastSlot = 2 // Taunt Roar peels the loose trash add back onto the tank
		} else if w.boss.castKind == bossCastVoidBolt && distBoss <= 4.6 && w.botSkillReady(p, 3) {
			in.CastSlot = 4 // Disrupt Bash
		} else if (w.boss.castKind == bossCastTankBuster && w.boss.castTargetPeer == p.peerID) && w.botSkillReady(p, 2) {
			in.CastSlot = 3 // Aegis Ward defensive for Tank Buster
		} else if needTankSwap && w.botSkillReady(p, 1) {
			in.CastSlot = 2 // Taunt Roar (aggro recovery or Raid tank swap!)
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
		} else if !sealed && !moving && distBoss <= 16.0 && w.botSkillReady(p, 3) {
			in.CastSlot = 4 // Starfall (on the boss; a sealed boss would absorb it)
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
