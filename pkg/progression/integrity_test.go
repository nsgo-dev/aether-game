package progression

import (
	"math"
	"strconv"
	"testing"
)

// TestSendMailRejectsOverflowingAmounts covers the postage+gold overflow: an attached gold amount near math.MaxInt used to wrap totalCost negative and pass the balance check, and amounts beyond uint32 were truncated into the letter.
func TestSendMailRejectsOverflowingAmounts(t *testing.T) {
	p := newHardeningProfile(t, "Sender")
	p.Gold = 1000
	cases := []struct {
		name          string
		gold, codGold int
		bagSlot       int
	}{
		{"max int gold", math.MaxInt, 0, -1},
		{"max int minus postage", math.MaxInt - MailPostageGold + 1, 0, -1},
		{"gold beyond uint32", math.MaxUint32 + 1, 0, -1},
		{"gold beyond MaxGold", MaxGold + 1, 0, -1},
		{"oversized cod", 0, math.MaxUint32 + 7, 0},
		{"negative gold", -1, 0, -1},
		{"gold above balance minus postage", 996, 0, -1},
	}
	for _, c := range cases {
		bagBefore := p.Bag.Slot(0)
		if _, err := p.SendMail("Friend", c.gold, c.bagSlot, c.codGold); err == nil {
			t.Fatalf("%s: SendMail must be refused", c.name)
		}
		if p.Gold != 1000 {
			t.Fatalf("%s: refused SendMail changed Gold to %d", c.name, p.Gold)
		}
		if after := p.Bag.Slot(0); after.Item != bagBefore.Item || after.Count != bagBefore.Count {
			t.Fatalf("%s: refused SendMail touched the bag", c.name)
		}
	}
	m, err := p.SendMail("Friend", 995, -1, 0)
	if err != nil || p.Gold != 0 || m.Gold != 995 {
		t.Fatalf("exact balance send: err=%v gold=%d mail=%d", err, p.Gold, m.Gold)
	}
	p.RefundSentMail(m)
	if p.Gold != 1000 {
		t.Fatalf("refund must restore postage and gold, got %d", p.Gold)
	}
	// A refund never pushes the balance past MaxGold.
	p.Gold = MaxGold - 1
	p.RefundSentMail(MailRecord{Gold: math.MaxUint32})
	if p.Gold != MaxGold {
		t.Fatalf("refund must cap at MaxGold, got %d", p.Gold)
	}
}

// TestSendMailStripsLocalRealmSuffix treats "Name-<local realm>" as the local character Name (the self-mail guard included).
func TestSendMailStripsLocalRealmSuffix(t *testing.T) {
	if got := StripLocalRealm("  Bob-" + LocalRealmName + " "); got != "Bob" {
		t.Fatalf("StripLocalRealm = %q", got)
	}
	if got := StripLocalRealm("Bob-风鸣群岛"); got != "Bob-风鸣群岛" {
		t.Fatalf("a foreign realm suffix must be kept, got %q", got)
	}
	p := newHardeningProfile(t, "Alice")
	p.Gold = 100
	if _, err := p.SendMail("ALICE-"+LocalRealmName, 0, -1, 0); err == nil || p.Gold != 100 {
		t.Fatalf("mail to self with the realm suffix must be refused: err=%v gold=%d", err, p.Gold)
	}
}

// TestCreditGoldCapsAtMaxGold keeps rewards, mail claims and bank transfers from pushing a balance past MaxGold.
func TestCreditGoldCapsAtMaxGold(t *testing.T) {
	p := newHardeningProfile(t, "Rich")
	p.Gold = MaxGold - 10
	if got := p.creditGold(25); got != 10 || p.Gold != MaxGold {
		t.Fatalf("creditGold credited %d, gold %d", got, p.Gold)
	}
	if got := p.creditGold(-5); got != 0 || p.Gold != MaxGold {
		t.Fatalf("negative credit must be ignored: credited %d gold %d", got, p.Gold)
	}
	p.BankGold = 50
	if _, err := p.WithdrawGoldFromBank(50); err == nil || p.BankGold != 50 {
		t.Fatalf("withdraw into a capped purse must be refused: err=%v bank=%d", err, p.BankGold)
	}
	p.Gold, p.BankGold = 100, MaxGold-40
	if n, err := p.DepositGoldToBank(100); err != nil || n != 40 || p.BankGold != MaxGold || p.Gold != 60 {
		t.Fatalf("deposit must stop at the vault cap: n=%d err=%v bank=%d gold=%d", n, err, p.BankGold, p.Gold)
	}
	p.Gold = MaxGold - 5
	p.EnsureEconomyInitialized()
	p.Economy.Mails = []MailRecord{{ID: 900, Sender: "系统", Subject: "gold", Gold: 10}}
	if _, err := p.ClaimMail(0); err == nil || p.Gold != MaxGold-5 || p.Economy.Mails[0].Claimed {
		t.Fatalf("claiming gold past MaxGold must be refused and keep the letter: err=%v gold=%d", err, p.Gold)
	}
}

// TestRestoreMovesGoldAboveCapIntoVault keeps carried gold above MaxGold (a save written before every credit was capped) by moving the excess into the Warehouse Vault, and only cuts what fits nowhere.
func TestRestoreMovesGoldAboveCapIntoVault(t *testing.T) {
	src := newHardeningProfile(t, "Rich")
	snap := src.Snapshot()
	snap.Gold = MaxGold + 400_000_000
	snap.BankGold = 1000
	p := newHardeningProfile(t, "Rich")
	if err := p.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p.Gold != MaxGold || p.BankGold != 1000+400_000_000 {
		t.Fatalf("excess gold must move into the vault: gold=%d bank=%d", p.Gold, p.BankGold)
	}
	vaulted := false
	for _, c := range p.RestoreChanges {
		vaulted = vaulted || (c.Container == RestoreChangeNumeric && c.Slot == RestoreFieldGoldToVault && c.From == "1000" && c.To == "400001000")
	}
	if !vaulted {
		t.Fatalf("the move into the vault must be reported: %+v", p.RestoreChanges)
	}

	// A full vault takes nothing; only then is the excess cut.
	snap.BankGold = MaxGold
	q := newHardeningProfile(t, "Rich")
	if err := q.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if q.Gold != MaxGold || q.BankGold != MaxGold {
		t.Fatalf("with a full vault gold must clamp: gold=%d bank=%d", q.Gold, q.BankGold)
	}
}

// TestRestoreClampsNumericFields bounds corrupted numeric save fields on Restore and reports each correction in RestoreChanges.
func TestRestoreClampsNumericFields(t *testing.T) {
	src := newHardeningProfile(t, "Corrupt")
	snap := src.Snapshot()
	snap.Gold = -5
	snap.BankGold = MaxGold + 1000
	snap.Level = 5000
	snap.SkillRanks = map[string]int{"some-skill": 99, "other-skill": 0, "fine-skill": 3}
	snap.Enhance[0] = 42
	snap.Enhance[1] = -3

	p := newHardeningProfile(t, "Corrupt")
	if err := p.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	// A restored level is clamped to the data/stats.yaml level cap, which is far below MaxProfileLevel.
	if p.Gold != 0 || p.BankGold != MaxGold || p.Level != LevelCap() {
		t.Fatalf("gold/bank/level not clamped: %d %d %d", p.Gold, p.BankGold, p.Level)
	}
	if p.SkillRanks["some-skill"] != MaxSkillRank || p.SkillRanks["other-skill"] != 1 || p.SkillRanks["fine-skill"] != 3 {
		t.Fatalf("skill ranks not clamped: %+v", p.SkillRanks)
	}
	if p.Enhance[0] != MaxEnhanceLevel || p.Enhance[1] != 0 {
		t.Fatalf("enhance not clamped: %v", p.Enhance[:2])
	}
	reported := map[string]ItemRestoreChange{}
	for _, c := range p.RestoreChanges {
		if c.Container == RestoreChangeNumeric {
			reported[c.Slot] = c
		}
	}
	for field, want := range map[string][2]string{
		"gold":                 {"-5", "0"},
		"skillRank:some-skill": {"99", "5"},
		"level":                {"5000", strconv.Itoa(LevelCap())},
		"enhance:weapon":       {"42", "10"},
	} {
		c, ok := reported[field]
		if !ok || c.From != want[0] || c.To != want[1] {
			t.Fatalf("correction of %s not reported as %v: %+v (all %+v)", field, want, c, reported)
		}
	}
	if _, ok := reported["skillRank:fine-skill"]; ok {
		t.Fatal("valid values must not be reported")
	}

	// A clean save reports no numeric corrections.
	clean := newHardeningProfile(t, "Clean")
	if err := clean.Restore(src.Snapshot()); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	for _, c := range clean.RestoreChanges {
		if c.Container == RestoreChangeNumeric {
			t.Fatalf("clean save reported a numeric correction: %+v", c)
		}
	}
}

// TestRestoreRefundsTalentsBeyondBudget refunds the class talents of a save that spent more points than its level grants.
func TestRestoreRefundsTalentsBeyondBudget(t *testing.T) {
	src := newHardeningProfile(t, "Talented")
	cls := src.bundle.ClassByIndex(src.Class)
	list := src.bundle.TalentsForClass(cls.ID)
	if len(list) < 2 {
		t.Skip("class has fewer than two talents")
	}
	snap := src.Snapshot()
	// Level 3 earns one talent point (data/talents.yaml points), so two spent points are over budget.
	snap.Level = 3
	snap.Talents = map[string]int{list[0].ID: 1, list[1].ID: 1}
	p := newHardeningProfile(t, "Talented")
	if err := p.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if p.TalentPointsEarned() != 1 {
		t.Fatalf("level 3 must earn 1 talent point, got %d", p.TalentPointsEarned())
	}
	if p.Talents[list[0].ID] != 0 || p.Talents[list[1].ID] != 0 || p.AvailableTalentPoints() != 1 {
		t.Fatalf("over-budget talents must be refunded: %+v", p.Talents)
	}
	found := false
	for _, c := range p.RestoreChanges {
		found = found || (c.Container == RestoreChangeNumeric && c.Slot == "talentPoints")
	}
	if !found {
		t.Fatalf("talent refund not reported: %+v", p.RestoreChanges)
	}
}

// TestPushMailSkipsRedeliveredRef accepts each idempotent letter once, even across a save/restore.
func TestPushMailSkipsRedeliveredRef(t *testing.T) {
	p := newHardeningProfile(t, "Recipient")
	p.EnsureEconomyInitialized()
	p.Economy.Mails = nil
	m := MailRecord{Sender: "拍卖行", Subject: "sale", Gold: 100, Ref: "ah:1:x"}
	for range 2 {
		if err := p.PushMail(m); err != nil {
			t.Fatalf("PushMail: %v", err)
		}
	}
	if gold, _ := attachmentCount(p.Economy.Mails); gold != 100 {
		t.Fatalf("redelivered letter credited twice: %d gold attached", gold)
	}
	restored := newHardeningProfile(t, "Recipient")
	if err := restored.Restore(p.Snapshot()); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if err := restored.PushMail(m); err != nil {
		t.Fatalf("PushMail: %v", err)
	}
	if gold, _ := attachmentCount(restored.Economy.Mails); gold != 100 {
		t.Fatalf("redelivery after restore credited twice: %d gold attached", gold)
	}
	// The ring stays bounded.
	for i := range MaxDeliveredMailRefs + 10 {
		restored.Economy.Mails = nil
		_ = restored.PushMail(MailRecord{Sender: "x", Subject: "y", Ref: "r" + string(rune('a'+i%26)) + string(rune('0'+i/26))})
	}
	if n := len(restored.Economy.DeliveredRefs); n > MaxDeliveredMailRefs {
		t.Fatalf("DeliveredRefs grew to %d", n)
	}
}
