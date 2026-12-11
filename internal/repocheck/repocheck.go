// Package repocheck scans the repository for content that must never ship: names borrowed from existing games (Aether is an original setting, see "Naming" in README.md) and stub markers that would put unfinished features in front of players.
package repocheck

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Hit is one denied match.
type Hit struct {
	File string // slash-separated path relative to the repository root
	Line int
	Term string // the matched text, lowercased
	Text string // the trimmed source line
}

// deniedWords are matched case-insensitively on word boundaries after identifiers are split into words (camelCase and snake_case), so ElementPyro and item_skyward_blade are caught while words such as "pyrotechnic" are not.
var deniedWords = regexp.MustCompile(`(?i)\b(?:genshin|teyvat|mondstadt|mora|katheryne|paimon|liyue|inazuma|sumeru|fontaine|natlan|snezhnaya|anemo\w*|pyro|cryo|electro|hydro|geo|dendro|\w*ocul(?:us|i)|statues? of the seven|skyward|superconduct\w*|favonius|hearthstones?|abyss ?mages?|ruin guards?|keqing|chiori|diluc|kaeya|chongyun|venti|windblume|wow|world of warcraft|warcraft|azeroth|bagnon|dragonflight)\b|\bmythic ?\+`)

// deniedCJK are matched as plain substrings because \b does not apply between CJK characters.
var deniedCJK = []string{
	"原神", "提瓦特", "蒙德", "摩拉", "凯瑟琳", "派蒙", "风神瞳", "七天神像", "神之眼", "风之翼", "元素爆发", "元素战技", "天空之刃", "大秘境", "史诗钥石", "魔兽", "炉石", "诺艾尔", "芭芭拉", "莫娜", "刻晴", "千织", "迪卢克", "凯亚", "·琴", "深渊法师", "遗迹守卫", "圣遗物", "瓦格纳", "西风骑士", "风花节",
}

var (
	camelLowerUpper = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	camelAcronym    = regexp.MustCompile(`([A-Z])([A-Z][a-z])`)
)

// splitIdentifiers turns camelCase, PascalCase and snake_case identifiers into space-separated words so the word-boundary denylist sees each part.
func splitIdentifiers(line string) string {
	line = strings.ReplaceAll(line, "_", " ")
	line = camelAcronym.ReplaceAllString(line, "$1 $2")
	return camelLowerUpper.ReplaceAllString(line, "$1 $2")
}

// deniedStems is a cheap substring prefilter: a line runs through the deniedWords regexp only when its lowercase form contains one of these stems. Every deniedWords alternative must contain one of them.
var deniedStems = []string{"genshin", "teyvat", "mondstadt", "mora", "katheryne", "paimon", "liyue", "inazuma", "sumeru", "fontaine", "natlan", "snezhnaya", "anemo", "pyro", "cryo", "electro", "hydro", "geo", "dendro", "ocul", "statue", "skyward", "superconduct", "favonius", "hearthstone", "abyss", "ruin", "keqing", "chiori", "diluc", "kaeya", "chongyun", "venti", "windblume", "wow", "warcraft", "azeroth", "bagnon", "dragonflight", "mythic"}

func hasDeniedStem(line string) bool {
	lower := strings.ToLower(line)
	for _, s := range deniedStems {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// DeniedTerms returns every denied term found in one line of text, lowercased and deduplicated. The line is matched both as written (so mixed-case words like "WoW" survive) and with identifiers split into words.
func DeniedTerms(line string) []string {
	var out []string
	if hasDeniedStem(line) {
		for _, text := range []string{line, splitIdentifiers(line)} {
			for _, m := range deniedWords.FindAllString(text, -1) {
				if t := strings.ToLower(m); !slices.Contains(out, t) {
					out = append(out, t)
				}
			}
		}
	}
	for _, t := range deniedCJK {
		if strings.Contains(line, t) {
			out = append(out, t)
		}
	}
	return out
}

// denylistRoots are the repository paths the name denylist covers.
var denylistRoots = []string{"data", "pkg", "cmd", "apps/client", "assets_src", "docs", "README.md", "README.zh-CN.md", "AGENTS.md", "ARCHITECTURE.md"}

// legacyFiles may spell renamed save IDs because they map old saves onto the current names.
var legacyFiles = map[string]bool{
	"pkg/progression/legacy_ids.go": true,
}

// TemporaryAllowlist lists files owned by other work streams that still contain denied terms. Each entry names the exact terms allowed in that file; remove the entry once the owner renames them. The test fails on any term not listed here, and on entries that no longer match anything, so the list can only shrink.
var TemporaryAllowlist = map[string][]string{
	// Combat and instances stream: Mythic+ wording, the 史诗钥石 notices and the matching client assertion.
	"data/instance_meta.go":                     {"mythic+"},
	"pkg/progression/instance_progress.go":      {"mythic+"},
	"pkg/progression/instance_progress_test.go": {"mythic+"},
	"pkg/progression/realm.go":                  {"wow"},
	"pkg/sim/instance_system_test.go":           {"mythic+"},
	"pkg/sim/instances.go":                      {"史诗钥石"},
	"pkg/sim/realm.go":                          {"mythic+"},
	"apps/client/app_test.go":                   {"史诗钥石"},
	"apps/client/realm_panel.go":                {"大秘境"},
	// Server runtime stream: test player names and a hearthstone comment.
	"pkg/server/shards_test.go": {"diluc", "kaeya", "chongyun"},
	"pkg/sim/shards_test.go":    {"chongyun"},
	"pkg/sim/shards.go":         {"hearthstone"},
	// Client quality stream: bag, tooltip and touch-control wording.
	"apps/client/bag_panel.go":     {"world of warcraft", "bagnon", "wow"},
	"apps/client/item_tooltip.go":  {"wow"},
	"apps/client/input_devices.go": {"元素爆发"},
}

var binaryExt = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true, ".ico": true, ".icns": true, ".glb": true, ".gltf": true, ".bin": true, ".wav": true, ".ogg": true, ".mp3": true, ".ttf": true, ".otf": true, ".woff": true, ".woff2": true, ".db": true, ".gz": true, ".zip": true, ".wasm": true, ".syso": true, ".exe": true,
}

// RepoRoot walks up from the working directory to the directory holding go.mod.
func RepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("repocheck: go.mod not found above the working directory")
		}
		dir = parent
	}
}

// walkFiles calls fn for every regular text file below the given roots (relative to root), skipping VCS metadata and binary assets.
func walkFiles(root string, roots []string, fn func(rel string, data []byte) error) error {
	for _, r := range roots {
		start := filepath.Join(root, filepath.FromSlash(r))
		if _, err := os.Stat(start); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(start, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if name := d.Name(); path != start && (strings.HasPrefix(name, ".") || name == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if binaryExt[strings.ToLower(filepath.Ext(path))] {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			return fn(filepath.ToSlash(rel), data)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ScanDenylist returns every denied name in the covered paths, excluding legacy-ID files, the `renamed:` section of data/items.yaml and TemporaryAllowlist entries.
func ScanDenylist(root string) ([]Hit, error) {
	var hits []Hit
	err := walkFiles(root, denylistRoots, func(rel string, data []byte) error {
		if legacyFiles[rel] {
			return nil
		}
		allowed := TemporaryAllowlist[rel]
		inRenamed := false
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if rel == "data/items.yaml" {
				if line == "renamed:" {
					inRenamed = true
					continue
				}
				if inRenamed && line != "" && line[0] != ' ' && line[0] != '#' {
					inRenamed = false
				}
				if inRenamed {
					continue
				}
			}
			for _, term := range DeniedTerms(line) {
				if slices.Contains(allowed, term) {
					continue
				}
				hits = append(hits, Hit{File: rel, Line: n, Term: term, Text: strings.TrimSpace(line)})
			}
		}
		return sc.Err()
	})
	return hits, err
}

// StaleAllowlist returns TemporaryAllowlist entries (file: term) that no longer match anything, so fixed files are dropped from the list.
func StaleAllowlist(root string) ([]string, error) {
	var stale []string
	for file, terms := range TemporaryAllowlist {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if errors.Is(err, fs.ErrNotExist) {
			stale = append(stale, file+": (file removed)")
			continue
		}
		if err != nil {
			return nil, err
		}
		found := map[string]bool{}
		for line := range strings.SplitSeq(string(data), "\n") {
			for _, t := range DeniedTerms(line) {
				found[t] = true
			}
		}
		for _, t := range terms {
			if !found[t] {
				stale = append(stale, file+": "+t)
			}
		}
	}
	slices.Sort(stale)
	return stale, nil
}

// stubMarkers flag unfinished work: TODO, FIXME and XXX are matched case-sensitively as words, the phrases case-insensitively.
var stubMarkers = regexp.MustCompile(`\bTODO\b|\bFIXME\b|\bXXX\b|(?i:not implemented|coming soon|\blorem\b)|敬请期待`)

// StubMarkers returns every stub marker found in one line of text.
func StubMarkers(line string) []string {
	return stubMarkers.FindAllString(line, -1)
}

var stubExt = map[string]bool{".go": true, ".yaml": true, ".yml": true, ".yarn": true, ".md": true}

// ScanStubs returns every stub marker in Go, YAML, Yarn and Markdown files of the repository, skipping testdata directories, _test.go fixtures and this package (which has to spell the markers).
func ScanStubs(root string) ([]Hit, error) {
	var hits []Hit
	err := walkFiles(root, []string{"."}, func(rel string, data []byte) error {
		if !stubExt[strings.ToLower(filepath.Ext(rel))] || strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/repocheck/") || slices.Contains(strings.Split(rel, "/"), "testdata") {
			return nil
		}
		for n, line := range strings.Split(string(data), "\n") {
			for _, m := range StubMarkers(line) {
				hits = append(hits, Hit{File: rel, Line: n + 1, Term: m, Text: strings.TrimSpace(line)})
			}
		}
		return nil
	})
	return hits, err
}
