// Package sim implements the pure-Go authoritative dungeon simulation shared by
// the dedicated server and the client's embedded loopback host. It has zero NSGo
// UI/GPU dependencies so it runs identically on headless servers and in tests.
package sim

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/ability"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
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
	// vanguardPaidSlot and crystalPaidSlot are the first World.runPaidAdds bits (1-based) of the two vanguard adds and the phase-2 crystals.
	vanguardPaidSlot    uint8 = 1
	crystalPaidSlot     uint8 = 9
	maxCrystalPaidSlots       = 64 - 9 + 1
	// BotPeerBase is the PeerID namespace reserved for AI party members.
	BotPeerBase netplay.PeerID = 100000

	encounterResetSec = 5.0
	wipeResetSec      = 3.0

	// hubRespawnSec is how long a player killed in the open world waits before reviving at the Sanctuary Town graveyard with hubRespawnPct of max health and mana. Players killed inside a dungeon or raid stay dead until the encounter ends.
	hubRespawnSec = 4.0
	hubRespawnPct = 0.50
	// victoryRevivePct is the health and mana fraction dead players come back with when their party defeats the boss.
	victoryRevivePct = 0.50
	// hubGraveyardX and hubGraveyardZ locate the Sanctuary Town graveyard (inside the town safe zone, south of the portals) where open-world deaths revive.
	hubGraveyardX float32 = 0
	hubGraveyardZ float32 = 8.2

	manaRegenPerSec    = 7.5
	maxPlayerStamina   = 100.0
	staminaRegenPerSec = 24.0
	dashStaminaCost    = 22.0
	glideStaminaPerSec = 8.0
	gravityAccel       = 24.0
	jumpImpulse        = 9.6
	eventTTL           = 12 // ticks (~400ms) so UDP/unreliable clients never miss combat events
	// maxEventCandidates bounds the live combat events a snapshot carries before the server picks at most protocol.MaxEvents per observer (its own events first, and in the open world only nearby ones), so a busy hub cannot push one player's events out of its own view.
	maxEventCandidates = 8 * protocol.MaxEvents
)

type bossCastKind uint8

const (
	bossCastNone bossCastKind = iota
	bossCastSolarNova
	bossCastVoidBolt
	bossCastStack
	bossCastTankBuster
	bossCastShockwave
	bossCastSummon // orbs / adds: a short untelegraphed cast that spawns helpers when it completes
)

type playerState struct {
	peerID             netplay.PeerID
	name               string
	classIdx           uint8
	gender             uint8
	appearance         protocol.Appearance
	classDef           data.ClassDef
	isBot              bool
	profile            *progression.Profile
	saveFailed         bool    // the save queue reports this character's latest write failed; it retries on its own
	persistDirty       bool    // profile changed since it was last handed to the save queue; flushed by flushDirtyProfiles
	persistUrgent      bool    // persistDirty with a value-moving change; queued at the start of the next tick
	joinSeq            uint64  // monotonically increasing seat order, used for leader succession
	lastActiveTick     uint64  // last tick with real input/command/chat activity
	lastInputYaw       float32 // previous input yaw, to detect camera-turn activity
	portalNoticeTick   uint64  // last tick a non-leader portal notice was sent
	maxHealth          float64
	maxMana            float64
	x, y, z            float32
	vy                 float32
	yaw                float32
	stamina            float32
	energy             float32
	comboStep          uint8
	comboTicks         int
	dashTicks          int
	gliding            bool
	swimming           bool
	flying             bool
	doubleJumped       bool
	sprinting          bool
	walking            bool
	moveMode           uint8
	recallCDTicks      int
	prevJump           bool
	prevDash           bool
	prevUseHP          bool
	prevUseMP          bool
	targetID           uint32
	allyTarget         netplay.PeerID
	sheet              *stats.Sheet
	caster             *ability.Caster
	threat             int32
	damageDone         int32
	healingDone        int32
	damageTaken        int32
	overhealing        int32
	critHits           uint16
	totalHits          uint16
	shield             float64
	shieldTicks        int
	gcdTicks           int
	potionCDTicks      int
	gadgetCDTicks      int
	gatherRespawnTicks [len(world.GatherNodes)]int
	combatTicks        int
	castFailCDTicks    int
	pendingCDRAbility  string
	lastHotSource      netplay.PeerID
	hpRegenFrac        float64
	respawnTicks       int
	pendingInput       protocol.Input
	hasInput           bool
	pairedMove         bool // the immediately preceding sequence is an identical movement-only input
	queuedInput        protocol.Input
	hasQueued          bool                   // a stop waiting to be acknowledged together with the move already queued for the next tick
	ackSeq             uint32                 // Input.Seq of the newest input the last tick applied, acknowledged in the snapshot (ExtTagInputAck)
	ackSpeed           float32                // horizontal speed (m/s) the last tick moved this player at
	ahQuery            *protocol.AuctionQuery // the player's Auction House search; nil = every listing, newest first
	ahTotal            int                    // listings matching ahQuery when the page was last built
	manaFrac           float64
	castTarget         netplay.PeerID
	castTargetX        float32
	castTargetZ        float32
	castSkillSlot      uint8
	castPvPTarget      netplay.PeerID // the PvP opponent the current cast was aimed at (tryCastSlot), read when the cast activates; 0 = not a PvP cast
	targetAuto         bool           // targetID was auto-picked (nearest wild mob) rather than chosen by the player
	mountedID          uint8          // 0 = on foot, 1..5 = active mount ID
	lastClear          *protocol.DungeonClearView
	queue              lfgQueueState
	soc                playerSocial // shared social sync state, Auction House page, duel invite and PvP fight (social.go, pvp.go)
	trade              *tradeSessionState
	wishSeq            uint32                  // bumped on every successful Starlight Wish
	lastWish           []protocol.WishPullView // server-rolled results of the latest Starlight Wish
	pets               petRuntimeState
	achRT              achRuntimeState
	ac                 peerAntiCheatState
	cachedGearVis      uint16
	hasGearVis         bool
	hasActiveCD        bool
	cachedBuffs        []protocol.BuffView
	cachedBuffsValid   bool
	cachedBuffMount    uint8
	buffsCacheTick     uint64
	buffsDirty         bool
	part               encounterParticipation // boss-fight presence for reward eligibility (rewards.go)
	shard              playerShardState       // pending room move and hub difficulty choice (shards.go)
	tut                tutorialRuntime        // progress inside the current onboarding tutorial step (tutorial.go)
	cr                 combatRulesState       // death, crowd-control DR, respawn immunity and cast-fail state (death.go)

	emote emoteState // the emote the player is playing (emotes.go)
	// inspect is the answer to the player's latest inspect request, sent once in its next profile update (emotes.go).
	inspect *protocol.InspectResult
	// lootResults are the latest need/greed roll results this player took part in, newest last (loot_rolls.go).
	lootResults []protocol.LootRollResult
	// explore tracks when the player's newly explored map cells were last sent (exploration.go).
	explore exploreRuntime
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
	castMech        *data.BossMechanic // encounters.yaml parameters of the active cast; nil when idle
	castTicks       int
	castTotal       int
	castTargetPeer  netplay.PeerID
	telegraphX      float32
	telegraphZ      float32
	element         uint8
	elementTicks    int
	fixatePeer      netplay.PeerID
	fixateTicks     int
	lastBurnSource  netplay.PeerID
	enraged         bool
	explosiveCD     int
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
	explosiveTicks int     // >0 for ticking Mythic/Raid Explosive Orbs
	explodeDamage  float64 // detonation damage per player; 0 uses the affix orb default
	mechanicID     string  // encounters.yaml mechanic that summoned this add, if any
	shieldsBoss    bool
	xp             int
	gold           int
	shards         int
	rewardClaimed  bool
	paidSlot       uint8 // 1-based bit in World.runPaidAdds for adds that pay once per run (vanguard pair, phase crystals); 0 = pays on every kill
	// lootTable is the loot.yaml table every eligible killer rolls when a once-per-run add's kill pays (trash packs, vanguards, phase crystals); empty means no loot.
	lootTable string
	// Melee adds (vanguards, summoned thralls) chase and swing at their top-threat player; crystals and orbs stay put.
	meleeDamage float64
	meleeCD     int
	threat      map[netplay.PeerID]float64
	fixatePeer  netplay.PeerID
	fixateTicks int
	aggroPeer   netplay.PeerID // player the add is attacking; keeps aggro until out-threatened past the OT ratio (pickThreatTarget)
	// targetPeer is the player a melee add swung at or chased on its last tick (0 = none); snapshots publish it for the target-of-target frame.
	targetPeer netplay.PeerID
}

type timedEvent struct {
	ev         protocol.CombatEvent
	expireTick uint64
}

// World is one authoritative dungeon encounter instance stepped at a fixed rate.
type World struct {
	// dayCycle configures the day/night cycle and weather schedule announced in every snapshot (daycycle.go).
	dayCycle DayCycle
	// clockAnnounce is the world clock last put into a snapshot (appendWorldClockExt).
	clockAnnounce worldClockAnnounce

	roomID          uint64
	tickRate        int
	arenaRadius     float32
	tick            uint64
	zone            uint8
	encounterIdx    uint8
	difficulty      uint8
	encounterTicks  uint64
	encounterState  uint8
	pendingVictory  *victorySave
	resetTicks      int
	fillBots        bool
	forceFiveMan    bool
	activeRandomRun bool
	activeRandomCTA bool
	keystoneLevel   uint8
	affixMask       uint8
	bundle          *data.Bundle
	terrain         *world3d.Heightmap
	store           progression.Store      // the save queue below, typed as a Store for the mail courier and loaders
	saves           *progression.SaveQueue // write-behind queue in front of the persistent store; nil without a store
	departed        []string               // characters removed since the last FlushSaves, so a room shutdown can wait for their final writes
	urgentSaves     bool                   // some player has persistUrgent set
	dirtyProfiles   map[netplay.PeerID]string

	boss bossState
	wing wingRunState // 5-player wing route progress: trash packs, mini-boss, final boss (instances.go)
	adds []*addState
	// addTargetScratch is reused by SnapshotInto to collect the add targets it publishes.
	addTargetScratch []protocol.AddTarget
	// ackScratch is reused by FillSnapshot to collect the input acknowledgements it publishes.
	ackScratch []protocol.InputAck
	// nextAddID is the next encounter add entity ID handed out by allocAddID; resetEncounter rewinds it so IDs stay unique across every add of one fight.
	nextAddID uint32
	// runPaidAdds marks the per-run add slots (vanguard pair, phase crystals) whose kill rewards were already paid in this instance. enterDungeon clears it only when the room enters the wing from outside it; a leader restart, wipe reset, re-entry or in-instance difficulty change keeps it, so none of them can respawn and re-farm the paid adds.
	runPaidAdds     uint64
	wildMobs        []*wildMobState
	townNPCs        []*townNPCState
	lootDrops       []worldLootDrop
	nextDropID      uint32
	players         map[netplay.PeerID]*playerState
	leaderPeer      netplay.PeerID
	nextJoinSeq     uint64
	leaderIdleSec   float64 // leader idle window in seconds; <= 0 uses defaultLeaderIdleSec
	nextEventID     uint32
	events          []timedEvent
	worldEvent      worldEventRuntimeState
	opsHub          *LiveOpsHub
	rollState       uint64
	peerIDsScratch  []netplay.PeerID
	sortedPlayers   []*playerState
	humanPlayers    []*playerState
	peersDirty      bool
	aggroableHumans []*playerState
	rewards         rewardRuntimeState // wall clock, cycle rollovers, and the Mythic Ascent keystone run (rewards.go)
	shard           shardState         // hub shard / per-party instance role (shards.go)
	soc             worldSocial        // room tag, outgoing direct chats and running PvP fights (social.go, pvp.go)
	rules           *data.CombatRules  // combat_rules.yaml: stat formulas, crowd control, reactions, death
	vendors         []data.VendorDef   // shop.yaml vendors
	reactionICD     map[reactionKey]uint64

	// cycleResets counts the resets stepCycleRollover performed per Reset* system; affixWeek is the affix rotation week it last saw (affixWeekSet once it saw one).
	cycleResets  map[string]int
	affixWeek    int
	affixWeekSet bool
	// lootRolls are the open need/greed rolls of party loot (loot_rolls.go), oldest first.
	lootRolls      []*lootRoll
	nextLootRollID uint32
}

// NewWorld constructs an authoritative dungeon encounter for roomID.
func NewWorld(roomID uint64, tickRate int) (*World, error) {
	if tickRate <= 0 {
		tickRate = DefaultTickRate
	}
	// Shared, not Load: every room reads the same immutable tables, and this runs on the server's routing goroutine for each new room.
	bundle, err := data.Shared()
	if err != nil {
		return nil, err
	}
	rules, err := data.LoadCombatRules()
	if err != nil {
		return nil, err
	}
	vendors, err := data.LoadVendors()
	if err != nil {
		return nil, err
	}
	w := &World{
		rules:         rules,
		vendors:       vendors,
		reactionICD:   make(map[reactionKey]uint64),
		roomID:        roomID,
		tickRate:      tickRate,
		arenaRadius:   DefaultArenaRadius,
		zone:          protocol.ZoneDungeon,
		bundle:        bundle,
		terrain:       world.OverworldTerrain(),
		dirtyProfiles: make(map[netplay.PeerID]string),
		players:       make(map[netplay.PeerID]*playerState),
	}
	w.SetStore(progression.NewMemoryStore())
	w.initOverworldMobs()
	w.initTownNPCs()
	if err := w.resetEncounter(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *World) difficultyHPScale() float64 {
	mult := data.DifficultyByID(w.difficulty).HPMult
	if w.difficulty == data.DiffAscent && w.keystoneLevel > 2 {
		mult *= 1.0 + float64(w.keystoneLevel-2)*0.08
	}
	return mult
}

// difficultyDamageScale scales damage dealt to players by the dungeon difficulty, keystone and boss enrage. It only applies inside a dungeon or raid: open-world mobs and events always hit at their base values.
func (w *World) difficultyDamageScale() float64 {
	if w.zone != protocol.ZoneDungeon {
		return 1.0
	}
	mult := data.DifficultyByID(w.difficulty).DamageMult
	if w.difficulty == data.DiffAscent && w.keystoneLevel > 2 {
		mult *= 1.0 + float64(w.keystoneLevel-2)*0.05
	}
	if w.boss.enraged {
		mult *= 2.0
	} else if w.boss.phase >= 3 && w.affixMask&data.AffixFrenzied != 0 {
		mult *= 1.30
	}
	return mult
}

func (w *World) bossScaledMaxHP() float64 {
	return math.Round(w.stageBossBaseHP() * w.difficultyHPScale())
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

// bossTuning returns the active encounter's boss tuning from encounters.yaml (read-only).
func (w *World) bossTuning() *data.BossTuning {
	if t := w.wingBossTuning(); t != nil {
		return t
	}
	return w.bundle.BossTuningByIndex(w.encounterIdx)
}

// clearBossEncounterState ends the boss's run-scoped state (cast, enrage, phase, fixate) without rebuilding the encounter, so nothing carries over when the party leaves the instance.
func (w *World) clearBossEncounterState() {
	w.boss.castKind = bossCastNone
	w.boss.castMech = nil
	w.boss.castTicks = 0
	w.boss.castTotal = 0
	w.boss.enraged = false
	w.boss.phase = 1
	w.boss.fixatePeer = 0
	w.boss.fixateTicks = 0
	w.boss.targetPeer = 0
}

func (w *World) resetEncounter() error {
	t := w.bossTuning()
	sheet, err := newCombatSheet(w.bossScaledMaxHP(), 0, t.MoveSpeed)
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
		meleeCooldown:   w.secToTicks(t.OpeningMeleeSec),
		abilityCooldown: w.secToTicks(t.OpeningAbilitySec),
	}
	w.adds = nil
	w.nextAddID = AddEntityBase
	w.setupEncounterStage()
	w.encounterState = protocol.EncounterActive
	w.encounterTicks = 0
	w.resetTicks = 0

	// Reset all seated party members to starting positions and full resources.
	ids := w.sortedPeerIDs()
	for idx, id := range ids {
		p := w.players[id]
		w.clearEncounterDebuffs(p)
		p.discardInput()
		w.applyProfileStats(p, true)
		// A reset is the one place a fallen player gets back up inside an instance, so restore full resources explicitly.
		_ = p.sheet.SetBase("health", p.maxHealth)
		_ = p.sheet.SetBase("mana", p.maxMana)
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
	return w.addParticipantWith(peer, name, classIdx, gender, ap, isBot, nil)
}

// addParticipantWith is addParticipant with an optional profile already loaded off the World's goroutine (see AddLoadedPlayer); nil loads it from the store.
func (w *World) addParticipantWith(peer netplay.PeerID, name string, classIdx, gender uint8, ap protocol.Appearance, isBot bool, preloaded *progression.Profile) error {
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
		peerID:     peer,
		name:       name,
		classIdx:   normClass,
		gender:     gender % 2,
		appearance: ap.Normalize(),
		classDef:   classDef,
		isBot:      isBot,
		maxHealth:  classDef.MaxHealth,
		maxMana:    classDef.MaxMana,
		x:          sx,
		y:          0,
		z:          sz,
		yaw:        math.Pi,
		stamina:    maxPlayerStamina,
		energy:     40,
		targetID:   BossEntityID,
		sheet:      sheet,
		caster:     caster,
	}

	caster.OnEvent = func(ev ability.Event) {
		if ev.Kind == ability.EventActivated {
			w.onAbilityActivated(p, ev.Ability)
			p.castPvPTarget = 0
		}
	}

	if err := w.initPlayerProfile(p, preloaded); err != nil {
		return err
	}
	w.nextJoinSeq++
	p.joinSeq = w.nextJoinSeq
	p.lastActiveTick = w.tick
	w.players[peer] = p
	if !isBot && w.leaderPeer == 0 {
		w.leaderPeer = peer
	}
	w.onShardSeat(p)
	w.peersDirty = true
	return nil
}

// Consume inputs that cannot run in this phase. Acknowledge them at zero speed so prediction and one-shot actions cannot carry into the next fight.
func (p *playerState) discardInput() {
	if p.hasInput {
		p.ackSeq = p.pendingInput.Seq
		p.hasInput = false
		p.pairedMove = false
	}
	if p.hasQueued {
		p.ackSeq = p.queuedInput.Seq
		p.hasQueued = false
	}
	p.pendingInput = protocol.Input{}
	p.queuedInput = protocol.Input{}
	p.ackSpeed = 0
}

// LeaderPeer returns the PeerID of the current room leader (first seated human peer).
func (w *World) LeaderPeer() netplay.PeerID { return w.leaderPeer }

func (w *World) isRoomLeader(p *playerState) bool {
	if p == nil || p.isBot {
		return false
	}
	// A hub shard has no room-wide actions: entering a dungeon moves only the acting player's party into its own instance, so every player leads themselves.
	if w.shard.role == RoleHub {
		return true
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

// LastSaveError returns the most recent profile write error of the save queue this World uses (shared by every World on the same store).
func (w *World) LastSaveError() error {
	if w.saves == nil {
		return nil
	}
	return w.saves.Stats().LastError
}

// SaveErrorCount returns the number of failed profile writes of the save queue this World uses (shared by every World on the same store).
func (w *World) SaveErrorCount() int {
	if w.saves == nil {
		return 0
	}
	return int(w.saves.Stats().Failures)
}

// RemovePlayer removes a disconnected human peer from the encounter.
func (w *World) RemovePlayer(peer netplay.PeerID) {
	// Queue the final profile before the player leaves: progress since the last flush is not lost, and because the save queue writes a character's queued snapshot before any Load of it, the server can release the name lock right away and a fast reconnect still loads this save. When this World owns the player's mail, releaseMailPresence queues the save under the courier lock together with any queued letters.
	if p, ok := w.players[peer]; ok && !p.isBot {
		w.onRunMemberLeave(p)
		w.onSocialLeave(p)
		if !w.releaseMailPresence(p) {
			w.persistProfileNow(p)
		}
		if p.profile != nil && w.saves != nil {
			w.departed = append(w.departed, p.name)
		}
	}
	delete(w.players, peer)
	w.peersDirty = true
	w.resolveAbandonedLootRolls()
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

// Consecutive plain moves can arrive in the same tick. Keep at most one extra step, and only when both commands have identical movement and targeting. A stop, turn or action always takes precedence.
func pairMoves(prev, next protocol.Input) bool {
	return prev.Seq != 0 && next.Seq != 0 && next.Seq == prev.Seq+1 &&
		prev.CastSlot == 0 && next.CastSlot == 0 && prev.Flags == 0 && next.Flags == 0 &&
		prev.TargetID == next.TargetID && prev.AllyTarget == next.AllyTarget && prev.Yaw == next.Yaw &&
		prev.MoveX == next.MoveX && prev.MoveZ == next.MoveZ &&
		float32(math.Hypot(float64(next.MoveX), float64(next.MoveZ))) > 0.05
}

// pureStop reports whether an input only stops movement: it carries no direction, action, press, target or facing change.
func pureStop(in protocol.Input) bool {
	return in.CastSlot == 0 && in.Flags == 0 && in.TargetID == 0 && in.AllyTarget == 0 && in.Yaw == 0 &&
		float32(math.Hypot(float64(in.MoveX), float64(in.MoveZ))) <= 0.05
}

// ApplyInput queues the latest client input for peer. Step consumes at most one move per tick.
func (w *World) ApplyInput(peer netplay.PeerID, in protocol.Input) {
	p, ok := w.players[peer]
	if !ok || p.isBot {
		return
	}
	w.checkInputAntiCheat(p, &in)
	// Once a tick has consumed a stop, delayed or duplicate packets must not restart movement. Sequence zero is reserved for unsequenced inputs.
	if in.Seq != 0 && p.ackSeq != 0 && int32(in.Seq-p.ackSeq) <= 0 {
		return
	}
	w.noteInputActivity(p, in)
	if in.Seq != 0 && ((p.hasInput && in.Seq == p.pendingInput.Seq) || (p.hasQueued && in.Seq == p.queuedInput.Seq)) {
		// The client repeats its previous input packet so a single lost packet does not drop a step; a sequence already queued carries no new command.
		return
	}
	if p.hasQueued && in.Seq != 0 && int32(in.Seq-p.queuedInput.Seq) > 0 {
		// A newer command follows the queued one: it keeps the queued command's one-shot presses and replaces it, so the pending move still runs first and the burst stays capped at two steps.
		if in.CastSlot == 0 && p.queuedInput.CastSlot != 0 {
			in.CastSlot = p.queuedInput.CastSlot
		}
		in.Flags |= p.queuedInput.Flags
		p.queuedInput = in
		return
	}
	if in.Seq != 0 && pureStop(in) && p.hasInput {
		if !p.hasQueued && !pureStop(p.pendingInput) && int32(in.Seq-p.pendingInput.Seq) > 0 {
			// A stop arrived while a move was still waiting to be applied (alone or as the second step of a paired burst): keep the move for this tick and acknowledge the stop with it, so no step the client predicted is lost and the stop is not delayed.
			p.queuedInput = in
			p.hasQueued = true
			return
		}
	}
	if in.Seq != 0 && p.hasInput && int32(in.Seq-p.pendingInput.Seq) < 0 {
		if pairMoves(in, p.pendingInput) {
			// An identical plain move with the immediately preceding sequence arrived after the newer one: run both steps over the next two ticks, as when they arrive in order.
			p.queuedInput = p.pendingInput
			p.hasQueued = true
			p.pendingInput = in
			p.pairedMove = false
			return
		}
		if pureStop(p.pendingInput) && !pureStop(in) {
			// A stop that overtook the move before it has no direction or action of its own: apply the older input instead, and let the next input or tick end movement. Dropping the older move here loses the last step the player actually sent and shows up as a backward correction when the client reconciles.
			p.pairedMove = false
			p.pendingInput = in
			return
		}
		// Inputs travel unreliably and may arrive out of order: an older input than the one already queued keeps its one-shot presses but must not replace the newer movement, or the acknowledged sequence (ExtTagInputAck) would go backwards.
		if p.pendingInput.CastSlot == 0 {
			p.pendingInput.CastSlot = in.CastSlot
		}
		p.pendingInput.Flags |= in.Flags
		if in.CastSlot != 0 || in.Flags != 0 {
			p.pairedMove = false
		}
		return
	}
	if p.hasInput {
		if in.CastSlot == 0 && p.pendingInput.CastSlot != 0 {
			in.CastSlot = p.pendingInput.CastSlot
		}
		in.Flags |= p.pendingInput.Flags
	}
	p.hasQueued = false
	p.queuedInput = protocol.Input{}
	p.pairedMove = p.hasInput && pairMoves(p.pendingInput, in)
	p.pendingInput = in
	p.hasInput = true
}

// Step advances the entire dungeon encounter by one fixed simulation tick.
func (w *World) Step() {
	w.tick++
	w.stepShardTimers()
	w.flushDirtyProfiles()
	if w.tick%uint64(max(1, w.tickRate)) == 0 {
		w.stepLeaderIdle()
	}
	if w.tick%uint64(max(1, w.tickRate)*cycleCheckIntervalSec) == 0 {
		w.stepCycleRollover()
	}
	w.pruneEvents()
	if w.tick%uint64(max(1, w.tickRate)) == 0 {
		w.pruneReactionICD()
	}
	w.pruneLootDrops()
	w.deliverPendingMail()
	w.stepSocial()
	w.stepPeerTrades()
	w.stepDungeonQueue()
	w.stepEmotes()
	w.stepLootRolls()

	dt := float32(1.0 / float64(w.tickRate))
	peerIDs := w.sortedPeerIDs()

	// Keep mail delivery running above: it can release a hold on the party's save.
	if w.pendingVictory != nil {
		for _, p := range w.humanPlayers {
			p.discardInput()
		}
		w.pollVictorySave()
		return
	}

	// Check for explicit restart request (room leader only when multiple humans are present).
	for _, p := range w.humanPlayers {
		if p.hasInput && p.pendingInput.Flags&protocol.InputFlagRestart != 0 {
			p.pendingInput.Flags &^= protocol.InputFlagRestart
			if w.zone != protocol.ZoneDungeon || w.shard.role == RoleHub {
				// Neither a standalone town nor a hub shard has an encounter to reset.
				continue
			}
			if !w.isRoomLeader(p) {
				w.markProfileDirty(p.peerID, "仅队长可重置副本战斗")
				continue
			}
			if notice := w.restartBlock(p); notice != "" {
				w.markProfileDirty(p.peerID, notice)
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
	if w.holdForInstanceAssembly() {
		for _, p := range w.humanPlayers {
			p.discardInput()
		}
		return
	}

	w.stepPetsAndSummons(peerIDs, dt)
	w.stepAchievementsAndStats(peerIDs, dt)
	w.stepInstanceZoneTracking()

	// During settlement only restart above and reliable commands can change the encounter.
	if w.encounterState != protocol.EncounterActive {
		for _, p := range w.humanPlayers {
			p.discardInput()
		}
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
		w.emitKill(BossEntityID, 0, w.boss.x, w.boss.z)
		if w.onWingBossDefeated(peerIDs) {
			return
		}
		w.encounterState = protocol.EncounterVictory
		w.resetTicks = 0
		w.boss.castKind = bossCastNone
		w.boss.castTicks = 0
		w.boss.castTotal = 0
		// A volatile world has no durable commit to await. Keep its simulation independent of background writer scheduling.
		if w.saves != nil {
			if _, volatile := w.saves.Inner().(*progression.MemoryStore); !volatile {
				w.pendingVictory = &victorySave{started: w.tick}
			}
		}
		w.awardVictoryRewards()
		// Revive after rewards are settled so reward eligibility still sees who died during the fight.
		w.reviveFallenAfterVictory(peerIDs)
		w.persistProfilesAtomic(w.humanPlayers...)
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

// revivePlayer brings a dead player back with pct of max health and mana, clearing curses and the respawn timer.
func (w *World) revivePlayer(p *playerState, pct float64) {
	_ = p.sheet.SetBase("health", math.Max(1, math.Round(p.maxHealth*pct)))
	_ = p.sheet.SetBase("mana", math.Round(p.maxMana*pct))
	p.sheet.RemoveEffectsByTag("status.debuff.curse")
	p.respawnTicks = 0
	p.threat = 0
	p.vy = 0
	p.dashTicks = 0
}

// reviveAtGraveyard revives an open-world death at the Sanctuary Town graveyard, inside the safe zone.
func (w *World) reviveAtGraveyard(p *playerState) {
	w.revivePlayer(p, hubRespawnPct)
	p.x, p.z = hubGraveyardX, hubGraveyardZ
	p.y = world.GroundHeight(w.terrain, p.x, p.z)
	p.gliding = false
	p.swimming = false
	p.flying = false
	p.moveMode = protocol.MoveModeGround
	p.yaw = math.Pi
	if !p.isBot {
		w.markProfileDirty(p.peerID, "已在圣殿城墓园复活")
	}
}

// reviveFallenAfterVictory revives every dead party member once the boss is defeated.
func (w *World) reviveFallenAfterVictory(peerIDs []netplay.PeerID) {
	for _, id := range peerIDs {
		p := w.players[id]
		if p.sheet.Value("health") <= 0 {
			w.revivePlayer(p, victoryRevivePct)
		}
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

// horizontalSpeed is the speed (m/s) a full-magnitude move input carries the player at in its current locomotion state (flight, swimming, mount, dash, glide, sprint or walk).
func (p *playerState) horizontalSpeed() float32 {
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
			speed *= dashSpeedScale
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
	return speed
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
	p.stepCombatRulesTimers()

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
				w.addHealThreat(healer, float64(actual)*0.35)
				w.addWildHealThreat(healer, p, float64(actual)*0.35)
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

	// A dead player is only brought back by an explicit revive (hub graveyard, victory, encounter reset), never by a periodic heal that was still ticking when they died.
	if hpBefore <= 0 && curHP > 0 {
		_ = p.sheet.SetBase("health", 0)
		curHP = 0
	}
	if curHP <= 0 {
		p.caster.Cancel()
		p.mountedID = 0
		p.shield = 0
		p.shieldTicks = 0
		p.threat = 0
		p.sheet.RemoveEffectsByTag("status.buff.regen")
		p.cr.immuneTicks = 0
		w.notePlayerDeath(p)
		// Open world: release to the nearest unlocked waypoint on request or after death.autoReleaseSec. Dungeons and raids: release to the entrance outside a boss fight, a healer's resurrection, or the end of the encounter (wipe resets the party at the entrance, victory revives it).
		w.stepDeadPlayer(p)
		p.discardInput()
		return
	}

	p.cr.deathLogged = false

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

	blocked := w.ccBlocksMove(p)
	var in protocol.Input
	if p.hasInput {
		in = p.pendingInput
		paired := p.pairedMove && !blocked
		switch {
		case p.hasQueued && pureStop(p.queuedInput) && !paired:
			// A stop arrived while the pending move still had a step to apply: apply that move now and acknowledge the stop in the same tick, so no step the client predicted is lost and the stop is not delayed.
			in.Seq = p.queuedInput.Seq
			p.queuedInput = protocol.Input{}
			p.hasQueued = false
			p.hasInput = false
			p.pairedMove = false
		case p.hasQueued && !paired:
			// A reordered older move ran this tick; the newer move it preceded runs on the next tick.
			p.pendingInput = p.queuedInput
			p.queuedInput = protocol.Input{}
			p.hasQueued = false
			p.hasInput = true
			p.pairedMove = false
		default:
			p.hasInput = paired
			p.pairedMove = false
			if paired {
				// Acknowledge the earlier move now. The latest stays replaceable until the next tick.
				in.Seq--
			}
		}
		p.ackSeq = in.Seq
	}
	if blocked {
		// Stunned or rooted: no movement, jump, glide or dash.
		in.MoveX, in.MoveZ = 0, 0
		in.Flags &^= protocol.InputFlagJump | protocol.InputFlagDash | protocol.InputFlagDescend
	}

	if in.Flags&protocol.InputFlagTabTarget != 0 {
		p.targetID = w.nextEnemyTarget(p, in.Yaw)
		p.targetAuto = false
	} else if in.TargetID != 0 {
		p.targetID = in.TargetID
		p.targetAuto = false
	}
	if w.zone == protocol.ZoneDungeon {
		if p.targetID != BossEntityID && w.findAliveAdd(p.targetID) == nil {
			p.targetID = BossEntityID
		}
		if p.targetID == BossEntityID {
			if id := w.sealedTargetFallback(p); id != 0 {
				p.targetID = id
			}
		}
	} else if !w.isPvPOpponentTarget(p) {
		// A live duel / arena opponent stays targeted; otherwise fall back to the nearest wild mob.
		curMob := w.findAliveWildMob(p.targetID)
		if curMob == nil || math.Hypot(float64(curMob.x-p.x), float64(curMob.z-p.z)) > 36 {
			if near := w.nearestAliveWildMob(p.x, p.z, 28); near != nil {
				p.targetID = near.entityID
				p.targetAuto = true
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
			w.emitCastFail(p, protocol.CastFailPotionCooldown)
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
			w.emitCastFail(p, protocol.CastFailPotionCooldown)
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
		if roof, ok := world.DistrictRoof(w.terrain, p.x, p.z); ok {
			groundY = max(groundY, roof)
		}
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
		speed := p.horizontalSpeed()
		fromX, fromZ := p.x, p.z
		p.x += mx * speed * dt
		p.z += mz * speed * dt
		w.enforceSpeedLimit(p, fromX, fromZ, dt)
		if w.zone == protocol.ZoneHub {
			p.x = clampF32(p.x, -world.OverworldHalfExtent, world.OverworldHalfExtent)
			p.z = clampF32(p.z, -world.OverworldHalfExtent, world.OverworldHalfExtent)
			// Reject a wall crossing while allowing movement along the free axis and flight over the roof.
			if roof, ok := world.DistrictRoof(w.terrain, p.x, p.z); ok && roof > p.y+.45 {
				if edge, hit := world.DistrictRoof(w.terrain, p.x, fromZ); !hit || edge <= p.y+.45 {
					p.z = fromZ
				} else if edge, hit := world.DistrictRoof(w.terrain, fromX, p.z); !hit || edge <= p.y+.45 {
					p.x = fromX
				} else {
					p.x, p.z = fromX, fromZ
				}
			}
		} else {
			p.x, p.z = clampArena(p.x, p.z, w.arenaRadius-0.8)
		}

		if _, phase, _, active := p.caster.Active(); active && phase == ability.PhaseCasting {
			p.caster.Cancel()
		}
	} else if in.Yaw != 0 {
		p.yaw = in.Yaw
	}
	// The acknowledged speed is what the player's next move input will travel at in its current state (zero while crowd-controlled), which the client multiplies its unacknowledged inputs by to predict its position.
	p.ackSpeed = 0
	if !w.ccBlocksMove(p) {
		p.ackSpeed = p.horizontalSpeed()
	}

	// Vertical physics: Free 3D Flight | Swimming Buoyancy | Gravity & Wind-Glider + Stamina Regen.
	newGroundY := float32(0)
	if w.zone == protocol.ZoneHub {
		newGroundY = world.GroundHeight(w.terrain, p.x, p.z)
		if roof, ok := world.DistrictRoof(w.terrain, p.x, p.z); ok {
			newGroundY = max(newGroundY, roof)
		}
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
	// Server-side cast validation; every refusal carries a CastFail* reason code the client localizes.
	if p.isDead() {
		w.emitCastFail(p, protocol.CastFailDead)
		return
	}
	if reason := w.ccCastBlock(p); reason != 0 {
		w.emitCastFail(p, reason)
		return
	}
	if !isOffGCDSkill(sk) && p.gcdTicks > 0 {
		w.emitCastFail(p, protocol.CastFailGlobalCooldown)
		return
	}
	if st, ok := p.caster.Status(sk.ID); ok && st.Cooldown > 0 {
		w.emitCastFail(p, protocol.CastFailCooldown)
		return
	}
	if p.sheet.Value("mana") < sk.ManaCost {
		w.emitCastFail(p, protocol.CastFailNoMana)
		return
	}
	if sk.EnergyCost > 0 && float64(p.energy) < sk.EnergyCost {
		w.emitCastFail(p, protocol.CastFailNoEnergy)
		return
	}

	var targetSheet *stats.Sheet
	var targetPeer, pvpVictim netplay.PeerID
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
			if opp := w.pvpTarget(p, rng); opp != nil && sk.Range > 0 {
				tx, tz = opp.x, opp.z
				p.yaw = float32(math.Atan2(float64(opp.x-p.x), float64(opp.z-p.z)))
			} else if !w.inTownSafeZone(p) {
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
		ally := w.resolveFriendlyTarget(p, peerIDs, false, sk.Range)
		if ally == nil {
			w.emitCastFail(p, protocol.CastFailInvalidTarget)
			return
		}
		if sk.Range > 0 && math.Hypot(float64(ally.x-p.x), float64(ally.z-p.z)) > sk.Range {
			w.emitCastFail(p, protocol.CastFailOutOfRange)
			return
		}
		if ally != p && !w.hasLineOfSight(p, ally.x, ally.y, ally.z) {
			w.emitCastFail(p, protocol.CastFailLineOfSight)
			return
		}
		targetSheet = ally.sheet
		targetPeer = ally.peerID
		tx, tz = ally.x, ally.z
		if ally.peerID != p.peerID {
			p.yaw = float32(math.Atan2(float64(ally.x-p.x), float64(ally.z-p.z)))
		}

	case data.SkillDispel:
		ally := w.resolveFriendlyTarget(p, peerIDs, true, sk.Range)
		if ally == nil {
			w.emitCastFail(p, protocol.CastFailInvalidTarget)
			return
		}
		if sk.Range > 0 && math.Hypot(float64(ally.x-p.x), float64(ally.z-p.z)) > sk.Range {
			w.emitCastFail(p, protocol.CastFailOutOfRange)
			return
		}
		if ally != p && !w.hasLineOfSight(p, ally.x, ally.y, ally.z) {
			w.emitCastFail(p, protocol.CastFailLineOfSight)
			return
		}
		targetSheet = ally.sheet
		targetPeer = ally.peerID
		tx, tz = ally.x, ally.z

	default: // SkillDamage, SkillTaunt, SkillInterrupt
		if w.zone == protocol.ZoneHub {
			// A consented duel / matched arena opponent is a valid target anywhere (pvp.go); the hit lands through damagePlayerFrom.
			if sk.Kind == data.SkillDamage || sk.Kind == data.SkillInterrupt {
				if opp := w.pvpTarget(p, sk.Range); opp != nil {
					if !w.hasLineOfSight(p, opp.x, opp.y, opp.z) {
						w.emitCastFail(p, protocol.CastFailLineOfSight)
						return
					}
					p.targetID = uint32(opp.peerID)
					p.targetAuto = false
					pvpVictim = opp.peerID
					targetSheet = w.pvpScratchSheet()
					targetPeer = 0
					tx, tz = opp.x, opp.z
					p.yaw = float32(math.Atan2(float64(opp.x-p.x), float64(opp.z-p.z)))
					break
				}
			}
			if w.inTownSafeZone(p) {
				w.emitCastFail(p, protocol.CastFailSafeZone)
				return
			}
			selected := w.findAliveWildMob(p.targetID)
			mob := selected
			if mob == nil || (sk.Range > 0 && math.Hypot(float64(mob.x-p.x), float64(mob.z-p.z)) > sk.Range) {
				rng := sk.Range
				if rng <= 0 {
					rng = 14.0
				}
				mob = w.nearestAliveWildMob(p.x, p.z, rng)
			}
			if mob == nil {
				if selected != nil && !p.targetAuto {
					w.emitCastFail(p, protocol.CastFailOutOfRange)
				} else {
					w.emitCastFail(p, protocol.CastFailInvalidTarget)
				}
				return
			}
			if !w.hasLineOfSight(p, mob.x, mob.y, mob.z) {
				w.emitCastFail(p, protocol.CastFailLineOfSight)
				return
			}
			p.targetID = mob.entityID
			targetSheet = mob.sheet
			targetPeer = 0
			tx, tz = mob.x, mob.z
			p.yaw = float32(math.Atan2(float64(mob.x-p.x), float64(mob.z-p.z)))
			break
		}
		if sk.Kind == data.SkillDamage || sk.Kind == data.SkillTaunt {
			if add := w.findAliveAdd(p.targetID); add != nil && (sk.Kind == data.SkillDamage || add.meleeDamage > 0) {
				dist := math.Hypot(float64(add.x-p.x), float64(add.z-p.z))
				if sk.Range > 0 && dist > sk.Range {
					w.emitCastFail(p, protocol.CastFailOutOfRange)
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
			w.emitCastFail(p, protocol.CastFailInvalidTarget)
			return
		}
		dist := math.Hypot(float64(w.boss.x-p.x), float64(w.boss.z-p.z))
		if sk.Range > 0 && dist > sk.Range {
			w.emitCastFail(p, protocol.CastFailOutOfRange)
			return
		}
		targetSheet = w.boss.sheet
		targetPeer = 0
		tx, tz = w.boss.x, w.boss.z
		p.yaw = float32(math.Atan2(float64(w.boss.x-p.x), float64(w.boss.z-p.z)))
	}

	// Capture boss HP before instant abilities resolve so we can track damage accurately.
	p.castTarget = targetPeer
	prevPvPTarget := p.castPvPTarget
	p.castPvPTarget = pvpVictim
	p.castTargetX = tx
	p.castTargetZ = tz
	p.castSkillSlot = slot

	if p.caster.TryActivateOn(sk.ID, targetSheet) != ability.ReasonOK {
		// A refused press (e.g. while another cast is in flight) must not retarget the cast that is still running.
		p.castPvPTarget = prevPvPTarget
	}
	p.hasActiveCD = true
}

func (w *World) resolveFriendlyTarget(p *playerState, peerIDs []netplay.PeerID, preferCursed bool, rng float64) *playerState {
	// Automatic picks only consider the caster's group within the skill's range: in a hub shard every player on the map is in peerIDs, and a stranger hundreds of meters away must not be chosen (which would make the cast fail out of range). The caster is always a candidate.
	candidate := func(ally *playerState) bool {
		if ally == nil || ally.sheet.Value("health") <= 0 {
			return false
		}
		if ally == p {
			return true
		}
		if w.zone == protocol.ZoneHub && !inSameParty(p, ally) {
			return false
		}
		return rng <= 0 || math.Hypot(float64(ally.x-p.x), float64(ally.z-p.z)) <= rng
	}
	if preferCursed {
		if p.allyTarget != 0 {
			if ally, ok := w.players[p.allyTarget]; ok && ally.sheet.Value("health") > 0 && ally.sheet.HasTag("status.debuff.curse") {
				return ally
			}
		}
		for _, id := range peerIDs {
			ally := w.players[id]
			if candidate(ally) && ally.sheet.HasTag("status.debuff.curse") {
				return ally
			}
		}
	}
	if p.allyTarget != 0 {
		if ally, ok := w.players[p.allyTarget]; ok && ally.sheet.Value("health") > 0 {
			return ally
		}
	}
	// Smart-heal fallback: lowest health ratio among alive group members in range.
	var lowest *playerState
	lowestRatio := 2.0
	for _, id := range peerIDs {
		ally := w.players[id]
		if !candidate(ally) {
			continue
		}
		ratio := ally.sheet.Value("health") / math.Max(1, ally.maxHealth)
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
	w.noteTutorialAbility(p, idx)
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
		if sk.ShieldPct > 0 {
			w.grantShield(p, p.maxHealth*sk.ShieldPct, sk.ShieldSec)
			w.addCombatThreat(p, 45)
			w.emitEvent(protocol.CombatEvent{
				Kind:       protocol.EventAbsorb,
				SourcePeer: uint32(p.peerID),
				TargetID:   uint32(p.peerID),
				ToX:        p.x,
				ToZ:        p.z,
				Value:      int32(math.Round(p.maxHealth * sk.ShieldPct)),
				Label:      sk.Label,
			})
		}

	case data.SkillDamage:
		baseMag := sk.Power
		comboMult := 1.0
		comboLabel := sk.Label
		// Slot 1 drives a 3-hit normal attack combo chain (3rd hit finisher: comboFinisherMult damage + bonus energy).
		if idx == 0 {
			p.comboStep = (p.comboStep % 3) + 1
			p.comboTicks = w.secToTicks(sk.ComboWindowSec)
			if p.comboStep == 3 {
				comboMult = sk.ComboFinisherMult
				p.energy = float32(math.Min(100, float64(p.energy)+sk.ComboFinisherEnergy))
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
			if opp := w.pvpLockedTarget(p); opp != nil {
				if w.resolvePvPHit(p, opp, baseMag, rankMult, comboMult, sk.GuaranteedCrit, comboLabel) && opp.soc.fight != nil {
					w.applyOnHitToPlayer(p, opp, sk)
				}
				return
			}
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

		// Skills whose ability applies an instant target effect already subtracted Power through ability.Caster; DoT skills such as Solar Burn did not.
		alreadyApplied := targetEffectAmount(sk, baseMag)
		if abilityID == "solar-burn" && hittingBoss {
			w.boss.lastBurnSource = p.peerID
		}
		est, isCrit := w.applyScaledDamage(p, targetSheet, baseMag, rankMult, comboMult, hittingBoss, sk.GuaranteedCrit, alreadyApplied)
		w.applyCombatDebuffs(p, sk, targetSheet)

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

		// Elemental aura & reaction resolution (elements.go).
		if est > 0 {
			w.applyElementalHit(p, skillElement(sk), elementalTarget{entityID: targetID, x: tx, z: tz, sheet: targetSheet, elem: targetElem, elemTicks: targetElemTicks, hittingBoss: hittingBoss}, float64(est))
		}

	case data.SkillTaunt:
		maxThreat := p.threat
		for _, other := range w.players {
			if other.threat > maxThreat {
				maxThreat = other.threat
			}
		}
		p.threat = maxThreat + 220
		tauntID, tauntX, tauntZ := BossEntityID, w.boss.x, w.boss.z
		if add := w.findAliveAdd(p.targetID); w.zone == protocol.ZoneDungeon && add != nil && add.meleeDamage > 0 {
			// Taunting a targeted melee add peels it onto the tank instead of the boss.
			w.onAddTaunt(add, p)
			tauntID, tauntX, tauntZ = add.entityID, add.x, add.z
		} else if w.zone == protocol.ZoneDungeon && w.boss.sheet.Value("health") > 0 {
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
			TargetID:   tauntID,
			FromX:      p.x,
			FromZ:      p.z,
			ToX:        tauntX,
			ToZ:        tauntZ,
			Label:      sk.Label,
		})

	case data.SkillInterrupt:
		baseMag := sk.Power
		hittingBoss := w.zone == protocol.ZoneDungeon
		targetSheet := w.boss.sheet
		tx, tz := w.boss.x, w.boss.z
		targetID := BossEntityID
		var wildTarget *wildMobState
		if w.zone == protocol.ZoneHub {
			if opp := w.pvpLockedTarget(p); opp != nil {
				// Interrupts against a duel / arena opponent land their crowd control under PvP diminishing returns.
				if w.resolvePvPHit(p, opp, baseMag, rankMult, 1.0, sk.GuaranteedCrit, sk.Label) && opp.soc.fight != nil {
					opp.caster.Cancel()
					w.applyOnHitToPlayer(p, opp, sk)
				}
				return
			}
			if wm := w.findAliveWildMob(p.targetID); wm != nil && wm.aiState != protocol.MobAIEvade {
				wildTarget = wm
				targetSheet = wm.sheet
				tx, tz = wm.x, wm.z
				targetID = wm.entityID
				hittingBoss = false
			}
		}
		alreadyApplied := targetEffectAmount(sk, baseMag)
		est, isCrit := w.applyScaledDamage(p, targetSheet, baseMag, rankMult, 1.0, hittingBoss, sk.GuaranteedCrit, alreadyApplied)
		w.applyCombatDebuffs(p, sk, targetSheet)
		if wildTarget != nil {
			w.onWildMobDamaged(wildTarget, p, float64(est))
		}
		if wildTarget != nil && w.tryInterruptWildMob(wildTarget, p, est) {
			// Interrupted a wild monster's windup special attack.
		} else if hittingBoss && w.interruptBossCast(p, est, "Interrupted!") {
			// Interrupted the boss's interruptible cast.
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
		w.applyDirectHeal(p, ally, sk.Heal, rankMult, sk.Label, targetEffectAmount(sk, sk.Heal))

	case data.SkillDispel:
		removed := 0
		for _, ally := range w.groupSupportTargets(p, sk.SupportRadius()) {
			removed += ally.sheet.RemoveEffectsByTag("status.debuff.curse")
		}
		ally := p
		if found, ok := w.players[p.castTarget]; ok && found.sheet.Value("health") > 0 {
			ally = found
		}
		w.applyDirectHeal(p, ally, sk.Heal, rankMult, sk.Label, targetEffectAmount(sk, sk.Heal))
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
		for _, ally := range w.groupSupportTargets(p, sk.SupportRadius()) {
			w.applyPartyEffects(p, ally, sk)
			if sk.ShieldPct > 0 {
				w.grantShield(ally, ally.maxHealth*sk.ShieldPct, sk.ShieldSec)
			}
		}
		w.applyDirectHeal(p, p, sk.Heal, rankMult, sk.Label, 0)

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
	inElem := skillElement(sk)

	// Group support components (Cleric AoE/Burst heals, Vanguard Ultimate ward) reach group members within the skill's radius of the caster.
	if sk.Heal > 0 || sk.ShieldPct > 0 || len(sk.PartyEffects) > 0 || sk.Cleanse {
		for _, ally := range w.groupSupportTargets(p, sk.SupportRadius()) {
			if sk.Heal > 0 {
				w.applyDirectHeal(p, ally, sk.Heal, rankMult, sk.Label, 0)
			}
			if sk.Cleanse {
				ally.sheet.RemoveEffectsByTag("status.debuff.curse")
			}
			w.applyPartyEffects(p, ally, sk)
			if sk.ShieldPct > 0 {
				w.grantShield(ally, ally.maxHealth*sk.ShieldPct, sk.ShieldSec)
			}
		}
	}

	// PvP opponents inside the blast take the hit too (pvp.go).
	w.pvpAoEHits(p, sk.Power, rankMult, cx, cz, rad, sk.Label)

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
	baseRaw := sk.Power
	for _, tgt := range targets {
		if baseRaw <= 0 {
			continue
		}
		if tgt.wildMob != nil && tgt.wildMob.aiState == protocol.MobAIEvade {
			continue
		}
		dmgInt, _ := w.applyScaledDamage(p, tgt.sheet, baseRaw, rankMult, 1.0, tgt.hittingBoss, sk.GuaranteedCrit, 0)
		w.applyCombatDebuffs(p, sk, tgt.sheet)
		if tgt.wildMob != nil {
			w.onWildMobDamaged(tgt.wildMob, p, float64(dmgInt))
		}
		totalHit += dmgInt
		dmg := float64(dmgInt)

		w.applyElementalHit(p, inElem, elementalTarget{entityID: tgt.entityID, x: tgt.x, z: tgt.z, sheet: tgt.sheet, elem: tgt.elem, elemTicks: tgt.elemTicks, hittingBoss: tgt.hittingBoss}, dmg)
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

// targetEffectAmount returns how much of amount ability.Caster already applied to the skill's target through the ability's instant `to: target` effect, which the simulation reconciles against instead of applying twice.
func targetEffectAmount(sk data.SkillSlotDef, amount float64) float64 {
	if sk.AppliesTargetEffect {
		return amount
	}
	return 0
}

// groupSupportTargets returns the alive allies a group heal, buff, shield or cleanse from caster reaches: within radius of the caster and, in the open world, only the caster and members of the caster's party (inside an instance the seated room is the group). The caster is always included.
func (w *World) groupSupportTargets(caster *playerState, radius float64) []*playerState {
	var out []*playerState
	r2 := float32(radius * radius)
	for _, id := range w.sortedPeerIDs() {
		ally := w.players[id]
		if ally.sheet.Value("health") <= 0 {
			continue
		}
		if ally != caster {
			if w.zone == protocol.ZoneHub && !inSameParty(caster, ally) {
				continue
			}
			dx, dz := ally.x-caster.x, ally.z-caster.z
			if dx*dx+dz*dz > r2 {
				continue
			}
		}
		out = append(out, ally)
	}
	return out
}

// applyPartyEffects applies the skill's partyEffects from caster onto ally, crediting caster for any heal-over-time they grant.
func (w *World) applyPartyEffects(caster, ally *playerState, sk data.SkillSlotDef) {
	for _, name := range sk.PartyEffects {
		eff, ok := w.bundle.Effects[name]
		if !ok {
			continue
		}
		_, _ = ally.sheet.Apply(caster.caster.Source, eff)
		if slices.Contains(eff.GrantTags, "status.buff.regen") {
			ally.lastHotSource = caster.peerID
		}
	}
}

func (w *World) stepBoss(peerIDs []netplay.PeerID, dt float32) {
	if w.stepSealedBoss(peerIDs) {
		return
	}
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
	t := w.bossTuning()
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
	w.stepEncounterPressure(peerIDs)

	// Phase 1 -> Phase 2 transition (phase2PctHard on Raid/Heroic+, phase2Pct on Normal 5-man).
	p2Ratio := t.Phase2Pct
	if w.hardMechanicsActive() {
		p2Ratio = t.Phase2PctHard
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

	// Phase 2 -> Phase 3 Final Stand transition at <= phase3Pct HP (Heroic+/Raid/Mythic Ascent).
	if w.boss.phase == 2 && hp <= w.bossScaledMaxHP()*t.Phase3Pct && w.hardMechanicsActive() {
		w.boss.phase = 3
		p3Label := "阶段三：终焉爆发！"
		if w.affixMask&data.AffixFrenzied != 0 {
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
		if w.difficulty >= data.DiffMythic || w.affixMask&data.AffixVolatile != 0 || t.ExplosiveOrbs {
			w.spawnExplosiveOrb()
			w.boss.explosiveCD = w.secToTicks(11.0)
		}
	}

	// Periodic void orbs on the Mythic Ascent orb affix (data.AffixVolatile), Mythic P3, or bosses with explosiveOrbs (Raid Final Boss) from P2.
	if w.boss.phase >= 2 && (w.affixMask&data.AffixVolatile != 0 || t.ExplosiveOrbs || (w.difficulty >= data.DiffMythic && w.boss.phase >= 3)) {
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
			w.boss.castMech = nil
			w.boss.castTicks = 0
			w.boss.castTotal = 0
			cdSec := t.AbilityP1Sec
			if w.boss.phase == 2 {
				cdSec = t.AbilityP2Sec
			} else if w.boss.phase >= 3 {
				cdSec = t.AbilityP2Sec * t.AbilityP3Mult
			}
			if w.affixMask&data.AffixHardened != 0 {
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
	meleeRange := float32(t.MeleeRange)
	if dist > meleeRange {
		spd := float32(t.MoveSpeed)
		if w.boss.sheet.HasTag("status.debuff.frostbite") {
			spd *= 0.75
		}
		step := spd * dt
		if step > dist-meleeRange {
			step = dist - meleeRange
		}
		w.boss.x += (dx / dist) * step
		w.boss.z += (dz / dist) * step
		w.boss.x, w.boss.z = clampArena(w.boss.x, w.boss.z, w.arenaRadius-1.2)
	} else if w.boss.meleeCooldown == 0 {
		w.damagePlayerFrom(target, t.MeleeDamage, w.boss.x, w.boss.z, "Boss Melee")
		meleeSec := t.MeleeP1Sec
		if w.boss.phase >= 2 {
			meleeSec = t.MeleeP2Sec
		}
		if w.boss.sheet.HasTag("status.debuff.frostbite") {
			meleeSec *= 1.25
		}
		w.boss.meleeCooldown = w.secToTicks(meleeSec)
	}
}

// hardMechanicsActive reports whether hardOnly mechanics, the harder phase-2 threshold and phase 3 are in play: on raids and on Heroic or harder.
func (w *World) hardMechanicsActive() bool {
	return w.currentEncounter().IsRaid || w.difficulty >= data.DiffHeroic
}

// bossCastKindFor maps an encounters.yaml mechanic primitive onto the cast kind the simulation, bots and snapshot use. Orbs and adds are summons without a telegraph.
func bossCastKindFor(kind data.BossMechanicKind) bossCastKind {
	switch kind {
	case data.MechNova:
		return bossCastSolarNova
	case data.MechInterrupt:
		return bossCastVoidBolt
	case data.MechStack:
		return bossCastStack
	case data.MechTankBuster:
		return bossCastTankBuster
	case data.MechDonut:
		return bossCastShockwave
	default:
		return bossCastSummon
	}
}

// bossRotation returns the mechanics the boss cycles through in its current phase, skipping hardOnly mechanics on Normal 5-player runs.
func (w *World) bossRotation() []*data.BossMechanic {
	t := w.bossTuning()
	ids := t.Rotation.Phase1
	if w.boss.phase >= 2 {
		ids = t.Rotation.Phase2
	}
	hard := w.hardMechanicsActive()
	seq := make([]*data.BossMechanic, 0, len(ids))
	for _, id := range ids {
		m := t.Mechanic(id)
		if m == nil || (m.HardOnly && !hard) {
			continue
		}
		seq = append(seq, m)
	}
	return seq
}

func (w *World) startNextBossCast(peerIDs []netplay.PeerID, threatTarget *playerState) {
	seq := w.bossRotation()
	if len(seq) == 0 {
		return
	}
	mech := seq[w.boss.abilityIndex%len(seq)]
	w.boss.abilityIndex++
	w.boss.castKind = bossCastKindFor(mech.Kind)
	w.boss.castMech = mech
	w.boss.castTicks = 0
	w.boss.castTotal = w.secToTicks(mech.CastSec)
	faceTarget := func(p *playerState) {
		w.boss.yaw = float32(math.Atan2(float64(p.x-w.boss.x), float64(p.z-w.boss.z)))
	}

	switch w.boss.castKind {
	case bossCastSolarNova:
		victim := threatTarget
		if mech.Target == data.MechTargetFarthest {
			victim = w.pickFarthestTarget(peerIDs, threatTarget)
		}
		w.boss.castTargetPeer = victim.peerID
		w.boss.telegraphX = victim.x
		w.boss.telegraphZ = victim.z
		faceTarget(victim)

	case bossCastVoidBolt:
		w.boss.castTargetPeer = threatTarget.peerID
		faceTarget(threatTarget)

	case bossCastStack:
		marked := w.pickStackTarget(peerIDs, threatTarget)
		w.boss.castTargetPeer = marked.peerID
		w.boss.telegraphX = marked.x
		w.boss.telegraphZ = marked.z
		faceTarget(marked)

	case bossCastTankBuster:
		w.boss.castTargetPeer = threatTarget.peerID
		w.boss.telegraphX = threatTarget.x
		w.boss.telegraphZ = threatTarget.z
		faceTarget(threatTarget)

	case bossCastShockwave:
		w.boss.telegraphX = w.boss.x
		w.boss.telegraphZ = w.boss.z

	case bossCastSummon:
		w.boss.telegraphX = w.boss.x
		w.boss.telegraphZ = w.boss.z
	}
}

// pickFarthestTarget returns the alive player farthest from the boss, or fallback when nobody else is alive.
func (w *World) pickFarthestTarget(peerIDs []netplay.PeerID, fallback *playerState) *playerState {
	best := fallback
	bestD := float32(-1)
	for _, id := range peerIDs {
		p := w.players[id]
		if p.sheet.Value("health") <= 0 {
			continue
		}
		dx, dz := p.x-w.boss.x, p.z-w.boss.z
		if d := dx*dx + dz*dz; d > bestD {
			best, bestD = p, d
		}
	}
	return best
}

// interruptBossCast stops the boss's interruptible cast, applies boss-exposed and locks its next ability for interruptLockoutSec. It reports false when the boss is not casting anything interruptible.
func (w *World) interruptBossCast(p *playerState, value int32, label string) bool {
	if w.boss.castKind != bossCastVoidBolt || w.boss.castTotal <= 0 {
		return false
	}
	w.boss.castKind = bossCastNone
	w.boss.castMech = nil
	w.boss.castTicks = 0
	w.boss.castTotal = 0
	w.boss.abilityCooldown = w.secToTicks(w.bossTuning().InterruptLockoutSec)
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
		Value:      value,
		Label:      label,
	})
	return true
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
	m := w.boss.castMech
	if m == nil {
		return
	}
	switch w.boss.castKind {
	case bossCastSolarNova:
		for _, id := range peerIDs {
			p := w.players[id]
			if p.sheet.Value("health") <= 0 {
				continue
			}
			if math.Hypot(float64(p.x-w.boss.telegraphX), float64(p.z-w.boss.telegraphZ)) <= m.Radius {
				w.damagePlayer(p, m.Damage)
			}
		}

	case bossCastVoidBolt:
		var victims []*playerState
		if m.PartyWide {
			// Party-wide casts (Frost Resonance, Eclipse Judgment) afflict everyone if uninterrupted.
			for _, id := range peerIDs {
				if p := w.players[id]; p.sheet.Value("health") > 0 {
					victims = append(victims, p)
				}
			}
		} else {
			victim := fallback
			if p, ok := w.players[w.boss.castTargetPeer]; ok && p.sheet.Value("health") > 0 {
				victim = p
			}
			if victim != nil {
				victims = append(victims, victim)
			}
		}
		curse, hasCurse := w.bundle.Effects["abyssal-curse"]
		for _, p := range victims {
			w.damagePlayer(p, m.Damage)
			if m.Curse && hasCurse {
				_, _ = p.sheet.Apply("boss-"+m.ID, curse)
			}
		}
		// Reaching resolution means nobody interrupted the cast.
		w.onCoordinationFailure(m.CastName)

	case bossCastStack:
		var soaked []*playerState
		alive := 0
		for _, id := range peerIDs {
			p := w.players[id]
			if p.sheet.Value("health") <= 0 {
				continue
			}
			alive++
			if math.Hypot(float64(p.x-w.boss.telegraphX), float64(p.z-w.boss.telegraphZ)) <= m.Radius {
				soaked = append(soaked, p)
			}
		}
		// A stack that needs more soakers than are alive only asks for everyone still standing.
		if need := min(m.MinSoakers, alive); need > 0 && len(soaked) < need {
			for _, id := range peerIDs {
				if p := w.players[id]; p.sheet.Value("health") > 0 {
					w.damagePlayer(p, m.FailDamage)
				}
			}
			w.emitEvent(protocol.CombatEvent{
				Kind:     protocol.EventStackResolve,
				TargetID: BossEntityID,
				ToX:      w.boss.telegraphX,
				ToZ:      w.boss.telegraphZ,
				Value:    int32(len(soaked)),
				Label:    fmt.Sprintf("%s failed x%d/%d", m.CastName, len(soaked), need),
			})
			w.onCoordinationFailure(m.CastName)
			return
		}
		if len(soaked) > 0 {
			share := m.Damage / float64(len(soaked))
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
			w.damagePlayerFrom(victim, m.Damage, w.boss.x, w.boss.z, m.CastName)
			if m.Sunder {
				if eff, ok := w.bundle.Effects["sunder-armor"]; ok {
					_, _ = victim.sheet.Apply("boss-tank-buster", eff)
				}
			}
		}

	case bossCastShockwave:
		hitCount := 0
		innerR, outerR, push := float32(m.InnerRadius), float32(m.Radius), float32(m.Knockback)
		for _, id := range peerIDs {
			p := w.players[id]
			if p.sheet.Value("health") <= 0 {
				continue
			}
			dx := p.x - w.boss.x
			dz := p.z - w.boss.z
			dist := float32(math.Hypot(float64(dx), float64(dz)))
			// Expanding donut ring: the inner circle and the far outer edge are safe.
			if dist >= innerR && dist <= outerR {
				w.damagePlayerFrom(p, m.Damage, w.boss.x, w.boss.z, m.CastName)
				if dist > 0.05 && push > 0 {
					nx, nz := dx/dist, dz/dist
					p.x, p.z = clampArena(p.x+nx*push, p.z+nz*push, w.arenaRadius-0.8)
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
			Label:    m.CastName,
		})

	case bossCastSummon:
		w.spawnMechanicHelpers(m)
	}
}

// spawnMechanicHelpers summons the explosive orbs or adds of an orbs/adds mechanic around the boss. Helpers already alive from the same mechanic count against a cap of twice its Count, so an ignored mechanic cannot flood the arena.
func (w *World) spawnMechanicHelpers(m *data.BossMechanic) {
	alive := 0
	for _, a := range w.adds {
		if a.mechanicID == m.ID && a.sheet.Value("health") > 0 {
			alive++
		}
	}
	spawn := min(m.Count, 2*m.Count-alive)
	if spawn <= 0 {
		return
	}
	hp := math.Round(m.AddHP * w.difficultyHPScale())
	if w.affixMask&data.AffixHardened != 0 {
		hp = math.Round(hp * 1.25)
	}
	isOrb := m.Kind == data.MechOrbs
	for i := range spawn {
		sh, err := newCombatSheet(hp, 0, 1)
		if err != nil {
			continue
		}
		angle := float64(i)*(2*math.Pi/float64(spawn)) + float64(w.tick%12)*(math.Pi/6.0)
		ax := w.boss.x + float32(math.Cos(angle))*5.5
		az := w.boss.z + float32(math.Sin(angle))*5.5
		ax, az = clampArena(ax, az, w.arenaRadius-2.0)
		// Summoned helpers respawn every rotation, so they grant XP only: gold or Aether Shards here would be an endless farm.
		a := &addState{
			entityID:      w.allocAddID(),
			kind:          2,
			level:         uint8(6 + w.difficulty*2),
			name:          m.AddName,
			x:             ax,
			z:             az,
			maxHP:         hp,
			sheet:         sh,
			pulseCooldown: w.secToTicks(4.5),
			mechanicID:    m.ID,
			xp:            25,
			meleeDamage:   m.AddDamage,
		}
		if a.meleeDamage <= 0 {
			a.meleeDamage = w.addMeleeDamage()
		}
		if isOrb {
			a.meleeDamage = 0
			a.kind = 0
			a.element = protocol.ElementEmber
			a.pulseCooldown = w.secToTicks(99)
			a.explosiveTicks = w.secToTicks(m.FuseSec)
			a.explodeDamage = m.Damage
		}
		w.adds = append(w.adds, a)
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:     protocol.EventPhaseChange,
		TargetID: BossEntityID,
		ToX:      w.boss.x,
		ToZ:      w.boss.z,
		Value:    int32(w.boss.phase), // the client banner reads Value as the current phase
		Label:    m.CastName + " · 优先转火!",
	})
}

func (w *World) damagePlayer(p *playerState, raw float64) {
	w.damagePlayerFrom(p, raw, w.boss.x, w.boss.z, "Boss")
}

func (w *World) damagePlayerFrom(p *playerState, raw float64, fromX, fromZ float32, label string) {
	if p == nil || p.sheet.Value("health") <= 0 || raw <= 0 {
		return
	}
	w.markInCombat(p)
	if p.cr.immuneTicks > 0 {
		// Respawn protection: no damage until it runs out or the player attacks.
		w.emitEvent(protocol.CombatEvent{
			Kind:     protocol.EventDodge,
			TargetID: uint32(p.peerID),
			FromX:    fromX,
			FromZ:    fromZ,
			ToX:      p.x,
			ToZ:      p.z,
			Label:    protocol.CCImmuneLabelPlayer,
		})
		return
	}
	// Dash i-frames or passive dodge roll cleanly evades incoming hit.
	if p.dashTicks > 0 || w.rollCrit(p.dodgeChance()) {
		w.emitEvent(protocol.CombatEvent{
			Kind:     protocol.EventDodge,
			TargetID: uint32(p.peerID),
			FromX:    fromX,
			FromZ:    fromZ,
			ToX:      p.x,
			ToZ:      p.z,
			Label:    protocol.DodgeLabel,
		})
		return
	}
	// Defense mitigation (combat_rules.yaml stats.defense) applies before damage taken modifiers and difficulty scaling.
	mult := (1 - p.mitigation()) * p.sheet.Value("damage_taken") * w.difficultyDamageScale()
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
	p.cr.lastHitLabel = label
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
			// Must beat current target by more than the OT threshold (when current target has threat > 0).
			if cur.threat > 0 && float64(p.threat) <= float64(cur.threat)*ratio {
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
	if w.pendingVictory != nil && ev.Kind == protocol.EventLootDrop {
		w.pendingVictory.loot = append(w.pendingVictory.loot, ev)
		return
	}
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
	if len(w.events) > maxEventCandidates {
		n := copy(w.events, w.events[len(w.events)-maxEventCandidates:])
		w.events = w.events[:n]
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
		if !p.isBot && w.zone == protocol.ZoneDungeon {
			if p.isDead() && w.bossFightInProgress() {
				combatFlags |= protocol.CombatFlagReleaseBlocked
			}
			if w.encounterState != protocol.EncounterActive {
				if !w.isRoomLeader(p) {
					combatFlags |= protocol.CombatFlagAwaitLeader
				} else if w.restartBlock(p) != "" {
					combatFlags |= protocol.CombatFlagRetryLocked
				}
			}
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
	var telegraphInner float32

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
		if m := w.boss.castMech; w.boss.castTotal > 0 && m != nil {
			bossCastProg = float32(w.boss.castTicks) / float32(w.boss.castTotal)
			bossCastName = m.CastName
			switch w.boss.castKind {
			case bossCastSolarNova:
				telegraphKind = protocol.TelegraphAvoid
				telegraphRadius = float32(m.Radius)
			case bossCastVoidBolt:
				bossFlags |= protocol.BossFlagInterruptible
			case bossCastStack:
				telegraphKind = protocol.TelegraphStack
				telegraphRadius = float32(m.Radius)
			case bossCastTankBuster:
				telegraphKind = protocol.TelegraphTankBuster
				telegraphRadius = float32(m.Radius)
				if tgt, ok := w.players[w.boss.castTargetPeer]; ok {
					w.boss.telegraphX = tgt.x
					w.boss.telegraphZ = tgt.z
				}
			case bossCastShockwave:
				telegraphKind = protocol.TelegraphShockwave
				telegraphRadius = float32(m.Radius)
				telegraphInner = float32(m.InnerRadius)
			}
		}
	}

	adds := dst.Adds[:0]
	addTargets := w.addTargetScratch[:0]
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
			if m.targetPeer != 0 && m.aiState != protocol.MobAIPatrol && m.aiState != protocol.MobAIEvade {
				addTargets = append(addTargets, protocol.AddTarget{EntityID: m.entityID, TargetPeer: uint32(m.targetPeer)})
			}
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
			if a.targetPeer != 0 {
				addTargets = append(addTargets, protocol.AddTarget{EntityID: a.entityID, TargetPeer: uint32(a.targetPeer)})
			}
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
			EntityID:             BossEntityID,
			X:                    w.boss.x,
			Y:                    w.boss.y,
			Z:                    w.boss.z,
			Yaw:                  w.boss.yaw,
			HP:                   int32(math.Round(w.boss.sheet.Value("health"))),
			MaxHP:                int32(math.Round(w.bossScaledMaxHP())),
			TargetPeer:           uint32(w.boss.targetPeer),
			Phase:                w.boss.phase,
			Flags:                bossFlags,
			Element:              w.boss.element,
			CastName:             bossCastName,
			CastProgress:         bossCastProg,
			TelegraphKind:        telegraphKind,
			TelegraphX:           w.boss.telegraphX,
			TelegraphZ:           w.boss.telegraphZ,
			TelegraphRadius:      telegraphRadius,
			TelegraphInnerRadius: telegraphInner,
			TelegraphProgress:    bossCastProg,
			EnrageSec:            w.bossEnrageRemainingSec(),
			Buffs:                w.collectBossBuffs(),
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
		EncounterState: w.publishedEncounterState(),
		EncounterSec:   float32(w.encounterTicks) * invTickRate,
		IsRaid:         enc.IsRaid,
		RaidBossIdx:    uint8(enc.RaidBossIdx),
		KeystoneLevel:  w.keystoneLevel,
		AffixMask:      w.affixMask,
		Boss:           bossSnap,
		Adds:           adds,
		Players:        players,
		Events:         evs,
		Drops:          drops,
		NPCs:           npcs,
		Pets:           pets,
		WorldEvent:     wePtr,
	}
	w.addTargetScratch = addTargets
	if len(addTargets) > 0 {
		dst.Ext = protocol.ExtSet(dst.Ext, protocol.ExtTagAddTargets, protocol.AppendAddTargets(nil, addTargets))
	}
	w.appendTelegraphExt(dst)
	w.appendWorldClockExt(dst)
	w.appendWingStageExt(dst)
	w.appendInputAckExt(dst)
	w.appendEmoteExt(dst)
}

// appendInputAckExt acknowledges, for every human player that has sent input, the newest input sequence this tick applied and the speed it moves at (protocol.ExtTagInputAck), so its client can reconcile its predicted position.
func (w *World) appendInputAckExt(dst *protocol.Snapshot) {
	acks := w.ackScratch[:0]
	for _, p := range w.sortedPlayers {
		if p.isBot || p.ackSeq == 0 {
			continue
		}
		if len(acks) == protocol.MaxInputAcks {
			break
		}
		acks = append(acks, protocol.InputAck{PeerID: uint32(p.peerID), Seq: p.ackSeq, Speed: p.ackSpeed})
	}
	w.ackScratch = acks
	if len(acks) > 0 {
		dst.Ext = protocol.ExtSet(dst.Ext, protocol.ExtTagInputAck, protocol.AppendInputAcks(nil, acks))
	}
}

func (w *World) spawnVanguardAdds() {
	w.adds = nil
	name := "尖塔哨兵"
	kind := uint8(1)
	elem := uint8(protocol.ElementGale)
	lvl := uint8(3)
	baseHP := 125.0
	switch w.encounterIdx {
	case 1:
		name = "寒霜史莱姆"
		kind = 1
		elem = protocol.ElementFrost
		lvl = 5
		baseHP = 155.0
	case 2:
		name = "星界守卫"
		kind = 2
		elem = protocol.ElementStorm
		lvl = 7
		baseHP = 185.0
	case 3:
		name = "深渊外庭卫兵"
		kind = 2
		elem = protocol.ElementEmber
		lvl = 8
		baseHP = 240.0
	case 4:
		name = "霜焰侍从"
		kind = 3
		elem = protocol.ElementFrost
		lvl = 9
		baseHP = 270.0
	case 5:
		name = "蚀星禁卫"
		kind = 3
		elem = protocol.ElementStorm
		lvl = 10
		baseHP = 300.0
	}
	scaledHP := math.Round(baseHP * w.difficultyHPScale())
	if w.affixMask&data.AffixHardened != 0 {
		scaledHP = math.Round(scaledHP * 1.35)
	}
	positions := [2][2]float32{{-5.6, -2.6}, {5.6, -2.6}}
	for i, pos := range positions {
		sh, err := newCombatSheet(scaledHP, 0, 1)
		if err != nil {
			continue
		}
		w.adds = append(w.adds, &addState{
			entityID:      w.allocAddID(),
			paidSlot:      vanguardPaidSlot + uint8(i),
			meleeDamage:   w.addMeleeDamage(),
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
			lootTable:     w.currentEncounter().TrashLootTable,
		})
	}
}

// spawnEncounterAdds adds the phase-2 crystals to the fight. Adds already alive (summoned cores, thralls, orbs) stay in play.
func (w *World) spawnEncounterAdds(enc data.EncounterDef) {
	count := enc.AddCount
	if count <= 0 {
		count = 2
	}
	scaledAddHP := math.Round(enc.AddMaxHP * w.difficultyHPScale())
	if w.affixMask&data.AffixHardened != 0 {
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
		slot := crystalPaidSlot + uint8(min(i, maxCrystalPaidSlots-1))
		w.adds = append(w.adds, &addState{
			entityID:      w.allocAddID(),
			paidSlot:      slot,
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
			lootTable:     enc.TrashLootTable,
		})
	}
}

// allocAddID hands out the next encounter add entity ID. IDs grow monotonically through one fight (resetEncounter rewinds them), so a crystal or summon never reuses the ID of an add the client still tracks; they stay in [AddEntityBase, wildMobEntityBase), and once that range is spent the allocator wraps and skips IDs held by live adds.
func (w *World) allocAddID() uint32 {
	id := w.nextAddID
	for range wildMobEntityBase - AddEntityBase {
		if id < AddEntityBase || id >= wildMobEntityBase {
			id = AddEntityBase
		}
		if w.findAliveAdd(id) == nil {
			break
		}
		id++
	}
	if id < AddEntityBase || id >= wildMobEntityBase {
		id = AddEntityBase
	}
	w.nextAddID = id + 1
	return id
}

// addKillEligible reports whether p earns a dungeon add kill: a human who is alive at the kill and has dealt damage or healing since the encounter last reset.
func addKillEligible(p *playerState) bool {
	if p.isBot || p.profile == nil || p.sheet.Value("health") <= 0 {
		return false
	}
	return int64(p.damageDone)+int64(p.healingDone) > 0
}

// awardDungeonAddKill pays an add kill to every eligible party member. Adds with a paidSlot (vanguard pair, phase crystals) pay once per run, so restarting the encounter cannot respawn them for another payout.
func (w *World) awardDungeonAddKill(a *addState) {
	w.emitKill(a.entityID, 0, a.x, a.z)
	if a.paidSlot > 0 {
		bit := uint64(1) << (a.paidSlot - 1)
		if w.runPaidAdds&bit != 0 {
			return
		}
		w.runPaidAdds |= bit
	}
	xp := a.xp
	if xp <= 0 {
		xp = 30
	}
	gold := max(0, a.gold)
	shards := max(0, a.shards)
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if !addKillEligible(p) {
			continue
		}
		res := p.profile.OnOverworldKill(gold, xp, shards)
		w.applyProfileStats(p, res.LeveledUp)
		w.persistProfile(p)
		notice := fmt.Sprintf("+%dXP", res.XPGained)
		if gold > 0 {
			notice += fmt.Sprintf(" +%dG", gold)
		}
		if res.LeveledUp {
			notice = fmt.Sprintf("升级 Lv.%d! +%dXP", p.profile.Level, res.XPGained)
		}
		notice += w.rollAddLoot(p, a)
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
		if a.meleeDamage > 0 {
			w.stepMeleeAdd(a, peerIDs)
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

// addMeleeDamage is the melee swing of the active encounter's vanguard and summoned adds (encounters.yaml addDamage).
func (w *World) addMeleeDamage() float64 {
	if d := w.bossTuning().AddDamage; d > 0 {
		return d
	}
	return defaultAddMeleeDamage
}

// stepMeleeAdd runs one tick of a melee add: it chases its threat target into melee range and swings at it.
func (w *World) stepMeleeAdd(a *addState, peerIDs []netplay.PeerID) {
	if a.meleeCD > 0 {
		a.meleeCD--
	}
	stop, restore := w.enemyCC(a.sheet, &a.x, &a.z)
	if stop {
		return
	}
	if restore != nil {
		defer restore()
	}
	target := w.addThreatTarget(a, peerIDs)
	a.targetPeer = 0
	if target == nil {
		return
	}
	a.targetPeer = target.peerID
	dx, dz := target.x-a.x, target.z-a.z
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	if dist > addMeleeRange {
		step := addMoveSpeed / float32(max(1, w.tickRate))
		if step > dist-addMeleeRange {
			step = dist - addMeleeRange
		}
		a.x += dx / dist * step
		a.z += dz / dist * step
		a.x, a.z = clampArena(a.x, a.z, w.arenaRadius-1.0)
		return
	}
	if a.meleeCD == 0 {
		w.damagePlayerFrom(target, a.meleeDamage, a.x, a.z, a.name)
		a.meleeCD = w.secToTicks(addMeleeSec)
	}
}

// addThreatTarget returns the alive player melee add a attacks: the tank that taunted it while the fixate lasts, else its top-threat player, else (not engaged yet) the nearest alive player, who goes onto its threat table.
func (w *World) addThreatTarget(a *addState, peerIDs []netplay.PeerID) *playerState {
	if a.fixateTicks > 0 {
		a.fixateTicks--
		if p := w.players[a.fixatePeer]; p != nil && p.sheet.Value("health") > 0 {
			a.aggroPeer = p.peerID
			return p
		}
	}
	best := w.pickThreatTarget(a.threat, a.aggroPeer, a.x, a.z, func(p *playerState) bool { return p.sheet.Value("health") > 0 })
	if best != nil {
		a.aggroPeer = best.peerID
		return best
	}
	bestD := math.MaxFloat64
	for _, id := range peerIDs {
		p := w.players[id]
		if p == nil || p.sheet.Value("health") <= 0 {
			continue
		}
		if d := math.Hypot(float64(p.x-a.x), float64(p.z-a.z)); d < bestD {
			best, bestD = p, d
		}
	}
	if best != nil {
		w.addAddThreat(a, best, 1)
		a.aggroPeer = best.peerID
	}
	return best
}

// addAddThreat credits p with threat on melee add a, scaled by p's class threat multiplier like boss threat.
func (w *World) addAddThreat(a *addState, p *playerState, amount float64) {
	if a == nil || p == nil || a.meleeDamage <= 0 || amount <= 0 {
		return
	}
	if a.threat == nil {
		a.threat = make(map[netplay.PeerID]float64)
	}
	a.threat[p.peerID] += amount * p.classDef.ThreatMultiplier
}

// addHealThreat spreads a heal's threat to every melee add already engaged in the fight, so healers draw adds the tank lets loose.
func (w *World) addHealThreat(healer *playerState, amount float64) {
	if w.zone != protocol.ZoneDungeon {
		return
	}
	for _, a := range w.adds {
		if len(a.threat) > 0 && a.sheet.Value("health") > 0 {
			w.addAddThreat(a, healer, amount)
		}
	}
}

// addBySheet returns the live add whose stat sheet is sheet, or nil.
func (w *World) addBySheet(sheet *stats.Sheet) *addState {
	if sheet == nil {
		return nil
	}
	for _, a := range w.adds {
		if a.sheet == sheet && a.sheet.Value("health") > 0 {
			return a
		}
	}
	return nil
}

// onAddTaunt fixates melee add a on tank and puts the tank on top of its threat table, mirroring onWildMobTaunt.
func (w *World) onAddTaunt(a *addState, tank *playerState) {
	if a.threat == nil {
		a.threat = make(map[netplay.PeerID]float64)
	}
	top := 0.0
	for _, v := range a.threat {
		top = max(top, v)
	}
	a.threat[tank.peerID] = top + addTauntThreat
	a.fixatePeer = tank.peerID
	a.fixateTicks = w.secToTicks(tauntFixateSec)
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

// Tab targeting picks hostiles inside a cone in front of the camera: tabTargetHalfAngle on each side of the camera's forward vector, up to tabTargetRange metres away in the open world.
const (
	tabTargetHalfAngle = 60 * math.Pi / 180
	tabTargetRange     = 40
)

// tabCandidate is one living hostile Tab can select.
type tabCandidate struct {
	id   uint32
	x, z float32
	dist float64 // filled by tabTargetOrder
}

// tabTargetOrder lists the hostiles Tab cycles through for a player at (px, pz) whose camera has yaw camYaw (forward is (-sin camYaw, -cos camYaw), matching the client's camera): the ones inside the front cone nearest first, or every candidate nearest first when none is in front. Ties break on the entity ID so the order is deterministic.
func tabTargetOrder(px, pz, camYaw float32, cands []tabCandidate) []uint32 {
	fx, fz := -math.Sin(float64(camYaw)), -math.Cos(float64(camYaw))
	cosHalf := math.Cos(tabTargetHalfAngle)
	var front, all []tabCandidate
	for _, c := range cands {
		dx, dz := float64(c.x-px), float64(c.z-pz)
		c.dist = math.Hypot(dx, dz)
		all = append(all, c)
		// A hostile on top of the player counts as in front.
		if c.dist < 0.5 || (dx*fx+dz*fz)/c.dist >= cosHalf {
			front = append(front, c)
		}
	}
	pick := front
	if len(pick) == 0 {
		pick = all
	}
	slices.SortFunc(pick, func(a, b tabCandidate) int {
		if c := cmp.Compare(a.dist, b.dist); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	out := make([]uint32, len(pick))
	for i, c := range pick {
		out[i] = c.id
	}
	return out
}

// nextEnemyTarget is Tab: it moves p's target to the next hostile in tabTargetOrder after the current one, or to the first when the current one is not in that list. Open-world candidates are living wild mobs within tabTargetRange (the nearest living mob anywhere when none is that close); in a dungeon they are the boss and its living adds.
func (w *World) nextEnemyTarget(p *playerState, camYaw float32) uint32 {
	var cands []tabCandidate
	if w.zone == protocol.ZoneHub {
		for _, m := range w.wildMobs {
			if m.respawnTicks == 0 && m.sheet.Value("health") > 0 && math.Hypot(float64(m.x-p.x), float64(m.z-p.z)) <= tabTargetRange {
				cands = append(cands, tabCandidate{id: m.entityID, x: m.x, z: m.z})
			}
		}
		if len(cands) == 0 {
			if near := w.nearestAliveWildMob(p.x, p.z, 4*float64(world.OverworldHalfExtent)); near != nil {
				return near.entityID
			}
			return 0
		}
	} else {
		cands = append(cands, tabCandidate{id: BossEntityID, x: w.boss.x, z: w.boss.z})
		for _, a := range w.adds {
			if a.sheet.Value("health") > 0 {
				cands = append(cands, tabCandidate{id: a.entityID, x: a.x, z: a.z})
			}
		}
	}
	order := tabTargetOrder(p.x, p.z, camYaw, cands)
	for i, id := range order {
		if id == p.targetID {
			return order[(i+1)%len(order)]
		}
	}
	return order[0]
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
