package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestGuildLifecyclePerksShopAndSnapshotPersistence(t *testing.T) {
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

	// 1. Create custom guild (costs 100G, starts with 100G).
	created, err := prof.CreateGuild("星辰旅团", "星辰")
	if err != nil {
		t.Fatalf("CreateGuild: %v", err)
	}
	if created != "星辰旅团" || !prof.InGuild() || prof.Guild.Rank != progression.GuildRankLeader || prof.Gold != 0 {
		t.Fatalf("unexpected guild state after create: %+v gold=%d", prof.Guild, prof.Gold)
	}

	// 2. Daily check-in grants Contrib, Funds, XP, and +20 Gold; second check-in rejected.
	if _, err := prof.GuildCheckIn(); err != nil {
		t.Fatalf("GuildCheckIn: %v", err)
	}
	if _, err := prof.GuildCheckIn(); err == nil {
		t.Fatal("expected second check-in on same day to fail")
	}
	if prof.Guild.Contrib != 210 || prof.Guild.Funds != 200 || prof.Gold != 20 {
		t.Fatalf("unexpected resources after check-in: %+v gold=%d", prof.Guild, prof.Gold)
	}

	// 3. Upgrade Perk 0 (Sanctuary Vitality: +35 HP/lv) and verify real StatBonuses increase!
	name, lv, err := prof.GuildUpgradePerk(0)
	if err != nil {
		t.Fatalf("GuildUpgradePerk(0): %v", err)
	}
	if lv != 1 || name == "" {
		t.Fatalf("expected perk 0 at lv 1, got name=%q lv=%d", name, lv)
	}
	afterPerk := prof.StatBonuses()
	if afterPerk.MaxHealth != baseBonus.MaxHealth+35 {
		t.Fatalf("MaxHealth bonus = %.1f, want %.1f", afterPerk.MaxHealth, baseBonus.MaxHealth+35)
	}

	// 4. Donate 50G -> +100 Contrib, +90 Funds, +90 XP.
	prof.Gold = 100
	if _, err := prof.GuildDonateGold(); err != nil {
		t.Fatalf("GuildDonateGold: %v", err)
	}
	if prof.Gold != 50 || prof.Guild.Contrib < 300 {
		t.Fatalf("unexpected state after donate: gold=%d guild=%+v", prof.Gold, prof.Guild)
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

	// 6. Snapshot & Restore round-trip preserves full guild state.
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

	// 7. Leave guild clears membership and removes perk HP bonus.
	if err := restored.LeaveGuild(); err != nil {
		t.Fatalf("LeaveGuild: %v", err)
	}
	if restored.InGuild() || restored.StatBonuses().MaxHealth != baseBonus.MaxHealth {
		t.Fatalf("expected leaving guild to remove bonuses: inGuild=%v hp=%.1f want=%.1f",
			restored.InGuild(), restored.StatBonuses().MaxHealth, baseBonus.MaxHealth)
	}
}
