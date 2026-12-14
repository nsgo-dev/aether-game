package auth

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// TestEveryErrorCodeIsListed scans the package sources for the codes the handlers and validators answer with, plus the progression name rule codes the create handler passes through, and checks ErrorCodes lists each one.
func TestEveryErrorCodeIsListed(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?:writeError\(w, [^,]+, |Code: )"([a-z_]+)"`)
	found := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			found[m[1]] = true
		}
	}
	for _, c := range []string{progression.NameErrLength, progression.NameErrScript, progression.NameErrReserved, progression.NameErrProfanity} {
		found[c] = true
	}
	if len(found) < 20 {
		t.Fatalf("source scan found only %d codes: %v", len(found), found)
	}
	for c := range found {
		if !slices.Contains(ErrorCodes, c) {
			t.Errorf("error code %q is answered by the API but missing from ErrorCodes", c)
		}
	}
	for _, c := range ErrorCodes {
		if !found[c] {
			t.Errorf("ErrorCodes lists %q, which no handler answers with", c)
		}
	}
}

func TestValidationErrorsCarryADetailRule(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{func() error { _, err := NormalizeAccountName("ab"); return err }(), DetailAccountLength},
		{func() error { _, err := NormalizeAccountName("bad name!"); return err }(), DetailAccountCharset},
		{ValidatePassword("short"), DetailPasswordLength},
		{func() error { _, err := ValidateCharacterName("  "); return err }(), DetailNameEmpty},
		{func() error { _, err := ValidateCharacterName(strings.Repeat("长", 20)); return err }(), DetailNameTooLong},
		{func() error { _, err := ValidateCharacterName("a\tb"); return err }(), DetailNameCharset},
	}
	for _, tc := range cases {
		var ve *ValidationError
		if !errors.As(tc.err, &ve) {
			t.Errorf("error %v is not a ValidationError", tc.err)
			continue
		}
		if ve.Detail != tc.want || !slices.Contains(ValidationDetails, ve.Detail) || !slices.Contains(ErrorCodes, ve.Code) {
			t.Errorf("error %v: detail %q, want %q", tc.err, ve.Detail, tc.want)
		}
	}
}
