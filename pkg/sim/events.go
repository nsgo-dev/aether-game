package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

type worldEventRuntimeState struct {
	initialized    bool
	active         bool
	eventIdx       uint8
	x, y, z        float32
	radius         float32
	progress       uint16
	goal           uint16
	ticksLeft      int
	completed      bool
	cooldownTicks  int
	joinedPeers    map[netplay.PeerID]bool
	contribCDTicks map[netplay.PeerID]int
}

func (w *World) ensureWorldEventInitialized() {
	if w.worldEvent.initialized {
		return
	}
	w.worldEvent.initialized = true
	w.startWorldEvent(0)
}

func (w *World) startWorldEvent(idx uint8) {
	if int(idx) >= len(progression.WorldEventCatalog) {
		idx = 0
	}
	def := progression.WorldEventCatalog[idx]
	gy := world.GroundHeight(w.terrain, def.X, def.Z)
	w.worldEvent.initialized = true
	w.worldEvent.active = true
	w.worldEvent.eventIdx = idx
	w.worldEvent.x = def.X
	w.worldEvent.y = gy
	w.worldEvent.z = def.Z
	w.worldEvent.radius = def.Radius
	w.worldEvent.progress = 0
	w.worldEvent.goal = def.Goal
	w.worldEvent.ticksLeft = w.secToTicks(float64(def.DurationSec))
	w.worldEvent.completed = false
	w.worldEvent.cooldownTicks = 0
	w.worldEvent.joinedPeers = make(map[netplay.PeerID]bool)
	w.worldEvent.contribCDTicks = make(map[netplay.PeerID]int)
}

func (w *World) stepWorldEvents(peerIDs []netplay.PeerID) {
	w.ensureWorldEventInitialized()
	we := &w.worldEvent
	for pid, cd := range we.contribCDTicks {
		if cd > 0 {
			we.contribCDTicks[pid] = cd - 1
		}
	}
	if w.zone != protocol.ZoneHub {
		return
	}
	if !we.active {
		if we.cooldownTicks > 0 {
			we.cooldownTicks--
			return
		}
		nextIdx := (we.eventIdx + 1) % uint8(len(progression.WorldEventCatalog))
		w.startWorldEvent(nextIdx)
		return
	}
	// Mark nearby human players as participating in the active World Event.
	joinR := we.radius + 4.0
	joinRSq := joinR * joinR
	for _, p := range w.humanPlayers {
		dx, dz := p.x-we.x, p.z-we.z
		if dx*dx+dz*dz <= joinRSq {
			we.joinedPeers[p.peerID] = true
		}
	}
	if we.ticksLeft > 0 {
		we.ticksLeft--
	}
	if we.ticksLeft <= 0 {
		we.active = false
		we.cooldownTicks = w.secToTicks(8.0)
	}
}

func (w *World) advanceWorldEventProgress(p *playerState, delta uint16, actionLabel string) {
	w.ensureWorldEventInitialized()
	we := &w.worldEvent
	if !we.active || we.completed || delta == 0 {
		return
	}
	if p != nil && !p.isBot {
		we.joinedPeers[p.peerID] = true
	}
	we.progress += delta
	if we.progress > we.goal {
		we.progress = we.goal
	}
	def := progression.WorldEventCatalog[we.eventIdx]
	if p != nil {
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			ToX:        we.x,
			ToZ:        we.z,
			Value:      int32(we.progress),
			Label:      fmt.Sprintf("%s (%d/%d)", actionLabel, we.progress, we.goal),
		})
	}
	if we.progress >= we.goal {
		we.completed = true
		we.ticksLeft = w.secToTicks(12.0) // keep victory beacon briefly before cycling next event
		for pid := range we.joinedPeers {
			jp := w.players[pid]
			if jp == nil || jp.isBot || jp.profile == nil {
				continue
			}
			jp.profile.RecordWorldEventCompletion(we.eventIdx)
			w.persistProfile(jp)
			w.markProfileDirty(jp.peerID, fmt.Sprintf("世界事件【%s】圆满完成！可在活动中心领取宝箱", def.Name))
			w.emitEvent(protocol.CombatEvent{
				Kind:       protocol.EventAchievement,
				SourcePeer: uint32(jp.peerID),
				ToX:        jp.x,
				ToZ:        jp.z,
				Value:      int32(def.SeasonXP),
				Label:      "世界事件完成:" + def.Name,
			})
		}
	} else if p != nil {
		w.markProfileDirty(p.peerID, fmt.Sprintf("世界事件【%s】推进至 %d/%d", def.Name, we.progress, we.goal))
	}
}

func (w *World) onOverworldKillNearWorldEvent(p *playerState, mx, mz float32) {
	if p == nil || p.isBot || w.zone != protocol.ZoneHub {
		return
	}
	we := &w.worldEvent
	if !we.active || we.completed {
		return
	}
	mr := we.radius + 14.0
	pr := we.radius + 12.0
	mdx, mdz := mx-we.x, mz-we.z
	pdx, pdz := p.x-we.x, p.z-we.z
	if mdx*mdx+mdz*mdz <= mr*mr || pdx*pdx+pdz*pdz <= pr*pr {
		w.advanceWorldEventProgress(p, 1, "击退入侵者")
	}
}

func (w *World) fillWorldEventSnapshot(dst **protocol.WorldEventSnapshot) {
	if w.zone != protocol.ZoneHub {
		*dst = nil
		return
	}
	w.ensureWorldEventInitialized()
	we := &w.worldEvent
	if !we.active {
		*dst = nil
		return
	}
	rate := max(1, w.tickRate)
	sec := uint16((we.ticksLeft + rate - 1) / rate)
	if *dst == nil {
		*dst = &protocol.WorldEventSnapshot{}
	}
	**dst = protocol.WorldEventSnapshot{
		Active:      true,
		EventIdx:    we.eventIdx,
		X:           we.x,
		Y:           we.y,
		Z:           we.z,
		Radius:      we.radius,
		Progress:    we.progress,
		Goal:        we.goal,
		TimeLeftSec: sec,
		Completed:   we.completed,
	}
}

// handleEventAction processes Festival, World Event, and Season Pass commands sent via CmdEventAction.
func (w *World) handleEventAction(p *playerState, arg uint8) {
	if p == nil || p.isBot || p.profile == nil {
		return
	}
	p.profile.EnsureEventsInitialized()
	var notice string

	switch {
	case arg == protocol.EventActFestCheckIn:
		dayDef, err := p.profile.ClaimFestivalCheckIn(w.now())
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("节日第 %d 日签到成功：%s（+100 赛季经验）", dayDef.Day, dayDef.Label)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventAchievement,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(dayDef.Crystals),
			Label:      fmt.Sprintf("节日签到 Day %d", dayDef.Day),
		})

	case arg == protocol.EventActFestBless:
		if err := p.profile.MarkFestivalBlessed(w.now()); err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.applyNamedBuff(p, "event:festival-blessing", "festival-blessing")
		fDef := progression.FestivalCatalog[p.profile.Events.FestivalID]
		notice = fmt.Sprintf("获得【%s】10 分钟（+10%% 伤害/治疗/移速 · +4%% 暴击）", fDef.Blessing)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      10,
			Label:      fDef.Blessing,
		})

	case arg >= protocol.EventActFestQuestClaimBase && arg < protocol.EventActFestQuestClaimBase+4:
		qIdx := arg - protocol.EventActFestQuestClaimBase
		def, err := p.profile.ClaimFestivalQuest(w.now(), qIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("领取节日任务【%s】：+%d 徽章 · +%d 金 · +%d 赛季经验", def.Title, def.Tokens, def.RewardGold, def.SeasonXP)

	case arg >= protocol.EventActFestShopBase && arg < protocol.EventActFestShopBase+4:
		sIdx := arg - protocol.EventActFestShopBase
		def, err := p.profile.BuyFestivalShopItem(w.now(), sIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("节日商店兑换成功：【%s】（-%d 徽章）", def.Name, def.CostToken)

	case arg >= protocol.EventActSwitchFestivalBase && arg < protocol.EventActSwitchFestivalBase+3:
		fID := arg - protocol.EventActSwitchFestivalBase
		def, err := p.profile.SwitchFestivalTheme(w.now(), fID)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("【%s】正在进行中", def.Name)

	case arg >= protocol.EventActWETriggerBase && arg < protocol.EventActWETriggerBase+3:
		idx := arg - protocol.EventActWETriggerBase
		w.startWorldEvent(idx)
		def := progression.WorldEventCatalog[idx]
		notice = fmt.Sprintf("世界事件【%s】已在%s开启！", def.Name, def.Location)

	case arg == protocol.EventActWETeleport:
		if w.zone != protocol.ZoneHub {
			w.markProfileDirty(p.peerID, "请先返回主城大世界后再前往世界事件")
			return
		}
		w.ensureWorldEventInitialized()
		we := &w.worldEvent
		if !we.active {
			w.startWorldEvent(0)
		}
		def := progression.WorldEventCatalog[we.eventIdx]
		// Land safely on the near perimeter (7m toward Sanctuary Town) so hero faces the sky beacon!
		ang := math.Atan2(float64(-we.x), float64(-we.z))
		tx := we.x + float32(math.Sin(ang))*7.0
		tz := we.z + float32(math.Cos(ang))*7.0
		p.x = tx
		p.z = tz
		p.y = world.GroundHeight(w.terrain, tx, tz)
		p.vy = 0
		p.yaw = float32(math.Atan2(float64(we.x-tx), float64(we.z-tz)))
		we.joinedPeers[p.peerID] = true
		p.profile.MarkBiomeVisited(world.BiomeAt(tx, tz).ID)
		notice = fmt.Sprintf("已抵达世界事件【%s】（%s）！", def.Name, def.Location)

	case arg == protocol.EventActWEContribute:
		if w.zone != protocol.ZoneHub {
			w.markProfileDirty(p.peerID, "仅可在大世界参与世界事件")
			return
		}
		w.ensureWorldEventInitialized()
		we := &w.worldEvent
		if !we.active || we.completed {
			w.markProfileDirty(p.peerID, "当前世界事件已结束，请领取奖励或等待下一场事件")
			return
		}
		ir := we.radius + 4.0
		idx, idz := p.x-we.x, p.z-we.z
		if idx*idx+idz*idz > ir*ir {
			w.markProfileDirty(p.peerID, "请靠近世界事件光柱区域（或点击传送前往）再交互净化")
			return
		}
		if we.contribCDTicks[p.peerID] > 0 {
			return
		}
		we.contribCDTicks[p.peerID] = w.secToTicks(1.0)
		w.advanceWorldEventProgress(p, 1, "共鸣净化")
		return

	case arg == protocol.EventActWEClaimReward:
		def, err := p.profile.ClaimWorldEventReward()
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("开启世界事件【%s】宝箱：+%dG · +%d星辉 · +%d徽章 · +%d赛季经验",
			def.Name, def.RewardGold, def.RewardShards, def.RewardTokens, def.SeasonXP)

	case arg >= protocol.EventActSeasonPassClaimBase && arg < protocol.EventActSeasonPassClaimBase+progression.SeasonMaxLevel:
		tierIdx := arg - protocol.EventActSeasonPassClaimBase
		def, err := p.profile.ClaimSeasonPassTier(tierIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("领取赛季 Lv.%d 通行证奖励：%s", def.Level, def.Label)

	case arg == protocol.EventActSeasonPassClaimAll:
		cnt := p.profile.ClaimAllSeasonPassTiers()
		if cnt == 0 {
			w.markProfileDirty(p.peerID, "当前没有待领取的赛季通行证奖励")
			return
		}
		notice = fmt.Sprintf("一键领取 %d 阶赛季通行证奖励！", cnt)

	case arg >= protocol.EventActSeasonChallengeClaim0 && arg < protocol.EventActSeasonChallengeClaim0+4:
		cIdx := arg - protocol.EventActSeasonChallengeClaim0
		def, err := p.profile.ClaimSeasonChallenge(cIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("完成赛季挑战【%s】：+%d 赛季经验 · +%d 赛季积分 · +%dG",
			def.Title, def.SeasonXP, def.SeasonRating, def.RewardGold)

	default:
		return
	}

	w.persistProfile(p)
	w.markProfileDirty(p.peerID, notice)
}
