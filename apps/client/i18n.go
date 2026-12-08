package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
)

var (
	zhClassNames = map[string]string{
		"vanguard": "圣盾先锋",
		"cleric":   "晨曦牧师",
		"arcanist": "星穹秘术师",
	}
	zhRoleNames = map[string]string{
		"tank":   "坦克",
		"healer": "治疗",
		"dps":    "输出",
	}
	zhSkillNames = map[string]string{
		"shield-slam":   "圣盾猛击",
		"taunt-roar":    "怒吼嘲讽",
		"aegis-ward":    "圣佑壁垒",
		"disrupt-bash":  "破法重击",
		"radiant-bolt":  "圣光矢",
		"holy-mend":     "神圣愈合",
		"purify-pulse":  "净化脉冲",
		"sanctuary":     "圣域庇护",
		"arcane-bolt":   "奥术飞弹",
		"solar-burn":    "炽阳灼烧",
		"counterspell":  "法术反制",
		"starfall":      "星辰坠落",
	}
	zhSkillLabels = map[string]string{
		"Shield Slam":  "圣盾猛击",
		"Taunt Roar":   "怒吼嘲讽",
		"Aegis Ward":   "圣佑壁垒",
		"Disrupt Bash": "破法重击",
		"Radiant Bolt": "圣光矢",
		"Holy Mend":    "神圣愈合",
		"Purify Pulse": "净化脉冲",
		"Sanctuary":    "圣域庇护",
		"Arcane Bolt":  "奥术飞弹",
		"Solar Burn":   "炽阳灼烧",
		"Counterspell": "法术反制",
		"Starfall":     "星辰坠落",
	}
	zhEncounterNames = map[string]string{
		"Aether Spire":       "以太尖塔",
		"Frostspire Sanctum": "霜塔圣殿",
		"Aether Sentinel":    "以太守卫",
		"Glacial Sovereign":  "冰霜君主",
		"Frost Crystal":      "寒冰晶柱",
		"Solar Nova":         "炽阳新星",
		"Void Bolt":          "虚空箭",
		"Aether Convergence": "以太汇聚",
		"Cryo Resonance":     "霜寒共鸣",
	}
	zhItemNames = map[string]string{
		"aether-shard":       "以太碎片",
		"skyward-blade":      "天空之刃",
		"celestial-staff":    "天穹法杖",
		"aether-relic-blade": "以太圣遗刃",
		"knight-cuirass":     "骑士胸甲",
		"starweave-robe":     "星织法袍",
		"aether-aegis-plate": "以太圣盾甲",
		"windsong-signet":    "风歌指环",
		"dawn-emblem":        "晨曦徽记",
		"glacier-blade":      "冰川之刃",
		"frostweave-mantle":  "霜织披风",
		"sovereign-sigil":    "君主冰印",
	}
	zhItemDisplayNames = map[string]string{
		"Aether Shard":       "以太碎片",
		"Skyward Blade":      "天空之刃",
		"Celestial Staff":    "天穹法杖",
		"Aether Relic":       "以太圣遗刃",
		"Knight Cuirass":     "骑士胸甲",
		"Starweave Robe":     "星织法袍",
		"Aether Aegis Plate": "以太圣盾甲",
		"Windsong Signet":    "风歌指环",
		"Emblem of Dawn":     "晨曦徽记",
		"Glacier Blade":      "冰川之刃",
		"Frostweave Mantle":  "霜织披风",
		"Sovereign Sigil":    "君主冰印",
	}
	zhQuestTitles = map[string]string{
		"Enter the Aether Spire":    "踏入以太尖塔",
		"Defeat the Aether Sentinel": "击败以太守卫",
		"Collect Aether Shards":     "收集以太碎片",
		"Master of the Spire":       "尖塔征服者",
		"enter-spire":               "踏入以太尖塔",
		"slay-sentinel":             "击败以太守卫",
		"collect-shards":            "收集以太碎片",
		"master-spire":              "尖塔征服者",
	}
	zhBotNames = map[string]string{
		"Vanguard AI": "先锋 AI",
		"Cleric AI":   "牧师 AI",
		"Arcanist AI": "秘术师 AI",
	}
)

func zhClass(cls data.ClassDef) string {
	if s, ok := zhClassNames[cls.ID]; ok {
		return s
	}
	return cls.Name
}

func zhRole(role string) string {
	if s, ok := zhRoleNames[strings.ToLower(role)]; ok {
		return s
	}
	return role
}

func zhSkill(sk data.SkillSlotDef) string {
	if s, ok := zhSkillNames[sk.ID]; ok {
		return s
	}
	return sk.Label
}

func zhName(raw string) string {
	if s, ok := zhEncounterNames[raw]; ok {
		return s
	}
	if s, ok := zhSkillLabels[raw]; ok {
		return s
	}
	if s, ok := zhItemDisplayNames[raw]; ok {
		return s
	}
	if s, ok := zhBotNames[raw]; ok {
		return s
	}
	return raw
}

func zhItemByID(bundle *data.Bundle, id string) string {
	if id == "" {
		return "空"
	}
	if s, ok := zhItemNames[id]; ok {
		return s
	}
	if bundle != nil && bundle.Items != nil {
		if def, ok := bundle.Items.Item(id); ok && def.Name != "" {
			return zhName(def.Name)
		}
	}
	return id
}

func zhQuestTitle(title string) string {
	if s, ok := zhQuestTitles[title]; ok {
		return s
	}
	return title
}

func zhMode(mode string) string {
	switch mode {
	case "local-server":
		return "本地权威服"
	case "custom":
		return "联机房间"
	case "":
		return "连接中"
	default:
		return mode
	}
}

func zhNotice(raw string) string {
	if raw == "" {
		return ""
	}
	switch raw {
	case "Gear already optimal":
		return "当前装备已是最佳"
	case "Returned to Sanctuary Hub":
		return "已返回圣殿主城"
	case "Need 10+ Aether Shards to forge":
		return "以太碎片不足（至少需要 10 个碎片锻造）"
	}
	if rest, ok := strings.CutPrefix(raw, "Forged "); ok {
		return "已锻造 " + zhName(rest)
	}
	if rest, ok := strings.CutPrefix(raw, "Equipped "); ok {
		if strings.HasSuffix(rest, " upgrade(s)") {
			n := strings.TrimSuffix(rest, " upgrade(s)")
			return fmt.Sprintf("已自动换装 %s 件提升装备", n)
		}
		return "已穿戴 " + zhName(rest)
	}
	if rest, ok := strings.CutPrefix(raw, "Entered "); ok {
		return "已进入 " + zhName(rest)
	}
	if rest, ok := strings.CutPrefix(raw, "Quest complete: "); ok {
		return "任务完成：" + zhQuestTitle(rest)
	}
	if rest, ok := strings.CutPrefix(raw, "Quest done + Loot: "); ok {
		return "任务完成 · 掉落：" + zhLootList(rest)
	}
	if rest, ok := strings.CutPrefix(raw, "Loot: "); ok {
		return "掉落：" + zhLootList(rest)
	}
	return raw
}

func zhLootList(list string) string {
	parts := strings.Split(list, ", ")
	for i, part := range parts {
		if idx := strings.Index(part, "x "); idx > 0 {
			parts[i] = part[:idx+1] + " " + zhName(part[idx+2:])
		} else {
			parts[i] = zhName(part)
		}
	}
	return strings.Join(parts, "、")
}

func zhChatText(text string, system bool) string {
	if !system {
		return text
	}
	// Translate server /roll broadcast: "<Name> rolls <N> (1-<M>)" -> "<Name> 掷出了 <N> 点 (1-<M>)"
	if idx := strings.Index(text, " rolls "); idx > 0 {
		who := text[:idx]
		rest := text[idx+len(" rolls "):]
		if sp := strings.IndexByte(rest, ' '); sp > 0 {
			return fmt.Sprintf("%s 掷出了 %s 点 %s", who, rest[:sp], rest[sp+1:])
		}
	}
	return text
}
