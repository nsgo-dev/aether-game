package progression

import (
	"errors"
	"testing"
)

func nameErrCode(err error) string {
	var ne *NameError
	if errors.As(err, &ne) {
		return ne.Code
	}
	return ""
}

func TestValidateCharacterNameLength(t *testing.T) {
	for _, ok := range []string{"Amy", "星澜客", "Abcdefghijklmnop", "  Aster  "} {
		if _, err := ValidateCharacterName(ok); err != nil {
			t.Errorf("ValidateCharacterName(%q) = %v, want ok", ok, err)
		}
	}
	for _, bad := range []string{"", "Al", "星澜", "Abcdefghijklmnopq"} {
		if _, err := ValidateCharacterName(bad); nameErrCode(err) != NameErrLength {
			t.Errorf("ValidateCharacterName(%q) = %v, want %s", bad, err, NameErrLength)
		}
	}
	if got, _ := ValidateCharacterName("  Aster  "); got != "Aster" {
		t.Fatalf("names are trimmed, got %q", got)
	}
	// 11 CJK characters fit the 16 character rule but not the 32 byte wire limit.
	if _, err := ValidateCharacterName("星星星星星星星星星星星"); nameErrCode(err) != NameErrLength {
		t.Fatalf("a name over protocol.MaxNameLen bytes must be refused, got %v", err)
	}
}

func TestValidateCharacterNameScript(t *testing.T) {
	for _, ok := range []string{"さくら姫", "カタナ丸", "Aster01"} {
		if _, err := ValidateCharacterName(ok); err != nil {
			t.Errorf("ValidateCharacterName(%q) = %v, want ok", ok, err)
		}
	}
	cyrillicA, zeroWidth := string(rune(0x0410)), string(rune(0x200B))
	for _, bad := range []string{"Am ber", "Aster!", "Ambér", cyrillicA + "mber", "笑😀笑", "12345", "カ・タ・ナ", "Amb" + zeroWidth + "ber"} {
		if _, err := ValidateCharacterName(bad); nameErrCode(err) != NameErrScript {
			t.Errorf("ValidateCharacterName(%q) = %v, want %s", bad, err, NameErrScript)
		}
	}
	// Full-width letters are normalized to ASCII.
	if got, err := ValidateCharacterName("Ａｓｔｅｒ"); err != nil || got != "Aster" {
		t.Fatalf("full-width name = %q, %v; want Aster", got, err)
	}
}

func TestValidateNamesRejectReservedAndProfanity(t *testing.T) {
	for _, bad := range []string{"GMAster", "Admin", "ADMlN", "管理员", "艾琳娜", "System"} {
		if _, err := ValidateCharacterName(bad); nameErrCode(err) != NameErrReserved {
			t.Errorf("ValidateCharacterName(%q) = %v, want %s", bad, err, NameErrReserved)
		}
		if _, err := ValidateGuildName(bad); nameErrCode(err) != NameErrReserved {
			t.Errorf("ValidateGuildName(%q) = %v, want %s", bad, err, NameErrReserved)
		}
	}
	for _, bad := range []string{"xXfuckXx", "Sh1tLord", "大傻逼"} {
		if _, err := ValidateCharacterName(bad); nameErrCode(err) != NameErrProfanity {
			t.Errorf("ValidateCharacterName(%q) = %v, want %s", bad, err, NameErrProfanity)
		}
		if _, err := ValidateGuildName(bad); nameErrCode(err) != NameErrProfanity {
			t.Errorf("ValidateGuildName(%q) = %v, want %s", bad, err, NameErrProfanity)
		}
	}
}

func TestValidateGuildNameAndTag(t *testing.T) {
	if got, err := ValidateGuildName("Night Watch"); err != nil || got != "Night Watch" {
		t.Fatalf("guild name with a single space = %q, %v", got, err)
	}
	if _, err := ValidateGuildName("Night  Watch"); nameErrCode(err) != NameErrScript {
		t.Fatalf("double space must be refused, got %v", err)
	}
	if _, err := ValidateGuildName("长风"); nameErrCode(err) != NameErrLength {
		t.Fatalf("two-character guild name must be refused, got %v", err)
	}
	if tag, err := ValidateGuildTag("", "星辰旅团"); err != nil || tag != "星辰" {
		t.Fatalf("default tag = %q, %v; want the first two characters", tag, err)
	}
	for _, bad := range []string{"A", "TOOLONG", "A!", "GM"} {
		if _, err := ValidateGuildTag(bad, "Night Watch"); err == nil {
			t.Errorf("ValidateGuildTag(%q) must fail", bad)
		}
	}
}

func TestNameKeyTreatsCaseAndConfusablesAsDuplicates(t *testing.T) {
	same := [][2]string{{"Alice", "ALICE"}, {"Alice", "AIice"}, {"Bob", "B0b"}, {"Ramen", "Rarnen"}, {"Aster", "Ａｓｔｅｒ"}, {"Cyra", string(rune(0x0421)) + "yra"}}
	for _, p := range same {
		if NameKey(p[0]) != NameKey(p[1]) {
			t.Errorf("NameKey(%q) != NameKey(%q)", p[0], p[1])
		}
	}
	if NameKey("Aster") == NameKey("Ester") {
		t.Fatal("distinct names must keep distinct keys")
	}
}

func TestMemoryStoreNameKeys(t *testing.T) {
	m := NewMemoryStore()
	key := NameKey("Alice")
	if _, ok, _ := m.NameKeyOwner(key); ok {
		t.Fatal("fresh store must not hold the key")
	}
	if err := m.ClaimNameKey(key, "Alice"); err != nil {
		t.Fatal(err)
	}
	if owner, ok, _ := m.NameKeyOwner(NameKey("AIice")); !ok || owner != "Alice" {
		t.Fatalf("look-alike lookup = %q, %v; want Alice", owner, ok)
	}
	if err := m.ReleaseNameKey(key, "Someone"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := m.NameKeyOwner(key); !ok {
		t.Fatal("only the holder may release the key")
	}
	_ = m.ReleaseNameKey(key, "alice")
	if _, ok, _ := m.NameKeyOwner(key); ok {
		t.Fatal("the holder's release must free the key")
	}
}

func TestMaskChatMasksFilteredWords(t *testing.T) {
	if got := MaskChat("你个傻逼 shit"); got != "你个** ****" {
		t.Fatalf("MaskChat = %q", got)
	}
}
