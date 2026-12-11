package protocol

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// reasonConstPrefixes maps the name prefix of each family of reason constants to its registry domain.
var reasonConstPrefixes = map[string]string{
	"CastFail":      ReasonDomainCast,
	"JoinReject":    ReasonDomainJoin,
	"InstanceQueue": ReasonDomainInstanceQueue,
}

// reasonLike matches constant names that read as a reason, rejection or failure code; any such constant outside a known family must be added to the registry under a new domain (and to reasonConstPrefixes).
var reasonLike = regexp.MustCompile(`(Fail|Reject|Reason|Denied|Refused|ErrCode)`)

// TestEveryReasonConstantIsRegistered parses the package sources and checks that each reason constant family has exactly as many registered codes as constants, so a code added in any file (including other groups' ext files) cannot reach clients without a localized message.
func TestEveryReasonConstantIsRegistered(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	perDomain := map[string][]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for _, n := range vs.Names {
					name := n.Name
					if !ast.IsExported(name) || strings.HasSuffix(name, "Count") || strings.HasPrefix(name, "Event") || strings.HasPrefix(name, "ExtTag") || strings.HasPrefix(name, "Cmd") || strings.HasPrefix(name, "Msg") || strings.HasPrefix(name, "Max") || strings.HasPrefix(name, "ReasonDomain") {
						continue
					}
					matched := false
					for prefix, domain := range reasonConstPrefixes {
						if strings.HasPrefix(name, prefix) {
							perDomain[domain] = append(perDomain[domain], name)
							matched = true
						}
					}
					if !matched && reasonLike.MatchString(name) {
						t.Errorf("%s: %s looks like a reason code but belongs to no registered family; register it with RegisterReasonCodes under a domain and add its prefix to reasonConstPrefixes", f, name)
					}
				}
			}
		}
	}
	registered := map[string]int{}
	for _, r := range ReasonCodes() {
		registered[r.Domain]++
		if r.Name == "" || strings.ContainsAny(r.Name, " .") {
			t.Errorf("reason %s/%d has an invalid name %q", r.Domain, r.Code, r.Name)
		}
	}
	for domain, names := range perDomain {
		if registered[domain] != len(names) {
			t.Errorf("domain %s: %d constants %v but %d registered codes", domain, len(names), names, registered[domain])
		}
	}
}

func TestReasonRegistryLookupAndKeys(t *testing.T) {
	r, ok := LookupReason(ReasonDomainJoin, JoinRejectBanned)
	if !ok || r.Key() != "reason.join.banned" {
		t.Fatalf("LookupReason(join, banned) = %+v, %v", r, ok)
	}
	if _, ok := LookupReason(ReasonDomainJoin, 250); ok {
		t.Fatal("an unregistered code must not resolve")
	}
	codes := ReasonCodes()
	for i := 1; i < len(codes); i++ {
		a, b := codes[i-1], codes[i]
		if a.Domain > b.Domain || (a.Domain == b.Domain && a.Code >= b.Code) {
			t.Fatalf("ReasonCodes not sorted or duplicated at %d: %+v then %+v", i, a, b)
		}
	}
	// A new join code round-trips through the wire.
	raw := EncodeJoinReject(JoinReject{Code: JoinRejectVersionMismatch, Reason: "x"})
	got, err := DecodeJoinReject(raw)
	if err != nil || got.Code != JoinRejectVersionMismatch {
		t.Fatalf("join reject round trip = %+v, %v", got, err)
	}
}
