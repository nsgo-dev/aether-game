package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func newLeaderTestWorld(t *testing.T, peers ...netplay.PeerID) *World {
	t.Helper()
	w, err := NewWorld(700, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(false)
	for i, id := range peers {
		if err := w.AddPlayer(id, []string{"队长", "队员", "旅人", "路人"}[i], 2); err != nil {
			t.Fatalf("AddPlayer %d: %v", id, err)
		}
	}
	return w
}

func TestNonLeaderCannotTriggerRoomWideInstanceActions(t *testing.T) {
	const leader, member netplay.PeerID = 1, 2
	w := newLeaderTestWorld(t, leader, member)
	m := w.players[member]

	for _, arg := range []uint8{0, protocol.InstanceActEnterRaidBase, protocol.InstanceActEnterRaidResumeBase} {
		w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: arg})
		if w.Zone() != protocol.ZoneHub {
			t.Fatalf("non-leader instance action %d moved the room into zone %d", arg, w.Zone())
		}
		if got := w.dirtyProfiles[member]; !hasReason(got, protocol.ReasonDomainParty, protocol.PartyFailNotLeader) {
			t.Fatalf("instance action %d notice = %q, want the party not-leader reason", arg, got)
		}
	}
	// Personal instance actions (keystone selection) stay available to everyone.
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: protocol.InstanceActSelectKeyBase + 5})
	if got := w.dirtyProfiles[member]; hasReason(got, protocol.ReasonDomainParty, protocol.PartyFailNotLeader) {
		t.Fatal("keystone selection is personal and must not require the leader")
	}

	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActLaunch})
	if w.Zone() != protocol.ZoneHub {
		t.Fatal("non-leader PartyActLaunch must not move the room")
	}

	// A non-leader whose LFG queue pops cannot accept for the whole room; its queue is cleared.
	m.queue = lfgQueueState{state: protocol.QueueStateReady, wing: 1}
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActAccept})
	if w.Zone() != protocol.ZoneHub || m.queue.state != protocol.QueueStateIdle {
		t.Fatalf("non-leader queue accept: zone=%d queue=%d, want hub and idle", w.Zone(), m.queue.state)
	}

	// Leader opens a dungeon; non-leader may not pull the room back by recall, fast travel, waypoint or homestone.
	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatalf("leader should enter the dungeon, zone=%d", w.Zone())
	}
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall})
	if w.Zone() != protocol.ZoneDungeon || m.recallCDTicks != 0 {
		t.Fatalf("non-leader recall: zone=%d recallCD=%d, want dungeon and no cooldown burned", w.Zone(), m.recallCDTicks)
	}
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActFastTravelBase})
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatal("non-leader fast travel must not return the room to the hub")
	}
	wp := world.Waypoints[0]
	m.profile.UnlockedWaypoints[wp.ID] = true
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdTeleportWaypoint, Arg: 0})
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatal("non-leader waypoint teleport must not return the room to the hub")
	}
	if err := m.profile.AddBagItemStrict("crystal-hearth", 1); err != nil {
		t.Fatalf("AddBagItemStrict: %v", err)
	}
	slot := -1
	for i := range m.profile.Bag.Len() {
		if m.profile.Bag.Slot(i).Item == "crystal-hearth" {
			slot = i
			break
		}
	}
	if slot < 0 {
		t.Fatal("crystal-hearth not found in bag")
	}
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: uint8(slot)})
	if w.Zone() != protocol.ZoneDungeon || m.profile.Bag.Slot(slot).Item != "crystal-hearth" {
		t.Fatalf("non-leader homestone: zone=%d item=%q, want dungeon and stone kept", w.Zone(), m.profile.Bag.Slot(slot).Item)
	}
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdInstanceAction, Arg: protocol.InstanceActNextBoss})
	if got := w.dirtyProfiles[member]; !hasReason(got, protocol.ReasonDomainParty, protocol.PartyFailNotLeader) {
		t.Fatalf("non-leader NextBoss notice = %q, want the party not-leader reason", got)
	}

	w.ApplyCommand(leader, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall})
	if w.Zone() != protocol.ZoneHub {
		t.Fatal("leader recall should return the room to the hub")
	}
	// In the hub, recall only moves the caller, so non-leaders may use it.
	w.ApplyCommand(member, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall})
	if m.recallCDTicks == 0 {
		t.Fatal("non-leader recall inside the hub should be allowed")
	}
}

func TestLeaderSuccessionFollowsJoinOrderNotPeerID(t *testing.T) {
	w := newLeaderTestWorld(t, 5, 9, 3)
	if w.LeaderPeer() != 5 {
		t.Fatalf("first joiner should lead, got %d", w.LeaderPeer())
	}
	w.RemovePlayer(5)
	if w.LeaderPeer() != 9 {
		t.Fatalf("leadership must pass to the earliest-joined remaining human (9), got %d", w.LeaderPeer())
	}
	if !strings.Contains(w.dirtyProfiles[3], "队长已移交") {
		t.Fatalf("room should be notified of the new leader, got %q", w.dirtyProfiles[3])
	}
}

func TestIdleLeaderTransfersToEarliestActiveHuman(t *testing.T) {
	w := newLeaderTestWorld(t, 1, 2, 3)
	w.leaderIdleSec = 2
	steps := 3 * w.tickRate
	for i := range steps {
		// Player 3 keeps playing; 1 (leader) and 2 stay idle apart from heartbeat inputs.
		w.ApplyInput(1, protocol.Input{})
		w.ApplyInput(2, protocol.Input{})
		w.ApplyInput(3, protocol.Input{MoveX: 1, Yaw: float32(i) * 0.05})
		w.Step()
	}
	if w.LeaderPeer() != 3 {
		t.Fatalf("idle leader should hand over to the only active human 3, got %d", w.LeaderPeer())
	}

	// An active leader keeps leadership.
	w2 := newLeaderTestWorld(t, 1, 2)
	w2.leaderIdleSec = 2
	for range 3 * w2.tickRate {
		w2.ApplyCommand(1, protocol.Command{Kind: protocol.CmdSortBag})
		w2.ApplyInput(2, protocol.Input{MoveZ: 1})
		w2.Step()
	}
	if w2.LeaderPeer() != 1 {
		t.Fatalf("active leader must keep leadership, got %d", w2.LeaderPeer())
	}
}

func TestLeaderChatCommand(t *testing.T) {
	const leader, member netplay.PeerID = 1, 2
	w := newLeaderTestWorld(t, leader, member)

	out, ok := w.HandleChat(member, protocol.ChatMessage{Text: "/leader"})
	if !ok || !out.System || !strings.Contains(out.Text, "队长") || !strings.Contains(out.Text, w.players[leader].name) {
		t.Fatalf("/leader should show the current leader, got %+v ok=%v", out, ok)
	}
	if out, _ := w.HandleChat(member, protocol.ChatMessage{Text: "/leader 队员"}); w.LeaderPeer() != leader || !strings.Contains(out.Text, "仅队长") {
		t.Fatalf("non-leader must not transfer leadership: leader=%d reply=%q", w.LeaderPeer(), out.Text)
	}
	if out, _ := w.HandleChat(leader, protocol.ChatMessage{Text: "/leader nobody"}); w.LeaderPeer() != leader || !strings.Contains(out.Text, "找不到") {
		t.Fatalf("unknown target must be reported: leader=%d reply=%q", w.LeaderPeer(), out.Text)
	}
	if out, _ := w.HandleChat(leader, protocol.ChatMessage{Text: "/LEADER 队员"}); w.LeaderPeer() != member || !out.System {
		t.Fatalf("leader should hand over to 队员: leader=%d reply=%+v", w.LeaderPeer(), out)
	}
	if help, _ := w.HandleChat(member, protocol.ChatMessage{Text: "/help"}); !strings.Contains(help.Text, "/leader") {
		t.Fatalf("/help should list /leader, got %q", help.Text)
	}
}

func TestNonLeaderPortalNoticeIsThrottled(t *testing.T) {
	const leader, member netplay.PeerID = 1, 2
	w := newLeaderTestWorld(t, leader, member)
	m := w.players[member]
	m.x, m.z = HubPortalX, HubPortalZ

	w.Step()
	if w.Zone() != protocol.ZoneHub {
		t.Fatal("non-leader standing in a portal must not move the room")
	}
	first := m.portalNoticeTick
	if first == 0 {
		t.Fatal("non-leader in a portal should be told only the leader can enter")
	}
	for range w.tickRate {
		m.x, m.z = HubPortalX, HubPortalZ
		w.Step()
	}
	if m.portalNoticeTick != first {
		t.Fatalf("portal notice must be throttled within %vs: first=%d now=%d", portalNoticeIntervalSec, first, m.portalNoticeTick)
	}
	for range 3 * w.tickRate {
		m.x, m.z = HubPortalX, HubPortalZ
		w.Step()
	}
	if m.portalNoticeTick == first {
		t.Fatal("portal notice should repeat after the throttle interval")
	}
}

func TestPetDamageRespectsTownSafeZone(t *testing.T) {
	w := newLeaderTestWorld(t, 1)
	p := w.players[1]

	var mob *wildMobState
	for _, m := range w.wildMobs {
		if m.respawnTicks == 0 && m.sheet.Value("health") > 0 && !w.inTownSafePoint(m.x, m.z) {
			mob = m
			break
		}
	}
	if mob == nil {
		t.Fatal("no live wild mob outside town")
	}
	hpBefore := mob.sheet.Value("health")

	// Owner inside town: pets deal nothing even when the attacker stands next to the mob.
	p.x, p.z = 0, 0
	if _, _, hit := w.applyPetDamageToTarget(p, mob.entityID, 50, "pet", mob.x+1, mob.z, protocol.ElementNone); hit {
		t.Fatal("pet damage must be blocked while the owner is in the town safe zone")
	}
	// Owner outside but the attacker inside town: still blocked.
	p.x, p.z = mob.x+1, mob.z
	if _, _, hit := w.applyPetDamageToTarget(p, mob.entityID, 50, "pet", 0, 0, protocol.ElementNone); hit {
		t.Fatal("pet damage must be blocked while the attacker is in the town safe zone")
	}
	if got := mob.sheet.Value("health"); got != hpBefore {
		t.Fatalf("blocked pet attacks changed mob HP %v -> %v", hpBefore, got)
	}
	// Both outside town: damage applies.
	if _, _, hit := w.applyPetDamageToTarget(p, mob.entityID, 50, "pet", mob.x+1, mob.z, protocol.ElementNone); !hit || mob.sheet.Value("health") >= hpBefore {
		t.Fatalf("pet damage outside town should apply: hit=%v hp=%v", hit, mob.sheet.Value("health"))
	}
}
