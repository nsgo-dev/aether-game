package data

import (
	"embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
	"golang.org/x/text/unicode/norm"
)

//go:embed filter.yaml
var filterFS embed.FS

// filterDoc is filter.yaml.
type filterDoc struct {
	Version int `yaml:"version"`
	Words   struct {
		Zh []string `yaml:"zh"`
		En []string `yaml:"en"`
	} `yaml:"words"`
	Reserved struct {
		Names    []string `yaml:"names"`
		Prefixes []string `yaml:"prefixes"`
	} `yaml:"reserved"`
	Confusables map[string]string `yaml:"confusables"`
}

// WordFilter is the server-side chat and name filter loaded from filter.yaml: it masks listed words in chat, finds them in names, folds visually confusable characters into one skeleton so look-alike names compare equal, and knows the reserved names (staff titles, system labels and NPC names, including every speaker in npc.yarn).
type WordFilter struct {
	zh []string // lower-cased, NFKC
	en []string // lower-cased, NFKC
	// nameWords are the skeletons of every listed word, matched anywhere inside a name's skeleton.
	nameWords []string
	reserved  map[string]bool // skeletons
	prefixes  []string        // skeletons
	multi     [][2]string     // multi-character confusable sequences, longest first
	single    map[rune]string
}

var (
	filterOnce sync.Once
	filterVal  *WordFilter
	filterErr  error
)

// LoadWordFilter parses the embedded filter.yaml (once) and returns the shared filter.
func LoadWordFilter() (*WordFilter, error) {
	filterOnce.Do(func() {
		filterVal, filterErr = parseWordFilter()
	})
	return filterVal, filterErr
}

// Filter returns the shared WordFilter. The filter is embedded game data validated by the data tests, so a parse failure is a build defect and panics.
func Filter() *WordFilter {
	f, err := LoadWordFilter()
	if err != nil {
		panic(err)
	}
	return f
}

func parseWordFilter() (*WordFilter, error) {
	raw, err := filterFS.ReadFile("filter.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read filter.yaml: %w", err)
	}
	var doc filterDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("data: parse filter.yaml: %w", err)
	}
	if doc.Version != 1 {
		return nil, fmt.Errorf("data: filter.yaml version %d, want 1", doc.Version)
	}
	if len(doc.Words.Zh) == 0 || len(doc.Words.En) == 0 {
		return nil, fmt.Errorf("data: filter.yaml needs both zh and en words")
	}
	f := &WordFilter{reserved: make(map[string]bool), single: make(map[rune]string)}
	for from, to := range doc.Confusables {
		from = strings.ToLower(norm.NFKC.String(from))
		if from == "" {
			return nil, fmt.Errorf("data: filter.yaml has an empty confusable key")
		}
		if utf8.RuneCountInString(from) == 1 {
			r, _ := utf8.DecodeRuneInString(from)
			f.single[r] = to
		} else {
			f.multi = append(f.multi, [2]string{from, to})
		}
	}
	slices.SortFunc(f.multi, func(a, b [2]string) int {
		if c := len(b[0]) - len(a[0]); c != 0 {
			return c
		}
		return strings.Compare(a[0], b[0])
	})
	for _, w := range doc.Words.Zh {
		w = strings.ToLower(norm.NFKC.String(strings.TrimSpace(w)))
		if w == "" {
			return nil, fmt.Errorf("data: filter.yaml has an empty zh word")
		}
		f.zh = append(f.zh, w)
	}
	for _, w := range doc.Words.En {
		w = strings.ToLower(norm.NFKC.String(strings.TrimSpace(w)))
		if w == "" {
			return nil, fmt.Errorf("data: filter.yaml has an empty en word")
		}
		f.en = append(f.en, w)
	}
	// Longer words first, so "motherfucker" masks as a whole before "fuck".
	byLen := func(a, b string) int {
		if c := utf8.RuneCountInString(b) - utf8.RuneCountInString(a); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	}
	slices.SortFunc(f.zh, byLen)
	slices.SortFunc(f.en, byLen)
	for _, w := range append(slices.Clone(f.zh), f.en...) {
		if sk := f.Skeleton(w); sk != "" && !slices.Contains(f.nameWords, sk) {
			f.nameWords = append(f.nameWords, sk)
		}
	}
	names := slices.Clone(doc.Reserved.Names)
	names = append(names, npcSpeakerNames()...)
	for _, n := range names {
		if sk := f.Skeleton(n); sk != "" {
			f.reserved[sk] = true
		}
	}
	for _, p := range doc.Reserved.Prefixes {
		if sk := f.Skeleton(p); sk != "" {
			f.prefixes = append(f.prefixes, sk)
		}
	}
	return f, nil
}

// npcSpeakerNames lists the speakers of npc.yarn ("Name: line"), plus the given name after a "·" title separator.
func npcSpeakerNames() []string {
	raw, err := embeddedFS.ReadFile("npc.yarn")
	if err != nil {
		return nil
	}
	var out []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "->") || strings.HasPrefix(line, "<<") || strings.HasPrefix(line, "#") {
			continue
		}
		speaker, _, ok := strings.Cut(line, ": ")
		if !ok || speaker == "title" || strings.ContainsAny(speaker, "<>{}=") || utf8.RuneCountInString(speaker) > 24 {
			continue
		}
		if !slices.Contains(out, speaker) {
			out = append(out, speaker)
		}
		if _, given, ok := strings.Cut(speaker, "·"); ok && given != "" && !slices.Contains(out, given) {
			out = append(out, given)
		}
	}
	return out
}

// nameSeparators are dropped from skeletons, so "G M" and "G·M" fold to "gm".
func nameSeparator(r rune) bool {
	switch r {
	case '·', '・', '_', '-', '.', 0x200B, 0x200C, 0x200D, 0xFEFF:
		return true
	}
	return unicode.IsSpace(r)
}

// Skeleton folds s for identity comparison: Unicode NFKC (full-width forms become ASCII), lower case, separators removed, and every confusable sequence and character from filter.yaml replaced by its look-alike. Two names with the same skeleton look the same to players.
func (f *WordFilter) Skeleton(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	var b strings.Builder
	for _, r := range s {
		if nameSeparator(r) {
			continue
		}
		b.WriteRune(r)
	}
	s = b.String()
	for _, m := range f.multi {
		s = strings.ReplaceAll(s, m[0], m[1])
	}
	b.Reset()
	for _, r := range s {
		if to, ok := f.single[r]; ok {
			b.WriteString(to)
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	// Folding can create a new multi-character sequence (for example "r" + "n" after a mapping); one more pass settles it.
	for _, m := range f.multi {
		out = strings.ReplaceAll(out, m[0], m[1])
	}
	return out
}

// visibleNameBreak reports the separators a player can see between the words of a name. Zero-width characters are not breaks: they are dropped inside a word, so they cannot split a listed word.
func visibleNameBreak(r rune) bool {
	switch r {
	case 0x200B, 0x200C, 0x200D, 0xFEFF:
		return false
	}
	return nameSeparator(r)
}

// NameHasProfanity reports whether name contains a listed word after confusable folding. Inside one word every entry matches anywhere ("xXfuckXx" and "Fuсk" with a Cyrillic letter both count). Across visible word breaks, zh entries still match anywhere ("傻 逼"), while en entries must start at a word start, so spaced-out spellings like "f u c k" are caught but "Night Watch" (which folds to "nightwatch") is not.
func (f *WordFilter) NameHasProfanity(name string) bool {
	var parts []string
	for _, field := range strings.FieldsFunc(name, visibleNameBreak) {
		if sk := f.Skeleton(field); sk != "" {
			parts = append(parts, sk)
		}
	}
	joined := strings.Join(parts, "")
	starts := make(map[int]bool, len(parts))
	off := 0
	for _, p := range parts {
		starts[off] = true
		off += len(p)
	}
	for _, w := range f.nameWords {
		for _, p := range parts {
			if strings.Contains(p, w) {
				return true
			}
		}
		ascii := true
		for i := range len(w) {
			if w[i] >= utf8.RuneSelf {
				ascii = false
				break
			}
		}
		for i := 0; i <= len(joined); {
			j := strings.Index(joined[i:], w)
			if j < 0 {
				break
			}
			if !ascii || starts[i+j] {
				return true
			}
			i += j + 1
		}
	}
	return false
}

// Reserved reports whether name is a reserved name (staff title, system label or NPC) or starts with a reserved prefix, compared by skeleton.
func (f *WordFilter) Reserved(name string) bool {
	sk := f.Skeleton(name)
	if sk == "" {
		return false
	}
	if f.reserved[sk] {
		return true
	}
	for _, p := range f.prefixes {
		if strings.HasPrefix(sk, p) {
			return true
		}
	}
	return false
}

// foldRune lower-cases r after NFKC when that keeps it one rune, so full-width letters match the ASCII word list without shifting positions.
func foldRune(r rune) rune {
	if r < utf8.RuneSelf {
		return unicode.ToLower(r)
	}
	n := norm.NFKC.String(string(r))
	if utf8.RuneCountInString(n) == 1 {
		nr, _ := utf8.DecodeRuneInString(n)
		return unicode.ToLower(nr)
	}
	return unicode.ToLower(r)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// Mask replaces every listed word in text with '*' (one per character) and reports whether anything was masked. zh words match anywhere; en words match case-insensitively where a word starts.
func (f *WordFilter) Mask(text string) (string, bool) {
	runes := []rune(text)
	folded := make([]rune, len(runes))
	for i, r := range runes {
		folded[i] = foldRune(r)
	}
	masked := false
	hit := func(i int, w []rune) bool {
		if i+len(w) > len(folded) {
			return false
		}
		for j, r := range w {
			if folded[i+j] != r {
				return false
			}
		}
		return true
	}
	zh := make([][]rune, len(f.zh))
	for i, w := range f.zh {
		zh[i] = []rune(w)
	}
	en := make([][]rune, len(f.en))
	for i, w := range f.en {
		en[i] = []rune(w)
	}
	for i := 0; i < len(folded); {
		n := 0
		for _, w := range zh {
			if hit(i, w) {
				n = len(w)
				break
			}
		}
		if n == 0 && (i == 0 || !isWordRune(folded[i-1])) {
			for _, w := range en {
				if hit(i, w) {
					n = len(w)
					break
				}
			}
		}
		if n == 0 {
			i++
			continue
		}
		for j := i; j < i+n; j++ {
			runes[j] = '*'
		}
		masked = true
		i += n
	}
	if !masked {
		return text, false
	}
	return string(runes), true
}

// Contains reports whether Mask would change text.
func (f *WordFilter) Contains(text string) bool {
	_, hit := f.Mask(text)
	return hit
}
