package main

import (
	"fmt"
	"time"
)

// serverNow is the server's UTC clock as this client knows it: the local clock shifted by the offset measured from the Welcome's protocol.ExtTagServerTime (client.Session.ServerNow). Every reset and expiry timer the client shows (weekly lockout reset, affix week, mail expiry, loot roll countdowns) counts against it, so a client whose own clock is wrong still shows the server's timers. Before a session exists it is the local clock in UTC.
func (a *clientApp) serverNow() time.Time {
	if a == nil || a.session == nil {
		return time.Now().UTC()
	}
	return a.session.ServerNow()
}

// tickServerClock publishes the server clock's current second (serverSec) so countdowns such as loot rolls and mail expiry redraw once a second.
func (a *clientApp) tickServerClock() {
	if a.serverSec != nil {
		a.serverSec.Set(a.serverNow().Unix())
	}
}

// serverTick is the server clock at its last whole second. Reading it inside a ContentFunc subscribes that view to the once-a-second serverSec tick, so reset and expiry countdowns redraw every second instead of only when some other signal changes. Before the first tick it falls back to serverNow.
func (a *clientApp) serverTick() time.Time {
	if a == nil || a.serverSec == nil {
		return a.serverNow()
	}
	if sec := a.serverSec.Get(); sec > 0 {
		return time.Unix(sec, 0).UTC()
	}
	return a.serverNow()
}

// formatTimeLeft words the time left until deadline on the server clock now: "N 天 H 小时", "H 小时 M 分", "M 分" or "不足 1 分"; "已到期" once deadline passed.
func formatTimeLeft(deadline, now time.Time) string {
	left := deadline.Sub(now)
	switch {
	case left <= 0:
		return "已到期"
	case left >= 24*time.Hour:
		return fmt.Sprintf("%d 天 %d 小时", int(left/(24*time.Hour)), int(left%(24*time.Hour)/time.Hour))
	case left >= time.Hour:
		return fmt.Sprintf("%d 小时 %d 分", int(left/time.Hour), int(left%time.Hour/time.Minute))
	case left >= time.Minute:
		return fmt.Sprintf("%d 分", int(left/time.Minute))
	default:
		return "不足 1 分"
	}
}
