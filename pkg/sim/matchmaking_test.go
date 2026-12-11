package sim_test

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestRaidFinderTenPlayerCrossRealmMatchmaking(t *testing.T) {
	w, err := sim.NewWorld(202, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// Queue for Random 10-Player Raid Finder (Heroic) as Tank.
	joinArg := protocol.PackRaidQueueJoin(protocol.QueueRaidRandom, data.DiffHeroic, protocol.QueueRoleTank)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: joinArg})
	up := w.DrainProfileUpdates()[peer]
	if up.Queue == nil || up.Queue.State != protocol.QueueStateSearching || !up.Queue.IsRaid || !up.Queue.Random || up.Queue.CrossRealm {
		t.Fatalf("expected Searching Raid Finder queue without a cross-realm tag (no real players from other rooms), got %+v", up.Queue)
	}
	if up.Queue.Difficulty != data.DiffHeroic || up.Queue.BonusGold == 0 || up.Queue.BonusShards == 0 {
		t.Fatalf("expected Heroic Raid Finder bonus, got %+v", up.Queue)
	}

	// Step simulation until 10-player Ready Check pops.
	var ready *protocol.DungeonQueueView
	for range 4 * sim.DefaultTickRate {
		w.Step()
		if u, ok := w.DrainProfileUpdates()[peer]; ok && u.Queue != nil && u.Queue.State == protocol.QueueStateReady {
			ready = u.Queue
			break
		}
	}
	if ready == nil {
		t.Fatal("expected 10-player Raid Finder to reach Ready Check within 4s")
	}
	if !ready.IsRaid || ready.CrossRealm || len(ready.Matched) != 9 {
		t.Fatalf("expected 9 AI companion raid teammates, got isRaid=%v xrealm=%v len=%d", ready.IsRaid, ready.CrossRealm, len(ready.Matched))
	}
	if ready.TanksFound != 2 || ready.HealersFound != 2 || ready.DPSFound != 6 {
		t.Fatalf("expected full 2T/2H/6D raid composition, got %dT/%dH/%dD", ready.TanksFound, ready.HealersFound, ready.DPSFound)
	}
	// With no other real players online, every slot is AI companion fill and labeled as such.
	for _, m := range ready.Matched {
		if m.Realm != progression.AICompanionRealm {
			t.Fatalf("expected AI companion fill labeled %q, got %+v", progression.AICompanionRealm, ready.Matched)
		}
	}

	// Accept Ready Check -> enters 10-player Raid with all 10 fighters (1 human + 9 matched teammates).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActAccept})
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatalf("expected ZoneDungeon after Raid Finder accept, got %d", w.Zone())
	}
	if w.EncounterIndex() < data.RaidWingStart || w.EncounterIndex() >= data.TotalEncounterCount {
		t.Fatalf("expected Raid encounter index >= %d, got %d", data.RaidWingStart, w.EncounterIndex())
	}
	acceptUp := w.DrainProfileUpdates()[peer]
	if acceptUp.Party == nil || !acceptUp.Party.IsRaid || acceptUp.Party.CrossRealm || len(acceptUp.Party.Members) != 9 {
		t.Fatalf("expected 10-player AI-filled Raid party formed, got %+v", acceptUp.Party)
	}
	snap := w.Snapshot()
	if len(snap.Players) != 10 {
		t.Fatalf("expected 10 live fighters in Raid arena, got %d", len(snap.Players))
	}
	// Verify the matched teammates' actual names are spawned in the arena.
	foundMatched := false
	for _, pl := range snap.Players {
		if pl.Name == ready.Matched[0].Name {
			foundMatched = true
			break
		}
	}
	if !foundMatched {
		t.Fatalf("expected matched cross-realm teammate %q in Raid arena snapshot", ready.Matched[0].Name)
	}
}

func TestDungeonFinderMythicPlusPreservesDifficultyAndAffixes(t *testing.T) {
	w, err := sim.NewWorld(203, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 2); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// Queue for Wing 1 at Mythic Ascent (diff=3) via Dungeon Finder, running the player's own Wing 1 keystone.
	w.GrantKeystoneForTest(peer, 4, 1)
	joinArg := protocol.PackQueueJoin(1, data.DiffMythicPlus, protocol.QueueRoleDPS)
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: joinArg})
	up := w.DrainProfileUpdates()[peer]
	if up.Queue == nil || up.Queue.Difficulty != data.DiffMythicPlus {
		t.Fatalf("expected Mythic Ascent (3) in Dungeon Finder queue, got %+v", up.Queue)
	}

	var ready *protocol.DungeonQueueView
	for range 4 * sim.DefaultTickRate {
		w.Step()
		if u, ok := w.DrainProfileUpdates()[peer]; ok && u.Queue != nil && u.Queue.State == protocol.QueueStateReady {
			ready = u.Queue
			break
		}
	}
	if ready == nil || ready.Difficulty != data.DiffMythicPlus || ready.Wing != 1 {
		t.Fatalf("expected Mythic Ascent Wing 1 ready check, got %+v", ready)
	}

	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActAccept})
	snap := w.Snapshot()
	if snap.Zone != protocol.ZoneDungeon || snap.EncounterIndex != 1 || snap.Difficulty != data.DiffMythicPlus {
		t.Fatalf("expected Mythic Ascent Wing 1 dungeon, got zone=%d enc=%d diff=%d", snap.Zone, snap.EncounterIndex, snap.Difficulty)
	}
	if snap.KeystoneLevel < 2 || snap.AffixMask == 0 {
		t.Fatalf("expected active M+ keystone & affixes, got key=%d affixes=%d", snap.KeystoneLevel, snap.AffixMask)
	}
	if len(snap.Players) != 5 {
		t.Fatalf("expected 5 players in M+ dungeon, got %d", len(snap.Players))
	}
}

func TestCrossRealmPartyCommandsAndSlashInvite(t *testing.T) {
	w, err := sim.NewWorld(204, sim.DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)

	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	_ = w.DrainProfileUpdates()

	// 1. Join a Cross-Realm 10-Player Raid premade listing (index 3 = Raid Normal).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActJoinXRealm0 + 3})
	up := w.DrainProfileUpdates()[peer]
	if up.Party == nil || up.Party.CrossRealm || !up.Party.IsRaid || up.Party.Realm != progression.AICompanionRealm {
		t.Fatalf("expected AI companion Raid premade after joining listing 3, got %+v", up.Party)
	}
	if !strings.Contains(up.LastNotice, "AI") || strings.Contains(up.LastNotice, "跨服") || strings.Contains(up.LastNotice, "风鸣群岛") {
		t.Fatalf("joining an AI practice squad must not claim a cross-realm group: %q", up.LastNotice)
	}

	// 2. Cross-Realm Auto-Fill tops up the 10-man Raid to 9 companions (10 players total).
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActXRealmFill})
	up = w.DrainProfileUpdates()[peer]
	if up.Party == nil || len(up.Party.Members) != 9 {
		t.Fatalf("expected 9 companions after CrossRealmAutoFill, got %+v", up.Party)
	}

	// 3. Toggle Cross-Realm Recruitment Board listing.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActToggleXList})
	up = w.DrainProfileUpdates()[peer]
	if up.Party == nil || !up.Party.ListedCrossRealm {
		t.Fatalf("expected ListedCrossRealm=true, got %+v", up.Party)
	}
	if strings.Contains(up.LastNotice, "跨服") || strings.Contains(up.LastNotice, "全服") {
		t.Fatalf("the recruiting flag must not claim an all-server board: %q", up.LastNotice)
	}

	// 4. Launch directly into the Raid boss!
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActLaunch})
	snap := w.Snapshot()
	if snap.Zone != protocol.ZoneDungeon || snap.EncounterIndex < data.RaidWingStart || len(snap.Players) != 10 {
		t.Fatalf("expected 10-man Raid launch, got zone=%d enc=%d players=%d", snap.Zone, snap.EncounterIndex, len(snap.Players))
	}

	// 5. Return to hub, leave party, and test /invite 苍羽-风鸣群岛 + ToggleRaid.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdReturnHub})
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActLeave})
	_ = w.DrainProfileUpdates()

	// /invite only reaches real online characters; a made-up "Name-Realm" no longer conjures a fake teammate.
	// Social replies are private direct chats to the sender, never a room broadcast.
	if _, broadcast := w.HandleChat(peer, protocol.ChatMessage{Text: "/invite 苍羽-风鸣群岛"}); broadcast {
		t.Fatal("/invite must not broadcast to the room")
	}
	failed := false
	for _, c := range w.DrainDirectChats() {
		if c.Peer == peer && strings.Contains(c.Msg.Text, "邀请入队失败") {
			failed = true
		}
	}
	if !failed {
		t.Fatal("expected /invite of an offline name to fail with a private reply")
	}
	if up := w.DrainProfileUpdates()[peer]; up.Party != nil && len(up.Party.Members) != 0 {
		t.Fatalf("failed /invite must not add a member, got %+v", up.Party)
	}

	// Convert 5-man party to 10-man Raid mode.
	w.ApplyCommand(peer, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActToggleRaid})
	up = w.DrainProfileUpdates()[peer]
	if up.Party == nil || !up.Party.IsRaid {
		t.Fatalf("expected IsRaid=true after PartyActToggleRaid, got %+v", up.Party)
	}
}
