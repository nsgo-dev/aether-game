package progression_test

import (
	"testing"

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
