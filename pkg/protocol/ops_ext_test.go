package protocol

import "testing"

// A Join carrying the version and locale fields round-trips them through the wire format; a Join without them (an older client) reads as the legacy version and the default locale.
func TestJoinVersionAndLocaleRoundTrip(t *testing.T) {
	raw := EncodeJoin(Join{Name: "Hero", Class: 1, Ext: ClientJoinExt("en-US")})
	j, err := DecodeJoin(raw)
	if err != nil {
		t.Fatal(err)
	}
	if v := JoinClientVersion(j); v != ProtocolVersion {
		t.Fatalf("version = %d, want %d", v, ProtocolVersion)
	}
	if l := JoinLocale(j); l != LocaleEN {
		t.Fatalf("locale = %q, want %q", l, LocaleEN)
	}

	legacy, err := DecodeJoin(EncodeJoin(Join{Name: "Old", Class: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if v := JoinClientVersion(legacy); v != ProtocolVersionLegacy {
		t.Fatalf("legacy version = %d, want %d", v, ProtocolVersionLegacy)
	}
	if l := JoinLocale(legacy); l != LocaleZH {
		t.Fatalf("legacy locale = %q, want %q", l, LocaleZH)
	}

	malformed := Join{Ext: []ExtField{{Tag: ExtTagClientVersion, Data: []byte{9}}}}
	if v := JoinClientVersion(malformed); v != ProtocolVersionLegacy {
		t.Fatalf("a malformed version field = %d, want the legacy version", v)
	}
}

func TestVersionCheck(t *testing.T) {
	for _, tc := range []struct {
		version, min uint16
		code         uint8
		ok           bool
	}{
		{ProtocolVersionLegacy, 0, 0, true},
		{ProtocolVersion, 0, 0, true},
		{ProtocolVersionLegacy - 1, 0, JoinRejectClientTooOld, false},
		{ProtocolVersionLegacy, ProtocolVersion, JoinRejectClientTooOld, false},
		{ProtocolVersion + 1, 0, JoinRejectClientTooNew, false},
	} {
		code, ok := VersionCheck(tc.version, tc.min)
		if code != tc.code || ok != tc.ok {
			t.Errorf("VersionCheck(%d, %d) = %d %v, want %d %v", tc.version, tc.min, code, ok, tc.code, tc.ok)
		}
	}
}

func TestOpsRejectCodesAreDistinctFromCoreCodes(t *testing.T) {
	seen := map[uint8]bool{JoinRejectGeneric: true, JoinRejectNameOnline: true, JoinRejectServerFull: true, JoinRejectRateLimited: true}
	for _, c := range OpsJoinRejectCodes {
		if seen[c] {
			t.Fatalf("reject code %d is reused", c)
		}
		if c < ExtRangeOpsSocial || c > ExtRangeOpsSocial+0x0F {
			t.Fatalf("reject code %#x is outside the ops range", c)
		}
		seen[c] = true
	}
}

func TestReportCategories(t *testing.T) {
	for c := uint8(0); c < ReportCategoryCount; c++ {
		key := ReportCategoryKey(c)
		got, ok := ParseReportCategory(key)
		if key == "" || !ok || got != c {
			t.Fatalf("category %d: key %q parses to %d %v", c, key, got, ok)
		}
	}
	if _, ok := ParseReportCategory("nonsense"); ok {
		t.Fatal("an unknown category must not parse")
	}
	if ReportCategoryKey(ReportCategoryCount) != "" {
		t.Fatal("an out-of-range category has no key")
	}
}

// The report command travels as a name-addressed social command and decodes to the same fields.
func TestSocialReportCommandRoundTrip(t *testing.T) {
	cmd := SocialCommand(CmdFriendAction, SocialCmd{Op: SocialOpReport, A: uint32(ReportCategoryCheating), Name: "Speedy", Text: "flies through walls"})
	dec, err := DecodeCommand(EncodeCommand(cmd))
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := ExtGet(*dec.Ext, ExtTagSocialCmd)
	if !ok {
		t.Fatal("no social command field")
	}
	c, err := DecodeSocialCmd(raw)
	if err != nil {
		t.Fatal(err)
	}
	if c.Op != SocialOpReport || c.A != uint32(ReportCategoryCheating) || c.Name != "Speedy" || c.Text != "flies through walls" {
		t.Fatalf("decoded %+v", c)
	}
}
