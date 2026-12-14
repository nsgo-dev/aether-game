package docscheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// writeDocs reports whether the run regenerates docs/facts.yaml and the generated doc blocks instead of checking them.
func writeDocs() bool { return os.Getenv("AETHER_WRITE_DOCS") == "1" }

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func readDoc(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func factMap(t *testing.T) map[string]int {
	t.Helper()
	facts, err := Facts()
	if err != nil {
		t.Fatal(err)
	}
	m := make(map[string]int, len(facts))
	for _, f := range facts {
		m[f.Key] = f.Value
	}
	return m
}

// TestFactsFileUpToDate keeps docs/facts.yaml equal to what the loaded data says.
func TestFactsFileUpToDate(t *testing.T) {
	root := repoRoot(t)
	facts, err := Facts()
	if err != nil {
		t.Fatal(err)
	}
	keys, err := Keybinds(root)
	if err != nil {
		t.Fatal(err)
	}
	want := FactsYAML(facts, keys)
	path := filepath.Join(root, "docs", "facts.yaml")
	if writeDocs() {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (generate it with AETHER_WRITE_DOCS=1 go test ./internal/docscheck)", err)
	}
	if string(got) != want {
		t.Fatalf("docs/facts.yaml is stale; regenerate with AETHER_WRITE_DOCS=1 go test ./internal/docscheck. Want:\n%s", want)
	}
}

// serverFlags builds cmd/server and parses its -h output, so the table is checked against the real flag definitions.
func serverFlags(t *testing.T, root string) []ServerFlag {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "aether-server")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "./cmd/server")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/server: %v\n%s", err, out)
	}
	// -h prints the flag defaults and exits; the exit status is not part of the contract.
	out, _ := exec.Command(bin, "-h").CombinedOutput()
	flags := ParseFlagDefaults(string(out))
	if len(flags) < 20 {
		t.Fatalf("parsed only %d flags from aether-server -h:\n%s", len(flags), out)
	}
	return flags
}

// TestGeneratedDocBlocks checks every generated block (server flag table, default key tables) against the code it documents.
func TestGeneratedDocBlocks(t *testing.T) {
	root := repoRoot(t)
	keys, err := Keybinds(root)
	if err != nil {
		t.Fatal(err)
	}
	enKeys, err := KeyTable(keys, false)
	if err != nil {
		t.Fatal(err)
	}
	zhKeys, err := KeyTable(keys, true)
	if err != nil {
		t.Fatal(err)
	}
	flagTable := FlagTable(serverFlags(t, root))
	blocks := []struct {
		file, name, want string
	}{
		{"README.md", "server-flags", flagTable},
		{"README.zh-CN.md", "server-flags", flagTable},
		{"README.md", "keys", enKeys},
		{"README.zh-CN.md", "keys", zhKeys},
		{"docs/player-guide.md", "keys", enKeys},
		{"docs/player-guide.zh-CN.md", "keys", zhKeys},
	}
	for _, b := range blocks {
		path := filepath.Join(root, b.file)
		doc := readDoc(t, root, b.file)
		if writeDocs() {
			updated, err := ReplaceBlock(doc, b.name, b.want)
			if err != nil {
				t.Fatalf("%s: %v", b.file, err)
			}
			if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		got, err := Block(doc, b.name)
		if err != nil {
			t.Errorf("%s: %v", b.file, err)
			continue
		}
		if got != b.want {
			t.Errorf("%s: generated block %q is stale; regenerate with AETHER_WRITE_DOCS=1 go test ./internal/docscheck. Want:\n%s", b.file, b.name, b.want)
		}
	}
}

// numberWords lets prose spell small counts out ("Three 5-player dungeon wings", "四档难度").
var numberWords = map[string]int{
	"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"一": 1, "两": 2, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9, "十": 10,
}

const numRe = `(\d+|one|two|three|four|five|six|seven|eight|nine|ten|一|两|二|三|四|五|六|七|八|九|十)`

// countPatterns maps each fact to the phrasings the docs use for it, English and Chinese. Every match must equal the fact.
var countPatterns = map[string][]string{
	"classes":              {numRe + ` (?:playable )?classes`, numRe + ` 个(?:可选)?职业(?:[^天技]|$)`},
	"skills":               {numRe + ` (?:YAML-driven |class |active )?skills`, numRe + ` 个(?:YAML 驱动)?(?:职业)?技能`},
	"reactions":            {numRe + ` elemental reactions`, numRe + ` 种元素反应`},
	"talents":              {numRe + ` (?:class )?talents`, numRe + ` 个(?:职业)?天赋`},
	"quests":               {numRe + ` quests`, numRe + ` 个任务`},
	"items":                {numRe + ` item definitions`, numRe + ` 种物品`},
	"recipes":              {numRe + ` (?:forge |tier-ordered shard |crafting )?recipes`, numRe + ` 个(?:锻造)?配方`},
	"dungeonWings":         {numRe + ` (?:5-player|five-player) (?:dungeon )?wings`, numRe + ` ?座 ?(?:5|五) ?人副本`},
	"raidBosses":           {numRe + ` (?:10-player|ten-player) raid bosses`, numRe + ` ?位 ?(?:10|十) ?人团队首领`},
	"difficulties":         {numRe + ` difficulty tiers`, numRe + ` ?档难度`},
	"waypoints":            {numRe + ` Aether Obelisks`, numRe + ` 座以太方尖碑`},
	"chests":               {numRe + ` treasure chests`, numRe + ` 个宝箱`},
	"skyseeds":             {numRe + ` Skyseeds`, numRe + ` 颗灵种`},
	"updrafts":             {numRe + ` Gale updrafts`, numRe + ` 处风场`},
	"gatherNodes":          {numRe + ` gathering nodes`, numRe + ` 个采集点`},
	"npcs":                 {numRe + ` (?:living |town |resident )?NPCs`, numRe + ` 位(?:常驻 )?NPC`},
	"monsterCamps":         {numRe + ` (?:wild |roaming |open-world )?monster camps`, numRe + ` 处野外魔物营地`},
	"worldBosses":          {numRe + ` World Bosses`, numRe + ` 只世界首领`},
	"bagSlots":             {numRe + `-slot bag`, numRe + ` 格背包`},
	"equipSlots":           {numRe + `-slot equipment`, numRe + ` 个装备槽`},
	"charactersPerAccount": {`up to ` + numRe + ` characters per account`, numRe + ` characters per account`, `最多 ` + numRe + ` 个角色`},
	"schemaVersion":        {`schema (?:version |v)` + numRe, `存档结构版本 ` + numRe, `schema v` + numRe},
	"keybinds":             {numRe + ` default key bindings`, numRe + ` 个默认按键`},
}

// requiredInReadmes lists the facts both READMEs must state (the rubric's quests, camps, items, talents, waypoints, recipes, keys and schema version).
var requiredInReadmes = []string{"quests", "monsterCamps", "items", "talents", "waypoints", "recipes", "keybinds", "schemaVersion"}

// countedDocs are the documents whose stated counts are checked.
var countedDocs = []string{"README.md", "README.zh-CN.md", "ARCHITECTURE.md", "AGENTS.md", "docs/player-guide.md", "docs/player-guide.zh-CN.md"}

func parseCount(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return numberWords[strings.ToLower(s)]
}

// TestDocCountsMatchData checks every count the docs state against the loaded data, and that both READMEs state the rubric's counts at all.
func TestDocCountsMatchData(t *testing.T) {
	root := repoRoot(t)
	facts := factMap(t)
	keys, err := Keybinds(root)
	if err != nil {
		t.Fatal(err)
	}
	facts["keybinds"] = len(keys)
	stated := map[string]map[string]bool{}
	for _, rel := range countedDocs {
		doc := readDoc(t, root, rel)
		stated[rel] = map[string]bool{}
		for key, pats := range countPatterns {
			want, ok := facts[key]
			if !ok {
				t.Fatalf("countPatterns names unknown fact %q", key)
			}
			for _, p := range pats {
				re := regexp.MustCompile(`(?i)` + p)
				for _, m := range re.FindAllStringSubmatch(doc, -1) {
					stated[rel][key] = true
					if got := parseCount(m[1]); got != want {
						t.Errorf("%s says %q, but the data has %d %s", rel, m[0], want, key)
					}
				}
			}
		}
	}
	for _, rel := range []string{"README.md", "README.zh-CN.md"} {
		for _, key := range requiredInReadmes {
			if !stated[rel][key] {
				t.Errorf("%s does not state the %s count (%d); phrase it as one of %q", rel, key, facts[key], countPatterns[key])
			}
		}
	}
}

// featureBullets returns the bullets of the first "## " section of a README, top-level and nested.
func featureBullets(doc string) []string {
	start := strings.Index(doc, "\n## ")
	if start < 0 {
		return nil
	}
	rest := doc[start+4:]
	if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	var out []string
	for _, line := range strings.Split(rest, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " "), "- ") {
			out = append(out, line)
		}
	}
	return out
}

var (
	numberToken = regexp.MustCompile(`\d+(?:\.\d+)?`)
	codeToken   = regexp.MustCompile("`([^`]+)`")
)

// sortedSet returns the distinct strings of s in order.
func sortedSet(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// bulletSignature is what a translated bullet must keep: its nesting, the distinct numbers it states, and its technical code tokens (keys, flags, paths, ranges). Proper names in code spans are translated, so only tokens of at most 3 characters or containing a digit or one of - / . _ + count.
func bulletSignature(line string) string {
	indent := len(line) - len(strings.TrimLeft(line, " "))
	nums := sortedSet(numberToken.FindAllString(line, -1))
	var codes []string
	for _, m := range codeToken.FindAllStringSubmatch(line, -1) {
		tok := m[1]
		ascii := true
		for _, r := range tok {
			if r > 0x7e {
				ascii = false
				break
			}
		}
		if ascii && !strings.Contains(tok, " ") && (len(tok) <= 3 || strings.ContainsAny(tok, "-/._+0123456789")) {
			codes = append(codes, tok)
		}
	}
	return strconv.Itoa(indent) + " nums=" + strings.Join(nums, ",") + " code=" + strings.Join(sortedSet(codes), ",")
}

// TestChineseFeatureListMatchesEnglish keeps README.zh-CN.md's feature list a translation of README.md's: the same bullets in the same order, each with the same numbers and code tokens.
func TestChineseFeatureListMatchesEnglish(t *testing.T) {
	root := repoRoot(t)
	en := featureBullets(readDoc(t, root, "README.md"))
	zh := featureBullets(readDoc(t, root, "README.zh-CN.md"))
	if len(en) == 0 {
		t.Fatal("README.md has no feature bullets")
	}
	if len(en) != len(zh) {
		t.Fatalf("README.md has %d feature bullets, README.zh-CN.md has %d", len(en), len(zh))
	}
	for i := range en {
		if a, b := bulletSignature(en[i]), bulletSignature(zh[i]); a != b {
			t.Errorf("feature bullet %d differs:\n  en %s\n     %s\n  zh %s\n     %s", i+1, a, en[i], b, zh[i])
		}
	}
}

func TestParseFlagDefaults(t *testing.T) {
	out := "Usage of aether-server:\n  -backup-keep int\n    \tbackups to keep (default 7)\n  -behind-proxy\n    \ttrust the proxy\n  -ws string\n    \tgame WebSocket | address (default \":8443\")\n"
	flags := ParseFlagDefaults(out)
	if len(flags) != 3 {
		t.Fatalf("parsed %d flags: %+v", len(flags), flags)
	}
	if f := flags[0]; f.Name != "backup-keep" || f.Type != "int" || f.Default != "7" || f.Usage != "backups to keep" {
		t.Errorf("backup-keep parsed as %+v", f)
	}
	if f := flags[1]; f.Name != "behind-proxy" || f.Type != "" || f.Default != "" {
		t.Errorf("behind-proxy parsed as %+v", f)
	}
	table := FlagTable(flags)
	for _, want := range []string{"| `-behind-proxy` | `false` | trust the proxy |", "| `-ws` | `\":8443\"` | game WebSocket \\| address |"} {
		if !strings.Contains(table, want) {
			t.Errorf("flag table lacks %q:\n%s", want, table)
		}
	}
}

func TestBlockRoundTrip(t *testing.T) {
	doc := "intro\n<!-- generated:keys begin (internal/docscheck) -->\nold\n<!-- generated:keys end -->\noutro\n"
	updated, err := ReplaceBlock(doc, "keys", "new\n")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Block(updated, "keys")
	if err != nil || got != "new\n" {
		t.Fatalf("Block = %q, %v", got, err)
	}
	if _, err := Block(doc, "flags"); err == nil {
		t.Fatal("missing block did not error")
	}
}
