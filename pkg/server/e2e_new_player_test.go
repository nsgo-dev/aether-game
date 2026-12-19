//go:build !js

package server_test

import (
	"context"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const (
	// e2eSimSpeed steps the rooms 20x faster than real time; every rule still runs per 1/30 s game tick.
	e2eSimSpeed = 20
	// e2ePace is the client's frame interval.
	e2ePace     = 3 * time.Millisecond
	e2eSecret   = "e2e-new-player-secret"
	e2eAccount  = "first-light"
	e2ePassword = "wayfarer-pass1"
	e2eHero     = "Lumen"
	e2eClass    = 2 // Arcanist
	e2eBudget   = 60 * time.Second
)

// e2eRealm is one running game server plus its auth service on a SQLite store, as cmd/server wires them.
type e2eRealm struct {
	store *progression.SQLStore
	lb    *server.LoopbackTransport
	api   *auth.Client
	stop  func()
}

func startE2ERealm(t *testing.T, path string) *e2eRealm {
	t.Helper()
	store, err := progression.OpenSQLiteStore(path)
	if err != nil {
		t.Fatalf("OpenSQLiteStore: %v", err)
	}
	svc := &auth.Service{Secret: e2eSecret, Accounts: store, Profiles: store, BcryptCost: bcrypt.MinCost}
	httpSrv := httptest.NewServer(svc.Handler())
	lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
	// The rooms run e2eSimSpeed times faster than real time, so the client sends inputs faster than a 60 fps game client would; scale the default per-peer packet budget the same way.
	guard := server.DefaultGuard()
	guard.Limits.PacketsPerSecond *= e2eSimSpeed
	guard.Limits.BytesPerSecond *= e2eSimSpeed
	srv := server.New(lb, server.Config{
		Guard:             guard,
		TickRate:          sim.DefaultTickRate,
		SimSpeed:          e2eSimSpeed,
		HostStep:          2 * time.Millisecond,
		StartInHub:        true,
		FillBots:          true,
		Store:             store,
		RequireAuth:       true,
		AuthVerify:        auth.JoinVerifier(e2eSecret, store, time.Now),
		AuthPrecheck:      auth.JoinTokenPrecheck(e2eSecret, time.Now),
		AccountCharacters: auth.AccountCharacters(store),
		Logf:              t.Logf,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	stopped := false
	r := &e2eRealm{store: store, lb: lb, api: auth.NewClient(httpSrv.URL)}
	r.stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		<-done
		httpSrv.Close()
		_ = store.Close()
	}
	t.Cleanup(r.stop)
	return r
}

// e2ePlayer drives one client session with only protocol inputs and commands, the way the game client does.
type e2ePlayer struct {
	t     *testing.T
	sess  *client.Session
	until time.Time
	cast  int
	yaw   float32
}

func (p *e2ePlayer) pump(in protocol.Input) {
	p.t.Helper()
	if time.Now().After(p.until) {
		p.t.Fatalf("e2e run past its %v budget: %s", e2eBudget, p.state())
	}
	if err := p.sess.Step(in); err != nil {
		var chat []string
		for _, m := range p.sess.ChatLog() {
			chat = append(chat, m.Text)
		}
		rej, _ := p.sess.JoinRejected()
		p.t.Fatalf("Step: %v: %s reject=%+v chat=%q", err, p.state(), rej, chat)
	}
	time.Sleep(e2ePace)
}

func (p *e2ePlayer) command(kind, arg uint8, ref uint16) {
	p.t.Helper()
	if err := p.sess.SendCommand(protocol.Command{Kind: kind, Arg: arg, Ref: ref}); err != nil {
		p.t.Fatalf("SendCommand(%d, %d): %v", kind, arg, err)
	}
}

// waitFor pumps idle frames until cond holds, failing with what after limit of wall time.
func (p *e2ePlayer) waitFor(what string, limit time.Duration, cond func() bool) {
	p.t.Helper()
	deadline := time.Now().Add(limit)
	for !cond() {
		if time.Now().After(deadline) {
			p.t.Fatalf("timed out waiting for %s: %s", what, p.state())
		}
		p.pump(protocol.Input{})
	}
}

// drive sends the input next returns every frame until next reports done, failing with what after limit of wall time.
func (p *e2ePlayer) drive(what string, limit time.Duration, next func() (protocol.Input, bool)) {
	p.t.Helper()
	deadline := time.Now().Add(limit)
	for {
		in, done := next()
		if done {
			return
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("timed out waiting for %s: %s", what, p.state())
		}
		p.pump(in)
	}
}

func (p *e2ePlayer) snapshot() (protocol.Snapshot, protocol.PlayerSnapshot, bool) {
	snap, ok := p.sess.Snapshot()
	if !ok || snap.RoomID != p.sess.RoomID() {
		return snap, protocol.PlayerSnapshot{}, false
	}
	if _, moving := p.sess.Transferring(); moving {
		return snap, protocol.PlayerSnapshot{}, false
	}
	me := p.sess.PeerID()
	for _, pl := range snap.Players {
		if pl.PeerID == me {
			return snap, pl, true
		}
	}
	return snap, protocol.PlayerSnapshot{}, false
}

func (p *e2ePlayer) profile() protocol.ProfileUpdate {
	prof, _ := p.sess.Profile()
	return prof
}

func (p *e2ePlayer) inZone(zone uint8) bool {
	snap, _, ok := p.snapshot()
	return ok && snap.Zone == zone
}

func (p *e2ePlayer) tutorial() protocol.TutorialView {
	payload, ok := protocol.ExtGet(p.profile().Ext, protocol.ExtTagTutorial)
	if !ok {
		return protocol.TutorialView{}
	}
	v, _ := protocol.DecodeTutorial(payload)
	return v
}

func (p *e2ePlayer) questState(id string) uint8 {
	for _, q := range p.profile().Quests {
		if q.ID == id {
			return q.State
		}
	}
	return protocol.QuestStateAvailable
}

func (p *e2ePlayer) state() string {
	snap, me, ok := p.snapshot()
	prof := p.profile()
	return fmt.Sprintf("seated=%v zone=%d pos=(%.1f,%.1f) hp=%d/%d level=%d xp=%d gold=%d encounter=%d tutorial=%+v notice=%q", ok, snap.Zone, me.X, me.Z, me.HP, me.MaxHP, prof.Level, prof.XP, prof.Gold, snap.EncounterState, p.tutorial(), prof.LastNotice)
}

// moveTo walks toward (x, z) until within reach meters.
func (p *e2ePlayer) moveTo(what string, x, z, reach float32) {
	p.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, me, ok := p.snapshot()
		if ok {
			dx, dz := x-me.X, z-me.Z
			d := float32(math.Hypot(float64(dx), float64(dz)))
			if d <= reach {
				return
			}
			p.pump(protocol.Input{MoveX: dx / d, MoveZ: dz / d})
		} else {
			p.pump(protocol.Input{})
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("could not walk to %s (%.1f, %.1f): %s", what, x, z, p.state())
		}
	}
}

// moveToNPC walks next to the town NPC whose dialogue node is node, at its live replicated position.
func (p *e2ePlayer) moveToNPC(node string) {
	p.t.Helper()
	idx := world.NPCIndexByYarnNode(node)
	if idx < 0 {
		p.t.Fatalf("no town NPC %q", node)
	}
	def := world.TownNPCs[idx]
	x, z := def.X, def.Z
	if snap, _, ok := p.snapshot(); ok {
		for _, n := range snap.NPCs {
			if int(n.NPCIdx) == idx {
				x, z = n.X, n.Z
			}
		}
	}
	p.moveTo(node, x, z, world.NPCInteractRadius-2.5)
}

// attackInput moves within spell range (<= 12 m) and then stands still to cast so movement never cancels Arcane Bolt's cast time or kites melee mobs into walls or neighboring camps.
func (p *e2ePlayer) attackInput(me protocol.PlayerSnapshot, target uint32, tx, tz float32) protocol.Input {
	in := protocol.Input{TargetID: target}
	dx, dz := tx-me.X, tz-me.Z
	d := float32(math.Hypot(float64(dx), float64(dz)))
	if d > 12 {
		in.MoveX, in.MoveZ = dx/d, dz/d
		return in
	}
	p.cast++
	in.CastSlot = uint8(1 + p.cast%2)
	return in
}

func questIndex(t *testing.T, b *data.Bundle, id string) int {
	t.Helper()
	for i, q := range b.Quests.Quests {
		if q.ID == id {
			return i
		}
	}
	t.Fatalf("no quest %q", id)
	return -1
}

func joinRealm(t *testing.T, r *e2eRealm, token string, until time.Time) *e2ePlayer {
	t.Helper()
	sess := client.NewSession(r.lb.Dial(), r.lb.LocalID(), client.Options{Name: e2eHero, Class: e2eClass, AuthToken: token})
	t.Cleanup(func() { _ = sess.Close() })
	p := &e2ePlayer{t: t, sess: sess, until: until}
	p.waitFor("the hub welcome and first profile", 10*time.Second, func() bool {
		if rej, ok := sess.JoinRejected(); ok {
			t.Fatalf("join rejected: %+v", rej)
		}
		_, hasProfile := sess.Profile()
		return p.inZone(protocol.ZoneHub) && hasProfile
	})
	return p
}

// TestE2ENewPlayerToFirstDungeonClear plays a brand-new account through the real auth service, server, simulation and client session: register, create a character, finish the tutorial, accept and turn in quests at their NPCs, clear a Normal 5-player dungeon with AI companions, and relog on a fresh server over the same SQL store to find everything saved. It uses only the client protocol: no admin commands, no test hooks, no direct profile edits.
func TestE2ENewPlayerToFirstDungeonClear(t *testing.T) {
	playFirstDungeonClear(t, filepath.Join(t.TempDir(), "realm.db"), nil)
}

func TestDungeonClearSurvivesProcessExit(t *testing.T) {
	const dbEnv = "AETHER_TEST_EXIT_ON_CLEAR_DB"
	const exitAfterClear = 23
	if path := os.Getenv(dbEnv); path != "" {
		playFirstDungeonClear(t, path, func(p protocol.ProfileUpdate) {
			// Bypass normal disconnect, server shutdown and all deferred database flushes.
			if _, err := os.Stdout.Write(protocol.EncodeProfile(p)); err != nil {
				t.Fatal(err)
			}
			os.Exit(exitAfterClear)
		})
		t.Fatal("no settlement received")
	}
	path := filepath.Join(t.TempDir(), "realm.db")
	ctx, cancel := context.WithTimeout(context.Background(), e2eBudget+10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDungeonClearSurvivesProcessExit$")
	cmd.Env = append(os.Environ(), dbEnv+"="+path)
	out, err := cmd.Output()
	if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != exitAfterClear {
		t.Fatalf("clear subprocess: %v (%s)", err, out)
	}
	want, err := protocol.DecodeProfile(out)
	if err != nil {
		t.Fatal(err)
	}
	realm := startE2ERealm(t, path)
	login, err := realm.api.Login(ctx, e2eAccount, e2ePassword)
	if err != nil || len(login.Characters) != 1 {
		t.Fatalf("relogin after process exit: %v, characters %d", err, len(login.Characters))
	}
	again := joinRealm(t, realm, login.Characters[0].JoinToken, time.Now().Add(10*time.Second))
	got := again.profile()
	if got.Level != want.Level || got.XP != want.XP || got.Gold != want.Gold || got.Clears != want.Clears || got.WingClears != want.WingClears {
		t.Fatalf("recovered level/XP/gold/clears %d/%d/%d/%d, acknowledged %d/%d/%d/%d", got.Level, got.XP, got.Gold, got.Clears, want.Level, want.XP, want.Gold, want.Clears)
	}
	if !slices.Equal(got.Bag, want.Bag) || got.Equipped != want.Equipped {
		t.Fatalf("inventory after process exit: got %v %v, acknowledged %v %v", got.Bag, got.Equipped, want.Bag, want.Equipped)
	}
	if again.questState("daily-dungeon-run") != protocol.QuestStateReadyClaim {
		t.Fatal("lost daily dungeon credit after process exit")
	}
}

func playFirstDungeonClear(t *testing.T, dbPath string, onClear func(protocol.ProfileUpdate)) {
	start := time.Now()
	until := start.Add(e2eBudget)
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	realm := startE2ERealm(t, dbPath)
	ctx := context.Background()

	// Register and create a character.
	login, err := realm.api.Register(ctx, e2eAccount, e2ePassword)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	char, err := realm.api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: e2eHero, Class: e2eClass})
	if err != nil {
		t.Fatalf("CreateCharacter: %v", err)
	}
	if char.JoinToken == "" {
		t.Fatal("CreateCharacter returned no join token")
	}
	p := joinRealm(t, realm, char.JoinToken, until)
	if v := p.tutorial(); !v.Active() || v.Step != protocol.TutorialStepMove {
		t.Fatalf("a new character must start the tutorial at the move step, got %+v", v)
	}
	startLevel, startGold := p.profile().Level, p.profile().Gold

	// Tutorial 1-2: walk and turn the camera.
	for p.tutorial().Step == protocol.TutorialStepMove {
		p.pump(protocol.Input{MoveX: 1})
	}
	for p.tutorial().Step == protocol.TutorialStepCamera {
		p.yaw += 0.1
		p.pump(protocol.Input{Yaw: p.yaw})
	}

	// Tutorial 3-5: fight the level-1 wind slime east of town, then loot what it drops.
	var slime world.MonsterCampDef
	for _, c := range world.MonsterCamps {
		if c.ID == "mob-slime-e1" {
			slime = c
		}
	}
	if slime.ID == "" {
		t.Fatal("no mob-slime-e1 camp")
	}
	p.moveTo("the wind slime camp", slime.X, slime.Z, 12)
	resting := false
	sawLootStep := false
	var lastPickup time.Time
	var lastRelease time.Time
	// One loop fights slimes until the tutorial reaches the loot step, then walks to the nearest drop by the camp and picks it up. The server guarantees every kill credited at the loot step leaves a drop, so if a drop expires or the hero dies on the way, the next kill brings a new one.
	p.drive("a slime kill with picked-up ground loot", 35*time.Second, func() (protocol.Input, bool) {
		step := p.tutorial().Step
		if step > protocol.TutorialStepLoot {
			return protocol.Input{}, true
		}
		snap, me, ok := p.snapshot()
		if !ok {
			return protocol.Input{}, false
		}
		if me.HP <= 0 {
			// Release immediately rather than waiting out the 60 s auto-release timer.
			if time.Since(lastRelease) > 250*time.Millisecond {
				lastRelease = time.Now()
				if err := p.sess.SendCommand(protocol.Command{Kind: protocol.CmdCombatAction, Arg: protocol.CombatActRelease}); err != nil {
					t.Fatalf("SendCommand(release): %v", err)
				}
			}
			return protocol.Input{}, false
		}
		if step == protocol.TutorialStepLoot {
			sawLootStep = true
			var drop *protocol.LootDropSnapshot
			bestD := math.MaxFloat64
			for i := range snap.Drops {
				d := &snap.Drops[i]
				if math.Hypot(float64(d.X-slime.X), float64(d.Z-slime.Z)) > 25 {
					continue
				}
				if dist := math.Hypot(float64(d.X-me.X), float64(d.Z-me.Z)); dist < bestD {
					drop, bestD = d, dist
				}
			}
			if drop != nil {
				if bestD > 4.0 {
					return protocol.Input{MoveX: (drop.X - me.X) / float32(bestD), MoveZ: (drop.Z - me.Z) / float32(bestD)}, false
				}
				if time.Since(lastPickup) > 250*time.Millisecond {
					lastPickup = time.Now()
					if err := p.sess.SendCommand(protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255}); err != nil {
						t.Fatalf("SendCommand(pickup): %v", err)
					}
				}
				return protocol.Input{}, false
			}
		}
		// Low on health: fall back into the town safe plaza and regenerate before the next pull.
		if me.HP*2 < me.MaxHP {
			resting = true
		}
		if resting {
			if me.HP*10 >= me.MaxHP*9 {
				resting = false
			} else {
				if r := world.TownSafeRadius - 3; me.X*me.X+me.Z*me.Z > r*r {
					d := float32(math.Hypot(float64(me.X), float64(me.Z)))
					return protocol.Input{MoveX: -me.X / d, MoveZ: -me.Z / d}, false
				}
				return protocol.Input{}, false
			}
		}
		// Only the low-level slimes of this camp, never the casters and stalkers around it.
		var target *protocol.AddSnapshot
		bestD := math.MaxFloat64
		for i := range snap.Adds {
			a := &snap.Adds[i]
			if a.HP <= 0 || a.Kind != slime.Kind || a.Level > slime.MaxLevel || math.Hypot(float64(a.X-slime.X), float64(a.Z-slime.Z)) > 14 {
				continue
			}
			if d := math.Hypot(float64(a.X-me.X), float64(a.Z-me.Z)); d < bestD {
				target, bestD = a, d
			}
		}
		if target == nil {
			dx, dz := slime.X-me.X, slime.Z-me.Z
			d := float32(math.Hypot(float64(dx), float64(dz)))
			if d > 6 {
				return protocol.Input{MoveX: dx / d, MoveZ: dz / d}, false
			}
			return protocol.Input{}, false
		}
		if r := world.TownSafeRadius + 1.5; me.X*me.X+me.Z*me.Z < r*r {
			// No combat inside the Sanctuary Town safe plaza: step out toward the camp center first.
			dx, dz := slime.X-me.X, slime.Z-me.Z
			d := float32(math.Hypot(float64(dx), float64(dz)))
			if d > 0.01 {
				return protocol.Input{MoveX: dx / d, MoveZ: dz / d}, false
			}
			return protocol.Input{}, false
		}
		in := p.attackInput(me, target.EntityID, target.X, target.Z)
		if in.CastSlot != 0 {
			switch step {
			case protocol.TutorialStepBasicAttack:
				in.CastSlot = 1
			case protocol.TutorialStepSkill:
				in.CastSlot = 2
			}
		}
		return in, false
	})
	if !sawLootStep || p.tutorial().Step != protocol.TutorialStepEquip {
		t.Fatalf("the tutorial must pass the loot step on to the equip step, got step %d (saw the loot step: %v)", p.tutorial().Step, sawLootStep)
	}

	// Tutorial 6: take a piece of starter gear off and put it back on from the bag.
	prof := p.profile()
	slot := -1
	for i := len(prof.Equipped) - 1; i > 0; i-- {
		if prof.Equipped[i] != "" {
			slot = i
			break
		}
	}
	if slot < 0 {
		t.Fatalf("a new character has no starter gear besides the weapon: %+v", prof.Equipped)
	}
	item := prof.Equipped[slot]
	p.command(protocol.CmdUnequipSlot, uint8(slot), 0)
	bagSlot := -1
	p.waitFor("unequipped "+item+" in the bag", 3*time.Second, func() bool {
		cur := p.profile()
		if cur.Equipped[slot] != "" {
			return false
		}
		bagSlot = -1
		for _, b := range cur.Bag {
			if b.ItemID == item {
				bagSlot = int(b.Slot)
			}
		}
		return bagSlot >= 0
	})
	p.command(protocol.CmdEquipBagSlot, uint8(bagSlot), 0)
	p.waitFor("the equip step", 3*time.Second, func() bool { return p.tutorial().Step == protocol.TutorialStepQuestFromNPC })

	// Tutorial 7 and quest 1: accept the trainer's quest at the Class Trainer; talk to her and take her blessing, then turn it in there.
	trainerQuest := questIndex(t, bundle, "side-trainer-visit")
	p.moveToNPC("ClassTrainer")
	p.command(protocol.CmdQuestAction, protocol.QuestActAcceptBase+uint8(trainerQuest), 0)
	p.waitFor("the finished tutorial", 3*time.Second, func() bool { return !p.tutorial().Active() })
	if p.questState("side-trainer-visit") != protocol.QuestStateActive {
		t.Fatalf("side-trainer-visit not accepted: %s", p.state())
	}
	p.command(protocol.CmdQuestAction, protocol.QuestActTalkNPCBase+uint8(world.NPCIndexByYarnNode("ClassTrainer")), 0)
	p.command(protocol.CmdTrainerAction, protocol.TrainerActGrantBlessing, 0)
	p.waitFor("side-trainer-visit objectives", 3*time.Second, func() bool {
		return p.questState("side-trainer-visit") == protocol.QuestStateReadyClaim
	})
	p.command(protocol.CmdQuestAction, protocol.QuestActClaimBase, protocol.QuestRef(trainerQuest))
	p.waitFor("side-trainer-visit turn-in", 3*time.Second, func() bool {
		return p.questState("side-trainer-visit") == protocol.QuestStateClaimed
	})

	// Quest 2: the story intro starts by itself; talk to the Quest Keeper and turn it in to her. Quest 3: accept the dungeon commission from her.
	intro := questIndex(t, bundle, "main-01-awakening")
	dailyRun := questIndex(t, bundle, "daily-dungeon-run")
	p.moveToNPC("QuestKeeper")
	p.command(protocol.CmdQuestAction, protocol.QuestActTalkNPCBase+uint8(world.NPCIndexByYarnNode("QuestKeeper")), 0)
	p.waitFor("main-01-awakening objectives", 3*time.Second, func() bool {
		return p.questState("main-01-awakening") == protocol.QuestStateReadyClaim
	})
	p.command(protocol.CmdQuestAction, protocol.QuestActClaimBase, protocol.QuestRef(intro))
	p.command(protocol.CmdQuestAction, protocol.QuestActAcceptBase, protocol.QuestRef(dailyRun))
	p.waitFor("main-01-awakening turned in and daily-dungeon-run accepted", 3*time.Second, func() bool {
		return p.questState("main-01-awakening") == protocol.QuestStateClaimed && p.questState("daily-dungeon-run") == protocol.QuestStateActive
	})

	// Quest 4: accept the spire quest at the Dungeon Guide, then enter the Aether Spire on Normal; the party fills with AI companions.
	spire := questIndex(t, bundle, "enter-spire")
	p.moveToNPC("DungeonGuide")
	p.command(protocol.CmdQuestAction, protocol.QuestActAcceptBase, protocol.QuestRef(spire))
	p.waitFor("enter-spire accepted", 3*time.Second, func() bool {
		return p.questState("enter-spire") == protocol.QuestStateActive
	})
	preRun := p.profile()
	p.command(protocol.CmdInstanceAction, protocol.InstanceActEnterDungeonBase+0*4+data.DiffNormal, 0)
	p.waitFor("the dungeon instance", 10*time.Second, func() bool { return p.inZone(protocol.ZoneDungeon) })
	snap, _, _ := p.snapshot()
	if snap.Difficulty != data.DiffNormal || snap.EncounterIndex != 0 {
		t.Fatalf("entered encounter %d difficulty %d, want the Aether Spire on Normal", snap.EncounterIndex, snap.Difficulty)
	}
	companions := 0
	for _, pl := range snap.Players {
		if pl.PeerID != p.sess.PeerID() {
			companions++
		}
	}
	if len(snap.Players) != 5 || companions != 4 {
		t.Fatalf("dungeon party has %d players (%d companions), want 5 with 4 AI companions", len(snap.Players), companions)
	}
	p.waitFor("enter-spire credit", 3*time.Second, func() bool { return p.questState("enter-spire") == protocol.QuestStateReadyClaim })

	// Clear the wing: fight what the companion tank fights, stay out of boss telegraphs, follow the tank between pulls.
	p.drive("the final boss kill", 40*time.Second, func() (protocol.Input, bool) {
		snap, me, ok := p.snapshot()
		if !ok {
			return protocol.Input{}, false
		}
		if snap.EncounterState == protocol.EncounterVictory {
			return protocol.Input{}, true
		}
		in := protocol.Input{}
		b := snap.Boss
		inTelegraph := b.TelegraphRadius > 0 && b.TelegraphProgress > 0 &&
			math.Hypot(float64(me.X-b.TelegraphX), float64(me.Z-b.TelegraphZ)) < float64(b.TelegraphRadius)+0.9
		var tank *protocol.PlayerSnapshot
		for i := range snap.Players {
			if pl := &snap.Players[i]; pl.PeerID != me.PeerID && pl.Class == 0 && pl.HP > 0 {
				tank = pl
				break
			}
		}
		switch {
		case me.HP <= 0:
		case inTelegraph:
			dx, dz := me.X-b.TelegraphX, me.Z-b.TelegraphZ
			d := float32(math.Hypot(float64(dx), float64(dz)))
			if d < 0.01 {
				dx, d = 1, 1
			}
			in.MoveX, in.MoveZ = dx/d, dz/d
		default:
			target, tx, tz := uint32(0), float32(0), float32(0)
			if tank != nil && tank.TargetID != 0 {
				if tank.TargetID == b.EntityID && b.HP > 0 {
					target, tx, tz = b.EntityID, b.X, b.Z
				}
				for _, a := range snap.Adds {
					if a.EntityID == tank.TargetID && a.HP > 0 {
						target, tx, tz = a.EntityID, a.X, a.Z
					}
				}
			}
			switch {
			case target != 0:
				in = p.attackInput(me, target, tx, tz)
			case tank != nil:
				dx, dz := tank.X-me.X, tank.Z-me.Z
				if d := float32(math.Hypot(float64(dx), float64(dz))); d > 6 {
					in.MoveX, in.MoveZ = dx/d, dz/d
				}
			}
		}
		return in, false
	})

	// Personal loot, XP and quest credit from the final boss.
	p.waitFor("the clear settlement", 5*time.Second, func() bool {
		prof := p.profile()
		return prof.LastClear != nil && prof.Clears > preRun.Clears
	})
	cleared := p.profile()
	if cleared.LastClear.Wing != 0 || cleared.LastClear.Difficulty != data.DiffNormal {
		t.Fatalf("settlement for wing %d difficulty %d, want the Aether Spire on Normal", cleared.LastClear.Wing, cleared.LastClear.Difficulty)
	}
	if len(cleared.LastClear.Drops) == 0 {
		t.Fatalf("the final boss gave no personal loot: %+v", *cleared.LastClear)
	}
	if cleared.LastClear.XPGained == 0 || (cleared.Level == preRun.Level && cleared.XP <= preRun.XP) {
		t.Fatalf("the clear gave no XP: before Lv.%d %d XP, after Lv.%d %d XP, settlement %+v", preRun.Level, preRun.XP, cleared.Level, cleared.XP, *cleared.LastClear)
	}
	if p.questState("daily-dungeon-run") != protocol.QuestStateReadyClaim {
		t.Fatalf("the boss kill did not credit daily-dungeon-run: %s", p.state())
	}
	loot := cleared.LastClear.Drops
	if onClear != nil {
		onClear(cleared)
	}

	// Back in town, turn in the two dungeon quests at their NPCs.
	p.command(protocol.CmdReturnHub, 0, 0)
	p.waitFor("the hub", 10*time.Second, func() bool { return p.inZone(protocol.ZoneHub) })
	p.moveToNPC("DungeonGuide")
	p.command(protocol.CmdQuestAction, protocol.QuestActClaimBase, protocol.QuestRef(spire))
	p.waitFor("enter-spire turn-in", 3*time.Second, func() bool {
		return p.questState("enter-spire") == protocol.QuestStateClaimed
	})
	p.moveToNPC("QuestKeeper")
	p.command(protocol.CmdQuestAction, protocol.QuestActClaimBase, protocol.QuestRef(dailyRun))
	p.waitFor("daily-dungeon-run turn-in", 3*time.Second, func() bool {
		return p.questState("daily-dungeon-run") == protocol.QuestStateClaimed
	})
	turnedIn := []string{"side-trainer-visit", "main-01-awakening", "enter-spire", "daily-dungeon-run"}
	for _, id := range turnedIn {
		if p.questState(id) != protocol.QuestStateClaimed {
			t.Fatalf("%s not turned in: %s", id, p.state())
		}
	}
	final := p.profile()
	if final.Level <= startLevel || final.Gold <= startGold {
		t.Fatalf("a first clear plus four quests left the hero at Lv.%d with %d gold (started Lv.%d with %d)", final.Level, final.Gold, startLevel, startGold)
	}

	// Log out, stop the realm, and log back in on a fresh server over the same SQL database.
	_ = p.sess.Close()
	realm.stop()
	realm = startE2ERealm(t, dbPath)
	relog, err := realm.api.Login(ctx, e2eAccount, e2ePassword)
	if err != nil {
		t.Fatalf("Login after restart: %v", err)
	}
	if len(relog.Characters) != 1 || relog.Characters[0].JoinToken == "" {
		t.Fatalf("roster after restart: %+v", relog.Characters)
	}
	again := joinRealm(t, realm, relog.Characters[0].JoinToken, until)
	saved := again.profile()
	if saved.Level != final.Level || saved.XP != final.XP || saved.Gold != final.Gold || saved.Clears != final.Clears {
		t.Fatalf("relog shows Lv.%d %d XP %d gold %d clears, want Lv.%d %d XP %d gold %d clears", saved.Level, saved.XP, saved.Gold, saved.Clears, final.Level, final.XP, final.Gold, final.Clears)
	}
	if saved.WingClears[0][data.DiffNormal] == 0 {
		t.Fatalf("relog lost the Aether Spire Normal clear: %+v", saved.WingClears)
	}
	if v := again.tutorial(); v.Active() {
		t.Fatalf("relog brought the finished tutorial back: %+v", v)
	}
	for _, id := range turnedIn {
		if again.questState(id) != protocol.QuestStateClaimed {
			t.Fatalf("relog lost the turn-in of %s (state %d)", id, again.questState(id))
		}
	}
	for _, d := range loot {
		if !e2eOwns(saved, d.ItemID) {
			t.Fatalf("relog lost boss loot %s: bag %+v equipped %+v", d.ItemID, saved.Bag, saved.Equipped)
		}
	}
	if elapsed := time.Since(start); elapsed > e2eBudget {
		t.Fatalf("the e2e run took %v, over its %v budget", elapsed, e2eBudget)
	}
}

// e2eOwns reports whether prof holds item in the bag or an equipment slot.
func e2eOwns(prof protocol.ProfileUpdate, item string) bool {
	for _, b := range prof.Bag {
		if b.ItemID == item {
			return true
		}
	}
	for _, e := range prof.Equipped {
		if e == item {
			return true
		}
	}
	return false
}
