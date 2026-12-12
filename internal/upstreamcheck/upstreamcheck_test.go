package upstreamcheck

import (
	"bytes"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const module = "github.com/nsgo-dev/aether-game"

// markers are the lowercase phrases that mark a comment as describing a framework defect the code bypasses.
var markers = []string{
	"workaround",
	"work around",
	"worked around",
	"upstream",
	"framework bug",
	"until nsgo",
	"nsgo-game#",
	"nsgo#",
}

// issueURL matches a link to an NSGo or NSGo Game issue; the NSGo Game repository is reachable both as nsgo-dev/game and as nsgo-dev/nsgo-game.
var issueURL = regexp.MustCompile(`https://github\.com/nsgo-dev/(?:nsgo|game|nsgo-game)/issues/(\d+)`)

// bareRef matches an issue cited by number only ("nsgo#3572", "#3906"). Three digits or more keeps ordinals such as "slot #1" out; the scan only reads comments, so YAML color values like '#332964' never reach it.
var bareRef = regexp.MustCompile(`#(\d{3,})\b`)

// exemption names one comment group, by file and a phrase it contains, that the gate lets through.
type exemption struct {
	path, phrase, reason string
}

// exemptions are comment groups the gate accepts. Every entry must still match a comment group, so a stale entry fails the test and has to be removed.
var exemptions = []exemption{
	{
		path:   "apps/client/character_panel.go",
		phrase: "via upstream FloatingWindow OnPan",
		reason: "names the framework widget that handles dragging; nothing is bypassed",
	},
	{
		path:   "apps/client/gamepad_focus.go",
		phrase: "Upstream gap: core/focus.go MoveFocus / focusStops",
		reason: "pending: the NSGo issue for scoping focus navigation to a non-modal subtree is not filed yet; once it is, the comment must link it and this entry be deleted",
	},
}

// group is one comment block: consecutive comment lines of a file.
type group struct {
	path string
	line int
	text string
}

type violation struct {
	path string
	line int
	msg  string
}

// skipDirs are directory names never scanned: version control, build output and installed packages.
var skipDirs = map[string]bool{
	".git":         true,
	"dist":         true,
	"node_modules": true,
}

// selfDir is this package: its own comments and tables spell out the phrases it searches for.
const selfDir = "internal/upstreamcheck"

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
			t.Fatal("go.mod of " + module + " not found")
		}
		dir = parent
	}
}

// goGroups returns the comment groups of a Go source file as the parser groups them.
func goGroups(path string, src []byte) ([]group, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	groups := make([]group, 0, len(f.Comments))
	for _, cg := range f.Comments {
		var b strings.Builder
		for i, c := range cg.List {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(c.Text)
		}
		groups = append(groups, group{path: path, line: fset.Position(cg.Pos()).Line, text: b.String()})
	}
	return groups, nil
}

// yamlCommentStart returns the byte offset of the comment on a YAML line, or -1. A '#' starts a comment at the beginning of the line or after a space or tab, outside quoted scalars.
func yamlCommentStart(line string) int {
	inSingle, inDouble := false, false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle && (i == 0 || line[i-1] != '\\') {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
				return i
			}
		}
	}
	return -1
}

// yamlGroups returns the comment blocks of a YAML file: consecutive full-line comments form one block, and a trailing comment after a value is a block of its own.
func yamlGroups(path string, src []byte) []group {
	var groups []group
	var cur *group
	lastLine := 0
	for i, line := range strings.Split(string(src), "\n") {
		n := i + 1
		at := yamlCommentStart(line)
		if at < 0 {
			cur = nil
			continue
		}
		text := line[at:]
		if strings.TrimSpace(line[:at]) != "" {
			groups = append(groups, group{path: path, line: n, text: text})
			cur = nil
			continue
		}
		if cur != nil && lastLine == n-1 {
			cur.text += "\n" + text
		} else {
			groups = append(groups, group{path: path, line: n, text: text})
			cur = &groups[len(groups)-1]
		}
		lastLine = n
	}
	return groups
}

// lineOf returns the file line of byte offset off inside g.text.
func lineOf(g group, off int) int {
	return g.line + strings.Count(g.text[:off], "\n")
}

// check returns the violations of one comment group: a marker in a group without any issue link, and a bare issue number whose link the group does not carry.
func check(g group) []violation {
	var out []violation
	lower := strings.ToLower(g.text)
	linked := map[string]bool{}
	for _, m := range issueURL.FindAllStringSubmatch(g.text, -1) {
		linked[m[1]] = true
	}
	if len(linked) == 0 {
		for _, m := range markers {
			if at := strings.Index(lower, m); at >= 0 {
				out = append(out, violation{g.path, lineOf(g, at), "comment mentions " + `"` + m + `"` + " but links no https://github.com/nsgo-dev/(nsgo|game|nsgo-game)/issues/N"})
				break
			}
		}
	}
	for _, m := range bareRef.FindAllStringSubmatchIndex(g.text, -1) {
		num := g.text[m[2]:m[3]]
		if !linked[num] {
			out = append(out, violation{g.path, lineOf(g, m[0]), "bare issue reference #" + num + " without its https://github.com/nsgo-dev/.../issues/" + num + " link"})
		}
	}
	return out
}

// exempt reports whether g is covered by an exemption, and marks the entry used.
func exempt(g group, used []bool) bool {
	for i, e := range exemptions {
		if g.path == e.path && strings.Contains(g.text, e.phrase) {
			used[i] = true
			return true
		}
	}
	return false
}

// scan walks the repository and returns every comment group of its Go and YAML files.
func scan(t *testing.T, root string) []group {
	t.Helper()
	var groups []group
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if skipDirs[d.Name()] || rel == selfDir {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".go" && ext != ".yaml" && ext != ".yml" {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if ext == ".go" {
			gs, err := goGroups(rel, src)
			if err != nil {
				t.Errorf("%s: %v", rel, err)
				return nil
			}
			groups = append(groups, gs...)
			return nil
		}
		groups = append(groups, yamlGroups(rel, src)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return groups
}

func TestFrameworkWorkaroundsLinkTheirIssues(t *testing.T) {
	root := repoRoot(t)
	groups := scan(t, root)
	if len(groups) < 1000 {
		t.Fatalf("scanned only %d comment groups under %s; the walk is not reaching the repository", len(groups), root)
	}
	used := make([]bool, len(exemptions))
	var bad []violation
	for _, g := range groups {
		vs := check(g)
		if len(vs) == 0 || exempt(g, used) {
			continue
		}
		bad = append(bad, vs...)
	}
	sort.Slice(bad, func(i, j int) bool {
		if bad[i].path != bad[j].path {
			return bad[i].path < bad[j].path
		}
		return bad[i].line < bad[j].line
	})
	for _, v := range bad {
		t.Errorf("%s:%d: %s", v.path, v.line, v.msg)
	}
	for i, e := range exemptions {
		if !used[i] {
			t.Errorf("stale exemption: no comment group in %s containing %q needs it any more; delete the entry", e.path, e.phrase)
		}
	}
}

func TestCheckFlagsUnlinkedMarkersAndBareNumbers(t *testing.T) {
	cases := []struct {
		name, text string
		want       int
	}{
		{"marker without link", "// Workaround: skip the cached bind group on Metal.", 1},
		{"marker with link on another line of the block", "// Work around the Metal bind-group churn.\n// Tracked at https://github.com/nsgo-dev/nsgo/issues/3646.", 0},
		{"game repository link", "// The framework bug is https://github.com/nsgo-dev/game/issues/12.", 0},
		{"nsgo-game link", "// Remove once https://github.com/nsgo-dev/nsgo-game/issues/3907 is fixed upstream.", 0},
		{"bare short reference is both an unlinked marker and a bare number", "// Avoids MTLBuffer churn (nsgo-dev/nsgo#3572).", 2},
		{"bare number alone", "// Same limit as before, see #3906.", 1},
		{"bare number with a different link", "// See #3901; related https://github.com/nsgo-dev/nsgo-game/issues/3908.", 1},
		{"bare number next to its own link", "// [nsgo-game#3636](https://github.com/nsgo-dev/nsgo-game/issues/3636)", 0},
		{"link to another repository does not count", "// Workaround for https://github.com/other/repo/issues/1.", 1},
		{"until nsgo phrase", "// Keep this until NSGo exposes per-peer addresses.", 1},
		{"unrelated comment", "// Slot #1 is the normal attack; 3 hits chain a finisher.", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := check(group{path: "x.go", line: 10, text: c.text}); len(got) != c.want {
				t.Fatalf("check(%q) = %v, want %d violations", c.text, got, c.want)
			}
		})
	}
}

func TestCheckReportsMarkerLine(t *testing.T) {
	got := check(group{path: "x.go", line: 40, text: "// First line.\n// Second line.\n// A workaround lives here."})
	if len(got) != 1 || got[0].line != 42 {
		t.Fatalf("check = %v, want one violation on line 42", got)
	}
}

func TestGoGroupsReadOnlyComments(t *testing.T) {
	src := []byte("package p\n\n// Doc of F.\n// Workaround here.\nfunc F() string { return \"workaround in a string\" }\n\n/* block\n   upstream */\nvar V = 1\n")
	gs, err := goGroups("p.go", src)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 || gs[0].line != 3 || gs[1].line != 7 {
		t.Fatalf("goGroups = %+v, want groups at lines 3 and 7", gs)
	}
	if strings.Contains(gs[0].text, "string") {
		t.Fatalf("goGroups read a string literal into a comment: %q", gs[0].text)
	}
}

func TestYAMLGroups(t *testing.T) {
	src := []byte("# head one\n# head two\nkey: value # trailing\ncolor: '#332964'\nquoted: \"a # b\"\n\n  # indented\nlist: [a]\n")
	gs := yamlGroups("a.yaml", src)
	want := []group{
		{"a.yaml", 1, "# head one\n# head two"},
		{"a.yaml", 3, "# trailing"},
		{"a.yaml", 7, "# indented"},
	}
	if len(gs) != len(want) {
		t.Fatalf("yamlGroups = %+v, want %+v", gs, want)
	}
	for i := range want {
		if gs[i] != want[i] {
			t.Fatalf("yamlGroups[%d] = %+v, want %+v", i, gs[i], want[i])
		}
	}
}

func TestYAMLColorIsNotAReference(t *testing.T) {
	for _, g := range yamlGroups("a.yaml", []byte("ground: '#332964'\nbackground: \"#162033\"\n")) {
		if vs := check(g); len(vs) != 0 {
			t.Fatalf("color value reported as %v", vs)
		}
	}
}
