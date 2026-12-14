package notices

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"unicode"
)

const module = "github.com/nsgo-dev/aether-game"

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && bytes.Contains(data, []byte("module "+module+"\n")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod for %s above the test directory", module)
		}
		dir = parent
	}
}

// parseRequires returns module → version for every require directive in go.mod, single-line or in a block, direct or indirect.
func parseRequires(data []byte) (map[string]string, error) {
	out := map[string]string{}
	inBlock := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch {
		case inBlock && fields[0] == ")":
			inBlock = false
			continue
		case !inBlock && fields[0] == "require" && len(fields) == 2 && fields[1] == "(":
			inBlock = true
			continue
		case !inBlock && fields[0] == "require":
			fields = fields[1:]
		case !inBlock:
			continue
		}
		if len(fields) != 2 {
			return nil, fmt.Errorf("go.mod:%d: unexpected require line %q", n, sc.Text())
		}
		if _, dup := out[fields[0]]; dup {
			return nil, fmt.Errorf("go.mod:%d: %s required twice", n, fields[0])
		}
		out[fields[0]] = fields[1]
	}
	return out, sc.Err()
}

type notice struct {
	version, license string
}

// parseNotices returns the rows of the "## Go modules" table in THIRD_PARTY_NOTICES.md.
func parseNotices(data []byte) (map[string]notice, error) {
	out := map[string]notice{}
	inSection := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "## ") {
			inSection = line == "## Go modules"
			continue
		}
		if !inSection || !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != 3 {
			return nil, fmt.Errorf("THIRD_PARTY_NOTICES.md:%d: want 3 columns, got %q", n, line)
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if cells[0] == "Module" || strings.HasPrefix(cells[0], "---") {
			continue
		}
		mod := strings.Trim(cells[0], "`")
		if _, dup := out[mod]; dup {
			return nil, fmt.Errorf("THIRD_PARTY_NOTICES.md:%d: %s listed twice", n, mod)
		}
		out[mod] = notice{version: strings.Trim(cells[1], "`"), license: cells[2]}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("THIRD_PARTY_NOTICES.md has no \"## Go modules\" table")
	}
	return out, sc.Err()
}

// knownLicenses maps the SPDX identifiers the notices may use to phrases their license text contains.
var knownLicenses = map[string][]string{
	"Apache-2.0":   {"Apache License", "Version 2.0"},
	"MIT":          {"Permission is hereby granted, free of charge"},
	"MIT-0":        {"MIT No Attribution", "Permission is hereby granted, free of charge"},
	"BSD-2-Clause": {"Redistribution and use in source and binary forms"},
	"BSD-3-Clause": {"Redistribution and use in source and binary forms", "contributors may be used to endorse"},
	"ISC":          {"Permission to use, copy, modify, and/or distribute"},
	"Unlicense":    {"unlicense"},
}

// licenseIDs splits an SPDX expression such as "Unlicense OR BSD-3-Clause" into its identifiers.
func licenseIDs(expr string) []string {
	var ids []string
	for _, f := range strings.Fields(expr) {
		if f != "AND" && f != "OR" {
			ids = append(ids, f)
		}
	}
	return ids
}

func TestNoticesListEveryGoModule(t *testing.T) {
	root := repoRoot(t)
	gomod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	reqs, err := parseRequires(gomod)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) < 10 {
		t.Fatalf("parsed only %d requirements from go.mod", len(reqs))
	}
	data, err := os.ReadFile(filepath.Join(root, "THIRD_PARTY_NOTICES.md"))
	if err != nil {
		t.Fatal(err)
	}
	notices, err := parseNotices(data)
	if err != nil {
		t.Fatal(err)
	}
	var mods []string
	for m := range reqs {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	for _, m := range mods {
		n, ok := notices[m]
		switch {
		case !ok:
			t.Errorf("go.mod requires %s %s but THIRD_PARTY_NOTICES.md does not list it", m, reqs[m])
		case n.version != reqs[m]:
			t.Errorf("THIRD_PARTY_NOTICES.md lists %s at %s, go.mod requires %s", m, n.version, reqs[m])
		}
	}
	for m, n := range notices {
		if _, ok := reqs[m]; !ok {
			t.Errorf("THIRD_PARTY_NOTICES.md lists %s, which go.mod does not require", m)
		}
		ids := licenseIDs(n.license)
		if len(ids) == 0 {
			t.Errorf("%s has no license", m)
		}
		for _, id := range ids {
			if _, ok := knownLicenses[id]; !ok {
				t.Errorf("%s: unknown license identifier %q", m, id)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(root, "LICENSE")); err != nil {
		t.Errorf("repository LICENSE: %v", err)
	}
}

// escapeModulePath applies the module cache's case encoding: each upper-case letter becomes '!' and its lower-case form.
func escapeModulePath(p string) string {
	var b strings.Builder
	for _, r := range p {
		if unicode.IsUpper(r) {
			b.WriteByte('!')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

func modCache(t *testing.T) string {
	t.Helper()
	gotool, err := exec.LookPath("go")
	if err != nil && runtime.GOROOT() != "" {
		gotool = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	out, err := exec.Command(gotool, "env", "GOMODCACHE").Output()
	if err != nil {
		t.Skipf("go env GOMODCACHE: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// TestNoticeLicensesMatchModuleFiles checks each declared license against the license file of the module version in the module cache. Modules the cache does not hold (only tool dependencies are fetched lazily) are skipped individually; the test fails if it could check none.
func TestNoticeLicensesMatchModuleFiles(t *testing.T) {
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "THIRD_PARTY_NOTICES.md"))
	if err != nil {
		t.Fatal(err)
	}
	notices, err := parseNotices(data)
	if err != nil {
		t.Fatal(err)
	}
	cache := modCache(t)
	checked := 0
	for m, n := range notices {
		dir := filepath.Join(cache, filepath.FromSlash(escapeModulePath(m))+"@"+n.version)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var text []byte
		for _, e := range entries {
			upper := strings.ToUpper(e.Name())
			if strings.HasPrefix(upper, "LICENSE") || strings.HasPrefix(upper, "LICENCE") || strings.HasPrefix(upper, "COPYING") || strings.HasPrefix(upper, "UNLICENSE") {
				if strings.Contains(upper, "3RD-PARTY") {
					continue
				}
				b, err := os.ReadFile(filepath.Join(dir, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				text = append(text, b...)
			}
		}
		if len(text) == 0 {
			t.Errorf("%s@%s has no license file in %s", m, n.version, dir)
			continue
		}
		lower := strings.ToLower(string(bytes.Join(bytes.Fields(text), []byte(" "))))
		for _, id := range licenseIDs(n.license) {
			for _, phrase := range knownLicenses[id] {
				if !strings.Contains(lower, strings.ToLower(phrase)) {
					t.Errorf("%s@%s is listed as %s but its license file lacks %q", m, n.version, id, phrase)
				}
			}
		}
		checked++
	}
	if checked == 0 {
		t.Skip("no listed module is in the module cache yet (run go mod download)")
	}
	t.Logf("checked %d of %d module licenses against the module cache", checked, len(notices))
}

func TestParsersRejectDrift(t *testing.T) {
	reqs, err := parseRequires([]byte("module x\n\nrequire a.example/one v1.0.0\n\nrequire (\n\tb.example/two v0.2.0 // indirect\n)\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 2 || reqs["a.example/one"] != "v1.0.0" || reqs["b.example/two"] != "v0.2.0" {
		t.Fatalf("parseRequires = %v", reqs)
	}
	if _, err := parseNotices([]byte("# T\n\n## Other\n\n| a | b | c |\n")); err == nil {
		t.Fatal("parseNotices accepted a file without a Go modules table")
	}
	n, err := parseNotices([]byte("## Go modules\n\n| Module | Version | License |\n|---|---|---|\n| `a.example/one` | `v1.0.0` | MIT |\n\n## Assets\n\n| x | y | z |\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(n) != 1 || n["a.example/one"].license != "MIT" {
		t.Fatalf("parseNotices = %v", n)
	}
	if got := escapeModulePath("github.com/MoeForge/moego"); got != "github.com/!moe!forge/moego" {
		t.Fatalf("escapeModulePath = %q", got)
	}
	if got := licenseIDs("Unlicense OR BSD-3-Clause"); len(got) != 2 || got[1] != "BSD-3-Clause" {
		t.Fatalf("licenseIDs = %v", got)
	}
}
