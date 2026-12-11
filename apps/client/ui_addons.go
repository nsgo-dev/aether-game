package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/input"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// AddonID identifies one modular built-in UI plugin.
const (
	AddonMiniDPS      = "mini_dps"
	AddonExtraBar     = "extra_bar"
	AddonSysMonitor   = "sys_monitor"
	AddonBossMods     = "boss_mods"
	AddonAutoAssist   = "auto_assist"
	AddonCleanUI      = "clean_ui"
)

type uiAddonDef struct {
	id      string
	name    string
	tag     string
	version string
	desc    string
	defOn   bool
	color   uint32
}

var uiAddonCatalog = []uiAddonDef{
	{id: AddonExtraBar, name: "ExtraBar · 扩展副动作条", tag: "动作条", version: "v1.4", desc: "在主动作条上方增加 6 格快捷消耗品与工程道具栏，一键使用合剂/料理/磨刀石/推进器", defOn: false, color: 0xd97706},
	{id: AddonMiniDPS, name: "MiniDPS · 迷你战斗统计", tag: "战斗", version: "v1.2", desc: "在左侧小队框架下方常驻显示精简实时 DPS、HPS、暴击率与仇恨监控条", defOn: false, color: 0xdc2626},
	{id: AddonSysMonitor, name: "SysMonitor · 性能与坐标条", tag: "信息", version: "v1.1", desc: "显示实时帧率、帧耗时、网络模式与角色三维坐标 (X, Y, Z)", defOn: false, color: 0x0284c7},
	{id: AddonBossMods, name: "BossMods · 首领机制预警", tag: "副本", version: "v2.0", desc: "强化副本首领读条打断提醒、阶段预警与大世界事件倒计时提示条", defOn: true, color: 0x7c3aed},
	{id: AddonAutoAssist, name: "AutoAssist · 智能自动拾取", tag: "效率", version: "v1.3", desc: "靠近地面战利品 3.5 米内自动触发一键拾取，减少刷怪操作负担", defOn: true, color: 0x16a34a},
	{id: AddonCleanUI, name: "CleanUI · 沉浸极简界面", tag: "布局", version: "v1.0", desc: "隐藏右侧任务追踪与网络状态等非核心外框，保留血条、小地图与动作条便于看景", defOn: false, color: 0x0d9488},
}

type keybindSlotDef struct {
	action     string
	label      string
	category   string
	defaultKey string
	compactKey string
}

var rebindableKeybinds = []keybindSlotDef{
	{action: "skill1", label: "技能槽 1（普攻连招）", category: "动作条", defaultKey: "1", compactKey: "1"},
	{action: "skill2", label: "技能槽 2（核心战技）", category: "动作条", defaultKey: "2", compactKey: "2"},
	{action: "skill3", label: "技能槽 3（护盾/减伤）", category: "动作条", defaultKey: "3", compactKey: "3"},
	{action: "skill4", label: "技能槽 4（打断/控制）", category: "动作条", defaultKey: "4", compactKey: "4"},
	{action: "skill5", label: "技能槽 5（元素战技）", category: "动作条", defaultKey: "5", compactKey: "q"},
	{action: "skill6", label: "技能槽 6（元素爆发）", category: "动作条", defaultKey: "6", compactKey: "r"},
	{action: "use_hp", label: "生命药水", category: "动作条", defaultKey: "q", compactKey: "5"},
	{action: "use_mp", label: "法力药水", category: "动作条", defaultKey: "7", compactKey: "6"},
	{action: "mount", label: "召唤 / 收起坐骑", category: "行动", defaultKey: "z", compactKey: "z"},
	{action: "interact", label: "互动 / 对话 / 采集", category: "行动", defaultKey: "e", compactKey: "e"},
	{action: "character", label: "角色面板", category: "界面", defaultKey: "c", compactKey: "c"},
	{action: "bag", label: "背包与强化", category: "界面", defaultKey: "b", compactKey: "b"},
	{action: "quest_log", label: "任务日志", category: "界面", defaultKey: "l", compactKey: "l"},
	{action: "minimap", label: "世界大地图", category: "界面", defaultKey: "m", compactKey: "m"},
	{action: "professions", label: "专业工坊", category: "界面", defaultKey: "k", compactKey: "k"},
	{action: "pets", label: "伙伴与召唤中心", category: "界面", defaultKey: "f4", compactKey: "f4"},
	{action: "achievements", label: "成就与称号殿堂", category: "界面", defaultKey: "f5", compactKey: "f5"},
	{action: "events", label: "活动与赛季中心", category: "界面", defaultKey: "f6", compactKey: "f6"},
	{action: "addons", label: "UI 插件与快捷键", category: "界面", defaultKey: "f7", compactKey: "f7"},
	{action: "ops", label: "运营与安全中心", category: "界面", defaultKey: "f8", compactKey: "f8"},
	{action: "realm", label: "荣耀殿堂（PvP/声望/庄园/排行/图鉴）", category: "界面", defaultKey: "f9", compactKey: "f9"},
}

type gearLoadoutPreset struct {
	Name    string                       `json:"name"`
	Saved   bool                         `json:"saved"`
	Items   [protocol.EquipSlots]string  `json:"items"`
	TitleID uint8                        `json:"titleId,omitempty"`
}

type persistedUIConfig struct {
	Addons          map[string]bool      `json:"addons,omitempty"`
	Keybinds        map[string]string    `json:"keybinds,omitempty"`
	MinimapZoom     float32              `json:"minimapZoom,omitempty"`
	MinimapRotate   bool                 `json:"minimapRotate,omitempty"`
	MinimapFilters  uint8                `json:"minimapFilters,omitempty"` // bit0=gather, bit1=mobs, bit2=npc, bit3=pets
	ActionBarLocked bool                 `json:"actionBarLocked,omitempty"`
	GearPresets     [2]gearLoadoutPreset `json:"gearPresets,omitempty"`
}

const (
	mmFilterGather uint8 = 1 << 0
	mmFilterMobs   uint8 = 1 << 1
	mmFilterNPCs   uint8 = 1 << 2
	mmFilterPets   uint8 = 1 << 3
	mmFilterAll    uint8 = mmFilterGather | mmFilterMobs | mmFilterNPCs | mmFilterPets
)

type extraBarSlotSpec struct {
	itemID string
	label  string
	short  string
}

var extraBarSlots = [6]extraBarSlotSpec{
	{itemID: "elixir-fury", label: "狂战合剂", short: "狂战"},
	{itemID: "feast-starlight", label: "星辉盛宴", short: "盛宴"},
	{itemID: "whetstone-star", label: "星铁磨刀石", short: "磨刀"},
	{itemID: "rocket-boots", label: "疾风推进器", short: "推进"},
	{itemID: "cooked-skewers", label: "星焰烤串", short: "烤串"},
	{itemID: "potion-purify", label: "净化药水", short: "净化"},
}

func defaultUIAddons() map[string]bool {
	m := make(map[string]bool, len(uiAddonCatalog))
	for _, ad := range uiAddonCatalog {
		m[ad.id] = ad.defOn
	}
	return m
}

func defaultUIKeybinds() map[string]string {
	m := make(map[string]string, len(rebindableKeybinds))
	for _, kb := range rebindableKeybinds {
		m[kb.action] = kb.defaultKey
	}
	return m
}

func uiConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "aether-game", "ui_config.json")
}

func (a *clientApp) initUISystems() {
	a.uiAddons = defaultUIAddons()
	a.uiKeybinds = defaultUIKeybinds()
	a.gearPresets = [2]gearLoadoutPreset{
		{Name: "配装方案 1"},
		{Name: "配装方案 2"},
	}
	if !a.opts.ephemeralSave {
		if path := uiConfigPath(); path != "" {
			if raw, err := os.ReadFile(path); err == nil {
				var cfg persistedUIConfig
				if json.Unmarshal(raw, &cfg) == nil {
					for k, v := range cfg.Addons {
						a.uiAddons[k] = v
					}
					for k, v := range cfg.Keybinds {
						if v != "" {
							a.uiKeybinds[k] = strings.ToLower(v)
						}
					}
					if cfg.MinimapZoom >= 0.7 && cfg.MinimapZoom <= 1.6 {
						a.minimapZoom.Set(cfg.MinimapZoom)
					}
					a.minimapRotate.Set(cfg.MinimapRotate)
					if cfg.MinimapFilters != 0 {
						a.minimapFilters.Set(cfg.MinimapFilters)
					}
					a.actionBarLocked.Set(cfg.ActionBarLocked)
					for i := range 2 {
						if cfg.GearPresets[i].Name != "" {
							a.gearPresets[i] = cfg.GearPresets[i]
						}
					}
				}
			}
		}
	}
	a.applyAllKeybinds()
}

func (a *clientApp) saveUIConfig() {
	if a.opts.ephemeralSave {
		return
	}
	path := uiConfigPath()
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	cfg := persistedUIConfig{
		Addons:          a.uiAddons,
		Keybinds:        a.uiKeybinds,
		MinimapZoom:     a.minimapZoom.Get(),
		MinimapRotate:   a.minimapRotate.Get(),
		MinimapFilters:  a.minimapFilters.Get(),
		ActionBarLocked: a.actionBarLocked.Get(),
		GearPresets:     a.gearPresets,
	}
	if data, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.WriteFile(path, data, 0o644)
	}
}

func (a *clientApp) addonEnabled(id string) bool {
	if a.uiAddonVer != nil {
		_ = a.uiAddonVer.Get()
	}
	return a.uiAddons[id]
}

func (a *clientApp) setAddonEnabled(id string, on bool) {
	if a.uiAddons == nil {
		a.uiAddons = defaultUIAddons()
	}
	a.uiAddons[id] = on
	if a.uiAddonVer != nil {
		a.uiAddonVer.Set(a.uiAddonVer.Get() + 1)
	}
	a.saveUIConfig()
}

func (a *clientApp) keybindKey(action string) string {
	if a.uiKeybindVer != nil {
		_ = a.uiKeybindVer.Get()
	}
	if k := a.uiKeybinds[action]; k != "" {
		return k
	}
	for _, kb := range rebindableKeybinds {
		if kb.action == action {
			return kb.defaultKey
		}
	}
	return ""
}

func formatKeyLabel(k string) string {
	k = strings.TrimSpace(strings.ToLower(k))
	if k == "" {
		return "-"
	}
	if k == "space" {
		return "SPACE"
	}
	return strings.ToUpper(k)
}

func (a *clientApp) keybindDisplay(action string) string {
	return formatKeyLabel(a.keybindKey(action))
}

func (a *clientApp) applyAllKeybinds() {
	if a.actions == nil {
		return
	}
	for _, kb := range rebindableKeybinds {
		k := a.uiKeybinds[kb.action]
		if k == "" {
			k = kb.defaultKey
		}
		a.actions.Unbind(kb.action)
		if kb.action == "mount" && k == "z" {
			a.actions.Bind(kb.action, input.KeyCode("KeyZ"), input.Key("z"))
		} else {
			a.actions.Bind(kb.action, input.Key(k))
		}
	}
}

// rebindAction assigns newKey to action, swapping away any conflicting rebindable action.
func (a *clientApp) rebindAction(action, newKey string) {
	newKey = strings.TrimSpace(strings.ToLower(newKey))
	if newKey == "" || newKey == "escape" || newKey == "enter" || newKey == "w" || newKey == "a" || newKey == "s" || newKey == "d" {
		return
	}
	if a.uiKeybinds == nil {
		a.uiKeybinds = defaultUIKeybinds()
	}
	oldKey := a.uiKeybinds[action]
	for otherAct, k := range a.uiKeybinds {
		if otherAct != action && k == newKey {
			a.uiKeybinds[otherAct] = oldKey
			break
		}
	}
	a.uiKeybinds[action] = newKey
	a.applyAllKeybinds()
	if a.uiKeybindVer != nil {
		a.uiKeybindVer.Set(a.uiKeybindVer.Get() + 1)
	}
	a.capturingKeyAction.Set("")
	a.saveUIConfig()
	a.appendLocalSystemChat(fmt.Sprintf("已将【%s】快捷键更新为 [%s]", a.keybindLabelZh(action), formatKeyLabel(newKey)))
}

func (a *clientApp) keybindLabelZh(action string) string {
	for _, kb := range rebindableKeybinds {
		if kb.action == action {
			return kb.label
		}
	}
	return action
}

func (a *clientApp) applyKeybindPreset(compact bool) {
	if a.uiKeybinds == nil {
		a.uiKeybinds = make(map[string]string, len(rebindableKeybinds))
	}
	for _, kb := range rebindableKeybinds {
		if compact {
			a.uiKeybinds[kb.action] = kb.compactKey
		} else {
			a.uiKeybinds[kb.action] = kb.defaultKey
		}
	}
	a.applyAllKeybinds()
	if a.uiKeybindVer != nil {
		a.uiKeybindVer.Set(a.uiKeybindVer.Get() + 1)
	}
	a.capturingKeyAction.Set("")
	a.saveUIConfig()
}

func (a *clientApp) useBagItemByID(itemID string) bool {
	prof := a.profileSig.Get()
	if prof == nil || a.session == nil {
		return false
	}
	for _, bi := range prof.Bag {
		if bi.ItemID == itemID && bi.Count > 0 {
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdUseBagSlot, Arg: bi.Slot})
			return true
		}
	}
	a.appendLocalSystemChat(fmt.Sprintf("背包中暂无【%s】，可在专业工坊制造或商店购买", zhItemByID(a.bundle, itemID)))
	return false
}

func (a *clientApp) saveGearPreset(idx int) {
	if idx < 0 || idx >= len(a.gearPresets) {
		return
	}
	prof := a.profileSig.Get()
	if prof == nil {
		return
	}
	var titleID uint8
	if ac := a.activeAchView(); ac != nil {
		titleID = ac.ActiveTitle
	}
	a.gearPresets[idx] = gearLoadoutPreset{
		Name:    fmt.Sprintf("配装方案 %d", idx+1),
		Saved:   true,
		Items:   prof.Equipped,
		TitleID: titleID,
	}
	if a.uiAddonVer != nil {
		a.uiAddonVer.Set(a.uiAddonVer.Get() + 1)
	}
	a.saveUIConfig()
	a.appendLocalSystemChat(fmt.Sprintf("已保存当前装备与称号至【%s】", a.gearPresets[idx].Name))
}

func (a *clientApp) applyGearPreset(idx int) {
	if idx < 0 || idx >= len(a.gearPresets) || !a.gearPresets[idx].Saved || a.session == nil {
		a.appendLocalSystemChat("该配装方案尚未保存，请先点击【保存】记录当前配装")
		return
	}
	prof := a.profileSig.Get()
	if prof == nil {
		return
	}
	preset := a.gearPresets[idx]
	equippedCount := 0
	for slotIdx, wantItem := range preset.Items {
		if wantItem == "" || prof.Equipped[slotIdx] == wantItem {
			continue
		}
		for _, bi := range prof.Bag {
			if bi.ItemID == wantItem {
				_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEquipBagSlot, Arg: bi.Slot})
				equippedCount++
				break
			}
		}
	}
	if preset.TitleID > 0 {
		a.sendAchCmd(protocol.AchActEquipTitleBase + preset.TitleID)
	}
	a.appendLocalSystemChat(fmt.Sprintf("已切换至【%s】（换装 %d 件）", preset.Name, equippedCount))
}

// addonModal renders the dedicated UI Addons, Customizable Keybinds & Layout Center (F7).
func (a *clientApp) addonModal() core.Node {
	// ── Tab 0: Built-In Modular UI Plugins (2x3 symmetric grid) ────────────────
	addonCards := make([]core.Node, len(uiAddonCatalog))
	for i := range uiAddonCatalog {
		ad := uiAddonCatalog[i]
		col := core.RGB(ad.color)
		addonCards[i] = core.View{
			TestID: fmt.Sprintf("addon-card-%s", ad.id),
			StyleFunc: func() core.Style {
				on := a.addonEnabled(ad.id)
				bg := aeCreamCard
				bdr := aeCreamBorder
				bw := core.Points(1)
				if on {
					bg = core.RGB(0xfef9e7)
					bdr = col
					bw = 1.5
				}
				return core.Style{
					FlexGrow:     1,
					FlexBasis:    core.Pt(0),
					Background:   bg,
					BorderWidth:  bw,
					BorderColor:  bdr,
					CornerRadius: 12,
					Padding:      core.Symmetric(10, 12),
					Gap:          6,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 6},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, FlexGrow: 1},
							Children: []core.Node{
								core.Text{Content: ad.name, Style: core.Style{Color: aeNavy, FontSize: 12, FontWeight: core.FontWeightBold}},
								core.View{
									Style: core.Style{Background: col, CornerRadius: 999, Padding: core.Symmetric(1, 6)},
									Children: []core.Node{
										core.Text{Content: ad.tag, Style: core.Style{Color: core.RGB(0xffffff), FontSize: 9, FontWeight: core.FontWeightBold}},
									},
								},
							},
						},
						base.Button{
							TestID:  fmt.Sprintf("addon-toggle-%s", ad.id),
							OnPress: func(core.PressEvent) { a.setAddonEnabled(ad.id, !a.addonEnabled(ad.id)) },
							StyleFunc: func() core.Style {
								bg := aeCreamAlt
								if a.addonEnabled(ad.id) {
									bg = core.RGB(0x16a34a)
								}
								return core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(4, 12)}
							},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string {
										if a.addonEnabled(ad.id) {
											return "已启用"
										}
										return "未启用"
									},
									StyleFunc: func() core.Style {
										c := aeTextSubOnCr
										if a.addonEnabled(ad.id) {
											c = core.RGB(0xffffff)
										}
										return core.Style{Color: c, FontSize: 10, FontWeight: core.FontWeightBold}
									},
								},
							},
						},
					},
				},
				core.Text{Content: ad.desc, Style: core.Style{Color: aeTextMutedOnCr, FontSize: 10.5}},
				core.Text{Content: fmt.Sprintf("内置模块 %s · 开关即时生效并自动保存", ad.version), Style: core.Style{Color: aeTextSubOnCr, FontSize: 9.5}},
			},
		}
	}

	addonQuickBar := core.View{
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeNavy,
			BorderWidth:    1.2,
			BorderColor:    aeGoldBorder,
			CornerRadius:   11,
			Padding:        core.Symmetric(8, 13),
		},
		Children: []core.Node{
			core.Text{
				ContentFunc: func() string {
					cnt := 0
					for _, ad := range uiAddonCatalog {
						if a.addonEnabled(ad.id) {
							cnt++
						}
					}
					return fmt.Sprintf("已加载内置 UI 插件 %d / %d · 支持热切换与本地配置持久化", cnt, len(uiAddonCatalog))
				},
				Style: core.Style{Color: aeGoldText, FontSize: 11.5, FontWeight: core.FontWeightBold},
			},
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 6},
				Children: []core.Node{
					base.Button{
						TestID: "addon-enable-all",
						OnPress: func(core.PressEvent) {
							for _, ad := range uiAddonCatalog {
								a.setAddonEnabled(ad.id, ad.id != AddonCleanUI)
							}
						},
						Style: core.Style{Background: aeGold, CornerRadius: 999, Padding: core.Symmetric(4, 11)},
						Children: []core.Node{
							core.Text{Content: "启用全套战斗插件", Style: core.Style{Color: aeGoldBtnText, FontSize: 10, FontWeight: core.FontWeightBold}},
						},
					},
					base.Button{
						TestID: "addon-reset-defaults",
						OnPress: func(core.PressEvent) {
							a.uiAddons = defaultUIAddons()
							a.uiAddonVer.Set(a.uiAddonVer.Get() + 1)
							a.saveUIConfig()
						},
						Style: core.Style{Background: core.RGBA(0xffffff, 0.14), CornerRadius: 999, Padding: core.Symmetric(4, 11)},
						Children: []core.Node{
							core.Text{Content: "恢复默认", Style: core.Style{Color: aeIvory, FontSize: 10, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}

	tabAddons := core.View{
		Style: core.Style{Gap: 9},
		Children: []core.Node{
			addonQuickBar,
			core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{addonCards[0], addonCards[1]}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{addonCards[2], addonCards[3]}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: []core.Node{addonCards[4], addonCards[5]}},
		},
	}

	// ── Tab 1: Interactive Customizable Keybinds ───────────────────────────────
	kbHeader := core.View{
		Style: core.Style{
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
			Background:     aeCreamAlt,
			BorderWidth:    1,
			BorderColor:    aeCreamBorder,
			CornerRadius:   11,
			Padding:        core.Symmetric(8, 12),
		},
		Children: []core.Node{
			core.Text{
				ContentFunc: func() string {
					if act := a.capturingKeyAction.Get(); act != "" {
						return fmt.Sprintf("正在为【%s】录按键：请按任意键绑定（按 Esc 取消）", a.keybindLabelZh(act))
					}
					return "点击任意按键胶囊即可录键改绑，冲突按键自动互换并同步刷新动作条角标"
				},
				StyleFunc: func() core.Style {
					col := aeNavy
					if a.capturingKeyAction.Get() != "" {
						col = core.RGB(0xdc2626)
					}
					return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 6},
				Children: []core.Node{
					base.Button{
						TestID:  "kb-preset-compact",
						OnPress: func(core.PressEvent) { a.applyKeybindPreset(true) },
						Style:   core.Style{Background: aeNavy, CornerRadius: 999, Padding: core.Symmetric(4, 10)},
						Children: []core.Node{
							core.Text{Content: "左手紧凑方案", Style: core.Style{Color: aeGoldText, FontSize: 10, FontWeight: core.FontWeightBold}},
						},
					},
					base.Button{
						TestID:  "kb-reset-all",
						OnPress: func(core.PressEvent) { a.applyKeybindPreset(false) },
						Style:   core.Style{Background: aeCreamCard, BorderWidth: 1, BorderColor: aeGoldBorder, CornerRadius: 999, Padding: core.Symmetric(4, 10)},
						Children: []core.Node{
							core.Text{Content: "恢复默认按键", Style: core.Style{Color: aeNavy, FontSize: 10, FontWeight: core.FontWeightBold}},
						},
					},
				},
			},
		},
	}

	kbRows := make([]core.Node, 0, (len(rebindableKeybinds)+1)/2)
	makeKBCell := func(kb keybindSlotDef) core.Node {
		return core.View{
			Style: core.Style{
				FlexGrow:       1,
				FlexBasis:      core.Pt(0),
				Direction:      core.Row,
				JustifyContent: core.JustifySpaceBetween,
				AlignItems:     core.AlignCenter,
				Background:     aeCreamCard,
				BorderWidth:    1,
				BorderColor:    aeCreamBorder,
				CornerRadius:   9,
				Padding:        core.Symmetric(5, 10),
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
					Children: []core.Node{
						core.View{
							Style: core.Style{Background: aeCreamAlt, CornerRadius: 999, Padding: core.Symmetric(1, 6)},
							Children: []core.Node{
								core.Text{Content: kb.category, Style: core.Style{Color: aeTextSubOnCr, FontSize: 9, FontWeight: core.FontWeightBold}},
							},
						},
						core.Text{Content: kb.label, Style: core.Style{Color: aeNavy, FontSize: 11, FontWeight: core.FontWeightSemibold}},
					},
				},
				base.Button{
					TestID: fmt.Sprintf("kb-bind-%s", kb.action),
					OnPress: func(core.PressEvent) {
						if a.capturingKeyAction.Get() == kb.action {
							a.capturingKeyAction.Set("")
						} else {
							a.capturingKeyAction.Set(kb.action)
							a.focusWorldRoot()
						}
					},
					StyleFunc: func() core.Style {
						capAct := a.capturingKeyAction.Get() == kb.action
						bg := aeNavy
						bdr := aeGoldBorder
						if capAct {
							bg = core.RGB(0xdc2626)
							bdr = core.RGB(0xfef08a)
						}
						return core.Style{
							MinWidth:       core.Pt(56),
							Background:     bg,
							BorderWidth:    1,
							BorderColor:    bdr,
							CornerRadius:   8,
							Padding:        core.Symmetric(3, 10),
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
						}
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string {
								if a.capturingKeyAction.Get() == kb.action {
									return "按键..."
								}
								return a.keybindDisplay(kb.action)
							},
							Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightBold},
						},
					},
				},
			},
		}
	}
	for i := 0; i < len(rebindableKeybinds); i += 2 {
		pair := []core.Node{makeKBCell(rebindableKeybinds[i])}
		if i+1 < len(rebindableKeybinds) {
			pair = append(pair, makeKBCell(rebindableKeybinds[i+1]))
		} else {
			pair = append(pair, core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0)}})
		}
		kbRows = append(kbRows, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: pair})
	}

	tabKeybinds := core.View{
		Style: core.Style{Gap: 8},
		Children: []core.Node{
			kbHeader,
			core.Scroll{
				Style: core.Style{Height: core.Pt(380)},
				Children: []core.Node{
					core.View{Style: core.Style{Gap: 6}, Children: kbRows},
				},
			},
		},
	}

	// ── Tab 2: Action Bar & Minimap Layout Configuration ───────────────────────
	layoutCard := func(title string, children ...core.Node) core.Node {
		all := make([]core.Node, 0, len(children)+1)
		all = append(all, core.Text{Content: title, Style: core.Style{Color: aeNavy, FontSize: 12.5, FontWeight: core.FontWeightBold}})
		all = append(all, children...)
		return core.View{
			Style: core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pt(0),
				Background:   aeCreamCard,
				BorderWidth:  1,
				BorderColor:  aeCreamBorder,
				CornerRadius: 12,
				Padding:      core.All(13),
				Gap:          8,
			},
			Children: all,
		}
	}

	miniPill := func(testID, label string, activeFn func() bool, onPress func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onPress() },
			StyleFunc: func() core.Style {
				bg := aeCreamAlt
				bdr := aeCreamBorder
				if activeFn() {
					bg = aeNavy
					bdr = aeGoldBorder
				}
				return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(4, 11)}
			},
			Children: []core.Node{
				core.Text{
					Content: label,
					StyleFunc: func() core.Style {
						c := aeNavy
						if activeFn() {
							c = aeGoldText
						}
						return core.Style{Color: c, FontSize: 10.5, FontWeight: core.FontWeightBold}
					},
				},
			},
		}
	}

	actionBarCard := layoutCard("动作条配置",
		core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "当前动作条分页", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 6},
					Children: []core.Node{
						miniPill("layout-bar-p1", "第 1 页 · 战斗", func() bool { return a.actionBarPage.Get() == 0 }, func() { a.actionBarPage.Set(0) }),
						miniPill("layout-bar-p2", "第 2 页 · 战备", func() bool { return a.actionBarPage.Get() == 1 }, func() { a.actionBarPage.Set(1) }),
					},
				},
			},
		},
		core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "锁定动作条防误切", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
				miniPill("layout-bar-lock", "动作条锁定", func() bool { return a.actionBarLocked.Get() }, func() {
					a.actionBarLocked.Set(!a.actionBarLocked.Get())
					a.saveUIConfig()
				}),
			},
		},
		core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "常驻 6 格扩展副动作条", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
				miniPill("layout-extrabar", "ExtraBar 副条", func() bool { return a.addonEnabled(AddonExtraBar) }, func() {
					a.setAddonEnabled(AddonExtraBar, !a.addonEnabled(AddonExtraBar))
				}),
			},
		},
	)

	minimapCard := layoutCard("小地图雷达配置",
		core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "雷达缩放比例", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 6},
					Children: []core.Node{
						miniPill("layout-mm-075", "广角", func() bool { return a.minimapZoom.Get() < 0.85 }, func() { a.minimapZoom.Set(0.75); a.saveUIConfig() }),
						miniPill("layout-mm-100", "标准", func() bool { z := a.minimapZoom.Get(); return z >= 0.85 && z <= 1.2 }, func() { a.minimapZoom.Set(1.0); a.saveUIConfig() }),
						miniPill("layout-mm-145", "近景", func() bool { return a.minimapZoom.Get() > 1.2 }, func() { a.minimapZoom.Set(1.45); a.saveUIConfig() }),
					},
				},
			},
		},
		core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "地图朝向模式", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 6},
					Children: []core.Node{
						miniPill("layout-mm-north", "北朝上", func() bool { return !a.minimapRotate.Get() }, func() { a.minimapRotate.Set(false); a.saveUIConfig() }),
						miniPill("layout-mm-rot", "随镜头旋转", func() bool { return a.minimapRotate.Get() }, func() { a.minimapRotate.Set(true); a.saveUIConfig() }),
					},
				},
			},
		},
		core.View{
			Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: []core.Node{
				core.Text{Content: "雷达追踪图层", Style: core.Style{Color: aeTextMutedOnCr, FontSize: 11}},
				core.View{
					Style: core.Style{Direction: core.Row, Gap: 5},
					Children: []core.Node{
						miniPill("layout-mm-f-gather", "采集", func() bool { return a.minimapFilters.Get()&mmFilterGather != 0 }, func() { a.toggleMinimapFilter(mmFilterGather) }),
						miniPill("layout-mm-f-mobs", "魔物", func() bool { return a.minimapFilters.Get()&mmFilterMobs != 0 }, func() { a.toggleMinimapFilter(mmFilterMobs) }),
						miniPill("layout-mm-f-npc", "NPC", func() bool { return a.minimapFilters.Get()&mmFilterNPCs != 0 }, func() { a.toggleMinimapFilter(mmFilterNPCs) }),
						miniPill("layout-mm-f-pets", "伙伴", func() bool { return a.minimapFilters.Get()&mmFilterPets != 0 }, func() { a.toggleMinimapFilter(mmFilterPets) }),
					},
				},
			},
		},
	)

	tabLayout := core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, Gap: 10}, Children: []core.Node{actionBarCard, minimapCard}},
		},
	}

	body := core.View{
		Children: []core.Node{
			core.Show{When: func() bool { return a.addonTab.Get() == 0 }, Then: func(*core.Scope) core.Node { return tabAddons }},
			core.Show{When: func() bool { return a.addonTab.Get() == 1 }, Then: func(*core.Scope) core.Node { return tabKeybinds }},
			core.Show{When: func() bool { return a.addonTab.Get() == 2 }, Then: func(*core.Scope) core.Node { return tabLayout }},
		},
	}

	tabs := []creamTabSpec{
		{testID: "addon-tab-0", label: "UI 插件", active: func() bool { return a.addonTab.Get() == 0 }, onTap: func() { a.addonTab.Set(0) }},
		{testID: "addon-tab-1", label: "快捷键自定义", active: func() bool { return a.addonTab.Get() == 1 }, onTap: func() { a.addonTab.Set(1) }},
		{testID: "addon-tab-2", label: "动作条与小地图", active: func() bool { return a.addonTab.Get() == 2 }, onTap: func() { a.addonTab.Set(2) }},
	}

	return a.creamPanelWindow(
		"addons",
		"addon-modal",
		"addon-titlebar",
		"addon-close",
		"UI 插件与快捷键中心",
		func() string {
			return "模块化插件 · 自定义快捷键 · 动作条与小地图配置 · 按 F7 打开或关闭"
		},
		tabs,
		core.Points(860),
		core.Points(580),
		core.Point{},
		func() {
			a.capturingKeyAction.Set("")
			a.addonOpen.Set(false)
		},
		body,
	)
}

func (a *clientApp) toggleMinimapFilter(bit uint8) {
	a.minimapFilters.Set(a.minimapFilters.Get() ^ bit)
	a.saveUIConfig()
}
