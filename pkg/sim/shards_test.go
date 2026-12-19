package sim

import (
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func newShardTestWorld(t *testing.T, role uint8, names map[netplay.PeerID]string) *World {
	t.Helper()
	w, err := NewWorld(900, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	if role == RoleHub {
		w.SetRole(RoleHub)
	}
	for _, id := range sortedTestPeers(names) {
		if err := w.AddPlayer(id, names[id], 2); err != nil {
			t.Fatalf("AddPlayer %d: %v", id, err)
		}
	}
	return w
}

func sortedTestPeers(names map[netplay.PeerID]string) []netplay.PeerID {
	var ids []netplay.PeerID
	for id := range names {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func TestHubDungeonEntryMovesOnlyTheActingPlayersParty(t *testing.T) {
	const a, b, c netplay.PeerID = 1, 2, 3
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett", c: "Calder"})
	if _, err := w.players[a].profile.InvitePartyMember("bennett", 0, 10); err != nil {
		t.Fatalf("invite: %v", err)
	}

	// c is not the room's first player, yet in a hub shard it may still enter on its own.
	w.ApplyCommand(c, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 1})
	w.ApplyCommand(a, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	w.Step()

	if w.Zone() != protocol.ZoneHub {
		t.Fatalf("hub shard switched to zone %d; it must never leave the open world", w.Zone())
	}
	ts := w.DrainTransfers()
	if len(ts) != 2 {
		t.Fatalf("got %d transfers, want one per acting player: %+v", len(ts), ts)
	}
	solo, party := ts[0], ts[1]
	if solo.Kind != protocol.ZoneTransferToInstance || len(solo.Peers) != 1 || solo.Peers[0] != c || solo.Spec.Wing != 1 || solo.Spec.Leader != "Calder" {
		t.Fatalf("solo transfer = %+v, want only Calder into wing 1", solo)
	}
	if len(party.Peers) != 2 || party.Peers[0] != a || party.Peers[1] != b || party.Spec.Leader != "Amber" || strings.Join(party.Spec.Members, ",") != "Amber,Bennett" {
		t.Fatalf("party transfer = %+v, want Amber leading Bennett", party)
	}
	if w.DrainTransfers() != nil {
		t.Fatal("DrainTransfers must clear the queue")
	}
	for _, id := range []netplay.PeerID{a, b, c} {
		if !w.TransferPending(id) {
			t.Fatalf("peer %d should be marked as moving", id)
		}
	}
	// A pending mover cannot queue a second instance.
	w.ApplyCommand(a, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 2})
	if got := w.DrainTransfers(); len(got) != 0 {
		t.Fatalf("pending mover queued another transfer: %+v", got)
	}
}

func TestHubPlayersOutsideThePartyStayPut(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	pb := w.players[b]
	pb.x, pb.z = 40, -30
	w.ApplyCommand(a, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	// Recall and a restart request by the instance-bound player must not move anyone else either.
	w.players[a].pendingInput.Flags |= protocol.InputFlagRestart
	w.players[a].hasInput = true
	w.Step()
	if pb.x != 40 || pb.z != -30 {
		t.Fatalf("bystander moved to (%v,%v)", pb.x, pb.z)
	}
	if w.TransferPending(b) {
		t.Fatal("bystander must not be moved into another player's instance")
	}
}

func TestHubDifficultyIsPerPlayer(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	w.ApplyCommand(a, protocol.Command{Kind: protocol.CmdSetDifficulty, Arg: data.DiffHeroic})
	if d, _, _, ok := w.HubPreview(a); !ok || d != data.DiffHeroic {
		t.Fatalf("Amber preview difficulty = %d ok=%v, want heroic", d, ok)
	}
	if d, _, _, _ := w.HubPreview(b); d != data.DiffNormal {
		t.Fatalf("Bennett preview difficulty = %d, want normal: one player's choice leaked to another", d)
	}
	if w.difficulty != data.DiffNormal {
		t.Fatalf("hub room difficulty = %d, want it to stay normal", w.difficulty)
	}
	w.ApplyCommand(a, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	w.ApplyCommand(b, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	ts := w.DrainTransfers()
	if len(ts) != 2 || ts[0].Spec.Difficulty != data.DiffHeroic || ts[1].Spec.Difficulty != data.DiffNormal {
		t.Fatalf("transfers = %+v, want Amber heroic and Bennett normal", ts)
	}
	if w.difficulty != data.DiffNormal {
		t.Fatal("entering must not leave the acting player's difficulty on the hub room")
	}
}

func TestHubPortalIsPerPlayerAndTransferTimesOut(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	pb := w.players[b]
	pb.x, pb.z = HubPortalX, HubPortalZ
	w.Step()
	ts := w.DrainTransfers()
	if len(ts) != 1 || len(ts[0].Peers) != 1 || ts[0].Peers[0] != b {
		t.Fatalf("portal transfers = %+v, want Bennett alone", ts)
	}
	if strings.Contains(w.dirtyProfiles[b], "仅队长") {
		t.Fatal("a hub shard must not ask for the room leader at a portal")
	}
	// The server never moved Bennett: the pending move expires and Bennett can act again.
	for range int(transferTimeoutSec)*w.tickRate + 1 {
		pb.x, pb.z = 0, 8
		w.Step()
	}
	if w.TransferPending(b) {
		t.Fatal("pending transfer should time out")
	}
	w.ApplyCommand(b, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if got := w.DrainTransfers(); len(got) != 1 {
		t.Fatalf("after timeout Bennett should be able to retry, got %+v", got)
	}
	w.CancelTransfer([]netplay.PeerID{b}, "副本服务器已满")
	if w.TransferPending(b) || w.dirtyProfiles[b] != "副本服务器已满" {
		t.Fatalf("CancelTransfer: pending=%v notice=%q", w.TransferPending(b), w.dirtyProfiles[b])
	}
}

func TestInstanceWaitsForPartyThenStartsWithPartyLeader(t *testing.T) {
	const a, b netplay.PeerID = 5, 3
	w, err := NewWorld(901, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	w.SetInstance(InstanceSpec{Wing: 1, Difficulty: data.DiffHeroic, Leader: "Amber", Members: []string{"Amber", "Bennett"}})
	// Bennett's save loads first, so it would be the room leader by seat order.
	if err := w.AddPlayer(b, "Bennett", 2); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		w.Step()
	}
	if !w.InstancePending() {
		t.Fatal("instance must wait for its expected party")
	}
	if w.Snapshot().EncounterSec != 0 {
		t.Fatal("encounter clock must not run while the party assembles")
	}
	if err := w.AddPlayer(a, "Amber", 2); err != nil {
		t.Fatal(err)
	}
	w.Step()
	if w.InstancePending() {
		t.Fatal("instance should start once the whole party is seated")
	}
	if w.LeaderPeer() != a {
		t.Fatalf("instance leader = %d, want the party leader %d", w.LeaderPeer(), a)
	}
	if w.Zone() != protocol.ZoneDungeon || w.EncounterIndex() != 1 || w.difficulty != data.DiffHeroic {
		t.Fatalf("instance run zone=%d wing=%d diff=%d, want dungeon wing 1 heroic", w.Zone(), w.EncounterIndex(), w.difficulty)
	}
}

func TestInstanceStartsWithoutMembersWhoNeverArrive(t *testing.T) {
	w, err := NewWorld(902, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	w.SetInstance(InstanceSpec{Wing: 0, Leader: "Amber", Members: []string{"Amber", "Ghost"}})
	if err := w.AddPlayer(1, "Amber", 2); err != nil {
		t.Fatal(err)
	}
	for range int(instanceAssembleSec)*w.tickRate + 2 {
		w.Step()
	}
	if w.InstancePending() {
		t.Fatal("instance should start after the assembly timeout")
	}
}

func TestDropExpectedStartsTheInstanceWithoutWaiting(t *testing.T) {
	w, err := NewWorld(904, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	w.SetInstance(InstanceSpec{Wing: 0, Leader: "Amber", Members: []string{"Amber", "Bennett", "Calder"}})
	if err := w.AddPlayer(1, "Amber", 2); err != nil {
		t.Fatal(err)
	}
	w.Step()
	if !w.InstancePending() {
		t.Fatal("instance must wait while expected members are missing")
	}
	// Bennett disconnected during the move; Calder is still expected, so the run keeps waiting.
	w.DropExpected(" bennett ")
	w.Step()
	if !w.InstancePending() {
		t.Fatal("dropping one member must keep waiting for the others")
	}
	w.DropExpected("CALDER", "Nobody")
	w.Step()
	if w.InstancePending() {
		t.Fatal("instance should start on the next step once nobody else is expected")
	}
	if w.tick >= uint64(w.secToTicks(instanceAssembleSec)) {
		t.Fatalf("instance started at tick %d, which is the assembly timeout, not the drop", w.tick)
	}
	// Outside a pending instance it is a no-op.
	w.DropExpected("Amber")
	if w.InstancePending() {
		t.Fatal("DropExpected must not revive the assembly")
	}
}

func TestInstanceExitsArePersonalAndPartyReturnIsLeaderGated(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w, err := NewWorld(903, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetFillBots(false)
	w.SetInstance(InstanceSpec{Wing: 0, Leader: "Amber", Members: []string{"Amber", "Bennett"}})
	for id, name := range map[netplay.PeerID]string{a: "Amber", b: "Bennett"} {
		if err := w.AddPlayer(id, name, 2); err != nil {
			t.Fatal(err)
		}
	}
	w.Step()
	if w.InstancePending() {
		t.Fatal("instance should have started")
	}

	// Bennett (not the leader) recalls: only Bennett leaves, at the recall spot, without a leader check.
	w.ApplyCommand(b, protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActRecall})
	ts := w.DrainTransfers()
	if len(ts) != 1 || ts[0].Kind != protocol.ZoneTransferToHub || len(ts[0].Peers) != 1 || ts[0].Peers[0] != b || !ts[0].HasSpot {
		t.Fatalf("recall transfers = %+v, want Bennett alone to a hub spot", ts)
	}
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatal("a personal recall must not end the run for the party")
	}

	// A non-leader cannot send the whole party back.
	w.CancelTransfer([]netplay.PeerID{b}, "")
	w.ApplyCommand(b, protocol.Command{Kind: protocol.CmdReturnHub})
	if got := w.DrainTransfers(); len(got) != 0 {
		t.Fatalf("non-leader party return queued %+v", got)
	}
	w.ApplyCommand(a, protocol.Command{Kind: protocol.CmdReturnHub})
	ts = w.DrainTransfers()
	if len(ts) != 1 || len(ts[0].Peers) != 2 || ts[0].HasSpot {
		t.Fatalf("leader party return = %+v, want both players", ts)
	}
}

func TestInstanceHumanPartyMemberGetsNoBotDouble(t *testing.T) {
	w, err := NewWorld(904, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	w.SetInstance(InstanceSpec{Wing: 0, Leader: "Amber", Members: []string{"Amber", "Bennett"}})
	if err := w.AddPlayer(1, "Amber", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := w.players[1].profile.InvitePartyMember("Bennett", 0, 10); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPlayer(2, "Bennett", 0); err != nil {
		t.Fatal(err)
	}
	w.Step()
	n := 0
	for _, p := range w.players {
		if strings.EqualFold(p.name, "Bennett") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("found %d entities named Bennett, want only the human", n)
	}
}

func TestChannelChatRouting(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})

	out, ok := w.HandleChat(a, protocol.ChatMessage{Text: "/w Bennett meet at the fountain"})
	if !ok || out.Channel != protocol.ChatChannelWhisper || out.Target != "Bennett" || out.Text != "meet at the fountain" || out.Sender != "Amber" {
		t.Fatalf("whisper = %+v", out)
	}
	out, _ = w.HandleChat(a, protocol.ChatMessage{Text: "/w amber hi"})
	if !out.System || out.Target != "Amber" || out.Channel != protocol.ChatChannelWhisper {
		t.Fatalf("self whisper should be a private system reply, got %+v", out)
	}
	out, _ = w.HandleChat(a, protocol.ChatMessage{Text: "/world LFG Spire"})
	if out.Channel != protocol.ChatChannelWorld || out.Text != "LFG Spire" {
		t.Fatalf("world = %+v", out)
	}
	out, _ = w.HandleChat(a, protocol.ChatMessage{Text: "/1 spam"})
	if !out.System || out.Target != "Amber" {
		t.Fatalf("a second world line inside the cooldown should be refused privately, got %+v", out)
	}
	for range int(worldChatCooldownSec)*w.tickRate + 1 {
		w.Step()
	}
	out, _ = w.HandleChat(a, protocol.ChatMessage{Text: "hello", Channel: protocol.ChatChannelWorld})
	if out.Channel != protocol.ChatChannelWorld || out.Text != "hello" || out.System {
		t.Fatalf("explicit world channel = %+v", out)
	}
	out, _ = w.HandleChat(a, protocol.ChatMessage{Text: "/p pull?"})
	if !out.System || out.Target != "Amber" {
		t.Fatalf("party chat without a party should be a private reply, got %+v", out)
	}
	if _, err := w.players[a].profile.InvitePartyMember("Bennett", 0, 10); err != nil {
		t.Fatal(err)
	}
	out, _ = w.HandleChat(b, protocol.ChatMessage{Text: "/p ready"})
	if out.Channel != protocol.ChatChannelParty || out.System {
		t.Fatalf("party member chat = %+v", out)
	}
	if roster := strings.Join(w.PartyRoster(b), ","); roster != "Bennett,Amber" {
		t.Fatalf("Bennett's party roster = %q, want the leader's party", roster)
	}
	out, _ = w.HandleChat(a, protocol.ChatMessage{Text: "plain"})
	if out.Channel != protocol.ChatChannelSay || out.Text != "plain" {
		t.Fatalf("say = %+v", out)
	}
}

func TestHubShardDoesNotAnnounceRoomLeaders(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	clear(w.dirtyProfiles)
	w.RemovePlayer(a)
	if got := w.dirtyProfiles[b]; strings.Contains(got, "队长") {
		t.Fatalf("hub shard announced a leader change to a bystander: %q", got)
	}
	w.players[b].lastActiveTick = 0
	for range int(defaultLeaderIdleSec+1) * w.tickRate {
		w.Step()
	}
	if got := w.dirtyProfiles[b]; strings.Contains(got, "队长") {
		t.Fatalf("hub shard announced an idle leader hand-off: %q", got)
	}
}

func TestStandaloneRoomKeepsRoomWideBehavior(t *testing.T) {
	w := newShardTestWorld(t, RoleStandalone, map[netplay.PeerID]string{1: "Amber"})
	w.SetStartInHub(true)
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if w.Zone() != protocol.ZoneDungeon {
		t.Fatal("a standalone room still switches zones in place")
	}
	if got := w.DrainTransfers(); len(got) != 0 {
		t.Fatalf("standalone room queued transfers %+v", got)
	}
}

// A real party formed by /invite and /accept mirrors every mate into every member's profile, so the member's own profile looks like a party it leads: the SocialHub registry decides who leads, and only the leader takes the party into an instance.
func TestHubAcceptedPartyMemberCannotOpenAnInstance(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	for range 3 {
		w.Step()
	}
	if reply, _ := w.handleSocialChat(w.players[a], "/invite Bennett", "/invite bennett"); !strings.Contains(reply, "发出组队邀请") {
		t.Fatalf("invite reply = %q", reply)
	}
	if reply, _ := w.handleSocialChat(w.players[b], "/accept", "/accept"); !strings.Contains(reply, "已加入") {
		t.Fatalf("accept reply = %q", reply)
	}
	for range 3 {
		w.Step()
	}
	pb := w.players[b]
	if !pb.profile.Party.Active || len(pb.profile.Party.Members) == 0 {
		t.Fatalf("the member's profile must mirror the party: %+v", pb.profile.Party)
	}
	_ = w.DrainTransfers()

	w.ApplyCommand(b, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if got := w.DrainTransfers(); len(got) != 0 {
		t.Fatalf("an accepted party member opened an instance: %+v", got)
	}
	if !strings.Contains(w.dirtyProfiles[b], "只有队长") {
		t.Fatalf("member notice = %q, want the leader-only notice", w.dirtyProfiles[b])
	}
	pb.x, pb.z = HubPortalX, HubPortalZ
	w.Step()
	if got := w.DrainTransfers(); len(got) != 0 {
		t.Fatalf("an accepted party member walking into a portal opened an instance: %+v", got)
	}
	pb.x, pb.z = 0, 8

	w.ApplyCommand(a, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	ts := w.DrainTransfers()
	if len(ts) != 1 || ts[0].Spec.Leader != "Amber" || !slices.Contains(ts[0].Peers, b) {
		t.Fatalf("leader entry = %+v, want Amber leading Bennett", ts)
	}
}

// A party member is not the party leader: entering a dungeon (by command or by walking into a portal) must not split it off into a solo instance, while the leader still takes the whole party in.
func TestHubPartyMemberCannotOpenAnInstance(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	if _, err := w.players[a].profile.InvitePartyMember("Bennett", 0, 10); err != nil {
		t.Fatal(err)
	}

	w.ApplyCommand(b, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if got := w.DrainTransfers(); len(got) != 0 {
		t.Fatalf("party member opened an instance: %+v", got)
	}
	if !strings.Contains(w.dirtyProfiles[b], "只有队长") {
		t.Fatalf("member notice = %q, want the leader-only notice", w.dirtyProfiles[b])
	}
	if w.TransferPending(b) || w.TransferPending(a) {
		t.Fatal("a refused entry must not mark anyone as moving")
	}

	pb := w.players[b]
	pb.x, pb.z = HubPortalX, HubPortalZ
	w.Step()
	if got := w.DrainTransfers(); len(got) != 0 {
		t.Fatalf("party member walking into a portal opened an instance: %+v", got)
	}
	pb.x, pb.z = 0, 8

	w.ApplyCommand(a, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	ts := w.DrainTransfers()
	if len(ts) != 1 || !slices.Equal(ts[0].Peers, []netplay.PeerID{a, b}) || ts[0].Spec.Leader != "Amber" {
		t.Fatalf("leader entry = %+v, want Amber leading Bennett", ts)
	}
}

// A member of a group-finder group whose leader plays on another shard must wait for the leader instead of entering alone.
func TestHubGroupMemberWithRemoteLeaderCannotOpenAnInstance(t *testing.T) {
	const b netplay.PeerID = 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{b: "Bennett"})
	s := w.social()
	s.mu.Lock()
	s.lfg = append(s.lfg, &lfgEntry{key: progression.CanonicalName("Noelle"), name: "Noelle"})
	s.lfgLeaderOf[progression.CanonicalName("Bennett")] = progression.CanonicalName("Noelle")
	s.mu.Unlock()

	w.ApplyCommand(b, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if got := w.DrainTransfers(); len(got) != 0 {
		t.Fatalf("group member opened a solo instance: %+v", got)
	}
	if !strings.Contains(w.dirtyProfiles[b], "队长不在当前分线") {
		t.Fatalf("member notice = %q, want the leader-elsewhere notice", w.dirtyProfiles[b])
	}

	// Once the group is gone the player may enter alone again.
	s.LFGLeave("Noelle")
	w.ApplyCommand(b, protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0})
	if got := w.DrainTransfers(); len(got) != 1 || len(got[0].Peers) != 1 {
		t.Fatalf("solo entry after the group ended = %+v", got)
	}
}

// carriedView is the part of a seated character the carry-over test compares across room moves.
type carriedView struct {
	hp, mana        float64
	stamina, energy float32
	cooldown        int // remaining steps of the ability the test put on cooldown
	potionCD        int
	buffLeft        int // remaining steps of the aegis-shield buff
	partyMembers    int
	questState      uint8
}

func viewCarried(t *testing.T, w *World, peer netplay.PeerID, abilityID, questID string) carriedView {
	t.Helper()
	p := w.players[peer]
	if p == nil {
		t.Fatalf("peer %d is not seated", peer)
	}
	v := carriedView{
		hp:           p.sheet.Value("health"),
		mana:         p.sheet.Value("mana"),
		stamina:      p.stamina,
		energy:       p.energy,
		potionCD:     p.potionCDTicks,
		partyMembers: len(p.profile.Party.Members),
		questState:   p.profile.QuestStateOf(questID),
	}
	if st, ok := p.caster.Status(abilityID); ok {
		v.cooldown = st.Cooldown
	}
	for _, ae := range p.sheet.ActiveEffects() {
		if ae.Name == "aegis-shield" {
			v.buffLeft = ae.Remaining
		}
	}
	return v
}

// Moving between a hub shard and an instance (both ways) keeps HP, mana, stamina, energy, cooldowns, buffs, the party and quest progress: the server captures CaptureCarry when the source world removes the character and applies it after the destination world loaded the save. Starting the instance run must not refill the party either.
func TestCarryStateSurvivesHubToInstanceAndBack(t *testing.T) {
	const peer netplay.PeerID = 7
	queue := progression.NewSaveQueue(progression.NewMemoryStore())
	ops := NewLiveOpsHub()
	newWorld := func(id uint64) *World {
		w, err := NewWorld(id, DefaultTickRate)
		if err != nil {
			t.Fatalf("NewWorld: %v", err)
		}
		w.SetFillBots(false)
		w.SetStore(queue)
		w.SetLiveOpsHub(ops)
		return w
	}

	hub := newWorld(950)
	hub.SetRole(RoleHub)
	if err := hub.AddPlayer(peer, "Amber", 0); err != nil {
		t.Fatal(err)
	}
	p := hub.players[peer]
	if _, err := p.profile.InvitePartyMember("Bennett", 1, 10); err != nil {
		t.Fatalf("invite: %v", err)
	}
	questIdx, questID := -1, ""
	for i, q := range hub.bundle.Quests.Quests {
		// enter-spire completes the moment the instance starts, so it would not stay Active across the hop.
		if q.ID == "enter-spire" {
			continue
		}
		if _, err := p.profile.AcceptQuest(i); err == nil {
			questIdx, questID = i, q.ID
			break
		}
	}
	if questIdx < 0 {
		t.Fatal("no quest could be accepted on a fresh character")
	}
	// Wounded, drained, with a skill on cooldown, a potion cooldown and a timed shield.
	_ = p.sheet.SetBase("health", p.maxHealth*0.4)
	_ = p.sheet.SetBase("mana", p.maxMana*0.3)
	p.stamina, p.energy, p.potionCDTicks = 33, 77, 240
	st := p.caster.Snapshot()
	abilityID := ""
	for i := range st.Abilities {
		if s, ok := p.caster.Status(st.Abilities[i].ID); ok && s.CooldownTotal > 60 && s.Charges == s.MaxCharges {
			st.Abilities[i].Cooldown = s.CooldownTotal - 10
			abilityID = st.Abilities[i].ID
			break
		}
	}
	if abilityID == "" {
		t.Fatal("no ability with a cooldown in the class kit")
	}
	if err := p.caster.Restore(&st); err != nil {
		t.Fatal(err)
	}
	shield := hub.bundle.Effects["aegis-shield"]
	shield.Steps = 120
	if _, err := p.sheet.Apply("peer-7", shield); err != nil {
		t.Fatal(err)
	}
	before := viewCarried(t, hub, peer, abilityID, questID)
	if before.cooldown <= 0 || before.buffLeft != 120 || before.partyMembers == 0 || before.questState != protocol.QuestStateActive {
		t.Fatalf("test setup did not take: %+v", before)
	}

	// Hub -> instance: the hub world removes Amber (final save queued), the instance loads the save and applies the carry.
	carry, ok := hub.CaptureCarry(peer)
	if !ok {
		t.Fatal("CaptureCarry refused a seated human")
	}
	hub.RemovePlayer(peer)
	inst := newWorld(951)
	inst.SetInstance(InstanceSpec{Wing: 0, Leader: "Amber", Members: []string{"Amber"}})
	if err := inst.AddPlayer(peer, "Amber", 0); err != nil {
		t.Fatal(err)
	}
	if !inst.ApplyCarry(peer, carry) {
		t.Fatal("ApplyCarry refused the same character")
	}
	inst.Step() // the whole party is seated: the run starts this step
	if inst.InstancePending() || inst.Zone() != protocol.ZoneDungeon {
		t.Fatal("instance run should have started")
	}
	in := viewCarried(t, inst, peer, abilityID, questID)
	assertCarried(t, "hub -> instance", before, in, 2)

	// Instance -> hub.
	carry, _ = inst.CaptureCarry(peer)
	inst.RemovePlayer(peer)
	back := newWorld(952)
	back.SetRole(RoleHub)
	if err := back.AddPlayer(peer, "Amber", 0); err != nil {
		t.Fatal(err)
	}
	if !back.ApplyCarry(peer, carry) {
		t.Fatal("ApplyCarry refused the same character")
	}
	assertCarried(t, "instance -> hub", in, viewCarried(t, back, peer, abilityID, questID), 0)

	// A carry never lands on another character.
	if err := back.AddPlayer(8, "Bennett", 1); err != nil {
		t.Fatal(err)
	}
	if back.ApplyCarry(8, carry) {
		t.Fatal("ApplyCarry applied Amber's state to Bennett")
	}
}

func assertCarried(t *testing.T, leg string, want, got carriedView, stepSlack int) {
	t.Helper()
	near := func(a, b float64) bool { return a-b < 1 && b-a < 1 }
	if !near(got.hp, want.hp) || !near(got.mana, want.mana) {
		t.Fatalf("%s: hp/mana = %.1f/%.1f, want %.1f/%.1f", leg, got.hp, got.mana, want.hp, want.mana)
	}
	if got.stamina != want.stamina || got.energy != want.energy {
		t.Fatalf("%s: stamina/energy = %.1f/%.1f, want %.1f/%.1f", leg, got.stamina, got.energy, want.stamina, want.energy)
	}
	if got.cooldown < want.cooldown-stepSlack || got.cooldown > want.cooldown || got.potionCD < want.potionCD-stepSlack || got.potionCD > want.potionCD {
		t.Fatalf("%s: cooldown/potion = %d/%d, want %d/%d", leg, got.cooldown, got.potionCD, want.cooldown, want.potionCD)
	}
	if got.buffLeft < want.buffLeft-stepSlack || got.buffLeft > want.buffLeft {
		t.Fatalf("%s: shield buff left = %d, want %d", leg, got.buffLeft, want.buffLeft)
	}
	if got.partyMembers != want.partyMembers || got.questState != want.questState {
		t.Fatalf("%s: party members %d quest state %d, want %d and %d", leg, got.partyMembers, got.questState, want.partyMembers, want.questState)
	}
}

// A session leaving the world (disconnect, duplicate login, room move) cancels its live trade on both sides without moving anything.
func TestEndSessionActionsCancelsTheLiveTrade(t *testing.T) {
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{1: "Amber", 2: "Bennett"})
	a, b := w.players[1], w.players[2]
	a.profile.Gold, b.profile.Gold = 500, 100
	open := protocol.TradeActOpenPartnerBase + uint8(len(CrossRealmTraders))
	w.handleTradeAction(a, open)
	w.handleTradeAction(b, open)
	w.handleTradeAction(a, protocol.TradeActAddGold200)
	w.handleTradeAction(a, protocol.TradeActLock)
	if a.trade == nil || !a.trade.active || b.trade == nil || !b.trade.active || b.trade.partnerGold != 200 {
		t.Fatalf("trade did not start: %+v / %+v", a.trade, b.trade)
	}
	w.EndSessionActions(1)
	if a.trade != nil || b.trade != nil {
		t.Fatal("the leaving session's trade must end on both sides")
	}
	if a.profile.Gold != 500 || b.profile.Gold != 100 {
		t.Fatalf("cancelling moved gold: %d / %d", a.profile.Gold, b.profile.Gold)
	}
	if !hasReason(w.dirtyProfiles[2], protocol.ReasonDomainTrade, protocol.TradeFailPartnerLeft) {
		t.Fatalf("partner notice = %q", w.dirtyProfiles[2])
	}
}

// The spawn fan places some newcomers of a busy hub shard inside a dungeon portal; once seated they must stand outside every portal, so nobody is pulled into an instance on their first tick (or bounced straight back into one when they return from it).
func TestSettleHubArrivalKeepsNewcomersOutOfPortals(t *testing.T) {
	names := map[netplay.PeerID]string{}
	for i := range 16 {
		names[netplay.PeerID(i+1)] = "Hub" + string(rune('A'+i))
	}
	w := newShardTestWorld(t, RoleHub, names)
	inside := 0
	for id := range names {
		if p := w.players[id]; insideHubPortal(p.x, p.z, 0) {
			inside++
		}
	}
	if inside == 0 {
		t.Fatal("no spawn slot of a 16-player hub lies inside a portal; this test no longer covers the case it guards")
	}
	for id := range names {
		w.SettleHubArrival(id)
		if p := w.players[id]; insideHubPortal(p.x, p.z, 0) {
			t.Fatalf("%s still inside a portal at (%.1f, %.1f)", p.name, p.x, p.z)
		}
	}
	for range 3 * DefaultTickRate {
		w.Step()
	}
	if moves := w.DrainTransfers(); len(moves) != 0 {
		t.Fatalf("settled newcomers were sent into instances: %+v", moves)
	}
}
