package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// combatLogTestNames is a dungeon snapshot with two players (peers 2 and 3), the boss (entity 1, which shares its ID with no player here) and one add.
func combatLogTestNames() combatNames {
	snap := &protocol.Snapshot{
		Zone:    protocol.ZoneDungeon,
		Players: []protocol.PlayerSnapshot{{PeerID: netplay.PeerID(2), Name: "Lyra"}, {PeerID: netplay.PeerID(3), Name: "Bram"}},
		Boss:    protocol.BossSnapshot{EntityID: 1, X: 0, Z: 0, HP: 900, MaxHP: 1000},
		Adds:    []protocol.AddSnapshot{{EntityID: 10, Name: "Glacier Golem", X: 9, Z: 9, HP: 40, MaxHP: 80}},
	}
	return combatNames{snap: snap, bossName: "Warden"}
}

// Every combat event kind the server sends renders a log line naming its source, target, skill and amount, in both UI languages.
func TestCombatLogRendersEveryEventKind(t *testing.T) {
	n := combatLogTestNames()
	cases := map[uint8]struct {
		ev   protocol.CombatEvent
		want []string // substrings every locale's line contains
	}{
		protocol.EventCastHit:       {protocol.CombatEvent{SourcePeer: 2, TargetID: 1, Value: 37, Label: "Arcane Bolt"}, []string{"Lyra", "Warden", "37"}},
		protocol.EventHeal:          {protocol.CombatEvent{SourcePeer: 3, TargetID: 2, Value: 52, Label: "Holy Mend"}, []string{"Bram", "Lyra", "52"}},
		protocol.EventInterrupt:     {protocol.CombatEvent{SourcePeer: 2, TargetID: 1, Label: "Void Bolt"}, []string{"Lyra", "Warden"}},
		protocol.EventDispel:        {protocol.CombatEvent{SourcePeer: 3, TargetID: 2, Value: 1, Label: "Abyssal Curse"}, []string{"Bram", "Lyra"}},
		protocol.EventTaunt:         {protocol.CombatEvent{SourcePeer: 2, TargetID: 10, Label: "Taunt"}, []string{"Lyra", "Glacier Golem"}},
		protocol.EventPhaseChange:   {protocol.CombatEvent{Value: 2, Label: "Frenzy"}, []string{"Warden", "2"}},
		protocol.EventStackResolve:  {protocol.CombatEvent{Label: "Shared Doom"}, []string{"Shared Doom"}},
		protocol.EventLootDrop:      {protocol.CombatEvent{SourcePeer: 2, Label: "+42XP +26G"}, []string{"Lyra", "42"}},
		protocol.EventReaction:      {protocol.CombatEvent{SourcePeer: 2, TargetID: 1, Value: 88, Label: "Steamburst"}, []string{"Lyra", "Warden", "88"}},
		protocol.EventCritHit:       {protocol.CombatEvent{SourcePeer: 2, TargetID: 10, Value: 120, Label: "Arcane Bolt"}, []string{"Lyra", "Glacier Golem", "120"}},
		protocol.EventSkillBurst:    {protocol.CombatEvent{SourcePeer: 2, Value: 300, Label: "Starfall"}, []string{"Lyra", "300"}},
		protocol.EventCritHeal:      {protocol.CombatEvent{SourcePeer: 3, TargetID: 2, Value: 99, Label: "Holy Mend"}, []string{"Bram", "Lyra", "99"}},
		protocol.EventHoTTick:       {protocol.CombatEvent{SourcePeer: 3, TargetID: 2, Value: 12, Label: "Sanctuary HoT"}, []string{"Bram", "Lyra", "12"}},
		protocol.EventDoTTick:       {protocol.CombatEvent{SourcePeer: 2, TargetID: 1, Value: 15, Label: "Solar Burn"}, []string{"Lyra", "Warden", "15"}},
		protocol.EventPlayerHit:     {protocol.CombatEvent{TargetID: 2, FromX: 0.5, FromZ: 0.5, Value: 64, Label: "Boss Melee"}, []string{"Warden", "Lyra", "64"}},
		protocol.EventAbsorb:        {protocol.CombatEvent{TargetID: 2, Value: 30, Label: "Boss Melee"}, []string{"Lyra", "30"}},
		protocol.EventDodge:         {protocol.CombatEvent{TargetID: 2, Label: protocol.DodgeLabel}, []string{"Lyra"}},
		protocol.EventCastFail:      {protocol.CombatEvent{SourcePeer: 2, TargetID: 2, Value: int32(protocol.CastFailOutOfRange), Label: "目标超出射程"}, []string{}},
		protocol.EventAchievement:   {protocol.CombatEvent{SourcePeer: 2, Label: "First Blood"}, []string{"Lyra"}},
		protocol.EventDeath:         {protocol.CombatEvent{TargetID: 3, Label: "Void Bolt"}, []string{"Bram"}},
		protocol.EventKill:          {protocol.CombatEvent{SourcePeer: 2, TargetID: 10}, []string{"Lyra", "Glacier Golem"}},
		protocol.EventBuffApplied:   {protocol.CombatEvent{SourcePeer: 3, TargetID: 2, Value: 5, Label: "aegis-shield"}, []string{"Bram", "Lyra", "5"}},
		protocol.EventDebuffApplied: {protocol.CombatEvent{SourcePeer: 2, TargetID: 1, Value: 2, Label: "cc-stun"}, []string{"Lyra", "Warden", "2"}},
	}
	for _, lang := range []string{localeZhCN, localeEn} {
		withLocale(t, lang)
		for kind := uint8(1); kind < protocol.CombatEventKindCount; kind++ {
			tc, ok := cases[kind]
			if !ok {
				t.Fatalf("combat event kind %d has no combat log case", kind)
			}
			ev := tc.ev
			ev.ID, ev.Kind = uint32(kind), kind
			e, ok := resolveCombatLogEntry(ev, n, 2)
			if !ok {
				t.Fatalf("%s: kind %d makes no combat log line", lang, kind)
			}
			line := e.line()
			if strings.Contains(line, "%!") || strings.Contains(line, "combatlog.") || strings.Contains(line, "castfail.") {
				t.Fatalf("%s: kind %d renders a broken line %q", lang, kind, line)
			}
			for _, w := range tc.want {
				if !strings.Contains(line, w) {
					t.Errorf("%s: kind %d line %q lacks %q", lang, kind, line, w)
				}
			}
		}
	}
}

// Kinds whose TargetID is an enemy never resolve it as the player sharing that ID, and the reverse.
func TestCombatLogKeepsPlayerAndEnemyIDsApart(t *testing.T) {
	withLocale(t, localeEn)
	n := combatLogTestNames()
	n.snap.Players = append(n.snap.Players, protocol.PlayerSnapshot{PeerID: netplay.PeerID(1), Name: "Peer One"})
	debuff, _ := resolveCombatLogEntry(protocol.CombatEvent{Kind: protocol.EventDebuffApplied, SourcePeer: 2, TargetID: 1, Value: 3, Label: "sunder-armor"}, n, 2)
	if debuff.Target != "Warden" {
		t.Fatalf("debuff on entity 1 named %q, want the boss", debuff.Target)
	}
	buff, _ := resolveCombatLogEntry(protocol.CombatEvent{Kind: protocol.EventBuffApplied, TargetID: 1, Value: 3, Label: "aegis-shield"}, n, 2)
	if buff.Target != "Peer One" {
		t.Fatalf("buff on peer 1 named %q, want the player", buff.Target)
	}
	immune, _ := resolveCombatLogEntry(protocol.CombatEvent{Kind: protocol.EventDodge, TargetID: 1, Label: protocol.CCImmuneLabelBoss}, n, 2)
	if immune.Target != "Warden" || !strings.Contains(immune.text(), "crowd control") {
		t.Fatalf("boss crowd control immunity = %q", immune.text())
	}
}

// Only the local player's own cast failures reach its combat log, with the localized reason.
func TestCombatLogCastFailuresAreLocalAndLocalized(t *testing.T) {
	n := combatLogTestNames()
	ev := protocol.CombatEvent{ID: 9, Kind: protocol.EventCastFail, SourcePeer: 3, Value: int32(protocol.CastFailLineOfSight)}
	if _, ok := resolveCombatLogEntry(ev, n, 2); ok {
		t.Fatal("another player's cast failure reached the combat log")
	}
	for code := protocol.CastFailOutOfRange; code < protocol.CastFailReasonCount; code++ {
		for _, lang := range []string{localeZhCN, localeEn} {
			withLocale(t, lang)
			txt := castFailText(code, "")
			if txt == "" || strings.HasPrefix(txt, "castfail.") {
				t.Fatalf("%s: cast failure code %d has no localized reason", lang, code)
			}
		}
	}
	withLocale(t, localeEn)
	if got := castFailText(protocol.CastFailReasonCount+3, "服务器理由"); got != "服务器理由" {
		t.Fatalf("unknown code shows %q, want the server label", got)
	}
}

func TestNextFocusSetsAndClears(t *testing.T) {
	if nextFocus(0, 7) != 7 || nextFocus(7, 7) != 0 || nextFocus(7, 0) != 0 || nextFocus(7, 9) != 9 {
		t.Fatal("focus key: target sets the focus, the focused target or no target clears it")
	}
	n := combatLogTestNames()
	if m, ok := focusModel(n, 10); !ok || m.name != "Glacier Golem" || m.hp != 40 {
		t.Fatalf("focus on add = %+v %v", m, ok)
	}
	if _, ok := focusModel(n, 99); ok {
		t.Fatal("focus on a unit that left view still shows")
	}
}

func TestCountdownLeft(t *testing.T) {
	at := time.Unix(1000, 0)
	if countdownLeft(60, at, at.Add(10500*time.Millisecond)) != 50 || countdownLeft(5, at, at.Add(6*time.Second)) != 0 {
		t.Fatal("countdown math")
	}
	if !canResurrectClass("cleric") || canResurrectClass("vanguard") {
		t.Fatal("only the classes listed in combat_rules.yaml resurrect")
	}
}

// The combat log key opens the log, server events land in it, the focus key focuses the current target and shows the focus frame, and cast failures show their localized reason.
func TestCombatLogFocusAndCastFailInTheClient(t *testing.T) {
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "combatlog-room", name: "Logger", classIdx: 2, ephemeralSave: true})
		return node
	}, nsgotest.Size(1280, 800), nsgotest.NoGPU())

	const step = time.Second / 30
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && state.localTargetID() == 0 {
		app.Advance(step)
		time.Sleep(2 * time.Millisecond)
	}
	if state.localTargetID() == 0 {
		t.Fatal("no server target to focus")
	}
	// The character panel's combat stats are the server's, from the profile extension.
	for time.Now().Before(deadline) && !state.combatUI.hasStats.Get() {
		app.Advance(step)
		time.Sleep(2 * time.Millisecond)
	}
	if s := state.combatUI.stats.Get(); !state.combatUI.hasStats.Get() || s.CritChance <= 0 || s.CritChance > 0.75 || s.Attack <= 0 || s.MaxHealth <= 0 {
		t.Fatalf("server combat stats not received: %+v (have %v)", s, state.combatUI.hasStats.Get())
	}
	press := func(k string) {
		app.KeyDown(k)
		app.Advance(step)
		app.KeyUp(k)
		app.Advance(step)
	}

	press(",")
	if !state.combatUI.logOpen.Get() || !app.Exists("id:combat-log-modal") {
		t.Fatal(", did not open the combat log")
	}
	local := uint32(state.session.PeerID())
	id := state.seenEventID + 1000
	state.ingestEvents([]protocol.CombatEvent{
		{ID: id, Kind: protocol.EventDeath, TargetID: local, Label: "Void Bolt"},
		{ID: id + 1, Kind: protocol.EventCastFail, SourcePeer: local, TargetID: local, Value: int32(protocol.CastFailOutOfRange)},
	}, time.Now())
	if state.phaseBannerText != tr("castfail.1") {
		t.Fatalf("cast failure banner %q, want %q", state.phaseBannerText, tr("castfail.1"))
	}
	app.Advance(step)
	for _, line := range []uint32{id, id + 1} {
		if !app.Exists(fmt.Sprintf("id:combat-log-line-%d", line)) {
			t.Fatalf("combat log line %d not rendered", line)
		}
	}
	press(",")
	if state.combatUI.logOpen.Get() {
		t.Fatal(", did not close the combat log")
	}

	target := state.localTargetID()
	press(".")
	if got := state.combatUI.focusID.Get(); got != target {
		t.Fatalf("focus = %d, want the current target %d", got, target)
	}
	app.Advance(step)
	if !app.Exists("id:focus-unit-frame") {
		t.Fatal("focus frame not shown")
	}
	press(".")
	if state.combatUI.focusID.Get() != 0 {
		t.Fatal("pressing focus on the focused target did not clear it")
	}

	// The shop lists each vendor's goods; currency offers buy by vendor and offer index.
	state.shopTab.Set(0)
	state.shopSubMode.Set(0)
	state.shopOpen.Set(true)
	app.Advance(step)
	vendors := shopVendors()
	if len(vendors) < 3 {
		t.Fatalf("%d vendors, want general, supplies and quartermaster", len(vendors))
	}
	for vi, v := range vendors {
		app.Press(fmt.Sprintf("id:shop-vendor-%d", vi))
		app.Advance(step)
		if state.combatUI.shopVendor.Get() != vi {
			t.Fatalf("vendor pill %d did not select %s", vi, v.ID)
		}
		if !app.Exists("id:shop-vendor-range") {
			t.Fatal("vendor range line missing")
		}
		for oi, o := range v.Offers {
			if o.EffectiveCurrency() == "gold" {
				continue
			}
			if !app.Exists(fmt.Sprintf("id:shop-vendor-%d-offer-%d", vi, oi)) {
				t.Fatalf("%s currency offer %d (%s) not listed", v.ID, oi, o.Item)
			}
		}
	}
}

// Every vendor currency has a localized price label and a balance source.
func TestVendorCurrencyLabels(t *testing.T) {
	prof := &protocol.ProfileUpdate{Gold: 7, Economy: &protocol.EconomyView{Honor: 40, Valor: 9}}
	if currencyBalance(prof, "gold") != 7 || currencyBalance(prof, "honor") != 40 || currencyBalance(prof, "valor") != 9 || currencyBalance(nil, "honor") != 0 {
		t.Fatal("currency balances")
	}
	for _, v := range shopVendors() {
		for _, o := range v.Offers {
			if o.EffectiveCurrency() == "gold" {
				continue
			}
			for _, lang := range []string{localeZhCN, localeEn} {
				withLocale(t, lang)
				if s := tr("vendor.price."+o.Currency, o.Price); strings.HasPrefix(s, "vendor.") || strings.Contains(s, "%!") {
					t.Fatalf("%s: no price label for currency %q", lang, o.Currency)
				}
			}
		}
	}
}
