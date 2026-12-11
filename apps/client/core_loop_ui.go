package main

import (
	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo/core"
)

// Core-loop UI strings: item durability, equip requirements, consumable cooldown categories, talent points and the paid respec.
func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"item.ember-of-rekindling":     "复燃余烬",
		"coreloop.durability":          "耐久度 %d / %d",
		"coreloop.durabilityLow":       "耐久度过低：请到铁匠或商人处修理",
		"coreloop.broken":              "已损坏：不提供任何属性，请修理",
		"coreloop.reqLevel":            "需要等级 %d",
		"coreloop.wrongRole":           "你的职业定位无法装备",
		"coreloop.cooldown":            "共享冷却：%s · %.0f 秒",
		"coreloop.cooldownLeft":        "冷却中：剩余 %.1f 秒",
		"coreloop.inCombatBlocked":     "战斗中无法使用",
		"coreloop.reviveOnly":          "仅在阵亡时可用",
		"coreloop.talentPoints":        "天赋点：可用 %d · 已获得 %d · 已分配 %d（第 %d 级起每 %d 级获得 1 点）",
		"coreloop.respec":              "重置天赋（%d 金币）",
		"coreloop.respecNone":          "重置天赋",
		"coreloop.category.potion":     "药水",
		"coreloop.category.elixir":     "合剂",
		"coreloop.category.food":       "食物",
		"coreloop.category.scroll":     "卷轴",
		"coreloop.category.oil":        "武器涂油",
		"coreloop.category.gadget":     "工程装置",
		"coreloop.category.hearth":     "归途石",
		"coreloop.category.revive":     "复活道具",
		"itemdesc.ember-of-rekindling": "阵亡时使用：以 35% 生命原地复活。复活道具共享 10 分钟冷却。",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"item.ember-of-rekindling":     "Ember of Rekindling",
		"coreloop.durability":          "Durability %d / %d",
		"coreloop.durabilityLow":       "Low durability: repair at a blacksmith or merchant",
		"coreloop.broken":              "Broken: grants no stats until repaired",
		"coreloop.reqLevel":            "Requires level %d",
		"coreloop.wrongRole":           "Your role cannot equip this",
		"coreloop.cooldown":            "Shared cooldown: %s · %.0f s",
		"coreloop.cooldownLeft":        "On cooldown: %.1f s left",
		"coreloop.inCombatBlocked":     "Cannot be used in combat",
		"coreloop.reviveOnly":          "Usable only while dead",
		"coreloop.talentPoints":        "Talent points: %d free · %d earned · %d spent (1 point every %[5]d levels from level %[4]d)",
		"coreloop.respec":              "Reset talents (%d gold)",
		"coreloop.respecNone":          "Reset talents",
		"coreloop.category.potion":     "Potion",
		"coreloop.category.elixir":     "Elixir",
		"coreloop.category.food":       "Food",
		"coreloop.category.scroll":     "Scroll",
		"coreloop.category.oil":        "Weapon oil",
		"coreloop.category.gadget":     "Gadget",
		"coreloop.category.hearth":     "Return stone",
		"coreloop.category.revive":     "Revive",
		"itemdesc.ember-of-rekindling": "Use while dead: revive in place with 35% health. Revive items share a 10 minute cooldown.",
	})
}

// tooltipCoreLine is one colored core-loop line of an item tooltip.
type tooltipCoreLine struct {
	text  string
	color core.Color
}

var (
	coreLineOK   = core.RGB(0xcbd5e1)
	coreLineWarn = core.RGB(0xfb923c)
	coreLineBad  = core.RGB(0xf87171)
)

// coreLoopTooltipLines returns the core-loop lines of itemID's tooltip for the local character described by prof (class index classIdx): the durability of the equipment slot it is worn in (equipIdx, -1 when not worn) with the low and broken warnings, the level and role requirements of gear, and the shared cooldown category of consumables with its remaining time.
func coreLoopTooltipLines(b *data.Bundle, prof *protocol.ProfileUpdate, classIdx uint8, itemID string, equipIdx int) []tooltipCoreLine {
	if b == nil || prof == nil || itemID == "" {
		return nil
	}
	def, ok := b.Items.Item(itemID)
	if !ok {
		return nil
	}
	cl, hasCL := protocol.CoreLoopOf(prof.Ext)
	var out []tooltipCoreLine
	if def.Equip != "" {
		if equipIdx >= 0 && equipIdx < protocol.EquipSlots && hasCL && cl.Durability.Max[equipIdx] > 0 {
			cur, maxDur := cl.Durability.Cur[equipIdx], cl.Durability.Max[equipIdx]
			line := tooltipCoreLine{text: tr("coreloop.durability", cur, maxDur), color: coreLineOK}
			switch {
			case cur == 0:
				line.color = coreLineBad
				out = append(out, line, tooltipCoreLine{text: tr("coreloop.broken"), color: coreLineBad})
			case cl.Durability.SlotLow(equipIdx, data.CoreLoop().Durability.LowPct):
				line.color = coreLineWarn
				out = append(out, line, tooltipCoreLine{text: tr("coreloop.durabilityLow"), color: coreLineWarn})
			default:
				out = append(out, line)
			}
		}
		if m, ok := b.ItemMeta(itemID); ok {
			if lvl := m.EquipLevel(); lvl > 1 {
				col := coreLineOK
				if int(prof.Level) < lvl {
					col = coreLineBad
				}
				out = append(out, tooltipCoreLine{text: tr("coreloop.reqLevel", lvl), color: col})
			}
			if len(m.Roles) > 0 && !m.UsableBy(b.RoleForClass(classIdx)) {
				out = append(out, tooltipCoreLine{text: tr("coreloop.wrongRole"), color: coreLineBad})
			}
		}
		return out
	}
	rules := data.CoreLoop().Consumables
	cdef, ok := rules.Item(itemID)
	if !ok {
		return nil
	}
	cat, _ := rules.Category(cdef.Category)
	out = append(out, tooltipCoreLine{text: tr("coreloop.cooldown", tr("coreloop.category."+cat.ID), cat.CooldownSec), color: coreLineOK})
	if cdef.Revive {
		out = append(out, tooltipCoreLine{text: tr("coreloop.reviveOnly"), color: coreLineWarn})
	}
	if cat.BlockedInCombat {
		out = append(out, tooltipCoreLine{text: tr("coreloop.inCombatBlocked"), color: coreLineWarn})
	}
	if hasCL {
		for _, c := range cl.Cooldowns {
			if c.Category == cat.ID && c.RemainingDsc > 0 {
				out = append(out, tooltipCoreLine{text: tr("coreloop.cooldownLeft", float64(c.RemainingDsc)/10), color: coreLineBad})
			}
		}
	}
	return out
}

// talentPointsSummary is the talent point line of the talent and trainer panels: free, earned and spent points and the leveling rule that grants them.
func talentPointsSummary(prof *protocol.ProfileUpdate) string {
	rules := data.CoreLoop().Talents
	var free, earned, spent uint8
	if prof != nil {
		free = prof.TalentPoints
		if cl, ok := protocol.CoreLoopOf(prof.Ext); ok {
			earned, spent = cl.TalentPointsEarned, cl.TalentPointsSpent
		}
	}
	return tr("coreloop.talentPoints", free, earned, spent, rules.FirstPointLevel, rules.LevelsPerPoint)
}

// talentRespecLabel is the label of the paid respec button, with the gold price the server will charge.
func talentRespecLabel(prof *protocol.ProfileUpdate) string {
	if prof != nil {
		if cl, ok := protocol.CoreLoopOf(prof.Ext); ok && cl.RespecCost > 0 {
			return tr("coreloop.respec", cl.RespecCost)
		}
	}
	return tr("coreloop.respecNone")
}
