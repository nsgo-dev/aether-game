package sim

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// mailItemCount is how many of itemID letter m carries across all its attachments.
func mailItemCount(m progression.MailRecord, itemID string) int {
	n := 0
	for _, it := range m.Attachments() {
		if it.ItemID == itemID {
			n += int(it.Count)
		}
	}
	return n
}

// sixMailItems are six distinct stackable items for multi-attachment letters.
var sixMailItems = []string{"aether-shard", "health-potion", "mana-potion", "elixir-fury", "elixir-aegis", "scroll-haste"}

// stockMailItems gives p one fresh stack of each sixMailItems item and returns the "/mail" slot list naming them.
func stockMailItems(t *testing.T, p *playerState) string {
	t.Helper()
	p.profile.Bag.Clear()
	p.profile.BagBound = [progression.BagSize]bool{}
	slots := make([]string, 0, len(sixMailItems))
	for i, id := range sixMailItems {
		if _, err := p.profile.Bag.Add(id, i+1); err != nil {
			t.Fatalf("stock %s: %v", id, err)
		}
		slots = append(slots, fmt.Sprint(bagSlotOf(t, p, id)))
	}
	return strings.Join(slots, ",")
}

// letterFrom returns the first letter in p's mailbox sent by sender.
func letterFrom(p *playerState, sender string) (progression.MailRecord, bool) {
	for _, m := range p.profile.Economy.Mails {
		if m.SenderName == sender {
			return m, true
		}
	}
	return progression.MailRecord{}, false
}

func TestMailSixItemsCrossRoomClaimOnce(t *testing.T) {
	store := progression.NewMemoryStore()
	q := progression.NewSaveQueue(store)
	hub := NewLiveOpsHub()
	w1 := newSharedWorld(t, 981, q, hub)
	w2 := newSharedWorld(t, 982, q, hub)
	if err := w2.AddPlayer(1, "Reader", 1); err != nil {
		t.Fatal(err)
	}
	if err := w1.AddPlayer(1, "Writer", 0); err != nil {
		t.Fatal(err)
	}
	writer, reader := w1.players[1], w2.players[1]
	writer.profile.Gold = 500
	slots := stockMailItems(t, writer)

	w1.HandleChat(1, protocol.ChatMessage{Text: "/mail Reader 30 " + slots})
	if writer.profile.Gold != 500-30-progression.MailPostageGold {
		t.Fatalf("the six-item letter was not sent: gold %d", writer.profile.Gold)
	}
	for _, id := range sixMailItems {
		if writer.profile.Bag.Count(id) != 0 {
			t.Fatalf("%s stayed in the sender's bag", id)
		}
	}
	w2.deliverPendingMail()
	m, ok := letterFrom(reader, "Writer")
	if !ok || len(m.Attachments()) != progression.MaxMailAttachments || m.Gold != 30 {
		t.Fatalf("the reader in the other room did not receive six attachments: %+v", m)
	}
	// The letter's detail (all attachments and the expiry) reaches the reader's client.
	w2.markProfileDirty(1, "")
	upd := w2.DrainProfileUpdates()[1]
	raw, ok := protocol.ExtGet(upd.Ext, protocol.ExtTagMailDetail)
	if !ok {
		t.Fatal("the profile update must carry the mail detail")
	}
	details, err := protocol.DecodeMailDetails(raw)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range details {
		if d.ID == m.ID {
			found = len(d.Extra) == progression.MaxMailAttachments-1 && d.Flags&protocol.MailFlagPlayer != 0 && int64(d.ExpiresAt) == m.ExpiresAt().Unix()
		}
	}
	if !found {
		t.Fatalf("mail detail for letter %d missing or wrong: %+v", m.ID, details)
	}

	held := func() []int {
		out := make([]int, len(sixMailItems))
		for i, id := range sixMailItems {
			out[i] = reader.profile.Bag.Count(id)
		}
		return out
	}
	before, gold := held(), reader.profile.Gold
	claim := protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimMailBase, Ref: m.ID}
	w2.ApplyCommand(1, claim)
	after := held()
	for i := range sixMailItems {
		if after[i] != before[i]+i+1 {
			t.Fatalf("%s: %d -> %d, want +%d", sixMailItems[i], before[i], after[i], i+1)
		}
	}
	if reader.profile.Gold != gold+30 {
		t.Fatalf("gold %d -> %d", gold, reader.profile.Gold)
	}
	// A repeated claim (a resent packet) takes nothing.
	w2.ApplyCommand(1, claim)
	w2.ApplyCommand(1, protocol.Command{Kind: protocol.CmdEconomyAction, Arg: protocol.EconActClaimAllMail})
	again := held()
	for i := range sixMailItems {
		if again[i] != after[i] || reader.profile.Gold != gold+30 {
			t.Fatalf("double claim duplicated %s: %d -> %d", sixMailItems[i], after[i], again[i])
		}
	}
}

func TestMailSixItemsReachOfflineRecipient(t *testing.T) {
	store := progression.NewMemoryStore()
	w := newSharedWorld(t, 983, store, NewLiveOpsHub())
	if err := w.AddPlayer(2, "Sleeper", 1); err != nil {
		t.Fatal(err)
	}
	w.RemovePlayer(2)
	if err := w.AddPlayer(1, "Writer", 0); err != nil {
		t.Fatal(err)
	}
	writer := w.players[1]
	writer.profile.Gold = 500
	w.HandleChat(1, protocol.ChatMessage{Text: "/mail Sleeper 0 " + stockMailItems(t, writer)})
	drainMail(t, w)
	snap, ok, err := store.Load("Sleeper")
	if err != nil || !ok {
		t.Fatalf("load: ok=%v err=%v", ok, err)
	}
	var got progression.MailRecord
	for _, m := range append(snap.Economy.Mails, snap.Economy.MailOverflow...) {
		if m.SenderName == "Writer" {
			got = m
		}
	}
	if len(got.Attachments()) != progression.MaxMailAttachments || got.SentAt == 0 {
		t.Fatalf("offline recipient letter = %+v", got)
	}
	for i, id := range sixMailItems {
		if mailItemCount(got, id) != i+1 {
			t.Fatalf("%s: %d attached", id, mailItemCount(got, id))
		}
	}
}

func TestUnclaimedMailReturnsAfterThirtyDays(t *testing.T) {
	now := time.Date(2027, 3, 3, 9, 0, 0, 0, time.UTC)
	w := newSharedWorld(t, 984, progression.NewMemoryStore(), NewLiveOpsHub())
	w.SetClock(func() time.Time { return now })
	for id, name := range map[netplay.PeerID]string{1: "Writer", 2: "Reader"} {
		if err := w.AddPlayer(id, name, uint8(id-1)); err != nil {
			t.Fatal(err)
		}
	}
	writer, reader := w.players[1], w.players[2]
	writer.profile.Gold = 500
	w.HandleChat(1, protocol.ChatMessage{Text: "/mail Reader 40 " + stockMailItems(t, writer)})
	if _, ok := letterFrom(reader, "Writer"); !ok {
		t.Fatal("letter not delivered")
	}
	if err := reader.profile.PushMail(progression.MailRecord{Sender: "系统", Subject: "补发", Items: []progression.MailItem{{ItemID: "health-potion", Count: 2}}}); err != nil {
		t.Fatal(err)
	}
	mails := len(reader.profile.Economy.Mails)

	now = now.Add(progression.MailExpiry - time.Minute)
	w.stepCycleRollover()
	if len(reader.profile.Economy.Mails) != mails {
		t.Fatal("letters expired before 30 days")
	}
	now = now.Add(2 * time.Minute)
	w.stepCycleRollover()
	if _, ok := letterFrom(reader, "Writer"); ok {
		t.Fatal("the expired letter must leave the reader's mailbox")
	}
	for _, m := range reader.profile.Economy.Mails {
		if m.Subject == "补发" {
			t.Fatal("expired system mail must be deleted")
		}
	}
	var back []progression.MailRecord
	for _, m := range writer.profile.Economy.Mails {
		if m.Returned {
			back = append(back, m)
		}
	}
	if len(back) != 1 || back[0].Gold != 40 || len(back[0].Attachments()) != progression.MaxMailAttachments || mailItemCount(back[0], "health-potion") != 2 {
		t.Fatalf("the sender must get exactly one returned letter with gold and all six items, got %+v", back)
	}
	// Another sweep inside the same window returns nothing more, and the returned letter is never bounced back again.
	w.stepCycleRollover()
	now = now.Add(progression.MailExpiry + time.Minute)
	w.stepCycleRollover()
	for _, m := range reader.profile.Economy.Mails {
		if m.Returned {
			t.Fatal("a returned letter must not bounce back to the reader")
		}
	}
	for _, m := range writer.profile.Economy.Mails {
		if m.Returned {
			t.Fatal("the returned letter must be deleted when it expires in turn")
		}
	}
}

// TestEveryResetFiresOnceAtItsBoundary advances the injected server clock across the daily, weekly, lockout, affix, PvP season and festival boundaries and checks each system resets exactly once there, never before, and not again on repeated checks.
func TestEveryResetFiresOnceAtItsBoundary(t *testing.T) {
	now := time.Date(2027, 1, 13, 15, 30, 0, 0, time.UTC)
	w := newSharedWorld(t, 985, progression.NewMemoryStore(), NewLiveOpsHub())
	w.SetClock(func() time.Time { return now })
	if err := w.AddPlayer(1, "Clockwatcher", 0); err != nil {
		t.Fatal(err)
	}
	p := w.players[1]
	if !p.profile.Now().Equal(now) || !w.ServerNow().Equal(now) {
		t.Fatalf("the profile and world must read the injected clock: %v %v", p.profile.Now(), w.ServerNow())
	}
	// Claim the weekly leaderboard reward state so the weekly reset has something to clear.
	p.profile.Realm.WeeklyRankClaimed = true
	check := func(times int) {
		for range times {
			w.stepCycleRollover()
		}
	}
	cross := func(boundary time.Time, systems ...string) {
		t.Helper()
		now = boundary.Add(-time.Minute)
		check(2)
		before := w.CycleResets()
		check(1)
		for _, s := range systems {
			if got := w.CycleResets()[s]; got != before[s] {
				t.Fatalf("%s reset before its boundary %v", s, boundary)
			}
		}
		now = boundary.Add(time.Minute)
		check(3)
		after := w.CycleResets()
		for _, s := range systems {
			if after[s] != before[s]+1 {
				t.Fatalf("%s at %v: %d -> %d resets, want exactly one", s, boundary, before[s], after[s])
			}
		}
	}
	check(1)

	day := now.Truncate(24 * time.Hour).Add(24 * time.Hour)
	cross(day, ResetDaily)

	monday := day
	for monday.Weekday() != time.Monday {
		monday = monday.Add(24 * time.Hour)
	}
	cross(monday, ResetWeekly, ResetDaily)

	cross(data.NextLockoutReset(now), ResetLockout, ResetAffix)

	cross(data.PvPSeasonEnd(data.PvPSeasonID(now)), ResetSeason)

	// The first festival window seen only opens the event ledger; the next one resets it.
	_, start, _, ok := data.Festivals().Next(now)
	if !ok {
		t.Fatal("no upcoming festival window")
	}
	now = start.Add(time.Hour)
	check(1)
	if p.profile.Events.FestivalWindow == "" {
		t.Fatal("the festival window must be recorded")
	}
	_, next, _, ok := data.Festivals().Next(now)
	if !ok {
		t.Fatal("no second festival window")
	}
	cross(next, ResetEvent)

	// Repeated checks inside the same cycles fire nothing more.
	got := w.CycleResets()
	check(5)
	for s, n := range w.CycleResets() {
		if got[s] != n {
			t.Fatalf("%s fired again without crossing a boundary: %d -> %d", s, got[s], n)
		}
	}
}

func TestEmotesBroadcastAndCancelOnMove(t *testing.T) {
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{1: "Dancer", 2: "Watcher"})
	w.Step()
	dancer := w.players[1]
	if len(Emotes) < 10 {
		t.Fatalf("only %d emotes", len(Emotes))
	}
	msg, ok := w.HandleChat(1, protocol.ChatMessage{Text: "/dance"})
	if !ok || !strings.Contains(msg.Text, "Dancer") {
		t.Fatalf("/dance reply = %+v ok=%v", msg, ok)
	}
	if w.EmoteOf(1) != protocol.EmoteDance {
		t.Fatalf("emote = %d", w.EmoteOf(1))
	}
	w.Step()
	var snap protocol.Snapshot
	w.FillSnapshot(&snap)
	if s, ok := protocol.EmoteOf(snap.Ext, 1); !ok || s.Emote != protocol.EmoteDance {
		t.Fatalf("the snapshot must carry the dance for nearby players: %+v ok=%v", s, ok)
	}
	// Chinese commands work too, and a timed emote ends by itself.
	w.HandleChat(2, protocol.ChatMessage{Text: "/挥手"})
	if w.EmoteOf(2) != protocol.EmoteWave {
		t.Fatalf("/挥手 emote = %d", w.EmoteOf(2))
	}
	for range 10 * w.tickRate {
		w.Step()
	}
	if w.EmoteOf(2) != protocol.EmoteNone {
		t.Fatal("a wave must end on its own")
	}
	// Moving cancels a looping emote.
	dancer.x += 1
	w.Step()
	if w.EmoteOf(1) != protocol.EmoteNone {
		t.Fatal("moving must cancel the dance")
	}
	w.FillSnapshot(&snap)
	if _, ok := protocol.EmoteOf(snap.Ext, 1); ok {
		t.Fatal("a cancelled emote must leave the snapshot")
	}
}

func TestInspectRangeAndContent(t *testing.T) {
	w := newShardTestWorld(t, RoleHub, map[netplay.PeerID]string{1: "Viewer", 2: "Target"})
	w.Step()
	v, tg := w.players[1], w.players[2]
	v.x, v.z = 0, 0
	tg.x, tg.z = 25, 0
	inspect := func() protocol.InspectResult {
		t.Helper()
		ext := []protocol.ExtField{{Tag: protocol.ExtTagInspectRequest, Data: protocol.AppendInspectRequest(nil, 2)}}
		w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdInspect, Ext: &ext})
		raw, ok := protocol.ExtGet(w.DrainProfileUpdates()[1].Ext, protocol.ExtTagInspectResult)
		if !ok {
			t.Fatal("no inspect answer")
		}
		res, err := protocol.DecodeInspectResult(raw)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := inspect()
	if res.Status != protocol.InspectOK || res.Name != "Target" || int(res.Level) != tg.profile.Level || res.TalentRanks != tg.profile.TalentRanksForActiveClass() {
		t.Fatalf("inspect at 25 m = %+v", res)
	}
	hasGear := false
	for _, g := range res.Gear {
		hasGear = hasGear || g.ItemID != ""
	}
	if !hasGear {
		t.Fatalf("inspect must list the target's equipped gear: %+v", res.Gear)
	}
	tg.x = 35
	if res := inspect(); res.Status != protocol.InspectOutOfRange || res.Name != "" {
		t.Fatalf("inspect at 35 m = %+v", res)
	}
	if reply, _ := w.HandleChat(1, protocol.ChatMessage{Text: "/inspect Target"}); !strings.Contains(reply.Text, "30 米") {
		t.Fatalf("/inspect out of range reply = %q", reply.Text)
	}
}

func TestPickLootWinnerNeedGreedAndTies(t *testing.T) {
	never := func() int { t.Fatal("no re-roll expected"); return 0 }
	entries := []lootRollEntry{
		{peer: 1, choice: protocol.LootChoiceGreed, roll: 99},
		{peer: 2, choice: protocol.LootChoiceNeed, roll: 3},
		{peer: 3, choice: protocol.LootChoicePass},
	}
	if win := pickLootWinner(entries, never); win != 1 {
		t.Fatalf("need must beat a higher greed, winner %d", win)
	}
	pass := []lootRollEntry{{peer: 1, choice: protocol.LootChoicePass}, {peer: 2, choice: protocol.LootChoicePass}}
	if win := pickLootWinner(pass, never); win != -1 {
		t.Fatalf("all pass must have no winner, got %d", win)
	}
	// A tie at the top re-rolls only among the tied players.
	tied := []lootRollEntry{
		{peer: 4, choice: protocol.LootChoiceGreed, roll: 70},
		{peer: 5, choice: protocol.LootChoiceGreed, roll: 70},
		{peer: 6, choice: protocol.LootChoiceGreed, roll: 10},
	}
	rerolls := []int{20, 90}
	calls := 0
	win := pickLootWinner(tied, func() int { r := rerolls[calls]; calls++; return r })
	if calls != 2 || win != 1 || tied[1].roll != 90 {
		t.Fatalf("tie re-roll: winner %d after %d re-rolls (%+v)", win, calls, tied)
	}
	// Endless ties fall back to the lowest PeerID among the tied players.
	stuck := []lootRollEntry{
		{peer: 9, choice: protocol.LootChoiceNeed, roll: 50},
		{peer: 7, choice: protocol.LootChoiceNeed, roll: 50},
	}
	if win := pickLootWinner(stuck, func() int { return 42 }); stuck[win].peer != 7 {
		t.Fatalf("endless tie winner = peer %d, want 7", stuck[win].peer)
	}
}

// newLootParty seats a Vanguard leader and an Arcanist member in a hub, forms their party and returns the World.
func newLootParty(t *testing.T) *World {
	t.Helper()
	w, err := NewWorld(986, DefaultTickRate)
	if err != nil {
		t.Fatal(err)
	}
	return seatLootParty(t, w)
}

// seatLootParty seats the newLootParty leader and member in w and forms their party.
func seatLootParty(t *testing.T, w *World) *World {
	t.Helper()
	w.SetFillBots(false)
	w.SetRole(RoleHub)
	if err := w.AddPlayer(1, "Leader", 0); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPlayer(2, "Mage", 2); err != nil {
		t.Fatal(err)
	}
	w.Step()
	if reply, _ := w.handleSocialChat(w.players[1], "/invite Mage", "/invite mage"); !strings.Contains(reply, "发出组队邀请") {
		t.Fatalf("invite reply = %q", reply)
	}
	if reply, _ := w.handleSocialChat(w.players[2], "/accept", "/accept"); !strings.Contains(reply, "已加入") {
		t.Fatalf("accept reply = %q", reply)
	}
	for range 3 {
		w.Step()
	}
	for _, p := range w.humans() {
		p.x, p.z = 10, 10
	}
	return w
}

// leaderOnlyItem finds an uncommon-or-better item the leader may need on and the member may not.
func leaderOnlyItem(t *testing.T, w *World) string {
	t.Helper()
	lead, mage := w.players[1].profile, w.players[2].profile
	for _, def := range w.bundle.Items.Items() {
		if progression.ItemRarityTier(w.bundle, def.ID) >= lootRollMinRarity && lead.CanNeedItem(def.ID) && !mage.CanNeedItem(def.ID) {
			return def.ID
		}
	}
	t.Fatal("no item only the Vanguard can use")
	return ""
}

func TestPartyLootModeIsLeaderOnly(t *testing.T) {
	w := newLootParty(t)
	if mode := w.partyLootModeOf(w.players[1]); mode != progression.PartyLootPersonal {
		t.Fatalf("default loot mode = %d", mode)
	}
	if w.offerPartyLoot(w.players[1], leaderOnlyItem(t, w), 1, 10, 10) {
		t.Fatal("personal loot must not open a roll")
	}
	w.ApplyCommand(2, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActCycleLoot})
	if w.partyLootModeOf(w.players[1]) != progression.PartyLootPersonal || !hasReason(w.dirtyProfiles[2], protocol.ReasonDomainParty, protocol.PartyFailNotLeader) {
		t.Fatalf("a member changed the loot mode (notice %q)", w.dirtyProfiles[2])
	}
	w.ApplyCommand(1, protocol.Command{Kind: protocol.CmdPartyAction, Arg: protocol.PartyActCycleLoot})
	if w.partyLootModeOf(w.players[2]) != progression.PartyLootNeedGreed {
		t.Fatal("the leader must switch the party to need/greed")
	}
	if upd := w.DrainProfileUpdates()[2]; upd.Party == nil || upd.Party.LootMode != progression.PartyLootNeedGreed {
		t.Fatalf("members must see the party's loot mode: %+v", upd.Party)
	}
}

func TestNeedGreedRollEligibilityBroadcastAndTimeout(t *testing.T) {
	w := newLootParty(t)
	if err := w.social().SetPartyLootMode("Leader", progression.PartyLootNeedGreed); err != nil {
		t.Fatal(err)
	}
	item := leaderOnlyItem(t, w)
	lead, mage := w.players[1], w.players[2]
	_ = w.DrainDirectChats()
	if !w.offerPartyLoot(lead, item, 1, 10, 10) {
		t.Fatal("need/greed must open a roll for an uncommon drop near the party")
	}
	open := w.LootRollsFor(2).Open
	if len(open) != 1 || open[0].CanNeed || !w.LootRollsFor(1).Open[0].CanNeed || open[0].SecondsLeft != protocol.LootRollTimeoutSec {
		t.Fatalf("roll views: leader %+v, mage %+v", w.LootRollsFor(1).Open, open)
	}
	id := open[0].ID
	if err := w.AnswerLootRoll(2, id, protocol.LootChoiceNeed); err == nil {
		t.Fatal("need on an item the class cannot use must be refused")
	}
	w.ApplyCommand(2, protocol.Command{Kind: protocol.CmdLootRoll, Arg: protocol.LootChoiceGreed, Ref: id})
	if err := w.AnswerLootRoll(2, id, protocol.LootChoicePass); err == nil {
		t.Fatal("a second answer must be refused")
	}
	// The leader never answers: after 60 s it passes and the greed roll wins.
	held := mage.profile.Bag.Count(item) + mage.profile.Bank.Count(item)
	for range protocol.LootRollTimeoutSec*w.tickRate - 2 {
		w.Step()
	}
	if len(w.lootRolls) != 1 {
		t.Fatal("the roll must stay open until its 60 s timeout")
	}
	for range 3 {
		w.Step()
	}
	if len(w.lootRolls) != 0 {
		t.Fatal("the roll must resolve at the timeout")
	}
	if got := mage.profile.Bag.Count(item) + mage.profile.Bank.Count(item); got != held+1 {
		t.Fatalf("the greed roller must win the item after the leader timed out: %d -> %d", held, got)
	}
	res := w.LootRollsFor(1).Results
	if len(res) != 1 || res[0].Winner != "Mage" || res[0].Choice != protocol.LootChoiceGreed || res[0].Roll == 0 {
		t.Fatalf("leader's result view = %+v", res)
	}
	heard := map[netplay.PeerID]bool{}
	for _, c := range w.DrainDirectChats() {
		if c.Msg.Channel == protocol.ChatChannelParty && strings.Contains(rendered(c.Msg.Text), "Mage") && strings.Contains(rendered(c.Msg.Text), "赢得") {
			heard[c.Peer] = true
		}
	}
	if !heard[1] || !heard[2] {
		t.Fatalf("the result must be broadcast to every member: %v", heard)
	}

	// When everyone passes the item drops for anyone.
	if !w.offerPartyLoot(lead, item, 1, 10, 10) {
		t.Fatal("second roll")
	}
	id = w.LootRollsFor(1).Open[0].ID
	drops := len(w.lootDrops)
	if err := w.AnswerLootRoll(1, id, protocol.LootChoicePass); err != nil {
		t.Fatal(err)
	}
	if err := w.AnswerLootRoll(2, id, protocol.LootChoicePass); err != nil {
		t.Fatal(err)
	}
	if len(w.lootDrops) != drops+1 || w.lootDrops[len(w.lootDrops)-1].itemID != item || w.lootDrops[len(w.lootDrops)-1].ownerPeer != 0 {
		t.Fatal("an all-pass roll must drop the item free for all")
	}
	// A need from an eligible member beats greed.
	if !w.offerPartyLoot(lead, item, 1, 10, 10) {
		t.Fatal("third roll")
	}
	id = w.LootRollsFor(1).Open[0].ID
	_ = w.AnswerLootRoll(2, id, protocol.LootChoiceGreed)
	before := lead.profile.Bag.Count(item) + lead.profile.Bank.Count(item)
	if err := w.AnswerLootRoll(1, id, protocol.LootChoiceNeed); err != nil {
		t.Fatal(err)
	}
	if lead.profile.Bag.Count(item)+lead.profile.Bank.Count(item) != before+1 {
		t.Fatal("need must win over greed")
	}
}

// storedMailCount counts itemID across name's stored mailbox and mail queue.
func storedMailCount(t *testing.T, store progression.Store, name, itemID string) int {
	t.Helper()
	snap, ok, err := store.Load(name)
	if err != nil || !ok {
		t.Fatalf("load %s: ok=%v err=%v", name, ok, err)
	}
	n := 0
	for _, m := range append(slices.Clone(snap.Economy.Mails), snap.Economy.MailOverflow...) {
		n += mailItemCount(m, itemID)
	}
	return n
}

// TestNeedGreedAnswerSurvivesLeavingTheRoom keeps a need answer of a member who leaves before the roll resolves: it still wins and gets the item by mail, instead of being forced to pass.
func TestNeedGreedAnswerSurvivesLeavingTheRoom(t *testing.T) {
	store := progression.NewMemoryStore()
	w := seatLootParty(t, newSharedWorld(t, 987, store, NewLiveOpsHub()))
	if err := w.social().SetPartyLootMode("Leader", progression.PartyLootNeedGreed); err != nil {
		t.Fatal(err)
	}
	item := leaderOnlyItem(t, w)
	if !w.offerPartyLoot(w.players[1], item, 1, 10, 10) {
		t.Fatal("need/greed must open a roll")
	}
	id := w.LootRollsFor(1).Open[0].ID
	if err := w.AnswerLootRoll(1, id, protocol.LootChoiceNeed); err != nil {
		t.Fatal(err)
	}
	w.RemovePlayer(1)
	if len(w.lootRolls) != 1 {
		t.Fatal("the roll stays open while the Mage can still answer")
	}
	if err := w.AnswerLootRoll(2, id, protocol.LootChoiceGreed); err != nil {
		t.Fatal(err)
	}
	if len(w.lootRolls) != 0 {
		t.Fatal("the roll resolves once every member answered")
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	if n := storedMailCount(t, store, "Leader", item); n != 1 {
		t.Fatalf("the need roller who left must get the item by mail, got %d", n)
	}
	res := w.LootRollsFor(2).Results
	if len(res) != 1 || res[0].Winner != "Leader" || res[0].Choice != protocol.LootChoiceNeed {
		t.Fatalf("the member still in the room must see the leader win: %+v", res)
	}
}

// TestNeedGreedRollResolvesWhenTheRoomEmpties settles an open roll when its last member leaves (a room closing removes every player), so an answered need is delivered by mail instead of vanishing with the room.
func TestNeedGreedRollResolvesWhenTheRoomEmpties(t *testing.T) {
	store := progression.NewMemoryStore()
	w := seatLootParty(t, newSharedWorld(t, 988, store, NewLiveOpsHub()))
	if err := w.social().SetPartyLootMode("Leader", progression.PartyLootNeedGreed); err != nil {
		t.Fatal(err)
	}
	item := leaderOnlyItem(t, w)
	if !w.offerPartyLoot(w.players[1], item, 1, 10, 10) {
		t.Fatal("need/greed must open a roll")
	}
	id := w.LootRollsFor(1).Open[0].ID
	if err := w.AnswerLootRoll(1, id, protocol.LootChoiceNeed); err != nil {
		t.Fatal(err)
	}
	w.RemovePlayer(1)
	if len(w.lootRolls) != 1 {
		t.Fatal("the roll stays open while a member is still in the room")
	}
	w.RemovePlayer(2)
	if len(w.lootRolls) != 0 {
		t.Fatal("the roll must resolve when its last member leaves")
	}
	if err := w.FlushSaves(); err != nil {
		t.Fatalf("FlushSaves: %v", err)
	}
	if n := storedMailCount(t, store, "Leader", item); n != 1 {
		t.Fatalf("the need roller must get the item by mail when the room empties, got %d", n)
	}
	if n := storedMailCount(t, store, "Mage", item); n != 0 {
		t.Fatalf("the member who never answered must not get it, got %d", n)
	}
}
