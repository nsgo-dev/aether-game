package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// TestDrainProfileUpdatesReportsCapNotices delivers wallet-cap notices with the next ProfileUpdate and appends them to a pending gameplay notice instead of replacing it.
func TestDrainProfileUpdatesReportsCapNotices(t *testing.T) {
	w, err := NewWorld(842, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	if err := w.AddPlayer(1, "Wallet", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.DrainProfileUpdates()
	p := w.players[1]
	p.profile.EnsureEconomyInitialized()
	p.profile.Economy.Valor = progression.MaxValor
	p.profile.CreditCurrency(progression.CurrencyValor, 40)
	w.markProfileDirty(1, "副本奖励：勇气点数 +0")
	up, ok := w.DrainProfileUpdates()[1]
	if !ok {
		t.Fatal("expected a ProfileUpdate carrying the cap notice")
	}
	if !strings.HasPrefix(up.LastNotice, "副本奖励") || !strings.Contains(up.LastNotice, "勇气点数已达上限") {
		t.Fatalf("cap notice must follow the pending notice: %q", up.LastNotice)
	}
	if _, again := w.DrainProfileUpdates()[1]; again {
		t.Fatal("cap notices must be drained once")
	}

	p.profile.Economy.Crystals = progression.MaxCrystals
	p.profile.CreditCurrency(progression.CurrencyCrystals, 300)
	up = w.DrainProfileUpdates()[1]
	if !strings.Contains(up.LastNotice, "已转入邮箱") {
		t.Fatalf("a cap notice alone must still reach the player: %q", up.LastNotice)
	}
}

// TestGMCrystalGrantsRespectTheCap keeps both GM crystal grants (the ops button and the /gm chat command) under MaxCrystals and reports only what was credited.
func TestGMCrystalGrantsRespectTheCap(t *testing.T) {
	w, err := NewWorld(843, DefaultTickRate)
	if err != nil {
		t.Fatalf("NewWorld: %v", err)
	}
	hub := NewLiveOpsHub()
	hub.SetGMNames("CapGM")
	w.SetLiveOpsHub(hub)
	if err := w.AddPlayer(1, "CapGM", 0); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	w.DrainProfileUpdates()
	p := w.players[1]
	p.profile.EnsureEconomyInitialized()

	p.profile.Economy.Crystals = progression.MaxCrystals - 20
	w.handleOpsAction(p, protocol.OpsActGMCrystals500)
	if p.profile.Economy.Crystals != progression.MaxCrystals {
		t.Fatalf("ops grant pushed crystals to %d past the cap %d", p.profile.Economy.Crystals, progression.MaxCrystals)
	}
	up := w.DrainProfileUpdates()[1]
	if !strings.Contains(up.LastNotice, "+20 星辉结晶") || !strings.Contains(up.LastNotice, "已转入邮箱") {
		t.Fatalf("ops grant must report the credited 20 and the mailed rest: %q", up.LastNotice)
	}

	p.profile.Economy.Crystals = progression.MaxCrystals - 7
	reply, ok := w.handleOpsChatCommand(p, "/gm crystals 1000", "/gm crystals 1000")
	if !ok {
		t.Fatal("/gm crystals must be handled")
	}
	if p.profile.Economy.Crystals != progression.MaxCrystals {
		t.Fatalf("chat grant pushed crystals to %d past the cap", p.profile.Economy.Crystals)
	}
	if !strings.Contains(reply.Text, "发放 7 星辉结晶") {
		t.Fatalf("chat grant must report the credited amount: %q", reply.Text)
	}
}
