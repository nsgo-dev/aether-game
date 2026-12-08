package sim

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/quest"
)

const (
	// HubPortalX and HubPortalZ locate the Aether Spire (Wing 0) portal in the hub plaza.
	HubPortalX      float32 = 0
	HubPortalZ      float32 = -9.5
	// FrostPortalX and FrostPortalZ locate the Frostspire Sanctum (Wing 1) portal.
	FrostPortalX    float32 = 6.5
	FrostPortalZ    float32 = -8.2
	// AstralPortalX and AstralPortalZ locate the Astral Citadel (Wing 2) portal.
	AstralPortalX   float32 = -6.5
	AstralPortalZ   float32 = -8.2
	HubPortalRadius float32 = 2.8

	// HubForgeNPCX and HubForgeNPCZ locate the Sanctuary Forgemaster NPC in the hub plaza.
	HubForgeNPCX float32 = -5.8
	HubForgeNPCZ float32 = 3.0
	// HubQuestNPCX and HubQuestNPCZ locate the Sanctuary Quest Keeper NPC in the hub plaza.
	HubQuestNPCX float32 = 5.8
	HubQuestNPCZ float32 = 3.0
)

// SetStore injects the persistent progression.Store used for human players.
func (w *World) SetStore(store progression.Store) {
	if store != nil {
		w.store = store
	}
}

// SetStartInHub places the room in the safe sanctuary hub plaza until players
// enter the northern Spire Portal or issue CmdEnterDungeon.
func (w *World) SetStartInHub(hub bool) {
	if hub {
		w.zone = protocol.ZoneHub
	} else {
		w.zone = protocol.ZoneDungeon
	}
	w.syncBots()
}

// Zone returns the room's active zone (protocol.ZoneHub or protocol.ZoneDungeon).
func (w *World) Zone() uint8 { return w.zone }

// ApplyCommand executes a reliable low-frequency player command (equip, zone travel).
func (w *World) ApplyCommand(peer netplay.PeerID, cmd protocol.Command) {
	p, ok := w.players[peer]
	if !ok || p.isBot {
		return
	}
	switch cmd.Kind {
	case protocol.CmdAutoEquip:
		if p.profile == nil {
			return
		}
		upgraded := p.profile.AutoEquipUpgrades()
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := "Gear already optimal"
		if upgraded > 0 {
			notice = fmt.Sprintf("Equipped %d upgrade(s)", upgraded)
		}
		w.markProfileDirty(p.peerID, notice)

	case protocol.CmdEquipBagSlot:
		if p.profile == nil {
			return
		}
		name, err := p.profile.EquipBagSlot(int(cmd.Arg))
		if err != nil {
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Equipped "+name)

	case protocol.CmdEnterDungeon:
		w.enterDungeon(cmd.Arg)

	case protocol.CmdReturnHub:
		if w.zone == protocol.ZoneDungeon {
			w.returnToHub()
		}

	case protocol.CmdCraft:
		if p.profile == nil {
			return
		}
		var (
			name string
			err  error
		)
		if cmd.Arg == 255 {
			name, err = p.profile.CraftFirstAvailable()
		} else {
			name, err = p.profile.CraftByIndex(int(cmd.Arg))
		}
		if err != nil {
			w.markProfileDirty(p.peerID, "Need 10+ Aether Shards to forge")
			return
		}
		w.persistProfile(p)
		notice := "Forged " + name
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      notice,
		})
	}
}

// HandleChat validates and formats an incoming room chat message, executing
// server-side slash commands such as "/roll" or "/roll <max>".
func (w *World) HandleChat(peer netplay.PeerID, msg protocol.ChatMessage) (protocol.ChatMessage, bool) {
	p, ok := w.players[peer]
	if !ok || p.isBot {
		return protocol.ChatMessage{}, false
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return protocol.ChatMessage{}, false
	}
	if len(text) > protocol.MaxChatLen {
		text = text[:protocol.MaxChatLen]
	}

	lower := strings.ToLower(text)
	if lower == "/roll" || strings.HasPrefix(lower, "/roll ") {
		maxVal := 100
		if fields := strings.Fields(text); len(fields) >= 2 {
			if parsed, err := strconv.Atoi(fields[1]); err == nil {
				if parsed < 2 {
					parsed = 2
				}
				if parsed > 1000 {
					parsed = 1000
				}
				maxVal = parsed
			}
		}
		roll := w.nextRoll(maxVal)
		return protocol.ChatMessage{
			Sender: "System",
			Text:   fmt.Sprintf("%s rolls %d (1-%d)", p.name, roll, maxVal),
			System: true,
		}, true
	}

	return protocol.ChatMessage{
		Sender: p.name,
		Text:   text,
		System: false,
	}, true
}

func (w *World) nextRoll(maxVal int) int {
	if w.rollState == 0 {
		w.rollState = w.roomID ^ 0x9e3779b97f4a7c15
		if w.rollState == 0 {
			w.rollState = 0x517cc1b727220a95
		}
	}
	// SplitMix64 step for deterministic, well-distributed rolls.
	w.rollState += 0x9e3779b97f4a7c15
	z := w.rollState
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z = z ^ (z >> 31)
	return int(z%uint64(maxVal)) + 1
}

func (w *World) enterDungeon(wing uint8) {
	w.encounterIdx = wing % uint8(len(w.bundle.Encounters.Encounters))
	w.zone = protocol.ZoneDungeon
	_ = w.resetEncounter()
	w.syncBots()
	enc := w.currentEncounter()
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p.isBot || p.profile == nil {
			continue
		}
		res := p.profile.OnEnterDungeon()
		w.applyProfileStats(p, true)
		w.persistProfile(p)
		notice := "Entered " + enc.Name
		if len(res.CompletedQuests) > 0 {
			notice = "Quest complete: " + res.CompletedQuests[0]
		}
		w.markProfileDirty(p.peerID, notice)
	}
}

func (w *World) returnToHub() {
	w.zone = protocol.ZoneHub
	w.encounterState = protocol.EncounterActive
	w.encounterTicks = 0
	w.boss.castKind = bossCastNone
	w.boss.castTicks = 0
	w.boss.castTotal = 0
	w.syncBots()
	ids := w.sortedPeerIDs()
	for idx, id := range ids {
		p := w.players[id]
		p.caster.Reset()
		p.threat = 0
		p.x, p.z = spawnPosForIndex(idx)
		p.yaw = math.Pi
		w.applyProfileStats(p, true)
		if !p.isBot {
			w.markProfileDirty(p.peerID, "Returned to Sanctuary Hub")
		}
	}
}

func (w *World) initPlayerProfile(p *playerState) {
	if p.isBot {
		return
	}
	prof, err := progression.NewProfile(w.bundle, p.name, p.classIdx)
	if err != nil {
		return
	}
	if w.store != nil {
		if snap, ok, err := w.store.Load(p.name); err == nil && ok {
			_ = prof.Restore(snap)
			prof.Class = p.classIdx
		}
	}
	p.profile = prof
	notice := ""
	if w.zone == protocol.ZoneDungeon {
		res := prof.OnEnterDungeon()
		if len(res.CompletedQuests) > 0 {
			notice = "Quest complete: " + res.CompletedQuests[0]
		}
	}
	w.applyProfileStats(p, true)
	w.persistProfile(p)
	w.markProfileDirty(p.peerID, notice)
}

func (w *World) applyProfileStats(p *playerState, refill bool) {
	maxHP := p.classDef.MaxHealth
	maxMP := p.classDef.MaxMana
	moveSpd := p.classDef.MoveSpeed
	if p.profile != nil {
		b := p.profile.StatBonuses()
		maxHP += b.MaxHealth
		maxMP += b.MaxMana
		moveSpd += b.MoveSpeed
	}
	p.maxHealth = maxHP
	p.maxMana = maxMP

	curHP := maxHP
	curMP := maxMP
	if !refill && p.sheet != nil {
		curHP = math.Min(maxHP, p.sheet.Value("health"))
		curMP = math.Min(maxMP, p.sheet.Value("mana"))
	}
	sheet, err := newCombatSheet(maxHP, maxMP, moveSpd)
	if err != nil {
		return
	}
	_ = sheet.SetBase("health", curHP)
	_ = sheet.SetBase("mana", curMP)
	p.sheet = sheet
	if p.caster != nil {
		p.caster.Sheet = sheet
	}
}

func (w *World) persistProfile(p *playerState) {
	if p.isBot || p.profile == nil || w.store == nil {
		return
	}
	_ = w.store.Save(p.profile.Snapshot())
}

func (w *World) awardVictoryRewards() {
	enc := w.currentEncounter()
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p.isBot || p.profile == nil {
			continue
		}
		res, err := p.profile.OnBossDefeated(enc.BossID, enc.LootTable)
		if err != nil {
			continue
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)

		var parts []string
		for _, d := range res.Drops {
			name := d.Item
			if def, ok := w.bundle.Items.Item(d.Item); ok {
				name = def.Name
			}
			if d.Count > 1 {
				parts = append(parts, fmt.Sprintf("%dx %s", d.Count, name))
			} else {
				parts = append(parts, name)
			}
		}
		notice := "Loot: " + strings.Join(parts, ", ")
		if len(res.CompletedQuests) > 0 {
			notice = "Quest done + " + notice
		}
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        w.boss.x,
			ToZ:        w.boss.z,
			Value:      int32(res.XPGained),
			Label:      notice,
		})
	}
}

func (w *World) markProfileDirty(peer netplay.PeerID, notice string) {
	if w.dirtyProfiles == nil {
		w.dirtyProfiles = make(map[netplay.PeerID]string)
	}
	w.dirtyProfiles[peer] = notice
}

// DrainProfileUpdates returns and clears all pending ProfileUpdate payloads for
// human players whose progression changed since the last drain.
func (w *World) DrainProfileUpdates() map[netplay.PeerID]protocol.ProfileUpdate {
	if len(w.dirtyProfiles) == 0 {
		return nil
	}
	out := make(map[netplay.PeerID]protocol.ProfileUpdate, len(w.dirtyProfiles))
	for peer, notice := range w.dirtyProfiles {
		p, ok := w.players[peer]
		if !ok || p.profile == nil {
			continue
		}
		out[peer] = w.buildProfileUpdate(p, notice)
	}
	clear(w.dirtyProfiles)
	return out
}

func (w *World) buildProfileUpdate(p *playerState, notice string) protocol.ProfileUpdate {
	prof := p.profile
	bonuses := prof.StatBonuses()
	var equipped [3]string
	for i, slot := range progression.EquipmentSlotNames {
		if id, ok := prof.Equip.Equipped(slot); ok {
			equipped[i] = id
		}
	}

	var bag []protocol.BagItemView
	for i := range prof.Bag.Len() {
		st := prof.Bag.Slot(i)
		if st.Empty() {
			continue
		}
		bag = append(bag, protocol.BagItemView{
			Slot:   uint8(i),
			ItemID: st.Item,
			Count:  uint16(st.Count),
		})
	}

	var quests []protocol.QuestView
	for _, q := range w.bundle.Quests.Quests {
		st := prof.Quests.State(q.ID)
		if st == quest.Inactive {
			continue
		}
		var parts []string
		for _, obj := range prof.Quests.Objectives(q.ID) {
			txt := obj.Text
			if txt == "" {
				txt = obj.Target
			}
			parts = append(parts, fmt.Sprintf("%s %d/%d", txt, obj.Progress, obj.Required))
		}
		quests = append(quests, protocol.QuestView{
			Title:     q.Title,
			Summary:   strings.Join(parts, " · "),
			Completed: st == quest.Completed,
		})
	}

	return protocol.ProfileUpdate{
		Level:      uint16(prof.Level),
		XP:         uint32(prof.XP),
		NextXP:     uint32(prof.NextLevelXP()),
		Clears:     uint32(prof.Clears),
		BonusHP:    int32(math.Round(bonuses.MaxHealth)),
		BonusPower: int32(math.Round(bonuses.PowerBonus)),
		BonusSpeed: float32(bonuses.MoveSpeed),
		Equipped:   equipped,
		Bag:        bag,
		Quests:     quests,
		LastNotice: notice,
	}
}

func (p *playerState) damageMultiplier() float64 {
	if p.profile == nil {
		return 1.0
	}
	return p.profile.StatBonuses().DamageMultiplier()
}
