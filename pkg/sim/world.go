// Package sim implements the pure-Go authoritative dungeon simulation shared by
// the dedicated server and the client's embedded loopback host. It has zero NSGo
// UI/GPU dependencies so it runs identically on headless servers and in tests.
package sim

import (
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/ability"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/stats"
)

const (
	// DefaultTickRate is the fixed authoritative simulation rate in Hz.
	DefaultTickRate = 30
	// DefaultArenaRadius is the circular dungeon encounter boundary in meters.
	DefaultArenaRadius float32 = 18.0
	// BossEntityID is the stable entity identifier for the encounter boss.
	BossEntityID uint32 = 1

	bossMaxHP            = 1200
	bossMoveSpeed        = 4.2
	bossMeleeRange       = 2.8
	bossMeleeCooldownSec = 2.0
	bossNovaIntervalSec  = 7.0
	bossNovaCastSec      = 2.2
	bossNovaRadius       = 4.5
	bossResetDelaySec    = 4.0
	playerRespawnSec     = 5.0
	castRange            = 16.0
	manaRegenPerSec      = 6.0
)

type playerState struct {
	peerID        netplay.PeerID
	name          string
	classIdx      uint8
	classDef      data.ClassDef
	x, y, z       float32
	yaw           float32
	targetID      uint32
	sheet         *stats.Sheet
	caster        *ability.Caster
	threat        int32
	respawnTicks  int
	pendingInput  protocol.Input
	hasInput      bool
	manaFrac      float64
	lastCastSlot  uint8
	abilityCost   [protocol.AbilitySlots]float64
	abilityThreat [protocol.AbilitySlots]int32
}

type bossState struct {
	x, y, z         float32
	yaw             float32
	sheet           *stats.Sheet
	targetPeer      netplay.PeerID
	meleeCooldown   int
	novaCooldown    int
	novaCastTicks   int
	novaCastTotal   int
	telegraphX      float32
	telegraphZ      float32
	resetDelayTicks int
}

// World is one authoritative dungeon encounter instance stepped at a fixed rate.
type World struct {
	roomID      uint64
	tickRate    int
	arenaRadius float32
	tick        uint64
	bundle      *data.Bundle

	boss    bossState
	players map[netplay.PeerID]*playerState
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
		roomID:      roomID,
		tickRate:    tickRate,
		arenaRadius: DefaultArenaRadius,
		bundle:      bundle,
		players:     make(map[netplay.PeerID]*playerState),
	}
	if err := w.resetBoss(); err != nil {
		return nil, err
	}
	return w, nil
}

// TickRate returns the fixed simulation rate in Hz.
func (w *World) TickRate() int { return w.tickRate }

// ArenaRadius returns the circular arena radius in meters.
func (w *World) ArenaRadius() float32 { return w.arenaRadius }

// Tick returns the total number of fixed steps advanced.
func (w *World) Tick() uint64 { return w.tick }

// PlayerCount returns the number of currently seated players.
func (w *World) PlayerCount() int { return len(w.players) }

func newCombatSheet(maxHP, maxMana, moveSpeed float64) (*stats.Sheet, error) {
	return stats.NewSheet(
		stats.Def{Name: "health", Base: maxHP, Min: stats.Float(0), Max: stats.Float(maxHP)},
		stats.Def{Name: "mana", Base: maxMana, Min: stats.Float(0), Max: stats.Float(maxMana)},
		stats.Def{Name: "move_speed", Base: moveSpeed, Min: stats.Float(1), Max: stats.Float(20)},
		stats.Def{Name: "damage_taken", Base: 1.0, Min: stats.Float(0.25), Max: stats.Float(3.0)},
	)
}

func (w *World) resetBoss() error {
	sheet, err := newCombatSheet(bossMaxHP, 0, bossMoveSpeed)
	if err != nil {
		return fmt.Errorf("sim: boss sheet: %w", err)
	}
	w.boss = bossState{
		x:             0,
		y:             0,
		z:             -6,
		yaw:           0,
		sheet:         sheet,
		meleeCooldown: w.secToTicks(1.5),
		novaCooldown:  w.secToTicks(bossNovaIntervalSec),
	}
	for _, p := range w.players {
		p.threat = 0
	}
	return nil
}

// AddPlayer spawns or updates a player entity in the encounter.
func (w *World) AddPlayer(peer netplay.PeerID, name string, classIdx uint8) error {
	if existing, ok := w.players[peer]; ok {
		if name != "" {
			existing.name = name
		}
		return nil
	}
	classDef := w.bundle.ClassByIndex(classIdx)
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

	// Place arriving players on a south arc facing the boss.
	angle := float64(len(w.players))*0.65 - 0.35
	spawnR := float64(8.0)
	p := &playerState{
		peerID:        peer,
		name:          name,
		classIdx:      classIdx % uint8(len(w.bundle.Classes.Classes)),
		classDef:      classDef,
		x:             float32(math.Sin(angle) * spawnR),
		y:             0,
		z:             float32(math.Cos(angle) * spawnR),
		yaw:           math.Pi,
		targetID:      BossEntityID,
		sheet:         sheet,
		caster:        caster,
		abilityCost:   [protocol.AbilitySlots]float64{10, 12, 8, 15},
		abilityThreat: [protocol.AbilitySlots]int32{45, 55, 180, 30},
	}

	caster.OnEvent = func(ev ability.Event) {
		if ev.Kind == ability.EventActivated {
			w.onAbilityComplete(p, ev.Ability)
		}
	}

	w.players[peer] = p
	return nil
}

// RemovePlayer removes a disconnected peer from the encounter.
func (w *World) RemovePlayer(peer netplay.PeerID) {
	delete(w.players, peer)
	if w.boss.targetPeer == peer {
		w.boss.targetPeer = 0
	}
}

// ApplyInput queues the latest client input for peer, consumed on the next Step.
func (w *World) ApplyInput(peer netplay.PeerID, in protocol.Input) {
	p, ok := w.players[peer]
	if !ok {
		return
	}
	if p.hasInput {
		// Preserve edge-triggered actions if multiple packets arrive within one tick.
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
	dt := float32(1.0 / float64(w.tickRate))

	peerIDs := w.sortedPeerIDs()
	for _, id := range peerIDs {
		w.stepPlayer(w.players[id], dt)
	}
	w.stepBoss(peerIDs, dt)
}

func (w *World) stepPlayer(p *playerState, dt float32) {
	p.sheet.Step()

	// Handle downed respawn timer.
	if p.sheet.Value("health") <= 0 {
		p.caster.Cancel()
		if p.respawnTicks == 0 {
			p.respawnTicks = w.secToTicks(playerRespawnSec)
		} else {
			p.respawnTicks--
			if p.respawnTicks == 0 {
				_ = p.sheet.SetBase("health", p.classDef.MaxHealth)
				_ = p.sheet.SetBase("mana", p.classDef.MaxMana)
				p.x, p.z = 0, 9
				p.threat = 0
			}
		}
		p.hasInput = false
		return
	}

	// Passive mana regeneration.
	curMana := p.sheet.Value("mana")
	if curMana < p.classDef.MaxMana {
		p.manaFrac += manaRegenPerSec * float64(dt)
		if p.manaFrac >= 1 {
			gain := math.Floor(p.manaFrac)
			p.manaFrac -= gain
			_ = p.sheet.SetBase("mana", math.Min(p.classDef.MaxMana, curMana+gain))
		}
	}

	var in protocol.Input
	if p.hasInput {
		in = p.pendingInput
		p.hasInput = false
	}

	if in.Flags&protocol.InputFlagTabTarget != 0 {
		p.targetID = BossEntityID
	} else if in.TargetID != 0 {
		p.targetID = in.TargetID
	}

	// Planar movement within arena radius.
	mx, mz := in.MoveX, in.MoveZ
	mag := float32(math.Hypot(float64(mx), float64(mz)))
	if mag > 0.05 {
		if mag > 1 {
			mx /= mag
			mz /= mag
		}
		speed := float32(p.sheet.Value("move_speed"))
		p.x += mx * speed * dt
		p.z += mz * speed * dt
		p.yaw = float32(math.Atan2(float64(mx), float64(mz)))
		p.x, p.z = clampArena(p.x, p.z, w.arenaRadius-0.8)

		// Moving interrupts an active spell cast (classic MMO cast cadence).
		if _, phase, _, active := p.caster.Active(); active && phase == ability.PhaseCasting {
			p.caster.Cancel()
		}
	} else if in.Yaw != 0 {
		p.yaw = in.Yaw
	}

	if in.CastSlot >= 1 && in.CastSlot <= protocol.AbilitySlots {
		w.tryCastSlot(p, in.CastSlot)
	}

	p.caster.Update(nil)
}

func (w *World) tryCastSlot(p *playerState, slot uint8) {
	idx := int(slot - 1)
	if idx < 0 || idx >= len(p.classDef.Abilities) {
		return
	}
	abilityID := p.classDef.Abilities[idx]
	cost := p.abilityCost[idx]
	if p.sheet.Value("mana") < cost {
		return
	}

	var targetSheet *stats.Sheet
	switch abilityID {
	case "aegis-ward", "radiant-mend":
		targetSheet = p.sheet
	default:
		if w.boss.sheet.Value("health") <= 0 {
			return
		}
		dist := math.Hypot(float64(w.boss.x-p.x), float64(w.boss.z-p.z))
		if dist > castRange {
			return
		}
		targetSheet = w.boss.sheet
		p.yaw = float32(math.Atan2(float64(w.boss.x-p.x), float64(w.boss.z-p.z)))
	}

	if reason := p.caster.TryActivateOn(abilityID, targetSheet); reason == ability.ReasonOK {
		p.lastCastSlot = slot
	}
}

func (w *World) onAbilityComplete(p *playerState, abilityID string) {
	idx := slices.Index(p.classDef.Abilities, abilityID)
	if idx < 0 || idx >= protocol.AbilitySlots {
		return
	}
	cost := p.abilityCost[idx]
	_ = p.sheet.SetBase("mana", math.Max(0, p.sheet.Value("mana")-cost))

	baseThreat := float64(p.abilityThreat[idx]) * p.classDef.ThreatMultiplier
	p.threat += int32(math.Round(baseThreat))
}

func (w *World) stepBoss(peerIDs []netplay.PeerID, dt float32) {
	w.boss.sheet.Step()

	if w.boss.sheet.Value("health") <= 0 {
		w.boss.novaCastTicks = 0
		w.boss.novaCastTotal = 0
		if w.boss.resetDelayTicks == 0 {
			w.boss.resetDelayTicks = w.secToTicks(bossResetDelaySec)
		} else {
			w.boss.resetDelayTicks--
			if w.boss.resetDelayTicks == 0 {
				_ = w.resetBoss()
			}
		}
		return
	}

	target := w.pickBossTarget(peerIDs)
	if target == nil {
		w.boss.targetPeer = 0
		w.boss.novaCastTicks = 0
		w.boss.novaCastTotal = 0
		return
	}
	w.boss.targetPeer = target.peerID

	// Active Solar Nova telegraph cast.
	if w.boss.novaCastTotal > 0 {
		w.boss.novaCastTicks++
		if w.boss.novaCastTicks >= w.boss.novaCastTotal {
			w.resolveBossNova(peerIDs)
			w.boss.novaCastTicks = 0
			w.boss.novaCastTotal = 0
			w.boss.novaCooldown = w.secToTicks(bossNovaIntervalSec)
		}
		return
	}

	if w.boss.novaCooldown > 0 {
		w.boss.novaCooldown--
	}
	if w.boss.meleeCooldown > 0 {
		w.boss.meleeCooldown--
	}

	// Start Solar Nova telegraph at current threat target's position.
	if w.boss.novaCooldown == 0 {
		w.boss.telegraphX = target.x
		w.boss.telegraphZ = target.z
		w.boss.novaCastTotal = w.secToTicks(bossNovaCastSec)
		w.boss.novaCastTicks = 0
		w.boss.yaw = float32(math.Atan2(float64(target.x-w.boss.x), float64(target.z-w.boss.z)))
		return
	}

	// Chase highest-threat target and melee strike in range.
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
		w.damagePlayer(target, 24)
		w.boss.meleeCooldown = w.secToTicks(bossMeleeCooldownSec)
	}
}

func (w *World) resolveBossNova(peerIDs []netplay.PeerID) {
	for _, id := range peerIDs {
		p := w.players[id]
		if p.sheet.Value("health") <= 0 {
			continue
		}
		dist := math.Hypot(float64(p.x-w.boss.telegraphX), float64(p.z-w.boss.telegraphZ))
		if dist <= bossNovaRadius {
			w.damagePlayer(p, 55)
		}
	}
}

func (w *World) damagePlayer(p *playerState, raw float64) {
	mult := p.sheet.Value("damage_taken")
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

// Snapshot builds a wire-ready authoritative snapshot of the current tick.
func (w *World) Snapshot() protocol.Snapshot {
	peerIDs := w.sortedPeerIDs()
	players := make([]protocol.PlayerSnapshot, 0, len(peerIDs))
	for _, id := range peerIDs {
		p := w.players[id]
		var castingSlot uint8
		var castProgress float32
		if activeID, phase, elapsed, ok := p.caster.Active(); ok && phase == ability.PhaseCasting {
			if idx := slices.Index(p.classDef.Abilities, activeID); idx >= 0 {
				castingSlot = uint8(idx + 1)
				if st, ok := p.caster.Status(activeID); ok && st.PhaseTotal > 0 {
					castProgress = float32(elapsed) / float32(st.PhaseTotal)
				}
			}
		}
		var cds [protocol.AbilitySlots]float32
		for i, abID := range p.classDef.Abilities {
			if i >= protocol.AbilitySlots {
				break
			}
			if st, ok := p.caster.Status(abID); ok && st.Cooldown > 0 {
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
		players = append(players, protocol.PlayerSnapshot{
			PeerID:       p.peerID,
			Name:         p.name,
			Class:        p.classIdx,
			X:            p.x,
			Y:            p.y,
			Z:            p.z,
			Yaw:          p.yaw,
			HP:           int32(math.Round(p.sheet.Value("health"))),
			MaxHP:        int32(math.Round(p.classDef.MaxHealth)),
			Mana:         int32(math.Round(p.sheet.Value("mana"))),
			MaxMana:      int32(math.Round(p.classDef.MaxMana)),
			TargetID:     p.targetID,
			CastingSlot:  castingSlot,
			CastProgress: castProgress,
			Cooldowns:    cds,
			Threat:       p.threat,
			Flags:        flags,
		})
	}

	var bossCastName string
	var bossCastProg float32
	var telegraphRadius float32
	if w.boss.novaCastTotal > 0 {
		bossCastName = "Solar Nova"
		bossCastProg = float32(w.boss.novaCastTicks) / float32(w.boss.novaCastTotal)
		telegraphRadius = bossNovaRadius
	}

	return protocol.Snapshot{
		RoomID: w.roomID,
		Tick:   w.tick,
		Boss: protocol.BossSnapshot{
			EntityID:          BossEntityID,
			X:                 w.boss.x,
			Y:                 w.boss.y,
			Z:                 w.boss.z,
			Yaw:               w.boss.yaw,
			HP:                int32(math.Round(w.boss.sheet.Value("health"))),
			MaxHP:             bossMaxHP,
			TargetPeer:        uint32(w.boss.targetPeer),
			CastName:          bossCastName,
			CastProgress:      bossCastProg,
			TelegraphX:        w.boss.telegraphX,
			TelegraphZ:        w.boss.telegraphZ,
			TelegraphRadius:   telegraphRadius,
			TelegraphProgress: bossCastProg,
		},
		Players: players,
	}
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
