package main

import (
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Server notices in both UI languages. The server builds every notice with protocol.Noticef from its zh-CN text and sends only the code of that text plus the formatted arguments; noticeCatalog maps each zh-CN text (the message ID) to its English text, and init registers both under "srvnotice.<code>". TestEveryServerNoticeHasBothLocales scans the server sources for every Noticef template and fails when one is missing here.

// renderCodedNotice renders a coded notice in the active locale; ok is false for free text.
func renderCodedNotice(raw string) (string, bool) {
	parts, ok := protocol.DecodeNotice(raw)
	if !ok {
		return "", false
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := renderNoticePart(p); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · "), true
}

func renderNoticePart(p protocol.NoticePart) string {
	args := make([]string, len(p.Args))
	for i, a := range p.Args {
		args[i] = localizeNoticeArg(a)
	}
	if p.Code == "" {
		return strings.Join(args, " ")
	}
	if r, ok := protocol.ParseReasonCode(p.Code); ok {
		if tpl, found := lookupLocale("reason", r.Domain+"."+r.Name); found {
			return protocol.FillNoticeTemplate(tpl, args)
		}
		return tr("reason." + r.Domain + ".generic")
	}
	if tpl, ok := lookupLocale("srvnotice", p.Code); ok {
		return protocol.FillNoticeTemplate(tpl, args)
	}
	// A code this client has no table entry for (a newer server): the zh-CN template when this process knows it, else the bare arguments.
	if tpl, ok := protocol.NoticeTemplate(p.Code); ok && currentLocale() == localeZhCN {
		return protocol.FillNoticeTemplate(tpl, args)
	}
	return strings.Join(args, " ")
}

// noticeArgNamespaces are the locale namespaces a notice argument is looked up in: data IDs and display names of items, encounters, skills, quests, talents, bots and biomes, then noticearg for names the server formats in Chinese.
var noticeArgNamespaces = [...]string{"item", "itemname", "encounter", "skilllabel", "skill", "questtitle", "talent", "bot", "biome", "noticearg"}

// localizeNoticeArg renders a nested notice or a localizable name; anything else (numbers, player and guild names, player text) is shown as sent.
func localizeNoticeArg(a string) string {
	if a == "" {
		return ""
	}
	if s, ok := renderCodedNotice(a); ok {
		return s
	}
	for _, ns := range noticeArgNamespaces {
		if s, ok := lookupLocale(ns, a); ok {
			return s
		}
	}
	return a
}

// noticeCatalog maps the zh-CN text of every server notice to its English text, built from noticePairs.
var noticeCatalog = func() map[string]string {
	m := make(map[string]string, len(noticePairs))
	for _, p := range noticePairs {
		m[p[0]] = p[1]
	}
	return m
}()

func init() {
	zh := make(map[string]string, len(noticeCatalog))
	en := make(map[string]string, len(noticeCatalog))
	templates := make([]string, 0, len(noticeCatalog))
	for zhText, enText := range noticeCatalog {
		code := protocol.NoticeCode(zhText)
		zh[code] = zhText
		en[code] = enText
		templates = append(templates, zhText)
	}
	registerLocaleNamespace(localeZhCN, "srvnotice", zh)
	registerLocaleNamespace(localeEn, "srvnotice", en)
	protocol.RegisterNoticeTemplates(templates...)
	registerLocaleNamespace(localeEn, "noticearg", enNoticeArgs)
}

// enNoticeArgs translates names the server formats into notices in Chinese (data-table names written in Chinese), keyed by that Chinese name.
var enNoticeArgs = map[string]string{
	// Difficulty labels (data/instance_meta.go).
	"普通":   "Normal",
	"英雄":   "Heroic",
	"史诗":   "Mythic",
	"史诗秘境": "Mythic Ascent",
	// Dungeon vanguards and mini-bosses (data/encounters.yaml).
	"冰川哨卫":       "Glacier Sentry",
	"冰晶织缚者·薇拉":   "Vela the Rimeweaver",
	"寒霜史莱姆":      "Frost Slime",
	"尖塔哨兵":       "Spire Sentinel",
	"尖塔荣誉卫士":     "Spire Honor Guard",
	"星堡圣殿骑士":     "Citadel Templar",
	"星界守卫":       "Astral Warden",
	"星轨执政官·奥伦":   "Orren the Orbit Archon",
	"疾风守望者·赛琳":   "Selene the Gale Watcher",
	"虚空游魂":       "Void Wisp",
	"霜咒侍僧":       "Frosthex Acolyte",
	"风语学徒":       "Windspeaker Apprentice",
	"深渊守门者·墨洛克":  "Morlock the Abyss Gatekeeper",
	"霜焰双子·艾拉与索尔": "Ayla and Sol, the Frostflame Twins",
	"蚀星主宰·阿斯特拉":  "Astra the Star-Eater",
	// Waypoints (pkg/world).
	"圣殿广场以太方尖碑": "Sanctuary Plaza Aether Obelisk",
	"风起高崖锚点":    "Windcliff Waypoint",
	"古代遗迹锚点":    "Ancient Ruins Waypoint",
	"龙脊雪原以太方尖碑": "Dragonfrost Aether Obelisk",
	"寒霜峰顶锚点":    "Frost Ridge Waypoint",
	"琥珀峡谷以太方尖碑": "Amber Canyon Aether Obelisk",
	"赤岩古道锚点":    "Red Mesa Waypoint",
	"翡翠神庙以太方尖碑": "Emerald Temple Aether Obelisk",
	// Town NPCs (pkg/world/npc.go).
	"铸星工匠·铎恩":    "Doran the Starforge Smith",
	"星谕使者·艾琳娜":   "Elena the Star Herald",
	"行商·莉奥拉":     "Liora the Trader",
	"副本向导·伊斯特":   "Easter the Dungeon Guide",
	"职业导师·艾尔莎":   "Elsa the Class Mentor",
	"圣殿巡逻队长·莱茵":  "Rhine, Sanctuary Patrol Captain",
	"草原巡林人·薇拉":   "Vera the Plains Ranger",
	"霜境守望者·伯格":   "Berg the Frost Warden",
	"峡谷考古学者·赛琳":  "Selene the Canyon Scholar",
	"湖泽神庙守护者·奈欧": "Neo, Keeper of the Lake Temple",
}

// noticePairs lists every server notice as {zh-CN text, English text}. Verbs (%s, %d, %.1f, %[2]d) are placeholders for the server-formatted arguments in order or by index; an English text may stop before the last arguments to drop detail the server only words in Chinese.
var noticePairs = [...][2]string{
	{"%d 封邮件已过期：玩家来信已退回寄件人", "%d letters expired: player mail was returned to the senders"},
	{"%s %s %d 点", "%s %s %d"},
	{"%s 以%s %d 点赢得 %s ×%d", "%s wins with %s %d: %s ×%d"},
	{"%s 取消了交易", "%s cancelled the trade"},
	{"%s 将你复活", "%s resurrected you"},
	{"%s 将队伍拾取方式改为：%s", "%s changed the party loot method to: %s"},
	{"%s 已准备好战斗！", "%s is ready for combat!"},
	{"%s 已达最高等级 Lv.%d", "%s is already at the maximum Lv.%d"},
	{"%s 接受了你的交易请求，交易开始", "%s accepted your trade request; the trade has started"},
	{"%s 掷出 %d 点（1-%d）", "%s rolls %d (1-%d)"},
	{"%s 撤回了交易请求", "%s withdrew the trade request"},
	{"%s 放弃", "%s passed"},
	{"%s 请求与你交易：输入 /trade %s 或在交易面板选择对方即可接受", "%s wants to trade: type /trade %s or pick them in the trade panel to accept"},
	{"一口价成交（-%d 金），物品已寄至邮箱", "Bought out (-%d gold); the item was sent to your mailbox"},
	{"一键存入 %d 组材料/宝石（共 %d 件）", "Deposited %d stacks of materials and gems (%d items)"},
	{"与 %s 交易完成！获得：+%d 金 · %d 件物品", "Trade with %s complete! Received: +%d gold · %d items"},
	{"与玩家 %s 的交易已完成！", "Trade with %s complete!"},
	{"个人拾取", "Personal loot"},
	{"享用星焰风味烤串：恢复 %.0f 生命，暴击 +6%% · 移速 +10%%", "Ate Starflame Skewers: restored %.0f health, +6%% crit · +10%% move speed"},
	{"享用秘制冰川银鱼：恢复 %.0f 生命与 30 体力", "Ate Glacier Silverfish: restored %.0f health and 30 stamina"},
	{"享用蜂蜜霜原烤肉：恢复 %.0f 生命并激活战意增益", "Ate Honey-Glazed Frostland Roast: restored %.0f health and gained Battle Spirit"},
	{"仅装备类物品可分解", "Only equipment can be salvaged"},
	{"仓库已满或槽位为空", "The warehouse is full or the slot is empty"},
	{"仓库金库余额不足", "Not enough gold in the warehouse vault"},
	{"付费取件成功（-%d 金）：+%d 金 · +%d 星辉结晶 · %d 件物品", "Paid cash on delivery (-%d gold): +%d gold · +%d Starlight Crystals · %d items"},
	{"付费取件金数量无效", "Invalid cash-on-delivery amount"},
	{"以太碎片不足或配方不可用，无法锻造", "Not enough Aether Shards or the recipe is unavailable"},
	{"任务完成：%s", "Quest complete: %s"},
	{"传送需要 %d 金币", "Teleporting costs %d gold"},
	{"你已标记为未就位", "You are marked as not ready"},
	{"你已确认就位", "You confirmed you are ready"},
	{"你已锁定交易筹码，等待对方锁定", "You locked your offer; waiting for the other player to lock"},
	{"你的 +%d 钥石对应地下城：%s", "Your +%d keystone is for the dungeon: %s"},
	{"你的职业定位无法装备该物品", "Your class role cannot equip this item"},
	{"使用星露净化药水（+20%% 生命/法力）", "Used a Stardew Cleansing Potion (+20%% health/mana)"},
	{"使用疾风迅捷卷轴（+25%% 移速 · -10%% 冷却）", "Used a Galeswift Scroll (+25%% move speed · -10%% cooldowns)"},
	{"兑换完成：%s", "Exchange complete"},
	{"出价达到一口价 %d 金，物品已寄至邮箱", "Your bid reached the buyout of %d gold; the item was sent to your mailbox"},
	{"出价领先：当前竞价 %d 金（被超过时全额退回邮箱）", "You lead the bidding at %d gold (refunded to your mailbox in full if outbid)"},
	{"击败 %s · +%dXP +%dG", "Defeated %s · +%d XP +%d gold"},
	{"击败 %s · 本周已获得该副本奖励", "Defeated %s · this dungeon's reward was already earned this week"},
	{"击败 %s · 本次副本已领取该首领奖励", "Defeated %s · this boss's reward was already claimed in this run"},
	{"副本中仅队长可使用归途石带全队回城", "Inside an instance only the leader can use the Homestone to return the whole group"},
	{"副本中仅队长可全队传送回主城", "Inside an instance only the leader can teleport the whole group back to town"},
	{"副本难度：%s", "Difficulty: %s"},
	{"加入战斗过晚，未获得首领奖励", "You joined the fight too late to earn the boss reward"},
	{"升级 %s 至 Lv.%d 需要 %d 金币与 %d 以太碎片（当前 %d 金币 / %d 碎片）", "Upgrading %s to Lv.%d needs %d gold and %d Aether Shards (you have %d gold / %d shards)"},
	{"升级 Lv.%d! %s", "Level up! Lv.%d %s"},
	{"双方已锁定筹码，点击「确认交易」完成交换", "Both offers are locked; press Confirm Trade to complete the exchange"},
	{"发言过于频繁（%d 秒内最多 %d 条），已被禁言 %d 秒", "You are chatting too fast (at most %[2]d lines per %[1]d s) and are muted for %[3]d s"},
	{"发言过于频繁，已被禁言，%d 秒后恢复", "You are muted for chatting too fast; you can talk again in %d s"},
	{"取出仓库：%s ×%d", "Withdrew from the warehouse: %s ×%d"},
	{"只能在阵亡时使用", "Can only be used while dead"},
	{"史诗秘境需要持有钥石：通关史诗难度 5 人地下城即可获得", "Mythic Ascent needs a keystone: clear a 5-player dungeon on Mythic to get one"},
	{"同类物品冷却中 (%.1fs)", "Items of this kind are on cooldown (%.1fs)"},
	{"启动疾风喷射推进器（12秒移速 +55%% · 恢复 50 体力）", "Fired the Gale Jet Booster (+55%% move speed for 12 s · restored 50 stamina)"},
	{"团本进度重置每周限 %d 次、需 %d 金币且至少击败 1 名首领", "Raid progress can be reset %d times a week, costs %d gold, and needs at least 1 boss defeated"},
	{"团队副本每周宝库：+%dG +%dXP +%d碎片 +1星辰钻", "Weekly raid vault: +%d gold +%d XP +%d shards +1 Star Diamond"},
	{"圣殿归途石：已传送回晨曦港并恢复全满状态", "Sanctuary Homestone: returned to Dawnharbor fully restored"},
	{"复燃余烬：已原地复活", "Rekindling Ember: resurrected on the spot"},
	{"存入仓库：%s ×%d", "Deposited in the warehouse: %s ×%d"},
	{"存档中有 %d 件已下架或改名的物品已自动迁移", "%d retired or renamed items in your save were migrated automatically"},
	{"存档中有 %d 件已下架或改名的物品已自动迁移，%d 项超出范围的数值已修正", "%d retired or renamed items in your save were migrated and %d out-of-range values were corrected"},
	{"存档中有 %d 项超出范围的数值已修正", "%d out-of-range values in your save were corrected"},
	{"寄件人暂时无法接收退回的物品，物品已返还到你的邮箱", "The sender cannot take the returned items right now; they went back to your mailbox"},
	{"寄售由真实玩家买下或到期结算：有人出价则到期成交，无人出价则物品退回邮箱", "Listings are bought by real players or settle at expiry: with a bid they sell, without one the item returns to your mailbox"},
	{"对同一玩家的密语过于频繁，请稍后再试", "You are whispering this player too often; try again later"},
	{"尚未持有秘境钥石：通关史诗难度 5 人地下城即可获得", "You have no Ascent keystone yet: clear a 5-player dungeon on Mythic to get one"},
	{"尚未解锁该传送点", "This waypoint is not unlocked yet"},
	{"就位确认完成：全员已就位！", "Ready check complete: everyone is ready!"},
	{"就位确认已发起，等待 %d 名队员响应", "Ready check started; waiting for %d members"},
	{"就位确认已发起，等待 %d 名队员响应（%d 秒）", "Ready check started; waiting for %d members (%d s)"},
	{"已上架全服拍卖行：%s ×%d（一口价 %d 金，押金 %d 金不退）", "Listed on the auction house: %s ×%d (buyout %d gold, %d gold deposit not refunded)"},
	{"已下架，原物品已退回邮箱（押金不退）", "Listing cancelled; the item went back to your mailbox (deposit not refunded)"},
	{"已丢弃 %s ×%d", "Discarded %s ×%d"},
	{"已从交易栏移除该物品", "Removed the item from the trade window"},
	{"已从仓库取出 %d G", "Withdrew %d gold from the warehouse"},
	{"已分解 %d 件装备（+%d 金币，+%d 以太碎片）", "Salvaged %d pieces of gear (+%d gold, +%d Aether Shards)"},
	{"已分解 %s（+%d 金币，+%d 以太碎片）", "Salvaged %s (+%d gold, +%d Aether Shards)"},
	{"已切换时装幻化", "Outfit transmog applied"},
	{"已切换武器幻化", "Weapon transmog applied"},
	{"已创建队伍：%s", "Created party: %s"},
	{"已删除该封邮件", "Letter deleted"},
	{"已加入 AI 练习队「%s」", "Joined the AI practice group \"%s\""},
	{"已加入队伍：%s", "Joined party: %s"},
	{"已卸下 %s", "Unequipped %s"},
	{"已取消交易", "Trade cancelled"},
	{"已取消队伍的招募标记", "The party is no longer marked as recruiting"},
	{"已向 %s 寄出 %d 金（邮资 %d 金），对方回赠 %s ×%d", "Sent %[2]d gold to %[1]s (postage %[3]d gold); they sent back %[4]s ×%[5]d"},
	{"已向 %s 寄出 %d 金（邮资 %d 金），对方已寄回谢信", "Sent %[2]d gold to %[1]s (postage %[3]d gold); they mailed back a thank-you letter"},
	{"已向 %s-%s 发起面对面交易", "Opened a face-to-face trade with %s-%s"},
	{"已向 %s-%s 发起面对面交易，按 Y 切至「玩家交易」查看", "Opened a face-to-face trade with %s-%s; press Y and open Player Trade to view it"},
	{"已向玩家 %s 发送交易请求，等待对方接受", "Sent a trade request to %s; waiting for them to accept"},
	{"已在%s复活", "Resurrected at %s"},
	{"已在副本入口复活", "Resurrected at the instance entrance"},
	{"已存入仓库金库 %d G", "Deposited %d gold in the warehouse vault"},
	{"已学习天赋：%s", "Learned talent: %s"},
	{"已将 %s 移出队伍", "Removed %s from the party"},
	{"已将队伍标记为招募中", "The party is marked as recruiting"},
	{"已拆分仓库堆叠 ×%d", "Split a warehouse stack ×%d"},
	{"已拆分堆叠 ×%d", "Split a stack ×%d"},
	{"已拆解 %s 放回背包", "Removed %s and put it back in your bag"},
	{"已拒收付费取件（寄件人已不存在）", "Cash-on-delivery letter refused (the sender no longer exists)"},
	{"已拒收付费取件，物品已退回寄件人", "Cash-on-delivery letter refused; the items went back to the sender"},
	{"已招募 %d 名铁三角同伴", "Recruited %d trinity companions"},
	{"已招募 %s 加入队伍", "Recruited %s into the party"},
	{"已接受玩家 %s 的交易请求，交易开始", "Accepted %s's trade request; the trade has started"},
	{"已撤回交易请求", "Trade request withdrawn"},
	{"已放入交易栏：%s ×%d", "Added to the trade window: %s ×%d"},
	{"已整理仓库", "Warehouse sorted"},
	{"已更换发色", "Hair color changed"},
	{"已更换瞳色", "Eye color changed"},
	{"已更新外观显示设置", "Cosmetic visibility updated"},
	{"已更新队伍目标副本", "Party target dungeon updated"},
	{"已更新队伍目标难度", "Party target difficulty updated"},
	{"已清空交易栏金币", "Cleared the gold in the trade window"},
	{"已激活增益：星辉盛宴（+8/s 回血，+10%% 攻疗）", "Buff active: Starlight Feast (+8/s health regen, +10%% damage and healing)"},
	{"已激活增益：狂战合剂（+18%% 伤害，+8%% 暴击）", "Buff active: Berserker Flask (+18%% damage, +8%% crit)"},
	{"已激活增益：磐石合剂（-15%% 承伤，+12%% 移速）", "Buff active: Bedrock Flask (-15%% damage taken, +12%% move speed)"},
	{"已离开队伍", "Left the party"},
	{"已穿戴 %s", "Equipped %s"},
	{"已穿戴外观", "Outfit equipped"},
	{"已自动换装 %d 件提升装备", "Auto-equipped %d upgrades"},
	{"已花费 %d 金币重置本周团本进度（进度 ID #%d）", "Spent %d gold to reset this week's raid progress (lockout ID #%d)"},
	{"已解锁交易筹码", "Offer unlocked"},
	{"已购买 %s", "Purchased %s"},
	{"已转为 10 人团队模式（2坦/2奶/6攻）", "Switched to 10-player raid mode (2 tanks / 2 healers / 6 damage)"},
	{"已转为 5 人地下城小队模式", "Switched to 5-player dungeon party mode"},
	{"已返回圣所主城", "Returned to the Sanctuary hub"},
	{"已退出匹配队列", "Left the matchmaking queue"},
	{"已重置天赋：返还 %d 点，花费 %d 金币", "Talents reset: refunded %d points for %d gold"},
	{"已领取 %d 封邮件：+%d 金 · +%d 结晶 · %d 件物品", "Collected %d letters: +%d gold · +%d crystals · %d items"},
	{"已领取邮件附件：+%d 金 · +%d 星辉结晶 · %d 件物品", "Collected attachments: +%d gold · +%d Starlight Crystals · %d items"},
	{"开启宝箱：+%d 金币 +%d 以太碎片", "Opened chest: +%d gold +%d Aether Shards"},
	{"强化成功：部位 +%d", "Enhanced the slot to +%d"},
	{"当前交易栏金币：%d 金", "Gold in the trade window: %d"},
	{"当前已是团本最终首领", "This is already the final raid boss"},
	{"当前没有进行中的就位确认", "No ready check is in progress"},
	{"当前装备已是最佳", "Your gear is already the best you have"},
	{"当前队伍人数已满", "The party is already full"},
	{"您当前处于禁言状态（%s），无法发送消息", "You are muted (%s) and cannot send messages"},
	{"战利品掷骰：%s ×%d（%d 秒内选择需求/贪婪/放弃）", "Loot roll: %s ×%d (choose Need, Greed or Pass within %d s)"},
	{"战利品：%s ×%d", "Loot: %s ×%d"},
	{"战斗中无法传送", "You cannot teleport in combat"},
	{"战斗中无法进食", "You cannot eat in combat"},
	{"战斗中阵亡时间过长，未获得首领奖励", "You were dead too long during the fight to earn the boss reward"},
	{"所有人放弃了 %s ×%d，物品已掉落在地面，任何人均可拾取", "Everyone passed on %s ×%d; it dropped on the ground for anyone to pick up"},
	{"技能 %s 已升至 Lv.%d", "%s upgraded to Lv.%d"},
	{"技能槽位 %d 不存在", "Skill slot %d does not exist"},
	{"拍卖行翻页", "Auction house page changed"},
	{"拾取模式：%s", "Loot method: %s"},
	{"推进至下一首领：%s（%d/3）", "Advancing to the next boss: %s (%d/3)"},
	{"携带金币超出上限 %d，超出的 %d 金已存入仓库", "Carried gold exceeded the cap of %d; the extra %d gold went to the warehouse"},
	{"放弃", "Pass"},
	{"放弃秘境钥石 +%d：钥石降级为 +%d", "Abandoned the +%d keystone: it was downgraded to +%d"},
	{"数量不足或仓库无空位，无法拆分", "Not enough items or no free warehouse slot to split"},
	{"数量不足或背包无空位，无法拆分", "Not enough items or no free bag slot to split"},
	{"新钥石 +%d %s", "New keystone +%d %s"},
	{"无法修理该部位", "This slot cannot be repaired"},
	{"星光十连获得最高 %d★【%s】（保底 %d/%d）", "Starlight 10-pull best result %d★ [%s] (pity %d/%d)"},
	{"星光单抽获得 %d★【%s】（保底 %d/%d）", "Starlight single pull: %d★ [%s] (pity %d/%d)"},
	{"星露净化驱散 %d 个减益并恢复生命法力", "Stardew Cleansing removed %d debuffs and restored health and mana"},
	{"服装外观已恢复为跟随当前装备", "Your outfit follows your equipped armor again"},
	{"未对首领战作出贡献，未获得首领奖励", "You did not contribute to the boss fight and earned no boss reward"},
	{"未找到交易对象：%s", "Trade partner not found: %s"},
	{"本周团本（%s）已全部通关，等待每周重置", "This week's raid (%s) is fully cleared; wait for the weekly reset"},
	{"本周完成 3 次副本通关即可领取秘境周常宝箱", "Clear 3 dungeons this week to claim the weekly Ascent chest"},
	{"本周已击败 %s（%s），首领已锁定", "You already defeated %s (%s) this week; the boss is locked"},
	{"本周已获得该首领奖励：仅获得 %d 枚以太碎片", "You already earned this boss's reward this week: only %d Aether Shards"},
	{"本周已通关 %s（%s），副本已锁定", "You already cleared %s (%s) this week; the instance is locked"},
	{"每周秘境进度宝箱：+%dG +%dXP +%d碎片 +1虚空紫晶", "Weekly Ascent chest: +%d gold +%d XP +%d shards +1 Void Amethyst"},
	{"没有可用的天赋点，或该天赋已达上限", "No talent points available, or this talent is maxed"},
	{"没有已分配的天赋点", "You have no talent points spent"},
	{"没有进行中的钥石挑战：仅获得 %d 枚以太碎片", "No keystone challenge is running: only %d Aether Shards"},
	{"法力值已满，无需使用", "Mana is already full"},
	{"涂抹星铁磨刀石（武器伤害 +12%% · 暴击 +6%%）", "Applied a Stariron Whetstone (+12%% weapon damage · +6%% crit)"},
	{"消耗 %d 星辉结晶解锁并穿戴新外观", "Spent %d Starlight Crystals to unlock and wear the new outfit"},
	{"生命值已满，无需使用", "Health is already full"},
	{"用法：/mail <收件人> <金币> [背包格,背包格,…（最多 %d 个）] [付费取件金]", "Usage: /mail <recipient> <gold> [bag slot,bag slot,... (up to %d)] [cash on delivery]"},
	{"用法：/trade <玩家名>", "Usage: /trade <player>"},
	{"秘境钥石 +%d %s：限时 %d 秒", "Ascent keystone +%d %s: %d s time limit"},
	{"秘境钥石 +%d 计时结束：完成后钥石将降级", "Ascent keystone +%d timer expired: the keystone downgrades when you finish"},
	{"秘境钥石将以 +%d 层开启（持有 +%d）", "The keystone run starts at +%d (you hold +%d)"},
	{"等级不足，无法装备该物品", "Your level is too low to equip this item"},
	{"继续团本进度：%s（%d/3 · %s）", "Continuing raid progress: %s (%d/3 · %s)"},
	{"背包中没有可存入的材料或宝石", "No materials or gems in your bag to deposit"},
	{"背包已按品质与部位整理", "Bag sorted by quality and slot"},
	{"背包已满或仓库槽位为空", "Your bag is full or the warehouse slot is empty"},
	{"背包已满，无法卸下装备", "Your bag is full; cannot unequip"},
	{"背包格无效：最多 %d 个以逗号分隔的格子编号（-1 表示不附物品）", "Invalid bag slots: up to %d comma-separated slot numbers (-1 attaches nothing)"},
	{"背包里没有可清理的重复或低级装备", "No duplicate or low-level gear to salvage"},
	{"自动补员：已补入 %d 名 AI 冒险同伴", "Auto-fill: added %d AI companions"},
	{"药水冷却中 (%.1fs)", "Potion on cooldown (%.1fs)"},
	{"获得秘境钥石 +%d %s", "Received Ascent keystone +%d %s"},
	{"装备修理完成，花费 %d 金币", "Gear repaired for %d gold"},
	{"装备已损坏（%s），失去全部属性，请到铁匠或商人处修理", "Gear broke and lost all its stats; get it repaired at a blacksmith or merchant"},
	{"装备无需修理", "Your gear does not need repairs"},
	{"装备耐久度过低，请尽快到铁匠或商人处修理", "Gear durability is low; get it repaired at a blacksmith or merchant soon"},
	{"警告：存档写入失败，将自动重试；请联系管理员检查存储服务", "Warning: saving failed and will be retried; ask an administrator to check the storage service"},
	{"警告：行囊、仓库与邮箱均已满，%d 份奖励无法投递（%s）；请立即清理邮箱", "Warning: bag, warehouse and mailbox are all full; %d rewards could not be delivered. Clear your mailbox now"},
	{"该背包格为空，无法丢弃", "That bag slot is empty"},
	{"该部位未镶嵌宝石或背包已满", "No gem in that slot, or your bag is full"},
	{"请先在商城或衣橱解锁该时装", "Unlock this outfit in the shop or wardrobe first"},
	{"请在「锻造」页使用以太碎片", "Use Aether Shards on the Forge page"},
	{"货款无法送达寄件人，已退回 %d 金", "The payment could not reach the sender; %d gold was refunded"},
	{"贪婪", "Greed"},
	{"距离%s太远（需在 %.0f 米内）", "Too far from %s (must be within %.0f m)"},
	{"距离宝箱太远，请走到 5 米以内再开启", "Too far from the chest; move within 5 m to open it"},
	{"这个宝箱已经开启过了", "This chest has already been opened"},
	{"进入 %s", "Entered %s"},
	{"进入 10 人团本：%s（%d/3 · %s）", "Entered the 10-player raid: %s (%d/3 · %s)"},
	{"进入 5 人史诗秘境 +%d", "Entered a 5-player Mythic Ascent +%d"},
	{"进入 5 人地下城 · %s", "Entered a 5-player dungeon · %s"},
	{"邮件已寄出至「%s」（金币 %d · 附件 %d 组 · 邮资 %d 金）", "Letter sent to \"%s\" (gold %d · %d attachments · postage %d gold)"},
	{"邮寄金币数量无效", "Invalid gold amount"},
	{"邮资与附件已退回", "Postage and attachments were refunded"},
	{"重置天赋需要 %d 金币", "Resetting talents costs %d gold"},
	{"金币不足，无法修理", "Not enough gold to repair"},
	{"金币或以太碎片不足，或该部位已达强化上限", "Not enough gold or Aether Shards, or the slot is at its enhancement cap"},
	{"金币或星辉碎片不足，无法附魔", "Not enough gold or Starlight Shards to enchant"},
	{"钥石 +%d 超时完成", "Keystone +%d finished over time"},
	{"钥石 +%d 限时完成（+%d）", "Keystone +%d finished in time (+%d)"},
	{"钥石挑战已结算，无法重置首领战，请返回主城开启新的挑战", "The keystone run is settled; the boss fight cannot be reset. Return to town to start a new run"},
	{"锻造完成：%s", "Forged: %s"},
	{"镶嵌 %s → 槽位 #%d", "Socketed %s → slot #%d"},
	{"镶嵌成功：%s（%s）", "Socketed: %s (%s)"},
	{"队伍铁三角已齐全", "The party trinity is already complete"},
	{"阵亡状态下无法使用物品", "You cannot use items while dead"},
	{"阵亡状态下无法进行此操作", "You cannot do that while dead"},
	{"附近没有可以修理装备的工匠", "No repair craftsman nearby"},
	{"附魔成功：%s（%s）", "Enchanted: %s (%s)"},
	{"随身金币不足", "Not enough gold on hand"},
	{"需在任意难度全通 3/3 团本首领方可领取宝库", "Defeat all 3/3 raid bosses on any difficulty to claim the vault"},
	{"需求", "Need"},
	{"需求优先（需求/贪婪/放弃掷骰）", "Need before Greed (Need/Greed/Pass rolls)"},
	{"饮用了法力药剂", "Drank a mana potion"},
	{"饮用了生命药剂", "Drank a health potion"},
	{"饮用星穹奥能合剂（回蓝 +5/s · 冷却 -10%% · 元素反应 +15%%）", "Drank an Astral Arcana Flask (+5/s mana · -10%% cooldowns · +15%% reactions)"},
	{"首领已击败并锁定，无法重置战斗再次挑战", "The boss is defeated and locked; the fight cannot be reset"},
	{"首领战斗进行中，暂时无法释放灵魂", "A boss fight is in progress; you cannot release your spirit yet"},
	{"不能密语自己", "You cannot whisper yourself"},
	{"世界频道发言过于频繁，请稍后再试", "You are posting to world chat too often; try again later"},
	{"任务日志已满（上限 %d 项），请先交付或放弃任务", "Your quest log is full (at most %d quests); turn in or abandon a quest first"},
	{"任务目标尚未完成，暂无法交付", "The quest objectives are not complete yet"},
	{"传送超时，请重试", "The transfer timed out; try again"},
	{"你不在团队中", "You are not in a raid"},
	{"周常挑战每周一 0:00 (UTC) 按服务器时间刷新", "Weekly challenges refresh every Monday at 0:00 (UTC) server time"},
	{"完成「%s」：+%d 金币 +%d 经验 · %d 件物品", "Completed \"%s\": +%d gold +%d XP · %d items"},
	{"密语失败：「%s」%s", "Whisper to \"%s\" failed"},
	{"对话任务目标已达成 · 请前往交付人处交付", "Conversation objective complete · turn the quest in"},
	{"已一键接取 %d 项周常挑战", "Accepted %d weekly challenges"},
	{"已一键接取 %d 项日常委托", "Accepted %d daily commissions"},
	{"已取消追踪：%s", "Stopped tracking: %s"},
	{"已接取 %d 项大陆世界悬赏", "Accepted %d world bounties"},
	{"已接取任务：%s", "Quest accepted: %s"},
	{"已放弃任务：%s（可回到任务发布人处重新接取）", "Abandoned quest: %s (you can take it again from the quest giver)"},
	{"已追踪任务：%s", "Tracking quest: %s"},
	{"探索任务目标已达成 · 请前往交付人处交付", "Exploration objective complete · turn the quest in"},
	{"新的一周：已刷新 %d 项周常挑战", "A new week: %d weekly challenges refreshed"},
	{"新的一天：已刷新 %d 项日常委托", "A new day: %d daily commissions refreshed"},
	{"无法接取该任务：%s", "Cannot accept the quest: %s"},
	{"日常委托每日 0:00 (UTC) 按服务器时间刷新", "Daily commissions refresh every day at 0:00 (UTC) server time"},
	{"每日委托宝箱：+%dG +%dXP +%d碎片 +1星辰钻", "Daily commission chest: +%d gold +%d XP +%d shards +1 Star Diamond"},
	{"用法：/r <内容>（回复 %s）", "Usage: /r <message> (replies to %s)"},
	{"用法：/w <角色名> <内容>", "Usage: /w <character> <message>"},
	{"该任务未在进行中，无法放弃", "That quest is not in progress"},
	{"请先交付 %d 项日常委托", "Turn in %d daily commissions first"},
	{"请前往【%s】身边交付任务：%s", "Go to %s to turn in the quest: %s"},
	{"请前往【%s】身边接取任务：%s", "Go to %s to accept the quest: %s"},
	{"还没有人密语过你，无法回复", "Nobody has whispered you yet, so there is no one to reply to"},
	{"附近的任务发布人没有可接取的世界悬赏", "No world bounties are available from the quest givers nearby"},
	{"附近的任务发布人没有可接取的周常挑战", "No weekly challenges are available from the quest givers nearby"},
	{"附近的任务发布人没有可接取的日常委托", "No daily commissions are available from the quest givers nearby"},
	{"战兽「%s」已力竭倒下，点击【治疗战兽】可立即复苏！", "Your beast %s collapsed; press Heal Beast to revive it now!"},
	{"请先召唤猎人战兽", "Summon your hunter beast first"},
	{"请先召唤存活的猎人战兽（倒下时点【治疗战兽】复苏）", "Summon a living hunter beast first (press Heal Beast to revive a fallen one)"},
	{"战兽特技冷却中（剩余 %ds）", "Beast special on cooldown (%ds left)"},
	{"%s 施放【%s】造成 %d 伤害！", "%s used %s for %d damage!"},
	{"%s 施放了【%s】！", "%s used %s!"},
	{"召唤冷却中（剩余 %ds）", "Summon on cooldown (%ds left)"},
	{"已召唤【%s】（持续 %ds · %s）", "Summoned %s (%ds · %s)"},
	{"附近没有可拾取的战利品", "No loot nearby to pick up"},
	{"公会「%s」升至 Lv.%d！", "Guild \"%s\" reached Lv.%d!"},
	{"PvP 队列暂未凑齐真实玩家，可在 PvP 面板开始「AI 陪练赛」（真实战斗，不计积分）", "Not enough real players are queued for PvP yet; start an AI sparring match from the PvP panel (real combat, unrated)"},
	{"已加入 %s 的队伍", "Joined %s's party"},
	{"副本内无法召唤坐骑", "Mounts cannot be summoned inside dungeons"},
	{"战斗中无法召唤坐骑", "You cannot summon a mount in combat"},
	{"该坐骑尚未解锁", "That mount is not unlocked yet"},
	{"深水中无法召唤地面坐骑，请游回岸边或使用飞行坐骑", "Ground mounts cannot be summoned in deep water; swim ashore or use a flying mount"},
	{"已召唤坐骑：%s（移速 +%d%%）", "Summoned mount: %s (+%d%% speed)"},
	{"已选择坐骑：%s", "Selected mount: %s"},
	{"已解锁坐骑：%s", "Unlocked mount: %s"},
	{"当前没有待领取的成就奖励", "No achievement rewards to claim"},
	{"收到 %d 封新邮件", "%d new letters arrived"},
	{"收到一封新邮件：%s", "New letter: %s"},
	{"无法与 %s 切磋：对方拒绝与你互动", "Cannot duel %s: they refuse to interact with you"},
	{"今日庄园收获次数已达上限（%d/%d）", "Today's homestead harvest limit is reached (%d/%d)"},
	{"尚未进入任何全服排行榜，排行榜每分钟根据全服角色存档刷新", "You are not on any server leaderboard yet; leaderboards refresh every minute from all saved characters"},
}
