package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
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
