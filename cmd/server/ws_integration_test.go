//go:build !js

package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// wsPlayer is one test player: its account and its live WebSocket session.
type wsPlayer struct {
	name, account string
	class, role   uint8
	sess          *client.Session
	// follow, when set, is the player this one walks toward each frame (outside combat) until it stands within followRange of them.
	follow *wsPlayer
}

// followRange is how close a following player walks to its partner: well inside the server's 10 m trade distance.
const followRange = 3

// positionOf returns the position of player name in s's latest snapshot.
func positionOf(s *client.Session, name string) (x, z float32, ok bool) {
	snap, has := s.Snapshot()
	if !has {
		return 0, 0, false
	}
	for _, p := range snap.Players {
		if p.Name == name {
			return p.X, p.Z, true
		}
	}
	return 0, 0, false
}

// followInput walks pl toward pl.follow; it is the zero Input once they stand within followRange or either position is unknown.
func followInput(pl *wsPlayer) protocol.Input {
	mx, mz, ok1 := positionOf(pl.sess, pl.name)
	tx, tz, ok2 := positionOf(pl.sess, pl.follow.name)
	if !ok1 || !ok2 {
		return protocol.Input{}
	}
	dx, dz := tx-mx, tz-mz
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	if dist <= followRange {
		return protocol.Input{}
	}
	return protocol.Input{MoveX: dx / dist, MoveZ: dz / dist}
}

// wsParty drives the sessions of a party over WebSocket.
type wsParty struct {
	t       *testing.T
	wsAddr  string
	api     *auth.Client
	players []*wsPlayer
	tick    int
	fight   bool
}

func (p *wsParty) dial(pl *wsPlayer, token string) {
	p.t.Helper()
	tr, err := netplay.DialWebSocket("ws://"+p.wsAddr, nil)
	if err != nil {
		p.t.Fatalf("DialWebSocket: %v", err)
	}
	pl.sess = client.NewSession(tr, 1, client.Options{Name: pl.name, Class: pl.class, AuthToken: token, Locale: protocol.LocaleEN})
	sess := pl.sess
	p.t.Cleanup(func() { _ = sess.Close() })
}

// frame sends every player's next input (the combat script while fight is set) and waits one client frame.
func (p *wsParty) frame() {
	p.tick++
	for _, pl := range p.players {
		in := protocol.Input{}
		switch {
		case p.fight:
			in = combatInput(pl, p.tick)
		case pl.follow != nil:
			in = followInput(pl)
		}
		_ = pl.sess.Step(in)
	}
	time.Sleep(20 * time.Millisecond)
}

// stepUntil runs frames until cond holds or the timeout passes.
func (p *wsParty) stepUntil(what string, timeout time.Duration, cond func() bool) {
	p.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		p.frame()
		if cond() {
			return
		}
	}
	p.t.Fatalf("timed out after %v waiting for %s", timeout, what)
}

// stepUntilOr is stepUntil that adds diag's report of the state the wait depended on to the timeout failure.
func (p *wsParty) stepUntilOr(what string, timeout time.Duration, cond func() bool, diag func() string) {
	p.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		p.frame()
		if cond() {
			return
		}
	}
	p.t.Fatalf("timed out after %v waiting for %s: %s", timeout, what, diag())
}

// pause runs frames for d.
func (p *wsParty) pause(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); {
		p.frame()
	}
}

func (p *wsParty) by(name string) *wsPlayer {
	for _, pl := range p.players {
		if pl.name == name {
			return pl
		}
	}
	p.t.Fatalf("no player %s", name)
	return nil
}

func chatHas(s *client.Session, part string) bool {
	return slices.ContainsFunc(s.ChatLog(), func(m protocol.ChatMessage) bool { return strings.Contains(m.Text, part) })
}

func profileGold(s *client.Session) uint32 {
	prof, _ := s.Profile()
	return prof.Gold
}

// combatInput is a scripted player: target the nearest living add (trash packs seal the boss), else the boss; close to range, back off when too close, and cast the first two abilities in turn. Movement is a unit vector, as a real client sends.
func combatInput(pl *wsPlayer, tick int) protocol.Input {
	snap, ok := pl.sess.Snapshot()
	if !ok || snap.Zone != protocol.ZoneDungeon {
		return protocol.Input{}
	}
	var me *protocol.PlayerSnapshot
	for i := range snap.Players {
		if snap.Players[i].Name == pl.name {
			me = &snap.Players[i]
		}
	}
	if me == nil || me.HP <= 0 {
		return protocol.Input{}
	}
	target, tx, tz := uint32(0), float32(0), float32(0)
	best := math.MaxFloat64
	for _, a := range snap.Adds {
		if a.HP <= 0 {
			continue
		}
		if d := math.Hypot(float64(a.X-me.X), float64(a.Z-me.Z)); d < best {
			best, target, tx, tz = d, a.EntityID, a.X, a.Z
		}
	}
	if target == 0 && snap.Boss.HP > 0 {
		target, tx, tz = snap.Boss.EntityID, snap.Boss.X, snap.Boss.Z
	}
	if target == 0 {
		return protocol.Input{}
	}
	in := protocol.Input{TargetID: target}
	dx, dz := tx-me.X, tz-me.Z
	dist := float32(math.Hypot(float64(dx), float64(dz)))
	reach := float32(9)
	if pl.role == protocol.QueueRoleTank {
		reach = 3
	}
	if dist > 0 {
		switch {
		case dist > reach:
			in.MoveX, in.MoveZ = dx/dist, dz/dist
		case dist < reach/3:
			in.MoveX, in.MoveZ = -dx/dist, -dz/dist
		}
	}
	if tick%12 == 0 {
		in.CastSlot = uint8(tick/12%2 + 1)
	}
	return in
}

// Five players register through the account API of a real cmd/server and play over WebSocket: they trade and mail, form a group through the role finder, clear a dungeon together, and one of them drops and reconnects in the middle of the run. The package's -race run covers it.
func TestFivePlayersOverWebSocketGroupClearTradeMailAndReconnect(t *testing.T) {
	if testing.Short() {
		t.Skip("full dungeon run over WebSocket")
	}
	names := []string{"Bulwark", "Mender", "Ember", "Frost", "Volt"}
	classes := []uint8{0, 1, 2, 2, 2} // vanguard (tank), cleric (healer), arcanists (damage)
	roles := []uint8{protocol.QueueRoleTank, protocol.QueueRoleHealer, protocol.QueueRoleDPS, protocol.QueueRoleDPS, protocol.QueueRoleDPS}
	wsAddr, authAddr, metricsAddr := freeAddr(t), freeAddr(t), freeAddr(t)
	ops := sim.NewLiveOpsHub()
	cfg := baseServerCfg(progression.NewMemoryStore())
	cfg.Ops = ops
	startRun(t, runConfig{wsAddr: wsAddr, authAddr: authAddr, metricsAddr: metricsAddr, authSecret: "ws-integration-secret", gmUsers: names, serverCfg: cfg}, authAddr)

	ctx := context.Background()
	party := &wsParty{t: t, wsAddr: wsAddr, api: auth.NewClient("http://" + authAddr)}
	for i, n := range names {
		pl := &wsPlayer{name: n, account: strings.ToLower(n) + "-acct", class: classes[i], role: roles[i]}
		login, err := party.api.Register(ctx, pl.account, "correct horse battery")
		if err != nil {
			t.Fatalf("register %s: %v", n, err)
		}
		ch, err := party.api.CreateCharacter(ctx, login.Session, auth.CreateCharacterRequest{Name: n, Class: pl.class})
		if err != nil {
			t.Fatalf("create %s: %v", n, err)
		}
		party.dial(pl, ch.JoinToken)
		party.players = append(party.players, pl)
	}
	party.stepUntil("everyone seated in the open world", 30*time.Second, func() bool {
		for _, pl := range party.players {
			if snap, ok := pl.sess.Snapshot(); !ok || snap.Zone != protocol.ZoneHub {
				return false
			}
		}
		return true
	})
	hub := party.players[0].sess.RoomID()
	for _, pl := range party.players {
		if pl.sess.RoomID() != hub {
			t.Fatalf("%s seated in room %d, want the shared hub %d", pl.name, pl.sess.RoomID(), hub)
		}
	}

	// The GM tools (granted by -gm-users) level the characters, so a scripted party clears the dungeon without a human's judgment; the run itself is real combat over the wire. Commands are paced under the per-kind flood limit.
	for range 30 {
		for _, pl := range party.players {
			_ = pl.sess.SendCommand(protocol.Command{Kind: protocol.CmdOpsAction, Arg: protocol.OpsActGMLevelUp})
		}
		party.pause(100 * time.Millisecond)
	}
	party.stepUntil("levelled characters", 10*time.Second, func() bool {
		for _, pl := range party.players {
			if prof, ok := pl.sess.Profile(); !ok || prof.Level < 25 {
				return false
			}
		}
		return true
	})

	// Player trade: Ember gives Frost 50 gold through the trade window. The server only opens a trade between players within 10 m of each other, and hub spawns are spread out, so Frost first walks over to Ember.
	ember, frost := party.by("Ember"), party.by("Frost")
	frost.follow = ember
	party.stepUntil("Frost next to Ember", 20*time.Second, func() bool {
		ex, ez, ok1 := positionOf(frost.sess, "Ember")
		fx, fz, ok2 := positionOf(frost.sess, "Frost")
		return ok1 && ok2 && math.Hypot(float64(ex-fx), float64(ez-fz)) <= followRange+0.5
	})
	frost.follow = nil
	_ = ember.sess.SendChat("/trade Frost")
	party.stepUntilOr("trade request", 10*time.Second, func() bool {
		prof, _ := frost.sess.Profile()
		return strings.Contains(prof.LastNotice, "Ember")
	}, func() string {
		pe, _ := ember.sess.Profile()
		pf, _ := frost.sess.Profile()
		ex, ez, ok1 := positionOf(frost.sess, "Ember")
		fx, fz, ok2 := positionOf(frost.sess, "Frost")
		return fmt.Sprintf("Ember's last notice %q, Frost's last notice %q, distance %.1f m (seen %v/%v)", pe.LastNotice, pf.LastNotice, math.Hypot(float64(ex-fx), float64(ez-fz)), ok1, ok2)
	})
	_ = frost.sess.SendChat("/trade Ember")
	party.stepUntil("trade window open", 10*time.Second, func() bool {
		pe, _ := ember.sess.Profile()
		pf, _ := frost.sess.Profile()
		return pe.Economy != nil && pe.Economy.Trade != nil && pf.Economy != nil && pf.Economy.Trade != nil
	})
	emberGold, frostGold := profileGold(ember.sess), profileGold(frost.sess)
	_ = ember.sess.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActAddGold50})
	party.pause(200 * time.Millisecond)
	for _, pl := range []*wsPlayer{ember, frost} {
		_ = pl.sess.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActLock})
	}
	party.pause(200 * time.Millisecond)
	for _, pl := range []*wsPlayer{ember, frost} {
		_ = pl.sess.SendCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: protocol.TradeActConfirm})
	}
	party.stepUntil("trade settled", 10*time.Second, func() bool {
		return profileGold(ember.sess) == emberGold-50 && profileGold(frost.sess) == frostGold+50
	})

	// Mail: Volt mails Mender 25 gold.
	volt, mender := party.by("Volt"), party.by("Mender")
	_ = volt.sess.SendChat("/mail Mender 25")
	party.stepUntil("mail delivered", 10*time.Second, func() bool {
		prof, _ := mender.sess.Profile()
		return prof.Economy != nil && slices.ContainsFunc(prof.Economy.Mails, func(m protocol.MailView) bool {
			return strings.Contains(m.Sender, "Volt") && m.Gold == 25
		})
	})

	clearsBefore := map[string]uint16{}
	for _, pl := range party.players {
		prof, _ := pl.sess.Profile()
		clearsBefore[pl.name] = prof.WingClears[0][data.DiffNormal]
	}

	// Group finder: everyone queues for the first dungeon at Normal with their role and accepts the proposal.
	for _, pl := range party.players {
		_ = pl.sess.SendCommand(protocol.SocialCommand(protocol.CmdFriendAction, protocol.SocialCmd{Op: protocol.SocialOpRoleQueueJoin, A: protocol.PackRoleQueueJoin(0, data.DiffNormal, pl.role)}))
	}
	lastAnswer := time.Time{}
	party.stepUntil("the group moved into its instance", 60*time.Second, func() bool {
		if time.Since(lastAnswer) > time.Second {
			lastAnswer = time.Now()
			for _, pl := range party.players {
				_ = pl.sess.SendCommand(protocol.SocialCommand(protocol.CmdFriendAction, protocol.SocialCmd{Op: protocol.SocialOpRoleQueueAnswer, A: 1}))
			}
		}
		room := party.players[0].sess.RoomID()
		if room == 0 || room == hub {
			return false
		}
		for _, pl := range party.players {
			snap, ok := pl.sess.Snapshot()
			if !ok || snap.Zone != protocol.ZoneDungeon || pl.sess.RoomID() != room {
				return false
			}
		}
		return true
	})
	instance := party.players[0].sess.RoomID()
	entry, _ := party.players[0].sess.Snapshot()
	if len(entry.Players) < 5 || entry.EncounterState == protocol.EncounterVictory || entry.Boss.HP <= 0 {
		t.Fatalf("instance at entry: %d players, state %d, boss %d/%d; want the 5-player group facing a live boss", len(entry.Players), entry.EncounterState, entry.Boss.HP, entry.Boss.MaxHP)
	}
	t.Logf("instance %d: encounter %d, boss %s %d HP, %d adds", instance, entry.EncounterIndex, entry.Boss.CastName, entry.Boss.MaxHP, len(entry.Adds))

	// The run, with Frost dropping out a few seconds in and coming back through a fresh login.
	party.fight = true
	party.pause(2 * time.Second)
	if snap, ok := party.players[0].sess.Snapshot(); ok && snap.EncounterState == protocol.EncounterVictory {
		t.Fatal("the boss died before Frost's disconnect; the reconnect would not happen mid-run")
	}
	// The others hold their attacks while Frost is away, so the levelled group cannot finish the boss before Frost is back to share the clear.
	party.fight = false
	_ = frost.sess.Close()
	party.players = slices.DeleteFunc(party.players, func(pl *wsPlayer) bool { return pl == frost })
	party.pause(2 * time.Second)
	login, err := party.api.Login(ctx, frost.account, "correct horse battery")
	if err != nil {
		t.Fatalf("relogin: %v", err)
	}
	roster, err := party.api.Characters(ctx, login.Session)
	if err != nil || len(roster) != 1 {
		t.Fatalf("roster = %+v %v", roster, err)
	}
	party.dial(frost, roster[0].JoinToken)
	party.players = append(party.players, frost)
	lastRetry := time.Now()
	party.stepUntil("Frost back in the instance", 30*time.Second, func() bool {
		if _, rejected := frost.sess.JoinRejected(); rejected && time.Since(lastRetry) > time.Second {
			// The old session may still be saving: the name is held until it is written.
			lastRetry = time.Now()
			frost.sess.RetryJoin()
		}
		snap, ok := frost.sess.Snapshot()
		return ok && frost.sess.RoomID() == instance && snap.Zone == protocol.ZoneDungeon
	})
	party.fight = true

	start := time.Now()
	lastLog := start
	party.stepUntil("the dungeon cleared", 8*time.Minute, func() bool {
		snap, ok := party.players[0].sess.Snapshot()
		if time.Since(lastLog) > 15*time.Second {
			lastLog = time.Now()
			alive := 0
			for _, a := range snap.Adds {
				if a.HP > 0 {
					alive++
				}
			}
			t.Logf("%v in: encounter %d state %d, boss %d/%d, %d adds alive", time.Since(start).Round(time.Second), snap.EncounterIndex, snap.EncounterState, snap.Boss.HP, snap.Boss.MaxHP, alive)
		}
		return ok && snap.EncounterState == protocol.EncounterVictory
	})
	t.Logf("dungeon cleared in %v", time.Since(start).Round(time.Second))
	// The clear is credited to the whole group, the reconnected player included.
	var missing string
	t.Cleanup(func() {
		if t.Failed() && missing != "" {
			t.Logf("last member without the clear: %s", missing)
		}
	})
	party.stepUntil("clear credited to every member", 10*time.Second, func() bool {
		for _, pl := range party.players {
			prof, _ := pl.sess.Profile()
			if pl.sess.RoomID() != instance || prof.WingClears[0][data.DiffNormal] != clearsBefore[pl.name]+1 {
				missing = fmt.Sprintf("%s room %d (instance %d), clears %d (before %d)", pl.name, pl.sess.RoomID(), instance, prof.WingClears[0][data.DiffNormal], clearsBefore[pl.name])
				return false
			}
		}
		return true
	})
	if ops.CheatKicks() != 0 {
		t.Fatalf("legitimate play was kicked by the anti-cheat: %+v", ops.CheatAlerts())
	}
}
