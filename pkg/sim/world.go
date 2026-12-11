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
	bossCastTankBuster
	bossCastShockwave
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
	saveFailed       bool    // last Store.Save of profile failed; retried by retryFailedSaves
	joinSeq          uint64  // monotonically increasing seat order, used for leader succession
	lastActiveTick   uint64  // last tick with real input/command/chat activity
	lastInputYaw     float32 // previous input yaw, to detect camera-turn activity
	portalNoticeTick uint64  // last tick a non-leader portal notice was sent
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
	swimming      bool
	flying        bool
	doubleJumped  bool
	sprinting     bool
	walking       bool
	moveMode      uint8
	recallCDTicks int
	prevJump      bool
	prevDash      bool
	prevUseHP     bool
	prevUseMP     bool
	targetID      uint32
	allyTarget    netplay.PeerID
	sheet         *stats.Sheet
	caster        *ability.Caster
	threat            int32
	damageDone        int32
	healingDone       int32
	damageTaken       int32
	overhealing       int32
	critHits          uint16
	totalHits         uint16
	shield            float64
	shieldTicks       int
	gcdTicks          int
	potionCDTicks      int
	gadgetCDTicks      int
	gatherRespawnTicks [len(world.GatherNodes)]int
	combatTicks       int
	castFailCDTicks   int
	pendingCDRAbility string
	lastHotSource     netplay.PeerID
	hpRegenFrac       float64
	respawnTicks      int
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
	trade         *tradeSessionState
	wishSeq       uint32                      // bumped on every successful Starlight Wish
	lastWish      []protocol.WishPullView     // server-rolled results of the latest Starlight Wish
	pets          petRuntimeState
	achRT         achRuntimeState
	ac            peerAntiCheatState
	cachedGearVis    uint16
	hasGearVis       bool
	hasActiveCD      bool
	cachedBuffs      []protocol.BuffView
	cachedBuffsValid bool
	cachedBuffMount  uint8
	buffsCacheTick   uint64
	buffsDirty       bool
	part             encounterParticipation // boss-fight presence for reward eligibility (rewards.go)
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
	element        uint8
	elementTicks   int
	fixatePeer     netplay.PeerID
	fixateTicks    int
	lastBurnSource netplay.PeerID
	enraged        bool
	explosiveCD    int
}

type addState struct {
	entityID       uint32
	kind           uint8
	level          uint8
	name           string
	x, y, z        float32
	maxHP          float64
	sheet          *stats.Sheet
	element        uint8
	elementTicks   int
	pulseCooldown  int
	explosiveTicks int // >0 for ticking Mythic/Raid Explosive Orbs
	shieldsBoss    bool
	xp             int
	gold           int
	shards         int
	rewardClaimed  bool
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
	forceFiveMan    bool
	activeRandomRun bool
	activeRandomCTA bool
	keystoneLevel   uint8
	affixMask       uint8
	bundle          *data.Bundle
	terrain        *world3d.Heightmap
	store          progression.Store
	dirtyProfiles  map[netplay.PeerID]string
	lastSaveErr    error
	saveErrCount   int

	boss        bossState
	adds        []*addState
	wildMobs    []*wildMobState
	townNPCs    []*townNPCState
	lootDrops   []worldLootDrop
	nextDropID  uint32
	players     map[netplay.PeerID]*playerState
	leaderPeer  netplay.PeerID
	nextJoinSeq   uint64
	leaderIdleSec float64 // leader idle window in seconds; <= 0 uses defaultLeaderIdleSec
	nextEventID uint32
	events      []timedEvent
	worldEvent     worldEventRuntimeState
	opsHub         *LiveOpsHub
	rollState       uint64
	peerIDsScratch  []netplay.PeerID
	sortedPlayers   []*playerState
	humanPlayers    []*playerState
	peersDirty      bool
	aggroableHumans []*playerState
	rewards         rewardRuntimeState // wall clock, cycle rollovers, and the Mythic+ keystone run (rewards.go)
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
	w.initTownNPCs()
	if err := w.resetEncounter(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *World) difficultyHPScale() float64 {
	mult := data.DifficultyByID(w.difficulty).HPMult
	if w.difficulty == data.DiffMythicPlus && w.keystoneLevel > 2 {
		mult *= 1.0 + float64(w.keystoneLevel-2)*0.08
	}
	return mult
}

func (w *World) difficultyDamageScale() float64 {
	mult := data.DifficultyByID(w.difficulty).DamageMult
	if w.difficulty == data.DiffMythicPlus && w.keystoneLevel > 2 {
		mult *= 1.0 + float64(w.keystoneLevel-2)*0.05
	}
	if w.boss.enraged {
		mult *= 2.0
	} else if w.boss.phase >= 3 && w.affixMask&data.AffixEnrage != 0 {
		mult *= 1.30
	}
	return mult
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
		p.hasActiveCD = false
		p.threat = 0
		p.damageDone = 0
		p.healingDone = 0
		p.damageTaken = 0
		p.overhealing = 0
		p.critHits = 0
		p.totalHits = 0
		p.shield = 0
		p.shieldTicks = 0
		p.gcdTicks = 0
		p.potionCDTicks = 0
		p.combatTicks = 0
		p.castFailCDTicks = 0
		p.pendingCDRAbility = ""
		p.lastHotSource = 0
		p.hpRegenFrac = 0
		p.respawnTicks = 0
		p.lastClear = nil
		p.part = encounterParticipation{}
		p.x, p.z = spawnPosForIndex(idx)
		p.y = 0
		p.vy = 0
		p.gliding = false
		p.swimming = false
		p.flying = false
		p.doubleJumped = false
		p.sprinting = false
		p.walking = false
		p.moveMode = protocol.MoveModeGround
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

	if err := w.initPlayerProfile(p); err != nil {
		return err
	}
	w.nextJoinSeq++
	p.joinSeq = w.nextJoinSeq
	p.lastActiveTick = w.tick
	w.players[peer] = p
	if !isBot && w.leaderPeer == 0 {
		w.leaderPeer = peer
	}
	w.peersDirty = true
	return nil
}

// LeaderPeer returns the PeerID of the current room leader (first seated human peer).
func (w *World) LeaderPeer() netplay.PeerID { return w.leaderPeer }

func (w *World) isRoomLeader(p *playerState) bool {
	if p == nil || p.isBot {
		return false
	}
	if w.leaderPeer == 0 || p.peerID == w.leaderPeer {
		return true
	}
	humanCount := 0
	for _, pl := range w.players {
		if pl != nil && !pl.isBot {
			humanCount++
		}
	}
	return humanCount <= 1
}

func (w *World) inTownSafeZone(p *playerState) bool {
	if p == nil || w.zone != protocol.ZoneHub {
		return false
	}
	return w.inTownSafePoint(p.x, p.z)
}

// inTownSafePoint reports whether (x, z) lies inside the Sanctuary Town safe zone of the hub.
func (w *World) inTownSafePoint(x, z float32) bool {
	if w.zone != protocol.ZoneHub {
		return false
	}
	return x*x+z*z < float32(world.TownSafeRadius*world.TownSafeRadius)
}

// LastSaveError returns the most recent profile persistence error recorded by this World.
func (w *World) LastSaveError() error { return w.lastSaveErr }

// SaveErrorCount returns the total number of failed Store.Save calls on this World.
func (w *World) SaveErrorCount() int { return w.saveErrCount }

// RemovePlayer removes a disconnected human peer from the encounter.
func (w *World) RemovePlayer(peer netplay.PeerID) {
	// Flush the final profile before the player leaves: progress since the last save (or a failed save waiting for retry) is not lost, and the server can release the character's name lock knowing the store is current. When this World owns the player's mail, releaseMailPresence saves under the courier lock together with any queued letters.
	if p, ok := w.players[peer]; ok && !p.isBot {
		w.onRunMemberLeave(p)
		if !w.releaseMailPresence(p) {
			w.persistProfile(p)
		}
	}
	delete(w.players, peer)
	w.peersDirty = true
	if w.leaderPeer == peer {
		// Succession follows join order (longest-seated human first), not the lowest PeerID.
		w.leaderPeer = 0
		if next := w.earliestJoinedHuman(peer, false); next != nil {
			w.transferLeader(next, "原队长已离开")
		}
	}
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
	w.checkInputAntiCheat(p, &in)
	w.noteInputActivity(p, in)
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
	w.retryFailedSaves()
	if w.tick%uint64(max(1, w.tickRate)) == 0 {
		w.stepLeaderIdle()
	}
	if w.tick%uint64(max(1, w.tickRate)*cycleCheckIntervalSec) == 0 {
		w.stepCycleRollover()
	}
	w.pruneEvents()
	w.pruneLootDrops()
	w.deliverPendingMail()
	w.stepDungeonQueue()

	dt := float32(1.0 / float64(w.tickRate))
	peerIDs := w.sortedPeerIDs()

	// Check for explicit restart request (room leader only when multiple humans are present).
	for _, p := range w.humanPlayers {
		if p.hasInput && p.pendingInput.Flags&protocol.InputFlagRestart != 0 {
			p.pendingInput.Flags &^= protocol.InputFlagRestart
			if !w.isRoomLeader(p) {
				w.markProfileDirty(p.peerID, "仅队长可重置副本战斗")
				continue
			}
			_ = w.resetEncounter()
			return
		}
	}

	// Sanctuary Hub / Open World Windrise Plains: full 3D movement, wild monsters, waypoints, and portals.
	if w.zone == protocol.ZoneHub {
		w.stepOverworld(peerIDs, dt)
		w.stepWorldEvents(peerIDs)
		w.stepPetsAndSummons(peerIDs, dt)
		w.stepAchievementsAndStats(peerIDs, dt)
		return
	}

	w.stepPetsAndSummons(peerIDs, dt)
	w.stepAchievementsAndStats(peerIDs, dt)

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
		w.trackEncounterParticipation()
	}

	// Drive AI companions before processing player actions.
	for _, p := range w.sortedPlayers {
		if p.isBot {
			w.driveBot(p, peerIDs)
		}
	}

	for _, p := range w.sortedPlayers {
		w.stepPlayer(p, peerIDs, dt)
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
	hpBefore := p.sheet.Value("health")
	p.sheet.Step()
	hpAfter := p.sheet.Value("health")
	curHP := hpAfter

	// Decay combat timers: shield pool, GCD, shared potion CD, in-combat state, cast-fail throttle.
	if p.shieldTicks > 0 {
		p.shieldTicks--
		if p.shieldTicks == 0 {
			p.shield = 0
		}
	}
	if p.gcdTicks > 0 {
		p.gcdTicks--
	}
	if p.potionCDTicks > 0 {
		p.potionCDTicks--
	}
	if p.gadgetCDTicks > 0 {
		p.gadgetCDTicks--
	}
	if p.recallCDTicks > 0 {
		p.recallCDTicks--
	}
	if p.combatTicks > 0 {
		p.combatTicks--
	}
	if p.castFailCDTicks > 0 {
		p.castFailCDTicks--
	}

	// Authoritative periodic HoT & DoT tick resolution (Sanctuary HoT, Feast Starlight, Abyssal Curse).
	if hpBefore > 0 {
		delta := hpAfter - hpBefore
		if delta > 0.5 {
			healer := p
			if src, ok := w.players[p.lastHotSource]; ok {
				healer = src
			}
			// Clamp to p.maxHealth and split effective heal vs overheal.
			capped := math.Min(p.maxHealth, hpBefore+delta)
			_ = p.sheet.SetBase("health", capped)
			curHP = capped
			actual := int32(math.Round(math.Max(0, capped-hpBefore)))
			over := int32(math.Round(math.Max(0, delta-(capped-hpBefore))))
			healer.healingDone += actual
			healer.overhealing += over
			if actual > 0 {
				w.addCombatThreat(healer, float64(actual)*0.35)
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHoTTick,
					SourcePeer: uint32(healer.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Value:      actual,
					Label:      "Sanctuary HoT",
				})
			}
		} else if delta < -0.5 {
			rawDot := -delta
			if p.shield > 0 {
				absorbed := math.Min(p.shield, rawDot)
				p.shield -= absorbed
				if p.shield < 0.5 {
					p.shield = 0
					p.shieldTicks = 0
				}
				restored := math.Min(p.maxHealth, hpAfter+absorbed)
				_ = p.sheet.SetBase("health", restored)
				curHP = restored
				rawDot -= absorbed
				if absorbed >= 1 {
					w.emitEvent(protocol.CombatEvent{
						Kind:     protocol.EventAbsorb,
						TargetID: uint32(p.peerID),
						ToX:      p.x,
						ToZ:      p.z,
						Value:    int32(math.Round(absorbed)),
						Label:    "Shield Absorb",
					})
				}
			}
			if rawDot >= 1 {
				w.markInCombat(p)
				dmgInt := int32(math.Round(rawDot))
				p.damageTaken += dmgInt
				w.emitEvent(protocol.CombatEvent{
					Kind:     protocol.EventDoTTick,
					TargetID: uint32(p.peerID),
					ToX:      p.x,
					ToZ:      p.z,
					Value:    dmgInt,
					Label:    "Abyssal Curse",
				})
			}
		}
	}

	if curHP <= 0 {
		p.caster.Cancel()
		p.mountedID = 0
		p.shield = 0
		p.shieldTicks = 0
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

	// Passive mana & out-of-combat health regeneration (faster recovery once out of combat).
	inCombat := p.combatTicks > 0 || w.zone == protocol.ZoneDungeon
	manaRate := manaRegenPerSec
	if !inCombat {
		manaRate = manaRegenPerSec * 2.2
	}
	curMana := p.sheet.Value("mana")
	if curMana < p.maxMana {
		p.manaFrac += manaRate * float64(dt)
		if p.manaFrac >= 1 {
			gain := math.Floor(p.manaFrac)
			p.manaFrac -= gain
			_ = p.sheet.SetBase("mana", math.Min(p.maxMana, curMana+gain))
		}
	}
	if !inCombat {
		if curHP < p.maxHealth {
			p.hpRegenFrac += (p.maxHealth * 0.06) * float64(dt)
			if p.hpRegenFrac >= 1 {
				gain := math.Floor(p.hpRegenFrac)
				p.hpRegenFrac -= gain
				_ = p.sheet.SetBase("health", math.Min(p.maxHealth, curHP+gain))
			}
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

	// Quick-use consumable potions (rising edge on Q / 7, 10s shared potion cooldown).
	useHP := in.Flags&protocol.InputFlagUseHP != 0
	if useHP && !p.prevUseHP && !p.isBot && p.profile != nil {
		if p.potionCDTicks > 0 {
			w.emitCastFail(p, "药水冷却中")
		} else if p.sheet.Value("health") < p.maxHealth && p.profile.UseConsumable("health-potion") {
			heal := math.Round(p.maxHealth * 0.45)
			before := p.sheet.Value("health")
			after := math.Min(p.maxHealth, before+heal)
			_ = p.sheet.SetBase("health", after)
			actual := int32(math.Round(after - before))
			p.healingDone += actual
			p.overhealing += int32(math.Round(math.Max(0, heal-(after-before))))
			p.potionCDTicks = w.secToTicks(potionCDSec)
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
	if useMP && !p.prevUseMP && !p.isBot && p.profile != nil {
		if p.potionCDTicks > 0 {
			w.emitCastFail(p, "药水冷却中")
		} else if p.sheet.Value("mana") < p.maxMana && p.profile.UseConsumable("mana-potion") {
			gain := math.Round(p.maxMana * 0.50)
			_ = p.sheet.SetBase("mana", math.Min(p.maxMana, p.sheet.Value("mana")+gain))
			p.potionCDTicks = w.secToTicks(potionCDSec)
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "Used Mana Potion")
		}
	}
	p.prevUseMP = useMP

	// Ground height & water surface under current position.
	groundY := float32(0)
	var waterY, waterDepth float32
	var inWater bool
	if w.zone == protocol.ZoneHub {
		groundY = world.GroundHeight(w.terrain, p.x, p.z)
		waterY, waterDepth, inWater = world.WaterSurfaceAt(w.terrain, p.x, p.z)
	}
	if p.flying && w.zone != protocol.ZoneHub {
		p.flying = false
	}
	grounded := !p.flying && !p.swimming && p.y <= groundY+0.05 && p.vy <= 0
	if grounded {
		p.doubleJumped = false
	}

	// Jump, Water Leap, Air Double-Jump & Wind-Gliding.
	jumpNow := in.Flags&protocol.InputFlagJump != 0
	descendNow := in.Flags&protocol.InputFlagDescend != 0
	p.walking = in.Flags&protocol.InputFlagWalk != 0 && !p.flying && !p.swimming && p.mountedID == 0
	if !p.flying && jumpNow && !p.prevJump {
		if p.swimming {
			// Water Leap out of the lake!
			p.swimming = false
			p.vy = jumpImpulse * 0.92
			p.gliding = false
			p.doubleJumped = false
			grounded = false
		} else if grounded {
			if p.mountedID > 0 {
				p.vy = jumpImpulse * 1.18
			} else {
				p.vy = jumpImpulse
			}
			p.gliding = false
			p.doubleJumped = false
			grounded = false
			if _, phase, _, active := p.caster.Active(); active && phase == ability.PhaseCasting {
				p.caster.Cancel()
			}
		} else if p.gliding {
			p.gliding = false
		} else if !p.doubleJumped && p.vy > 0.5 && p.stamina >= doubleJumpStaminaCost {
			// Air Double Jump (二段跳) on rapid second Space press during ascent.
			p.doubleJumped = true
			p.vy = jumpImpulse * 0.92
			p.stamina -= doubleJumpStaminaCost
			w.emitEvent(protocol.CombatEvent{
				Kind:       protocol.EventHeal,
				SourcePeer: uint32(p.peerID),
				TargetID:   uint32(p.peerID),
				ToX:        p.x,
				ToZ:        p.z,
				Label:      "踏风二段跳",
			})
		} else if p.stamina > 8 {
			p.gliding = true
			p.mountedID = 0
		}
	}
	p.prevJump = jumpNow

	// Dodge-Dash (Shift rising edge) & Sustained Sprint (holding Shift while moving).
	dashNow := in.Flags&protocol.InputFlagDash != 0
	if !p.flying && !p.swimming && dashNow && !p.prevDash && p.dashTicks == 0 && p.stamina >= dashStaminaCost {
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

	// Horizontal movement (Walk / Run / Sprint / Dash / Swim / Glide / Free 3D Flight / Mount).
	mx, mz := in.MoveX, in.MoveZ
	mag := float32(math.Hypot(float64(mx), float64(mz)))
	moving := mag > 0.05
	p.sprinting = dashNow && moving && p.dashTicks == 0 && !p.gliding && p.stamina > 1.5
	if p.sprinting {
		drain := sprintStaminaPerSec
		if p.flying {
			drain = flyBoostStaminaPerSec
		}
		p.stamina = float32(math.Max(0, float64(p.stamina)-drain*float64(dt)))
		if p.stamina <= 0.1 {
			p.sprinting = false
		}
	}

	if moving || p.dashTicks > 0 {
		if moving {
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
		switch {
		case p.flying:
			if p.mountedID > 0 {
				speed = speed * p.mountSpeedMultiplier() * 1.15
			} else if speed < flyBaseSpeed {
				speed = flyBaseSpeed
			}
			if p.sprinting {
				speed *= flyBoostScale
			}
		case p.swimming:
			speed = swimBaseSpeed
			if p.sprinting {
				speed = swimSprintSpeed
			}
		default:
			if p.mountedID > 0 {
				speed *= p.mountSpeedMultiplier()
			}
			if p.dashTicks > 0 {
				speed *= 2.1
			} else if p.gliding {
				if speed < 9.4 {
					speed = 9.4
				}
			} else if p.sprinting {
				speed *= sprintSpeedScale
			} else if p.walking {
				speed *= walkSpeedScale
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

	// Vertical physics: Free 3D Flight | Swimming Buoyancy | Gravity & Wind-Glider + Stamina Regen.
	newGroundY := float32(0)
	if w.zone == protocol.ZoneHub {
		newGroundY = world.GroundHeight(w.terrain, p.x, p.z)
		waterY, waterDepth, inWater = world.WaterSurfaceAt(w.terrain, p.x, p.z)
	}
	maxStam := p.maxStamina()

	switch {
	case p.flying:
		p.vy = 0
		if jumpNow {
			p.y += flyAscendSpeed * dt
		} else if descendNow {
			p.y -= flyDescendSpeed * dt
		}
		maxY := newGroundY + flyMaxAltitude
		if p.y > maxY {
			p.y = maxY
		}
		if p.y <= newGroundY+0.08 && descendNow {
			p.y = newGroundY
			p.flying = false
		} else if p.y < newGroundY+0.4 {
			p.y = newGroundY + 0.4
		}
		if !p.sprinting && p.stamina < maxStam {
			p.stamina = float32(math.Min(float64(maxStam), float64(p.stamina)+staminaRegenPerSec*0.5*float64(dt)))
		}

	case p.swimming:
		if !inWater || waterDepth < swimDepthExit {
			p.swimming = false
			p.y = newGroundY
			p.vy = 0
		} else {
			p.y = waterY - swimSurfaceOffset
			p.vy = 0
			p.gliding = false
			if !p.sprinting && p.stamina < maxStam {
				p.stamina = float32(math.Min(float64(maxStam), float64(p.stamina)+staminaRegenPerSec*0.45*float64(dt)))
			}
		}

	default:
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
			if inWater && waterDepth >= swimDepthEnter && p.y <= waterY-swimSurfaceOffset && p.vy <= 0.5 {
				p.y = waterY - swimSurfaceOffset
				p.vy = 0
				p.gliding = false
				p.doubleJumped = false
				p.swimming = true
				if m, ok := progression.MountByID(p.mountedID); ok && !m.IsHover {
					p.mountedID = 0
				}
			} else if p.y <= newGroundY {
				p.y = newGroundY
				p.vy = 0
				p.gliding = false
				p.doubleJumped = false
			}
		} else {
			if inWater && waterDepth >= swimDepthEnter {
				p.y = waterY - swimSurfaceOffset
				p.vy = 0
				p.gliding = false
				p.doubleJumped = false
				p.swimming = true
				if m, ok := progression.MountByID(p.mountedID); ok && !m.IsHover {
					p.mountedID = 0
				}
			} else {
				p.y = newGroundY
				p.vy = 0
				p.gliding = false
				p.doubleJumped = false
				if p.dashTicks == 0 && !p.sprinting && p.stamina < maxStam {
					p.stamina = float32(math.Min(float64(maxStam), float64(p.stamina)+staminaRegenPerSec*float64(dt)))
				}
			}
		}
	}
	p.moveMode = p.computeMoveMode(moving)

	if in.CastSlot >= 1 && in.CastSlot <= protocol.AbilitySlots {
		if p.mountedID > 0 {
			p.mountedID = 0
		}
		p.flying = false
		w.tryCastSlot(p, in.CastSlot, peerIDs)
	}

	p.caster.Update(nil)
	if p.pendingCDRAbility != "" {
		w.applyCDRToAbility(p, p.pendingCDRAbility)
		p.pendingCDRAbility = ""
	}
}

func (w *World) tryCastSlot(p *playerState, slot uint8, peerIDs []netplay.PeerID) {
	idx := int(slot - 1)
	if idx < 0 || idx >= len(p.classDef.Skills) {
		return
	}
	sk := p.classDef.Skills[idx]
	if !isOffGCDSkill(sk) && p.gcdTicks > 0 {
		w.emitCastFail(p, "公共冷却中")
		return
	}
	if st, ok := p.caster.Status(sk.ID); ok && st.Cooldown > 0 {
		w.emitCastFail(p, "技能冷却中")
		return
	}
	if p.sheet.Value("mana") < sk.ManaCost {
		w.emitCastFail(p, "法力不足")
		return
	}
	if sk.EnergyCost > 0 && float64(p.energy) < sk.EnergyCost {
		w.emitCastFail(p, "元素能量不足")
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
		// Keep targetSheet nil so ability.Caster only applies `to: self` buffs and never
		// deals `to: target` AoE damage to the caster; resolveAoEOrBurst applies all AoE hits.
		targetSheet = nil
		targetPeer = 0
		tx, tz = p.x, p.z
		if w.zone == protocol.ZoneDungeon && w.boss.sheet.Value("health") > 0 {
			dist := math.Hypot(float64(w.boss.x-p.x), float64(w.boss.z-p.z))
			if sk.Range <= 0 || dist <= sk.Range {
				tx, tz = w.boss.x, w.boss.z
				p.yaw = float32(math.Atan2(float64(w.boss.x-p.x), float64(w.boss.z-p.z)))
			}
		} else if w.zone == protocol.ZoneHub {
			rng := sk.Range
			if rng <= 0 {
				rng = sk.AoERadius
			}
			if !w.inTownSafeZone(p) {
				if mob := w.nearestAliveWildMob(p.x, p.z, rng); mob != nil {
					p.targetID = mob.entityID
					tx, tz = mob.x, mob.z
					p.yaw = float32(math.Atan2(float64(mob.x-p.x), float64(mob.z-p.z)))
				} else if p.classDef.Role == "dps" {
					// Arcanist AoE/Burst can still detonate directly in front of the hero for open-world feel.
					tx = p.x + float32(math.Sin(float64(p.yaw)))*6.0
					tz = p.z + float32(math.Cos(float64(p.yaw)))*6.0
				}
			} else if p.classDef.Role == "dps" {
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
			w.emitCastFail(p, "超出射程")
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
			if w.inTownSafeZone(p) {
				w.emitCastFail(p, "安全区内无法攻击野外魔物")
				return
			}
			mob := w.findAliveWildMob(p.targetID)
			if mob == nil || (sk.Range > 0 && math.Hypot(float64(mob.x-p.x), float64(mob.z-p.z)) > sk.Range) {
				rng := sk.Range
				if rng <= 0 {
					rng = 14.0
				}
				mob = w.nearestAliveWildMob(p.x, p.z, rng)
			}
			if mob == nil {
				w.emitCastFail(p, "没有可攻击目标")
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
					w.emitCastFail(p, "超出射程")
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
			w.emitCastFail(p, "超出射程")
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
	p.hasActiveCD = true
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

	if !isOffGCDSkill(sk) {
		p.gcdTicks = max(1, w.secToTicks(baseGCDSec*p.cooldownScale()))
	}
	p.pendingCDRAbility = abilityID

	baseThreat := float64(sk.Threat) * p.classDef.ThreatMultiplier
	p.threat += int32(math.Round(baseThreat))

	switch sk.Kind {
	case data.SkillSelfBuff:
		if abilityID == "aegis-ward" {
			w.grantShield(p, p.maxHealth*0.22, 5.0)
			w.addCombatThreat(p, 45)
			w.emitEvent(protocol.CombatEvent{
				Kind:       protocol.EventAbsorb,
				SourcePeer: uint32(p.peerID),
				TargetID:   uint32(p.peerID),
				ToX:        p.x,
				ToZ:        p.z,
				Value:      int32(math.Round(p.maxHealth * 0.22)),
				Label:      sk.Label,
			})
		}

	case data.SkillDamage:
		baseMag := estimateSkillMagnitude(abilityID)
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

		var wildTarget *wildMobState
		if w.zone == protocol.ZoneHub {
			wildTarget = w.findAliveWildMob(p.targetID)
			if wildTarget == nil || wildTarget.aiState == protocol.MobAIEvade {
				return
			}
			targetID = wildTarget.entityID
			tx, tz = wildTarget.x, wildTarget.z
			targetSheet = wildTarget.sheet
			targetElem = &wildTarget.element
			targetElemTicks = &wildTarget.elementTicks
			hittingBoss = false
		} else if add := w.findAliveAdd(p.targetID); add != nil {
			targetID = add.entityID
			tx, tz = add.x, add.z
			targetSheet = add.sheet
			targetElem = &add.element
			targetElemTicks = &add.elementTicks
			hittingBoss = false
		}

		// Solar Burn applies a timed DoT (no instant effect subtracted by ability.Caster).
		alreadyApplied := float64(baseMag)
		if abilityID == "solar-burn" {
			alreadyApplied = 0
			if hittingBoss {
				w.boss.lastBurnSource = p.peerID
			}
		}
		est, isCrit := w.applyScaledDamage(p, targetSheet, float64(baseMag), rankMult, comboMult, hittingBoss, false, alreadyApplied)
		w.applyCombatDebuffs(p, abilityID, targetSheet)

		evKind := protocol.EventCastHit
		if isCrit {
			evKind = protocol.EventCritHit
		}
		if wildTarget != nil {
			w.onWildMobDamaged(wildTarget, p, float64(est))
		}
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
				w.addCombatThreat(p, reactDmg)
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
		p.threat = maxThreat + 220
		if w.zone == protocol.ZoneDungeon && w.boss.sheet.Value("health") > 0 {
			w.boss.targetPeer = p.peerID
			w.boss.fixatePeer = p.peerID
			w.boss.fixateTicks = w.secToTicks(tauntFixateSec)
			if eff, ok := w.bundle.Effects["taunt-fixate"]; ok {
				_, _ = w.boss.sheet.Apply(p.caster.Source, eff)
			}
		} else if w.zone == protocol.ZoneHub {
			if wm := w.findAliveWildMob(p.targetID); wm != nil {
				w.onWildMobTaunt(wm, p)
			} else if wm := w.nearestAliveWildMob(p.x, p.z, 14.0); wm != nil {
				w.onWildMobTaunt(wm, p)
			}
		}
		w.markInCombat(p)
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
		baseMag := estimateSkillMagnitude(abilityID)
		hittingBoss := w.zone == protocol.ZoneDungeon
		targetSheet := w.boss.sheet
		tx, tz := w.boss.x, w.boss.z
		targetID := BossEntityID
		var wildTarget *wildMobState
		if w.zone == protocol.ZoneHub {
			if wm := w.findAliveWildMob(p.targetID); wm != nil && wm.aiState != protocol.MobAIEvade {
				wildTarget = wm
				targetSheet = wm.sheet
				tx, tz = wm.x, wm.z
				targetID = wm.entityID
				hittingBoss = false
			}
		}
		est, isCrit := w.applyScaledDamage(p, targetSheet, float64(baseMag), rankMult, 1.0, hittingBoss, false, float64(baseMag))
		w.applyCombatDebuffs(p, abilityID, targetSheet)
		if wildTarget != nil {
			w.onWildMobDamaged(wildTarget, p, float64(est))
		}
		if wildTarget != nil && w.tryInterruptWildMob(wildTarget, p, est) {
			// Interrupted a wild monster's windup special attack.
		} else if hittingBoss && w.boss.castKind == bossCastVoidBolt && w.boss.castTotal > 0 {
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
			evKind := protocol.EventCastHit
			if isCrit {
				evKind = protocol.EventCritHit
			}
			w.emitEvent(protocol.CombatEvent{
				Kind:       evKind,
				SourcePeer: uint32(p.peerID),
				TargetID:   targetID,
				FromX:      p.x,
				FromZ:      p.z,
				ToX:        tx,
				ToZ:        tz,
				Value:      est,
				Label:      sk.Label,
			})
		}

	case data.SkillHealAlly:
		ally := p
		if found, ok := w.players[p.castTarget]; ok && found.sheet.Value("health") > 0 {
			ally = found
		}
		w.applyDirectHeal(p, ally, 74.0, rankMult, sk.Label, 74.0)

	case data.SkillDispel:
		removed := 0
		for _, ally := range w.players {
			if ally.sheet.Value("health") > 0 {
				removed += ally.sheet.RemoveEffectsByTag("status.debuff.curse")
			}
		}
		ally := p
		if found, ok := w.players[p.castTarget]; ok && found.sheet.Value("health") > 0 {
			ally = found
		}
		w.applyDirectHeal(p, ally, 28.0, rankMult, sk.Label, 28.0)
		label := sk.Label
		if removed > 0 {
			label = fmt.Sprintf("Dispelled x%d", removed)
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventDispel,
			SourcePeer: uint32(p.peerID),
			TargetID:   uint32(ally.peerID),
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        ally.x,
			ToZ:        ally.z,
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
				ally.lastHotSource = p.peerID
			}
			w.grantShield(ally, ally.maxHealth*0.18, 5.0)
		}
		w.applyDirectHeal(p, p, 42.0, rankMult, sk.Label, 0)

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
	guaranteedCrit := sk.ID == "celestial-cataclysm"

	// Party-wide support components for Cleric AoE/Burst and Vanguard Ultimate.
	if sk.ID == "radiant-bloom" || sk.ID == "astral-benediction" {
		rawHeal := 56.0
		if sk.ID == "astral-benediction" {
			rawHeal = 120.0
		}
		hotEff, hasHot := w.bundle.Effects["sanctuary-hot"]
		for _, ally := range w.players {
			if ally.sheet.Value("health") <= 0 {
				continue
			}
			w.applyDirectHeal(p, ally, rawHeal, rankMult, sk.Label, 0)
			if sk.ID == "astral-benediction" {
				ally.sheet.RemoveEffectsByTag("status.debuff.curse")
				if hasHot {
					_, _ = ally.sheet.Apply(p.caster.Source, hotEff)
					ally.lastHotSource = p.peerID
				}
			}
		}
	}
	if sk.ID == "celestial-bastion" {
		if ward, ok := w.bundle.Effects["celestial-bastion-ward"]; ok {
			for _, ally := range w.players {
				if ally.sheet.Value("health") > 0 {
					_, _ = ally.sheet.Apply(p.caster.Source, ward)
					w.grantShield(ally, ally.maxHealth*0.26, 6.0)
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
		if !w.inTownSafeZone(p) {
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
	baseRaw := float64(estimateSkillMagnitude(sk.ID))
	for _, tgt := range targets {
		if baseRaw <= 0 {
			continue
		}
		if tgt.wildMob != nil && tgt.wildMob.aiState == protocol.MobAIEvade {
			continue
		}
		dmgInt, _ := w.applyScaledDamage(p, tgt.sheet, baseRaw, rankMult, 1.0, tgt.hittingBoss, guaranteedCrit, 0)
		w.applyCombatDebuffs(p, sk.ID, tgt.sheet)
		if tgt.wildMob != nil {
			w.onWildMobDamaged(tgt.wildMob, p, float64(dmgInt))
		}
		totalHit += dmgInt
		dmg := float64(dmgInt)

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
	hpBefore := w.boss.sheet.Value("health")
	w.boss.sheet.Step()
	hp := w.boss.sheet.Value("health")

	// Authoritative Boss DoT tick attribution (Solar Burn).
	if hpBefore > 0 && hpBefore-hp > 0.5 {
		dotDmg := int32(math.Round(hpBefore - hp))
		var srcPeer uint32
		if caster, ok := w.players[w.boss.lastBurnSource]; ok {
			caster.damageDone += dotDmg
			w.addCombatThreat(caster, float64(dotDmg)*1.15)
			srcPeer = uint32(caster.peerID)
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventDoTTick,
			SourcePeer: srcPeer,
			TargetID:   BossEntityID,
			ToX:        w.boss.x,
			ToZ:        w.boss.z,
			Value:      dotDmg,
			Label:      "Solar Burn",
		})
	}
	if w.boss.fixateTicks > 0 {
		w.boss.fixateTicks--
		if w.boss.fixateTicks == 0 {
			w.boss.fixatePeer = 0
		}
	}

	if hp <= 0 {
		return
	}

	enc := w.currentEncounter()
	// Hard Enrage check when fight exceeds the difficulty enrage limit.
	if !w.boss.enraged {
		elapsed := float64(w.encounterTicks) / float64(max(1, w.tickRate))
		if elapsed >= w.bossEnrageLimitSec() {
			w.boss.enraged = true
			w.emitEvent(protocol.CombatEvent{
				Kind:     protocol.EventPhaseChange,
				TargetID: BossEntityID,
				ToX:      w.boss.x,
				ToZ:      w.boss.z,
				Value:    99,
				Label:    "首领狂暴！全额伤害翻倍！",
			})
		}
	}

	// Phase 1 -> Phase 2 transition (65% HP on Raid/Heroic+, 50% HP on Normal 5-man).
	p2Ratio := 0.50
	if enc.IsRaid || w.difficulty >= data.DiffHeroic {
		p2Ratio = 0.65
	}
	if w.boss.phase == 1 && hp <= w.bossScaledMaxHP()*p2Ratio {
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

	// Phase 2 -> Phase 3 Final Stand transition at <= 30% HP (Heroic+/Raid/Mythic+).
	if w.boss.phase == 2 && hp <= w.bossScaledMaxHP()*0.30 && (enc.IsRaid || w.difficulty >= data.DiffHeroic) {
		w.boss.phase = 3
		p3Label := "阶段三：终焉爆发！"
		if w.affixMask&data.AffixEnrage != 0 {
			p3Label = "阶段三 · 词缀【狂暴】激活！"
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:     protocol.EventPhaseChange,
			TargetID: BossEntityID,
			ToX:      w.boss.x,
			ToZ:      w.boss.z,
			Value:    3,
			Label:    p3Label,
		})
		if w.difficulty >= data.DiffMythic || w.affixMask&data.AffixExplosive != 0 || (enc.IsRaid && enc.RaidBossIdx == 2) {
			w.spawnExplosiveOrb()
			w.boss.explosiveCD = w.secToTicks(11.0)
		}
	}

	// Periodic Explosive Orbs on Mythic+ Explosive affix, Mythic P3, or Raid Final Boss P2+.
	if w.boss.phase >= 2 && (w.affixMask&data.AffixExplosive != 0 || (enc.IsRaid && enc.RaidBossIdx == 2) || (w.difficulty >= data.DiffMythic && w.boss.phase >= 3)) {
		if w.boss.explosiveCD > 0 {
			w.boss.explosiveCD--
		} else {
			w.spawnExplosiveOrb()
			w.boss.explosiveCD = w.secToTicks(12.0)
		}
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
			} else if w.boss.phase >= 3 {
				cdSec = bossAbilityP2Sec * 0.80
			}
			if w.affixMask&data.AffixFortified != 0 {
				cdSec *= 0.88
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
		spd := float32(bossMoveSpeed)
		if w.boss.sheet.HasTag("status.debuff.frostbite") {
			spd *= 0.75
		}
		step := spd * dt
		if step > dist-bossMeleeRange {
			step = dist - bossMeleeRange
		}
		w.boss.x += (dx / dist) * step
		w.boss.z += (dz / dist) * step
		w.boss.x, w.boss.z = clampArena(w.boss.x, w.boss.z, w.arenaRadius-1.2)
	} else if w.boss.meleeCooldown == 0 {
		w.damagePlayerFrom(target, 22, w.boss.x, w.boss.z, "Boss Melee")
		meleeSec := bossMeleeP1Sec
		if w.boss.phase == 2 {
			meleeSec = bossMeleeP2Sec
		}
		if w.boss.sheet.HasTag("status.debuff.frostbite") {
			meleeSec *= 1.25
		}
		w.boss.meleeCooldown = w.secToTicks(meleeSec)
	}
}

func (w *World) startNextBossCast(peerIDs []netplay.PeerID, threatTarget *playerState) {
	enc := w.currentEncounter()
	useTankBuster := enc.HasTankBuster && (enc.IsRaid || w.difficulty >= data.DiffHeroic)
	useShockwave := enc.HasShockwave && (enc.IsRaid || w.difficulty >= data.DiffHeroic)

	var seq []bossCastKind
	if w.boss.phase == 1 {
		if useTankBuster {
			seq = []bossCastKind{bossCastTankBuster, bossCastVoidBolt, bossCastSolarNova}
		} else {
			seq = []bossCastKind{bossCastVoidBolt, bossCastSolarNova}
		}
	} else {
		seq = []bossCastKind{bossCastStack, bossCastVoidBolt, bossCastSolarNova}
		if useTankBuster {
			seq = append(seq, bossCastTankBuster)
		}
		if useShockwave {
			seq = append(seq, bossCastShockwave)
		}
	}
	next := seq[w.boss.abilityIndex%len(seq)]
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

	case bossCastTankBuster:
		w.boss.castTargetPeer = threatTarget.peerID
		w.boss.telegraphX = threatTarget.x
		w.boss.telegraphZ = threatTarget.z
		w.boss.castTotal = w.secToTicks(bossTankBusterCastSec)
		w.boss.yaw = float32(math.Atan2(float64(threatTarget.x-w.boss.x), float64(threatTarget.z-w.boss.z)))

	case bossCastShockwave:
		w.boss.telegraphX = w.boss.x
		w.boss.telegraphZ = w.boss.z
		w.boss.castTotal = w.secToTicks(bossShockwaveCastSec)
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

	case bossCastTankBuster:
		victim := fallback
		if p, ok := w.players[w.boss.castTargetPeer]; ok && p.sheet.Value("health") > 0 {
			victim = p
		}
		if victim != nil {
			w.damagePlayerFrom(victim, 76, w.boss.x, w.boss.z, "碎盾重击")
			if eff, ok := w.bundle.Effects["sunder-armor"]; ok {
				_, _ = victim.sheet.Apply("boss-tank-buster", eff)
			}
		}

	case bossCastShockwave:
		hitCount := 0
		for _, id := range peerIDs {
			p := w.players[id]
			if p.sheet.Value("health") <= 0 {
				continue
			}
			dx := p.x - w.boss.x
			dz := p.z - w.boss.z
			dist := float32(math.Hypot(float64(dx), float64(dz)))
			// Expanding donut ring: inner circle (< 4.2m) and far outer edge (> 10.5m) are safe!
			if dist >= bossShockwaveInnerR && dist <= bossShockwaveOuterR {
				w.damagePlayerFrom(p, 56, w.boss.x, w.boss.z, "星穹冲击波")
				if dist > 0.05 {
					nx, nz := dx/dist, dz/dist
					p.x, p.z = clampArena(p.x+nx*3.8, p.z+nz*3.8, w.arenaRadius-0.8)
				}
				hitCount++
			}
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:     protocol.EventCastHit,
			TargetID: BossEntityID,
			ToX:      w.boss.x,
			ToZ:      w.boss.z,
			Value:    int32(hitCount),
			Label:    "星穹冲击波",
		})
	}
}

func (w *World) damagePlayer(p *playerState, raw float64) {
	w.damagePlayerFrom(p, raw, w.boss.x, w.boss.z, "Boss")
}

func (w *World) damagePlayerFrom(p *playerState, raw float64, fromX, fromZ float32, label string) {
	if p == nil || p.sheet.Value("health") <= 0 || raw <= 0 {
		return
	}
	w.markInCombat(p)
	// Dash i-frames or passive dodge roll cleanly evades incoming hit.
	if p.dashTicks > 0 || w.rollCrit(p.dodgeChance()) {
		w.emitEvent(protocol.CombatEvent{
			Kind:     protocol.EventDodge,
			TargetID: uint32(p.peerID),
			FromX:    fromX,
			FromZ:    fromZ,
			ToX:      p.x,
			ToZ:      p.z,
			Label:    "Dodge",
		})
		return
	}
	mult := p.sheet.Value("damage_taken") * w.difficultyDamageScale()
	dmg := math.Max(1, math.Round(raw*mult))

	// Absorb shields soak damage first before touching health.
	if p.shield > 0 {
		absorbed := math.Min(p.shield, dmg)
		p.shield -= absorbed
		if p.shield < 0.5 {
			p.shield = 0
			p.shieldTicks = 0
		}
		dmg -= absorbed
		if absorbed >= 1 {
			w.emitEvent(protocol.CombatEvent{
				Kind:     protocol.EventAbsorb,
				TargetID: uint32(p.peerID),
				FromX:    fromX,
				FromZ:    fromZ,
				ToX:      p.x,
				ToZ:      p.z,
				Value:    int32(math.Round(absorbed)),
				Label:    label,
			})
		}
	}
	if dmg < 1 {
		return
	}
	dmg = w.absorbHunterBeastDamage(p, dmg, fromX, fromZ)
	if dmg < 1 {
		return
	}
	cur := p.sheet.Value("health")
	_ = p.sheet.SetBase("health", math.Max(0, cur-dmg))
	dmgInt := int32(math.Round(dmg))
	p.damageTaken += dmgInt
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventPlayerHit,
		TargetID: uint32(p.peerID),
		FromX:    fromX,
		FromZ:    fromZ,
		ToX:      p.x,
		ToZ:      p.z,
		Value:    dmgInt,
		Label:    label,
	})
}

func (w *World) pickBossTarget(peerIDs []netplay.PeerID) *playerState {
	// 1. Honor active Taunt Fixate while the taunting Tank is alive.
	if w.boss.fixateTicks > 0 && w.boss.fixatePeer != 0 {
		if fix, ok := w.players[w.boss.fixatePeer]; ok && fix.sheet.Value("health") > 0 {
			return fix
		}
	}

	// 2. Aggro hysteresis (110% melee / 130% ranged OT pull threshold) prevents aggro ping-pong.
	var cur *playerState
	if w.boss.targetPeer != 0 {
		if c, ok := w.players[w.boss.targetPeer]; ok && c.sheet.Value("health") > 0 {
			cur = c
		}
	}

	var best *playerState
	bestDist := math.MaxFloat64
	for _, id := range peerIDs {
		p := w.players[id]
		if p.sheet.Value("health") <= 0 {
			continue
		}
		if cur != nil && p.peerID != cur.peerID {
			d := math.Hypot(float64(p.x-w.boss.x), float64(p.z-w.boss.z))
			ratio := rangedOTRatio
			if d <= meleeOTRange {
				ratio = meleeOTRatio
			}
			// Must beat current target by the OT threshold (when current target has threat > 0).
			if cur.threat > 0 && float64(p.threat) < float64(cur.threat)*ratio {
				continue
			}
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
	if best != nil {
		return best
	}
	return cur
}

func (w *World) emitEvent(ev protocol.CombatEvent) {
	if ev.Kind == protocol.EventReaction && ev.SourcePeer != 0 {
		if sp := w.players[netplay.PeerID(ev.SourcePeer)]; sp != nil && !sp.isBot && sp.profile != nil {
			sp.profile.Achievements.Stats.TotalReactions++
		}
	}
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

// Snapshot builds a newly allocated wire-ready authoritative snapshot of the current tick.
func (w *World) Snapshot() protocol.Snapshot {
	var snap protocol.Snapshot
	w.FillSnapshot(&snap)
	return snap
}

// FillSnapshot populates dst with the current authoritative tick snapshot, reusing
// dst's backing slices and WorldEvent buffer to eliminate per-tick server allocations.
func (w *World) FillSnapshot(dst *protocol.Snapshot) {
	peerIDs := w.sortedPeerIDs()
	players := dst.Players[:0]
	if cap(players) < len(w.sortedPlayers) {
		players = make([]protocol.PlayerSnapshot, 0, len(w.sortedPlayers))
	}
	invTickRate := float32(1.0) / float32(w.tickRate)
	for _, p := range w.sortedPlayers {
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
		if p.hasActiveCD {
			anyCD := false
			for i, sk := range p.classDef.Skills {
				if i >= protocol.AbilitySlots {
					break
				}
				if st, ok := p.caster.Status(sk.ID); ok && st.Cooldown > 0 {
					cds[i] = float32(st.Cooldown) * invTickRate
					anyCD = true
				}
			}
			if !anyCD && castingSlot == 0 {
				p.hasActiveCD = false
			}
		}
		var flags uint8
		if p.sheet.HasTag("status.buff.shield") {
			flags |= protocol.PlayerFlagShielded
		}
		if p.sheet.HasTag("status.debuff.burn") {
			flags |= protocol.PlayerFlagBurning
		}
		pHP := p.sheet.Value("health")
		if pHP <= 0 {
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
		if !p.hasGearVis {
			refreshPlayerGearVis(p)
		}
		gearVis := p.cachedGearVis
		var threatPct uint8
		var hasAggro, highWarn bool
		if w.zone == protocol.ZoneDungeon {
			threatPct, hasAggro, highWarn = w.computePlayerThreatPct(p)
		}
		var combatFlags uint8
		if p.combatTicks > 0 || (w.zone == protocol.ZoneDungeon && w.boss.sheet.Value("health") > 0) {
			combatFlags |= protocol.CombatFlagInCombat
		}
		if hasAggro {
			combatFlags |= protocol.CombatFlagHasAggro
		}
		if highWarn {
			combatFlags |= protocol.CombatFlagHighThreatWarn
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
			HP:           int32(math.Round(pHP)),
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
			Shield:       int32(math.Round(p.shield)),
			GCD:          float32(p.gcdTicks) * invTickRate,
			PotionCD:     float32(p.potionCDTicks) * invTickRate,
			DamageTaken:  p.damageTaken,
			Overhealing:  p.overhealing,
			CritHits:     p.critHits,
			TotalHits:    p.totalHits,
			ThreatPct:    threatPct,
			CombatFlags:  combatFlags,
			Flags:        flags,
			GearVisual:   gearVis,
			MountID:      p.mountedID,
			MoveMode:     p.moveMode,
			TitleID:      activeTitleIDOf(p),
			Buffs:        w.collectPlayerBuffs(p),
		})
	}

	var bossCastName string
	var bossCastProg float32
	var bossFlags uint8
	var telegraphKind uint8
	var telegraphRadius float32

	enc := w.currentEncounter()
	if w.zone == protocol.ZoneDungeon {
		if w.boss.sheet.HasTag("status.debuff.exposed") {
			bossFlags |= protocol.BossFlagExposed
		}
		if len(w.adds) > 0 && w.hasAliveAdds() {
			bossFlags |= protocol.BossFlagShielded
		}
		if w.boss.enraged {
			bossFlags |= protocol.BossFlagEnraged
		}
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
			case bossCastTankBuster:
				bossCastName = "碎盾重击"
				telegraphKind = protocol.TelegraphTankBuster
				telegraphRadius = 2.6
				if tgt, ok := w.players[w.boss.castTargetPeer]; ok {
					w.boss.telegraphX = tgt.x
					w.boss.telegraphZ = tgt.z
				}
			case bossCastShockwave:
				bossCastName = "星穹冲击波"
				telegraphKind = protocol.TelegraphShockwave
				telegraphRadius = bossShockwaveOuterR
			}
		}
	}

	adds := dst.Adds[:0]
	if w.zone == protocol.ZoneHub {
		if cap(adds) < len(w.wildMobs) {
			adds = make([]protocol.AddSnapshot, 0, len(w.wildMobs))
		}
		for _, m := range w.wildMobs {
			if m.respawnTicks > 0 {
				continue
			}
			var hp int32
			if m.fullHP {
				hp = m.maxHPInt
			} else {
				hp = int32(math.Round(m.sheet.Value("health")))
				if hp <= 0 {
					continue
				}
			}
			var cp float32
			if m.aiState == protocol.MobAICast {
				cp = m.castProgress()
			}
			adds = append(adds, protocol.AddSnapshot{
				EntityID:     m.entityID,
				Kind:         m.camp.Kind,
				Element:      m.element,
				Level:        m.camp.Level,
				Name:         m.camp.Name,
				X:            m.x,
				Y:            m.y,
				Z:            m.z,
				Yaw:          m.yaw,
				HP:           hp,
				MaxHP:        m.maxHPInt,
				AIState:      m.aiState,
				CastProgress: cp,
			})
		}
	} else if len(w.adds) > 0 {
		if cap(adds) < len(w.adds) {
			adds = make([]protocol.AddSnapshot, 0, len(w.adds))
		}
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

	evs := dst.Events[:0]
	if len(w.events) > 0 {
		if cap(evs) < len(w.events) {
			evs = make([]protocol.CombatEvent, len(w.events))
		} else {
			evs = evs[:len(w.events)]
		}
		for i, te := range w.events {
			evs[i] = te.ev
		}
	}

	drops := w.snapshotLootDropsInto(dst.Drops)
	npcs := w.npcSnapshotsInto(dst.NPCs)
	pets := w.buildPetSnapshotsInto(dst.Pets, peerIDs)
	wePtr := dst.WorldEvent
	w.fillWorldEventSnapshot(&wePtr)

	var bossSnap protocol.BossSnapshot
	if w.zone == protocol.ZoneDungeon {
		bossSnap = protocol.BossSnapshot{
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
			EnrageSec:         w.bossEnrageRemainingSec(),
			Buffs:             w.collectBossBuffs(),
		}
	} else {
		bossSnap = protocol.BossSnapshot{
			EntityID: BossEntityID,
			X:        w.boss.x,
			Y:        w.boss.y,
			Z:        w.boss.z,
			Yaw:      w.boss.yaw,
			Phase:    w.boss.phase,
			Element:  w.boss.element,
		}
	}

	keyRun, keyLimit, keyElapsed := w.keystoneSnapshot()
	*dst = protocol.Snapshot{
		KeystoneRun:    keyRun,
		KeystoneLimit:  keyLimit,
		KeystoneElapse: keyElapsed,
		RoomID:         w.roomID,
		Tick:           w.tick,
		Zone:           w.zone,
		EncounterIndex: w.encounterIdx,
		Difficulty:     w.difficulty,
		EncounterState: w.encounterState,
		EncounterSec:   float32(w.encounterTicks) * invTickRate,
		IsRaid:         enc.IsRaid,
		RaidBossIdx:    uint8(enc.RaidBossIdx),
		KeystoneLevel:  w.keystoneLevel,
		AffixMask:      w.affixMask,
		Boss:           bossSnap,
		Adds:       adds,
		Players:    players,
		Events:     evs,
		Drops:      drops,
		NPCs:       npcs,
		Pets:       pets,
		WorldEvent: wePtr,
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
	case 3:
		name = "深渊外庭卫兵"
		kind = 2
		elem = protocol.ElementPyro
		lvl = 8
		baseHP = 240.0
	case 4:
		name = "霜焰侍从"
		kind = 3
		elem = protocol.ElementCryo
		lvl = 9
		baseHP = 270.0
	case 5:
		name = "蚀星禁卫"
		kind = 3
		elem = protocol.ElementElectro
		lvl = 10
		baseHP = 300.0
	}
	scaledHP := math.Round(baseHP * w.difficultyHPScale())
	if w.affixMask&data.AffixFortified != 0 {
		scaledHP = math.Round(scaledHP * 1.35)
	}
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
	if w.affixMask&data.AffixFortified != 0 {
		scaledAddHP = math.Round(scaledAddHP * 1.35)
	}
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
		if a.explosiveTicks > 0 {
			a.explosiveTicks--
			if a.explosiveTicks == 0 {
				w.detonateExplosiveOrb(a, peerIDs)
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

func refreshPlayerGearVis(p *playerState) {
	if p.profile != nil {
		var eq [protocol.EquipSlots]string
		for i, slot := range progression.EquipmentSlotNames {
			if id, ok := p.profile.Equip.Equipped(slot); ok {
				eq[i] = id
			}
		}
		p.cachedGearVis = protocol.GearVisualFromEquipped(eq, p.classIdx)
	} else {
		p.cachedGearVis = protocol.GearVisualFromEquipped([protocol.EquipSlots]string{0: "starter-blade", 1: "starter-cuirass", 5: "lionheart-pauldrons", 6: "windwing-cloak"}, p.classIdx)
	}
	p.hasGearVis = true
}

func (w *World) sortedPeerIDs() []netplay.PeerID {
	if !w.peersDirty && len(w.peerIDsScratch) == len(w.players) && len(w.sortedPlayers) == len(w.players) {
		return w.peerIDsScratch
	}
	w.peerIDsScratch = w.peerIDsScratch[:0]
	for id := range w.players {
		w.peerIDsScratch = append(w.peerIDsScratch, id)
	}
	slices.Sort(w.peerIDsScratch)
	w.sortedPlayers = w.sortedPlayers[:0]
	w.humanPlayers = w.humanPlayers[:0]
	for _, id := range w.peerIDsScratch {
		p := w.players[id]
		w.sortedPlayers = append(w.sortedPlayers, p)
		if !p.isBot {
			w.humanPlayers = append(w.humanPlayers, p)
		}
	}
	w.peersDirty = false
	return w.peerIDsScratch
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
