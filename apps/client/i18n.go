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
		"shield-slam":         "圣盾猛击",
		"taunt-roar":          "怒吼嘲讽",
		"aegis-ward":          "圣佑壁垒",
		"disrupt-bash":        "破法重击",
		"radiant-bolt":        "圣光矢",
		"holy-mend":           "神圣愈合",
		"purify-pulse":        "净化脉冲",
		"sanctuary-barrier":   "圣域庇护",
		"arcane-bolt":         "奥术飞弹",
		"solar-burn":          "炽阳灼烧",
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
		"Aether Spire":                      "潮汐神殿 · 以太尖塔",
		"Frostspire Sanctum":                "寒霜圣殿",
		"Astral Citadel":                    "星陨圣殿",
		"Abyssal Sanctum - Warden":          "星穹深渊 · 外庭",
		"Abyssal Sanctum - Frostfire Twins": "星穹深渊 · 冰火回廊",
		"Abyssal Sanctum - Eclipse Emperor": "星穹深渊 · 星穹王座",
		"Aether Sentinel":                   "潮汐女妖 · 艾瑟琳",
		"Glacial Sovereign":                 "极寒主宰",
		"Astral Arbiter":                    "星穹裁决者",
		"Frost Crystal":                     "寒冰晶柱",
		"Astral Orb":                        "星穹法球",
		"Solar Nova":                        "炽阳新星",
		"Glacial Ring":                      "极寒冰环",
		"Celestial Nova":                    "天穹新星",
		"Void Bolt":                         "虚空箭",
		"Frost Resonance":                   "霜寒共鸣",
		"Astral Judgment":                   "苍穹裁决",
		"Aether Convergence":                "以太汇聚",
		"Frost Convergence":                 "极霜汇聚",
		"Starlight Convergence":             "星光汇聚",
	}
	zhItemNames = map[string]string{
		"aether-shard":          "以太碎片",
		"health-potion":         "生命药剂",
		"mana-potion":           "法力药剂",
		"elixir-fury":           "狂战合剂",
		"elixir-aegis":          "磐石合剂",
		"feast-starlight":       "星辉盛宴",
		"scroll-haste":          "疾风迅捷卷轴",
		"potion-purify":         "星露净化药水",
		"crystal-hearth":        "圣殿归途石",
		"zenith-blade":          "天穹之刃",
		"celestial-staff":       "天穹法杖",
		"aether-relic-blade":    "以太星铸刃",
		"knight-cuirass":        "骑士胸甲",
		"starweave-robe":        "星织法袍",
		"aether-aegis-plate":    "以太圣盾甲",
		"windsong-signet":       "风歌指环",
		"dawn-emblem":           "晨曦徽记",
		"glacier-blade":         "冰川之刃",
		"frostweave-mantle":     "霜织披风",
		"sovereign-sigil":       "君主冰印",
		"astral-greatsword":     "苍穹圣剑",
		"astral-plate":          "星辰圣铠",
		"crown-of-eternity":     "永昼之冠",
		"starter-blade":         "风行短剑",
		"starter-cuirass":       "旅行者胸甲",
		"starter-charm":         "清风罗盘",
		"starlight-helm":        "星辉樱缎发饰",
		"crescent-pendant":      "苍蓝弦月吊坠",
		"lionheart-pauldrons":   "翠风狮纹护肩",
		"windwing-cloak":        "绯红滑翔翼披风",
		"moonsilk-shirt":        "月丝礼服衬衣",
		"aether-order-tabard":   "以太骑士团战袍",
		"mithril-bracers":       "秘银符文护腕",
		"dragonscale-gauntlets": "龙鳞战意护手",
		"obsidian-belt":         "黑曜星石束带",
		"sanctum-greaves":       "深蓝圣殿护腿",
		"silverwing-boots":      "银翼追风战靴",
		"crimson-signet":        "炽红秘印之戒",
		"amethyst-band":         "紫晶星流指环",
		"phoenix-ember-charm":   "余烬凤羽护符",
		"astral-aegis-shield":   "星穹秘盾",
		"valkyrie-diadem":       "女武神羽翼发夹",
		"astral-crown":          "天穹星月发箍",
		"zephyr-amulet":         "疾风苍穹护符",
		"frostfang-pauldrons":   "霜牙冰晶护肩",
		"seraphim-mantle":       "炽天使流光披风",
		"runic-vambraces":       "苍穹符文护腕",
		"starforged-gauntlets":  "星铸圣银护手",
		"celestial-girdle":      "天辉宝石腰带",
		"glacial-cuisses":       "极冰秘银护腿",
		"astral-greaves":        "苍穹星辉护腿",
		"windstrider-boots":     "逐风羽翼战靴",
		"sunfire-band":          "曜阳流火指环",
		"lunaria-signet":        "银月星流戒",
		"starlight-chalice":     "星辉圣杯",
		"radiant-aegis":         "圣辉秘银盾",
		"aether-grimoire":       "以太星典",
		"starlight-wand":        "星月魔杖",
		"windcleaver-axe":       "风行战斧",
		"silverwing-crossbow":   "银翼连弩",
		"gleam-handbow":         "微光手弩",
		"windwood-buckler":      "风林圆盾",
		"thorned-bulwark":       "荆棘圣盾",
		"celestial-codex":       "星辰秘典",
		"royal-tower-shield":    "皇家方盾",
		"sakura-kimono":         "绯樱星舞礼装",
		"academy-sailor-dress":  "圣殿风纪礼裙",
		"rose-witch-gown":       "蔷薇秘法华服",
		"azure-academy-uniform": "苍蓝星澜制服",
		"sakura-bow":            "绯樱蝴蝶结发带",
		"cat-ear-band":          "星夜猫耳发箍",
		"seraph-wings":          "炽天雪羽之翼",
		"ribbon-cape":           "绯樱流光背结",
		"gem-ruby":              "赤炎红宝石",
		"gem-sapphire":          "苍海蓝宝石",
		"gem-emerald":           "翠风祖母绿",
		"gem-topaz":             "破晓黄玉",
		"gem-amethyst":          "星陨紫晶",
		"gem-diamond":           "圣辉璀璨钻",
		"iron-ore":              "星铁矿石",
		"sunleaf-herb":          "晨曦草",
		"frost-fish":            "冰川银鱼",
		"wild-meat":             "霜原兽肉",
		"arcane-gear":           "奥术齿轮",
		"starlight-essence":     "星光精粹",
		"cooked-frostfish":      "秘制冰川银鱼",
		"cooked-roast":          "蜂蜜霜原烤肉",
		"cooked-skewers":        "星焰风味烤串",
		"feast-royal":           "晨曦港皇家大餐",
		"flask-arcane":          "星穹奥能合剂",
		"whetstone-star":        "星铁磨刀石",
		"arcane-bomb":           "奥术震荡炸弹",
		"rocket-boots":          "疾风喷射推进器",
	}
	zhItemDisplayNames = map[string]string{
		"Aether Shard":                  "以太碎片",
		"Health Potion":                 "生命药剂",
		"Mana Potion":                   "法力药剂",
		"Zenith Blade":                  "天穹之刃",
		"Celestial Staff":               "天穹法杖",
		"Aether Relic":                  "以太星铸刃",
		"Knight Cuirass":                "骑士胸甲",
		"Starweave Robe":                "星织法袍",
		"Aether Aegis Plate":            "以太圣盾甲",
		"Windsong Signet":               "风歌指环",
		"Emblem of Dawn":                "晨曦徽记",
		"Glacier Blade":                 "冰川之刃",
		"Stariron Ore":                  "星铁矿石",
		"Sunleaf Herb":                  "晨曦草",
		"Glacial Silverfish":            "冰川银鱼",
		"Frostmane Prime Cut":           "霜原兽肉",
		"Arcane Clockwork Gear":         "奥术齿轮",
		"Starlight Essence":             "星光精粹",
		"Seared Glacial Silverfish":     "秘制冰川银鱼",
		"Honey-Glazed Sanctuary Roast":  "蜂蜜霜原烤肉",
		"Starflame Spiced Skewers":      "星焰风味烤串",
		"Dawnport Royal Banquet":        "晨曦港皇家大餐",
		"Astral Arcane Flask":           "星穹奥能合剂",
		"Stariron Sharpening Stone":     "星铁磨刀石",
		"Arcane Concussion Bomb":        "奥术震荡炸弹",
		"Zephyr Rocket Boosters":        "疾风喷射推进器",
		"Frostweave Mantle":             "霜织披风",
		"Sovereign Sigil":               "君主冰印",
		"Astral Greatsword":             "苍穹圣剑",
		"Windrunner Shortsword":         "风行短剑",
		"Wayfarer Brigandine":           "旅行者胸甲",
		"Breeze Compass":                "清风罗盘",
		"Crown of Starlight":            "星辉圣殿战盔",
		"Sapphire Crescent Pendant":     "苍蓝弦月吊坠",
		"Emerald Lionheart Pauldrons":   "翠风狮纹护肩",
		"Crimson Windwing Cloak":        "绯红滑翔翼披风",
		"Moonsilk Formal Shirt":         "月丝礼服衬衣",
		"Tabard of the Aether Order":    "以太骑士团战袍",
		"Runed Mithril Bracers":         "秘银符文护腕",
		"Crimson Dragonscale Gauntlets": "龙鳞战意护手",
		"Obsidian Starstone Sash":       "黑曜星石束带",
		"Sanctum Azure Greaves":         "深蓝圣殿护腿",
		"Silverwing Striders":           "银翼追风战靴",
		"Ruby Signet of Valor":          "炽红秘印之戒",
		"Amethyst Starflow Band":        "紫晶星流指环",
		"Emberwing Feather":             "余烬凤羽护符",
		"Astral Bastion Buckler":        "星穹秘盾",
		"Astral Plate":                  "星辰圣铠",
		"Crown of Eternity":             "永昼之冠",
		"Valkyrie Starlight Diadem":     "女武神星冠",
		"Crown of the Astral Vault":     "天穹星曜皇冠",
		"Zephyr Horizon Amulet":         "疾风苍穹护符",
		"Frostfang Crystal Pauldrons":   "霜牙冰晶护肩",
		"Seraphim Halo Mantle":          "炽天使流光披风",
		"Astral Runic Vambraces":        "苍穹符文护腕",
		"Starforged Silver Gauntlets":   "星铸圣银护手",
		"Celestial Starstone Girdle":    "天辉宝石腰带",
		"Glacial Mithril Cuisses":       "极冰秘银护腿",
		"Astral Sovereign Greaves":      "苍穹星辉护腿",
		"Windstrider Plume Boots":       "逐风羽翼战靴",
		"Sunfire Valor Band":            "曜阳流火指环",
		"Lunaria Starflow Signet":       "银月星流戒",
		"Chalice of Starlight":          "星辉圣杯",
		"Radiant Mithril Aegis":         "圣辉秘银盾",
		"Grimoire of the Aether Vault":  "以太星典",
	}
	zhItemDescs = map[string]string{
		"aether-shard":          "副本守护者凝结的以太结晶，可在锻造台定向打造史诗与 5★ 装备。",
		"health-potion":         "立即恢复 45% 最大生命值（快捷键 Q）。",
		"mana-potion":           "立即恢复 50% 最大法力值（快捷键 7）。",
		"elixir-fury":           "饮用后 5 分钟内伤害 +18%、暴击率 +8%（换装与过图保留）。",
		"elixir-aegis":          "饮用后 5 分钟内承伤 -15%、移动速度 +12%（换装与过图保留）。",
		"feast-starlight":       "享用后 5 分钟内每秒回血 +8、伤害与治疗 +10%。",
		"scroll-haste":          "疾风卷轴：3 分钟内移速 +25%、技能冷却 -10%。",
		"potion-purify":         "净化药水：驱散所有负面减益，恢复 20% 生命/法力与 30 点体力（共享药水冷却）。",
		"crystal-hearth":        "归途水晶：立即传送回晨曦港圣殿喷泉并恢复全满生命与法力。",
		"zenith-blade":          "轻盈的疾风长剑，适合初探以太尖塔的冒险者。",
		"celestial-staff":       "共鸣星光的史诗法杖，兼顾生命、法力与法术强度。",
		"aether-relic-blade":    "蕴含星辉之力的 5★ 星铸神兵，大幅提升输出与移速。",
		"knight-cuirass":        "风起骑士制式胸甲，稳固前排承伤能力。",
		"starweave-robe":        "星纱织就的史诗法袍，提供充沛法力与战力加成。",
		"aether-aegis-plate":    "星穹合金锻造的 5★ 圣盾胸甲，极高生命与攻防兼备。",
		"windsong-signet":       "轻盈银戒，显著提升移动速度与敏捷走位。",
		"dawn-emblem":           "以太尖塔征服者专属 5★ 徽记，全面强化战斗属性。",
		"glacier-blade":         "霜塔圣殿淬炼的极寒利刃，锋芒凌厉。",
		"frostweave-mantle":     "冰晶丝线织成的史诗披风，高额生命与法力。",
		"sovereign-sigil":       "冰霜君主掉落的 5★ 寒霜纹章，顶级爆发饰品。",
		"astral-greatsword":     "苍穹圣殿星尘熔铸的终极 5★ 圣剑，拥有最高战力加成。",
		"astral-plate":          "天穹圣光加护的 5★ 圣铠，提供顶级生命与全属性。",
		"crown-of-eternity":     "击败天穹裁决者的 5★ 永昼王冠，全能巅峰饰品。",
		"starter-blade":         "风起制式轻盈短剑，初入风起大陆的随身武器。",
		"starter-cuirass":       "柔韧的加固皮甲，适合圣殿斥候日常探索。",
		"starter-charm":         "共鸣微风气息的罗盘饰物，轻盈步伐。",
		"starlight-helm":        "镶嵌霜蓝星石的樱粉缎带花朵发夹，轻盈灵动，兼具防御与战力。",
		"crescent-pendant":      "静谧星辉流转的弦月吊坠，平衡生命与法力。",
		"lionheart-pauldrons":   "镌刻风狮徽记的翠金护肩，提升近战威势。",
		"windwing-cloak":        "绣有风翼符文的绯红披风，令滑翔与疾行更为敏捷。",
		"moonsilk-shirt":        "风起工坊织就的月丝礼服衬衣，轻薄舒适。",
		"aether-order-tabard":   "以太骑士团荣誉战袍，彰显圣殿守护者身份。",
		"mithril-bracers":       "刻有奥术回路的秘银护腕，引导元素流动。",
		"dragonscale-gauntlets": "龙鳞精制的分段护手，挥击迅捷有力。",
		"obsidian-belt":         "嵌有暖珀星石的黑曜束带，稳固身形与体魄。",
		"sanctum-greaves":       "受七神祝福的深蓝护腿，提供厚实生命加成。",
		"silverwing-boots":      "羽翼般轻盈的银翼战靴，显著提升移动速度。",
		"crimson-signet":        "赤焰淬炼的秘印之戒，强化攻势与耐力。",
		"amethyst-band":         "涌动星流的紫晶指环，增幅法力储备与威力。",
		"phoenix-ember-charm":   "散发炽热余烬的凤羽护符，持续鼓舞斗志。",
		"astral-aegis-shield":   "星穹微光凝结的副手圆盾，守护前线阵脚。",
		"valkyrie-diadem":       "双侧白羽与风神碧晶织就的羽翼发夹，优雅飘逸，兼顾输出与法力。",
		"astral-crown":          "苍穹圣殿 5★ 丝绒星月发箍，缀以鎏金弯月与星曜晶石，汇聚星辉之力。",
		"zephyr-amulet":         "轻风环绕的苍穹吊坠，提升战力与移动速度。",
		"frostfang-pauldrons":   "霜塔极钢锻造的冰晶护肩，厚实生命与战力加成。",
		"seraphim-mantle":       "星光丝绒织就的 5★ 圣光披风，大幅提升机动与生存。",
		"runic-vambraces":       "铭刻星穹秘纹的鎏金护腕，放大元素共鸣。",
		"starforged-gauntlets":  "星银精铸的寒霜护手，让每一次挥击更为凌厉。",
		"celestial-girdle":      "嵌有星辉琥珀的骑士束带，全面巩固体魄与法力。",
		"glacial-cuisses":       "秘银极冰打造的圣殿护腿，攻守兼备。",
		"astral-greaves":        "苍穹圣殿 5★ 鎏金护腿，顶级生命与全属性增幅。",
		"windstrider-boots":     "风起疾风祝圣的羽翼战靴，显著提升移动速度。",
		"sunfire-band":          "流淌暖阳火辉的秘金指环，强化爆发伤害。",
		"lunaria-signet":        "5★ 银月星晶指环，涌动充沛法力与星辉威力。",
		"starlight-chalice":     "5★ 圣殿秘宝圣杯，蕴含不竭星露与全能增幅。",
		"radiant-aegis":         "晨曦圣光灌注的副手秘银盾，大幅提升承伤与战力。",
		"aether-grimoire":       "悬浮身侧的 5★ 星穹魔典，提供顶级法力与攻击加成。",
		"starlight-wand":        "轻巧灵动的星月短杖，挥舞间引动璀璨星辉。",
		"windcleaver-axe":       "重心均衡的风行单手战斧，出招迅疾干脆。",
		"silverwing-crossbow":   "精工锻造的银翼重型连弩，兼顾远程火力与机动。",
		"gleam-handbow":         "单手即可疾射的微光手弩，身法敏捷轻快。",
		"windwood-buckler":      "镶钉银叶木打造的轻巧圆盾，适合游侠与护卫。",
		"thorned-bulwark":       "外缘布满精钢尖刺的荆棘战盾，攻守兼备。",
		"celestial-codex":       "鎏金锁扣封印的星辰秘典，蕴含充沛法力与奥术共鸣。",
		"royal-tower-shield":    "5★ 天穹城王室纹章重方盾，提供顶级生命与防御守护。",
		"sakura-kimono":         "樱粉短外搭与百褶裙构成的春日礼装，清新元气。",
		"academy-sailor-dress":  "蝴蝶结水手领与百褶裙的圣殿学园礼裙，优雅端庄。",
		"rose-witch-gown":       "5★ 绯红蔷薇夜宴华服，暗纹流光彰显尊贵气质。",
		"azure-academy-uniform": "5★ 苍蓝冰霜学园典藏礼裙，银纹点缀轻盈飘逸。",
		"sakura-bow":            "斜缀发梢的樱粉大蝴蝶结发带，配珍珠星扣与垂坠缎带。",
		"cat-ear-band":          "5★ 暗夜丝绒蕾丝猫耳发箍，配粉晶内耳与金色小铃铛。",
		"seraph-wings":          "5★ 半展开六羽洁白天使光翼，配鎏金羽骨与星辉核心。",
		"ribbon-cape":           "后腰华丽绯樱大蝴蝶结与双条长垂飘带，优雅灵动。",
		"gem-ruby":              "可镶嵌宝石 · 攻击 +16 · 伤害 +3%。右键或在角色锻造页镶嵌至装备。",
		"gem-sapphire":          "可镶嵌宝石 · 法力 +30 · 冷却 -4%。右键或在角色锻造页镶嵌至装备。",
		"gem-emerald":           "可镶嵌宝石 · 生命 +75 · 移速 +0.35。右键或在角色锻造页镶嵌至装备。",
		"gem-topaz":             "可镶嵌宝石 · 暴击 +4% · 攻击 +8。右键或在角色锻造页镶嵌至装备。",
		"gem-amethyst":          "可镶嵌宝石 · 元素反应 +12% · 暴击 +2%。右键或在角色锻造页镶嵌至装备。",
		"gem-diamond":           "5★ 传奇宝石 · 生命 +55 · 攻击 +14 · 暴击 +3% · 冷却 -3%。",
		"iron-ore":              "野外采集矿石 · 锻造武器、胸甲与以太强化碎片的核心原料。",
		"sunleaf-herb":          "野外采集草药 · 炼金调配生命/法力药剂与战斗合剂的核心原料。",
		"frost-fish":            "野外垂钓鲜鱼 · 烹饪烤鱼与星辉盛宴的珍贵海产食材。",
		"wild-meat":             "野外狩猎兽肉 · 烹饪蜂蜜烤肉与团本盛宴的优质食材。",
		"arcane-gear":           "远古遗迹零件 · 工程制造迅捷卷轴、归乡石与精密饰品的核心部件。",
		"starlight-essence":     "星脉凝聚精粹 · 高阶炼金、锻造、工程与宝石附魔制造的稀有灵材。",
		"cooked-frostfish":      "烹饪料理 · 食用立即恢复 35% 最大生命与 30 点体力。",
		"cooked-roast":          "烹饪料理 · 食用立即恢复 45% 最大生命并激活星辉盛宴战斗增益。",
		"cooked-skewers":        "烹饪料理 · 恢复 30% 生命，5 分钟内暴击 +6% · 移速 +10%。",
		"feast-royal":           "传说团本盛宴 · 恢复 60% 生命与 50% 法力，并为 15m 内所有友军施加星辉盛宴增益。",
		"flask-arcane":          "高阶炼金合剂 · 5 分钟每秒回蓝 +5，技能冷却 -10%，元素反应增伤 +15%。",
		"whetstone-star":        "锻造武器磨石 · 5 分钟内武器伤害 +12%，暴击率 +6%。",
		"arcane-bomb":           "工程战斗装置 · 对 10m 范围内敌方造成奥术爆炸伤害，并打断首领/魔物施法！",
		"rocket-boots":          "工程火箭推进 · 12 秒内移速 +55% 并瞬间恢复 50 点体力。",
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
		"Enter the Aether Spire":      "进入以太尖塔",
		"Defeat Aether Sentinel":      "击败以太守卫",
		"Defeat Aether Sentinel (3x)": "击败以太守卫 (3次)",
		"Collect Aether Shards":       "收集以太碎片",
		"Gather Aether Shards":        "收集以太碎片",
		"Defeat Glacial Sovereign":    "击败冰霜君主",
		"Defeat Astral Arbiter":       "击败天穹裁决者",
	}
	zhBotNames = map[string]string{
		"Velo (AI)":    "薇洛 (AI)",
		"Seraphy (AI)": "塞拉菲 (AI)",
		"Lumi (AI)":    "星璃 (AI)",
		"Vanguard AI":  "先锋 AI",
		"Cleric AI":    "牧师 AI",
		"Arcanist AI":  "秘术师 AI",
	}
	zhEquipSlotNames = [3]string{"武器", "防具", "饰品"}
)

func zhClass(cls data.ClassDef) string {
	if s, ok := lookupLocale("class", cls.ID); ok {
		return s
	}
	return cls.Name
}

func zhRole(role string) string {
	if s, ok := lookupLocale("role", strings.ToLower(role)); ok {
		return s
	}
	return role
}

func zhSkill(sk data.SkillSlotDef) string {
	if s, ok := lookupLocale("skill", sk.ID); ok {
		return s
	}
	return sk.Label
}

func zhName(raw string) string {
	// All translation keys in the four maps below are ASCII English; skip 4 map
	// hash lookups immediately for already-localized Chinese UTF-8 names.
	if len(raw) == 0 || raw[0] >= 0x80 {
		return raw
	}
	for _, ns := range [...]string{"encounter", "skilllabel", "itemname", "bot"} {
		if s, ok := lookupLocale(ns, raw); ok {
			return s
		}
	}
	return raw
}

func zhItemByID(bundle *data.Bundle, id string) string {
	if id == "" {
		return "空槽位"
	}
	if s, ok := lookupLocale("item", id); ok {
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
	if s, ok := lookupLocale("itemdesc", id); ok {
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
		return tr("rarity.empty"), core.RGBA(0x475569, 0.55), core.RGBA(0x0f172a, 0.65)
	}
	def, ok := bundle.Items.Item(id)
	if !ok {
		return tr("rarity.common"), core.RGBA(0x64748b, 0.7), core.RGBA(0x1e293b, 0.8)
	}
	// The border follows the accessibility palette (accessibility.go); the label always carries the star count as the non-color cue.
	p := a11yParams{Palette: activeRenderSettings().Palette}
	switch {
	case def.HasTag("legendary"):
		return tr("rarity.legendary"), p.rarityColor(rarityLegendary), core.RGBA(0x78350f, 0.45)
	case def.HasTag("epic"):
		return tr("rarity.epic"), p.rarityColor(rarityEpic), core.RGBA(0x581c87, 0.42)
	case def.HasTag("rare"):
		return tr("rarity.rare"), p.rarityColor(rarityRare), core.RGBA(0x0c4a6e, 0.42)
	case def.HasTag("uncommon"):
		return tr("rarity.uncommon"), p.rarityColor(rarityUncommon), core.RGBA(0x064e3b, 0.40)
	default:
		border := core.RGB(0x34d399)
		if p.Palette != paletteDefault {
			border = p.rarityColor(rarityCommon)
		}
		return tr("rarity.material"), border, core.RGBA(0x064e3b, 0.40)
	}
}

func zhEquipSlotLabel(equipKind string) string {
	switch equipKind {
	case "weapon":
		return "主手武器"
	case "armor":
		return "胸甲"
	case "trinket":
		return "饰品 1"
	case "head":
		return "头盔"
	case "neck":
		return "项链"
	case "shoulder":
		return "护肩"
	case "cloak":
		return "披风"
	case "shirt":
		return "衬衣"
	case "tabard":
		return "战袍"
	case "wrist":
		return "护腕"
	case "hands":
		return "护手"
	case "waist":
		return "腰带"
	case "legs":
		return "护腿"
	case "feet":
		return "战靴"
	case "ring1":
		return "戒指 1"
	case "ring2":
		return "戒指 2"
	case "trinket2":
		return "饰品 2"
	case "offhand":
		return "副手"
	default:
		return "装备"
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
	if s, ok := lookupLocale("questtitle", title); ok {
		return s
	}
	return title
}

// zhQuestSummary localizes a server quest summary (data.QuestSummary): " · "-joined objective labels, each optionally followed by " (got/need)" and " ✓". Labels resolve through the objective namespace in the active locale.
func zhQuestSummary(summary string) string {
	parts := strings.Split(summary, " · ")
	for i, part := range parts {
		label, suffix := part, ""
		if j := strings.LastIndex(part, " ("); j > 0 && (strings.HasSuffix(part, ")") || strings.HasSuffix(part, ") ✓")) {
			label, suffix = part[:j], part[j:]
		}
		if s, ok := lookupLocale("objective", label); ok {
			label = s
		}
		parts[i] = label + suffix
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

// zhNoticeExact translates the server's fixed English ProfileUpdate notices that carry no parameters.
var zhNoticeExact = map[string]string{
	"Unlocked and equipped new outfit":                 "已解锁并穿戴新时装",
	"Left party":                                       "已离开队伍",
	"Party full or member already joined":              "队伍已满或该成员已在队中",
	"Party Trinity already complete":                   "队伍铁三角已齐全",
	"Updated party difficulty":                         "已更新队伍难度",
	"Updated party target wing":                        "已更新队伍目标秘境",
	"Declined ready check; left dungeon queue":         "已拒绝就位确认，退出地下城队列",
	"Left dungeon matchmaking queue":                   "已退出地下城匹配队列",
	"Ready check complete: all members ready!":         "就位确认完成：全员就绪！",
	"Ready check timed out; left dungeon queue":        "就位确认超时，已退出地下城队列",
	"Mount is not unlocked yet":                        "该坐骑尚未解锁",
	"Mounts cannot be summoned inside dungeons":        "副本内无法召唤坐骑",
	"Need more Gold or Aether Shards to upgrade skill": "金币或以太碎片不足，无法升级技能",
	"Unlock this outfit in Shop or Wardrobe first":     "请先在商城或衣橱解锁该时装",
	"Updated cosmetic visibility":                      "已更新外观显示设置",
	"Updated eye color":                                "已更换瞳色",
	"Updated hair color":                               "已更换发色",
}

// zhQueueModes and zhLootModes translate the labels the server formats into "Queued for %s (%s)" and "Loot mode: %s". Older servers tagged the raid queue labels "(Cross-Realm)"; they translate without the tag, because there is no cross-realm directory behind it.
var (
	zhQueueModes = map[string]string{
		"Dungeon":                             "地下城",
		"Random Dungeon":                      "随机地下城",
		"Random 10-Player Raid":               "随机 10 人团队副本",
		"10-Player Raid Finder":               "10 人团队查找器",
		"Random 10-Player Raid (Cross-Realm)": "随机 10 人团队副本",
		"10-Player Raid Finder (Cross-Realm)": "10 人团队查找器",
	}
	zhLootModes = map[string]string{
		"Personal Loot":     "个人拾取",
		"Free-for-All":      "自由拾取",
		"Need Before Greed": "需求优先",
		"Master Looter":     "队长分配",
	}
)

// zhNoticePattern translates the parameterised English notices the server formats with fmt.Sprintf.
func zhNoticePattern(raw string) (string, bool) {
	if rest, ok := strings.CutPrefix(raw, "Unlocked mount: "); ok {
		return "已解锁坐骑：" + zhName(rest), true
	}
	if rest, ok := strings.CutPrefix(raw, "Selected mount: "); ok {
		return "已选择坐骑：" + zhName(rest), true
	}
	if rest, ok := strings.CutPrefix(raw, "Summoned mount: "); ok {
		if i := strings.LastIndex(rest, " (+"); i > 0 && strings.HasSuffix(rest, "% speed)") {
			pct := strings.TrimSuffix(rest[i+len(" (+"):], "% speed)")
			return fmt.Sprintf("已召唤坐骑：%s（移速 +%s%%）", zhName(rest[:i]), pct), true
		}
		return "已召唤坐骑：" + zhName(rest), true
	}
	if rest, ok := strings.CutPrefix(raw, "Collected "); ok {
		if name, ok := strings.CutSuffix(rest, " (+10 Max Stamina)"); ok {
			return "已收集 " + zhName(name) + "（最大体力 +10）", true
		}
		return "已收集 " + zhName(rest), true
	}
	if rest, ok := strings.CutPrefix(raw, "Queued for "); ok {
		if i := strings.LastIndex(rest, " ("); i > 0 && strings.HasSuffix(rest, ")") {
			mode, diff := rest[:i], strings.TrimSuffix(rest[i+2:], ")")
			if zh, ok := lookupLocale("queue", mode); ok {
				mode = zh
			}
			return fmt.Sprintf("已加入匹配队列：%s（%s）", mode, zhDifficulty(diff)), true
		}
		return "已加入匹配队列：" + rest, true
	}
	if rest, ok := strings.CutPrefix(raw, "Cancelled buff: "); ok {
		return "已取消增益：" + rest, true
	}
	if rest, ok := strings.CutPrefix(raw, "Activated buff: "); ok {
		return "已激活增益：" + rest, true
	}
	if rest, ok := strings.CutPrefix(raw, "Blessed by Statue: "); ok {
		return "已获得" + rest, true
	}
	if rest, ok := strings.CutPrefix(raw, "Salvaged "); ok {
		var gold, shards int
		if i := strings.LastIndex(rest, " (+"); i > 0 {
			if _, err := fmt.Sscanf(rest[i:], " (+%dg, +%d shards)", &gold, &shards); err == nil {
				what := rest[:i]
				var n int
				if _, err := fmt.Sscanf(what, "%d gear", &n); err == nil && what == fmt.Sprintf("%d gear", n) {
					what = fmt.Sprintf("%d 件装备", n)
				} else {
					what = zhName(what)
				}
				return fmt.Sprintf("已分解 %s（+%d 金币，+%d 以太碎片）", what, gold, shards), true
			}
		}
		return "", false
	}
	var gold, shards int
	if _, err := fmt.Sscanf(raw, "Chest: +%dG +%d Shards", &gold, &shards); err == nil && raw == fmt.Sprintf("Chest: +%dG +%d Shards", gold, shards) {
		return fmt.Sprintf("开启宝箱：+%d 金币，+%d 以太碎片", gold, shards), true
	}
	if rest, ok := strings.CutPrefix(raw, "Upgraded "); ok {
		if i := strings.LastIndex(rest, " to Lv."); i > 0 {
			return fmt.Sprintf("技能「%s」已升至 Lv.%s", zhName(rest[:i]), rest[i+len(" to Lv."):]), true
		}
	}
	if rest, ok := strings.CutPrefix(raw, "Recruited "); ok {
		if n, ok := strings.CutSuffix(rest, " Trinity companion(s)"); ok {
			return "已招募 " + n + " 名铁三角同伴", true
		}
		if name, ok := strings.CutSuffix(rest, " into party"); ok {
			return "已邀请 " + zhName(name) + " 加入队伍", true
		}
	}
	if rest, ok := strings.CutPrefix(raw, "Removed "); ok {
		if name, ok := strings.CutSuffix(rest, " from party"); ok {
			return "已将 " + zhName(name) + " 移出队伍", true
		}
	}
	if rest, ok := strings.CutPrefix(raw, "Created party "); ok {
		return "已创建队伍：" + rest, true
	}
	if rest, ok := strings.CutPrefix(raw, "Joined party "); ok {
		return "已加入队伍：" + rest, true
	}
	if rest, ok := strings.CutPrefix(raw, "Loot mode: "); ok {
		if zh, ok := lookupLocale("loot", rest); ok {
			rest = zh
		}
		return "拾取模式：" + rest, true
	}
	return "", false
}

// noticeText is a server notice in the UI language. Coded notices (protocol.Noticef, protocol.ReasonNotice) render from the srvnotice and reason locale tables of the active language. Free text comes only from older servers: zh-CN translates their English notices (zhNotice), en shows them as sent.
func noticeText(raw string) string {
	if s, ok := renderCodedNotice(raw); ok {
		return s
	}
	if currentLocale() == localeEn && !hasHan(raw) {
		return raw
	}
	return zhNotice(raw)
}

func zhNotice(raw string) string {
	if raw == "" {
		return ""
	}
	if s, ok := renderCodedNotice(raw); ok {
		return s
	}
	if s, ok := lookupLocale("notice", raw); ok {
		return s
	}
	if s, ok := zhNoticePattern(raw); ok {
		return s
	}
	// Keystone results and loot are joined with " · " (e.g. "<keystone> · Loot: ..."): translate each part on its own.
	if parts := strings.Split(raw, " · "); len(parts) > 1 {
		for i, part := range parts {
			parts[i] = zhNotice(part)
		}
		return strings.Join(parts, " · ")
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
	if raw == "Outfit follows equipped armor" {
		return "服装外观已恢复为跟随当前装备"
	}
	if raw == "Changed outfit" {
		return "已切换时装幻化"
	}
	if raw == "Unlocked and equipped new outfit" {
		return "已解锁并穿戴新时装"
	}
	if raw == "Updated weapon transmog" {
		return "已切换武器幻化"
	}
	if raw == "Sorted bag" {
		return "背包已按品质与部位整理"
	}
	if raw == "No junk gear to salvage" {
		return "背包里没有可清理的重复或低级装备"
	}
	if raw == "Only equippable gear can be salvaged" {
		return "仅装备类物品可分解"
	}
	if rest, ok := strings.CutPrefix(raw, "Salvaged "); ok {
		return "已分解 " + rest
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
	if s, ok := renderCodedNotice(text); ok {
		return s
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
	case "Mythic Ascent":
		return "史诗秘境"
	case "Normal", "":
		return "普通"
	default:
		// Difficulty notices carry data.DifficultyDef labels, which are already Chinese.
		return name
	}
}

func zhDifficultyByID(d uint8) string {
	switch d {
	case 1:
		return "英雄"
	case 2:
		return "史诗"
	case 3:
		return "史诗秘境"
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
