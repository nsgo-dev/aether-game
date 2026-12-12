package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// Onboarding tutorial (protocol.TutorialStep*): the server advances a character's step only when it observes the step's action itself, in order: walking tutorialMoveMeters on its own (teleports and knockbacks above tutorialMaxStepMeters per tick do not count), turning the camera by tutorialTurnRad, landing a normal attack (skill slot 1), casting any other class skill, picking up a ground loot drop (every overworld kill credited while at that step leaves one, see ensureTutorialLoot), equipping an item, and accepting a quest within tutorialNPCRange of a Sanctuary Town NPC. The step lives on the profile (progression.TutorialState), so it survives relogs and room moves, and a finished or skipped tutorial never comes back.
const (
	tutorialMoveMeters    = 6.0
	tutorialMaxStepMeters = 2.0
	tutorialTurnRad       = 1.0
	tutorialNPCRange      = 6.0
	// tutorialLootItem is the item a guaranteed tutorial drop holds (see ensureTutorialLoot).
	tutorialLootItem = "health-potion"
	// tutorialLootMinGold is the least gold a guaranteed tutorial drop carries, so picking it up always counts even when the bag is full.
	tutorialLootMinGold = 5
	// zoneTrackEveryTicks is how often LastZone is refreshed from a player's position.
	zoneTrackEveryTicks = 15
)

// tutorialStepNames are the zh-CN step names the server puts in its notices; the client shows its own localized step text from ExtTagTutorial.
var tutorialStepNames = [protocol.TutorialStepCount]string{
	"移动", "转动视角", "普通攻击", "释放技能", "拾取战利品", "穿戴装备", "与城镇 NPC 对话并接取任务",
}

// tutorialRuntime is the per-session progress inside the current tutorial step; the step itself is on the profile.
type tutorialRuntime struct {
	step     uint8
	primed   bool
	lastX    float32
	lastZ    float32
	lastYaw  float32
	progress float64
}

// tutorialActive reports whether p is a human whose tutorial still shows a step.
func tutorialActive(p *playerState) bool {
	return p != nil && !p.isBot && p.profile != nil && p.profile.Tutorial.Active()
}

// completeTutorialStep advances p's tutorial past step when step is the current one, persists it and tells the player.
func (w *World) completeTutorialStep(p *playerState, step uint8) {
	if !tutorialActive(p) || !p.profile.CompleteTutorialStep(step) {
		return
	}
	p.tut = tutorialRuntime{}
	w.persistProfile(p)
	msg := fmt.Sprintf("新手引导：已完成「%s」", tutorialStepNames[step])
	if p.profile.Tutorial.Done {
		msg = "新手引导全部完成！祝你在艾瑟大陆冒险愉快"
	}
	w.markProfileNotice(p.peerID, msg)
}

// skipTutorial ends p's tutorial at the player's request (protocol.ProfActTutorialSkip).
func (w *World) skipTutorial(p *playerState) {
	if p == nil || p.isBot || p.profile == nil {
		return
	}
	if err := p.profile.SkipTutorial(); err != nil {
		w.markProfileDirty(p.peerID, "新手引导已结束")
		return
	}
	p.tut = tutorialRuntime{}
	w.persistProfile(p)
	w.markProfileDirty(p.peerID, "已跳过新手引导")
}

// stepTutorialMotion advances the movement and camera steps from what the server saw p do this tick.
func (w *World) stepTutorialMotion(p *playerState) {
	if !tutorialActive(p) {
		return
	}
	step := p.profile.Tutorial.Step
	if !p.tut.primed || p.tut.step != step {
		p.tut = tutorialRuntime{step: step, primed: true, lastX: p.x, lastZ: p.z, lastYaw: p.lastInputYaw}
		return
	}
	switch step {
	case protocol.TutorialStepMove:
		d := math.Hypot(float64(p.x-p.tut.lastX), float64(p.z-p.tut.lastZ))
		p.tut.lastX, p.tut.lastZ = p.x, p.z
		if d <= tutorialMaxStepMeters {
			p.tut.progress += d
		}
		if p.tut.progress >= tutorialMoveMeters {
			w.completeTutorialStep(p, step)
		}
	case protocol.TutorialStepCamera:
		d := math.Mod(math.Abs(float64(p.lastInputYaw-p.tut.lastYaw)), 2*math.Pi)
		if d > math.Pi {
			d = 2*math.Pi - d
		}
		p.tut.lastYaw = p.lastInputYaw
		p.tut.progress += d
		if p.tut.progress >= tutorialTurnRad {
			w.completeTutorialStep(p, step)
		}
	}
}

// noteTutorialAbility is called when p's class skill at slot index idx activates: slot 1 is the normal attack, the others are skills.
func (w *World) noteTutorialAbility(p *playerState, idx int) {
	if !tutorialActive(p) {
		return
	}
	switch step := p.profile.Tutorial.Step; {
	case step == protocol.TutorialStepBasicAttack && idx == 0:
		w.completeTutorialStep(p, step)
	case step == protocol.TutorialStepSkill && idx > 0:
		w.completeTutorialStep(p, step)
	}
}

// tutorialCommandObserver records the state a command can change for the loot, equip and quest steps and returns the check to run after the command: it completes the current step only when the command really picked up loot, changed equipment, or accepted a quest next to a town NPC.
func (w *World) tutorialCommandObserver(p *playerState, cmd protocol.Command) func() {
	if !tutorialActive(p) {
		return func() {}
	}
	step := p.profile.Tutorial.Step
	switch {
	case step == protocol.TutorialStepLoot && cmd.Kind == protocol.CmdPickupLoot:
		before := w.lootOnGround()
		return func() {
			if w.lootOnGround() < before {
				w.completeTutorialStep(p, step)
			}
		}
	case step == protocol.TutorialStepEquip && (cmd.Kind == protocol.CmdEquipBagSlot || cmd.Kind == protocol.CmdAutoEquip):
		before := equippedSignature(p.profile)
		return func() {
			if equippedSignature(p.profile) != before {
				w.completeTutorialStep(p, step)
			}
		}
	case step == protocol.TutorialStepQuestFromNPC && cmd.Kind == protocol.CmdQuestAction && cmd.Arg < protocol.MaxQuests:
		quests := w.bundle.Quests.Quests
		idx := int(cmd.Arg - protocol.QuestActAcceptBase)
		if idx >= len(quests) {
			return func() {}
		}
		id := quests[idx].ID
		before := p.profile.QuestStateOf(id)
		return func() {
			if before != protocol.QuestStateActive && p.profile.QuestStateOf(id) == protocol.QuestStateActive && w.nearTownNPC(p) {
				w.completeTutorialStep(p, step)
			}
		}
	}
	return func() {}
}

// ensureTutorialLoot guarantees the loot step something to pick up: when p's tutorial is at the loot step and the overworld kill p was just credited for at (x, z) left no ground drop for p (an empty roll, or a pack follower, which never rolls loot), it drops one tutorialLootItem plus campGold/2 gold (at least tutorialLootMinGold) next to the corpse, owned by p. It returns the drop ID, or 0 when no drop was needed.
func (w *World) ensureTutorialLoot(p *playerState, x, z float32, campGold, dropped int) uint32 {
	if dropped > 0 || !tutorialActive(p) || p.profile.Tutorial.Step != protocol.TutorialStepLoot {
		return 0
	}
	item := tutorialLootItem
	if _, ok := w.bundle.Items.Item(item); !ok {
		item = ""
	}
	count := uint16(0)
	if item != "" {
		count = 1
	}
	return w.SpawnLootDrop(x+0.6, z, item, count, uint16(max(tutorialLootMinGold, campGold/2)), p.peerID)
}

// lootOnGround sums the items and gold still lying on the ground in this room.
func (w *World) lootOnGround() int {
	n := 0
	for _, d := range w.lootDrops {
		n += int(d.count) + int(d.gold)
	}
	return n
}

// equippedSignature lists the item in every equipment slot, so any equip changes it.
func equippedSignature(prof *progression.Profile) [protocol.EquipSlots]string {
	var out [protocol.EquipSlots]string
	for i, slot := range progression.EquipmentSlotNames {
		if i >= len(out) {
			break
		}
		if id, ok := prof.Equip.Equipped(slot); ok {
			out[i] = id
		}
	}
	return out
}

// nearTownNPC reports whether p stands within tutorialNPCRange of a Sanctuary Town NPC in the hub.
func (w *World) nearTownNPC(p *playerState) bool {
	if w.zone != protocol.ZoneHub {
		return false
	}
	for _, npc := range w.townNPCs {
		dx, dz := float64(p.x-npc.x), float64(p.z-npc.z)
		if dx*dx+dz*dz <= tutorialNPCRange*tutorialNPCRange {
			return true
		}
	}
	return false
}

// stepHubZoneTracking records each human's current biome (world.BiomeDef.Key) as the profile's LastZone, refreshed every zoneTrackEveryTicks.
func (w *World) stepHubZoneTracking() {
	if w.tick%zoneTrackEveryTicks != 0 {
		return
	}
	for _, p := range w.humanPlayers {
		if p.profile != nil && p.profile.SetLastZone(world.BiomeAt(p.x, p.z).Key) {
			w.persistProfile(p)
		}
	}
}

// instanceZoneKey is the LastZone value for this room's dungeon instance.
func (w *World) instanceZoneKey() string {
	return "instance:" + w.currentEncounter().ID
}

// stepInstanceZoneTracking records the dungeon instance as every human's LastZone while they are inside it.
func (w *World) stepInstanceZoneTracking() {
	if w.tick%zoneTrackEveryTicks != 0 {
		return
	}
	key := w.instanceZoneKey()
	for _, p := range w.humanPlayers {
		if p.profile != nil && p.profile.SetLastZone(key) {
			w.persistProfile(p)
		}
	}
}

// withOpenWorldProfileExt adds the tutorial state, every profession's skill, the world map's explored cells and the quest objective areas to a ProfileUpdate's extension block.
func (w *World) withOpenWorldProfileExt(p *playerState, upd protocol.ProfileUpdate) protocol.ProfileUpdate {
	prof := p.profile
	if prof == nil {
		return upd
	}
	upd.Ext = protocol.ExtSet(upd.Ext, protocol.ExtTagTutorial, protocol.AppendTutorial(nil, prof.Tutorial.View()))
	upd.Ext = protocol.ExtSet(upd.Ext, protocol.ExtTagProfessions, protocol.AppendProfessionSkills(nil, prof.ProfessionSkills()))
	return w.withWorldMapExt(p, upd)
}
