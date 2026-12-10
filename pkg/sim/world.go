// Package sim implements the pure-Go authoritative dungeon simulation shared by
// the dedicated server and the client's embedded loopback host. It has zero NSGo
// UI/GPU dependencies so it runs identically on headless servers and in tests.
package sim

import (
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/ability"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/stats"
	"github.com/nsgo-dev/game/pkg/world3d"
)

const (
	// DefaultTickRate is the fixed authoritative simulation rate in Hz.
	DefaultTickRate = 30
	// DefaultArenaRadius is the circular dungeon encounter boundary in meters.
	DefaultArenaRadius float32 = 18.0
	// BossEntityID is the stable entity identifier for the encounter boss.
	BossEntityID uint32 = 1
	// AddEntityBase is the starting EntityID for spawned encounter adds/crystals.
	AddEntityBase uint32 = 10
	// BotPeerBase is the PeerID namespace reserved for AI party members.
	BotPeerBase netplay.PeerID = 100000

	bossMoveSpeed        = 4.2
	bossMeleeRange       = 3.0
	bossMeleeP1Sec       = 2.0
	bossMeleeP2Sec       = 1.6
	bossAbilityP1Sec     = 6.5
	bossAbilityP2Sec     = 5.2
	bossNovaCastSec      = 2.2
	bossNovaRadius       = 4.5
	bossVoidBoltCastSec  = 2.0
	bossStackCastSec     = 2.8
	bossStackRadius      = 4.2
	bossStackTotalDamage = 180.0
	encounterResetSec    = 5.0
	wipeResetSec         = 3.0
	playerRespawnSec     = 6.0
	manaRegenPerSec      = 7.5
	maxPlayerStamina     = 100.0
	staminaRegenPerSec   = 24.0
	dashStaminaCost      = 22.0
	glideStaminaPerSec   = 8.0
	gravityAccel         = 24.0
	jumpImpulse          = 9.6
	eventTTL             = 12 // ticks (~400ms) so UDP/unreliable clients never miss combat events
)

type bossCastKind uint8

const (
	bossCastNone bossCastKind = iota
	bossCastSolarNova
	bossCastVoidBolt
	bossCastStack
)

type playerState struct {
	peerID        netplay.PeerID
	name          string
	classIdx      uint8
	gender        uint8
	appearance    protocol.Appearance
	classDef      data.ClassDef
	isBot         bool
	profile       *progression.Profile
	maxHealth     float64
	maxMana       float64
	x, y, z       float32
	vy            float32
	yaw           float32
	stamina       float32
	energy        float32
	comboStep     uint8
	comboTicks    int
	dashTicks     int
	gliding       bool
	prevJump      bool
	prevDash      bool
	prevUseHP     bool
	prevUseMP     bool
	targetID      uint32
	allyTarget    netplay.PeerID
	sheet         *stats.Sheet
	caster        *ability.Caster
	threat        int32
	damageDone    int32
	healingDone   int32
	respawnTicks  int
	pendingInput  protocol.Input
	hasInput      bool
	manaFrac      float64
	castTarget    netplay.PeerID
	castTargetX   float32
	castTargetZ   float32
	castSkillSlot uint8
	mountedID     uint8 // 0 = on foot, 1..5 = active mount ID
	lastClear     *protocol.DungeonClearView
	queue         lfgQueueState
}

type bossState struct {
	x, y, z         float32
	yaw             float32
	sheet           *stats.Sheet
	targetPeer      netplay.PeerID
	phase           uint8
	meleeCooldown   int
	abilityCooldown int
	abilityIndex    int
	castKind        bossCastKind
	castTicks       int
	castTotal       int
	castTargetPeer  netplay.PeerID
	telegraphX      float32
	telegraphZ      float32
	element         uint8
	elementTicks    int
}

type addState struct {
	entityID      uint32
	kind          uint8
	level         uint8
	name          string
	x, y, z       float32
	maxHP         float64
	sheet         *stats.Sheet
	element       uint8
	elementTicks  int
	pulseCooldown int
	shieldsBoss   bool
	xp            int
	gold          int
	shards        int
	rewardClaimed bool
}

type timedEvent struct {
	ev         protocol.CombatEvent
	expireTick uint64
}

// World is one authoritative dungeon encounter instance stepped at a fixed rate.
type World struct {
	roomID         uint64
	tickRate       int
	arenaRadius    float32
	tick           uint64
	zone           uint8
	encounterIdx   uint8
	difficulty     uint8
	encounterTicks uint64
	encounterState uint8
	resetTicks     int
	fillBots        bool
	activeRandomRun bool
	activeRandomCTA bool
	bundle          *data.Bundle
	terrain        *world3d.Heightmap
	store          progression.Store
	dirtyProfiles  map[netplay.PeerID]string

	boss        bossState
	adds        []*addState
	wildMobs    []*wildMobState
	players     map[netplay.PeerID]*playerState
	nextEventID uint32
	events      []timedEvent
	rollState   uint64
}

// NewWorld constructs an authoritative dungeon encounter for roomID.
func NewWorld(roomID uint64, tickRate int) (*World, error) {
	if tickRate <= 0 {
		tickRate = DefaultTickRate
	}
	bundle, err := data.Load()
	if err != nil {
		return nil, err
	}
	w := &World{
		roomID:        roomID,
		tickRate:      tickRate,
		arenaRadius:   DefaultArenaRadius,
		zone:          protocol.ZoneDungeon,
		bundle:        bundle,
		terrain:       world.OverworldTerrain(),
		store:         progression.NewMemoryStore(),
		dirtyProfiles: make(map[netplay.PeerID]string),
		players:       make(map[netplay.PeerID]*playerState),
	}
	w.initOverworldMobs()
	if err := w.resetEncounter(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *World) difficultyHPScale() float64 {
	switch w.difficulty {
	case 1:
		return 1.5
	case 2:
		return 2.2
	default:
		return 1.0
	}
}

func (w *World) difficultyDamageScale() float64 {
	switch w.difficulty {
	case 1:
		return 1.25
	case 2:
		return 1.55
	default:
		return 1.0
	}
}

func (w *World) bossScaledMaxHP() float64 {
	return math.Round(w.currentEncounter().BossMaxHP * w.difficultyHPScale())
}

// SetFillBots enables or disables automatic AI party companions for missing trinity roles.
func (w *World) SetFillBots(enabled bool) {
	w.fillBots = enabled
	w.syncBots()
}

// TickRate returns the fixed simulation rate in Hz.
func (w *World) TickRate() int { return w.tickRate }

// ArenaRadius returns the circular arena radius in meters.
func (w *World) ArenaRadius() float32 { return w.arenaRadius }

// Tick returns the total number of fixed steps advanced.
func (w *World) Tick() uint64 { return w.tick }

// PlayerCount returns the total seated players (including active AI companions).
func (w *World) PlayerCount() int { return len(w.players) }

// HumanCount returns the number of non-bot seated players.
func (w *World) HumanCount() int {
	n := 0
	for _, p := range w.players {
		if !p.isBot {
			n++
		}
	}
	return n
}

func newCombatSheet(maxHP, maxMana, moveSpeed float64) (*stats.Sheet, error) {
	return stats.NewSheet(
		stats.Def{Name: "health", Base: maxHP, Min: stats.Float(0), Max: stats.Float(maxHP)},
		stats.Def{Name: "mana", Base: maxMana, Min: stats.Float(0), Max: stats.Float(maxMana)},
		stats.Def{Name: "move_speed", Base: moveSpeed, Min: stats.Float(1), Max: stats.Float(20)},
		stats.Def{Name: "damage_taken", Base: 1.0, Min: stats.Float(0.25), Max: stats.Float(3.0)},
		stats.Def{Name: "damage_mult", Base: 1.0, Min: stats.Float(0.25), Max: stats.Float(3.0)},
		stats.Def{Name: "heal_mult", Base: 1.0, Min: stats.Float(0.25), Max: stats.Float(3.0)},
		stats.Def{Name: "crit_bonus", Base: 0.0, Min: stats.Float(-0.5), Max: stats.Float(0.60)},
	)
}

// EncounterIndex returns the active dungeon wing index (0=Aether Spire, 1=Frostspire Sanctum).
func (w *World) EncounterIndex() uint8 { return w.encounterIdx }

func (w *World) currentEncounter() data.EncounterDef {
	return w.bundle.EncounterByIndex(w.encounterIdx)
}

func (w *World) resetEncounter() error {
	sheet, err := newCombatSheet(w.bossScaledMaxHP(), 0, bossMoveSpeed)
	if err != nil {
		return fmt.Errorf("sim: boss sheet: %w", err)
	}
	w.boss = bossState{
		x:               0,
		y:               0,
		z:               -6,
		yaw:             0,
		sheet:           sheet,
		phase:           1,
		meleeCooldown:   w.secToTicks(1.5),
		abilityCooldown: w.secToTicks(3.5),
	}
	w.adds = nil
	w.spawnVanguardAdds()
	w.encounterState = protocol.EncounterActive
	w.encounterTicks = 0
	w.resetTicks = 0

	// Reset all seated party members to starting positions and full resources.
	ids := w.sortedPeerIDs()
	for idx, id := range ids {
		p := w.players[id]
		w.applyProfileStats(p, true)
		p.caster.Reset()
		p.threat = 0
		p.damageDone = 0
		p.healingDone = 0
		p.respawnTicks = 0
		p.lastClear = nil
		p.x, p.z = spawnPosForIndex(idx)
		p.y = 0
		p.vy = 0
		p.gliding = false
		p.stamina = p.maxStamina()
		p.energy = 40
		p.comboStep = 0
		p.comboTicks = 0
		p.yaw = math.Pi
	}
	return nil
}

func spawnPosForIndex(idx int) (float32, float32) {
	// Place the first player centered south facing the boss / hub portal,
	// fanning subsequent party members symmetrically left and right.
	var angle float64
	if idx > 0 {
		rank := (idx + 1) / 2
		sign := -1.0
		if idx%2 == 0 {
			sign = 1.0
		}
		angle = sign * float64(rank) * 0.55
	}
	const spawnR = 8.2
	return float32(math.Sin(angle) * spawnR), float32(math.Cos(angle) * spawnR)
}

// AddPlayer spawns or updates a human player entity in the encounter using the default female silhouette.
func (w *World) AddPlayer(peer netplay.PeerID, name string, classIdx uint8) error {
	return w.AddPlayerWithAppearance(peer, name, classIdx, protocol.GenderFemale, protocol.DefaultAppearance(classIdx))
}

// AddPlayerWithAppearance spawns or updates a human player entity with custom face & style appearance.
func (w *World) AddPlayerWithAppearance(peer netplay.PeerID, name string, classIdx, gender uint8, ap protocol.Appearance) error {
	if err := w.addParticipant(peer, name, classIdx, gender%2, ap.Normalize(), false); err != nil {
		return err
	}
	w.syncBots()
	return nil
}

func (w *World) addParticipant(peer netplay.PeerID, name string, classIdx, gender uint8, ap protocol.Appearance, isBot bool) error {
	if existing, ok := w.players[peer]; ok {
		if name != "" {
			existing.name = name
		}
		existing.gender = gender % 2
		existing.appearance = ap.Normalize()
		return nil
	}
	classCount := uint8(len(w.bundle.Classes.Classes))
	normClass := classIdx % classCount
	classDef := w.bundle.ClassByIndex(normClass)
	if name == "" {
		name = fmt.Sprintf("%s-%d", classDef.Name, peer)
	}
	sheet, err := newCombatSheet(classDef.MaxHealth, classDef.MaxMana, classDef.MoveSpeed)
	if err != nil {
		return fmt.Errorf("sim: player sheet: %w", err)
	}

	caster, err := ability.NewCaster(w.bundle.Abilities, w.tickRate)
	if err != nil {
		return fmt.Errorf("sim: player caster: %w", err)
	}
	caster.Sheet = sheet
	caster.Effects = w.bundle.Stats
	caster.Source = fmt.Sprintf("peer-%d", peer)

	sx, sz := spawnPosForIndex(len(w.players))
	p := &playerState{
		peerID:    peer,
		name:       name,
		classIdx:   normClass,
		gender:     gender % 2,
		appearance: ap.Normalize(),
		classDef:   classDef,
		isBot:     isBot,
		maxHealth: classDef.MaxHealth,
		maxMana:   classDef.MaxMana,
		x:         sx,
		y:         0,
		z:         sz,
		yaw:       math.Pi,
		stamina:   maxPlayerStamina,
		energy:    40,
		targetID:  BossEntityID,
		sheet:     sheet,
		caster:    caster,
	}

	caster.OnEvent = func(ev ability.Event) {
		if ev.Kind == ability.EventActivated {
			w.onAbilityActivated(p, ev.Ability)
		}
	}

	w.players[peer] = p
	w.initPlayerProfile(p)
	return nil
}

// RemovePlayer removes a disconnected human peer from the encounter.
func (w *World) RemovePlayer(peer netplay.PeerID) {
	delete(w.players, peer)
	if w.boss.targetPeer == peer {
		w.boss.targetPeer = 0
	}
	w.syncBots()
}

// ApplyInput queues the latest client input for peer, consumed on the next Step.
func (w *World) ApplyInput(peer netplay.PeerID, in protocol.Input) {
	p, ok := w.players[peer]
	if !ok || p.isBot {
		return
	}
	if p.hasInput {
		if in.CastSlot == 0 && p.pendingInput.CastSlot != 0 {
			in.CastSlot = p.pendingInput.CastSlot
		}
		in.Flags |= p.pendingInput.Flags
	}
	p.pendingInput = in
	p.hasInput = true
}

// Step advances the entire dungeon encounter by one fixed simulation tick.
func (w *World) Step() {
	w.tick++
	w.pruneEvents()
	w.stepDungeonQueue()

	dt := float32(1.0 / float64(w.tickRate))
	peerIDs := w.sortedPeerIDs()

	// Check for explicit restart request from any human player.
	for _, id := range peerIDs {
		p := w.players[id]
		if !p.isBot && p.hasInput && p.pendingInput.Flags&protocol.InputFlagRestart != 0 {
			p.pendingInput.Flags &^= protocol.InputFlagRestart
			_ = w.resetEncounter()
			return
		}
	}

	// Sanctuary Hub / Open World Windrise Plains: full 3D movement, wild monsters, waypoints, and portals.
	if w.zone == protocol.ZoneHub {
		w.stepOverworld(peerIDs, dt)
		return
	}

	// If encounter ended (victory or wipe), count down to auto-reset.
	if w.encounterState != protocol.EncounterActive {
		if w.resetTicks > 0 {
			w.resetTicks--
			if w.resetTicks == 0 {
				_ = w.resetEncounter()
			}
		}
		return
	}

	if len(peerIDs) > 0 {
		w.encounterTicks++
	}

	// Drive AI companions before processing player actions.
	for _, id := range peerIDs {
		p := w.players[id]
		if p.isBot {
			w.driveBot(p, peerIDs)
		}
	}

	for _, id := range peerIDs {
		w.stepPlayer(w.players[id], peerIDs, dt)
	}
	w.stepBoss(peerIDs, dt)

	// Check victory or full-party wipe transitions.
	// Victory remains open until players click Retry / Next Dungeon / Return Hub
	// in the Victory Settlement overlay (resetTicks = 0).
	if w.boss.sheet.Value("health") <= 0 {
		w.encounterState = protocol.EncounterVictory
		w.resetTicks = 0
		w.boss.castKind = bossCastNone
		w.boss.castTicks = 0
		w.boss.castTotal = 0
		w.awardVictoryRewards()
		return
	}
	if len(peerIDs) > 0 && w.aliveCount(peerIDs) == 0 {
		w.encounterState = protocol.EncounterWipe
		w.resetTicks = w.secToTicks(wipeResetSec)
		w.boss.castKind = bossCastNone
		w.boss.castTicks = 0
		w.boss.castTotal = 0
	}
}

func (w *World) aliveCount(peerIDs []netplay.PeerID) int {
	n := 0
	for _, id := range peerIDs {
		if w.players[id].sheet.Value("health") > 0 {
			n++
		}
	}
	return n
}

func (w *World) stepPlayer(p *playerState, peerIDs []netplay.PeerID, dt float32) {
	p.sheet.Step()

	if p.sheet.Value("health") <= 0 {
		p.caster.Cancel()
		p.mountedID = 0
		if p.respawnTicks == 0 {
			p.respawnTicks = w.secToTicks(playerRespawnSec)
		} else {
			p.respawnTicks--
			if p.respawnTicks == 0 && w.encounterState == protocol.EncounterActive {
				_ = p.sheet.SetBase("health", p.maxHealth*0.75)
				_ = p.sheet.SetBase("mana", p.maxMana*0.75)
				p.sheet.RemoveEffectsByTag("status.debuff.curse")
				p.x, p.z = 0, 10
				p.threat = 0
			}
		}
		p.hasInput = false
		return
	}

	// Passive mana regeneration.
	curMana := p.sheet.Value("mana")
	if curMana < p.maxMana {
		p.manaFrac += manaRegenPerSec * float64(dt)
		if p.manaFrac >= 1 {
			gain := math.Floor(p.manaFrac)
			p.manaFrac -= gain
			_ = p.sheet.SetBase("mana", math.Min(p.maxMana, curMana+gain))
		}
	}

	var in protocol.Input
	if p.hasInput {
		in = p.pendingInput
		p.hasInput = false
	}

	if in.Flags&protocol.InputFlagTabTarget != 0 {
		p.targetID = w.nextEnemyTarget(p.targetID)
	} else if in.TargetID != 0 {
		p.targetID = in.TargetID
	}
	if w.zone == protocol.ZoneDungeon {
		if p.targetID != BossEntityID && w.findAliveAdd(p.targetID) == nil {
			p.targetID = BossEntityID
		}
	} else {
		curMob := w.findAliveWildMob(p.targetID)
		if curMob == nil || math.Hypot(float64(curMob.x-p.x), float64(curMob.z-p.z)) > 36 {
			if near := w.nearestAliveWildMob(p.x, p.z, 28); near != nil {
				p.targetID = near.entityID
			} else {
				p.targetID = 0
			}
		}
	}
	if in.AllyTarget != 0 {
		if _, ok := w.players[netplay.PeerID(in.AllyTarget)]; ok {
			p.allyTarget = netplay.PeerID(in.AllyTarget)
		}
	}

	// Quick-use consumable potions (rising edge on Q / 5 / 6).
	useHP := in.Flags&protocol.InputFlagUseHP != 0
	if useHP && !p.prevUseHP && !p.isBot && p.profile != nil && p.sheet.Value("health") < p.maxHealth {
		if p.profile.UseConsumable("health-potion") {
			heal := math.Round(p.maxHealth * 0.45)
			_ = p.sheet.SetBase("health", math.Min(p.maxHealth, p.sheet.Value("health")+heal))
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "Used Health Potion")
			w.emitEvent(protocol.CombatEvent{
				Kind:       protocol.EventHeal,
				SourcePeer: uint32(p.peerID),
				TargetID:   uint32(p.peerID),
				ToX:        p.x,
				ToZ:        p.z,
				Value:      int32(heal),
				Label:      "Health Potion",
			})
		}
	}
	p.prevUseHP = useHP

	useMP := in.Flags&protocol.InputFlagUseMP != 0
	if useMP && !p.prevUseMP && !p.isBot && p.profile != nil && p.sheet.Value("mana") < p.maxMana {
		if p.profile.UseConsumable("mana-potion") {
			gain := math.Round(p.maxMana * 0.50)
			_ = p.sheet.SetBase("mana", math.Min(p.maxMana, p.sheet.Value("mana")+gain))
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "Used Mana Potion")
		}
	}
	p.prevUseMP = useMP

	// Ground height under current position.
	groundY := float32(0)
	if w.zone == protocol.ZoneHub {
		groundY = world.GroundHeight(w.terrain, p.x, p.z)
	}
	grounded := p.y <= groundY+0.05 && p.vy <= 0

	// Jump & Wind-Gliding (Space rising edge: jump from ground, or toggle glider while airborne).
	jumpNow := in.Flags&protocol.InputFlagJump != 0
	if jumpNow && !p.prevJump {
		if grounded {
			if p.mountedID > 0 {
				p.vy = jumpImpulse * 1.18
			} else {
				p.vy = jumpImpulse
			}
			p.gliding = false
			grounded = false
			if _, phase, _, active := p.caster.Active(); active && phase == ability.PhaseCasting {
				p.caster.Cancel()
			}
		} else if p.gliding {
			p.gliding = false
		} else if p.stamina > 8 {
			p.gliding = true
			p.mountedID = 0
		}
	}
	p.prevJump = jumpNow

	// Dodge-Dash (Shift rising edge: 0.28s high-speed burst + i-frames, costs 22 stamina).
	dashNow := in.Flags&protocol.InputFlagDash != 0
	if dashNow && !p.prevDash && p.dashTicks == 0 && p.stamina >= dashStaminaCost {
		p.stamina -= dashStaminaCost
		p.dashTicks = w.secToTicks(0.28)
		p.gliding = false
		if _, phase, _, active := p.caster.Active(); active && phase == ability.PhaseCasting {
			p.caster.Cancel()
		}
	}
	p.prevDash = dashNow

	if p.dashTicks > 0 {
		p.dashTicks--
	}
	if p.comboTicks > 0 {
		p.comboTicks--
		if p.comboTicks == 0 {
			p.comboStep = 0
		}
	}

	// Horizontal movement (enhanced speed while dashing or wind-gliding).
	mx, mz := in.MoveX, in.MoveZ
	mag := float32(math.Hypot(float64(mx), float64(mz)))
	if mag > 0.05 || p.dashTicks > 0 {
		if mag > 0.05 {
			if mag > 1 {
				mx /= mag
				mz /= mag
			}
			p.yaw = float32(math.Atan2(float64(mx), float64(mz)))
		} else {
			mx = float32(math.Sin(float64(p.yaw)))
			mz = float32(math.Cos(float64(p.yaw)))
		}
		speed := float32(p.sheet.Value("move_speed"))
		if p.mountedID > 0 {
			speed *= p.mountSpeedMultiplier()
		}
		if p.dashTicks > 0 {
			speed *= 2.1
		} else if p.gliding {
			if speed < 9.4 {
				speed = 9.4
			}
		}
		p.x += mx * speed * dt
		p.z += mz * speed * dt
		if w.zone == protocol.ZoneHub {
			p.x = clampF32(p.x, -world.OverworldHalfExtent, world.OverworldHalfExtent)
			p.z = clampF32(p.z, -world.OverworldHalfExtent, world.OverworldHalfExtent)
		} else {
			p.x, p.z = clampArena(p.x, p.z, w.arenaRadius-0.8)
		}

		if _, phase, _, active := p.caster.Active(); active && phase == ability.PhaseCasting {
			p.caster.Cancel()
		}
	} else if in.Yaw != 0 {
		p.yaw = in.Yaw
	}

	// Vertical gravity & Wind-Glider physics + Stamina update.
	newGroundY := float32(0)
	if w.zone == protocol.ZoneHub {
		newGroundY = world.GroundHeight(w.terrain, p.x, p.z)
	}
	if p.y > newGroundY+0.02 || p.vy > 0 {
		p.vy -= gravityAccel * dt
		if p.gliding {
			if p.stamina <= 0 {
				p.gliding = false
			} else {
				p.stamina = float32(math.Max(0, float64(p.stamina)-glideStaminaPerSec*float64(dt)))
				if p.vy < -2.4 {
					p.vy = -2.4
				}
			}
		}
		p.y += p.vy * dt
		if p.y <= newGroundY {
			p.y = newGroundY
			p.vy = 0
			p.gliding = false
		}
	} else {
		p.y = newGroundY
		p.vy = 0
		p.gliding = false
		maxStam := p.maxStamina()
		if p.dashTicks == 0 && p.stamina < maxStam {
			p.stamina = float32(math.Min(float64(maxStam), float64(p.stamina)+staminaRegenPerSec*float64(dt)))
		}
	}

	if in.CastSlot >= 1 && in.CastSlot <= protocol.AbilitySlots {
		if p.mountedID > 0 {
			p.mountedID = 0
		}
		w.tryCastSlot(p, in.CastSlot, peerIDs)
	}

	p.caster.Update(nil)
}

func (w *World) tryCastSlot(p *playerState, slot uint8, peerIDs []netplay.PeerID) {
	idx := int(slot - 1)
	if idx < 0 || idx >= len(p.classDef.Skills) {
		return
	}
	sk := p.classDef.Skills[idx]
	if p.sheet.Value("mana") < sk.ManaCost {
		return
	}
	if sk.EnergyCost > 0 && float64(p.energy) < sk.EnergyCost {
		return
	}

	var targetSheet *stats.Sheet
	var targetPeer netplay.PeerID
	var tx, tz float32

	switch sk.Kind {
	case data.SkillSelfBuff, data.SkillPartyBuff:
		targetSheet = p.sheet
		targetPeer = p.peerID
		tx, tz = p.x, p.z

	case data.SkillAoE, data.SkillBurst:
		// Support self-centered (Vanguard/Cleric) and target-centered (Arcanist) AoE/Burst.
		targetSheet = p.sheet
		targetPeer = p.peerID
		tx, tz = p.x, p.z
		if w.zone == protocol.ZoneDungeon && w.boss.sheet.Value("health") > 0 {
			dist := math.Hypot(float64(w.boss.x-p.x), float64(w.boss.z-p.z))
			if sk.Range <= 0 || dist <= sk.Range {
				targetSheet = w.boss.sheet
				targetPeer = 0
				tx, tz = w.boss.x, w.boss.z
				p.yaw = float32(math.Atan2(float64(w.boss.x-p.x), float64(w.boss.z-p.z)))
			}
		} else if w.zone == protocol.ZoneHub {
			rng := sk.Range
			if rng <= 0 {
				rng = sk.AoERadius
			}
			if mob := w.nearestAliveWildMob(p.x, p.z, rng); mob != nil {
				p.targetID = mob.entityID
				targetSheet = mob.sheet
				targetPeer = 0
				tx, tz = mob.x, mob.z
				p.yaw = float32(math.Atan2(float64(mob.x-p.x), float64(mob.z-p.z)))
			} else if p.classDef.Role == "dps" {
				// Arcanist AoE/Burst can still detonate directly in front of the hero for open-world feel.
				tx = p.x + float32(math.Sin(float64(p.yaw)))*6.0
				tz = p.z + float32(math.Cos(float64(p.yaw)))*6.0
			}
		}

	case data.SkillHealAlly:
		ally := w.resolveFriendlyTarget(p, peerIDs, false)
		if ally == nil {
			return
		}
		if sk.Range > 0 && math.Hypot(float64(ally.x-p.x), float64(ally.z-p.z)) > sk.Range {
			return
		}
		targetSheet = ally.sheet
		targetPeer = ally.peerID
		tx, tz = ally.x, ally.z
		if ally.peerID != p.peerID {
			p.yaw = float32(math.Atan2(float64(ally.x-p.x), float64(ally.z-p.z)))
		}

	case data.SkillDispel:
		ally := w.resolveFriendlyTarget(p, peerIDs, true)
		if ally == nil {
			return
		}
		targetSheet = ally.sheet
		targetPeer = ally.peerID
		tx, tz = ally.x, ally.z

	default: // SkillDamage, SkillTaunt, SkillInterrupt
		if w.zone == protocol.ZoneHub {
			mob := w.findAliveWildMob(p.targetID)
			if mob == nil || (sk.Range > 0 && math.Hypot(float64(mob.x-p.x), float64(mob.z-p.z)) > sk.Range) {
				rng := sk.Range
				if rng <= 0 {
					rng = 14.0
				}
				mob = w.nearestAliveWildMob(p.x, p.z, rng)
			}
			if mob == nil {
				return
			}
			p.targetID = mob.entityID
			targetSheet = mob.sheet
			targetPeer = 0
			tx, tz = mob.x, mob.z
			p.yaw = float32(math.Atan2(float64(mob.x-p.x), float64(mob.z-p.z)))
			break
		}
		if sk.Kind == data.SkillDamage {
			if add := w.findAliveAdd(p.targetID); add != nil {
				dist := math.Hypot(float64(add.x-p.x), float64(add.z-p.z))
				if sk.Range > 0 && dist > sk.Range {
					return
				}
				targetSheet = add.sheet
				targetPeer = 0
				tx, tz = add.x, add.z
				p.yaw = float32(math.Atan2(float64(add.x-p.x), float64(add.z-p.z)))
				break
			}
		}
		if w.boss.sheet.Value("health") <= 0 {
			return
		}
		dist := math.Hypot(float64(w.boss.x-p.x), float64(w.boss.z-p.z))
		if sk.Range > 0 && dist > sk.Range {
			return
		}
		targetSheet = w.boss.sheet
		targetPeer = 0
		tx, tz = w.boss.x, w.boss.z
		p.yaw = float32(math.Atan2(float64(w.boss.x-p.x), float64(w.boss.z-p.z)))
	}

	// Capture boss HP before instant abilities resolve so we can track damage accurately.
	p.castTarget = targetPeer
	p.castTargetX = tx
	p.castTargetZ = tz
	p.castSkillSlot = slot

	_ = p.caster.TryActivateOn(sk.ID, targetSheet)
}

func (w *World) resolveFriendlyTarget(p *playerState, peerIDs []netplay.PeerID, preferCursed bool) *playerState {
	if preferCursed {
		if p.allyTarget != 0 {
			if ally, ok := w.players[p.allyTarget]; ok && ally.sheet.Value("health") > 0 && ally.sheet.HasTag("status.debuff.curse") {
				return ally
			}
		}
		for _, id := range peerIDs {
			ally := w.players[id]
			if ally.sheet.Value("health") > 0 && ally.sheet.HasTag("status.debuff.curse") {
				return ally
			}
		}
	}
	if p.allyTarget != 0 {
		if ally, ok := w.players[p.allyTarget]; ok && ally.sheet.Value("health") > 0 {
			return ally
		}
	}
	// Smart-heal fallback: lowest health ratio among alive party members.
	var lowest *playerState
	lowestRatio := 2.0
	for _, id := range peerIDs {
		ally := w.players[id]
		hp := ally.sheet.Value("health")
		if hp <= 0 {
			continue
		}
		ratio := hp / ally.classDef.MaxHealth
		if lowest == nil || ratio < lowestRatio {
			lowest = ally
			lowestRatio = ratio
		}
	}
	return lowest
}

func (w *World) onAbilityActivated(p *playerState, abilityID string) {
	idx := -1
	for i, sk := range p.classDef.Skills {
		if sk.ID == abilityID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	sk := p.classDef.Skills[idx]
	_ = p.sheet.SetBase("mana", math.Max(0, p.sheet.Value("mana")-sk.ManaCost))
	if sk.EnergyCost > 0 {
		p.energy = float32(math.Max(0, float64(p.energy)-sk.EnergyCost))
	} else if sk.EnergyGain > 0 {
		p.energy = float32(math.Min(100, float64(p.energy)+sk.EnergyGain))
	}
	rankMult := p.skillRankMultiplier(abilityID)

	baseThreat := float64(sk.Threat) * p.classDef.ThreatMultiplier
	p.threat += int32(math.Round(baseThreat))

	switch sk.Kind {
	case data.SkillDamage:
		est := estimateSkillMagnitude(abilityID)
		comboMult := 1.0
		comboLabel := sk.Label
		// Slot 1 drives a 3-hit Genshin Normal Attack combo chain (3rd hit finisher: 1.45x + bonus energy).
		if idx == 0 {
			p.comboStep = (p.comboStep % 3) + 1
			p.comboTicks = w.secToTicks(3.2)
			if p.comboStep == 3 {
				comboMult = 1.45
				p.energy = float32(math.Min(100, float64(p.energy)+12))
				comboLabel = sk.Label + " III"
			}
		}
		targetID := BossEntityID
		tx, tz := w.boss.x, w.boss.z
		targetSheet := w.boss.sheet
		targetElem := &w.boss.element
		targetElemTicks := &w.boss.elementTicks
		hittingBoss := w.zone == protocol.ZoneDungeon

		if w.zone == protocol.ZoneHub {
			wildTarget := w.findAliveWildMob(p.targetID)
			if wildTarget == nil {
				return
			}
			targetID = wildTarget.entityID
			tx, tz = wildTarget.x, wildTarget.z
			targetSheet = wildTarget.sheet
			targetElem = &wildTarget.element
			targetElemTicks = &wildTarget.elementTicks
			wildTarget.lastAttacker = p.peerID
			hittingBoss = false
		} else if add := w.findAliveAdd(p.targetID); add != nil {
			targetID = add.entityID
			tx, tz = add.x, add.z
			targetSheet = add.sheet
			targetElem = &add.element
			targetElemTicks = &add.elementTicks
			hittingBoss = false
		}

		mult := p.damageMultiplier() * rankMult * comboMult
		if mult > 1.0 && est > 0 {
			extra := math.Round(float64(est) * (mult - 1.0))
			_ = targetSheet.SetBase("health", math.Max(0, targetSheet.Value("health")-extra))
			est += int32(extra)
		}
		if hittingBoss {
			if w.hasAliveAdds() && est > 0 {
				refund := math.Round(float64(est) * 0.50)
				_ = w.boss.sheet.SetBase("health", math.Min(w.bossScaledMaxHP(), w.boss.sheet.Value("health")+refund))
				est -= int32(refund)
			}
			if w.boss.sheet.HasTag("status.debuff.exposed") && est > 0 {
				bonus := math.Round(float64(est) * 0.30)
				_ = w.boss.sheet.SetBase("health", math.Max(0, w.boss.sheet.Value("health")-bonus))
				est += int32(bonus)
			}
		}

		// Critical Hit check (1.65x damage).
		evKind := protocol.EventCastHit
		if est > 0 && w.rollCrit(p.critChance()) {
			critBonus := math.Round(float64(est) * 0.65)
			_ = targetSheet.SetBase("health", math.Max(0, targetSheet.Value("health")-critBonus))
			est += int32(critBonus)
			evKind = protocol.EventCritHit
		}

		p.damageDone += est
		w.emitEvent(protocol.CombatEvent{
			Kind:       evKind,
			SourcePeer: uint32(p.peerID),
			TargetID:   targetID,
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        tx,
			ToZ:        tz,
			Value:      est,
			Label:      comboLabel,
		})

		// Genshin-style Elemental Aura & Reaction resolution.
		if inElem := skillElement(abilityID); inElem != protocol.ElementNone && est > 0 {
			newElem, reactDmg, reactLabel, expose := resolveElementalReaction(*targetElem, inElem, float64(est), p.reactionMultiplier())
			*targetElem = newElem
			if newElem != protocol.ElementNone {
				*targetElemTicks = w.secToTicks(8.0)
			} else {
				*targetElemTicks = 0
			}
			if reactDmg > 0 {
				_ = targetSheet.SetBase("health", math.Max(0, targetSheet.Value("health")-reactDmg))
				p.damageDone += int32(reactDmg)
				if expose && hittingBoss {
					if eff, ok := w.bundle.Effects["boss-exposed"]; ok {
						_, _ = w.boss.sheet.Apply(p.caster.Source, eff)
					}
				}
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventReaction,
					SourcePeer: uint32(p.peerID),
					TargetID:   targetID,
					FromX:      p.x,
					FromZ:      p.z,
					ToX:        tx,
					ToZ:        tz,
					Value:      int32(reactDmg),
					Label:      reactLabel,
				})
			}
		}

	case data.SkillTaunt:
		maxThreat := p.threat
		for _, other := range w.players {
			if other.threat > maxThreat {
				maxThreat = other.threat
			}
		}
		p.threat = maxThreat + 180
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventTaunt,
			SourcePeer: uint32(p.peerID),
			TargetID:   BossEntityID,
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        w.boss.x,
			ToZ:        w.boss.z,
			Label:      sk.Label,
		})

	case data.SkillInterrupt:
		est := estimateSkillMagnitude(abilityID)
		p.damageDone += est
		if w.boss.castKind == bossCastVoidBolt && w.boss.castTotal > 0 {
			w.boss.castKind = bossCastNone
			w.boss.castTicks = 0
			w.boss.castTotal = 0
			w.boss.abilityCooldown = w.secToTicks(3.2)
			if eff, ok := w.bundle.Effects["boss-exposed"]; ok {
				_, _ = w.boss.sheet.Apply(p.caster.Source, eff)
			}
			w.emitEvent(protocol.CombatEvent{
				Kind:       protocol.EventInterrupt,
				SourcePeer: uint32(p.peerID),
				TargetID:   BossEntityID,
				FromX:      p.x,
				FromZ:      p.z,
				ToX:        w.boss.x,
				ToZ:        w.boss.z,
				Value:      est,
				Label:      "Interrupted!",
			})
		} else {
			w.emitEvent(protocol.CombatEvent{
				Kind:       protocol.EventCastHit,
				SourcePeer: uint32(p.peerID),
				TargetID:   BossEntityID,
				FromX:      p.x,
				FromZ:      p.z,
				ToX:        w.boss.x,
				ToZ:        w.boss.z,
				Value:      est,
				Label:      sk.Label,
			})
		}

	case data.SkillHealAlly:
		healVal := int32(math.Round(74.0 * p.healMultiplier()))
		if extra := healVal - 74; extra > 0 {
			if ally, ok := w.players[p.castTarget]; ok && ally.sheet.Value("health") > 0 {
				_ = ally.sheet.SetBase("health", math.Min(ally.maxHealth, ally.sheet.Value("health")+float64(extra)))
			}
		}
		p.healingDone += healVal
		tx, tz := p.castTargetX, p.castTargetZ
		if ally, ok := w.players[p.castTarget]; ok {
			tx, tz = ally.x, ally.z
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.castTarget),
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        tx,
			ToZ:        tz,
			Value:      healVal,
			Label:      sk.Label,
		})

	case data.SkillDispel:
		removed := 0
		for _, ally := range w.players {
			if ally.sheet.Value("health") > 0 {
				removed += ally.sheet.RemoveEffectsByTag("status.debuff.curse")
			}
		}
		p.healingDone += 28
		tx, tz := p.x, p.z
		if ally, ok := w.players[p.castTarget]; ok {
			tx, tz = ally.x, ally.z
		}
		label := sk.Label
		if removed > 0 {
			label = fmt.Sprintf("Dispelled x%d", removed)
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventDispel,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.castTarget),
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        tx,
			ToZ:        tz,
			Value:      int32(removed),
			Label:      label,
		})

	case data.SkillPartyBuff:
		wardEff, hasWard := w.bundle.Effects["sanctuary-ward"]
		hotEff, hasHot := w.bundle.Effects["sanctuary-hot"]
		for _, ally := range w.players {
			if ally.sheet.Value("health") <= 0 {
				continue
			}
			if hasWard {
				_, _ = ally.sheet.Apply(p.caster.Source, wardEff)
			}
			if hasHot {
				_, _ = ally.sheet.Apply(p.caster.Source, hotEff)
			}
		}
		p.healingDone += 42
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        p.x,
			ToZ:        p.z,
			Value:      42,
			Label:      sk.Label,
		})

	case data.SkillAoE, data.SkillBurst:
		w.resolveAoEOrBurst(p, sk, rankMult)
	}
}

func (w *World) resolveAoEOrBurst(p *playerState, sk data.SkillSlotDef, rankMult float64) {
	cx, cz := p.castTargetX, p.castTargetZ
	rad := sk.AoERadius
	if rad <= 0 {
		rad = 7.0
	}
	inElem := skillElement(sk.ID)
	baseDmg := float64(estimateSkillMagnitude(sk.ID)) * p.damageMultiplier() * rankMult
	guaranteedCrit := sk.ID == "celestial-cataclysm"

	// Party-wide support components for Cleric AoE/Burst and Vanguard Ultimate.
	if sk.ID == "radiant-bloom" || sk.ID == "astral-benediction" {
		rawHeal := 56.0
		if sk.ID == "astral-benediction" {
			rawHeal = 120.0
		}
		healAmt := math.Round(rawHeal * p.healMultiplier() * rankMult)
		hotEff, hasHot := w.bundle.Effects["sanctuary-hot"]
		for _, ally := range w.players {
			if ally.sheet.Value("health") <= 0 {
				continue
			}
			_ = ally.sheet.SetBase("health", math.Min(ally.maxHealth, ally.sheet.Value("health")+healAmt))
			if sk.ID == "astral-benediction" {
				ally.sheet.RemoveEffectsByTag("status.debuff.curse")
				if hasHot {
					_, _ = ally.sheet.Apply(p.caster.Source, hotEff)
				}
			}
			p.healingDone += int32(healAmt)
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(p.peerID),
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(healAmt),
			Label:      sk.Label,
		})
	}
	if sk.ID == "celestial-bastion" {
		if ward, ok := w.bundle.Effects["celestial-bastion-ward"]; ok {
			for _, ally := range w.players {
				if ally.sheet.Value("health") > 0 {
					_, _ = ally.sheet.Apply(p.caster.Source, ward)
				}
			}
		}
	}

	type hitTarget struct {
		entityID    uint32
		x, z        float32
		sheet       *stats.Sheet
		elem        *uint8
		elemTicks   *int
		hittingBoss bool
		wildMob     *wildMobState
	}
	var targets []hitTarget
	if w.zone == protocol.ZoneHub {
		for _, m := range w.wildMobs {
			if m.respawnTicks > 0 || m.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(m.x-cx), float64(m.z-cz)) <= rad {
				targets = append(targets, hitTarget{
					entityID:  m.entityID,
					x:         m.x,
					z:         m.z,
					sheet:     m.sheet,
					elem:      &m.element,
					elemTicks: &m.elementTicks,
					wildMob:   m,
				})
			}
		}
	} else {
		if w.boss.sheet.Value("health") > 0 && math.Hypot(float64(w.boss.x-cx), float64(w.boss.z-cz)) <= rad+1.8 {
			targets = append(targets, hitTarget{
				entityID:    BossEntityID,
				x:           w.boss.x,
				z:           w.boss.z,
				sheet:       w.boss.sheet,
				elem:        &w.boss.element,
				elemTicks:   &w.boss.elementTicks,
				hittingBoss: true,
			})
		}
		for _, a := range w.adds {
			if a.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(a.x-cx), float64(a.z-cz)) <= rad+1.0 {
				targets = append(targets, hitTarget{
					entityID:  a.entityID,
					x:         a.x,
					z:         a.z,
					sheet:     a.sheet,
					elem:      &a.element,
					elemTicks: &a.elementTicks,
				})
			}
		}
	}

	var totalHit int32
	for _, tgt := range targets {
		if baseDmg <= 0 {
			continue
		}
		dmg := math.Round(baseDmg)
		if tgt.hittingBoss {
			if w.hasAliveAdds() {
				dmg = math.Round(dmg * 0.50)
			}
			if w.boss.sheet.HasTag("status.debuff.exposed") {
				dmg = math.Round(dmg * 1.30)
			}
		}
		if guaranteedCrit || w.rollCrit(p.critChance()) {
			dmg = math.Round(dmg * 1.65)
		}
		_ = tgt.sheet.SetBase("health", math.Max(0, tgt.sheet.Value("health")-dmg))
		if tgt.wildMob != nil {
			tgt.wildMob.lastAttacker = p.peerID
		}
		p.damageDone += int32(dmg)
		totalHit += int32(dmg)

		if inElem != protocol.ElementNone {
			newElem, reactDmg, reactLabel, expose := resolveElementalReaction(*tgt.elem, inElem, dmg, p.reactionMultiplier())
			*tgt.elem = newElem
			if newElem != protocol.ElementNone {
				*tgt.elemTicks = w.secToTicks(8.0)
			} else {
				*tgt.elemTicks = 0
			}
			if reactDmg > 0 {
				_ = tgt.sheet.SetBase("health", math.Max(0, tgt.sheet.Value("health")-reactDmg))
				p.damageDone += int32(reactDmg)
				if expose && tgt.hittingBoss {
					if eff, ok := w.bundle.Effects["boss-exposed"]; ok {
						_, _ = w.boss.sheet.Apply(p.caster.Source, eff)
					}
				}
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventReaction,
					SourcePeer: uint32(p.peerID),
					TargetID:   tgt.entityID,
					FromX:      p.x,
					FromZ:      p.z,
					ToX:        tgt.x,
					ToZ:        tgt.z,
					Value:      int32(reactDmg),
					Label:      reactLabel,
				})
			}
		}
	}

	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventSkillBurst,
		SourcePeer: uint32(p.peerID),
		FromX:      p.x,
		FromZ:      p.z,
		ToX:        cx,
		ToZ:        cz,
		Value:      totalHit,
		Label:      sk.Label,
	})
}

func estimateSkillMagnitude(abilityID string) int32 {
	switch abilityID {
	case "shield-slam":
		return 22
	case "disrupt-bash":
		return 18
	case "radiant-bolt":
		return 24
	case "arcane-bolt":
		return 34
	case "solar-burn":
		return 10
	case "frost-interrupt":
		return 16
	case "starfall-burst":
		return 76
	case "gale-shatter":
		return 42
	case "celestial-bastion":
		return 110
	case "radiant-bloom":
		return 38
	case "astral-benediction":
		return 48
	case "storm-nova":
		return 54
	case "celestial-cataclysm":
		return 148
	default:
		return 20
	}
}

func (w *World) stepBoss(peerIDs []netplay.PeerID, dt float32) {
	w.boss.sheet.Step()

	hp := w.boss.sheet.Value("health")
	if hp <= 0 {
		return
	}

	enc := w.currentEncounter()
	// Transition to Phase 2 at <= 50% HP.
	if w.boss.phase == 1 && hp <= w.bossScaledMaxHP()*0.5 {
		w.boss.phase = 2
		phaseLabel := "Phase 2: Convergence"
		if enc.HasAdds {
			w.spawnEncounterAdds(enc)
			phaseLabel = "Phase 2: Shatter Crystals!"
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:     protocol.EventPhaseChange,
			TargetID: BossEntityID,
			ToX:      w.boss.x,
			ToZ:      w.boss.z,
			Value:    2,
			Label:    phaseLabel,
		})
	}
	w.stepAdds(peerIDs)

	target := w.pickBossTarget(peerIDs)
	if target == nil {
		w.boss.targetPeer = 0
		w.boss.castKind = bossCastNone
		w.boss.castTicks = 0
		w.boss.castTotal = 0
		return
	}
	w.boss.targetPeer = target.peerID

	// Advance active boss cast.
	if w.boss.castKind != bossCastNone && w.boss.castTotal > 0 {
		// Stack telegraph follows its marked player until detonation.
		if w.boss.castKind == bossCastStack {
			if marked, ok := w.players[w.boss.castTargetPeer]; ok && marked.sheet.Value("health") > 0 {
				w.boss.telegraphX = marked.x
				w.boss.telegraphZ = marked.z
			}
		}
		w.boss.castTicks++
		if w.boss.castTicks >= w.boss.castTotal {
			w.resolveBossCast(peerIDs, target)
			w.boss.castKind = bossCastNone
			w.boss.castTicks = 0
			w.boss.castTotal = 0
			cdSec := bossAbilityP1Sec
			if w.boss.phase == 2 {
				cdSec = bossAbilityP2Sec
			}
			w.boss.abilityCooldown = w.secToTicks(cdSec)
		}
		return
	}

	if w.boss.abilityCooldown > 0 {
		w.boss.abilityCooldown--
	}
	if w.boss.meleeCooldown > 0 {
		w.boss.meleeCooldown--
	}

	if w.boss.abilityCooldown == 0 {
		w.startNextBossCast(peerIDs, target)
		return
	}

	// Chase highest-threat target and melee strike when in range.
	dx := target.x - w.boss.x
	dz := target.z - w.boss.z
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	if dist > 0.05 {
		w.boss.yaw = float32(math.Atan2(float64(dx), float64(dz)))
	}
	if dist > bossMeleeRange {
		step := bossMoveSpeed * dt
		if step > dist-bossMeleeRange {
			step = dist - bossMeleeRange
		}
		w.boss.x += (dx / dist) * step
		w.boss.z += (dz / dist) * step
		w.boss.x, w.boss.z = clampArena(w.boss.x, w.boss.z, w.arenaRadius-1.2)
	} else if w.boss.meleeCooldown == 0 {
		w.damagePlayer(target, 22)
		meleeSec := bossMeleeP1Sec
		if w.boss.phase == 2 {
			meleeSec = bossMeleeP2Sec
		}
		w.boss.meleeCooldown = w.secToTicks(meleeSec)
	}
}

func (w *World) startNextBossCast(peerIDs []netplay.PeerID, threatTarget *playerState) {
	var next bossCastKind
	if w.boss.phase == 1 {
		if w.boss.abilityIndex%2 == 0 {
			next = bossCastVoidBolt
		} else {
			next = bossCastSolarNova
		}
	} else {
		switch w.boss.abilityIndex % 3 {
		case 0:
			next = bossCastStack
		case 1:
			next = bossCastVoidBolt
		default:
			next = bossCastSolarNova
		}
	}
	w.boss.abilityIndex++
	w.boss.castKind = next
	w.boss.castTicks = 0

	switch next {
	case bossCastSolarNova:
		w.boss.telegraphX = threatTarget.x
		w.boss.telegraphZ = threatTarget.z
		w.boss.castTotal = w.secToTicks(bossNovaCastSec)
		w.boss.yaw = float32(math.Atan2(float64(threatTarget.x-w.boss.x), float64(threatTarget.z-w.boss.z)))

	case bossCastVoidBolt:
		w.boss.castTargetPeer = threatTarget.peerID
		w.boss.castTotal = w.secToTicks(bossVoidBoltCastSec)
		w.boss.yaw = float32(math.Atan2(float64(threatTarget.x-w.boss.x), float64(threatTarget.z-w.boss.z)))

	case bossCastStack:
		marked := w.pickStackTarget(peerIDs, threatTarget)
		w.boss.castTargetPeer = marked.peerID
		w.boss.telegraphX = marked.x
		w.boss.telegraphZ = marked.z
		w.boss.castTotal = w.secToTicks(bossStackCastSec)
		w.boss.yaw = float32(math.Atan2(float64(marked.x-w.boss.x), float64(marked.z-w.boss.z)))
	}
}

func (w *World) pickStackTarget(peerIDs []netplay.PeerID, fallback *playerState) *playerState {
	// Prefer a non-tank alive player when available so the party moves together.
	for _, id := range peerIDs {
		p := w.players[id]
		if p.sheet.Value("health") > 0 && p.peerID != fallback.peerID {
			return p
		}
	}
	return fallback
}

func (w *World) resolveBossCast(peerIDs []netplay.PeerID, fallback *playerState) {
	switch w.boss.castKind {
	case bossCastSolarNova:
		for _, id := range peerIDs {
			p := w.players[id]
			if p.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(p.x-w.boss.telegraphX), float64(p.z-w.boss.telegraphZ)) <= bossNovaRadius {
				w.damagePlayer(p, 60)
			}
		}

	case bossCastVoidBolt:
		if w.currentEncounter().HasAdds {
			// Glacial Sovereign's Cryo Resonance afflicts the whole party if uninterrupted.
			for _, id := range peerIDs {
				p := w.players[id]
				if p.sheet.Value("health") <= 0 {
					continue
				}
				w.damagePlayer(p, 28)
				if curse, ok := w.bundle.Effects["abyssal-curse"]; ok {
					_, _ = p.sheet.Apply("boss-cryo-resonance", curse)
				}
			}
			return
		}
		victim := fallback
		if p, ok := w.players[w.boss.castTargetPeer]; ok && p.sheet.Value("health") > 0 {
			victim = p
		}
		if victim != nil {
			w.damagePlayer(victim, 42)
			if curse, ok := w.bundle.Effects["abyssal-curse"]; ok {
				_, _ = victim.sheet.Apply("boss-void-bolt", curse)
			}
		}

	case bossCastStack:
		var soaked []*playerState
		for _, id := range peerIDs {
			p := w.players[id]
			if p.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(p.x-w.boss.telegraphX), float64(p.z-w.boss.telegraphZ)) <= bossStackRadius {
				soaked = append(soaked, p)
			}
		}
		if len(soaked) > 0 {
			share := bossStackTotalDamage / float64(len(soaked))
			for _, p := range soaked {
				w.damagePlayer(p, share)
			}
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:     protocol.EventStackResolve,
			TargetID: BossEntityID,
			ToX:      w.boss.telegraphX,
			ToZ:      w.boss.telegraphZ,
			Value:    int32(len(soaked)),
			Label:    fmt.Sprintf("Stack x%d", len(soaked)),
		})
	}
}

func (w *World) damagePlayer(p *playerState, raw float64) {
	if p.dashTicks > 0 {
		return
	}
	mult := p.sheet.Value("damage_taken") * w.difficultyDamageScale()
	dmg := raw * mult
	cur := p.sheet.Value("health")
	_ = p.sheet.SetBase("health", math.Max(0, cur-dmg))
}

func (w *World) pickBossTarget(peerIDs []netplay.PeerID) *playerState {
	var best *playerState
	bestDist := math.MaxFloat64
	for _, id := range peerIDs {
		p := w.players[id]
		if p.sheet.Value("health") <= 0 {
			continue
		}
		if best == nil || p.threat > best.threat {
			best = p
			bestDist = math.Hypot(float64(p.x-w.boss.x), float64(p.z-w.boss.z))
			continue
		}
		if p.threat == best.threat {
			d := math.Hypot(float64(p.x-w.boss.x), float64(p.z-w.boss.z))
			if d < bestDist {
				best = p
				bestDist = d
			}
		}
	}
	return best
}

func (w *World) emitEvent(ev protocol.CombatEvent) {
	w.nextEventID++
	ev.ID = w.nextEventID
	w.events = append(w.events, timedEvent{
		ev:         ev,
		expireTick: w.tick + eventTTL,
	})
	if len(w.events) > protocol.MaxEvents {
		w.events = w.events[len(w.events)-protocol.MaxEvents:]
	}
}

func (w *World) pruneEvents() {
	if len(w.events) == 0 {
		return
	}
	kept := w.events[:0]
	for _, te := range w.events {
		if te.expireTick > w.tick {
			kept = append(kept, te)
		}
	}
	w.events = kept
}

// Snapshot builds a wire-ready authoritative snapshot of the current tick.
func (w *World) Snapshot() protocol.Snapshot {
	peerIDs := w.sortedPeerIDs()
	players := make([]protocol.PlayerSnapshot, 0, len(peerIDs))
	for _, id := range peerIDs {
		p := w.players[id]
		var castingSlot uint8
		var castProgress float32
		if activeID, phase, elapsed, ok := p.caster.Active(); ok && phase == ability.PhaseCasting {
			for i, sk := range p.classDef.Skills {
				if sk.ID == activeID {
					castingSlot = uint8(i + 1)
					if st, ok := p.caster.Status(activeID); ok && st.PhaseTotal > 0 {
						castProgress = float32(elapsed) / float32(st.PhaseTotal)
					}
					break
				}
			}
		}
		var cds [protocol.AbilitySlots]float32
		for i, sk := range p.classDef.Skills {
			if i >= protocol.AbilitySlots {
				break
			}
			if st, ok := p.caster.Status(sk.ID); ok && st.Cooldown > 0 {
				cds[i] = float32(st.Cooldown) / float32(w.tickRate)
			}
		}
		var flags uint8
		if p.sheet.HasTag("status.buff.shield") {
			flags |= protocol.PlayerFlagShielded
		}
		if p.sheet.HasTag("status.debuff.burn") {
			flags |= protocol.PlayerFlagBurning
		}
		if p.sheet.Value("health") <= 0 {
			flags |= protocol.PlayerFlagDown
		}
		if p.sheet.HasTag("status.debuff.curse") {
			flags |= protocol.PlayerFlagCursed
		}
		if p.isBot {
			flags |= protocol.PlayerFlagBot
		}
		groundY := float32(0)
		if w.zone == protocol.ZoneHub {
			groundY = world.GroundHeight(w.terrain, p.x, p.z)
		}
		if p.y > groundY+0.12 {
			flags |= protocol.PlayerFlagAirborne
		}
		if p.gliding {
			flags |= protocol.PlayerFlagGliding
		}
		if p.dashTicks > 0 {
			flags |= protocol.PlayerFlagDashing
		}
		var gearVis uint16
		if p.profile != nil {
			var eq [protocol.EquipSlots]string
			for i, slot := range progression.EquipmentSlotNames {
				if id, ok := p.profile.Equip.Equipped(slot); ok {
					eq[i] = id
				}
			}
			gearVis = protocol.GearVisualFromEquipped(eq, p.classIdx)
		} else {
			// Bots wear default class starter visuals (weapon + shoulders + cloak + chest).
			gearVis = protocol.GearVisualFromEquipped([protocol.EquipSlots]string{0: "starter-blade", 1: "starter-cuirass", 5: "lionheart-pauldrons", 6: "windwing-cloak"}, p.classIdx)
		}
		players = append(players, protocol.PlayerSnapshot{
			PeerID:       p.peerID,
			Name:         p.name,
			Class:        p.classIdx,
			Gender:       p.gender,
			Appearance:   p.appearance,
			X:            p.x,
			Y:            p.y,
			Z:            p.z,
			Yaw:          p.yaw,
			HP:           int32(math.Round(p.sheet.Value("health"))),
			MaxHP:        int32(math.Round(p.maxHealth)),
			Mana:         int32(math.Round(p.sheet.Value("mana"))),
			MaxMana:      int32(math.Round(p.maxMana)),
			Stamina:      p.stamina,
			MaxStamina:   p.maxStamina(),
			Energy:       p.energy,
			ComboStep:    p.comboStep,
			TargetID:     p.targetID,
			AllyTarget:   uint32(p.allyTarget),
			CastingSlot:  castingSlot,
			CastProgress: castProgress,
			Cooldowns:    cds,
			Threat:       p.threat,
			DamageDone:   p.damageDone,
			HealingDone:  p.healingDone,
			Flags:        flags,
			GearVisual:   gearVis,
			MountID:      p.mountedID,
			Buffs:        w.collectPlayerBuffs(p),
		})
	}

	var bossCastName string
	var bossCastProg float32
	var bossFlags uint8
	var telegraphKind uint8
	var telegraphRadius float32

	if w.boss.sheet.HasTag("status.debuff.exposed") {
		bossFlags |= protocol.BossFlagExposed
	}
	if w.hasAliveAdds() {
		bossFlags |= protocol.BossFlagShielded
	}
	enc := w.currentEncounter()
	if w.boss.castTotal > 0 {
		bossCastProg = float32(w.boss.castTicks) / float32(w.boss.castTotal)
		switch w.boss.castKind {
		case bossCastSolarNova:
			bossCastName = "Solar Nova"
			switch enc.Theme {
			case "frost":
				bossCastName = "Glacial Ring"
			case "astral":
				bossCastName = "Celestial Nova"
			}
			telegraphKind = protocol.TelegraphAvoid
			telegraphRadius = bossNovaRadius
		case bossCastVoidBolt:
			bossCastName = "Void Bolt"
			switch enc.Theme {
			case "frost":
				bossCastName = "Cryo Resonance"
			case "astral":
				bossCastName = "Astral Judgment"
			}
			bossFlags |= protocol.BossFlagInterruptible
		case bossCastStack:
			bossCastName = "Aether Convergence"
			switch enc.Theme {
			case "frost":
				bossCastName = "Frost Convergence"
			case "astral":
				bossCastName = "Starlight Convergence"
			}
			telegraphKind = protocol.TelegraphStack
			telegraphRadius = bossStackRadius
		}
	}

	var adds []protocol.AddSnapshot
	if w.zone == protocol.ZoneHub {
		for _, m := range w.wildMobs {
			if m.respawnTicks > 0 {
				continue
			}
			hp := int32(math.Round(m.sheet.Value("health")))
			if hp <= 0 {
				continue
			}
			adds = append(adds, protocol.AddSnapshot{
				EntityID: m.entityID,
				Kind:     m.camp.Kind,
				Element:  m.element,
				Level:    m.camp.Level,
				Name:     m.camp.Name,
				X:        m.x,
				Y:        m.y,
				Z:        m.z,
				HP:       hp,
				MaxHP:    int32(math.Round(m.camp.MaxHP)),
			})
		}
	} else {
		for _, a := range w.adds {
			hp := int32(math.Round(a.sheet.Value("health")))
			if hp <= 0 {
				continue
			}
			adds = append(adds, protocol.AddSnapshot{
				EntityID: a.entityID,
				Kind:     a.kind,
				Element:  a.element,
				Level:    a.level,
				Name:     a.name,
				X:        a.x,
				Y:        a.y,
				Z:        a.z,
				HP:       hp,
				MaxHP:    int32(math.Round(a.maxHP)),
			})
		}
	}

	evs := make([]protocol.CombatEvent, len(w.events))
	for i, te := range w.events {
		evs[i] = te.ev
	}

	return protocol.Snapshot{
		RoomID:         w.roomID,
		Tick:           w.tick,
		Zone:           w.zone,
		EncounterIndex: w.encounterIdx,
		Difficulty:     w.difficulty,
		EncounterState: w.encounterState,
		EncounterSec:   float32(w.encounterTicks) / float32(w.tickRate),
		Boss: protocol.BossSnapshot{
			EntityID:          BossEntityID,
			X:                 w.boss.x,
			Y:                 w.boss.y,
			Z:                 w.boss.z,
			Yaw:               w.boss.yaw,
			HP:                int32(math.Round(w.boss.sheet.Value("health"))),
			MaxHP:             int32(math.Round(w.bossScaledMaxHP())),
			TargetPeer:        uint32(w.boss.targetPeer),
			Phase:             w.boss.phase,
			Flags:             bossFlags,
			Element:           w.boss.element,
			CastName:          bossCastName,
			CastProgress:      bossCastProg,
			TelegraphKind:     telegraphKind,
			TelegraphX:        w.boss.telegraphX,
			TelegraphZ:        w.boss.telegraphZ,
			TelegraphRadius:   telegraphRadius,
			TelegraphProgress: bossCastProg,
			Buffs:             w.collectBossBuffs(),
		},
		Adds:    adds,
		Players: players,
		Events:  evs,
	}
}

func (w *World) spawnVanguardAdds() {
	w.adds = nil
	name := "尖塔哨兵"
	kind := uint8(1)
	elem := uint8(protocol.ElementAnemo)
	lvl := uint8(3)
	baseHP := 125.0
	switch w.encounterIdx {
	case 1:
		name = "寒霜史莱姆"
		kind = 1
		elem = protocol.ElementCryo
		lvl = 5
		baseHP = 155.0
	case 2:
		name = "星界守卫"
		kind = 2
		elem = protocol.ElementElectro
		lvl = 7
		baseHP = 185.0
	}
	scaledHP := math.Round(baseHP * w.difficultyHPScale())
	positions := [2][2]float32{{-5.6, -2.6}, {5.6, -2.6}}
	for i, pos := range positions {
		sh, err := newCombatSheet(scaledHP, 0, 1)
		if err != nil {
			continue
		}
		w.adds = append(w.adds, &addState{
			entityID:      AddEntityBase + uint32(i),
			kind:          kind,
			level:         lvl,
			name:          name,
			x:             pos[0],
			y:             0,
			z:             pos[1],
			maxHP:         scaledHP,
			sheet:         sh,
			element:       elem,
			pulseCooldown: w.secToTicks(4.2),
			shieldsBoss:   false,
			xp:            32 + int(w.encounterIdx)*10,
			gold:          20 + int(w.encounterIdx)*6,
			shards:        1,
		})
	}
}

func (w *World) spawnEncounterAdds(enc data.EncounterDef) {
	w.adds = nil
	count := enc.AddCount
	if count <= 0 {
		count = 2
	}
	scaledAddHP := math.Round(enc.AddMaxHP * w.difficultyHPScale())
	lvl := uint8(4 + w.encounterIdx*2)
	for i := range count {
		sh, err := newCombatSheet(scaledAddHP, 0, 1)
		if err != nil {
			continue
		}
		x := float32(-6.5)
		if i%2 == 1 {
			x = 6.5
		}
		z := float32(-3.0 + float64(i/2)*4.0)
		w.adds = append(w.adds, &addState{
			entityID:      AddEntityBase + uint32(i),
			kind:          0,
			level:         lvl,
			name:          enc.AddName,
			x:             x,
			y:             0,
			z:             z,
			maxHP:         scaledAddHP,
			sheet:         sh,
			pulseCooldown: w.secToTicks(4.0),
			shieldsBoss:   true,
			xp:            38 + int(w.encounterIdx)*10,
			gold:          24 + int(w.encounterIdx)*6,
			shards:        1,
		})
	}
}

func (w *World) awardDungeonAddKill(a *addState) {
	xp := a.xp
	if xp <= 0 {
		xp = 30
	}
	gold := a.gold
	if gold <= 0 {
		gold = 18
	}
	shards := a.shards
	if shards <= 0 {
		shards = 1
	}
	for _, p := range w.players {
		if p.isBot || p.profile == nil {
			continue
		}
		res := p.profile.OnOverworldKill(gold, xp, shards)
		w.applyProfileStats(p, res.LeveledUp)
		w.persistProfile(p)
		notice := fmt.Sprintf("+%dXP +%dG", res.XPGained, gold)
		if res.LeveledUp {
			notice = fmt.Sprintf("升级 Lv.%d! +%dXP", p.profile.Level, res.XPGained)
		}
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        a.x,
			ToZ:        a.z,
			Value:      int32(res.XPGained),
			Label:      notice,
		})
	}
}

func (w *World) stepAdds(peerIDs []netplay.PeerID) {
	for _, a := range w.adds {
		a.sheet.Step()
		if a.sheet.Value("health") <= 0 {
			if !a.rewardClaimed {
				a.rewardClaimed = true
				w.awardDungeonAddKill(a)
			}
			continue
		}
		if a.pulseCooldown > 0 {
			a.pulseCooldown--
			continue
		}
		a.pulseCooldown = w.secToTicks(4.5)
		// Pulse minor frost damage to the nearest alive player.
		var nearest *playerState
		bestD := math.MaxFloat64
		for _, id := range peerIDs {
			p := w.players[id]
			if p.sheet.Value("health") <= 0 {
				continue
			}
			d := math.Hypot(float64(p.x-a.x), float64(p.z-a.z))
			if d < bestD {
				bestD = d
				nearest = p
			}
		}
		if nearest != nil {
			w.damagePlayer(nearest, 10)
		}
	}
}

func (w *World) hasAliveAdds() bool {
	for _, a := range w.adds {
		if a.shieldsBoss && a.sheet.Value("health") > 0 {
			return true
		}
	}
	return false
}

func (w *World) findAliveAdd(entityID uint32) *addState {
	for _, a := range w.adds {
		if a.entityID == entityID && a.sheet.Value("health") > 0 {
			return a
		}
	}
	return nil
}

func (w *World) nextEnemyTarget(cur uint32) uint32 {
	if w.zone == protocol.ZoneHub {
		var targets []uint32
		for _, m := range w.wildMobs {
			if m.respawnTicks == 0 && m.sheet.Value("health") > 0 {
				targets = append(targets, m.entityID)
			}
		}
		if len(targets) == 0 {
			return 0
		}
		for i, id := range targets {
			if id == cur {
				return targets[(i+1)%len(targets)]
			}
		}
		return targets[0]
	}
	targets := []uint32{BossEntityID}
	for _, a := range w.adds {
		if a.sheet.Value("health") > 0 {
			targets = append(targets, a.entityID)
		}
	}
	for i, id := range targets {
		if id == cur {
			return targets[(i+1)%len(targets)]
		}
	}
	return BossEntityID
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (w *World) sortedPeerIDs() []netplay.PeerID {
	ids := make([]netplay.PeerID, 0, len(w.players))
	for id := range w.players {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (w *World) secToTicks(sec float64) int {
	return max(1, int(math.Ceil(sec*float64(w.tickRate))))
}

func clampArena(x, z, maxR float32) (float32, float32) {
	r := float32(math.Hypot(float64(x), float64(z)))
	if r > maxR && r > 0 {
		scale := maxR / r
		return x * scale, z * scale
	}
	return x, z
}
