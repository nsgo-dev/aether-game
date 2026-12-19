package sim

import (
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const (
	PetEntityBase    uint32 = 50000
	MaxActiveSummons        = 2
)

type activeSummonState struct {
	entityID       uint32
	defIdx         uint8
	modelID        uint8
	name           string
	x, y, z        float32
	yaw            float32
	hp, maxHP      int32
	ticksLeft      int
	actionTicks    int
	attackingTicks int
}

type petDuelState struct {
	wildIdx   uint8
	wildName  string
	wildElem  string
	wildLevel uint8
	myHP      int
	myMaxHP   int
	myAtk     int
	myElem    string
	myFocused bool // Move 0 (迅捷爪击) primes next Move 1 (元素吐息) for 1.75x damage
	wildHP    int
	wildMaxHP int
	wildAtk   int
	turn      uint8
	outcome   uint8 // 0=Ongoing, 1=Victory, 2=Defeat
	lastLog   string
}

type petRuntimeState struct {
	bpX, bpY, bpZ          float32
	bpYaw                  float32
	bpInit                 bool
	beastX, beastY, beastZ float32
	beastYaw               float32
	beastInit              bool
	beastHP                int32
	beastMaxHP             int32
	beastAtkTicks          int
	beastSpecCDTicks       int
	beastOrder             uint8 // 0=auto, 1=force attack, 2=force follow
	beastTargetID          uint32
	beastAttackingTicks    int
	summonCDTicks          [4]int
	summons                []activeSummonState
	nextSummonSeq          uint32
	duel                   *petDuelState
}

func (w *World) scaledBeastStats(p *playerState, def progression.HunterBeastDef) (maxHP, dmg int32) {
	lv := 1
	pow := 0.0
	if p != nil && p.profile != nil {
		lv = max(1, p.profile.Level)
		pow = p.profile.StatBonuses().PowerBonus
	}
	maxHP = def.MaxHP + int32((lv-1)*25)
	dmg = def.AttackDmg + int32(math.Round(pow*0.40))
	return maxHP, dmg
}

func (w *World) scaledSummonPower(p *playerState, def progression.CombatSummonDef) int32 {
	val := float64(def.PowerValue)
	if p != nil && p.profile != nil {
		val += p.profile.StatBonuses().PowerBonus * 0.35
		// Engineering synergy: Lv.5+ Engineering boosts Arcane Turret firepower by +25%!
		if def.Idx == 1 && p.profile.Professions.Initialized && p.profile.Professions.Levels[data.ProfEngineering] >= 5 {
			val *= 1.25
		}
	}
	return max(int32(1), int32(math.Round(val)))
}

func summonElementFor(defIdx uint8) uint8 {
	switch defIdx {
	case 0: // 星穹水元素 -> Frost
		return protocol.ElementFrost
	case 1: // 奥术机枪炮台 -> Storm
		return protocol.ElementStorm
	case 3: // 暗影女武神 -> Ember/Astral burst
		return protocol.ElementEmber
	default:
		return protocol.ElementNone
	}
}

// absorbHunterBeastDamage lets an active, alive Hunter Beast in Assist/Defensive
// stance intercept a share of incoming enemy damage to protect its owner.
func (w *World) absorbHunterBeastDamage(p *playerState, incomingDmg float64, fromX, fromZ float32) float64 {
	if p == nil || p.isBot || p.profile == nil || incomingDmg < 1 {
		return incomingDmg
	}
	beastID := p.profile.Pets.ActiveBeast
	if beastID < 1 || int(beastID) > len(progression.HunterBeastCatalog) || !p.pets.beastInit || p.pets.beastHP <= 0 {
		return incomingDmg
	}
	if p.profile.Pets.BeastStance == protocol.BeastStancePassive && p.pets.beastOrder != 1 {
		return incomingDmg
	}
	def := progression.HunterBeastCatalog[beastID-1]
	share := 0.15
	if def.TauntsBoss {
		share = 0.35
	}
	intercept := math.Max(1, math.Round(incomingDmg*share))
	soaked := min(int32(intercept), p.pets.beastHP)
	if soaked <= 0 {
		return incomingDmg
	}
	p.pets.beastHP -= soaked
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventAbsorb,
		SourcePeer: uint32(p.peerID),
		TargetID:   uint32(p.peerID),
		FromX:      fromX,
		FromZ:      fromZ,
		ToX:        p.pets.beastX,
		ToZ:        p.pets.beastZ,
		Value:      soaked,
		Label:      def.Name + "护主",
	})
	if p.pets.beastHP <= 0 {
		p.pets.beastHP = 0
		w.markProfileDirty(p.peerID, protocol.Noticef("战兽「%s」已力竭倒下，点击【治疗战兽】可立即复苏！", def.Name))
	} else {
		w.markProfileDirty(p.peerID, "")
	}
	return math.Max(0, incomingDmg-float64(soaked))
}

func (w *World) handlePetAction(p *playerState, arg uint8) {
	if p == nil || p.profile == nil || p.isBot {
		return
	}
	p.profile.EnsurePetsInitialized()
	var notice string

	switch {
	case arg <= 6: // PetActSummonBattleBase (0=dismiss, 1..6=summon battle pet)
		msg, err := p.profile.SetActiveBattlePet(arg)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		if arg > 0 {
			p.pets.bpX = p.x - 1.6
			p.pets.bpY = p.y
			p.pets.bpZ = p.z + 0.8
			p.pets.bpInit = true
		} else {
			p.pets.bpInit = false
		}
		w.applyProfileStats(p, false)
		notice = msg

	case arg > protocol.PetActUnlockBattleBase && arg <= protocol.PetActUnlockBattleBase+6:
		id := arg - protocol.PetActUnlockBattleBase
		def, err := p.profile.UnlockBattlePet(id)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		p.pets.bpX = p.x - 1.6
		p.pets.bpY = p.y
		p.pets.bpZ = p.z + 0.8
		p.pets.bpInit = true
		w.applyProfileStats(p, false)
		notice = fmt.Sprintf("领养并召唤战斗宠物：%s！", def.Name)

	case arg > protocol.PetActFeedBattleBase && arg <= protocol.PetActFeedBattleBase+6:
		id := arg - protocol.PetActFeedBattleBase
		lv, leveled, err := p.profile.FeedBattlePet(id)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.applyProfileStats(p, false)
		name := progression.BattlePetCatalog[id-1].Name
		if leveled {
			notice = fmt.Sprintf("喂食 %s：升至 Lv.%d（光环属性已提升！）", name, lv)
		} else {
			notice = fmt.Sprintf("喂食 %s：+%d 宠物经验（Lv.%d）", name, progression.PetFeedXPGrant, lv)
		}

	case arg > protocol.PetActFeedTreatBase && arg <= protocol.PetActFeedTreatBase+6:
		id := arg - protocol.PetActFeedTreatBase
		foodID, lv, leveled, err := p.profile.FeedBattlePetWithCookedFood(id)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		w.applyProfileStats(p, false)
		name := progression.BattlePetCatalog[id-1].Name
		foodName := w.itemDisplayName(foodID)
		if leveled {
			notice = fmt.Sprintf("美食加餐！喂食 %s 享用 %s：升至 Lv.%d（+%d 经验）", name, foodName, lv, progression.PetTreatXPGrant)
		} else {
			notice = fmt.Sprintf("美食加餐！喂食 %s 享用 %s：+%d 宠物经验", name, foodName, progression.PetTreatXPGrant)
		}

	case arg >= protocol.PetActDuelStartBase && arg < protocol.PetActDuelStartBase+uint8(len(progression.WildPetDuelCatalog)):
		wildIdx := arg - protocol.PetActDuelStartBase
		petID := p.profile.Pets.ActiveBattlePet
		if petID < 1 || int(petID) > len(progression.BattlePetCatalog) {
			petID = 1
			_, _ = p.profile.SetActiveBattlePet(1)
		}
		myDef := progression.BattlePetCatalog[petID-1]
		myLv := max(uint8(1), p.profile.Pets.BattleLevels[petID-1])
		myMaxHP, myAtk := progression.BattlePetDuelStats(myDef, myLv)
		wDef := progression.WildPetDuelCatalog[wildIdx]
		advHint := ""
		if progression.PetElementMultiplier(myDef.Element, wDef.Element) > 1.0 {
			advHint = "（元素克制 +25%！）"
		}
		p.pets.duel = &petDuelState{
			wildIdx:   wildIdx,
			wildName:  wDef.Name,
			wildElem:  wDef.Element,
			wildLevel: wDef.Level,
			myHP:      myMaxHP,
			myMaxHP:   myMaxHP,
			myAtk:     myAtk,
			myElem:    myDef.Element,
			wildHP:    int(wDef.MaxHP),
			wildMaxHP: int(wDef.MaxHP),
			wildAtk:   int(wDef.Attack),
			turn:      1,
			outcome:   0,
			lastLog:   fmt.Sprintf("遭遇野生 %s (Lv.%d · %s)%s 请选择行动。", wDef.Name, wDef.Level, wDef.Element, advHint),
		}
		notice = fmt.Sprintf("宠物对战开始：%s vs %s", myDef.Name, wDef.Name)

	case arg >= protocol.PetActDuelMoveBase && arg < protocol.PetActDuelMoveBase+3:
		move := arg - protocol.PetActDuelMoveBase
		w.stepPetDuelTurn(p, move)
		return

	case arg == protocol.PetActDuelFlee:
		p.pets.duel = nil
		notice = "已脱离宠物对战"

	case arg >= protocol.PetActSummonBeastBase && arg <= protocol.PetActSummonBeastBase+4:
		id := arg - protocol.PetActSummonBeastBase
		msg, err := p.profile.SetActiveHunterBeast(id)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		if id > 0 {
			def := progression.HunterBeastCatalog[id-1]
			scaledHP, _ := w.scaledBeastStats(p, def)
			p.pets.beastX = p.x + 1.5
			p.pets.beastY = p.y
			p.pets.beastZ = p.z + 1.1
			p.pets.beastYaw = p.yaw
			p.pets.beastMaxHP = scaledHP
			p.pets.beastHP = scaledHP
			p.pets.beastOrder = 0
			p.pets.beastInit = true
		} else {
			p.pets.beastInit = false
			p.pets.beastHP = 0
			p.pets.beastMaxHP = 0
		}
		notice = msg

	case arg > protocol.PetActTameBeastBase && arg <= protocol.PetActTameBeastBase+4:
		id := arg - protocol.PetActTameBeastBase
		def, err := p.profile.TameHunterBeast(id)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		scaledHP, _ := w.scaledBeastStats(p, def)
		p.pets.beastX = p.x + 1.5
		p.pets.beastY = p.y
		p.pets.beastZ = p.z + 1.1
		p.pets.beastYaw = p.yaw
		p.pets.beastMaxHP = scaledHP
		p.pets.beastHP = scaledHP
		p.pets.beastOrder = 0
		p.pets.beastInit = true
		notice = fmt.Sprintf("成功驯服猎人战兽：%s（%s）！", def.Name, def.Family)

	case arg >= protocol.PetActBeastStanceBase && arg < protocol.PetActBeastStanceBase+3:
		notice = p.profile.SetBeastStance(arg - protocol.PetActBeastStanceBase)

	case arg == protocol.PetActBeastCmdAttack:
		if p.profile.Pets.ActiveBeast == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("请先召唤猎人战兽"))
			return
		}
		p.pets.beastOrder = 1
		p.pets.beastTargetID = p.targetID
		notice = "战兽指令：全力进攻当前目标！"

	case arg == protocol.PetActBeastCmdFollow:
		if p.profile.Pets.ActiveBeast == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("请先召唤猎人战兽"))
			return
		}
		p.pets.beastOrder = 2
		p.pets.beastTargetID = 0
		notice = "战兽指令：立即返回主人身边"

	case arg == protocol.PetActBeastCmdSpecial:
		w.triggerHunterBeastSpecial(p)
		return

	case arg == protocol.PetActBeastMend:
		if p.profile.Pets.ActiveBeast == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("请先召唤猎人战兽"))
			return
		}
		def := progression.HunterBeastCatalog[p.profile.Pets.ActiveBeast-1]
		scaledHP, _ := w.scaledBeastStats(p, def)
		p.pets.beastMaxHP = scaledHP
		wasDown := p.pets.beastHP <= 0
		var heal int32
		if wasDown {
			heal = max(int32(100), scaledHP*60/100)
			p.pets.beastHP = min(scaledHP, heal)
		} else {
			heal = max(int32(80), scaledHP*45/100)
			p.pets.beastHP = min(scaledHP, p.pets.beastHP+heal)
		}
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventHeal,
			SourcePeer: uint32(p.peerID),
			ToX:        p.pets.beastX,
			ToZ:        p.pets.beastZ,
			Value:      heal,
			Label:      "治疗战兽",
		})
		if wasDown {
			notice = fmt.Sprintf("复苏战兽 %s！恢复 %d 生命（%d/%d）", def.Name, heal, p.pets.beastHP, p.pets.beastMaxHP)
		} else {
			notice = fmt.Sprintf("治疗战兽 %s：恢复 %d 生命（%d/%d）", def.Name, heal, p.pets.beastHP, p.pets.beastMaxHP)
		}

	case arg >= protocol.PetActCastSummonBase && arg < protocol.PetActCastSummonBase+4:
		w.castCombatSummon(p, arg-protocol.PetActCastSummonBase)
		return

	case arg == protocol.PetActDismissSummons:
		p.pets.summons = nil
		notice = "已遣散所有战斗召唤物"

	default:
		return
	}

	w.persistProfile(p)
	w.markProfileDirty(p.peerID, notice)
}

func (w *World) stepPetDuelTurn(p *playerState, move uint8) {
	dl := p.pets.duel
	if dl == nil || dl.outcome != 0 {
		return
	}
	petID := p.profile.Pets.ActiveBattlePet
	if petID < 1 || int(petID) > len(progression.BattlePetCatalog) {
		petID = 1
	}
	petName := progression.BattlePetCatalog[petID-1].Name
	elemMult := progression.PetElementMultiplier(dl.myElem, dl.wildElem)
	guardMult := 1.0
	var logStr string
	switch move {
	case 0: // 迅捷爪击：快速攻防一体 + 蓄力强化下次元素吐息至 1.75×
		dmg := max(1, int(math.Round(float64(dl.myAtk)*1.05)))
		dl.wildHP = max(0, dl.wildHP-dmg)
		dl.myFocused = true
		guardMult = 0.65
		logStr = fmt.Sprintf("%s「迅捷爪击」-%d（护盾+蓄力！）", petName, dmg)
	case 1: // 元素吐息：1.45×（蓄力后 1.75×）× 元素克制 1.25×
		mult := 1.45
		comboTag := ""
		if dl.myFocused {
			mult = 1.75
			dl.myFocused = false
			comboTag = "蓄力"
		}
		dmg := max(1, int(math.Round(float64(dl.myAtk)*mult*elemMult)))
		dl.wildHP = max(0, dl.wildHP-dmg)
		advTag := ""
		if elemMult > 1.0 {
			advTag = "克制"
		}
		logStr = fmt.Sprintf("%s「%s元素吐息」%s -%d", petName, comboTag, advTag, dmg)
	default: // 星光治愈：回复 40% 生命 + 减伤护佑
		heal := max(28, dl.myMaxHP*40/100)
		dl.myHP = min(dl.myMaxHP, dl.myHP+heal)
		guardMult = 0.70
		logStr = fmt.Sprintf("%s「星光治愈」+%d生命（减伤30%%）", petName, heal)
	}

	if dl.wildHP <= 0 {
		dl.outcome = 1
		wDef := progression.WildPetDuelCatalog[dl.wildIdx]
		p.profile.CreditGold(wDef.RewardGold)
		p.profile.Pets.DuelWins++
		lv, leveled := p.profile.AddBattlePetXP(petID, wDef.RewardPetXP)
		extra := ""
		if wDef.BonusItemID != "" {
			p.profile.AddBagItemOrMail(wDef.BonusItemID, 1, "宠物对战", "宠物对战奖励补发")
			extra += fmt.Sprintf(" + %s×1", w.itemDisplayName(wDef.BonusItemID))
		}
		if wDef.CapturePetID > 0 && p.profile.GrantCapturedBattlePet(wDef.CapturePetID) {
			extra += fmt.Sprintf(" · 收服新宠物【%s】！", progression.BattlePetCatalog[wDef.CapturePetID-1].Name)
		}
		if leveled {
			extra += fmt.Sprintf(" · %s升至 Lv.%d!", petName, lv)
		}
		dl.lastLog = fmt.Sprintf("胜利！获得 %d 金 + %d 宠物经验%s", wDef.RewardGold, wDef.RewardPetXP, extra)
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "宠物对战胜利："+dl.lastLog)
		return
	}

	// Wild opponent counter-attack (mitigated by Guard when Move 0 / Move 2 used).
	wDmg := float64(dl.wildAtk)
	if dl.turn%3 == 0 {
		wDmg *= 1.25
	}
	finalWDmg := max(1, int(math.Round(wDmg*guardMult)))
	dl.myHP = max(0, dl.myHP-finalWDmg)
	dl.turn++
	if dl.myHP <= 0 {
		dl.outcome = 2
		dl.lastLog = fmt.Sprintf("%s 遭 %s 反击 -%d，战败退场", petName, dl.wildName, finalWDmg)
	} else {
		dl.lastLog = fmt.Sprintf("%s  |  %s 反击 -%d", logStr, dl.wildName, finalWDmg)
	}
	w.markProfileDirty(p.peerID, "")
}

func (w *World) triggerHunterBeastSpecial(p *playerState) {
	if p.profile.Pets.ActiveBeast == 0 || p.pets.beastHP <= 0 {
		w.markProfileDirty(p.peerID, protocol.Noticef("请先召唤存活的猎人战兽（倒下时点【治疗战兽】复苏）"))
		return
	}
	if p.pets.beastSpecCDTicks > 0 {
		sec := (p.pets.beastSpecCDTicks + w.tickRate - 1) / max(1, w.tickRate)
		w.markProfileDirty(p.peerID, protocol.Noticef("战兽特技冷却中（剩余 %ds）", sec))
		return
	}
	def := progression.HunterBeastCatalog[p.profile.Pets.ActiveBeast-1]
	p.pets.beastSpecCDTicks = w.secToTicks(8.0)
	p.pets.beastAttackingTicks = w.secToTicks(0.55)

	_, baseAtk := w.scaledBeastStats(p, def)
	mult := 2.2
	if def.ID == 4 { // 星陨幽豹: 2.5x Shadow Ambush
		mult = 2.5
	}
	dmg := int32(math.Round(float64(baseAtk) * mult))
	if def.TauntsBoss {
		// 岩甲巨熊: Taunt + self-heal 25% HP!
		heal := max(int32(40), p.pets.beastMaxHP/4)
		p.pets.beastHP = min(p.pets.beastMaxHP, p.pets.beastHP+heal)
		if w.zone == protocol.ZoneDungeon && w.encounterState == protocol.EncounterActive {
			p.threat += 240
			w.boss.targetPeer = p.peerID
		} else {
			for _, m := range w.wildMobs {
				if m.respawnTicks == 0 {
					dx, dz := m.x-p.pets.beastX, m.z-p.pets.beastZ
					if dx*dx+dz*dz <= 14.0*14.0 {
						w.onWildMobTaunt(m, p)
					}
				}
			}
		}
	}
	elem := protocol.ElementNone
	switch def.ID {
	case 1:
		elem = protocol.ElementFrost
	case 3:
		elem = protocol.ElementGale
	case 4:
		elem = protocol.ElementStorm
	}
	tx, tz, hit := w.applyPetDamageToTarget(p, p.targetID, dmg, def.SpecialName, p.pets.beastX, p.pets.beastZ, elem)
	if hit {
		p.pets.beastYaw = float32(math.Atan2(float64(tx-p.pets.beastX), float64(tz-p.pets.beastZ)))
		w.markProfileDirty(p.peerID, protocol.Noticef("%s 施放【%s】造成 %d 伤害！", def.Name, def.SpecialName, dmg))
	} else {
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventPhaseChange,
			SourcePeer: uint32(p.peerID),
			ToX:        p.pets.beastX,
			ToZ:        p.pets.beastZ,
			Label:      def.SpecialName,
		})
		w.markProfileDirty(p.peerID, protocol.Noticef("%s 施放了【%s】！", def.Name, def.SpecialName))
	}
}

func (w *World) castCombatSummon(p *playerState, idx uint8) {
	if int(idx) >= len(progression.CombatSummonCatalog) {
		return
	}
	if p.pets.summonCDTicks[idx] > 0 {
		sec := (p.pets.summonCDTicks[idx] + w.tickRate - 1) / max(1, w.tickRate)
		w.markProfileDirty(p.peerID, protocol.Noticef("召唤冷却中（剩余 %ds）", sec))
		return
	}
	def := progression.CombatSummonCatalog[idx]
	p.pets.summonCDTicks[idx] = w.secToTicks(float64(def.CooldownSec))
	p.pets.nextSummonSeq++

	side := float64(-0.68)
	if p.pets.nextSummonSeq%2 == 0 {
		side = 0.68
	}
	angle := float64(p.yaw) + side
	sx := p.x + float32(math.Sin(angle))*2.65
	sz := p.z + float32(math.Cos(angle))*2.65
	entID := PetEntityBase + uint32(p.peerID)*16 + 4 + (p.pets.nextSummonSeq % 12)
	s := activeSummonState{
		entityID:    entID,
		defIdx:      idx,
		modelID:     def.ModelID,
		name:        def.Name,
		x:           sx,
		y:           p.y,
		z:           sz,
		yaw:         p.yaw,
		hp:          320,
		maxHP:       320,
		ticksLeft:   w.secToTicks(float64(def.DurationSec)),
		actionTicks: w.secToTicks(0.4), // fire/pulse quickly right after summoning!
	}
	if len(p.pets.summons) >= MaxActiveSummons {
		p.pets.summons = append(p.pets.summons[1:], s)
	} else {
		p.pets.summons = append(p.pets.summons, s)
	}
	w.emitEvent(protocol.CombatEvent{
		Kind:       protocol.EventHeal,
		SourcePeer: uint32(p.peerID),
		ToX:        sx,
		ToZ:        sz,
		Label:      "召唤 " + def.Name,
	})
	w.markProfileDirty(p.peerID, protocol.Noticef("已召唤【%s】（持续 %ds · %s）", def.Name, def.DurationSec, def.Role))
}

func (w *World) applyPetDamageToTarget(owner *playerState, prefTarget uint32, dmg int32, label string, fromX, fromZ float32, elem uint8) (tx, tz float32, hit bool) {
	// Pets, beasts and summons obey the town safe zone like their owner: no damage while either the owner or the attacker stands inside it.
	if owner == nil || w.inTownSafeZone(owner) || w.inTownSafePoint(fromX, fromZ) {
		return 0, 0, false
	}
	// Roll owner's critical strike chance for authentic pet/summon combat crits.
	isCrit := owner != nil && w.rollCrit(owner.critChance())
	if isCrit {
		dmg = int32(math.Round(float64(dmg) * 1.50))
	}
	evKind := protocol.EventCastHit
	if isCrit {
		evKind = protocol.EventCritHit
	}

	applyReaction := func(curElem *uint8, elemTicks *int, targetID uint32, targetX, targetZ float32, applyDelta func(float64)) {
		if elem == protocol.ElementNone || dmg <= 0 {
			return
		}
		newElem, reactDmg, reactLabel, _ := w.reactWithICD(targetID, *curElem, elem, float64(dmg), owner.reactionMultiplier())
		*curElem = newElem
		if newElem != protocol.ElementNone {
			*elemTicks = w.secToTicks(8.0)
		} else {
			*elemTicks = 0
		}
		if reactDmg > 0 {
			applyDelta(reactDmg)
			owner.damageDone += int32(reactDmg)
			w.emitEvent(protocol.CombatEvent{
				Kind: protocol.EventReaction, SourcePeer: uint32(owner.peerID), TargetID: targetID,
				FromX: fromX, FromZ: fromZ, ToX: targetX, ToZ: targetZ, Value: int32(reactDmg), Label: reactLabel,
			})
		}
	}

	if w.zone == protocol.ZoneDungeon && w.encounterState == protocol.EncounterActive {
		// Prefer targeted live add, otherwise hit Boss.
		// Pet, beast and summon hits obey the same target modifiers as the owner's own (crystal shield, damage_taken); the elemental reaction below scales from the modified hit.
		for _, a := range w.adds {
			if a.entityID == prefTarget && a.sheet.Value("health") > 0 {
				dmg = int32(math.Round(w.applyTargetDamageModifiers(a.sheet, false, float64(dmg))))
				hp := math.Max(0, a.sheet.Value("health")-float64(dmg))
				_ = a.sheet.SetBase("health", hp)
				owner.damageDone += dmg
				w.addAddThreat(a, owner, float64(dmg)/2)
				w.emitEvent(protocol.CombatEvent{
					Kind: evKind, SourcePeer: uint32(owner.peerID), TargetID: a.entityID,
					FromX: fromX, FromZ: fromZ, ToX: a.x, ToZ: a.z, Value: dmg, Label: label,
				})
				applyReaction(&a.element, &a.elementTicks, a.entityID, a.x, a.z, func(rd float64) {
					_ = a.sheet.SetBase("health", math.Max(0, a.sheet.Value("health")-rd))
				})
				return a.x, a.z, true
			}
		}
		if w.boss.sheet.Value("health") > 0 {
			dmg = int32(math.Round(w.applyTargetDamageModifiers(w.boss.sheet, true, float64(dmg))))
			hp := math.Max(0, w.boss.sheet.Value("health")-float64(dmg))
			_ = w.boss.sheet.SetBase("health", hp)
			owner.damageDone += dmg
			owner.threat += dmg / 2
			w.emitEvent(protocol.CombatEvent{
				Kind: evKind, SourcePeer: uint32(owner.peerID), TargetID: BossEntityID,
				FromX: fromX, FromZ: fromZ, ToX: w.boss.x, ToZ: w.boss.z, Value: dmg, Label: label,
			})
			applyReaction(&w.boss.element, &w.boss.elementTicks, BossEntityID, w.boss.x, w.boss.z, func(rd float64) {
				_ = w.boss.sheet.SetBase("health", math.Max(0, w.boss.sheet.Value("health")-rd))
			})
			return w.boss.x, w.boss.z, true
		}
		return 0, 0, false
	}

	// Overworld Hub: prefer owner's targeted wild mob, otherwise nearest live wild mob within 18m.
	var target *wildMobState
	bestDistSq := float32(18.0 * 18.0)
	for _, m := range w.wildMobs {
		if m.respawnTicks > 0 || m.sheet.Value("health") <= 0 {
			continue
		}
		if m.entityID == prefTarget {
			target = m
			break
		}
		dx, dz := m.x-fromX, m.z-fromZ
		if d2 := dx*dx + dz*dz; d2 < bestDistSq {
			bestDistSq = d2
			target = m
		}
	}
	if target == nil {
		return 0, 0, false
	}
	hp := math.Max(0, target.sheet.Value("health")-float64(dmg))
	_ = target.sheet.SetBase("health", hp)
	owner.damageDone += dmg
	w.onWildMobDamaged(target, owner, float64(dmg))
	w.emitEvent(protocol.CombatEvent{
		Kind: evKind, SourcePeer: uint32(owner.peerID), TargetID: target.entityID,
		FromX: fromX, FromZ: fromZ, ToX: target.x, ToZ: target.z, Value: dmg, Label: label,
	})
	applyReaction(&target.element, &target.elementTicks, target.entityID, target.x, target.z, func(rd float64) {
		_ = target.sheet.SetBase("health", math.Max(0, target.sheet.Value("health")-rd))
	})
	return target.x, target.z, true
}

// stepPetsAndSummons advances 3D movement, combat AI, timers, and cooldowns for
// every player's Battle Pet, Hunter Beast, and active Combat Summons.
func (w *World) stepPetsAndSummons(peerIDs []netplay.PeerID, dt float32) {
	rate := max(1, w.tickRate)
	for _, p := range w.humanPlayers {
		if p.profile == nil {
			continue
		}
		p.profile.EnsurePetsInitialized()
		ps := &p.pets
		cdChanged := false

		// 1. Battle Pet smooth orbital follow beside owner (groundY passed directly;
		// floating/ground offset is handled per-model in the 3D renderer).
		if p.profile.Pets.ActiveBattlePet > 0 {
			ang := float64(p.yaw) - 1.75 + math.Sin(float64(w.tick)*0.04)*0.22
			wantX := p.x + float32(math.Sin(ang))*1.85
			wantZ := p.z + float32(math.Cos(ang))*1.85
			wantY := p.y
			if !ps.bpInit {
				ps.bpX, ps.bpY, ps.bpZ = wantX, wantY, wantZ
				ps.bpInit = true
			} else {
				lerp := min(float32(1.0), dt*5.5)
				ps.bpX += (wantX - ps.bpX) * lerp
				ps.bpY += (wantY - ps.bpY) * lerp
				ps.bpZ += (wantZ - ps.bpZ) * lerp
			}
			ps.bpYaw = p.yaw
		}

		// 2. Hunter Beast combat AI & flank follow.
		if p.profile.Pets.ActiveBeast > 0 {
			def := progression.HunterBeastCatalog[p.profile.Pets.ActiveBeast-1]
			scaledHP, scaledAtk := w.scaledBeastStats(p, def)
			if !ps.beastInit {
				ang := float64(p.yaw) + 1.45
				ps.beastX = p.x + float32(math.Sin(ang))*1.95
				ps.beastY = p.y
				ps.beastZ = p.z + float32(math.Cos(ang))*1.95
				ps.beastYaw = p.yaw
				ps.beastMaxHP = scaledHP
				ps.beastHP = scaledHP
				ps.beastInit = true
			} else if scaledHP > ps.beastMaxHP {
				ps.beastMaxHP = scaledHP
			}
			if ps.beastAtkTicks > 0 {
				ps.beastAtkTicks--
			}
			if ps.beastSpecCDTicks > 0 {
				prevSec := (ps.beastSpecCDTicks + rate - 1) / rate
				ps.beastSpecCDTicks--
				nowSec := (ps.beastSpecCDTicks + rate - 1) / rate
				if nowSec != prevSec {
					cdChanged = true
				}
			}
			if ps.beastAttackingTicks > 0 {
				ps.beastAttackingTicks--
			}
			// Out-of-combat passive regeneration.
			if ps.beastHP > 0 && ps.beastHP < ps.beastMaxHP && w.tick%uint64(rate) == 0 {
				ps.beastHP = min(ps.beastMaxHP, ps.beastHP+14)
			}

			shouldFight := ps.beastHP > 0 && ps.beastOrder != 2 &&
				(p.profile.Pets.BeastStance != protocol.BeastStancePassive || ps.beastOrder == 1)
			var engaged bool
			var targetX, targetZ float32
			if shouldFight {
				if w.zone == protocol.ZoneDungeon && w.encounterState == protocol.EncounterActive && w.boss.sheet.Value("health") > 0 {
					engaged = true
					targetX, targetZ = w.boss.x, w.boss.z
				} else if w.zone == protocol.ZoneHub && (p.targetID != 0 || ps.beastOrder == 1) &&
					!w.inTownSafeZone(p) && !w.inTownSafePoint(ps.beastX, ps.beastZ) {
					tid := ps.beastTargetID
					if tid == 0 {
						tid = p.targetID
					}
					for _, m := range w.wildMobs {
						if m.respawnTicks == 0 && m.sheet.Value("health") > 0 && m.entityID == tid {
							engaged = true
							targetX, targetZ = m.x, m.z
							break
						}
					}
				}
			}

			if engaged {
				dx, dz := targetX-ps.beastX, targetZ-ps.beastZ
				distSq := dx*dx + dz*dz
				ps.beastYaw = float32(math.Atan2(float64(dx), float64(dz)))
				if distSq > 2.2*2.2 {
					dist := float32(math.Sqrt(float64(distSq)))
					step := min(dist-1.9, 6.2*dt)
					ps.beastX += (dx / dist) * step
					ps.beastZ += (dz / dist) * step
				} else if ps.beastAtkTicks <= 0 {
					ps.beastAtkTicks = w.secToTicks(float64(def.AttackCD))
					ps.beastAttackingTicks = w.secToTicks(0.35)
					_, _, _ = w.applyPetDamageToTarget(p, p.targetID, scaledAtk, def.Name, ps.beastX, ps.beastZ, protocol.ElementNone)
				}
			} else {
				// Follow owner's right flank smoothly.
				ang := float64(p.yaw) + 1.45
				sinA, cosA := math.Sincos(ang)
				wantX := p.x + float32(sinA)*1.95
				wantZ := p.z + float32(cosA)*1.95
				dx, dz := wantX-ps.beastX, wantZ-ps.beastZ
				distSq := dx*dx + dz*dz
				if distSq > 0.25*0.25 {
					dist := float32(math.Sqrt(float64(distSq)))
					step := min(dist, 6.5*dt)
					ps.beastX += (dx / dist) * step
					ps.beastZ += (dz / dist) * step
					ps.beastYaw = float32(math.Atan2(float64(dx), float64(dz)))
				}
			}
			ps.beastY = p.y
		}

		// 3. Summon cooldown ticks & active timed Combat Summons AI!
		for i := range 4 {
			if ps.summonCDTicks[i] > 0 {
				prevSec := (ps.summonCDTicks[i] + rate - 1) / rate
				ps.summonCDTicks[i]--
				nowSec := (ps.summonCDTicks[i] + rate - 1) / rate
				if nowSec != prevSec {
					cdChanged = true
				}
			}
		}
		if len(ps.summons) > 0 {
			alive := ps.summons[:0]
			for i := range ps.summons {
				s := ps.summons[i]
				s.ticksLeft--
				if s.ticksLeft <= 0 {
					continue
				}
				if s.attackingTicks > 0 {
					s.attackingTicks--
				}
				if s.actionTicks > 0 {
					s.actionTicks--
				}
				def := progression.CombatSummonCatalog[s.defIdx]
				if s.actionTicks <= 0 {
					s.actionTicks = w.secToTicks(float64(def.IntervalSec))
					val := w.scaledSummonPower(p, def)
					if def.IsHealer {
						// Healing Totem: pulse AoE heal to owner, nearby party allies, AND active Hunter Beast! Only the owner's group is healed (groupSupportTargets), never strangers or a PvP opponent standing in range.
						s.attackingTicks = w.secToTicks(0.45)
						opps := w.pvpOpponents(p)
						for _, ally := range w.groupSupportTargets(p, math.MaxFloat32) {
							if slices.Contains(opps, ally) {
								continue
							}
							adx, adz := ally.x-s.x, ally.z-s.z
							if adx*adx+adz*adz <= 14.0*14.0 {
								cur := ally.sheet.Value("health")
								next := math.Min(ally.maxHealth, cur+float64(val))
								_ = ally.sheet.SetBase("health", next)
								p.healingDone += val
							}
						}
						if ps.beastInit && ps.beastHP > 0 && ps.beastHP < ps.beastMaxHP {
							ps.beastHP = min(ps.beastMaxHP, ps.beastHP+val)
						}
						w.emitEvent(protocol.CombatEvent{
							Kind: protocol.EventHeal, SourcePeer: uint32(p.peerID), TargetID: uint32(p.peerID),
							FromX: s.x, FromZ: s.z, ToX: p.x, ToZ: p.z, Value: val, Label: def.Name,
						})
					} else {
						tx, tz, hit := w.applyPetDamageToTarget(p, p.targetID, val, def.Name, s.x, s.z, summonElementFor(s.defIdx))
						if hit {
							s.yaw = float32(math.Atan2(float64(tx-s.x), float64(tz-s.z)))
							s.attackingTicks = w.secToTicks(0.35)
						}
					}
				}
				alive = append(alive, s)
			}
			ps.summons = alive
		}
		if cdChanged {
			w.markProfileDirty(p.peerID, "")
		}
	}
}

func (w *World) buildPetSnapshotsInto(dst []protocol.PetSnapshot, peerIDs []netplay.PeerID) []protocol.PetSnapshot {
	rate := max(1, w.tickRate)
	out := dst[:0]
	for _, p := range w.humanPlayers {
		if p.profile == nil {
			continue
		}
		ps := &p.pets
		if p.profile.Pets.ActiveBattlePet > 0 && ps.bpInit {
			def := progression.BattlePetCatalog[p.profile.Pets.ActiveBattlePet-1]
			lv := max(uint8(1), p.profile.Pets.BattleLevels[p.profile.Pets.ActiveBattlePet-1])
			mhp, _ := progression.BattlePetDuelStats(def, lv)
			out = append(out, protocol.PetSnapshot{
				EntityID:  PetEntityBase + uint32(p.peerID)*16 + 1,
				OwnerPeer: uint32(p.peerID),
				Kind:      protocol.PetKindBattlePet,
				ModelID:   def.ID,
				Name:      def.Name,
				X:         ps.bpX,
				Y:         ps.bpY,
				Z:         ps.bpZ,
				Yaw:       ps.bpYaw,
				HP:        int32(mhp),
				MaxHP:     int32(mhp),
			})
		}
		if p.profile.Pets.ActiveBeast > 0 && ps.beastInit {
			def := progression.HunterBeastCatalog[p.profile.Pets.ActiveBeast-1]
			flags := uint8(0)
			if ps.beastAttackingTicks > 0 {
				flags |= 1
			}
			out = append(out, protocol.PetSnapshot{
				EntityID:  PetEntityBase + uint32(p.peerID)*16 + 2,
				OwnerPeer: uint32(p.peerID),
				Kind:      protocol.PetKindHunterBeast,
				ModelID:   def.ID,
				Name:      def.Name,
				X:         ps.beastX,
				Y:         ps.beastY,
				Z:         ps.beastZ,
				Yaw:       ps.beastYaw,
				HP:        ps.beastHP,
				MaxHP:     ps.beastMaxHP,
				Flags:     flags,
			})
		}
		for _, s := range ps.summons {
			sec := uint8(min(255, (s.ticksLeft+rate-1)/rate))
			flags := uint8(0)
			if s.attackingTicks > 0 {
				flags |= 1
			}
			out = append(out, protocol.PetSnapshot{
				EntityID:    s.entityID,
				OwnerPeer:   uint32(p.peerID),
				Kind:        protocol.PetKindSummon,
				ModelID:     s.modelID,
				Name:        s.name,
				X:           s.x,
				Y:           s.y,
				Z:           s.z,
				Yaw:         s.yaw,
				HP:          s.hp,
				MaxHP:       s.maxHP,
				TimeLeftSec: sec,
				Flags:       flags,
			})
		}
	}
	return out
}

func (w *World) buildPetSystemView(p *playerState) *protocol.PetSystemView {
	if p == nil || p.profile == nil {
		return nil
	}
	p.profile.EnsurePetsInitialized()
	rate := max(1, w.tickRate)
	var cds [4]uint8
	for i := range 4 {
		if p.pets.summonCDTicks[i] > 0 {
			cds[i] = uint8(min(255, (p.pets.summonCDTicks[i]+rate-1)/rate))
		}
	}
	var specCD uint8
	if p.pets.beastSpecCDTicks > 0 {
		specCD = uint8(min(255, (p.pets.beastSpecCDTicks+rate-1)/rate))
	}
	var duelView *protocol.PetDuelView
	if dl := p.pets.duel; dl != nil {
		duelView = &protocol.PetDuelView{
			WildIdx:   dl.wildIdx,
			WildName:  dl.wildName,
			WildLevel: dl.wildLevel,
			MyHP:      uint16(max(0, dl.myHP)),
			MyMaxHP:   uint16(max(1, dl.myMaxHP)),
			WildHP:    uint16(max(0, dl.wildHP)),
			WildMaxHP: uint16(max(1, dl.wildMaxHP)),
			Turn:      dl.turn,
			Outcome:   dl.outcome,
			LastLog:   dl.lastLog,
		}
	}
	beastHP, beastMaxHP := p.pets.beastHP, p.pets.beastMaxHP
	if !p.pets.beastInit && p.profile.Pets.ActiveBeast > 0 && int(p.profile.Pets.ActiveBeast) <= len(progression.HunterBeastCatalog) {
		def := progression.HunterBeastCatalog[p.profile.Pets.ActiveBeast-1]
		scaledHP, _ := w.scaledBeastStats(p, def)
		beastHP, beastMaxHP = scaledHP, scaledHP
	}
	return &protocol.PetSystemView{
		UnlockedBattleMask: p.profile.Pets.UnlockedBattleMask,
		ActiveBattlePet:    p.profile.Pets.ActiveBattlePet,
		BattleLevels:       p.profile.Pets.BattleLevels,
		BattleXPs:          p.profile.Pets.BattleXPs,
		DuelWins:           p.profile.Pets.DuelWins,
		TamedBeastMask:     p.profile.Pets.TamedBeastMask,
		ActiveBeast:        p.profile.Pets.ActiveBeast,
		BeastStance:        p.profile.Pets.BeastStance,
		BeastHP:            beastHP,
		BeastMaxHP:         beastMaxHP,
		BeastSpecCD:        specCD,
		SummonCDs:          cds,
		Duel:               duelView,
	}
}
