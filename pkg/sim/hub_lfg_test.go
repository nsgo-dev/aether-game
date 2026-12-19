package sim

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Players queueing in the same hub shard are strangers who enter dungeons per party, so they group through the cross-room finder and the found group moves into one instance together.
func TestHubLFGGroupsSameShardPlayersIntoOneInstance(t *testing.T) {
	const tank, healer netplay.PeerID = 1, 2
	w := newSharedWorld(t, 940, progression.NewMemoryStore(), NewLiveOpsHub())
	w.SetFillBots(false)
	w.SetRole(RoleHub)
	if err := w.AddPlayer(tank, "Velora", 0); err != nil {
		t.Fatalf("AddPlayer tank: %v", err)
	}
	if err := w.AddPlayer(healer, "Seren", 1); err != nil {
		t.Fatalf("AddPlayer healer: %v", err)
	}
	stepSecond(w)

	w.ApplyCommand(tank, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.PackQueueJoin(protocol.QueueWingRandom, data.DiffNormal, protocol.QueueRoleTank)})
	if w.players[tank].queue.state != protocol.QueueStateSearching {
		t.Fatalf("tank must be searching, got state %d", w.players[tank].queue.state)
	}
	w.ApplyCommand(healer, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.PackQueueJoin(protocol.QueueWingRandom, data.DiffNormal, protocol.QueueRoleHealer)})
	if st := w.players[healer].queue.state; st != protocol.QueueStateIdle {
		t.Fatalf("healer in the same hub must join the tank's open group instead of searching alone, got state %d", st)
	}
	members, _ := w.social().LFGGroup("Velora")
	if len(members) != 1 || members[0].Name != "Seren" || !members[0].Human {
		t.Fatalf("tank's group = %+v, want the healer as a real member", members)
	}
	if tr, ok := w.social().Transfer("Seren"); ok {
		t.Fatalf("a member already in the leader's shard must not be sent anywhere, got %+v", tr)
	}

	var ready bool
	for range 40 {
		stepSecond(w)
		if w.players[tank].queue.state == protocol.QueueStateReady {
			ready = true
			break
		}
	}
	if !ready {
		t.Fatal("tank's group never reached the ready check")
	}
	if !slices.ContainsFunc(w.players[tank].queue.matched, func(m progression.PartyMemberRecord) bool { return m.Human && m.Name == "Seren" }) {
		t.Fatalf("matched squad must hold the real healer, got %+v", w.players[tank].queue.matched)
	}
	_ = w.DrainTransfers()

	w.ApplyCommand(tank, protocol.Command{Kind: protocol.CmdQueueAction, Arg: protocol.QueueActAccept})
	ts := w.DrainTransfers()
	if len(ts) != 1 || ts[0].Kind != protocol.ZoneTransferToInstance {
		t.Fatalf("accepting must queue one instance transfer, got %+v", ts)
	}
	if !slices.Equal(ts[0].Peers, []netplay.PeerID{tank, healer}) {
		t.Fatalf("instance transfer peers = %v, want the tank and the matched healer", ts[0].Peers)
	}
	if w.Zone() != protocol.ZoneHub {
		t.Fatalf("hub shard must stay in the open world, got zone %d", w.Zone())
	}
}

// Without the finder, two searching strangers in one hub would both pop a ready check for the same rolled wing; the hub must not pair them.
func TestHubDoesNotPairUnrelatedCoQueuers(t *testing.T) {
	const a, b netplay.PeerID = 1, 2
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{a: "Amber", b: "Bennett"})
	w.players[a].queue = lfgQueueState{state: protocol.QueueStateSearching}
	w.players[b].queue = lfgQueueState{state: protocol.QueueStateSearching}
	w.promoteQueueToReady(w.players[a])
	if w.players[a].queue.state != protocol.QueueStateReady {
		t.Fatal("the promoted player must reach the ready check")
	}
	if w.players[b].queue.state != protocol.QueueStateSearching {
		t.Fatalf("an unrelated co-queuer in a hub must keep searching, got state %d", w.players[b].queue.state)
	}
}

// ---- role finder (solo tank / healer / DPS queue across hub shards) ----

type roleFinderRig struct {
	hub    *LiveOpsHub
	social *SocialHub
	now    time.Time
	w1, w2 *World
	peers  map[string]netplay.PeerID
}

// newRoleFinderRig seats the players named in room1 into hub shard "room-1" and those in room2 into hub shard "room-2"; both share one LiveOpsHub.
func newRoleFinderRig(t *testing.T, room1, room2 []string) *roleFinderRig {
	t.Helper()
	r := &roleFinderRig{hub: NewLiveOpsHub(), now: time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC), peers: map[string]netplay.PeerID{}}
	r.social = r.hub.Social()
	r.social.SetClock(func() time.Time { return r.now })
	store := progression.NewMemoryStore()
	peer := netplay.PeerID(1)
	for i, names := range [][]string{room1, room2} {
		w := newSharedWorld(t, uint64(971+i), store, r.hub)
		w.SetFillBots(false)
		w.SetRole(RoleHub)
		w.SetRoomTag(fmt.Sprintf("room-%d", i+1))
		for _, n := range names {
			if err := w.AddPlayer(peer, n, 1); err != nil {
				t.Fatal(err)
			}
			r.peers[n] = peer
			peer++
		}
		if i == 0 {
			r.w1 = w
		} else {
			r.w2 = w
		}
	}
	return r
}

func (r *roleFinderRig) join(t *testing.T, name string, roles, wing, diff uint8) {
	t.Helper()
	if err := r.social.RoleQueueJoin(name, 0, 20, roles, wing, diff); err != nil {
		t.Fatalf("%s join: %v", name, err)
	}
}

func (r *roleFinderRig) status(name string) protocol.RoleQueueView {
	v, _ := r.social.RoleQueueStatus(name)
	return v
}

const (
	qT = protocol.QueueRoleTank
	qH = protocol.QueueRoleHealer
	qD = protocol.QueueRoleDPS
)

func TestRoleFinderFormsOneTankOneHealerThreeDPSAcrossShards(t *testing.T) {
	r := newRoleFinderRig(t, []string{"Tove", "Hale", "Dax"}, []string{"Dree", "Dune", "Flex"})
	diff := uint8(data.DiffHeroic)
	// Flex offers every role; the matcher must still form 1 tank, 1 healer and 3 DPS.
	r.join(t, "Tove", qT, 0, diff)
	r.join(t, "Hale", qH|qD, 0, diff)
	r.join(t, "Dax", qD, 0, diff)
	r.join(t, "Dree", qD, 0, diff)
	r.social.StepRoleFinder()
	if v := r.status("Dax"); v.State != protocol.RoleQueueQueued || v.Queued != [3]uint16{1, 1, 3} {
		t.Fatalf("four players must still be queued, Dax sees %+v", v)
	}
	r.now = r.now.Add(40 * time.Second)
	r.join(t, "Flex", qT|qH|qD, protocol.QueueWingRandom, diff)
	r.social.StepRoleFinder()
	roles := map[uint8]int{}
	for _, n := range []string{"Tove", "Hale", "Dax", "Dree", "Flex"} {
		v := r.status(n)
		if v.State != protocol.RoleQueueProposal || v.ProposalSize != 5 || v.Wing != 0 || v.Difficulty != diff || v.ProposalLeft != 30 {
			t.Fatalf("%s view = %+v, want a 5-player proposal for wing 0", n, v)
		}
		roles[v.AssignedRole]++
	}
	if roles[0] != 1 || roles[1] != 1 || roles[2] != 3 {
		t.Fatalf("assigned roles = %v, want 1 tank, 1 healer, 3 DPS", roles)
	}
	if r.status("Tove").AssignedRole != 0 || r.status("Hale").AssignedRole != 1 || r.status("Flex").AssignedRole != 2 {
		t.Fatal("the single-role tank and the healer must keep their roles, so the flexible player fills DPS")
	}
	if r.status("Dune").State != 0 {
		t.Fatal("a player who never queued must not be in the group")
	}
	for _, n := range []string{"Tove", "Hale", "Dax", "Dree", "Flex"} {
		if err := r.social.RoleQueueAnswer(n, true); err != nil {
			t.Fatal(err)
		}
	}
	// Everyone accepted: a real party led by the tank (in hub shard room-1), and the room-2 members are sent to room-1.
	if r.social.PartyLeaderName("Flex") != "Tove" || len(r.social.PartyMates("Tove")) != 4 {
		t.Fatalf("party leader %q with %d mates", r.social.PartyLeaderName("Flex"), len(r.social.PartyMates("Tove")))
	}
	if v := r.status("Dree"); v.State != protocol.RoleQueueForming {
		t.Fatalf("Dree after all accepted = %+v", v)
	}
	for _, n := range []string{"Dree", "Flex"} {
		if tr, ok := r.social.Transfer(n); !ok || tr.Tag != "room-1" {
			t.Fatalf("%s transfer = %+v %v, want room-1", n, tr, ok)
		}
	}
	if _, ok := r.social.Transfer("Dax"); ok {
		t.Fatal("members already in the leader's shard must not be moved")
	}
	// The leader's shard waits for the travellers, then moves all five into one fresh instance.
	stepSecond(r.w1)
	if len(r.w1.shard.transfers) != 0 {
		t.Fatal("the instance must wait for the members still travelling")
	}
	for _, n := range []string{"Dree", "Flex"} {
		if err := r.w1.AddPlayer(r.peers[n], n, 1); err != nil {
			t.Fatal(err)
		}
		r.w2.RemovePlayer(r.peers[n])
	}
	stepSecond(r.w1)
	if len(r.w1.shard.transfers) != 1 {
		t.Fatalf("instance transfers = %d, want 1", len(r.w1.shard.transfers))
	}
	tr := r.w1.shard.transfers[0]
	if tr.Kind != protocol.ZoneTransferToInstance || len(tr.Peers) != 5 || !tr.Spec.ForceFiveMan || tr.Spec.Wing != 0 || tr.Spec.Difficulty != diff || tr.Spec.Leader != "Tove" {
		t.Fatalf("instance transfer = %+v", tr)
	}
	// The recorded waits feed the estimate the client shows: Tove waited 40 s.
	r.join(t, "Dune", qT, 1, diff)
	if v := r.status("Dune"); v.EstWaitSec != 40 || v.State != protocol.RoleQueueQueued {
		t.Fatalf("Dune's estimate = %+v, want the recent tank wait of 40 s", v)
	}
}

func TestRoleFinderDeclineRequeuesOthersAndLocksOutTheDecliner(t *testing.T) {
	r := newRoleFinderRig(t, []string{"Tove", "Hale", "Dax"}, []string{"Dree", "Dune"})
	r.join(t, "Tove", qT, 1, 0)
	r.now = r.now.Add(10 * time.Second)
	for _, n := range []string{"Hale", "Dax", "Dree", "Dune"} {
		roles := qD
		if n == "Hale" {
			roles = qH
		}
		r.join(t, n, roles, 1, 0)
	}
	r.social.StepRoleFinder()
	_ = r.social.RoleQueueAnswer("Tove", true)
	_ = r.social.RoleQueueAnswer("Hale", true)
	if err := r.social.RoleQueueAnswer("Dune", false); err != nil {
		t.Fatal(err)
	}
	// The accepters and the members who had not answered are back in the queue with their original wait; the decliner is locked out.
	for _, n := range []string{"Tove", "Hale", "Dax", "Dree"} {
		if v := r.status(n); v.State != protocol.RoleQueueQueued || v.LockoutSec != 0 {
			t.Fatalf("%s after the decline = %+v, want queued without a lockout", n, v)
		}
	}
	if v := r.status("Tove"); v.WaitedSec != 10 {
		t.Fatalf("Tove's wait = %d, want the original 10 s kept", v.WaitedSec)
	}
	if v := r.status("Dune"); v.State != 0 || v.LockoutSec != 60 {
		t.Fatalf("Dune after declining = %+v, want a 60 s lockout", v)
	}
	if err := r.social.RoleQueueJoin("Dune", 0, 20, qD, 1, 0); err == nil {
		t.Fatal("a decliner must not requeue during the lockout")
	}
	r.social.StepRoleFinder()
	if r.status("Tove").State != protocol.RoleQueueQueued {
		t.Fatal("four players cannot form a group")
	}
	r.now = r.now.Add(61 * time.Second)
	r.join(t, "Dune", qD, 1, 0)
	r.social.StepRoleFinder()
	if v := r.status("Dune"); v.State != protocol.RoleQueueProposal {
		t.Fatalf("after the lockout Dune = %+v, want a new proposal", v)
	}
}

func TestRoleFinderProposalTimesOut(t *testing.T) {
	r := newRoleFinderRig(t, []string{"Tove", "Hale", "Dax", "Dree", "Dune"}, nil)
	r.join(t, "Tove", qT, 2, data.DiffMythic)
	r.join(t, "Hale", qH, 2, data.DiffMythic)
	for _, n := range []string{"Dax", "Dree", "Dune"} {
		r.join(t, n, qD, 2, data.DiffMythic)
	}
	r.social.StepRoleFinder()
	for _, n := range []string{"Tove", "Hale", "Dax", "Dree"} {
		_ = r.social.RoleQueueAnswer(n, true)
	}
	r.now = r.now.Add(29 * time.Second)
	r.social.StepRoleFinder()
	if r.status("Dune").State != protocol.RoleQueueProposal {
		t.Fatal("the ready check lasts 30 s")
	}
	r.now = r.now.Add(2 * time.Second)
	r.social.StepRoleFinder()
	if v := r.status("Dune"); v.State != 0 || v.LockoutSec == 0 {
		t.Fatalf("a member who never answered = %+v, want a lockout", v)
	}
	if v := r.status("Tove"); v.State != protocol.RoleQueueQueued {
		t.Fatalf("an accepter after the timeout = %+v, want requeued", v)
	}
}

func TestRoleFinderRulesAndChatCommands(t *testing.T) {
	r := newRoleFinderRig(t, []string{"Tove", "Hale"}, nil)
	if err := r.social.RoleQueueJoin("Tove", 0, 20, 0, 0, 0); err == nil {
		t.Fatal("no roles must be refused")
	}
	if err := r.social.RoleQueueJoin("Tove", 0, 20, qT, 0, data.DiffAscent); err == nil {
		t.Fatal("keystone runs group with their own key, not through the role finder")
	}
	if err := r.social.RoleQueueJoin("Nobody", 0, 20, qT, 0, 0); err == nil {
		t.Fatal("an offline player cannot queue")
	}
	if _, err := r.social.InviteToParty("Tove", "Hale"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.social.RespondPartyInvite("Hale", 0, 10, true); err != nil {
		t.Fatal(err)
	}
	if err := r.social.RoleQueueJoin("Hale", 0, 20, qH, 0, 0); err == nil {
		t.Fatal("the role finder is for solo players")
	}
	r.social.LeavePlayerParty("Hale")
	// Chat: /lfg join <roles> [wing] [difficulty] and /lfg leave.
	p := r.w1.players[r.peers["Hale"]]
	reply, _ := r.w1.handleSocialChat(p, "/lfg join hd 2 1", "/lfg join hd 2 1")
	v := r.status("Hale")
	if v.State != protocol.RoleQueueQueued || v.Roles != qH|qD || v.Wing != 1 || v.Difficulty != 1 {
		t.Fatalf("/lfg join -> %q, view %+v", reply, v)
	}
	r.w1.handleSocialChat(p, "/lfg leave", "/lfg leave")
	if r.status("Hale").State != 0 {
		t.Fatal("/lfg leave must leave the queue")
	}
	// The SocialCmd path packs wing, difficulty and roles.
	cmd := protocol.SocialCmd{Op: protocol.SocialOpRoleQueueJoin, A: protocol.PackRoleQueueJoin(2, data.DiffHeroic, qT)}
	if _, err := r.w1.handleRoleQueueCmd(p, cmd); err != nil {
		t.Fatal(err)
	}
	if v := r.status("Hale"); v.Wing != 2 || v.Difficulty != data.DiffHeroic || v.Roles != qT {
		t.Fatalf("packed join = %+v", v)
	}
	// The status reaches the client in the profile's social extension.
	stepSecond(r.w1)
	ext := r.w1.buildSocialExt(p)
	raw, ok := protocol.ExtGet(ext, protocol.ExtTagRoleQueue)
	if !ok {
		t.Fatal("the role queue view must be in the social extension")
	}
	if got, err := protocol.DecodeRoleQueue(raw); err != nil || got.State != protocol.RoleQueueQueued || got.EstWaitSec != protocol.RoleQueueWaitUnknown {
		t.Fatalf("decoded view = %+v, %v", got, err)
	}
}
