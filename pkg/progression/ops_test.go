package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestOpsMallPacksGiftCodesAndPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	p, err := progression.NewProfile(bundle, "OpsHero", 0)
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	p.Economy.Crystals = 500
	startGold := p.Gold

	// 1. Buy Pack 0 (cost 120 crystals, grants 300 gold, 6 shards, 2x elixir-fury)
	pk, err := p.BuyMallPack(0)
	if err != nil {
		t.Fatalf("BuyMallPack(0): %v", err)
	}
	if pk.Name == "" || p.Economy.Crystals != 380 || p.Gold != startGold+300 {
		t.Fatalf("unexpected state after pack 0: crystals=%d gold=%d", p.Economy.Crystals, p.Gold)
	}
	if p.Ops.MallBoughtMask&1 == 0 {
		t.Fatalf("expected MallBoughtMask bit 0 set, got 0x%x", p.Ops.MallBoughtMask)
	}
	// Duplicate purchase must fail (1x limit).
	if _, err := p.BuyMallPack(0); err == nil {
		t.Fatal("expected duplicate BuyMallPack(0) to fail")
	}

	// 2. Buy Pack 3 (Monthly Blessing: costs 300, grants +360 bonus crystals + 500 gold)
	if _, err := p.BuyMallPack(3); err != nil {
		t.Fatalf("BuyMallPack(3): %v", err)
	}
	if p.Economy.Crystals != 380-300+360 {
		t.Fatalf("expected 440 crystals after monthly pack, got %d", p.Economy.Crystals)
	}

	// 3. Redeem Gift Code by code string (case-insensitive) & reject duplicate
	gc, err := p.RedeemGiftCode("aether2026")
	if err != nil {
		t.Fatalf("RedeemGiftCode(aether2026): %v", err)
	}
	if gc.Code != "AETHER2026" || p.Ops.GiftRedeemedMask&1 == 0 {
		t.Fatalf("unexpected gift code state: %+v mask=0x%x", gc, p.Ops.GiftRedeemedMask)
	}
	if _, err := p.RedeemGiftCode("AETHER2026"); err == nil {
		t.Fatal("expected duplicate gift code redemption to fail")
	}
	if _, err := p.RedeemGiftCode("INVALID999"); err == nil {
		t.Fatal("expected invalid gift code to fail")
	}

	// 4. Persistence round-trip via Snapshot/Restore
	p.Ops.Muted = true
	p.Ops.Banned = true
	p.Ops.BanReason = "测试封禁"
	snap := p.Snapshot()
	restored, err := progression.NewProfile(bundle, "OpsHero", 0)
	if err != nil {
		t.Fatalf("NewProfile(restored): %v", err)
	}
	restored.Restore(snap)
	if restored.Ops != p.Ops {
		t.Fatalf("OpsState restore mismatch: got %+v want %+v", restored.Ops, p.Ops)
	}
}
