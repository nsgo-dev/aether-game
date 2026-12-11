package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// Crash capture: the app's root is wrapped in a core.Catch, so a panic anywhere in the UI, its handlers or its effects ends in crashScreen instead of a dead window; the panic is written as a redacted crash log (version, platform, time, panic and stack, never account or character names, tokens or the home directory). Fatal crashes the Catch cannot see (a panic on another goroutine) are captured by NSGo into its logs directory; on the next start importFrameworkCrashReports redacts them into the same crash store. The entry screens then show crashNoticeBanner with the log's location until the player dismisses it.

const (
	crashLogPrefix = "aether-crash-"
	crashLogSuffix = ".log"
	// crashSeenFile (or key) records the newest crash log the player has dismissed.
	crashSeenFile = "notified"
	kvCrashPrefix = "aether.crash.v1/"
)

// crashStore keeps crash logs where the player can find them: a directory on native targets, the page's localStorage on the web.
type crashStore interface {
	// put writes a log under name and returns where the player finds it.
	put(name string, data []byte) (location string, err error)
	// names lists the logs, oldest first.
	names() ([]string, error)
	read(name string) ([]byte, error)
	location(name string) string
	seen() string
	markSeen(name string) error
}

// dirCrashStore keeps one file per crash in dir.
type dirCrashStore struct{ dir string }

func (s dirCrashStore) put(name string, data []byte) (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(s.dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func (s dirCrashStore) names() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if n := e.Name(); !e.IsDir() && strings.HasPrefix(n, crashLogPrefix) && strings.HasSuffix(n, crashLogSuffix) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (s dirCrashStore) read(name string) ([]byte, error) {
	return os.ReadFile(filepath.Join(s.dir, name))
}

func (s dirCrashStore) location(name string) string { return filepath.Join(s.dir, name) }

func (s dirCrashStore) seen() string {
	data, err := os.ReadFile(filepath.Join(s.dir, crashSeenFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (s dirCrashStore) markSeen(name string) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, crashSeenFile), []byte(name+"\n"), 0o600)
}

// kvCrashStore keeps crash logs as localStorage entries on the web, where there is no file system.
type kvCrashStore struct{ kv kvBackend }

func (s kvCrashStore) put(name string, data []byte) (string, error) {
	if err := s.kv.SetItem(kvCrashPrefix+name, string(data)); err != nil {
		return "", err
	}
	return s.location(name), nil
}

func (s kvCrashStore) names() ([]string, error) {
	var out []string
	for _, k := range s.kv.Keys() {
		if n, ok := strings.CutPrefix(k, kvCrashPrefix); ok && strings.HasPrefix(n, crashLogPrefix) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (s kvCrashStore) read(name string) ([]byte, error) {
	v, ok := s.kv.GetItem(kvCrashPrefix + name)
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(v), nil
}

func (s kvCrashStore) location(name string) string {
	return "浏览器本地存储（localStorage）键 " + kvCrashPrefix + name
}

func (s kvCrashStore) seen() string {
	v, _ := s.kv.GetItem(kvCrashPrefix + crashSeenFile)
	return v
}

func (s kvCrashStore) markSeen(name string) error {
	return s.kv.SetItem(kvCrashPrefix+crashSeenFile, name)
}

// nativeCrashDir is where native builds keep crash logs: beside the saves, under -save-dir when given, else the OS user config directory.
func nativeCrashDir(saveDir string) string {
	if saveDir != "" {
		return filepath.Join(saveDir, "crash")
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "aether-game", "crash")
	}
	return ""
}

// crashStoreFor returns the crash store for this platform, or nil when crashes cannot be kept (tests running with ephemeral saves, or no config directory).
func crashStoreFor(cx *core.Scope, opts appOptions) crashStore {
	if opts.ephemeralSave {
		return nil
	}
	if runtime.GOOS == "js" {
		storage := cx.Storage()
		if storage.Err() != nil {
			return nil
		}
		return kvCrashStore{kv: storage}
	}
	if dir := nativeCrashDir(opts.saveDir); dir != "" {
		return dirCrashStore{dir: dir}
	}
	return nil
}

// ---- redaction ----

const redactedMark = "<redacted>"

var (
	// Long opaque values: JWT-style dotted tokens, and runs of 32+ token characters that mix letters and digits (session tokens, hex digests, base64; see opaqueToken). Go stack addresses (0x + 16 hex digits), module versions and long identifiers stay.
	crashJWTPattern   = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
	crashTokenPattern = regexp.MustCompile(`[A-Za-z0-9+_=-]{32,}`)
	// key=value or "key": "value" pairs whose key names a credential.
	crashCredentialPattern = regexp.MustCompile(`(?i)(token|password|passwd|secret|session|authorization|cookie|auth)(["']?[ \t]*[:=][ \t]*["']?)(bearer[ \t]+)?[^\s"'&,;)]+`)
	// The top-level domain must be letters, so module paths such as nsgo@v0.5.1-nightly.2026 stay.
	crashEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}\b`)
	crashIPv4Pattern  = regexp.MustCompile(`\b(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])(\.(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])){3}\b`)
)

// crashRedactor strips personal data from crash text: the home directory and OS user name, every known account or character name and token, and anything shaped like an e-mail, IP address or credential.
type crashRedactor struct {
	home    string
	user    string
	secrets []string
}

// newCrashRedactor collects the home directory and user name of this machine plus the given secrets (blank and one-rune values are ignored; they would shred the stack).
func newCrashRedactor(secrets ...string) crashRedactor {
	r := crashRedactor{}
	if home, err := os.UserHomeDir(); err == nil {
		r.home = home
	}
	for _, env := range []string{"USER", "USERNAME", "LOGNAME"} {
		if v := os.Getenv(env); v != "" {
			r.user = v
			break
		}
	}
	for _, s := range secrets {
		if s = strings.TrimSpace(s); len([]rune(s)) >= 2 && !slices.Contains(r.secrets, s) {
			r.secrets = append(r.secrets, s)
		}
	}
	// Longest first, so a name that contains another is removed whole.
	sort.Slice(r.secrets, func(i, j int) bool { return len(r.secrets[i]) > len(r.secrets[j]) })
	return r
}

func (r crashRedactor) redact(s string) string {
	for _, home := range []string{r.home, filepath.ToSlash(r.home)} {
		if len(home) > 1 {
			s = strings.ReplaceAll(s, home, "~")
		}
	}
	for _, secret := range r.secrets {
		s = strings.ReplaceAll(s, secret, redactedMark)
	}
	if len(r.user) >= 3 {
		s = regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(r.user)+`\b`).ReplaceAllString(s, "<user>")
	}
	s = crashJWTPattern.ReplaceAllString(s, redactedMark)
	s = crashCredentialPattern.ReplaceAllString(s, "${1}${2}"+redactedMark)
	s = crashEmailPattern.ReplaceAllString(s, "<email>")
	s = crashIPv4Pattern.ReplaceAllStringFunc(s, func(ip string) string {
		if ip == "127.0.0.1" || ip == "0.0.0.0" {
			return ip
		}
		return "<ip>"
	})
	return crashTokenPattern.ReplaceAllStringFunc(s, func(run string) string {
		if opaqueToken(run) {
			return redactedMark
		}
		return run
	})
}

// opaqueToken reports whether a long run of token characters looks generated (at least 4 digits and 4 letters) rather than an identifier such as TestClientRunsEmbeddedAuthoritativeDungeon.
func opaqueToken(run string) bool {
	digits, letters := 0, 0
	for _, c := range run {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
			letters++
		}
	}
	return digits >= 4 && letters >= 4
}

// ---- capture ----

// crashReport is one crash before redaction.
type crashReport struct {
	at    time.Time
	kind  string // "go panic" for a recovered panic, else the kind NSGo recorded (go, objective-c, java, seh)
	value string // the panic value, or "" when it is part of trace
	trace string
}

// crashLogName names a log by its UTC time, so names sort oldest first.
func crashLogName(at time.Time, seq int) string {
	return fmt.Sprintf("%s%s-%02d%s", crashLogPrefix, at.UTC().Format("20060102T150405.000Z"), seq, crashLogSuffix)
}

// formatCrashLog renders the redacted log: version, platform, Go version, time, kind, panic value and stack.
func formatCrashLog(rep crashReport, r crashRedactor) []byte {
	var b strings.Builder
	b.WriteString("以太之境 / Aether client crash report\n")
	fmt.Fprintf(&b, "version: %s\n", clientBuildVersion)
	fmt.Fprintf(&b, "platform: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "go: %s\n", runtime.Version())
	fmt.Fprintf(&b, "time: %s\n", rep.at.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "kind: %s\n", rep.kind)
	if rep.value != "" {
		fmt.Fprintf(&b, "panic: %s\n", r.redact(rep.value))
	}
	b.WriteString("\n")
	b.WriteString(r.redact(strings.TrimSpace(rep.trace)))
	b.WriteString("\n")
	return []byte(b.String())
}

// writeCrashLog stores rep, redacted, as a new log and returns its name and where the player finds it.
func writeCrashLog(store crashStore, rep crashReport, r crashRedactor) (name, location string, err error) {
	if store == nil {
		return "", "", errors.New("no crash log location on this device")
	}
	existing, _ := store.names()
	for seq := 0; ; seq++ {
		name = crashLogName(rep.at, seq)
		if !slices.Contains(existing, name) {
			location, err = store.put(name, formatCrashLog(rep, r))
			return name, location, err
		}
	}
}

// crashReportFromError splits a recovered failure into panic value and stack; core.Catch hands over a *core.PanicError for panics.
func crashReportFromError(err error, at time.Time) crashReport {
	rep := crashReport{at: at, kind: "go panic"}
	var pe *core.PanicError
	if errors.As(err, &pe) {
		rep.value = fmt.Sprint(pe.Value)
		rep.trace = string(pe.Stack)
		return rep
	}
	rep.value = err.Error()
	rep.trace = string(debug.Stack())
	return rep
}

// crashSecrets lists what must never reach a crash log from this app: the command-line name and token, the login form, the signed-in account and its session and join tokens, the lobby name and every saved character.
func crashSecrets(a *clientApp, opts appOptions) []string {
	secrets := []string{opts.name, opts.authToken}
	if a == nil {
		return secrets
	}
	if a.loginAccount != nil {
		secrets = append(secrets, a.loginAccount.GetUntracked())
	}
	if a.loginPass != nil {
		secrets = append(secrets, a.loginPass.GetUntracked())
	}
	if a.lobbyName != nil {
		secrets = append(secrets, a.lobbyName.GetUntracked())
	}
	if a.acct != nil {
		// Read on the app goroutine that owns these fields; a.acct.mu only guards the pending queue.
		secrets = append(secrets, a.acct.account, a.acct.session)
		for name, tok := range a.acct.tokens {
			secrets = append(secrets, name, tok)
		}
	}
	if a.savedChars != nil {
		if roster := a.savedChars.GetUntracked(); roster != nil {
			for _, s := range roster.items {
				secrets = append(secrets, s.Name)
			}
		}
	}
	return secrets
}

// crashGuardedApp is the app's root: newApp under a core.Catch whose fallback records the crash and shows crashScreen.
func crashGuardedApp(cx *core.Scope, opts appOptions) core.Node {
	store := crashStoreFor(cx, opts)
	setMainCrashStore(store)
	var app *clientApp
	return crashGuard(store, func() []string { return crashSecrets(app, opts) }, func(cx *core.Scope) core.Node {
		var node core.Node
		app, node = newApp(cx, opts)
		return node
	})
}

// crashGuard builds try under a core.Catch; a panic in it is written to store, redacted with secrets(), and replaced by crashScreen, whose button builds try again.
func crashGuard(store crashStore, secrets func() []string, try func(cx *core.Scope) core.Node) core.Node {
	return core.Catch{
		Try: try,
		Fallback: func(cx *core.Scope, err error, reset func()) core.Node {
			name, loc, werr := writeCrashLog(store, crashReportFromError(err, time.Now()), newCrashRedactor(secrets()...))
			if werr == nil {
				// The player sees this crash now; the next start need not announce it again.
				_ = store.markSeen(name)
			}
			return crashScreen(loc, werr, reset)
		},
	}
}

// crashScreen replaces the app after a recovered crash: what happened, where the log is, and a button that rebuilds the app.
func crashScreen(location string, writeErr error, reset func()) core.Node {
	where := "诊断日志（不含账号、角色名或令牌）已保存到：\n" + location
	if writeErr != nil {
		where = "诊断日志无法保存：" + writeErr.Error()
	}
	return core.View{
		TestID: "crash-screen",
		Style: core.Style{
			FlexGrow:       1,
			Background:     core.RGB(0x0b1024),
			JustifyContent: core.JustifyCenter,
			AlignItems:     core.AlignCenter,
			Padding:        core.Symmetric(24, 24),
			Gap:            14,
		},
		Children: []core.Node{
			core.Icon{SVG: lucide.TriangleAlert(), Style: core.Style{Width: core.Pt(36), Height: core.Pt(36), Color: core.RGB(0xfde68a)}},
			core.Text{Content: "游戏遇到错误，当前界面已停止", Style: core.Style{Color: core.RGB(0xfff1f2), FontSize: 20, FontWeight: core.FontWeightBold}},
			core.Text{TestID: "crash-screen-path", Content: where, Style: core.Style{Color: core.RGB(0xcbd5e1), FontSize: 13, MaxWidth: core.Pt(640), TextAlign: core.TextAlignCenter}},
			base.Button{
				TestID:  "crash-screen-reload",
				OnPress: func(core.PressEvent) { reset() },
				Style: core.Style{
					MinWidth:       core.Pt(160),
					Height:         core.Pt(44),
					Background:     aeGold,
					CornerRadius:   999,
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
					Padding:        core.Symmetric(0, 20),
				},
				Children: []core.Node{core.Text{Content: "重新载入", Style: core.Style{Color: aeGoldBtnText, FontSize: 15, FontWeight: core.FontWeightBold}}},
			},
		},
	}
}

// ---- main goroutine ----

var mainCrashStore struct {
	sync.Mutex
	store crashStore
}

func setMainCrashStore(s crashStore) {
	mainCrashStore.Lock()
	mainCrashStore.store = s
	mainCrashStore.Unlock()
}

func currentMainCrashStore() crashStore {
	mainCrashStore.Lock()
	defer mainCrashStore.Unlock()
	return mainCrashStore.store
}

// recoverMainPanic is deferred by main: a panic on the main goroutine (flag parsing, window setup) is written as a redacted crash log before the process exits with status 2.
func recoverMainPanic(fallback crashStore, opts *appOptions) {
	v := recover()
	if v == nil {
		return
	}
	store := currentMainCrashStore()
	if store == nil {
		store = fallback
	}
	rep := crashReport{at: time.Now(), kind: "go panic", value: fmt.Sprint(v), trace: string(debug.Stack())}
	_, loc, err := writeCrashLog(store, rep, newCrashRedactor(crashSecrets(nil, *opts)...))
	if err != nil {
		fmt.Fprintf(os.Stderr, "以太之境 crashed and the crash log could not be written: %v\n", err)
	} else {
		fmt.Fprintf(os.Stderr, "以太之境 crashed; crash log: %s\n", loc)
	}
	os.Exit(2)
}

// ---- next start ----

// importFrameworkCrashReports moves the fatal crash reports NSGo captured into its logs directory (panics on other goroutines, runtime faults) into store, redacted, and acknowledges them so they are imported once.
func importFrameworkCrashReports(cx *core.Scope, store crashStore, r crashRedactor) {
	if store == nil {
		return
	}
	reports, err := cx.CrashReports()
	if err != nil {
		return
	}
	for _, rep := range reports {
		rc, err := rep.Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		if err != nil {
			continue
		}
		kind := "fatal " + rep.Kind
		if rep.Version != "" {
			kind += " (version " + rep.Version + ")"
		}
		if _, _, err := writeCrashLog(store, crashReport{at: rep.Time, kind: kind, trace: string(data)}, r); err == nil {
			_ = rep.Acknowledge()
		}
	}
}

// pendingCrashNotice returns the newest crash log the player has not dismissed, or "".
func pendingCrashNotice(store crashStore) string {
	if store == nil {
		return ""
	}
	names, err := store.names()
	if err != nil || len(names) == 0 {
		return ""
	}
	newest := names[len(names)-1]
	if seen := store.seen(); seen != "" && newest <= seen {
		return ""
	}
	return newest
}

// crashNoticeBanner shows, on the entry screens of the next start, where the last crash log is, until the player dismisses it.
func (a *clientApp) crashNoticeBanner() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		store := crashStoreFor(cx, a.opts)
		importFrameworkCrashReports(cx, store, newCrashRedactor(crashSecrets(a, a.opts)...))
		pending := core.NewSignal(cx, pendingCrashNotice(store))
		return core.Show{
			When: func() bool { return pending.Get() != "" },
			Then: func(*core.Scope) core.Node {
				return core.View{
					PointerEvents: core.PointerEventsBoxNone,
					Style: core.Style{
						Position:   core.Absolute,
						Bottom:     core.Pt(96),
						Left:       core.Pt(0),
						Right:      core.Pt(0),
						AlignItems: core.AlignCenter,
						Padding:    core.Symmetric(0, 12),
					},
					Children: []core.Node{
						core.View{
							TestID: "crash-notice",
							Style: core.Style{
								Direction:    core.Row,
								AlignItems:   core.AlignCenter,
								Gap:          10,
								MaxWidth:     core.Pt(760),
								Background:   core.RGBA(0x1e293b, 0.94),
								BorderWidth:  1,
								BorderColor:  core.RGB(0xfbbf24),
								CornerRadius: 10,
								Padding:      core.Symmetric(8, 14),
							},
							Children: []core.Node{
								core.Icon{SVG: lucide.TriangleAlert(), Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: core.RGB(0xfde68a)}},
								core.View{
									Style: core.Style{FlexShrink: core.Shrink(1), Gap: 2},
									Children: []core.Node{
										core.Text{Content: "上次运行时游戏崩溃了，诊断日志（不含个人信息）已保存：", Style: core.Style{Color: core.RGB(0xfff7ed), FontSize: 12.5, FontWeight: core.FontWeightSemibold}},
										core.Text{TestID: "crash-notice-path", ContentFunc: func() string { return store.location(pending.Get()) }, Style: core.Style{Color: core.RGB(0xfde68a), FontSize: 11.5}},
									},
								},
								base.Button{
									TestID: "crash-notice-dismiss",
									OnPress: func(core.PressEvent) {
										_ = store.markSeen(pending.Get())
										pending.Set("")
									},
									Style: core.Style{
										MinWidth:       core.Pt(64),
										Height:         core.Pt(32),
										CornerRadius:   8,
										Background:     core.RGBA(0xfbbf24, 0.22),
										JustifyContent: core.JustifyCenter,
										AlignItems:     core.AlignCenter,
										Padding:        core.Symmetric(0, 10),
									},
									Children: []core.Node{core.Text{Content: "知道了", Style: core.Style{Color: core.RGB(0xfff7ed), FontSize: 12.5, FontWeight: core.FontWeightBold}}},
								},
							},
						},
					},
				}
			},
		}
	})
}
