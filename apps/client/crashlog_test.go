//go:build !js

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const (
	testCrashAccount   = "alice.wonder"
	testCrashCharacter = "星月旅人"
	testCrashToken     = "sess_9f8e7d6c5b4a39281706f5e4d3c2b1a0ffee"
)

func testCrashRedactor() crashRedactor {
	r := newCrashRedactor(testCrashAccount, testCrashCharacter, testCrashToken, "x")
	r.home = "/Users/alicew"
	r.user = "alicew"
	return r
}

func TestCrashRedactorRemovesPersonalData(t *testing.T) {
	r := testCrashRedactor()
	in := strings.Join([]string{
		"panic: profile " + testCrashCharacter + " of " + testCrashAccount + " failed with token " + testCrashToken,
		"open /Users/alicew/Library/Application Support/aether-game/saves/aether.db: locked",
		"C:/Users/alicew/AppData/Roaming/aether-game is not alicew's",
		"mail alice@example.com from 203.0.113.42, local 127.0.0.1",
		"authorization: Bearer abc.def-ghi",
		`{"password":"hunter2","session":"s3cr3t"}`,
		"join token=AbCdEf123456",
		"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.c2lnbmF0dXJl",
		"digest 4f2a9c81d0e7b6a5f4e3d2c1b0a99887766554433",
		"",
		"goroutine 1 [running]:",
		"github.com/nsgo-dev/aether-game/apps/client.(*clientApp).openBagSlot(0x14000123450, 0x7)",
		"\tgithub.com/nsgo-dev/aether-game/apps/client/bag_panel.go:412 +0x1a4",
		"github.com/nsgo-dev/nsgo@v0.5.1-nightly.20261208.0.20261209142258-e23d9d421399/core.(*Scope).run(...)",
		"TestClientRunsEmbeddedAuthoritativeDungeonWithAITrinity",
	}, "\n")
	out := r.redact(in)
	for _, secret := range []string{testCrashAccount, testCrashCharacter, testCrashToken, "alicew", "/Users/alicew", "alice@example.com", "203.0.113.42", "abc.def-ghi", "hunter2", "s3cr3t", "AbCdEf123456", "eyJhbGciOiJIUzI1NiJ9", "4f2a9c81d0e7b6a5f4e3d2c1b0a99887766554433"} {
		if strings.Contains(out, secret) {
			t.Errorf("redacted crash text still contains %q:\n%s", secret, out)
		}
	}
	for _, keep := range []string{
		"~/Library/Application Support/aether-game/saves/aether.db",
		"127.0.0.1",
		"github.com/nsgo-dev/aether-game/apps/client.(*clientApp).openBagSlot(0x14000123450, 0x7)",
		"bag_panel.go:412 +0x1a4",
		"nsgo@v0.5.1-nightly.20261208.0.20261209142258-e23d9d421399/core.(*Scope).run",
		"TestClientRunsEmbeddedAuthoritativeDungeonWithAITrinity",
		"goroutine 1 [running]:",
	} {
		if !strings.Contains(out, keep) {
			t.Errorf("redaction removed diagnostic text %q:\n%s", keep, out)
		}
	}
	if !strings.Contains(r.redact("x marks"), "x marks") {
		t.Error("one-rune secrets must be ignored")
	}
}

func TestCrashLogFormatCarriesVersionPlatformAndStack(t *testing.T) {
	at := time.Date(2026, 12, 12, 3, 4, 5, 0, time.UTC)
	log := string(formatCrashLog(crashReport{at: at, kind: "go panic", value: "boom for " + testCrashCharacter, trace: "goroutine 7 [running]:\nmain.explode()\n\t/Users/alicew/src/main.go:9"}, testCrashRedactor()))
	for _, want := range []string{"version: " + clientBuildVersion, "platform: ", "go: go", "time: 2026-12-12T03:04:05Z", "kind: go panic", "panic: boom for " + redactedMark, "main.explode()", "~/src/main.go:9"} {
		if !strings.Contains(log, want) {
			t.Errorf("crash log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, testCrashCharacter) || strings.Contains(log, "alicew") {
		t.Fatalf("crash log leaks personal data:\n%s", log)
	}
	if got := crashLogName(at, 3); got != "aether-crash-20261212T030405.000Z-03.log" {
		t.Fatalf("crashLogName = %q", got)
	}
}

// A panic in a press handler is caught at the root, written as a redacted log with version and stack, and replaced by the crash screen, whose reload button rebuilds the app.
func TestCrashGuardRecoversPanicIntoRedactedLog(t *testing.T) {
	dir := t.TempDir()
	store := dirCrashStore{dir: dir}
	builds := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return crashGuard(store, func() []string { return []string{testCrashCharacter, testCrashToken} }, func(cx *core.Scope) core.Node {
			builds++
			return base.Button{
				TestID: "boom",
				OnPress: func(core.PressEvent) {
					panic("bag slot exploded for " + testCrashCharacter + " using " + testCrashToken)
				},
				Children: []core.Node{core.Text{Content: "boom"}},
			}
		})
	}, nsgotest.Size(640, 400), nsgotest.NoGPU())

	app.Press("id:boom")
	app.Advance(time.Second / 30)
	if !app.Exists("id:crash-screen") {
		t.Fatal("a panic in the app must be recovered into the crash screen")
	}
	names, err := store.names()
	if err != nil || len(names) != 1 {
		t.Fatalf("want one crash log, got %v (%v)", names, err)
	}
	if shown := app.Find("id:crash-screen-path").Text; !strings.Contains(shown, filepath.Join(dir, names[0])) {
		t.Fatalf("crash screen does not show the log path: %q", shown)
	}
	data, err := os.ReadFile(filepath.Join(dir, names[0]))
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	for _, want := range []string{"version: " + clientBuildVersion, "kind: go panic", "panic: bag slot exploded for " + redactedMark, "TestCrashGuardRecoversPanicIntoRedactedLog"} {
		if !strings.Contains(log, want) {
			t.Errorf("crash log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, testCrashCharacter) || strings.Contains(log, testCrashToken) {
		t.Fatalf("crash log leaks a secret:\n%s", log)
	}
	if pendingCrashNotice(store) != "" {
		t.Fatal("a crash the player already saw on the crash screen must not be announced again on the next start")
	}

	app.Press("id:crash-screen-reload")
	app.Advance(time.Second / 30)
	if !app.Exists("id:boom") || builds != 2 {
		t.Fatalf("reload must rebuild the app: boom=%v builds=%d", app.Exists("id:boom"), builds)
	}
}

// On the next start the entry screens show where the last crash log is until the player dismisses it.
func TestCrashNoticeShowsLogPathOnNextStart(t *testing.T) {
	saveDir := t.TempDir()
	store := dirCrashStore{dir: nativeCrashDir(saveDir)}
	name, loc, err := writeCrashLog(store, crashReport{at: time.Now(), kind: "fatal go", trace: "goroutine 9 [running]:\nmain.server()"}, testCrashRedactor())
	if err != nil {
		t.Fatal(err)
	}
	var state *clientApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		state, node = newApp(cx, appOptions{room: "crash-notice", name: "Traveler", showLobby: true, startAtLauncher: true, saveDir: saveDir})
		return node
	}, nsgotest.Size(1120, 680), nsgotest.NoGPU())
	defer closeStore(t, state.localStore)

	if !app.Exists("id:screen-launcher") || !app.Exists("id:crash-notice") {
		t.Fatalf("launcher=%v notice=%v: the launcher must announce the last crash", app.Exists("id:screen-launcher"), app.Exists("id:crash-notice"))
	}
	if got := app.Find("id:crash-notice-path").Text; got != loc {
		t.Fatalf("notice path = %q, want %q", got, loc)
	}
	app.Press("id:crash-notice-dismiss")
	app.Advance(time.Second / 30)
	if app.Exists("id:crash-notice") {
		t.Fatal("the notice must close when dismissed")
	}
	if store.seen() != name || pendingCrashNotice(store) != "" {
		t.Fatalf("dismissal must be remembered: seen=%q", store.seen())
	}
	// A newer crash is announced again.
	if _, _, err := writeCrashLog(store, crashReport{at: time.Now().Add(time.Minute), kind: "go panic", trace: "x"}, testCrashRedactor()); err != nil {
		t.Fatal(err)
	}
	if pendingCrashNotice(store) == "" {
		t.Fatal("a crash after the dismissed one must be announced")
	}
}

func TestKVCrashStoreKeepsLogsInBrowserStorage(t *testing.T) {
	kv := &fakeKV{items: map[string]string{"aether.save.v1/x": "{}"}}
	store := kvCrashStore{kv: kv}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	name, loc, err := writeCrashLog(store, crashReport{at: at, kind: "go panic", value: "token=" + testCrashToken, trace: "stack"}, testCrashRedactor())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loc, kvCrashPrefix+name) {
		t.Fatalf("location %q does not name the storage key", loc)
	}
	if data, _ := store.read(name); strings.Contains(string(data), testCrashToken) || !strings.Contains(string(data), "token="+redactedMark) {
		t.Fatalf("stored log not redacted:\n%s", data)
	}
	second, _, err := writeCrashLog(store, crashReport{at: at, kind: "go panic", trace: "again"}, testCrashRedactor())
	if err != nil || second == name {
		t.Fatalf("a second crash in the same millisecond needs its own log: %q %q %v", name, second, err)
	}
	if got := pendingCrashNotice(store); got != second {
		t.Fatalf("pending = %q, want the newest %q", got, second)
	}
	if err := store.markSeen(second); err != nil || pendingCrashNotice(store) != "" {
		t.Fatalf("markSeen: %v pending=%q", err, pendingCrashNotice(store))
	}
}

func TestCrashSecretsCoverAccountAndCharacters(t *testing.T) {
	got := crashSecrets(nil, appOptions{name: testCrashCharacter, authToken: testCrashToken})
	if strings.Join(got, "|") != testCrashCharacter+"|"+testCrashToken {
		t.Fatalf("crashSecrets(nil) = %v", got)
	}
	a := &clientApp{acct: &accountState{account: testCrashAccount, session: "sess-1234567890", tokens: map[string]string{"星月": "join-abcdef"}}}
	joined := strings.Join(crashSecrets(a, appOptions{}), "|")
	for _, want := range []string{testCrashAccount, "sess-1234567890", "星月", "join-abcdef"} {
		if !strings.Contains(joined, want) {
			t.Errorf("crashSecrets misses %q: %s", want, joined)
		}
	}
}
