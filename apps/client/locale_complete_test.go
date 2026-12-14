package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// zhOnlyNamespaces are registry namespaces whose zh-CN entries translate text that is already English on the wire (server notices, bot names, queue and loot mode names): in en the original English is shown, so they need no en table.
var zhOnlyNamespaces = map[string]bool{
	"notice": true,
	"bot":    true,
	"queue":  true,
	"loot":   true,
}

// Every zh-CN UI string has an English counterpart.
func TestEveryLocaleKeyHasChineseAndEnglish(t *testing.T) {
	en := map[string]bool{}
	for _, k := range localeKeys(localeEn) {
		en[k] = true
	}
	missing := map[string][]string{}
	for _, k := range localeKeys(localeZhCN) {
		ns, _, _ := strings.Cut(k, ".")
		if zhOnlyNamespaces[ns] || en[k] {
			continue
		}
		missing[ns] = append(missing[ns], k)
	}
	var nss []string
	for ns := range missing {
		nss = append(nss, ns)
	}
	sort.Strings(nss)
	for _, ns := range nss {
		keys := missing[ns]
		t.Errorf("%d zh-CN keys in %q have no en text, e.g. %v", len(keys), ns, keys[:min(5, len(keys))])
	}
}

// Data-table names and descriptions resolve in both languages.
func TestDataTablesResolveInBothLocales(t *testing.T) {
	restoreGlobals(t)
	bundle, err := data.Load()
	if err != nil {
		t.Fatal(err)
	}
	registerDataLocale(bundle)
	for _, lang := range []string{localeZhCN, localeEn} {
		setCurrentLocale(lang)
		for _, it := range bundle.Items.Items() {
			name := zhItemByID(bundle, it.ID)
			if name == "" || (lang == localeZhCN && !hasHan(name)) || (lang == localeEn && hasHan(name)) {
				t.Errorf("%s: item %s name %q", lang, it.ID, name)
			}
		}
		for _, c := range bundle.Classes.Classes {
			if n := zhClass(c); n == "" || (lang == localeEn && hasHan(n)) {
				t.Errorf("%s: class %s name %q", lang, c.ID, n)
			}
		}
		for _, q := range bundle.Quests.Quests {
			title := tr("questtitle." + q.Title)
			if lang == localeEn && hasHan(title) {
				t.Errorf("en: quest %s title %q is Chinese", q.ID, title)
			}
		}
	}
}

// Every reason code the server can send (protocol registry) and every account-service error has a message in both languages.
func TestEveryReasonCodeHasBothLocales(t *testing.T) {
	restoreGlobals(t)
	check := func(key string) {
		for _, lang := range []string{localeZhCN, localeEn} {
			setCurrentLocale(lang)
			ns, k, _ := strings.Cut(key, ".")
			s, ok := lookupLocale(ns, k)
			if !ok || s == "" {
				t.Errorf("%s: no text for %s", lang, key)
				continue
			}
			if lang == localeZhCN && !hasHan(s) {
				t.Errorf("zh-CN text for %s is not Chinese: %q", key, s)
			}
			if lang == localeEn && hasHan(s) {
				t.Errorf("en text for %s is Chinese: %q", key, s)
			}
		}
	}
	for _, rc := range protocol.ReasonCodes() {
		check(rc.Key())
	}
	for _, code := range auth.ErrorCodes {
		check("reason.auth." + code)
	}
	for _, d := range auth.ValidationDetails {
		check("authdetail." + d)
	}
}

// Switching the language at runtime re-renders reactive text.
func TestLanguageSwitchesAtRuntime(t *testing.T) {
	state, app := startSettingsTestApp(t)
	state.settingsOpen.Set(true)
	app.Settle()
	if got := app.Find("id:settings-tab-0-label").Text; got != "画面" {
		t.Fatalf("zh tab = %q", got)
	}
	state.updateSettings(func(s *gameSettings) { s.Language = localeEn })
	app.Settle()
	if got := app.Find("id:settings-tab-0-label").Text; got != "Graphics" {
		t.Fatalf("en tab = %q", got)
	}
	state.updateSettings(func(s *gameSettings) { s.Language = localeZhCN })
	app.Settle()
	if got := app.Find("id:settings-tab-0-label").Text; got != "画面" {
		t.Fatalf("back to zh tab = %q", got)
	}
}

// englishWord is a run of ASCII letters long enough to be an English word rather than an acronym (PvP, AI, HP, M+).
var englishWord = regexp.MustCompile(`[A-Za-z]{4,}`)

// noticeSample turns the notice argument of a markProfileDirty/markProfileNotice call into a sample message: string literals as written, fmt.Sprintf with its verbs filled, and concatenations with fill for each non-literal part (numeric verbs get 3).
func noticeSample(e ast.Expr, fill string) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		l, lok := noticeSample(v.X, fill)
		r, rok := noticeSample(v.Y, fill)
		if !lok && !rok {
			return "", false
		}
		if !lok {
			l = fill
		}
		if !rok {
			r = fill
		}
		return l + r, true
	case *ast.CallExpr:
		sel, ok := v.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Sprintf" || len(v.Args) == 0 {
			return "", false
		}
		format, ok := noticeSample(v.Args[0], fill)
		if !ok {
			return "", false
		}
		args := make([]any, 0, len(v.Args)-1)
		for range v.Args[1:] {
			args = append(args, sampleArg(fill))
		}
		return fmt.Sprintf(format, args...), true
	}
	return "", false
}

// startsWithHan reports whether the first letter of s is a Han character.
func startsWithHan(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return unicode.Is(unicode.Han, r)
		}
	}
	return false
}

// sampleArg formats as a number for numeric verbs and as its own text for %s/%v.
type sampleArg string

func (s sampleArg) Format(f fmt.State, verb rune) {
	switch verb {
	case 'd', 'f', 'g', 'x':
		_, _ = f.Write([]byte("3"))
	default:
		_, _ = f.Write([]byte(s))
	}
}

// No English server notice reaches the zh-CN UI untranslated: every literal notice the simulation can send in English comes out of the client's notice translation without English words.
func TestEnglishServerNoticesAreTranslatedForChinese(t *testing.T) {
	restoreGlobals(t)
	setCurrentLocale(localeZhCN)
	fset := token.NewFileSet()
	files, err := filepath.Glob("../../pkg/sim/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("pkg/sim sources not found: %v", err)
	}
	checked := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "markProfileDirty" && sel.Sel.Name != "markProfileNotice") {
				return true
			}
			// Notices written in Chinese are shown as sent; English words inside them are commands and key names (/trade, Space).
			literal, ok := noticeSample(call.Args[1], "")
			if !ok || !englishWord.MatchString(literal) || startsWithHan(literal) {
				return true
			}
			sample, _ := noticeSample(call.Args[1], "天穹之刃")
			checked++
			got := noticeText(sample)
			if w := englishWord.FindString(got); w != "" {
				t.Errorf("%s: notice %q shows %q in zh-CN (English word %q)", fset.Position(call.Pos()), sample, got, w)
			}
			return true
		})
	}
	// Most notices are now coded (protocol.Noticef, checked by TestEveryServerNoticeHasBothLocales), so only the remaining free-text English literals are counted here.
	t.Logf("%d free-text English notices checked", checked)
}
