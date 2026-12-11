package main

import (
	"sync"
	"unicode"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// Data-table text in both locales. The YAML tables carry one language per field (items, skills, encounters and the Spire quests in English; talents and the later quests in Chinese); registerDataLocale fills the locale tables from the data in its own language and from the translation tables below for the other, so every data key resolves in zh-CN and en. TestEveryDataTableKeyHasBothLocales enforces it.

var dataLocaleOnce sync.Once

// registerDataLocale registers the data-derived locale tables for b once per process; the app calls it after loading its bundle.
func registerDataLocale(b *data.Bundle) {
	if b == nil {
		return
	}
	dataLocaleOnce.Do(func() { registerDataLocaleTables(b) })
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func registerDataLocaleTables(b *data.Bundle) {
	zh := map[string]string{}
	en := map[string]string{}
	// Items: English names and descriptions come from items.yaml; the zh-CN tables are hand-written in i18n.go and itemization_i18n.go.
	if b.Items != nil {
		for _, def := range b.Items.Items() {
			en["item."+def.ID] = def.Name
			en["itemname."+def.Name] = def.Name
			if def.Description != "" {
				en["itemdesc."+def.ID] = def.Description
			}
		}
	}
	// Skills, classes and encounters are English in the data; Chinese lives in i18n.go.
	for _, cls := range b.Classes.Classes {
		for _, sk := range cls.Skills {
			en["skill."+sk.ID] = sk.Label
			en["skilllabel."+sk.Label] = sk.Label
		}
	}
	for _, enc := range b.Encounters.Encounters {
		en["encounter."+enc.Name] = enc.Name
		if enc.BossName != "" {
			en["encounter."+enc.BossName] = enc.BossName
		}
	}
	// Talents are Chinese in talents.yaml.
	for _, cls := range b.Classes.Classes {
		for _, tal := range b.TalentsForClass(cls.ID) {
			zh["talent."+tal.ID] = tal.Name
			zh["talentdesc."+tal.ID] = tal.Description
			if t, ok := enTalents[tal.ID]; ok {
				en["talent."+tal.ID] = t[0]
				en["talentdesc."+tal.ID] = t[1]
			}
		}
	}
	// Quests: titles key by the data title, descriptions by quest ID, objectives by their data text.
	if b.Quests != nil {
		for _, q := range b.Quests.Quests {
			if hasHan(q.Title) {
				zh["questtitle."+q.Title] = q.Title
			} else {
				en["questtitle."+q.Title] = q.Title
			}
			if hasHan(q.Description) {
				zh["questdesc."+q.ID] = q.Description
				if d, ok := enQuestDescs[q.ID]; ok {
					en["questdesc."+q.ID] = d
				}
			} else if q.Description != "" {
				en["questdesc."+q.ID] = q.Description
			}
			for _, o := range q.Objectives {
				if o.Text == "" {
					continue
				}
				if hasHan(o.Text) {
					zh["objective."+o.Text] = o.Text
					if t, ok := enObjectiveText[o.Text]; ok {
						en["objective."+o.Text] = t
					}
				} else {
					en["objective."+o.Text] = o.Text
				}
			}
		}
	}
	RegisterLocaleStrings(localeZhCN, zh)
	RegisterLocaleStrings(localeEn, en)
}

// biomeName is the localized name of a world biome key.
func biomeName(key string) string {
	if s, ok := lookupLocale("biome", key); ok {
		return s
	}
	return key
}

func init() {
	zh := map[string]string{}
	for _, b := range world.Biomes {
		zh["biome."+b.Key] = b.Name
	}
	RegisterLocaleStrings(localeZhCN, zh)
	RegisterLocaleStrings(localeEn, map[string]string{
		"biome.windrise":         "Windrise Plains",
		"biome.dragonfrost":      "Dragonfrost Peaks",
		"biome.amber-canyon":     "Amber Canyon",
		"biome.emerald-wetlands": "Emerald Wetlands",
	})

	// The legacy encounter-mechanic and quest-title tables are keyed by the English text the server sends, which is already the en text; the quest-ID keys get their English titles.
	en := map[string]string{
		"questtitle.enter-spire":        "Into the Aether Spire",
		"questtitle.slay-sentinel":      "Silence the Sentinel",
		"questtitle.master-spire":       "Master of the Spire",
		"questtitle.conquer-frostspire": "Shatter the Frostspire",
		"questtitle.forge-first-gear":   "The Sanctuary Forge",
		"questtitle.conquer-astral":     "Judgment of the Astral Citadel",
	}
	for ns, tbl := range map[string]map[string]string{"encounter": zhEncounterNames, "questtitle": zhQuestTitles} {
		for k := range tbl {
			// Display text starts with a capital letter; lower-case keys are IDs.
			if !hasHan(k) && k != "" && unicode.IsUpper(rune(k[0])) {
				en[ns+"."+k] = k
			}
		}
	}
	RegisterLocaleStrings(localeEn, en)
}

// enTalents holds the English name and description of every talent in talents.yaml.
var enTalents = map[string][2]string{
	"van-bulwark":        {"Ironwall Mastery", "+35 maximum health per rank."},
	"van-shield-mastery": {"Aegis Reinforcement", "+8% damage reduction and shield strength per rank."},
	"van-unbreakable":    {"Unbreakable Bulwark", "6% shorter skill cooldowns per rank."},
	"van-vengeance":      {"Vengeful Resolve", "+9% skill damage and threat per rank."},
	"van-precision":      {"Armor Breaker", "+5% critical strike chance per rank."},
	"van-thunder":        {"Thunderclap", "+12% elemental reaction damage per rank."},
	"clr-radiance":       {"Radiant Amplification", "+10% healing per rank."},
	"clr-wellspring":     {"Wellspring of Mana", "+25 maximum mana and +20 health per rank."},
	"clr-swift-prayer":   {"Swift Prayer", "7% shorter skill cooldowns per rank."},
	"clr-judgment":       {"Blazing Judgment", "+10% damage per rank."},
	"clr-sacred-crit":    {"Dawn Insight", "+6% critical strike chance (damage and healing) per rank."},
	"clr-resonance":      {"Holy Resonance", "+14% elemental reaction damage per rank."},
	"arc-astral-power":   {"Astral Amplification", "+9% spell damage per rank."},
	"arc-arcane-crit":    {"Arcane Insight", "+6% critical strike chance per rank."},
	"arc-haste":          {"Rapid Incantation", "7% shorter skill cooldowns per rank."},
	"arc-mastery":        {"Elemental Mastery", "+15% elemental reaction multiplier per rank."},
	"arc-reservoir":      {"Starsea Reservoir", "+30 maximum mana and +20 health per rank."},
	"arc-overload":       {"Stellar Overload", "+8% damage and +4% critical strike chance per rank."},
}

// enQuestDescs translates the Chinese quest descriptions of quests.yaml, by quest ID.
var enQuestDescs = map[string]string{
	"side-trainer-visit":      "Visit Elsa, the class mentor at Dawnharbor, learn about your specialization and train a skill or receive a battle blessing once.",
	"side-merchant-supply":    "Buy 2 travel supplies from Liora the trader and open 1 treasure chest in the Windrise wilds.",
	"side-wind-skyseeds":      "Explore the cliffs and lakeshores of the Windrise Plains and collect 2 scattered Skyseeds to permanently raise your stamina.",
	"side-blacksmith-mastery": "Enhance or enchant any gear slot twice at the Sanctuary Forge and feel the power of starlight craft.",
	"daily-wild-patrol":       "Help the Sanctuary patrol clear the restless wild monsters around Dawnharbor and keep the roads safe.",
	"daily-treasure-hunt":     "Patrol the continent and open 1 treasure chest or activate 1 waypoint.",
	"daily-dungeon-run":       "Challenge any Sanctuary dungeon, alone or with a party, and defeat its final boss.",
	"daily-social-bond":       "Complete 1 guild daily check-in or send a starlight gift to an online friend.",
	"weekly-dungeon-master":   "Defeat Sanctuary dungeon bosses 3 times this week (random or chosen dungeons) to earn Star Diamonds and plenty of gold.",
	"weekly-wild-slayer":      "Defeat 12 wild monsters across the four regions of the continent this week to hold back the abyssal corruption.",
	"weekly-gear-forger":      "Enhance, enchant, socket or shard-forge gear 3 times this week to perfect your loadout.",
	"world-windrise-elites":   "Ruin patrols and void warlocks gather at the ancient ruins and high cliffs of the Windrise Plains. Defeat 2 of these elites.",
	"world-dragonfrost-boss":  "The world boss Dragonfrost Wyrm Guardian has appeared deep in the Dragonfrost Peaks. Slay it on the frozen heights and claim the Frostweave Mantle.",
	"world-amber-colossus":    "The Amber Colossus has awakened on the red-rock battlefield of Amber Canyon. Lead the power of starlight to subdue it.",
	"side-frost-expedition":   "Elena the Star Herald sends you deep into the Dragonfrost Peaks: drive back the void frost warlocks and frost-crystal ruin golems, and bring back 6 star-iron ores to reinforce the Sanctuary ward.",
	"side-amber-sentinels":    "Second leg of the expedition: ruin sentinels and thunder sentries patrol Amber Canyon day and night. Defeat them and the amber void pyromancer to uncover the secret of the red-rock battlefield.",
	"side-wetland-temple":     "Final leg of the expedition: tidal monsters pour out of the sunken temple in the Emerald Wetlands. Defeat the lakeshore wanderer, the temple priest and the tidal elite, then catch 4 glacier silverfish as an offering.",
	"weekly-abyssal-sanctum":  "Lead a ten-player raid into the Abyssal Sanctum this week and defeat the Abyssal Warden, the Frostfire Twins and the Eclipse Emperor in turn.",
	"main-01-awakening":       "The Sanctuary ward trembled three times in the night. Elena the Star Herald waits for you in the quest hall; she says the aether is splitting open deep beneath the continent.",
	"main-02-rim-patrol":      "Slimes beyond the ward, maddened by the rift, are battering the Sanctuary border. Calm the three disturbances to the north and east, then report to Rhine, the patrol captain.",
	"main-03-windcliff":       "Rhine saw a pillar of light toward the high cliffs where none should be. Climb to the Windcliff waypoint and find Vera, the plains ranger at the outpost.",
	"main-04-ruin-echo":       "Vera tracked an elite guardian in the ancient ruins whose core is draining aether from the rift. Defeat it and bring back the scattered Aether Shards.",
	"main-05-spire-whisper":   "The shards point to the Aether Spire. Its guardian has been corrupted by the rift: enter the dungeon, put it to rest and report to Easter, the dungeon guide.",
	"main-06-frost-road":      "Easter read a direction from the guardian's remains: the Dragonfrost Peaks to the northwest. Reach the obelisk on the snowfield and find Berg, the frost warden.",
	"main-07-frost-heart":     "Berg's outpost is surrounded by void frost warlocks and ruin golems. Drive them back and collect the Aether Shards crystallized inside them.",
	"main-08-frostspire":      "The ice core resonates from the Frostspire Sanctum. Enter it, defeat the Glacial Sovereign and bring its frost seal to the dungeon guide.",
	"main-09-amber-trail":     "The frost seal bears ancient Amber Canyon script. Travel to the canyon obelisk and ask Selene, the archaeologist, to read it.",
	"main-10-colossus-runes":  "Selene needs rune fragments from the ruin sentinels and pyromancers to piece the inscription together. Defeat the three guardians in the canyon.",
	"main-11-tide-temple":     "The inscription points to a temple sunk in the southern wetlands. Go to the Emerald Temple obelisk and meet Neo, the temple keeper.",
	"main-12-sunken-seal":     "The temple seal was torn open by the priest and the tidal elite. Defeat the wanderer, the priest and the elite so Neo can seal the temple again.",
	"main-13-astral-judgment": "As the seal falls, the aether of every rift rushes toward the Astral Citadel. Enter it and defeat the Astral Arbiter.",
	"main-14-eclipse-end":     "With the Arbiter fallen, the source of the rift is revealed: the Eclipse Emperor in the Abyssal Sanctum. Gather a ten-player raid, defeat it and return to the Star Herald.",
	"side-ranger-supplies":    "Vera's outpost lacks meat for the winter, and a frost warlock below the cliffs harries the hunting grounds. Hunt game, then drive the warlock away.",
	"side-windmill-updraft":   "The patrol captain wants to know whether two wind currents are still stable. Fly into the Windcliff current and then the Emerald Lake current.",
	"daily-herb-gather":       "The Sanctuary infirmary needs fresh dawnherb every day. Gather herbs and check the ancient ruins wind current on the way.",
	"side-starlit-ridge":      "The Starlit Ridge guardian watches over an old chest. Defeat the guardian and find the Starlit Ridge treasure.",
	"side-frost-scout":        "Elena needs a sealed letter delivered to Berg on the snowfield. On the way, check whether monsters have disturbed the chest at the snowfield entrance.",
	"daily-frost-hunt":        "Frost slimes breed too fast on the snowfield; Berg needs hands every day to keep their numbers down.",
	"side-frost-summit":       "A bell-like echo rings from the Frostpeak summit. Climb to the summit waypoint, then find the summit cache.",
	"side-frost-lantern":      "The outpost's ice lanterns burn silverfish oil. Catch a glacier silverfish, then visit the ice valley wind current to confirm the lighthouse bearing.",
	"weekly-peak-vigil":       "Each week when the frost wyrm guardian wakes, Berg calls for adventurers. Slay the wyrm and hold back the snowfield's ruin golems.",
	"side-amber-notes":        "Selene left a field notebook in Dawnharbor. Bring it to her and check the chest at the canyon's stone gate.",
	"daily-amber-watch":       "Blazing fire slimes swarm the old road every afternoon. Clear two of them, then survey the canyon from the cliff wind current.",
	"side-amber-relics":       "Selene marked a relic pit on the terrace at the end of the old road. Follow the red-rock road to the Danxia terrace.",
	"weekly-canyon-purge":     "The Amber Colossus re-forms every week. Defeat the colossus and two pyromancers so Selene's dig team can work safely for a week.",
	"side-amber-gate":         "Colossus fragments lie scattered beside the chest on the red-rock battlefield. Find the chest and collect Aether Shards from canyon monsters.",
	"side-wet-herbalist":      "Neo needs dawnherb to brew a tide-warding draught. Gather herbs and hand them to the temple keeper yourself.",
	"side-wet-isle":           "The chest on the lake isle once served as a fishermen's beacon. Swim to the Azure Lake isle and make sure the beacon is still there.",
	"daily-wetland-patrol":    "Thunder slimes and ruin wanderers roam near the piers every day. Patrol the wetlands and drive them back to the water's edge.",
	"side-wet-lighthouse":     "The south-shore lighthouse and the emerald wooden bridge are the wetlands' two landmarks. Walk the shore and check both chests.",
	"world-wetland-tide":      "The temple's tidal elite re-forms on the temple steps every day. Neo has posted a bounty for it.",
	"weekly-tide-warden":      "Each week's spring tide pushes the temple seal to its limit. Defeat the elite and the priest, and light a signal for Neo in the temple wind current.",
}

// enObjectiveText translates the Chinese objective texts of quests.yaml, by their Chinese text.
var enObjectiveText = map[string]string{
	"与职业导师·艾尔莎对话":     "Talk to Elsa, the class mentor",
	"在职业导师处进修技能或接受赐福": "Train a skill or receive a blessing from the class mentor",
	"在补给商店购买物品":       "Buy items at the supply shop",
	"开启野外宝箱":          "Open a treasure chest in the wild",
	"收集野外灵种":          "Collect Skyseeds in the wild",
	"强化、附魔或锻造装备":      "Enhance, enchant or forge gear",
	"击败任意野外魔物":        "Defeat any wild monster",
	"开启野外宝箱或解锁锚点":     "Open a chest or unlock a waypoint",
	"击败任意副本首领":        "Defeat any dungeon boss",
	"完成公会签到或好友赠礼":     "Check in with your guild or send a friend a gift",
	"本周击败副本首领":        "Defeat dungeon bosses this week",
	"击败大陆野外魔物":        "Defeat wild monsters on the continent",
	"精炼或锻造装备":         "Refine or forge gear",
	"击败古迹哨卫/虚渊术士/精英":  "Defeat ruin sentinels, void warlocks or elites",
	"讨伐世界首领·龙脊霜龙守卫":   "Slay the world boss: Dragonfrost Wyrm Guardian",
	"讨伐世界首领·琥珀古岩巨像":   "Slay the world boss: Amber Colossus",
	"击败龙脊虚渊霜术士":       "Defeat Dragonfrost void frost warlocks",
	"击败霜晶遗迹重机":        "Defeat frost-crystal ruin golems",
	"采集星铁矿石":          "Mine star-iron ore",
	"击败赤岩古迹哨卫":        "Defeat red-rock ruin sentinels",
	"击败丹霞雷霆哨兵":        "Defeat Danxia thunder sentries",
	"击败琥珀虚渊炎术士":       "Defeat amber void pyromancers",
	"击败湖畔遗迹巡行者":       "Defeat lakeshore ruin wanderers",
	"击败沉没神庙祭司":        "Defeat sunken temple priests",
	"击败神庙潮汐精英":        "Defeat the temple tidal elite",
	"钓起冰川银鱼":          "Catch glacier silverfish",
	"击败深渊守门者·墨洛克":     "Defeat Morlock, the Abyssal Warden",
	"击败霜焰双子":          "Defeat the Frostfire Twins",
	"击败蚀星主宰·阿斯特拉":     "Defeat Astra, the Eclipse Emperor",
	"与星谕使者·艾琳娜交谈":     "Talk to Elena the Star Herald",
	"平息北东侧的风史莱姆":      "Calm the wind slimes to the northeast",
	"平息北西侧的冰史莱姆":      "Calm the frost slimes to the northwest",
	"平息东侧的火史莱姆":       "Calm the fire slimes to the east",
	"抵达风起高崖锚点":        "Reach the Windcliff waypoint",
	"与草原巡林人·薇拉交谈":     "Talk to Vera, the plains ranger",
	"抵达古代遗迹锚点":        "Reach the Ancient Ruins waypoint",
	"击败翡翠遗迹精英":        "Defeat the emerald ruin elite",
	"收集遗迹精英掉落的以太碎片":   "Collect Aether Shards dropped by the ruin elite",
	"进入以太尖塔":          "Enter the Aether Spire",
	"击败以太守卫":          "Defeat the Aether Sentinel",
	"抵达龙脊雪原以太方尖碑":     "Reach the Dragonfrost aether obelisk",
	"与霜境守望者·伯格交谈":     "Talk to Berg, the frost warden",
	"收集雪原魔物掉落的以太碎片":   "Collect Aether Shards dropped by snowfield monsters",
	"击败冰霜君主":          "Defeat the Glacial Sovereign",
	"抵达琥珀峡谷以太方尖碑":     "Reach the Amber Canyon aether obelisk",
	"与峡谷考古学者·赛琳交谈":    "Talk to Selene, the canyon archaeologist",
	"抵达翡翠神庙以太方尖碑":     "Reach the Emerald Temple aether obelisk",
	"与湖泽神庙守护者·奈欧交谈":   "Talk to Neo, the wetland temple keeper",
	"击败天穹裁决者":         "Defeat the Astral Arbiter",
	"在苍风猎场采集霜原兽肉":     "Gather frostland game in the Azure Wind hunting grounds",
	"击败虚渊霜术士":         "Defeat the void frost warlock",
	"进入风起高崖风场":        "Enter the Windcliff wind current",
	"进入翡翠湖风场":         "Enter the Emerald Lake wind current",
	"采集晨曦草":           "Gather dawnherb",
	"查看古代遗迹风场":        "Check the Ancient Ruins wind current",
	"击败星岭守卫":          "Defeat the Starlit Ridge guardian",
	"找到星辉岭秘宝":         "Find the Starlit Ridge treasure",
	"查看雪原入口宝箱":        "Check the chest at the snowfield entrance",
	"把密信交给霜境守望者·伯格":   "Deliver the letter to Berg, the frost warden",
	"击败极寒冰史莱姆":        "Defeat glacial frost slimes",
	"击败雪原冰史莱姆":        "Defeat snowfield frost slimes",
	"抵达寒霜峰顶锚点":        "Reach the Frostpeak summit waypoint",
	"找到极寒峰顶秘藏":        "Find the Frostpeak summit cache",
	"进入龙脊冰谷风场":        "Enter the Dragonfrost ice valley wind current",
	"讨伐龙脊霜龙守卫":        "Slay the Dragonfrost Wyrm Guardian",
	"查看琥珀石门宝箱":        "Check the chest at the amber stone gate",
	"把笔记交给峡谷考古学者·赛琳":  "Give the notebook to Selene, the canyon archaeologist",
	"击败炽岩火史莱姆":        "Defeat blazing fire slimes",
	"登上琥珀绝壁风场":        "Ride the Amber cliff wind current",
	"抵达赤岩古道锚点":        "Reach the red-rock road waypoint",
	"找到丹霞高台宝箱":        "Find the chest on the Danxia terrace",
	"讨伐琥珀古岩巨像":        "Slay the Amber Colossus",
	"找到赤岩古战场宝箱":       "Find the chest on the red-rock battlefield",
	"收集峡谷魔物掉落的以太碎片":   "Collect Aether Shards dropped by canyon monsters",
	"把草药交给湖泽神庙守护者·奈欧": "Give the herbs to Neo, the wetland temple keeper",
	"抵达碧波湖心岛宝箱":       "Reach the chest on the Azure Lake isle",
	"击败泽地雷史莱姆":        "Defeat marsh thunder slimes",
	"抵达南岸灯塔":          "Reach the south-shore lighthouse",
	"抵达翡翠木桥":          "Reach the emerald wooden bridge",
	"讨伐神庙潮汐精英":        "Slay the temple tidal elite",
	"进入沉没神庙风场":        "Enter the sunken temple wind current",
}
