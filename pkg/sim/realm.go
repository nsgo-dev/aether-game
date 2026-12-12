package sim

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

func (w *World) buildRealmSystemView(p *playerState) *protocol.RealmSystemView {
	if p == nil || p.profile == nil {
		return nil
	}
	prof := p.profile
	prof.EnsureRealmInitialized()
	prof.EnsurePvPSeason(w.now())
	power := prof.CombatPowerScore()
	prosp := prof.HomesteadProsperity()
	// SelfRanks are the character's real places on the server leaderboards (level, PvP rating, achievements, best Mythic Ascent keystone), computed from stored profiles; 0 = not ranked yet.
	_, ranks := w.social().Leaderboards(prof.Name)
	var selfRanks [4]uint8
	for i, r := range ranks {
		if r > 0 {
			selfRanks[i] = uint8(min(r, 255))
		}
	}

	return &protocol.RealmSystemView{
		ArenaRating:        prof.Realm.ArenaRating,
		ArenaWins:          prof.Realm.ArenaWins,
		ArenaLosses:        prof.Realm.ArenaLosses,
		ArenaStreak:        prof.Realm.ArenaStreak,
		BGWins:             prof.Realm.BGWins,
		DuelWins:           prof.Realm.DuelWins,
		PvPRank:            progression.PvPRankForRating(prof.Realm.ArenaRating, prof.Realm.BGWins),
		HonorBoughtMask:    prof.Realm.HonorBoughtMask,
		LastPvPSummary:     prof.Realm.LastPvPSummary,
		FactionRep:         prof.Realm.FactionRep,
		FactionClaimedMask: prof.Realm.FactionClaimedMask,
		HomeLevel:          prof.Realm.HomeLevel,
		HomeProsperity:     prosp,
		HomeFurniture:      prof.Realm.HomeFurniture,
		HomeHarvestCount:   prof.Realm.HomeHarvestCount,
		WeeklyRankClaimed:  prof.Realm.WeeklyRankClaimed,
		SelfRanks:          selfRanks,
		PowerScore:         power,
		CodexUnlockedMask:  prof.Realm.CodexUnlockedMask,
		CodexClaimedMask:   prof.Realm.CodexClaimedMask,
		CodexKills:         prof.Realm.CodexKills,
	}
}

func (w *World) handleRealmAction(p *playerState, arg uint8) {
	if p == nil || p.isBot || p.profile == nil {
		return
	}
	prof := p.profile
	prof.EnsureRealmInitialized()
	var notice string

	switch {
	case arg <= protocol.RealmActDuelDecline || arg == protocol.RealmActArena2v2Queue:
		// Arena / Battleground queues, practice matches and duels are real fights (pvp.go).
		if other := w.duelCounterpart(p, arg); other != "" && w.social().Blocked(p.name, other) {
			w.markProfileDirty(p.peerID, protocol.Noticef("无法与 %s 切磋：对方拒绝与你互动", other))
			return
		}
		w.handlePvPAction(p, arg)
		return

	case arg >= protocol.RealmActHonorBuyBase && arg < protocol.RealmActHonorBuyBase+4:
		idx := int(arg - protocol.RealmActHonorBuyBase)
		item, err := prof.BuyHonorReward(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("荣誉军需兑换成功：【%s】", item.Name)

	case arg >= protocol.RealmActFactionDonateBase && arg < protocol.RealmActFactionDonateBase+4:
		fIdx := int(arg - protocol.RealmActFactionDonateBase)
		fac, rep, err := prof.CompleteFactionCommission(fIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.applyProfileStats(p, false)
		notice = fmt.Sprintf("【%s】委派完成！声望 +250（当前 %d · %s）", fac.Name, rep, progression.FactionStandingLabel(rep))

	case arg >= protocol.RealmActFactionClaimBase && arg < protocol.RealmActFactionClaimBase+12:
		off := int(arg - protocol.RealmActFactionClaimBase)
		fIdx, tierIdx := off/3, off%3
		msg, err := prof.ClaimFactionTierReward(fIdx, tierIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = msg

	case arg >= protocol.RealmActHomeBuildBase && arg < protocol.RealmActHomeBuildBase+6:
		idx := int(arg - protocol.RealmActHomeBuildBase)
		fac, lv, err := prof.BuildOrUpgradeFacility(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("星穹庄园【%s】升至 Lv.%d（繁荣度 %d）", fac.Name, lv, prof.HomesteadProsperity())

	case arg == protocol.RealmActHomeUpgrade:
		lv, err := prof.UpgradeHomesteadLevel()
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("星穹庄园晋升至 Lv.%d！产出与休憩收益全面提升", lv)

	case arg == protocol.RealmActHomeHarvest:
		gold, shards, essence := prof.HarvestHomestead()
		if gold == 0 && shards == 0 && essence == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("今日庄园收获次数已达上限（%d/%d）", progression.MaxDailyHomesteadHarvests, progression.MaxDailyHomesteadHarvests))
			return
		}
		notice = fmt.Sprintf("星穹庄园收获：+%d 金币、+%d 以太碎片", gold, shards)
		if essence > 0 {
			notice += fmt.Sprintf("、+%d 星光精华", essence)
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      int32(gold),
			Label:      fmt.Sprintf("庄园收获 +%dG", gold),
		})

	case arg == protocol.RealmActHomeRestBuff:
		w.applyNamedBuff(p, "realm:homestead-rested", "homestead-rested")
		w.applyProfileStats(p, false)
		notice = "已激活【庄园休憩赐福】15 分钟（+12% 伤害/治疗 · +10% 移速 · +5% 暴击）"
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Value:      12,
			Label:      "庄园休憩赐福",
		})

	case arg == protocol.RealmActLeaderboardClaim:
		rv := w.buildRealmSystemView(p)
		best := uint8(0)
		for _, r := range rv.SelfRanks {
			if r > 0 && (best == 0 || r < best) {
				best = r
			}
		}
		if best == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("尚未进入任何全服排行榜，排行榜每分钟根据全服角色存档刷新"))
			return
		}
		crystals, gold, err := prof.ClaimWeeklyLeaderboardReward(best)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("领取全服排行周奖（最佳 #%d）：+%d 星辉结晶、+%d 金币", best, crystals, gold)

	case arg >= protocol.RealmActCodexStudyBase && arg < protocol.RealmActCodexStudyBase+8:
		idx := int(arg - protocol.RealmActCodexStudyBase)
		entry, err := prof.StudyCodexEntry(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("图鉴研习【%s】完成！奖励 +%d 星辉结晶", entry.Name, entry.RewardCry)

	default:
		return
	}

	prof.EvaluateAchievements()
	w.persistProfile(p)
	w.markProfileDirty(p.peerID, notice)
}

func (w *World) handleRealmChatCommand(p *playerState, text, lower string) (protocol.ChatMessage, bool) {
	if p == nil || p.profile == nil {
		return protocol.ChatMessage{}, false
	}
	switch {
	case lower == "/duel" || strings.HasPrefix(lower, "/duel "):
		// Replies to realm commands only concern the asker; the duel target hears about a challenge through its own notice.
		name := strings.TrimSpace(text[len("/duel"):])
		other := name
		if other == "" {
			if from := w.players[p.soc.duelFrom]; from != nil {
				other = from.name
			}
		}
		if other != "" && w.social().Blocked(p.name, other) {
			return privateReplyFrom(p, "荣耀殿堂", "无法与 "+other+" 切磋："+errBlocked.Error()), true
		}
		return privateReplyFrom(p, "荣耀殿堂", w.challengeDuelByName(p, name)), true
	case lower == "/pvp":
		rv := w.buildRealmSystemView(p)
		rankName := progression.PvPRankNames[min(int(rv.PvPRank), len(progression.PvPRankNames)-1)]
		return privateReplyFrom(p, "荣耀殿堂", fmt.Sprintf("PvP 军阶：%s | 竞技场 %d 分 (%d胜/%d负) | 战场 %d 胜 | 切磋 %d 胜 | 荣誉 %d", rankName, rv.ArenaRating, rv.ArenaWins, rv.ArenaLosses, rv.BGWins, rv.DuelWins, p.profile.Economy.Honor)), true
	case lower == "/rep":
		parts := make([]string, 4)
		for i, f := range progression.FactionCatalog {
			rep := p.profile.Realm.FactionRep[i]
			parts[i] = fmt.Sprintf("%s %d(%s)", f.Name, rep, progression.FactionStandingLabel(rep))
		}
		return privateReplyFrom(p, "阵营声望", strings.Join(parts, " · ")), true
	case lower == "/home":
		gold, shards, essence := p.profile.HarvestHomestead()
		w.applyNamedBuff(p, "realm:homestead-rested", "homestead-rested")
		w.persistProfile(p)
		msg := fmt.Sprintf("返回星穹庄园 Lv.%d 休憩并收获 +%dG / +%d 碎片 / +%d 精华，已激活休憩赐福！", p.profile.Realm.HomeLevel, gold, shards, essence)
		if gold == 0 && shards == 0 && essence == 0 {
			msg = fmt.Sprintf("返回星穹庄园 Lv.%d 休憩，已激活休憩赐福（今日庄园收获次数已达上限 %d/%d）", p.profile.Realm.HomeLevel, progression.MaxDailyHomesteadHarvests, progression.MaxDailyHomesteadHarvests)
		}
		w.markProfileDirty(p.peerID, msg)
		return privateReplyFrom(p, "星穹庄园", msg), true
	}
	return protocol.ChatMessage{}, false
}

// onRealmWildMobKill records Bestiary Codex kills & awards regional Faction Reputation.
func (w *World) onRealmWildMobKill(p *playerState, kind uint8, x, z float32) {
	if p == nil || p.isBot || p.profile == nil {
		return
	}
	codexIdx := 0
	factionIdx := 0
	switch kind {
	case 4:
		if z < 0 {
			codexIdx = 4 // Dragonfrost World Boss
			factionIdx = 1
		} else {
			codexIdx = 3 // Amber Canyon Elite
			factionIdx = 2
		}
	case 3:
		codexIdx = 2
		factionIdx = 1
	case 2:
		codexIdx = 1
		factionIdx = 3
	default:
		codexIdx = 0
		if z < -20 {
			factionIdx = 1
		} else if x > 25 {
			factionIdx = 2
		} else if x < -25 {
			factionIdx = 3
		}
	}
	p.profile.RecordCodexKill(codexIdx)
	p.profile.AddFactionRep(factionIdx, 25)
}

// onRealmBossClear records dungeon boss Codex entries (5..7) and awards Faction Reputation.
func (w *World) onRealmBossClear(p *playerState, encounterIdx uint8) {
	if p == nil || p.isBot || p.profile == nil {
		return
	}
	codexIdx := 5 + int(encounterIdx%3)
	p.profile.RecordCodexKill(codexIdx)
	p.profile.AddFactionRep(0, 80)
	p.profile.AddFactionRep(1, 120)
}

// duelCounterpart returns the name of the other player a duel action (challenge a candidate, or accept the pending challenge) involves, or "" for other realm actions.
func (w *World) duelCounterpart(p *playerState, arg uint8) string {
	switch {
	case arg >= protocol.RealmActDuelBase && arg < protocol.RealmActDuelBase+protocol.MaxDuelCandidates:
		if cands := w.duelCandidates(p); int(arg-protocol.RealmActDuelBase) < len(cands) {
			return cands[arg-protocol.RealmActDuelBase].name
		}
	case arg == protocol.RealmActDuelAccept:
		if from := w.players[p.soc.duelFrom]; from != nil {
			return from.name
		}
	}
	return ""
}
