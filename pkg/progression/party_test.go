package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func TestPartyLifecycleTrinityResonanceAndPersistence(t *testing.T) {
	bundle, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	prof, err := progression.NewProfile(bundle, "PartyTester", 0) // Tank
	if err != nil {
		t.Fatalf("NewProfile: %v", err)
	}
	if prof.InParty() {
		t.Fatal("fresh profile should not start in a party")
	}
	baseHP := prof.StatBonuses().MaxHealth
	baseCrit := prof.StatBonuses().CritChance

	// 1. AutoFillPartyTrinity creates a party and recruits Healer + DPS to complete Trinity!
	added := prof.AutoFillPartyTrinity()
	if added != 2 || !prof.InParty() || !prof.HasPartyTrinity() || len(prof.Party.Members) != 2 {
		t.Fatalf("expected AutoFillPartyTrinity to add 2 roles for Tank, got added=%d trinity=%v members=%+v",
			added, prof.HasPartyTrinity(), prof.Party.Members)
	}
	// Synergy = 2*15 + 40 = +70 HP, +3% Crit!
	afterTrinity := prof.StatBonuses()
	if afterTrinity.MaxHealth != baseHP+70 {
		t.Fatalf("MaxHealth after Trinity = %.1f, want %.1f", afterTrinity.MaxHealth, baseHP+70)
	}
	if afterTrinity.CritChance < baseCrit+0.029 {
		t.Fatalf("CritChance after Trinity = %.3f, want >= %.3f", afterTrinity.CritChance, baseCrit+0.03)
	}

	// 2. A real online character (岚雀, validated by the server) joins the party -> 3 companions (+15 more HP).
	if err := prof.InviteOnlinePlayer("岚雀", 1, 10); err != nil {
		t.Fatalf("InviteOnlinePlayer(岚雀): %v", err)
	}
	if err := prof.InviteOnlinePlayer("岚雀", 1, 10); err == nil {
		t.Fatal("inviting the same character twice must fail")
	}
	if err := prof.InviteOnlinePlayer(prof.Name, 0, 10); err == nil {
		t.Fatal("inviting yourself must fail")
	}
	if len(prof.Party.Members) != 3 || prof.StatBonuses().MaxHealth != baseHP+85 {
		t.Fatalf("expected 3 companions and +85 HP, got len=%d hp=%.1f", len(prof.Party.Members), prof.StatBonuses().MaxHealth)
	}

	// 3. Cycle loot mode, set target, ready check, and verify Snapshot/Restore persistence.
	// A new party starts on need/greed; the loot rule toggles between need/greed and personal loot (master looter no longer exists).
	if mode := prof.CyclePartyLootMode(); mode != progression.PartyLootPersonal {
		t.Fatalf("CyclePartyLootMode = %d, want %d", mode, progression.PartyLootPersonal)
	}
	prof.SetPartyTarget(1, 2)
	waiting, err := prof.TriggerPartyReadyCheck()
	if err != nil {
		t.Fatalf("TriggerPartyReadyCheck: %v", err)
	}
	// The party holds one real player (invited above) and AI companions: only the AI answer at once.
	humans := 0
	for _, m := range prof.Party.Members {
		if m.Human {
			humans++
			if m.Ready {
				t.Fatalf("a real player must not be marked ready before answering: %+v", m)
			}
		} else if !m.Ready {
			t.Fatalf("an AI companion answers the ready check at once: %+v", m)
		}
	}
	if waiting != humans {
		t.Fatalf("ready check waits for %d players, want %d", waiting, humans)
	}
	snap := prof.Snapshot()
	restored, err := progression.NewProfile(bundle, "PartyTester", 0)
	if err != nil {
		t.Fatalf("NewProfile(restore): %v", err)
	}
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !restored.InParty() || len(restored.Party.Members) != 3 || restored.Party.TargetWing != 1 || restored.Party.TargetDiff != 2 {
		t.Fatalf("restored party mismatch: %+v", restored.Party)
	}

	// 4. Kick member 0 and LeaveParty -> Synergy bonuses revert to baseline.
	if _, err := restored.KickPartyMember(0); err != nil {
		t.Fatalf("KickPartyMember: %v", err)
	}
	if len(restored.Party.Members) != 2 {
		t.Fatalf("expected 2 members after kick, got %d", len(restored.Party.Members))
	}
	if err := restored.LeaveParty(); err != nil {
		t.Fatalf("LeaveParty: %v", err)
	}
	if restored.InParty() || restored.StatBonuses().MaxHealth != baseHP {
		t.Fatalf("expected LeaveParty to clear party and revert HP: inParty=%v hp=%.1f want=%.1f",
			restored.InParty(), restored.StatBonuses().MaxHealth, baseHP)
	}
}
