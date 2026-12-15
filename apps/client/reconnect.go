package main

import (
	"context"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/auth"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	reconnectBaseDelay = time.Second
	reconnectMaxDelay  = 30 * time.Second
	// reconnectWindow is how long the client keeps redialing after the connection dropped: the server holds the seat, instance, party slot and HP/cooldowns for sim.DefaultSeatHold (5 minutes), so retrying for that long resumes the same session.
	reconnectWindow = 5 * time.Minute
	// reconnectStaleAfter is how long a seated remote session may go without any inbound packet before it is treated as dropped.
	reconnectStaleAfter = 8 * time.Second
	// reconnectJoinTimeout bounds how long a reconnected transport may wait for its first snapshot before the attempt counts as failed.
	reconnectJoinTimeout = 10 * time.Second
)

type dialResult struct {
	tr  netplay.Transport
	err error
}

// reconnectState tracks remote-session recovery. Redials run on a goroutine that reports through a buffered channel, so the frame thread never blocks on the network.
type reconnectState struct {
	url        string // remote WebSocket URL; empty for local/custom transports, which never reconnect
	serverPeer netplay.PeerID
	opts       client.Options

	active     bool
	lostAt     time.Time // when the connection dropped; redials stop reconnectWindow later
	phase      int       // reconnectPhase* shown on the overlay
	attempts   int       // attempts since the last session that reached its first snapshot
	nextAt     time.Time // earliest time for the next redial
	retryAt    time.Time // pending same-connection RetryJoin after a "name already online" reject
	attachedAt time.Time // when the current reconnect session was attached or last re-sent its Join
	dial       chan dialResult
	refresh    chan tokenRefresh // in-flight join-token refresh from the account service
}

// tokenRefresh is the account service's answer to a roster request made before a redial.
type tokenRefresh struct {
	chars []auth.Character
	err   error
}

// reset abandons any in-flight dial and forgets the remote target.
func (r *reconnectState) reset() {
	r.abandonDial()
	*r = reconnectState{}
}

// finish marks recovery complete after the first snapshot arrived on the new session.
func (r *reconnectState) finish() {
	r.abandonDial()
	r.refresh = nil
	r.active = false
	r.lostAt = time.Time{}
	r.attempts = 0
	r.nextAt = time.Time{}
	r.retryAt = time.Time{}
}

// abandonDial drops an in-flight dial; a connection that completes later is drained and closed off the frame thread.
func (r *reconnectState) abandonDial() {
	if r.dial == nil {
		return
	}
	ch := r.dial
	r.dial = nil
	go func() {
		if res := <-ch; res.tr != nil {
			_ = res.tr.Close()
		}
	}()
}

// reconnectBackoff returns the exponential delay before attempt number attempts+1, capped at reconnectMaxDelay.
func reconnectBackoff(attempts int) time.Duration {
	if attempts < 0 {
		attempts = 0
	}
	if attempts >= 5 {
		return reconnectMaxDelay
	}
	return min(reconnectBaseDelay<<attempts, reconnectMaxDelay)
}

func dialWebSocket(url string) (netplay.Transport, error) {
	tr, err := netplay.DialWebSocket(url, nil)
	if err != nil {
		return nil, err
	}
	return tr, nil
}

// beginReconnect drops the broken session and schedules the first redial.
func (a *clientApp) beginReconnect(now time.Time) {
	if a.session != nil {
		// Rejoin the room the session was in last (a zone transfer or a followed party invite moves it), not the room it first logged in to.
		a.reconnect.opts.Room = a.session.Room()
		_ = a.session.Close()
		a.session = nil
	}
	a.hasSnap = false
	if !a.reconnect.active {
		a.reconnect.lostAt = now
	}
	a.reconnect.active = true
	a.reconnect.retryAt = time.Time{}
	a.scheduleReconnect(now)
}

// reconnectExpired reports whether the redial window since the connection dropped is over.
func (r *reconnectState) reconnectExpired(now time.Time) bool {
	return !r.lostAt.IsZero() && now.Sub(r.lostAt) >= reconnectWindow
}

// reconnectSchedule lists the redial delays the client uses within reconnectWindow: 1, 2, 4, 8, 16 s, then every 30 s.
func reconnectSchedule() []time.Duration {
	var out []time.Duration
	var total time.Duration
	for i := 0; ; i++ {
		d := reconnectBackoff(i)
		if total+d >= reconnectWindow {
			return out
		}
		total += d
		out = append(out, d)
	}
}

// scheduleReconnect plans the next redial with backoff, or gives up once reconnectWindow has passed since the connection dropped.
func (a *clientApp) scheduleReconnect(now time.Time) {
	r := &a.reconnect
	if r.reconnectExpired(now) {
		a.giveUpReconnect()
		return
	}
	r.nextAt = now.Add(reconnectBackoff(r.attempts))
	r.phase = reconnectPhaseWait
	a.setReconnectStatus(now)
}

func (a *clientApp) giveUpReconnect() {
	a.returnToCharSelect(tr("reconnect.giveup", int(reconnectWindow/time.Minute), a.reconnect.attempts))
}

// stepReconnect drives redials while no session is attached; called once per frame.
func (a *clientApp) stepReconnect(now time.Time) {
	r := &a.reconnect
	if r.dial != nil {
		select {
		case res := <-r.dial:
			r.dial = nil
			if res.err != nil || res.tr == nil {
				a.scheduleReconnect(now)
				return
			}
			a.startSession(res.tr, r.serverPeer, r.opts)
			r.attachedAt = now
			r.phase = reconnectPhaseRejoin
			a.setReconnectStatus(now)
		default:
		}
		return
	}
	// Tick the countdown on the overlay while waiting for the next redial.
	a.setReconnectStatus(now)
	if r.refresh != nil {
		select {
		case res := <-r.refresh:
			r.refresh = nil
			if !a.applyTokenRefresh(res, now) {
				return
			}
			// Fresh token in hand: dial right away.
		default:
			return
		}
	}
	if now.Before(r.nextAt) {
		return
	}
	if a.joinTokenStale(r.opts.Name, now) {
		// The join token expired while playing; a redial with it would be refused, so get a fresh one first.
		a.beginTokenRefresh()
		return
	}
	if a.accountsEnabled() {
		r.opts.AuthToken = a.joinTokenFor(r.opts.Name)
	}
	r.attempts++
	r.phase = reconnectPhaseDial
	a.setReconnectStatus(now)
	ch := make(chan dialResult, 1)
	r.dial = ch
	url := r.url
	go func() {
		tr, err := dialWebSocket(url)
		ch <- dialResult{tr: tr, err: err}
	}()
}

// beginTokenRefresh asks the account service for fresh join tokens on a goroutine; stepReconnect picks up the answer.
func (a *clientApp) beginTokenRefresh() {
	api, err := a.accountClient()
	if err != nil {
		a.returnToCharSelect(tr("reconnect.failed", err.Error()))
		return
	}
	a.reconnect.phase = reconnectPhaseRefresh
	a.setReconnectStatus(time.Now())
	ch := make(chan tokenRefresh, 1)
	a.reconnect.refresh = ch
	session := a.acct.session
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		chars, err := api.Characters(ctx, session)
		ch <- tokenRefresh{chars: chars, err: err}
	}()
}

// applyTokenRefresh stores refreshed join tokens and reports whether the redial may go ahead. An account session the service no longer accepts sends the player to the login screen; any other failure counts as a failed reconnect attempt.
func (a *clientApp) applyTokenRefresh(res tokenRefresh, now time.Time) bool {
	if res.err != nil {
		if sessionExpired(res.err) {
			a.returnToLogin(tr("reconnect.sessionexpired"))
			return false
		}
		a.reconnect.attempts++
		a.scheduleReconnect(now)
		return false
	}
	a.storeJoinTokens(res.chars)
	return true
}

// handleJoinReject reacts to a MsgJoinReject: while reconnecting, "name already online" means the server has not yet dropped the old connection, so the Join is retried on the same transport after backoff; anything else returns to character select with the server's reason.
func (a *clientApp) handleJoinReject(rej protocol.JoinReject, now time.Time) {
	r := &a.reconnect
	if r.active && rej.Code == protocol.JoinRejectNameOnline {
		if r.retryAt.IsZero() {
			if r.reconnectExpired(now) {
				a.returnToCharSelect(rejectReason(rej))
				return
			}
			r.retryAt = now.Add(reconnectBackoff(r.attempts))
			r.phase = reconnectPhaseNameOnline
			a.setReconnectStatus(now)
			return
		}
		if now.Before(r.retryAt) {
			a.setReconnectStatus(now)
			return
		}
		r.retryAt = time.Time{}
		r.attempts++
		r.attachedAt = now
		a.session.RetryJoin()
		return
	}
	a.returnToCharSelect(rejectReason(rej))
}

// rejectReason is the localized text of a join rejection (joinRejectText).
func rejectReason(rej protocol.JoinReject) string {
	return joinRejectText(rej)
}

// setConnLostBanner shows text in the HUD banner; it also pushes the current HUD model because no snapshot-driven HUD refresh runs while reconnecting.
func (a *clientApp) setConnLostBanner(text string) {
	a.connLostBanner = text
	if vm := a.hud.Get(); vm != nil && vm.bannerLine != text {
		cp := *vm
		cp.bannerLine = text
		a.hud.Set(&cp)
	}
}

// Reconnect phases shown on the overlay.
const (
	reconnectPhaseWait = iota
	reconnectPhaseDial
	reconnectPhaseRejoin
	reconnectPhaseRefresh
	reconnectPhaseNameOnline
)

// reconnectOverlayView is what the full-screen reconnect overlay shows.
type reconnectOverlayView struct {
	Active bool
	Detail string // current step with attempt number and countdown
	Lost   string // time since the connection dropped and how long the server keeps the character
}

// reconnectStatusText is the overlay's detail line for the current phase at now.
func (r *reconnectState) reconnectStatusText(now time.Time) string {
	countdown := func(at time.Time) int {
		return max(0, int((at.Sub(now)+time.Second-1)/time.Second))
	}
	switch r.phase {
	case reconnectPhaseDial:
		return tr("reconnect.dialing", r.attempts)
	case reconnectPhaseRejoin:
		return tr("reconnect.rejoining", r.attempts)
	case reconnectPhaseRefresh:
		return tr("reconnect.refresh")
	case reconnectPhaseNameOnline:
		return tr("reconnect.nameonline", countdown(r.retryAt), r.attempts+1)
	default:
		return tr("reconnect.wait", countdown(r.nextAt), r.attempts+1)
	}
}

// reconnectLostText is the overlay's line with the time since the drop and the remaining time the server holds the character.
func (r *reconnectState) reconnectLostText(now time.Time) string {
	since := max(0, now.Sub(r.lostAt))
	left := max(0, reconnectWindow-since)
	return tr("reconnect.lost", int(since/time.Minute), int(since%time.Minute/time.Second), int(left/time.Minute), int(left%time.Minute/time.Second))
}

// setReconnectStatus refreshes the overlay and the HUD banner for the current reconnect phase.
func (a *clientApp) setReconnectStatus(now time.Time) {
	r := &a.reconnect
	view := reconnectOverlayView{Active: true, Detail: r.reconnectStatusText(now), Lost: r.reconnectLostText(now)}
	if a.reconnectView != nil && a.reconnectView.GetUntracked() != view {
		a.reconnectView.Set(view)
	}
	a.setConnLostBanner(view.Detail)
}

// hideReconnectOverlay removes the overlay once the session is back or the client gave up.
func (a *clientApp) hideReconnectOverlay() {
	if a.reconnectView != nil && a.reconnectView.GetUntracked().Active {
		a.reconnectView.Set(reconnectOverlayView{})
	}
}

// reconnectOverlay is the full-screen layer shown while the client redials: it blocks the world view, shows the step, attempt and countdown, and offers a way back to character select.
func (a *clientApp) reconnectOverlay() core.Node {
	return core.Show{
		When: func() bool { return a.reconnectView.Get().Active },
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID: "reconnect-overlay",
				Style: core.Style{
					Position:       core.Absolute,
					Top:            core.Pt(0),
					Right:          core.Pt(0),
					Bottom:         core.Pt(0),
					Left:           core.Pt(0),
					Background:     aeScrim,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Background: aeCreamBg, BorderWidth: 1.2, BorderColor: aeGoldBorder, CornerRadius: 18, Padding: core.Symmetric(24, 32), Gap: 10, AlignItems: core.AlignCenter, MinWidth: core.Pt(360)},
						Children: []core.Node{
							core.Text{TestID: "reconnect-title", ContentFunc: func() string { return a.tr("reconnect.title") }, Style: core.Style{Color: aeNavy, FontSize: 20, FontWeight: core.FontWeightBold}},
							core.Text{TestID: "reconnect-detail", ContentFunc: func() string { return a.reconnectView.Get().Detail }, Style: core.Style{Color: aeNavy, FontSize: 14}},
							core.Text{TestID: "reconnect-lost", ContentFunc: func() string { return a.reconnectView.Get().Lost }, Style: core.Style{Color: aeTextSubOnCr, FontSize: 12}},
							core.View{Style: core.Style{Height: core.Pt(6)}},
							creamLinePillBtn("reconnect-cancel", a.tr("reconnect.cancel"), func() { a.returnToCharSelect(a.tr("reconnect.cancelled")) }),
						},
					},
				},
			}
		},
	}
}

// returnToCharSelect tears the session down and shows reason on the character select screen.
func (a *clientApp) returnToCharSelect(reason string) {
	a.closeAllModals()
	a.chatOpen.Set(false)
	a.disconnect()
	a.refreshSavedCharacters()
	a.lobbyCustomizeOpen.Set(false)
	a.lobbyCloseup.Set(false)
	a.lobbyCreating.Set(len(a.savedChars.Get().items) == 0)
	a.entryStage.Set(entryChars)
	a.inLobby.Set(true)
	a.lobbyError.Set(reason)
	a.playErrorCue(reason)
}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"local.disconnected":       "本地连接已断开，请重新进入世界。",
		"reconnect.title":          "与服务器的连接已断开",
		"reconnect.wait":           "%d 秒后进行第 %d 次重连",
		"reconnect.dialing":        "正在进行第 %d 次重连...",
		"reconnect.rejoining":      "已重新连接，正在重新进入世界（第 %d 次）...",
		"reconnect.refresh":        "登录凭证已过期，正在刷新...",
		"reconnect.nameonline":     "角色仍在服务器上，%d 秒后重试进入（第 %d 次）",
		"reconnect.lost":           "已断开 %d:%02d · 角色、队伍与进度将在服务器保留 %d:%02d",
		"reconnect.cancel":         "返回角色选择",
		"reconnect.cancelled":      "已停止重连",
		"reconnect.giveup":         "与服务器断开连接（%d 分钟内重连 %d 次均失败），请检查网络后重新登录",
		"reconnect.failed":         "重新连接失败：%s",
		"reconnect.sessionexpired": "与服务器断开连接，且登录已失效，请重新登录",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"local.disconnected":       "Local connection lost. Please enter the world again.",
		"reconnect.title":          "Connection to the server lost",
		"reconnect.wait":           "Reconnect attempt %[2]d in %[1]d s",
		"reconnect.dialing":        "Reconnect attempt %d...",
		"reconnect.rejoining":      "Reconnected, re-entering the world (attempt %d)...",
		"reconnect.refresh":        "Login token expired, refreshing...",
		"reconnect.nameonline":     "Your character is still on the server; retrying in %d s (attempt %d)",
		"reconnect.lost":           "Disconnected %d:%02d · the server keeps your character, party and progress for %d:%02d",
		"reconnect.cancel":         "Character select",
		"reconnect.cancelled":      "Reconnect stopped",
		"reconnect.giveup":         "Lost connection to the server (%[2]d attempts in %[1]d minutes failed). Check your network and log in again",
		"reconnect.failed":         "Reconnect failed: %s",
		"reconnect.sessionexpired": "Lost connection to the server and your login expired. Please log in again",
	})
}
