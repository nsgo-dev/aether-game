package main

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

const (
	reconnectMaxAttempts = 8
	reconnectBaseDelay   = time.Second
	reconnectMaxDelay    = 30 * time.Second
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
	attempts   int       // attempts since the last session that reached its first snapshot
	nextAt     time.Time // earliest time for the next redial
	retryAt    time.Time // pending same-connection RetryJoin after a "name already online" reject
	attachedAt time.Time // when the current reconnect session was attached or last re-sent its Join
	dial       chan dialResult
}

// reset abandons any in-flight dial and forgets the remote target.
func (r *reconnectState) reset() {
	r.abandonDial()
	*r = reconnectState{}
}

// finish marks recovery complete after the first snapshot arrived on the new session.
func (r *reconnectState) finish() {
	r.abandonDial()
	r.active = false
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
		_ = a.session.Close()
		a.session = nil
	}
	a.hasSnap = false
	a.reconnect.active = true
	a.reconnect.retryAt = time.Time{}
	a.scheduleReconnect(now)
}

// scheduleReconnect plans the next redial with backoff, or gives up after reconnectMaxAttempts failures.
func (a *clientApp) scheduleReconnect(now time.Time) {
	r := &a.reconnect
	if r.attempts >= reconnectMaxAttempts {
		a.returnToCharSelect(fmt.Sprintf("与服务器断开连接（重连 %d 次失败），请检查网络后重新登录", reconnectMaxAttempts))
		return
	}
	delay := reconnectBackoff(r.attempts)
	r.nextAt = now.Add(delay)
	a.setConnLostBanner(fmt.Sprintf("与服务器断开连接，%d 秒后进行第 %d/%d 次重连...", int(delay/time.Second), r.attempts+1, reconnectMaxAttempts))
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
			a.setConnLostBanner(fmt.Sprintf("已重新连接，正在重新进入世界（第 %d/%d 次）...", r.attempts, reconnectMaxAttempts))
		default:
		}
		return
	}
	if now.Before(r.nextAt) {
		return
	}
	r.attempts++
	a.setConnLostBanner(fmt.Sprintf("正在进行第 %d/%d 次重连...", r.attempts, reconnectMaxAttempts))
	ch := make(chan dialResult, 1)
	r.dial = ch
	url := r.url
	go func() {
		tr, err := dialWebSocket(url)
		ch <- dialResult{tr: tr, err: err}
	}()
}

// handleJoinReject reacts to a MsgJoinReject: while reconnecting, "name already online" means the server has not yet dropped the old connection, so the Join is retried on the same transport after backoff; anything else returns to character select with the server's reason.
func (a *clientApp) handleJoinReject(rej protocol.JoinReject, now time.Time) {
	r := &a.reconnect
	if r.active && rej.Code == protocol.JoinRejectNameOnline {
		if r.retryAt.IsZero() {
			if r.attempts >= reconnectMaxAttempts {
				a.returnToCharSelect(rejectReason(rej))
				return
			}
			delay := reconnectBackoff(r.attempts)
			r.retryAt = now.Add(delay)
			a.setConnLostBanner(fmt.Sprintf("角色仍在服务器上，%d 秒后重试进入（第 %d/%d 次）...", int(delay/time.Second), r.attempts+1, reconnectMaxAttempts))
			return
		}
		if now.Before(r.retryAt) {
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

func rejectReason(rej protocol.JoinReject) string {
	if rej.Reason != "" {
		return rej.Reason
	}
	return "登录被拒绝"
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
}
