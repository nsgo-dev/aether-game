package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/nsgo/core"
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
		"shield-slam":       "圣盾猛击",
		"taunt-roar":        "怒吼嘲讽",
		"aegis-ward":        "圣佑壁垒",
		"disrupt-bash":      "破法重击",
		"radiant-bolt":      "圣光矢",
		"holy-mend":         "神圣愈合",
		"purify-pulse":      "净化脉冲",
		"sanctuary-barrier": "圣域庇护",
		"arcane-bolt":       "奥术飞弹",
		"solar-burn":        "炽阳灼烧",
		"frost-interrupt":     "法术反制",
		"starfall-burst":      "星辰坠落",
		"gale-shatter":        "风陨震击",
		"celestial-bastion":   "苍穹圣域",
		"radiant-bloom":       "圣泉绽放",
		"astral-benediction":  "星辉降临",
		"storm-nova":          "雷霆新星",
		"celestial-cataclysm": "天星陨落",
	}
	zhSkillLabels = map[string]string{
		"Shield Slam":         "圣盾猛击",
		"Taunt Roar":          "怒吼嘲讽",
		"Aegis Ward":          "圣佑壁垒",
		"Disrupt Bash":        "破法重击",
		"Radiant Bolt":        "圣光矢",
		"Holy Mend":           "神圣愈合",
		"Purify Pulse":        "净化脉冲",
		"Sanctuary":           "圣域庇护",
		"Arcane Bolt":         "奥术飞弹",
		"Solar Burn":          "炽阳灼烧",
		"Counterspell":        "法术反制",
		"Starfall":            "星辰坠落",
		"Gale Shatter":        "风陨震击",
		"Celestial Bastion":   "苍穹圣域",
		"Radiant Bloom":       "圣泉绽放",
		"Astral Benediction":  "星辉降临",
		"Storm Nova":          "雷霆新星",
		"Celestial Cataclysm": "天星陨落",
	}
	zhEncounterNames = map[string]string{
		"Aether Spire":          "以太尖塔",
		"Frostspire Sanctum":    "霜塔圣殿",
		"Astral Citadel":        "苍穹圣殿",
		"Aether Sentinel":       "以太守卫",
		"Glacial Sovereign":     "冰霜君主",
		"Astral Arbiter":        "天穹裁决者",
		"Frost Crystal":         "寒冰晶柱",
		"Astral Orb":            "星穹法球",
		"Solar Nova":            "炽阳新星",
		"Glacial Ring":          "极寒冰环",
		"Celestial Nova":        "天穹新星",
		"Void Bolt":             "虚空箭",
		"Cryo Resonance":        "霜寒共鸣",
		"Astral Judgment":       "苍穹裁决",
		"Aether Convergence":    "以太汇聚",
		"Frost Convergence":     "极霜汇聚",
		"Starlight Convergence": "星光汇聚",
	}
	zhItemNames = map[string]string{
		"aether-shard":       "以太碎片",
		"health-potion":      "生命药剂",
		"mana-potion":        "法力药剂",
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
		"astral-greatsword":  "苍穹圣剑",
		"astral-plate":           "星辰圣铠",
		"crown-of-eternity":      "永昼之冠",
		"starter-blade":          "风行短剑",
		"starter-cuirass":        "旅行者胸甲",
		"starter-charm":          "清风罗盘",
		"starlight-helm":         "星辉圣殿战盔",
		"crescent-pendant":       "苍蓝弦月吊坠",
		"lionheart-pauldrons":    "翠风狮纹护肩",
		"windwing-cloak":         "绯红风之翼披风",
		"moonsilk-shirt":         "月丝礼服衬衣",
		"aether-order-tabard":    "以太骑士团战袍",
		"mithril-bracers":        "秘银符文护腕",
		"dragonscale-gauntlets":  "龙鳞战意护手",
		"obsidian-belt":          "黑曜星石束带",
		"sanctum-greaves":        "深蓝圣殿护腿",
		"silverwing-boots":       "银翼追风战靴",
		"crimson-signet":         "炽红秘印之戒",
		"amethyst-band":          "紫晶星流指环",
		"phoenix-ember-charm":    "余烬凤羽护符",
		"astral-aegis-shield":    "星穹秘盾",
	}
	zhItemDisplayNames = map[string]string{
		"Aether Shard":       "以太碎片",
		"Health Potion":      "生命药剂",
		"Mana Potion":        "法力药剂",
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
		"Astral Greatsword":           "苍穹圣剑",
		"Windrunner Shortsword":       "风行短剑",
		"Wayfarer Brigandine":         "旅行者胸甲",
		"Breeze Compass":              "清风罗盘",
		"Crown of Starlight":          "星辉圣殿战盔",
		"Sapphire Crescent Pendant":   "苍蓝弦月吊坠",
		"Emerald Lionheart Pauldrons": "翠风狮纹护肩",
		"Crimson Windwing Cloak":      "绯红风之翼披风",
		"Moonsilk Formal Shirt":       "月丝礼服衬衣",
		"Tabard of the Aether Order":  "以太骑士团战袍",
		"Runed Mithril Bracers":       "秘银符文护腕",
		"Crimson Dragonscale Gauntlets": "龙鳞战意护手",
		"Obsidian Starstone Sash":     "黑曜星石束带",
		"Sanctum Azure Greaves":       "深蓝圣殿护腿",
		"Silverwing Striders":         "银翼追风战靴",
		"Ruby Signet of Valor":        "炽红秘印之戒",
		"Amethyst Starflow Band":      "紫晶星流指环",
		"Emberwing Feather":           "余烬凤羽护符",
		"Astral Bastion Buckler":      "星穹秘盾",
		"Astral Plate":       "星辰圣铠",
		"Crown of Eternity":  "永昼之冠",
	}
	zhItemDescs = map[string]string{
		"aether-shard":       "副本守护者凝结的以太结晶，可在锻造台定向打造史诗与 5★ 装备。",
		"health-potion":      "立即恢复 45% 最大生命值（快捷键 Q）。",
		"mana-potion":        "立即恢复 50% 最大法力值（快捷键 7）。",
		"skyward-blade":      "轻盈的疾风长剑，适合初探以太尖塔的冒险者。",
		"celestial-staff":    "共鸣星光的史诗法杖，兼顾生命、法力与法术强度。",
		"aether-relic-blade": "蕴含星辉之力的 5★ 圣遗武器，大幅提升输出与移速。",
		"knight-cuirass":     "西风骑士制式胸甲，稳固前排承伤能力。",
		"starweave-robe":     "星纱织就的史诗法袍，提供充沛法力与战力加成。",
		"aether-aegis-plate": "星穹合金锻造的 5★ 圣盾胸甲，极高生命与攻防兼备。",
		"windsong-signet":    "轻盈银戒，显著提升移动速度与敏捷走位。",
		"dawn-emblem":        "以太尖塔征服者专属 5★ 徽记，全面强化战斗属性。",
		"glacier-blade":      "霜塔圣殿淬炼的极寒利刃，锋芒凌厉。",
		"frostweave-mantle":  "冰晶丝线织成的史诗披风，高额生命与法力。",
		"sovereign-sigil":    "冰霜君主掉落的 5★ 寒霜纹章，顶级爆发饰品。",
		"astral-greatsword":  "苍穹圣殿星尘熔铸的终极 5★ 圣剑，拥有最高战力加成。",
		"astral-plate":       "天穹圣光加护的 5★ 圣铠，提供顶级生命与全属性。",
		"crown-of-eternity":  "击败天穹裁决者的 5★ 永昼王冠，全能巅峰饰品。",
	}
	zhQuestTitles = map[string]string{
		"Into the Aether Spire":          "踏入以太尖塔",
		"Enter the Aether Spire":         "踏入以太尖塔",
		"Silence the Sentinel":           "平息以太守卫",
		"Defeat the Aether Sentinel":     "击败以太守卫",
		"Master of the Spire":            "尖塔征服者",
		"Shatter the Frostspire":         "击碎霜塔圣殿",
		"The Sanctuary Forge":            "圣殿锻造初试",
		"Judgment of the Astral Citadel": "苍穹圣殿的裁决",
		"enter-spire":                    "踏入以太尖塔",
		"slay-sentinel":                  "平息以太守卫",
		"master-spire":                   "尖塔征服者",
		"conquer-frostspire":             "击碎霜塔圣殿",
		"forge-first-gear":               "圣殿锻造初试",
		"conquer-astral":                 "苍穹圣殿的裁决",
	}
	zhQuestDescs = map[string]string{
		"enter-spire":        "穿过圣殿主城北侧传送门，进入以太尖塔副本。",
		"slay-sentinel":      "击败以太守卫并收集以太碎片。",
		"master-spire":       "累计通关 3 次以太尖塔，赢取 5★ 晨曦徽记。",
		"conquer-frostspire": "进入霜塔圣殿并击败冰霜君主。",
		"forge-first-gear":   "累计收集 10 个以太碎片，在锻造台打造史诗装备。",
		"conquer-astral":     "挑战苍穹圣殿并战胜终极首领天穹裁决者。",
	}
	zhObjectiveText = map[string]string{
		"Enter the Aether Spire":       "进入以太尖塔",
		"Defeat Aether Sentinel":       "击败以太守卫",
		"Defeat Aether Sentinel (3x)":  "击败以太守卫 (3次)",
		"Collect Aether Shards":        "收集以太碎片",
		"Gather Aether Shards":         "收集以太碎片",
		"Defeat Glacial Sovereign":     "击败冰霜君主",
		"Defeat Astral Arbiter":        "击败天穹裁决者",
	}
	zhBotNames = map[string]string{
		"Noelle (AI)":  "诺艾尔 (AI)",
		"Barbara (AI)": "芭芭拉 (AI)",
		"Mona (AI)":    "莫娜 (AI)",
		"Vanguard AI":  "先锋 AI",
		"Cleric AI":    "牧师 AI",
		"Arcanist AI":  "秘术师 AI",
	}
	zhEquipSlotNames = [3]string{"武器", "防具", "饰品"}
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
		return "空槽位"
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

func zhItemDesc(bundle *data.Bundle, id string) string {
	if s, ok := zhItemDescs[id]; ok {
		return s
	}
	if bundle != nil && bundle.Items != nil {
		if def, ok := bundle.Items.Item(id); ok {
			return def.Description
		}
	}
	return ""
}

func zhItemRarity(bundle *data.Bundle, id string) (label string, border core.Color, bg core.Color) {
	if bundle == nil || bundle.Items == nil || id == "" {
		return "空", core.RGBA(0x475569, 0.55), core.RGBA(0x0f172a, 0.65)
	}
	def, ok := bundle.Items.Item(id)
	if !ok {
		return "普通", core.RGBA(0x64748b, 0.7), core.RGBA(0x1e293b, 0.8)
	}
	switch {
	case def.HasTag("legendary"):
		return "5★ 传说", core.RGB(0xf59e0b), core.RGBA(0x78350f, 0.45)
	case def.HasTag("epic"):
		return "4★ 史诗", core.RGB(0xa855f7), core.RGBA(0x581c87, 0.42)
	case def.HasTag("rare"):
		return "3★ 精良", core.RGB(0x38bdf8), core.RGBA(0x0c4a6e, 0.42)
	case def.HasTag("uncommon"):
		return "2★ 优秀", core.RGB(0x22c55e), core.RGBA(0x064e3b, 0.40)
	default:
		return "材料", core.RGB(0x34d399), core.RGBA(0x064e3b, 0.40)
	}
}

func zhSlotGlyph(bundle *data.Bundle, id string) string {
	if bundle == nil || bundle.Items == nil || id == "" {
		return "·"
	}
	def, ok := bundle.Items.Item(id)
	if !ok {
		return "物"
	}
	switch def.Equip {
	case "weapon":
		return "武"
	case "armor":
		return "甲"
	case "trinket":
		return "饰"
	default:
		return "晶"
	}
}

func zhQuestTitle(title string) string {
	if s, ok := zhQuestTitles[title]; ok {
		return s
	}
	return title
}

func zhQuestSummary(summary string) string {
	parts := strings.Split(summary, " · ")
	for i, part := range parts {
		for en, zh := range zhObjectiveText {
			if strings.HasPrefix(part, en) {
				part = zh + strings.TrimPrefix(part, en)
				break
			}
		}
		parts[i] = part
	}
	return strings.Join(parts, " · ")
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
	case "Need more Gold or Aether Shards to enhance":
		return "金币或以太碎片不足，无法强化"
	case "No available talent points":
		return "没有可用的天赋点（升级可获得）"
	case "Talents reset":
		return "已重置本职业全部天赋点"
	case "Not enough Gold":
		return "金币不足"
	case "Waypoint not yet unlocked":
		return "该传送锚点尚未解锁"
	case "Used Health Potion":
		return "饮用了生命药剂"
	case "Used Mana Potion":
		return "饮用了法力药剂"
	}
	if rest, ok := strings.CutPrefix(raw, "Purchased "); ok {
		return "已购买 " + zhName(rest)
	}
	if rest, ok := strings.CutPrefix(raw, "Learned "); ok {
		return "已研习天赋：" + rest
	}
	if rest, ok := strings.CutPrefix(raw, "Enhanced slot "); ok {
		return "装备槽位已强化至 " + rest
	}
	if rest, ok := strings.CutPrefix(raw, "Teleported to "); ok {
		return "已传送至 " + rest
	}
	if rest, ok := strings.CutPrefix(raw, "Unlocked "); ok {
		return "已解锁传送锚点：" + rest
	}
	if rest, ok := strings.CutPrefix(raw, "Difficulty: "); ok {
		return "副本难度已切换为：" + zhDifficulty(rest)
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
	if rest, ok := strings.CutPrefix(raw, "Unequipped "); ok {
		return "已卸下 " + zhName(rest)
	}
	if raw == "Bag is full" {
		return "背包已满，无法卸下装备"
	}
	if raw == "Used Health Potion" {
		return "已使用 生命药剂"
	}
	if raw == "Used Mana Potion" {
		return "已使用 法力药剂"
	}
	if raw == "Health is already full" {
		return "生命值已满，无需使用"
	}
	if raw == "Mana is already full" {
		return "法力值已满，无需使用"
	}
	if raw == "Open Forge tab to craft" {
		return "请在「锻造」页使用以太碎片"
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
	if idx := strings.Index(text, " rolls "); idx > 0 {
		who := text[:idx]
		rest := text[idx+len(" rolls "):]
		if sp := strings.IndexByte(rest, ' '); sp > 0 {
			return fmt.Sprintf("%s 掷出了 %s 点 %s", who, rest[:sp], rest[sp+1:])
		}
	}
	if strings.HasSuffix(text, " is ready for combat!") {
		return strings.TrimSuffix(text, " is ready for combat!") + " 已做好战斗准备！"
	}
	return text
}

func zhDifficulty(name string) string {
	switch name {
	case "Heroic":
		return "英雄"
	case "Mythic":
		return "史诗"
	default:
		return "普通"
	}
}

func zhDifficultyByID(d uint8) string {
	switch d {
	case 1:
		return "英雄"
	case 2:
		return "史诗"
	default:
		return "普通"
	}
}

func zhElementBadge(elem uint8) string {
	switch elem {
	case 1:
		return " [火]"
	case 2:
		return " [冰]"
	case 3:
		return " [雷]"
	case 4:
		return " [风]"
	default:
		return ""
	}
}
