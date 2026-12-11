package progression_test

import (
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// Guilds are shared server records (sim.SocialHub); the profile mirrors its membership through ApplyGuildRecord and keeps only personal contribution and check-in progress.
func TestGuildMirrorContributionShopAndSnapshotPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := progression.NewProfile(bundle, "GuildTester", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if prof.InGuild() {
		t.Fatal("fresh profile should not start in a guild")
	}
	baseBonus := prof.StatBonuses()

	// 1. Founding charges the gold sink; a member of a guild cannot found another.
	prof.Gold = progression.GuildCreateGoldCost
	if err := prof.ChargeGuildFounding(); err != nil || prof.Gold != 0 {
		t.Fatalf("ChargeGuildFounding: gold=%d err=%v", prof.Gold, err)
	}
	g := &progression.GuildRecord{Name: "星辰旅团", Tag: "星辰", Level: 1, Members: []progression.GuildMember{{Name: "GuildTester", Rank: progression.GuildRankLeader}}}
	prof.ApplyGuildRecord(g, progression.GuildRankLeader)
	if !prof.InGuild() || prof.Guild.Rank != progression.GuildRankLeader || prof.Guild.Contrib != 150 {
		t.Fatalf("unexpected guild state after founding: %+v", prof.Guild)
	}
	prof.Gold = progression.GuildCreateGoldCost
	if err := prof.ChargeGuildFounding(); err == nil || prof.Gold != progression.GuildCreateGoldCost {
		t.Fatalf("founding while in a guild must be refused untouched: err=%v gold=%d", err, prof.Gold)
	}
	prof.Gold = 0

	// 2. Daily check-in grants Contrib and +20 Gold and queues guild XP/funds for the shared guild; second check-in rejected.
	if err := prof.GuildCheckIn(); err != nil {
		t.Fatalf("GuildCheckIn: %v", err)
	}
	if err := prof.GuildCheckIn(); err == nil {
		t.Fatal("expected second check-in on same day to fail")
	}
	if prof.Guild.Contrib != 210 || prof.Gold != 20 {
		t.Fatalf("unexpected resources after check-in: %+v gold=%d", prof.Guild, prof.Gold)
	}
	if xp, funds := prof.TakeGuildContribution(); xp != 60 || funds != 50 {
		t.Fatalf("check-in contribution = %d xp / %d funds, want 60 / 50", xp, funds)
	}
	if xp, funds := prof.TakeGuildContribution(); xp != 0 || funds != 0 {
		t.Fatal("TakeGuildContribution must clear the queue")
	}

	// 3. Perks are guild-wide: mirroring a record with perk 0 at lv 1 raises real StatBonuses (+35 HP/lv), keeping personal Contrib.
	g.Perks[0] = 1
	prof.ApplyGuildRecord(g, progression.GuildRankLeader)
	if prof.Guild.Contrib != 210 {
		t.Fatalf("re-mirroring the same guild must keep contribution, got %d", prof.Guild.Contrib)
	}
	if afterPerk := prof.StatBonuses(); afterPerk.MaxHealth != baseBonus.MaxHealth+35 {
		t.Fatalf("MaxHealth bonus = %.1f, want %.1f", afterPerk.MaxHealth, baseBonus.MaxHealth+35)
	}

	// 4. Donate 50G -> +100 Contrib, +90 funds and +90 XP queued.
	prof.Gold = 100
	if err := prof.GuildDonateGold(); err != nil {
		t.Fatalf("GuildDonateGold: %v", err)
	}
	if prof.Gold != 50 || prof.Guild.Contrib != 310 {
		t.Fatalf("unexpected state after donate: gold=%d guild=%+v", prof.Gold, prof.Guild)
	}
	if xp, funds := prof.TakeGuildContribution(); xp != 90 || funds != 90 {
		t.Fatalf("donate contribution = %d / %d, want 90 / 90", xp, funds)
	}

	// 5. Buy Guild Shop item 2 (aether-shard x5 for 80 Contrib).
	beforeShards := prof.Bag.Count("aether-shard")
	itemName, qty, err := prof.GuildBuyShopItem(2)
	if err != nil {
		t.Fatalf("GuildBuyShopItem(2): %v", err)
	}
	if qty != 5 || itemName == "" || prof.Bag.Count("aether-shard") != beforeShards+5 {
		t.Fatalf("expected +5 aether-shard from guild shop, got name=%q qty=%d total=%d", itemName, qty, prof.Bag.Count("aether-shard"))
	}

	// 6. Snapshot & Restore round-trip preserves the mirrored guild state.
	snap := prof.Snapshot()
	restored, err := progression.NewProfile(bundle, "GuildTester", 0)
	if err != nil {
		t.Fatalf("NewProfile(restore): %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.Guild != prof.Guild {
		t.Fatalf("restored guild = %+v, want %+v", restored.Guild, prof.Guild)
	}

	// 7. Leaving (nil record) clears membership and removes the perk HP bonus.
	restored.ApplyGuildRecord(nil, 0)
	if restored.InGuild() || restored.StatBonuses().MaxHealth != baseBonus.MaxHealth {
		t.Fatalf("expected leaving guild to remove bonuses: inGuild=%v hp=%.1f want=%.1f", restored.InGuild(), restored.StatBonuses().MaxHealth, baseBonus.MaxHealth)
	}
}

func TestLegacyGuildMigration(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := progression.NewProfile(bundle, "Founder", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	prof.Guild = progression.GuildState{Name: "旧公会", Tag: "OLD", Rank: progression.GuildRankLeader, Level: 3, Funds: 500}
	rec, ok := prof.LegacyGuild()
	if !ok || rec.Name != "旧公会" || rec.Level != 3 || rec.Funds != 500 || len(rec.Members) != 1 || rec.Members[0].Rank != progression.GuildRankLeader {
		t.Fatalf("legacy custom guild = %+v ok=%v", rec, ok)
	}
	prof.Guild.Rank = progression.GuildRankMember
	if _, ok := prof.LegacyGuild(); ok {
		t.Fatal("a non-leader legacy membership must not register a guild")
	}
}

func rankedGuild() progression.GuildRecord {
	return progression.GuildRecord{Name: "星辰旅团", Tag: "STAR", Level: 1, Members: []progression.GuildMember{
		{Name: "Leader", Rank: progression.GuildRankLeader},
		{Name: "Officer", Rank: progression.GuildRankOfficer},
		{Name: "Elite", Rank: progression.GuildRankElite},
		{Name: "Member", Rank: progression.GuildRankMember},
		{Name: "Initiate", Rank: progression.GuildRankInitiate},
	}}
}

// Every rank's default permissions: who may invite, kick, promote, edit the MOTD and withdraw from the bank.
func TestGuildDefaultRankPermissions(t *testing.T) {
	g := rankedGuild()
	want := map[string]map[uint8]bool{
		"Leader":   {progression.GuildPermInvite: true, progression.GuildPermKick: true, progression.GuildPermPromote: true, progression.GuildPermEditMOTD: true, progression.GuildPermBankWithdraw: true},
		"Officer":  {progression.GuildPermInvite: true, progression.GuildPermKick: true, progression.GuildPermPromote: true, progression.GuildPermEditMOTD: true, progression.GuildPermBankWithdraw: true},
		"Elite":    {progression.GuildPermInvite: true, progression.GuildPermBankWithdraw: true},
		"Member":   {progression.GuildPermBankWithdraw: true},
		"Initiate": {},
	}
	perms := []uint8{progression.GuildPermInvite, progression.GuildPermKick, progression.GuildPermPromote, progression.GuildPermEditMOTD, progression.GuildPermBankWithdraw}
	for name, has := range want {
		for _, perm := range perms {
			if got := g.Can(progression.CanonicalName(name), perm); got != has[perm] {
				t.Errorf("%s Can(%#x) = %v, want %v", name, perm, got, has[perm])
			}
		}
	}
	if g.Can("stranger", progression.GuildPermInvite) {
		t.Fatal("a non-member holds no permission")
	}
}

func TestGuildRankPermsAreConfigurable(t *testing.T) {
	g := rankedGuild()
	if err := g.SetRankPerm(progression.GuildRankInitiate, progression.GuildRankPerm{Flags: progression.GuildPermInvite | progression.GuildPermEditMOTD, GoldPerDay: 5}); err != nil {
		t.Fatal(err)
	}
	if !g.Can("initiate", progression.GuildPermInvite) || !g.Can("initiate", progression.GuildPermEditMOTD) || g.Can("initiate", progression.GuildPermKick) {
		t.Fatal("initiate permissions must follow the configuration")
	}
	if err := g.SetRankPerm(progression.GuildRankOfficer, progression.GuildRankPerm{}); err != nil {
		t.Fatal(err)
	}
	for _, perm := range []uint8{progression.GuildPermInvite, progression.GuildPermKick, progression.GuildPermPromote, progression.GuildPermEditMOTD, progression.GuildPermBankWithdraw} {
		if g.Can("officer", perm) {
			t.Fatalf("a stripped officer must not hold %#x", perm)
		}
	}
	if err := g.SetRankPerm(progression.GuildRankLeader, progression.GuildRankPerm{}); err == nil {
		t.Fatal("the leader's permissions must not be configurable")
	}
	if !g.Can("leader", progression.GuildPermKick) {
		t.Fatal("the leader always holds every permission")
	}
	// Unknown flag bits are dropped.
	_ = g.SetRankPerm(progression.GuildRankMember, progression.GuildRankPerm{Flags: 0xFF})
	if g.RankPerm(progression.GuildRankMember).Flags != progression.GuildPermAll {
		t.Fatalf("flags = %#x, want only known bits", g.RankPerm(progression.GuildRankMember).Flags)
	}
}

func TestGuildBankWithdrawLimitPerDay(t *testing.T) {
	g := rankedGuild()
	day1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if err := g.DepositGold("Member", 1000, day1); err != nil {
		t.Fatal(err)
	}
	// Members may take 50 gold per day by default.
	if err := g.WithdrawGold("Member", 30, day1); err != nil {
		t.Fatal(err)
	}
	if gold, _ := g.WithdrawRemaining("member", day1); gold != 20 {
		t.Fatalf("remaining after 30 = %d, want 20", gold)
	}
	if err := g.WithdrawGold("Member", 21, day1); !errors.Is(err, progression.ErrGuildWithdrawLimit) {
		t.Fatalf("over the daily limit = %v, want ErrGuildWithdrawLimit", err)
	}
	if err := g.WithdrawGold("Member", 20, day1); err != nil {
		t.Fatalf("exactly the rest of the limit = %v", err)
	}
	if err := g.WithdrawGold("Initiate", 1, day1); !errors.Is(err, progression.ErrGuildPermission) {
		t.Fatalf("initiate withdraw = %v, want ErrGuildPermission", err)
	}
	// The limit resets on the next day.
	day2 := day1.Add(24 * time.Hour)
	if gold, _ := g.WithdrawRemaining("member", day2); gold != 50 {
		t.Fatalf("remaining on the next day = %d, want 50", gold)
	}
	// The leader is unlimited but cannot overdraw the bank.
	if err := g.WithdrawGold("Leader", 950, day1); err != nil {
		t.Fatal(err)
	}
	if err := g.WithdrawGold("Leader", 1, day1); !errors.Is(err, progression.ErrGuildBankEmpty) {
		t.Fatalf("overdraw = %v, want ErrGuildBankEmpty", err)
	}
	if err := g.DepositGold("Stranger", 5, day1); !errors.Is(err, progression.ErrGuildPermission) {
		t.Fatalf("non-member deposit = %v, want ErrGuildPermission", err)
	}
	// Items: members take 1 per day.
	if err := g.DepositItem("Elite", "potion-purify", 5, day1); err != nil {
		t.Fatal(err)
	}
	if _, n, err := g.WithdrawItem("Member", 0, 2, day1); !errors.Is(err, progression.ErrGuildWithdrawLimit) || n != 0 {
		t.Fatalf("2 items for a member = %d, %v; want the item limit", n, err)
	}
	if id, n, err := g.WithdrawItem("Member", 0, 1, day1); err != nil || id != "potion-purify" || n != 1 {
		t.Fatalf("1 item = %q x%d, %v", id, n, err)
	}
	if _, _, err := g.WithdrawItem("Member", 0, 1, day1); !errors.Is(err, progression.ErrGuildWithdrawLimit) {
		t.Fatalf("second item today = %v, want the item limit", err)
	}
	if id, n, err := g.WithdrawItem("Officer", 0, 0, day1); err != nil || id != "potion-purify" || n != 4 {
		t.Fatalf("officer takes the whole stack = %q x%d, %v", id, n, err)
	}
	if len(g.Bank) != 0 {
		t.Fatalf("emptied stack must free its slot, bank = %+v", g.Bank)
	}
	// Every movement is logged, newest last.
	// Refused withdrawals are not logged: deposit 1000, take 30, take 20, leader 950, item deposit, member item, officer stack.
	if len(g.BankLog) != 7 {
		t.Fatalf("bank log has %d entries, want 7: %+v", len(g.BankLog), g.BankLog)
	}
	last := g.BankLog[len(g.BankLog)-1]
	if last.Member != "Officer" || last.Kind != progression.GuildTxWithdraw || last.ItemID != "potion-purify" || last.Count != 4 {
		t.Fatalf("last log entry = %+v", last)
	}
}

func TestGuildBankLogIsCapped(t *testing.T) {
	g := rankedGuild()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for range progression.GuildBankLogCap + 10 {
		if err := g.DepositGold("Member", 1, now); err != nil {
			t.Fatal(err)
		}
	}
	if len(g.BankLog) != progression.GuildBankLogCap {
		t.Fatalf("log length = %d, want %d", len(g.BankLog), progression.GuildBankLogCap)
	}
}

func TestGuildBankRejectsBoundItems(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := progression.NewProfile(bundle, "Banker", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := prof.AddBagItemStrict("potion-purify", 3); err != nil {
		t.Fatal(err)
	}
	slot := -1
	for i := range progression.BagSize {
		if st := prof.Bag.Slot(i); !st.Empty() && st.Item == "potion-purify" && st.Count >= 2 {
			slot = i
		}
	}
	if slot < 0 {
		t.Fatal("no potion stack in the bag")
	}
	prof.BagBound[slot] = true
	if _, _, err := prof.TakeBagStackForGuildBank(slot, 0); err == nil {
		t.Fatal("bound items must not enter the guild bank")
	}
	prof.BagBound[slot] = false
	if id, n, err := prof.TakeBagStackForGuildBank(slot, 2); err != nil || id != "potion-purify" || n != 2 {
		t.Fatalf("take 2 = %q x%d, %v", id, n, err)
	}
}
