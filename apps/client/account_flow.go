package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// Local settings keys.
const (
	settingServerAddr = "aether.serverAddr"
	settingAccount    = "aether.account"
)

// roomProbeTimeout bounds the room-browser request against a remote server.
const roomProbeTimeout = 5 * time.Second

// localRoomTag is the room the embedded local server seats the player in when no -room override is given. Remote servers instead default to the open world (an empty join tag).
const localRoomTag = "spire-01"

// openWorldName is the server-select name of the open world: the hub shards a Join with an empty room tag lands in.
const openWorldName = "开放世界"

// accountState holds the remote account session and the async plumbing for account and room-browser requests. Network calls run on goroutines and post their results back through post, which step drains on the frame thread, so the UI never blocks on the network (and WebAssembly never blocks its event loop).
type accountState struct {
	authURL string // -auth-url override; empty derives it from the server address
	storage core.Storage

	busy       *core.Signal[bool]
	loginError *core.Signal[string]
	realms     *core.Signal[*realmBrowser]

	anonymous bool              // remote server without accounts (dev); characters come from the local store
	account   string            // canonical account name after login
	session   string            // account session token
	tokens    map[string]string // canonical character name -> join token
	tokenExp  map[string]int64  // canonical character name -> join token expiry (unix seconds, 0 = unknown)
	fetchedAt time.Time         // when the join tokens were last refreshed from the account service

	// news is the login screen's message of the day and version notes; newsSeq drops answers of superseded requests.
	news    *core.Signal[loginNews]
	newsSeq uint64

	// pw is the in-game change-password form.
	pw passwordForm

	mu      sync.Mutex
	pending []func()
}

// loginNews is what the login screen shows from the server's GET /auth/motd (or the embedded realm's own message).
type loginNews struct {
	loading bool
	locale  string
	text    string
	notes   string
	version string
	err     string
}

// passwordForm holds the change-password inputs and their outcome.
type passwordForm struct {
	current *core.Signal[string]
	next    *core.Signal[string]
	confirm *core.Signal[string]
	err     *core.Signal[string]
	notice  *core.Signal[string]
	busy    *core.Signal[bool]
}

// realmBrowser is the server-select screen's data: the local realm, or the remote server's live rooms from the room browser.
type realmBrowser struct {
	local   bool
	loading bool
	err     string
	rttMS   int // measured room-list round trip; -1 until measured
	rooms   []protocol.RoomSummary
}

// realmEntry is one selectable row in the server-select list.
type realmEntry struct {
	name     string // shown name
	tag      string // room tag to join
	members  int
	capacity int
	isNew    bool // the room does not exist yet and will be created on entry
	open     bool // the open world: shards are added as they fill, so it is never full
}

func newAccountState(cx *core.Scope, authURL string) *accountState {
	return &accountState{
		authURL:    strings.TrimSpace(authURL),
		storage:    cx.Storage(),
		busy:       core.NewSignal(cx, false),
		loginError: core.NewSignal(cx, ""),
		realms:     core.NewSignal(cx, &realmBrowser{local: true, rttMS: -1}),
		tokens:     make(map[string]string),
		tokenExp:   make(map[string]int64),
		news:       core.NewSignal(cx, loginNews{}),
		pw: passwordForm{
			current: core.NewSignal(cx, ""),
			next:    core.NewSignal(cx, ""),
			confirm: core.NewSignal(cx, ""),
			err:     core.NewSignal(cx, ""),
			notice:  core.NewSignal(cx, ""),
			busy:    core.NewSignal(cx, false),
		},
	}
}

// post queues fn to run on the frame thread; safe from any goroutine.
func (s *accountState) post(fn func()) {
	s.mu.Lock()
	s.pending = append(s.pending, fn)
	s.mu.Unlock()
}

// drainAccountResults applies finished account and room-browser requests; called once per frame.
func (a *clientApp) drainAccountResults() {
	if a.acct == nil {
		return
	}
	a.acct.mu.Lock()
	fns := a.acct.pending
	a.acct.pending = nil
	a.acct.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// gameURL is the normalized remote WebSocket URL, or "" for the embedded local server.
func (a *clientApp) gameURL() (string, error) {
	return auth.NormalizeGameURL(a.lobbyWS.Get())
}

// remoteMode reports whether the client targets a dedicated server rather than the embedded one or a test transport.
func (a *clientApp) remoteMode() bool {
	if a.opts.transport != nil {
		return false
	}
	u, err := a.gameURL()
	return err == nil && u != ""
}

// accountsEnabled reports whether characters and join tokens come from the remote account service.
func (a *clientApp) accountsEnabled() bool {
	return a.remoteMode() && a.acct != nil && !a.acct.anonymous && a.acct.session != ""
}

func (a *clientApp) accountClient() (*auth.Client, error) {
	base := a.acct.authURL
	if base == "" {
		gu, err := a.gameURL()
		if err != nil {
			return nil, err
		}
		if base, err = auth.AccountURLFromGameURL(gu); err != nil {
			return nil, err
		}
	}
	return auth.NewClient(base), nil
}

// joinTokenFor returns the join token the account service issued for name, falling back to the -auth-token flag.
func (a *clientApp) joinTokenFor(name string) string {
	if a.acct != nil {
		if tok := a.acct.tokens[progression.CanonicalName(name)]; tok != "" {
			return tok
		}
	}
	return strings.TrimSpace(a.opts.authToken)
}

// joinTokenRefreshMargin refreshes a join token this long before it expires, so a token never lapses between the check and the Join.
const joinTokenRefreshMargin = time.Minute

// joinTokenStale reports whether the account service's join token for name has expired (or is about to) and should be refreshed before the next Join. Tokens refreshed within the last minute are kept even if they look expired, so a client clock running ahead of the server cannot loop on refreshes; the server then decides.
func (a *clientApp) joinTokenStale(name string, now time.Time) bool {
	if !a.accountsEnabled() {
		return false
	}
	exp := a.acct.tokenExp[progression.CanonicalName(name)]
	if exp == 0 || now.Before(time.Unix(exp, 0).Add(-joinTokenRefreshMargin)) {
		return false
	}
	return now.Sub(a.acct.fetchedAt) > time.Minute
}

// sessionExpired reports whether err is the account service refusing the session token (expired or revoked), which only a fresh login fixes.
func sessionExpired(err error) bool {
	var apiErr *auth.APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}

// returnToLogin drops the account session after the account service refused it and shows reason on the login screen.
func (a *clientApp) returnToLogin(reason string) {
	a.closeAllModals()
	a.chatOpen.Set(false)
	a.disconnect()
	a.acct.session = ""
	clear(a.acct.tokens)
	clear(a.acct.tokenExp)
	a.acct.busy.Set(false)
	a.lobbyCustomizeOpen.Set(false)
	a.lobbyCloseup.Set(false)
	a.entryStage.Set(entryLogin)
	a.inLobby.Set(true)
	a.acct.loginError.Set(reason)
}

// sessionExpiredText is shown on the login screen when the account session ran out.
func sessionExpiredText() string { return tr("login.sessionexpired") }

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"login.sessionexpired": "登录已失效，请重新登录",
		"login.badaddr":        "服务器地址格式不正确",
		"login.nopasskey":      "该服务器暂不支持通行密钥登录，请使用账号密码",

		"login.news.title":       "服务器公告",
		"login.news.loading":     "正在获取服务器公告…",
		"login.news.unavailable": "暂时无法获取服务器公告",
		"login.news.notes":       "版本说明",
		"login.news.refresh":     "刷新服务器公告",

		"account.pw.tab":          "账号安全",
		"account.pw.title":        "修改密码",
		"account.pw.desc":         "修改后，其他设备上的登录会立即失效",
		"account.pw.current":      "当前密码",
		"account.pw.new":          "新密码（至少 8 个字符）",
		"account.pw.confirm":      "再次输入新密码",
		"account.pw.submit":       "确认修改",
		"account.pw.busy":         "正在修改…",
		"account.pw.needcurrent":  "请输入当前密码",
		"account.pw.mismatch":     "两次输入的新密码不一致",
		"account.pw.wrongcurrent": "当前密码不正确",
		"account.pw.done":         "密码已修改，其他设备上的登录已失效",
		"account.pw.noaccount":    "当前服务器未启用账号系统，无需密码",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"login.sessionexpired": "Your login expired. Please log in again",
		"login.badaddr":        "The server address is not valid",
		"login.nopasskey":      "This server does not support passkey login yet; use your account and password",

		"login.news.title":       "Server news",
		"login.news.loading":     "Loading server news…",
		"login.news.unavailable": "Server news is unavailable right now",
		"login.news.notes":       "Release notes",
		"login.news.refresh":     "Refresh server news",

		"account.pw.tab":          "Account",
		"account.pw.title":        "Change password",
		"account.pw.desc":         "Logins on your other devices end as soon as you change it",
		"account.pw.current":      "Current password",
		"account.pw.new":          "New password (at least 8 characters)",
		"account.pw.confirm":      "Repeat the new password",
		"account.pw.submit":       "Change password",
		"account.pw.busy":         "Changing…",
		"account.pw.needcurrent":  "Enter your current password",
		"account.pw.mismatch":     "The new passwords do not match",
		"account.pw.wrongcurrent": "The current password is wrong",
		"account.pw.done":         "Password changed; logins on your other devices have ended",
		"account.pw.noaccount":    "This server has no accounts, so there is no password to change",
	})
}

// passwordChangeError checks the change-password form with the account service's own rules (auth.ValidatePassword: 8-72 bytes, and a new password different from the current one) before any request; it returns the localized message of the first problem, or "".
func passwordChangeError(current, next, confirm string) string {
	if current == "" {
		return tr("account.pw.needcurrent")
	}
	if err := auth.ValidatePassword(next); err != nil {
		return authErrorText(err)
	}
	if next != confirm {
		return tr("account.pw.mismatch")
	}
	if next == current {
		return tr("reason.auth.same_password")
	}
	return ""
}

// passwordChangeHint is the live line under the new-password fields: it reports only problems in fields the player already filled in.
func passwordChangeHint(next, confirm string) string {
	if next != "" {
		if err := auth.ValidatePassword(next); err != nil {
			return authErrorText(err)
		}
	}
	if confirm != "" && next != confirm {
		return tr("account.pw.mismatch")
	}
	return ""
}

// submitPasswordChange sends the change-password form to the account service. On success the new session and join tokens replace the old ones (the service revokes every session issued before the change); a wrong current password stays in the form as an error, while a refused session returns to the login screen.
func (a *clientApp) submitPasswordChange() {
	f := &a.acct.pw
	if f.busy.Get() {
		return
	}
	f.err.Set("")
	f.notice.Set("")
	if !a.accountsEnabled() {
		f.err.Set(tr("account.pw.noaccount"))
		return
	}
	current, next, confirm := f.current.Get(), f.next.Get(), f.confirm.Get()
	if msg := passwordChangeError(current, next, confirm); msg != "" {
		f.err.Set(msg)
		a.playErrorCue(msg)
		return
	}
	api, err := a.accountClient()
	if err != nil {
		f.err.Set(tr("login.badaddr"))
		return
	}
	session := a.acct.session
	f.busy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		resp, err := api.ChangePassword(ctx, session, current, next)
		a.acct.post(func() {
			f.busy.Set(false)
			if err != nil {
				var apiErr *auth.APIError
				switch {
				case errors.As(err, &apiErr) && apiErr.Code == "invalid_credentials":
					// The service answers a wrong current password with 401 too, so it is checked before sessionExpired.
					f.err.Set(tr("account.pw.wrongcurrent"))
				case sessionExpired(err):
					a.returnToLogin(sessionExpiredText())
					return
				default:
					f.err.Set(accountErrorText(err))
				}
				a.playErrorCue(f.err.Get())
				return
			}
			a.acct.session = resp.Session
			a.storeJoinTokens(resp.Characters)
			f.current.Set("")
			f.next.Set("")
			f.confirm.Set("")
			f.notice.Set(tr("account.pw.done"))
		})
	}()
}

// passwordChangeCard is the change-password form of the in-game security center (ops panel, account tab). Servers without accounts show why there is nothing to change instead of a form that cannot work.
func (a *clientApp) passwordChangeCard() core.Node {
	f := &a.acct.pw
	field := func(testID, placeholderKey string, sig *core.Signal[string]) core.Node {
		return core.View{
			Style: core.Style{
				Height:       core.Pt(44),
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamInputBdr,
				CornerRadius: 999,
				Padding:      core.Symmetric(0, 14),
				Gap:          8,
			},
			Children: []core.Node{
				core.Icon{SVG: lucide.Lock(), Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: core.RGB(0x9a8a66)}},
				base.Input{
					TestID:      testID,
					Placeholder: a.tr(placeholderKey),
					Masked:      true,
					Value:       func() string { return sig.Get() },
					OnChange:    func(v string) { sig.Set(v) },
					Style:       core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Background: core.RGBA(0x000000, 0), Color: core.RGB(0x2a3042), FontSize: 13},
				},
			},
		}
	}
	message := func(testID string, sig *core.Signal[string], color core.Color) core.Node {
		return core.Show{
			When: func() bool { return sig.Get() != "" },
			Then: func(*core.Scope) core.Node {
				return core.Text{TestID: testID, ContentFunc: func() string { return sig.Get() }, Style: core.Style{Color: color, FontSize: 12, FontWeight: core.FontWeightSemibold}}
			},
		}
	}
	return core.View{
		TestID: "account-security",
		Style:  creamCardStyle(core.Symmetric(14, 16), 10).Merge(core.Style{MaxWidth: core.Pt(460)}),
		Children: []core.Node{
			core.Text{ContentFunc: func() string { return a.tr("account.pw.title") }, Style: core.Style{Color: aeNavy, FontSize: 15, FontWeight: core.FontWeightBold}},
			core.Show{
				When: func() bool {
					_ = a.lobbyWS.Get()
					return a.accountsEnabled()
				},
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Gap: 10},
						Children: []core.Node{
							core.Text{ContentFunc: func() string { return a.tr("account.pw.desc") }, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11.5}},
							field("account-pw-current", "account.pw.current", f.current),
							field("account-pw-new", "account.pw.new", f.next),
							field("account-pw-confirm", "account.pw.confirm", f.confirm),
							core.Show{
								When: func() bool { return passwordChangeHint(f.next.Get(), f.confirm.Get()) != "" },
								Then: func(*core.Scope) core.Node {
									return core.Text{
										TestID:      "account-pw-hint",
										ContentFunc: func() string { return passwordChangeHint(f.next.Get(), f.confirm.Get()) },
										Style:       core.Style{Color: aeErrorText, FontSize: 11.5, Padding: core.Edges{Left: 14}},
									}
								},
							},
							message("account-pw-error", f.err, aeErrorText),
							message("account-pw-notice", f.notice, aeSuccessText),
							base.Button{
								TestID:  "account-pw-submit",
								OnPress: func(core.PressEvent) { a.submitPasswordChange() },
								Style: core.Style{
									Height:         core.Pt(44),
									Background:     aeNavy,
									BorderWidth:    1,
									BorderColor:    core.RGBA(0xf2c14e, 0.45),
									CornerRadius:   999,
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignCenter,
								},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											if f.busy.Get() {
												return a.tr("account.pw.busy")
											}
											return a.tr("account.pw.submit")
										},
										Style: core.Style{Color: aeNavyIvory, FontSize: 14, FontWeight: core.FontWeightBold},
									},
								},
							},
						},
					}
				},
				Else: func(*core.Scope) core.Node {
					return core.Text{TestID: "account-pw-unavailable", ContentFunc: func() string { return a.tr("account.pw.noaccount") }, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 12}}
				},
			},
		},
	}
}

// refreshLoginNews loads the login screen's message of the day and version notes in the current locale: from the dedicated server's GET /auth/motd, or the embedded realm's own message (the local server runs sim.DefaultMOTD). It runs each time the login screen opens and when the language changes; an answer that arrives after a newer request is dropped.
func (a *clientApp) refreshLoginNews() {
	locale := protocol.NormalizeLocale(currentLocale())
	a.acct.newsSeq++
	seq := a.acct.newsSeq
	gu, err := a.gameURL()
	if err != nil {
		a.acct.news.Set(loginNews{locale: locale, err: tr("login.badaddr")})
		return
	}
	if a.opts.transport != nil {
		// A test transport has no account listener to ask.
		a.acct.news.Set(loginNews{locale: locale})
		return
	}
	if gu == "" {
		text, notes := sim.DefaultMOTD().Localized(locale)
		a.acct.news.Set(loginNews{locale: locale, text: text, notes: notes})
		return
	}
	api, err := a.accountClient()
	if err != nil {
		a.acct.news.Set(loginNews{locale: locale, err: tr("login.badaddr")})
		return
	}
	a.acct.news.Set(loginNews{locale: locale, loading: true})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := api.MOTD(ctx, locale)
		a.acct.post(func() {
			if seq != a.acct.newsSeq {
				return
			}
			if err != nil {
				a.acct.news.Set(loginNews{locale: locale, err: tr("login.news.unavailable")})
				return
			}
			a.acct.news.Set(loginNews{locale: locale, text: resp.Text, notes: resp.Notes, version: resp.Version})
		})
	}()
}

// loginNewsLines is the login screen's news card text: the message (or the loading/error line) and the labelled version notes.
func loginNewsLines(n loginNews) (text, notes string) {
	switch {
	case n.loading:
		return tr("login.news.loading"), ""
	case n.err != "":
		return n.err, ""
	}
	text = n.text
	if n.notes != "" {
		label := tr("login.news.notes")
		if n.version != "" {
			label += " " + n.version
		}
		notes = label + "：" + n.notes
		if n.locale == protocol.LocaleEN {
			notes = label + ": " + n.notes
		}
	}
	return text, notes
}

// accountErrorText is the localized message of an account-service failure (authErrorText).
func accountErrorText(err error) string {
	return authErrorText(err)
}

// loginFieldErrors validates the login form with the same rules the account service enforces (pkg/auth), so a bad account name or password is reported inline before any request. Empty fields report nothing until submit (submit=true).
func loginFieldErrors(account, password string, submit bool) (accountErr, passwordErr string) {
	if strings.TrimSpace(account) != "" || submit {
		if _, err := auth.NormalizeAccountName(account); err != nil {
			accountErr = authErrorText(err)
		}
	}
	if password != "" || submit {
		if err := auth.ValidatePassword(password); err != nil {
			passwordErr = authErrorText(err)
		}
	}
	return accountErr, passwordErr
}

// loginFieldHint is the inline validation line under a login field; it shows only for a remote server, since the embedded local realm needs no credentials.
func (a *clientApp) loginFieldHint(testID string, msg func() string) core.Node {
	text := func() string {
		if strings.TrimSpace(a.lobbyWS.Get()) == "" {
			return ""
		}
		return msg()
	}
	return core.Show{
		When: func() bool { return text() != "" },
		Then: func(*core.Scope) core.Node {
			return core.Text{TestID: testID, ContentFunc: text, Style: core.Style{Color: aeErrorText, FontSize: 11.5, Padding: core.Edges{Left: 16}}}
		},
	}
}

func (a *clientApp) persistSetting(key, value string) {
	if a.acct == nil {
		return
	}
	if strings.TrimSpace(value) == "" {
		a.acct.storage.RemoveItem(key)
		return
	}
	_ = a.acct.storage.SetItem(key, value)
}

// submitLogin handles the login and register buttons. An empty server address enters the embedded local realm without credentials; a remote address logs in (or registers) against the server's account service and loads the roster from it.
func (a *clientApp) submitLogin(register bool) {
	if a.acct.busy.Get() {
		return
	}
	a.acct.loginError.Set("")
	gu, err := a.gameURL()
	if err != nil {
		a.acct.loginError.Set(tr("login.badaddr"))
		return
	}
	a.persistSetting(settingServerAddr, a.lobbyWS.Get())
	a.acct.session = ""
	a.acct.account = ""
	a.acct.anonymous = false
	clear(a.acct.tokens)
	clear(a.acct.tokenExp)
	if gu == "" || a.opts.transport != nil {
		a.acct.realms.Set(&realmBrowser{local: true, rttMS: -1})
		a.refreshSavedCharacters()
		a.lobbyCreating.Set(len(a.savedChars.Get().items) == 0)
		a.entryStage.Set(entryServers)
		return
	}
	if a.loginMode.Get() != 0 {
		a.acct.loginError.Set(tr("login.nopasskey"))
		return
	}
	api, err := a.accountClient()
	if err != nil {
		a.acct.loginError.Set(tr("login.badaddr"))
		return
	}
	account := strings.TrimSpace(a.loginAccount.Get())
	password := a.loginPass.Get()
	// Filled-in fields must pass the account service's rules; empty ones still go to the server, since an anonymous server needs no credentials and a regular one answers with its own error.
	if accErr, pwErr := loginFieldErrors(account, password, false); accErr != "" || pwErr != "" {
		// The inline field messages under the inputs already show which rule failed; the form error repeats the first one.
		a.acct.loginError.Set(cmp.Or(accErr, pwErr))
		a.playErrorCue(cmp.Or(accErr, pwErr))
		return
	}
	a.acct.busy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		info, err := api.Info(ctx)
		if err == nil && info.Anonymous {
			a.acct.post(func() {
				a.acct.busy.Set(false)
				a.acct.anonymous = true
				a.finishRemoteLogin(account, nil)
			})
			return
		}
		var resp auth.LoginResponse
		if err == nil {
			if register {
				resp, err = api.Register(ctx, account, password)
			} else {
				resp, err = api.Login(ctx, account, password)
			}
		}
		a.acct.post(func() {
			a.acct.busy.Set(false)
			if err != nil {
				msg := accountErrorText(err)
				a.acct.loginError.Set(msg)
				a.playErrorCue(msg)
				return
			}
			a.acct.account = resp.Account
			a.acct.session = resp.Session
			a.loginPass.Set("")
			a.finishRemoteLogin(resp.Account, resp.Characters)
		})
	}()
}

// finishRemoteLogin moves to server select after a remote login; chars is the server roster (nil on anonymous servers, which use the local store).
func (a *clientApp) finishRemoteLogin(account string, chars []auth.Character) {
	a.persistSetting(settingAccount, account)
	if a.acct.anonymous {
		a.refreshSavedCharacters()
	} else {
		a.applyRemoteRoster(chars)
	}
	a.lobbyCreating.Set(len(a.savedChars.Get().items) == 0)
	a.selectedServerIdx.Set(0)
	a.entryStage.Set(entryServers)
	a.refreshRealms()
}

// applyRemoteRoster stores the join tokens and shows the server's characters.
func (a *clientApp) applyRemoteRoster(chars []auth.Character) {
	a.storeJoinTokens(chars)
	list := make([]progression.ProfileSnapshot, 0, len(chars))
	for _, c := range chars {
		list = append(list, c.Profile)
	}
	a.applyRoster(list)
}

// storeJoinTokens replaces the join tokens with the ones the account service just issued for chars.
func (a *clientApp) storeJoinTokens(chars []auth.Character) {
	clear(a.acct.tokens)
	clear(a.acct.tokenExp)
	for _, c := range chars {
		a.setJoinToken(c)
	}
	a.acct.fetchedAt = time.Now()
}

func (a *clientApp) setJoinToken(c auth.Character) {
	canon := progression.CanonicalName(c.Profile.Name)
	a.acct.tokens[canon] = c.JoinToken
	a.acct.tokenExp[canon] = c.JoinTokenExpires
}

// fetchRemoteRoster reloads the roster and fresh join tokens from the account service.
func (a *clientApp) fetchRemoteRoster(after func()) {
	api, err := a.accountClient()
	if err != nil {
		a.lobbyError.Set(fmt.Sprintf("读取角色列表失败：%v", err))
		return
	}
	session := a.acct.session
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		chars, err := api.Characters(ctx, session)
		a.acct.post(func() {
			if err != nil {
				if sessionExpired(err) {
					a.returnToLogin(sessionExpiredText())
					return
				}
				a.lobbyError.Set("读取角色列表失败：" + accountErrorText(err))
				return
			}
			a.applyRemoteRoster(chars)
			if after != nil {
				after()
			}
		})
	}()
}

// createRemoteCharacter creates the lobby's character on the account service, then runs after on success.
func (a *clientApp) createRemoteCharacter(after func()) {
	if a.acct.busy.Get() {
		return
	}
	name, err := auth.ValidateCharacterName(a.lobbyName.Get())
	if err != nil {
		a.lobbyError.Set(err.Error())
		return
	}
	api, err := a.accountClient()
	if err != nil {
		a.lobbyError.Set(err.Error())
		return
	}
	req := auth.CreateCharacterRequest{
		Name:       name,
		Class:      a.lobbyClass.Get() % 3,
		Gender:     a.lobbyGender.Get() % 2,
		Appearance: a.lobbyAppearance.Get().Normalize(),
	}
	session := a.acct.session
	a.acct.busy.Set(true)
	a.lobbyError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		ch, err := api.CreateCharacter(ctx, session, req)
		a.acct.post(func() {
			a.acct.busy.Set(false)
			if err != nil {
				a.lobbyError.Set("创建角色失败：" + accountErrorText(err))
				return
			}
			a.setJoinToken(ch)
			items := append([]progression.ProfileSnapshot(nil), a.savedChars.Get().items...)
			items = append(items, ch.Profile)
			a.lobbyCustomizeOpen.Set(false)
			a.lobbyCloseup.Set(false)
			a.lobbyCreating.Set(false)
			a.lobbyName.Set(ch.Profile.Name)
			a.applyRoster(items)
			a.lobbyNotice.Set(fmt.Sprintf("已创建角色「%s」", ch.Profile.Name))
			if after != nil {
				after()
			}
		})
	}()
}

// deleteRemoteCharacter deletes name on the account service and reloads the roster.
func (a *clientApp) deleteRemoteCharacter(name string) {
	api, err := a.accountClient()
	if err != nil {
		a.lobbyError.Set(err.Error())
		return
	}
	session := a.acct.session
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := api.DeleteCharacter(ctx, session, name)
		a.acct.post(func() {
			if err != nil {
				a.lobbyError.Set(fmt.Sprintf("删除角色「%s」失败：%s", name, accountErrorText(err)))
				return
			}
			a.fetchRemoteRoster(func() {
				if list := a.savedChars.Get().items; len(list) > 0 {
					a.selectSavedCharacter(list[0])
					a.lobbyNotice.Set(fmt.Sprintf("已删除角色「%s」", name))
					return
				}
				a.startNewCharacter()
				a.lobbyNotice.Set(fmt.Sprintf("已删除角色「%s」，请创建新角色", name))
			})
		})
	}()
}

// refreshRealms reloads the server-select data: the single local realm, or the remote server's room browser with a measured round trip.
func (a *clientApp) refreshRealms() {
	gu, err := a.gameURL()
	if err != nil || gu == "" || a.opts.transport != nil {
		a.acct.realms.Set(&realmBrowser{local: true, rttMS: -1})
		return
	}
	a.acct.realms.Set(&realmBrowser{loading: true, rttMS: -1})
	go func() {
		rb := &realmBrowser{rttMS: -1}
		tr, err := netplay.DialWebSocket(gu, nil)
		if err == nil {
			var rooms []protocol.RoomSummary
			var rtt time.Duration
			rooms, rtt, err = client.ProbeRoomList(tr, 0, roomProbeTimeout)
			_ = tr.Close()
			if err == nil {
				rb.rooms = rooms
				rb.rttMS = max(1, int(rtt.Round(time.Millisecond)/time.Millisecond))
			}
		}
		if err != nil {
			rb.err = "无法连接服务器：" + err.Error()
		}
		a.acct.post(func() {
			a.acct.realms.Set(rb)
			if a.selectedServerIdx.Get() >= len(a.realmEntries()) {
				a.selectedServerIdx.Set(0)
			}
		})
	}()
}

// realmEntries lists the selectable rows: the local realm, or for a remote server the open world (its hub shards, joined with an empty room tag) followed by the server's tagged lobbies. A -room override is listed first so it stays the default selection.
func (a *clientApp) realmEntries() []realmEntry {
	if !a.remoteMode() {
		return []realmEntry{{name: "本地服务器", tag: a.opts.room}}
	}
	rb := a.acct.realms.Get()
	world := realmEntry{name: openWorldName, isNew: true, open: true}
	override := strings.TrimSpace(a.opts.room)
	var lobbies []realmEntry
	overrideIdx := -1
	if override != "" {
		lobbies = append(lobbies, realmEntry{name: override, tag: override, isNew: true})
		overrideIdx = 0
	}
	if rb != nil {
		for _, r := range rb.rooms {
			switch {
			case r.Kind == protocol.RoomKindInstance:
				// Private per-party runs are never joinable from server select.
			case r.Tag == "" || r.Kind == protocol.RoomKindHub:
				// Untagged rooms are the quick-join pool: hub shards, or the quick rooms of a server without hubs (or one too old to report room kinds).
				world.members += int(r.Members)
				world.capacity += int(r.Capacity)
				world.isNew = false
			case r.Tag == override:
				lobbies[overrideIdx].members, lobbies[overrideIdx].capacity, lobbies[overrideIdx].isNew = int(r.Members), int(r.Capacity), false
			default:
				lobbies = append(lobbies, realmEntry{name: r.Tag, tag: r.Tag, members: int(r.Members), capacity: int(r.Capacity)})
			}
		}
	}
	if override != "" {
		return append([]realmEntry{lobbies[0], world}, lobbies[1:]...)
	}
	return append([]realmEntry{world}, lobbies...)
}

func (a *clientApp) selectedRealm() realmEntry {
	entries := a.realmEntries()
	idx := a.selectedServerIdx.Get()
	if idx < 0 || idx >= len(entries) {
		idx = 0
	}
	return entries[idx]
}

// full reports whether the room is at capacity; the open world never is.
func (e realmEntry) full() bool {
	return !e.open && e.capacity > 0 && e.members >= e.capacity
}

// realmEnterBlocked reports whether the selected room cannot be entered right now, with the button caption explaining why.
func (a *clientApp) realmEnterBlocked() (bool, string) {
	if !a.remoteMode() {
		return false, ""
	}
	rb := a.acct.realms.Get()
	switch {
	case rb == nil || rb.local || rb.loading:
		return true, "正在获取房间列表"
	case rb.err != "":
		return true, "无法连接服务器"
	case a.selectedRealm().full():
		return true, "房间已满"
	}
	return false, ""
}

// realmName is the selected server's display name: the local realm or the remote host.
func (a *clientApp) realmName() string {
	if !a.remoteMode() {
		return "本地服务器"
	}
	gu, _ := a.gameURL()
	if u, err := url.Parse(gu); err == nil && u.Host != "" {
		return u.Host
	}
	return gu
}

// serverLabel is the character-select caption naming the server and room being entered.
func (a *clientApp) serverLabel() string {
	if !a.remoteMode() {
		return "服务器 · 本地服务器"
	}
	room := strings.TrimSpace(a.lobbyRoom.Get())
	if room == "" {
		return "服务器 · " + a.realmName()
	}
	return fmt.Sprintf("服务器 · %s（%s）", a.realmName(), room)
}

// realmStatusLine describes the selected realm with real data only: the local realm has no network, and remote rows show the measured round trip and live occupancy.
func (a *clientApp) realmStatusLine() string {
	if !a.remoteMode() {
		return "本地 · 内置权威服务器"
	}
	rb := a.acct.realms.Get()
	if rb == nil || rb.local {
		return "尚未获取房间列表"
	}
	if rb.loading {
		return "正在获取房间列表…"
	}
	if rb.err != "" {
		return rb.err
	}
	e := a.selectedRealm()
	parts := []string{fmt.Sprintf("延迟 %d ms", rb.rttMS)}
	if e.isNew {
		parts = append(parts, "进入时创建")
	} else {
		parts = append(parts, fmt.Sprintf("在线 %d/%d", e.members, e.capacity))
	}
	return strings.Join(parts, "  ·  ")
}
