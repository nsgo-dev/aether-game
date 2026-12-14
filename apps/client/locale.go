package main

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
)

// Supported UI locales. zh-CN is the default and the fallback for every key another locale does not define.
const (
	localeZhCN    = "zh-CN"
	localeEn      = "en"
	defaultLocale = localeZhCN
)

// The registry stores strings per locale, split by the namespace before the first '.' of each key ("item.zenith-blade" is namespace "item", key "zenith-blade"), so the per-frame lookups in i18n.go run without building key strings.
var (
	localeMu     sync.RWMutex
	localeTables = map[string]map[string]map[string]string{}
	activeLocale atomic.Value // string
)

func init() {
	activeLocale.Store(defaultLocale)
}

// RegisterLocaleStrings merges strings (full "namespace.key" keys) into the table of lang; later registrations override earlier ones.
func RegisterLocaleStrings(lang string, strs map[string]string) {
	localeMu.Lock()
	defer localeMu.Unlock()
	for k, v := range strs {
		ns, key, ok := strings.Cut(k, ".")
		if !ok {
			ns, key = "", k
		}
		setLocaleStringLocked(lang, ns, key, v)
	}
}

// registerLocaleNamespace merges a table whose keys all belong to one namespace.
func registerLocaleNamespace(lang, ns string, strs map[string]string) {
	localeMu.Lock()
	defer localeMu.Unlock()
	for k, v := range strs {
		setLocaleStringLocked(lang, ns, k, v)
	}
}

func setLocaleStringLocked(lang, ns, key, v string) {
	tbl := localeTables[lang]
	if tbl == nil {
		tbl = map[string]map[string]string{}
		localeTables[lang] = tbl
	}
	m := tbl[ns]
	if m == nil {
		m = map[string]string{}
		tbl[ns] = m
	}
	m[key] = v
}

// currentLocale returns the active UI locale.
func currentLocale() string {
	return activeLocale.Load().(string)
}

// setCurrentLocale switches the active locale; it refuses locales without a registered table.
func setCurrentLocale(lang string) bool {
	localeMu.RLock()
	_, ok := localeTables[lang]
	localeMu.RUnlock()
	if !ok {
		return false
	}
	activeLocale.Store(lang)
	return true
}

// lookupLocale finds ns.key in the active locale, then in zh-CN.
func lookupLocale(ns, key string) (string, bool) {
	lang := currentLocale()
	localeMu.RLock()
	defer localeMu.RUnlock()
	if s, ok := localeTables[lang][ns][key]; ok {
		return s, true
	}
	if lang != localeZhCN {
		if s, ok := localeTables[localeZhCN][ns][key]; ok {
			return s, true
		}
	}
	return "", false
}

// tr translates a full "namespace.key" key: the active locale first, then zh-CN, then the key itself. With args the text is a fmt format.
func tr(key string, args ...any) string {
	ns, k, ok := strings.Cut(key, ".")
	if !ok {
		ns, k = "", key
	}
	s, found := lookupLocale(ns, k)
	if !found {
		s = key
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// localeKeys returns the sorted full keys registered for lang.
func localeKeys(lang string) []string {
	localeMu.RLock()
	defer localeMu.RUnlock()
	var keys []string
	for ns, m := range localeTables[lang] {
		for k := range m {
			if ns == "" {
				keys = append(keys, k)
			} else {
				keys = append(keys, ns+"."+k)
			}
		}
	}
	slices.Sort(keys)
	return keys
}

// newLocaleSignal returns the app's current-locale signal, seeded with the active locale.
func newLocaleSignal(cx *core.Scope) *core.Signal[string] {
	return core.NewSignal(cx, currentLocale())
}

// setLocale switches the UI language and notifies everything that read a.locale; it reports false for an unregistered locale.
func (a *clientApp) setLocale(lang string) bool {
	if !setCurrentLocale(lang) {
		return false
	}
	a.locale.Set(lang)
	return true
}

// tr is the reactive form of tr: reading a.locale subscribes the calling computation, so text re-renders when the language changes.
func (a *clientApp) tr(key string, args ...any) string {
	_ = a.locale.Get()
	return tr(key, args...)
}

// The zh-CN tables in i18n.go are registered under these namespaces; en defines the role and class names and falls back to zh-CN elsewhere.
func init() {
	for ns, tbl := range map[string]map[string]string{
		"class":      zhClassNames,
		"role":       zhRoleNames,
		"skill":      zhSkillNames,
		"skilllabel": zhSkillLabels,
		"encounter":  zhEncounterNames,
		"item":       zhItemNames,
		"itemname":   zhItemDisplayNames,
		"itemdesc":   zhItemDescs,
		"questtitle": zhQuestTitles,
		"questdesc":  zhQuestDescs,
		"objective":  zhObjectiveText,
		"bot":        zhBotNames,
		"notice":     zhNoticeExact,
		"queue":      zhQueueModes,
		"loot":       zhLootModes,
	} {
		registerLocaleNamespace(localeZhCN, ns, tbl)
	}
	RegisterLocaleStrings(localeEn, map[string]string{
		"class.vanguard": "Vanguard",
		"class.cleric":   "Cleric",
		"class.arcanist": "Arcanist",
		"role.tank":      "Tank",
		"role.healer":    "Healer",
		"role.dps":       "DPS",
	})
}
