package sim

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

// Reset systems counted by CycleResets. Each one resets on its own boundary of the World's server clock: the UTC day, the ISO week (weekly quests and the leaderboard claim), the weekly lockout reset (data.LockoutResetWeekday at data.LockoutResetHourUTC, which also rotates the dungeon affixes), the opening of a festival window (data/events.yaml) and the start of a PvP season (data.PvPSeasonID).
const (
	ResetDaily   = "daily"
	ResetWeekly  = "weekly"
	ResetLockout = "lockout"
	ResetEvent   = "event"
	ResetSeason  = "season"
	ResetAffix   = "affix"
)

// SetClock injects the server clock every reset of this World reads: daily and weekly cycles, lockouts, festival windows, PvP seasons, the affix rotation, mail expiry, and the shared LiveOpsHub and SocialHub (sanctions, guild bank days, vendor restocks, friend gifts). Profiles seated in the World read it too (progression.Profile.SetClock). nil restores the wall clock. The clock is always read in UTC.
func (w *World) SetClock(now func() time.Time) {
	w.SetRoomClock(now)
	hub := w.ensureOpsHub()
	hub.SetClock(now)
	hub.Social().SetClock(now)
}

// SetRoomClock injects the server clock into this World's own resets and seated profiles only, leaving the LiveOpsHub and SocialHub untouched. A server whose hubs are shared by many concurrently running Worlds sets the hub clocks once at startup and calls this per room, so a new room never writes the hub clock while other rooms read it.
func (w *World) SetRoomClock(now func() time.Time) {
	w.rewards.clock = now
	for _, p := range w.players {
		if p != nil && p.profile != nil {
			p.profile.SetClock(w.clockFunc())
		}
	}
}

// now is the World's server clock in UTC.
func (w *World) now() time.Time {
	if w.rewards.clock != nil {
		return w.rewards.clock().UTC()
	}
	return time.Now().UTC()
}

// clockFunc is the clock handed to profiles and background mail deliveries: the World's injected clock, or nil for the wall clock.
func (w *World) clockFunc() func() time.Time {
	return w.rewards.clock
}

// ServerNow is the World's server clock in UTC, the time the server announces to clients in the Welcome (protocol.ExtTagServerTime).
func (w *World) ServerNow() time.Time { return w.now() }

// CycleResets returns how many times each reset system (Reset* constants) fired in this World since it started: per online character for the profile cycles, once per rotation for the affixes. Tests use it to check every boundary resets exactly once.
func (w *World) CycleResets() map[string]int {
	out := make(map[string]int, len(w.cycleResets))
	for k, v := range w.cycleResets {
		out[k] = v
	}
	return out
}

func (w *World) countReset(system string) {
	if w.cycleResets == nil {
		w.cycleResets = make(map[string]int)
	}
	w.cycleResets[system]++
}

// stepCycleRollover runs every reset on the server clock for online players, so a session that stays online across a boundary is reset without relogging: daily and weekly quest cycles (with friend gifts and the daily bonus), weekly raid/dungeon lockouts and vaults, the weekly leaderboard claim, festival windows, PvP seasons and the affix rotation, then expires old mail. Each Ensure* step only moves forward, so repeated checks inside one cycle never reset again.
func (w *World) stepCycleRollover() {
	now := w.now()
	if week := data.AffixWeekIndex(now); week != w.affixWeek {
		if w.affixWeekSet {
			w.countReset(ResetAffix)
			for _, p := range w.humanPlayers {
				w.markProfileNotice(p.peerID, "每周重置：史诗秘境词缀已轮换")
			}
		}
		w.affixWeek, w.affixWeekSet = week, true
	}
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p.profile == nil {
			continue
		}
		prof := p.profile
		daily, weekly := prof.EnsureQuestCycles(now)
		instance := prof.EnsureInstanceCycle(now)
		rank := prof.EnsureRealmWeeklyCycle(now)
		season := prof.EnsurePvPSeason(now)
		prevWindow := prof.Events.FestivalWindow
		prof.SyncFestivalWindow(now)
		event := prevWindow != "" && prof.Events.FestivalWindow != prevWindow
		for system, fired := range map[string]bool{ResetDaily: daily, ResetWeekly: weekly || rank, ResetLockout: instance, ResetEvent: event, ResetSeason: season} {
			if fired {
				w.countReset(system)
			}
		}
		expired := w.expireMail(p)
		if !daily && !weekly && !instance && !rank && !season && !event && expired == 0 {
			continue
		}
		w.persistProfile(p)
		var notice string
		switch {
		case season:
			notice = fmt.Sprintf("新的竞技赛季开始：竞技场评分已重置为 %d", progression.ArenaStartRating)
		case event:
			notice = "新的节日活动已开启：签到与节日任务已刷新"
		case weekly || instance || rank:
			notice = "新的一周：周常任务、团本锁定、周宝库与排行榜奖励已重置"
		case daily:
			notice = "新的一天：每日任务与每日奖励已刷新"
		default:
			notice = fmt.Sprintf("%d 封邮件已过期：玩家来信已退回寄件人", expired)
		}
		w.markProfileDirty(p.peerID, notice)
	}
}

// expireMail removes p's letters older than progression.MailExpiry and returns each unclaimed player letter to its sender wherever that character is (live, another room, or offline); system letters and letters that were already returned once are deleted. A sender who no longer exists forfeits the attachments. It returns how many letters expired.
func (w *World) expireMail(p *playerState) int {
	expired := p.profile.SweepExpiredMail()
	for _, e := range expired {
		if e.Recipient == "" {
			continue
		}
		ret, owner := e.Return, e.Recipient
		lost := w.lostReturnAlert(owner, ret)
		onOffline := func(err error) {
			if err != nil {
				lost(err)
			}
		}
		if err := w.deliverMailWith(owner, ret, mailDelivery{sender: p, force: true, onOffline: onOffline}); err != nil {
			lost(err)
		}
	}
	return len(expired)
}
