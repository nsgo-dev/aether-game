package main

// Help panel, guide and controller command menu strings. A guide line's %s placeholders are filled with the live control of the actions listed in helpGuides, so the guides follow rebinding and the active device.
func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"help.title":        "帮助与指南",
		"help.subtitle":     "当前键位、手柄按键与玩法指南 · 按 %s 打开或关闭",
		"help.tab.controls": "键位",
		"help.tab.combat":   "战斗",
		"help.tab.dungeons": "副本",
		"help.tab.prof":     "专业",
		"help.tab.social":   "社交",
		"help.col.action":   "操作",
		"help.col.keyboard": "键盘",
		"help.col.pad":      "手柄",
		"help.cat.basic":    "基础",
		"help.cat.bar":      "动作条",
		"help.cat.action":   "行动",
		"help.cat.ui":       "界面",
		"help.rebind":       "在 设置 › 操作 中重新绑定任意按键，这里会即时更新。",

		"help.combat.1": "%s 是普攻：连按三次打出三段连击，第三段为强力终结技。",
		"help.combat.2": "%s 与 %s 是核心战技和奥义爆发；奥义需要元素能量攒满 100 点，命中敌人会充能。",
		"help.combat.3": "不同元素先后命中同一目标会触发反应：火 + 冰「蒸爆」、火 + 雷「闪燃」、冰 + 雷「脆雷」、风 + 任意元素「风散」。",
		"help.combat.4": "首领读条时用 %s 打断；地面出现红色预警圈时按 %s 闪避，闪避期间无敌但消耗体力。",
		"help.combat.5": "%s 切换目标，%s 设为焦点目标；生命与法力药水分别是 %s 和 %s。",
		"help.combat.6": "倒地后可等待队友复活，或点击「释放灵魂」在最近的已解锁传送锚点复活。",

		"help.dungeons.1": "晨曦港的三座传送门通往以太尖塔、寒霜圣殿与星陨圣殿，走近按 %s 打开秘境面板。",
		"help.dungeons.2": "用 %s 打开队伍查找器，选择职责（坦克 / 治疗 / 输出）自动匹配五人地下城或十人团队副本。",
		"help.dungeons.3": "难度分普通、英雄与史诗；史诗秘境用秘境钥石开启，词缀每周轮换，限时通关可升级钥石。",
		"help.dungeons.4": "团队副本每位首领每周只能获得一次战利品，进度锁在每周重置时间刷新，副本进度页显示倒计时。",
		"help.dungeons.5": "首领掉落的装备由队伍掷骰分配：职业可用时选「需求」，否则「贪婪」或「放弃」。",
		"help.dungeons.6": "全队阵亡后按 %s 重新挑战当前首领。",

		"help.prof.1": "大世界的矿脉、草药、钓点与灵材会显示在小地图上，走近按 %s 采集。",
		"help.prof.2": "采集点被采完后会逐渐刷新；专业工坊里每天可手动刷新一次全部资源点（UTC 0 点重置）。",
		"help.prof.3": "用 %s 打开专业工坊，在炼金、锻造、工程、烹饪与魔导制造中消耗材料制作物品，可一次制作 1、3 或 5 件。",
		"help.prof.4": "用 %s 打开背包，可以强化装备（+0 到 +10）、在锻造台重铸，或按 %s 快速锻造。",
		"help.prof.5": "多余的材料可以在拍卖行（%s）寄售，或寄信给好友。",

		"help.social.1": "按 %s 打开聊天，输入文字发送到当前频道；/help 会列出全部聊天指令。",
		"help.social.2": "常用指令：/p 队伍、/world 世界、/w <名字> 私聊、/g 公会、/roll 掷骰、/ready 就位确认、/leader 转让队长。",
		"help.social.3": "好友与组队：/friend add <名字>、/invite <名字>、/accept 接受邀请、/duel <名字> 发起决斗，也可以在好友面板（%s）操作。",
		"help.social.4": "公会：/guild create <名称> 创建、/guild invite <名字> 邀请、/guild notice <内容> 设置公告，公会面板为 %s。",
		"help.social.5": "遇到骚扰或作弊可以用 /report <名字> <原因> 举报，或在好友列表的菜单里举报。",

		"padmenu.title":    "指令菜单",
		"padmenu.subtitle": "%s 选择 · %s 返回 · %s / %s 切换分页",
		"padmenu.held":     "保持中",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"keybind.help": "Help & guides",

		"help.title":        "Help & Guides",
		"help.subtitle":     "Current key bindings, controller buttons and play guides · %s opens or closes",
		"help.tab.controls": "Controls",
		"help.tab.combat":   "Combat",
		"help.tab.dungeons": "Dungeons",
		"help.tab.prof":     "Professions",
		"help.tab.social":   "Social",
		"help.col.action":   "Action",
		"help.col.keyboard": "Keyboard",
		"help.col.pad":      "Controller",
		"help.cat.basic":    "Basics",
		"help.cat.bar":      "Action bar",
		"help.cat.action":   "Actions",
		"help.cat.ui":       "Interface",
		"help.rebind":       "Rebind any key under Settings › Controls; this list updates at once.",

		"help.combat.1": "%s is your basic attack: press it three times for a three-hit combo whose third hit is a heavy finisher.",
		"help.combat.2": "%s and %s are your core skill and your burst; the burst needs 100 elemental energy, which your hits build up.",
		"help.combat.3": "Two different elements on one target trigger a reaction: Ember + Frost Steamburst, Ember + Storm Flashfire, Frost + Storm Brittlecharge, Gale + any element Galespread.",
		"help.combat.4": "Interrupt a boss cast with %s; when a red warning circle appears, dodge with %s, which makes you invulnerable for a moment and costs stamina.",
		"help.combat.5": "%s cycles targets and %s sets a focus target; health and mana potions are %s and %s.",
		"help.combat.6": "When you fall, wait for a party member to revive you or press Release Spirit to return at the nearest unlocked waypoint.",

		"help.dungeons.1": "The three portals in Sanctuary Town lead to the Aether Spire, the Frostspire Sanctum and the Astral Citadel; walk up and press %s to open the dungeon panel.",
		"help.dungeons.2": "Press %s for the Group Finder: pick your roles (tank, healer, damage) to be matched into a five-player dungeon or a ten-player raid.",
		"help.dungeons.3": "Difficulties are Normal, Heroic and Mythic; Mythic Ascent dungeons open with a keystone, their affixes rotate every week, and a timed clear upgrades the key.",
		"help.dungeons.4": "Each raid boss gives loot once per week; lockouts refresh at the weekly reset, counted down on the Instance Progress tab.",
		"help.dungeons.5": "Boss gear is shared out by party rolls: choose Need when your class can use it, otherwise Greed or Pass.",
		"help.dungeons.6": "After a wipe, press %s to retry the boss.",

		"help.prof.1": "Ore veins, herbs, fishing spots and spirit materials show on the minimap; walk up and press %s to gather.",
		"help.prof.2": "Harvested nodes grow back over time, and the Professions workshop lets you refresh every node once a day (reset at 00:00 UTC).",
		"help.prof.3": "Press %s for the Professions workshop: craft alchemy, smithing, engineering, cooking and arcane goods from materials, 1, 3 or 5 at a time.",
		"help.prof.4": "Press %s for your bag to enhance gear (+0 to +10) or reforge it at the forge, or press %s to craft quickly.",
		"help.prof.5": "Sell spare materials on the Auction House (%s) or mail them to friends.",

		"help.social.1": "Press %s to chat in the current channel; /help lists every chat command.",
		"help.social.2": "Common commands: /p party, /world world, /w <name> whisper, /g guild, /roll, /ready ready check, /leader pass leadership.",
		"help.social.3": "Friends and groups: /friend add <name>, /invite <name>, /accept an invite, /duel <name>, or use the Friends panel (%s).",
		"help.social.4": "Guilds: /guild create <name>, /guild invite <name>, /guild notice <text>; the Guild panel is %s.",
		"help.social.5": "Report harassment or cheating with /report <name> <reason>, or from the menu on a friend row.",

		"padmenu.title":    "Command Menu",
		"padmenu.subtitle": "%s select · %s back · %s / %s switch tabs",
		"padmenu.held":     "Held",
	})
}

// helpGuideLine is one guide paragraph: its locale key and the actions whose live controls fill its %s placeholders, in order.
type helpGuideLine struct {
	key     string
	actions []string
}

// helpGuides are the four guides of the help panel, in tab order after the key binding list.
var helpGuides = []struct {
	tabKey string
	lines  []helpGuideLine
}{
	{"help.tab.combat", []helpGuideLine{
		{"help.combat.1", []string{"skill1"}},
		{"help.combat.2", []string{"skill2", "skill6"}},
		{"help.combat.3", nil},
		{"help.combat.4", []string{"skill4", "dash"}},
		{"help.combat.5", []string{"target", "focus", "use_hp", "use_mp"}},
		{"help.combat.6", nil},
	}},
	{"help.tab.dungeons", []helpGuideLine{
		{"help.dungeons.1", []string{"interact"}},
		{"help.dungeons.2", []string{"lfg"}},
		{"help.dungeons.3", nil},
		{"help.dungeons.4", nil},
		{"help.dungeons.5", nil},
		{"help.dungeons.6", []string{"restart"}},
	}},
	{"help.tab.prof", []helpGuideLine{
		{"help.prof.1", []string{"interact"}},
		{"help.prof.2", nil},
		{"help.prof.3", []string{"professions"}},
		{"help.prof.4", []string{"bag", "craft"}},
		{"help.prof.5", []string{"auction"}},
	}},
	{"help.tab.social", []helpGuideLine{
		{"help.social.1", []string{"chat"}},
		{"help.social.2", nil},
		{"help.social.3", []string{"social"}},
		{"help.social.4", []string{"guild"}},
		{"help.social.5", nil},
	}},
}

// helpCategoryKeys maps a key binding category of rebindableKeybinds to its heading in the help panel.
var helpCategoryKeys = map[string]string{
	"动作条": "help.cat.bar",
	"行动":  "help.cat.action",
	"界面":  "help.cat.ui",
}
