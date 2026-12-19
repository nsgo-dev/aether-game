package sim

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const (
	// HubPortalX and HubPortalZ locate the Aether Spire (Wing 0) portal in the hub plaza.
	HubPortalX float32 = 0
	HubPortalZ float32 = -9.5
	// FrostPortalX and FrostPortalZ locate the Frostspire Sanctum (Wing 1) portal.
	FrostPortalX float32 = 6.5
	FrostPortalZ float32 = -8.2
	// AstralPortalX and AstralPortalZ locate the Astral Citadel (Wing 2) portal.
	AstralPortalX   float32 = -6.5
	AstralPortalZ   float32 = -8.2
	HubPortalRadius float32 = 2.8

	// HubForgeNPCX and HubForgeNPCZ locate the Sanctuary Forgemaster NPC in the hub plaza.
	HubForgeNPCX float32 = -5.8
	HubForgeNPCZ float32 = 3.0
	// HubQuestNPCX and HubQuestNPCZ locate the Sanctuary Quest Keeper NPC in the hub plaza.
	HubQuestNPCX float32 = 5.8
	HubQuestNPCZ float32 = 3.0
)

// SetStore injects the persistent progression.Store used for human players. Profile writes go through a progression.SaveQueue: pass the queue shared by every World on the same database (a plain Store gets a private queue), so a character moving between rooms always loads its latest save.
func (w *World) SetStore(store progression.Store) {
	if store != nil {
		w.saves = progression.NewSaveQueue(store)
		w.store = w.saves
	}
}

// SetStartInHub places the room in the safe sanctuary hub plaza until players
// enter the northern Spire Portal or issue CmdEnterDungeon.
func (w *World) SetStartInHub(hub bool) {
	if hub {
		w.zone = protocol.ZoneHub
	} else {
		w.zone = protocol.ZoneDungeon
	}
	w.syncBots()
}

// Zone returns the room's active zone (protocol.ZoneHub or protocol.ZoneDungeon).
func (w *World) Zone() uint8 { return w.zone }

// ApplyCommand executes a reliable low-frequency player command (equip, zone travel).
func (w *World) ApplyCommand(peer netplay.PeerID, cmd protocol.Command) {
	if w.pendingVictory != nil {
		return
	}
	p, ok := w.players[peer]
	if !ok || p.isBot {
		return
	}
	p.lastActiveTick = w.tick
	if p.shard.transferTicks > 0 {
		// The server is moving this player to another room; its profile is about to be saved and handed over, so nothing may change it here.
		return
	}
	if !(cmd.Kind == protocol.CmdOpsAction && cmd.Arg == protocol.OpsActGMClearAntiCheat && w.ensureOpsHub().IsGMName(p.name)) {
		if !w.checkCommandAntiCheat(p, cmd) {
			return
		}
	}
	defer w.beginActor(p)()
	defer w.tutorialCommandObserver(p, cmd)()
	if w.interceptCombatRulesCommand(p, cmd) {
		return
	}
	if cmd.Arg == protocol.SocialCmdArg && cmd.Ext != nil {
		// A name-addressed social command (social_ext.go) rides any social command kind.
		if raw, ok := protocol.ExtGet(*cmd.Ext, protocol.ExtTagSocialCmd); ok {
			if c, err := protocol.DecodeSocialCmd(raw); err == nil {
				w.handleSocialCmd(p, c)
			}
			return
		}
	}
	switch cmd.Kind {
	case protocol.CmdAutoEquip:
		if p.profile == nil {
			return
		}
		upgraded := p.profile.AutoEquipUpgrades()
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := protocol.Noticef("当前装备已是最佳")
		if upgraded > 0 {
			notice = protocol.Noticef("已自动换装 %d 件提升装备", upgraded)
		}
		w.markProfileDirty(p.peerID, notice)

	case protocol.CmdEquipBagSlot:
		if p.profile == nil {
			return
		}
		name, err := p.profile.EquipBagSlot(int(cmd.Arg))
		if err != nil {
			if notice := equipRestrictionNotice(err); notice != "" {
				w.markProfileDirty(p.peerID, notice)
			}
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已穿戴 %s", name))

	case protocol.CmdUnequipSlot:
		if p.profile == nil {
			return
		}
		name, err := p.profile.UnequipSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("背包已满，无法卸下装备"))
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已卸下 %s", name))

	case protocol.CmdUseBagSlot:
		if p.profile == nil {
			return
		}
		slot := int(cmd.Arg)
		if slot < 0 || slot >= p.profile.Bag.Len() {
			return
		}
		st := p.profile.Bag.Slot(slot)
		if st.Empty() {
			return
		}
		def, ok := w.bundle.Items.Item(st.Item)
		if !ok {
			return
		}
		if def.Equip != "" {
			if name, err := p.profile.EquipBagSlot(slot); err == nil {
				w.applyProfileStats(p, false)
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("已穿戴 %s", name))
			} else if notice := equipRestrictionNotice(err); notice != "" {
				w.markProfileDirty(p.peerID, notice)
			}
			return
		}
		if !w.consumableAllowed(p, st.Item) {
			return
		}
		defer w.afterConsumableUse(p, slot, st.Item, st.Count)
		switch st.Item {
		case "ember-of-rekindling":
			w.useReviveItem(p, slot)
		case "health-potion":
			if p.potionCDTicks > 0 {
				w.markProfileDirty(p.peerID, protocol.Noticef("药水冷却中 (%.1fs)", float64(p.potionCDTicks)/float64(w.tickRate)))
				return
			}
			if p.sheet.Value("health") >= p.maxHealth {
				w.markProfileDirty(p.peerID, protocol.Noticef("生命值已满，无需使用"))
				return
			}
			if _, used := p.profile.UseConsumableAt(slot); used {
				p.potionCDTicks = w.secToTicks(potionCDSec)
				heal := math.Round(p.maxHealth * 0.45)
				_ = p.sheet.SetBase("health", math.Min(p.maxHealth, p.sheet.Value("health")+heal))
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("饮用了生命药剂"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Value:      int32(heal),
					Label:      "Health Potion",
				})
			}
		case "mana-potion":
			if p.potionCDTicks > 0 {
				w.markProfileDirty(p.peerID, protocol.Noticef("药水冷却中 (%.1fs)", float64(p.potionCDTicks)/float64(w.tickRate)))
				return
			}
			if p.sheet.Value("mana") >= p.maxMana {
				w.markProfileDirty(p.peerID, protocol.Noticef("法力值已满，无需使用"))
				return
			}
			if _, used := p.profile.UseConsumableAt(slot); used {
				p.potionCDTicks = w.secToTicks(potionCDSec)
				gain := math.Round(p.maxMana * 0.50)
				_ = p.sheet.SetBase("mana", math.Min(p.maxMana, p.sheet.Value("mana")+gain))
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("饮用了法力药剂"))
			}
		case "potion-purify":
			if p.potionCDTicks > 0 {
				w.markProfileDirty(p.peerID, protocol.Noticef("药水冷却中 (%.1fs)", float64(p.potionCDTicks)/float64(w.tickRate)))
				return
			}
			if _, used := p.profile.UseConsumableAt(slot); used {
				p.potionCDTicks = w.secToTicks(potionCDSec)
				removed := 0
				for _, tag := range []string{"status.debuff.curse", "status.debuff.burn", "status.debuff.frostbite", "status.debuff.sunder"} {
					removed += p.sheet.RemoveEffectsByTag(tag)
				}
				heal := math.Round(p.maxHealth * 0.20)
				mpGain := math.Round(p.maxMana * 0.20)
				_ = p.sheet.SetBase("health", math.Min(p.maxHealth, p.sheet.Value("health")+heal))
				_ = p.sheet.SetBase("mana", math.Min(p.maxMana, p.sheet.Value("mana")+mpGain))
				p.stamina = min(p.maxStamina(), p.stamina+30)
				w.persistProfile(p)
				notice := protocol.Noticef("使用星露净化药水（+20%% 生命/法力）")
				if removed > 0 {
					notice = protocol.Noticef("星露净化驱散 %d 个减益并恢复生命法力", removed)
				}
				w.markProfileDirty(p.peerID, notice)
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Value:      int32(heal),
					Label:      "星露净化",
				})
			}
		case "scroll-haste":
			if _, used := p.profile.UseConsumableAt(slot); used {
				w.applyNamedBuff(p, "item:scroll-haste", "scroll-haste-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("使用疾风迅捷卷轴（+25%% 移速 · -10%% 冷却）"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      "疾风迅捷",
				})
			}
		case "crystal-hearth":
			// Checked before consuming the stone: using it inside an instance pulls the whole room back to the hub.
			if !w.allowRoomWideHubReturn(p, protocol.Noticef("副本中仅队长可使用归途石带全队回城")) {
				return
			}
			if _, used := p.profile.UseConsumableAt(slot); used {
				if w.shard.role == RoleInstance {
					// Personal: only this player leaves the instance for the town plaza.
					w.persistProfile(p)
					w.exitInstance(p, 0, 4.5, "圣殿归途")
					return
				}
				if w.zone != protocol.ZoneHub {
					w.returnToHub()
				}
				p.x = 0
				p.z = 4.5
				p.y = world.GroundHeight(w.terrain, p.x, p.z)
				p.vy = 0
				p.gliding = false
				_ = p.sheet.SetBase("health", p.maxHealth)
				_ = p.sheet.SetBase("mana", p.maxMana)
				p.stamina = p.maxStamina()
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("圣殿归途石：已传送回晨曦港并恢复全满状态"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      "圣殿归途",
				})
			}
		case "elixir-fury":
			if _, used := p.profile.UseConsumableAt(slot); used {
				w.applyNamedBuff(p, "item:elixir-fury", "elixir-fury-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("已激活增益：狂战合剂（+18%% 伤害，+8%% 暴击）"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      "狂战合剂",
				})
			}
		case "elixir-aegis":
			if _, used := p.profile.UseConsumableAt(slot); used {
				w.applyNamedBuff(p, "item:elixir-aegis", "elixir-aegis-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("已激活增益：磐石合剂（-15%% 承伤，+12%% 移速）"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      "磐石合剂",
				})
			}
		case "cooked-frostfish":
			if _, used := p.profile.UseConsumableAt(slot); used {
				heal := math.Round(p.maxHealth * 0.35)
				cur := p.sheet.Value("health")
				_ = p.sheet.SetBase("health", math.Min(p.maxHealth, cur+heal))
				p.stamina = min(p.maxStamina(), p.stamina+30)
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("享用秘制冰川银鱼：恢复 %.0f 生命与 30 体力", heal))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Value:      int32(heal),
					Label:      "秘制烤鱼",
				})
			}
		case "cooked-roast":
			if _, used := p.profile.UseConsumableAt(slot); used {
				heal := math.Round(p.maxHealth * 0.45)
				cur := p.sheet.Value("health")
				_ = p.sheet.SetBase("health", math.Min(p.maxHealth, cur+heal))
				w.applyNamedBuff(p, "item:cooked-roast", "feast-starlight-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("享用蜂蜜霜原烤肉：恢复 %.0f 生命并激活战意增益", heal))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Value:      int32(heal),
					Label:      "蜂蜜烤肉",
				})
			}
		case "cooked-skewers":
			if _, used := p.profile.UseConsumableAt(slot); used {
				heal := math.Round(p.maxHealth * 0.30)
				cur := p.sheet.Value("health")
				_ = p.sheet.SetBase("health", math.Min(p.maxHealth, cur+heal))
				w.applyNamedBuff(p, "item:cooked-skewers", "cooked-skewers-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("享用星焰风味烤串：恢复 %.0f 生命，暴击 +6%% · 移速 +10%%", heal))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Value:      int32(heal),
					Label:      "星焰烤串",
				})
			}
		case "feast-royal":
			w.useRoyalBanquet(p, slot)
		case "flask-arcane":
			if _, used := p.profile.UseConsumableAt(slot); used {
				w.applyNamedBuff(p, "item:flask-arcane", "flask-arcane-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("饮用星穹奥能合剂（回蓝 +5/s · 冷却 -10%% · 元素反应 +15%%）"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      "星穹奥能合剂",
				})
			}
		case "whetstone-star":
			if _, used := p.profile.UseConsumableAt(slot); used {
				w.applyNamedBuff(p, "item:whetstone-star", "whetstone-star-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("涂抹星铁磨刀石（武器伤害 +12%% · 暴击 +6%%）"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      "星铁磨刀石",
				})
			}
		case "rocket-boots":
			if _, used := p.profile.UseConsumableAt(slot); used {
				p.stamina = min(p.maxStamina(), p.stamina+50)
				w.applyNamedBuff(p, "item:rocket-boots", "rocket-boots-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("启动疾风喷射推进器（12秒移速 +55%% · 恢复 50 体力）"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      "喷射推进!",
				})
			}
		case "arcane-bomb":
			w.useArcaneBomb(p, slot)
		case "feast-starlight":
			if _, used := p.profile.UseConsumableAt(slot); used {
				w.applyNamedBuff(p, "item:feast-starlight", "feast-starlight-buff")
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("已激活增益：星辉盛宴（+8/s 回血，+10%% 攻疗）"))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventHeal,
					SourcePeer: uint32(p.peerID),
					TargetID:   uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      "星辉盛宴",
				})
			}
		default:
			if def.HasTag("gem") {
				g, eqSlot, err := p.profile.QuickSocketBagGem(slot)
				if err != nil {
					w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainCraft, protocol.CraftFailNoSocket))
					return
				}
				w.applyProfileStats(p, false)
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, protocol.Noticef("镶嵌 %s → 槽位 #%d", g.Name, eqSlot+1))
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventLootDrop,
					SourcePeer: uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      g.Name,
				})
				return
			}
			w.markProfileDirty(p.peerID, protocol.Noticef("请在「锻造」页使用以太碎片"))
		}

	case protocol.CmdSetOutfit:
		if p.profile == nil {
			return
		}
		if cmd.Arg == protocol.OutfitFollowGear {
			p.appearance.CosmeticFlags &^= protocol.CosmeticOutfitTransmog
			p.appearance = p.appearance.Normalize()
			p.profile.Appearance = p.appearance
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, protocol.Noticef("服装外观已恢复为跟随当前装备"))
			return
		}
		outfitIdx := cmd.Arg % protocol.OutfitCount
		if p.profile.UnlockedOutfits&(1<<outfitIdx) == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("请先在商城或衣橱解锁该时装"))
			return
		}
		p.appearance.OutfitColor = outfitIdx
		p.appearance.CosmeticFlags |= protocol.CosmeticOutfitTransmog
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已切换时装幻化"))

	case protocol.CmdSetHairColor:
		if p.profile == nil {
			return
		}
		p.appearance.HairColor = cmd.Arg % 8
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已更换发色"))

	case protocol.CmdSetEyeColor:
		if p.profile == nil {
			return
		}
		p.appearance.EyeColor = cmd.Arg % 8
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已更换瞳色"))

	case protocol.CmdToggleCosmetic:
		if p.profile == nil {
			return
		}
		bit := uint8(1 << (cmd.Arg % 3))
		p.appearance.CosmeticFlags ^= bit
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已更新外观显示设置"))

	case protocol.CmdSetWeaponSkin:
		if p.profile == nil {
			return
		}
		p.appearance.WeaponSkin = cmd.Arg % 10
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已切换武器幻化"))

	case protocol.CmdUnlockOutfit:
		if p.profile == nil {
			return
		}
		outfitIdx := cmd.Arg % protocol.OutfitCount
		cost, err := p.profile.UnlockOutfit(outfitIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainVendor, protocol.VendorFailRefused, err))
			return
		}
		p.appearance.OutfitColor = outfitIdx
		p.appearance.CosmeticFlags |= protocol.CosmeticOutfitTransmog
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		if cost > 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("消耗 %d 星辉结晶解锁并穿戴新外观", cost))
		} else {
			w.markProfileDirty(p.peerID, protocol.Noticef("已穿戴外观"))
		}

	case protocol.CmdSortBag:
		if p.profile == nil {
			return
		}
		p.profile.SortBag()
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("背包已按品质与部位整理"))

	case protocol.CmdSalvageJunk:
		if p.profile == nil {
			return
		}
		n, gold, shards := p.profile.SalvageJunk()
		if n == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("背包里没有可清理的重复或低级装备"))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已分解 %d 件装备（+%d 金币，+%d 以太碎片）", n, gold, shards))

	case protocol.CmdSalvageBagSlot:
		if p.profile == nil {
			return
		}
		name, gold, shards, err := p.profile.SalvageBagSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("仅装备类物品可分解"))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已分解 %s（+%d 金币，+%d 以太碎片）", name, gold, shards))

	case protocol.CmdEnterDungeon:
		if !w.isRoomLeader(p) {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotLeader))
			return
		}
		w.enterDungeon(cmd.Arg)

	case protocol.CmdReturnHub:
		if w.zone == protocol.ZoneDungeon {
			if !w.isRoomLeader(p) {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotLeader))
				return
			}
			w.returnToHub()
		}

	case protocol.CmdCraft:
		if p.profile == nil {
			return
		}
		var (
			name string
			err  error
		)
		if cmd.Arg == 255 {
			name, err = p.profile.CraftFirstAvailable()
		} else {
			name, err = p.profile.CraftByIndex(int(cmd.Arg))
		}
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("以太碎片不足或配方不可用，无法锻造"))
			return
		}
		w.persistProfile(p)
		notice := "Forged " + name
		w.markProfileDirty(p.peerID, protocol.Noticef("锻造完成：%s", name))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      notice,
		})

	case protocol.CmdEnhanceSlot:
		if p.profile == nil {
			return
		}
		lvl, err := p.profile.EnhanceSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("金币或以太碎片不足，或该部位已达强化上限"))
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := fmt.Sprintf("Enhanced slot +%d", lvl)
		w.markProfileDirty(p.peerID, protocol.Noticef("强化成功：部位 +%d", lvl))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      notice,
		})

	case protocol.CmdEnchantSlot:
		if p.profile == nil {
			return
		}
		slotIdx, enchID, ok := protocol.UnpackSlotArg(cmd.Arg)
		if !ok {
			return
		}
		e, err := p.profile.EnchantSlot(int(slotIdx), enchID)
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("金币或星辉碎片不足，无法附魔"))
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("附魔成功：%s（%s）", e.Name, e.Desc))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      e.Name,
		})

	case protocol.CmdSocketGem:
		if p.profile == nil {
			return
		}
		slotIdx, gemID, ok := protocol.UnpackSlotArg(cmd.Arg)
		if !ok {
			return
		}
		g, _, err := p.profile.SocketGem(int(slotIdx), gemID)
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainCraft, protocol.CraftFailNoGem))
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("镶嵌成功：%s（%s）", g.Name, g.Desc))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      g.Name,
		})

	case protocol.CmdUnsocketGem:
		if p.profile == nil {
			return
		}
		g, err := p.profile.UnsocketGem(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("该部位未镶嵌宝石或背包已满"))
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已拆解 %s 放回背包", g.Name))

	case protocol.CmdDepositBagSlot:
		if p.profile == nil {
			return
		}
		name, moved, err := p.profile.DepositBagSlotToBank(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("仓库已满或槽位为空"))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("存入仓库：%s ×%d", name, moved))

	case protocol.CmdWithdrawBankSlot:
		if p.profile == nil {
			return
		}
		name, moved, err := p.profile.WithdrawBankSlotToBag(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("背包已满或仓库槽位为空"))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("取出仓库：%s ×%d", name, moved))

	case protocol.CmdSplitBagSlot:
		if p.profile == nil {
			return
		}
		_, splitCnt, err := p.profile.SplitBagSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("数量不足或背包无空位，无法拆分"))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已拆分堆叠 ×%d", splitCnt))

	case protocol.CmdSplitBankSlot:
		if p.profile == nil {
			return
		}
		_, splitCnt, err := p.profile.SplitBankSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("数量不足或仓库无空位，无法拆分"))
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已拆分仓库堆叠 ×%d", splitCnt))

	case protocol.CmdBankAction:
		if p.profile == nil {
			return
		}
		switch {
		case cmd.Arg == protocol.BankActSort:
			p.profile.SortBank()
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, protocol.Noticef("已整理仓库"))
		case cmd.Arg == protocol.BankActDepositMaterials:
			stacks, items := p.profile.DepositAllMaterialsToBank()
			if stacks == 0 {
				w.markProfileDirty(p.peerID, protocol.Noticef("背包中没有可存入的材料或宝石"))
				return
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, protocol.Noticef("一键存入 %d 组材料/宝石（共 %d 件）", stacks, items))
		case cmd.Arg == protocol.BankActDepositGold100:
			moved, err := p.profile.DepositGoldToBank(100)
			if err != nil {
				w.markProfileDirty(p.peerID, protocol.Noticef("随身金币不足"))
				return
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, protocol.Noticef("已存入仓库金库 %d G", moved))
		case cmd.Arg == protocol.BankActWithdrawGold100:
			moved, err := p.profile.WithdrawGoldFromBank(100)
			if err != nil {
				w.markProfileDirty(p.peerID, protocol.Noticef("仓库金库余额不足"))
				return
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, protocol.Noticef("已从仓库取出 %d G", moved))
		case cmd.Arg >= protocol.BankActDiscardBagBase && cmd.Arg < protocol.BankActDiscardBagBase+progression.BagSize:
			slot := int(cmd.Arg - protocol.BankActDiscardBagBase)
			name, cnt, err := p.profile.DiscardBagSlot(slot)
			if err != nil {
				w.markProfileDirty(p.peerID, protocol.Noticef("该背包格为空，无法丢弃"))
				return
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, protocol.Noticef("已丢弃 %s ×%d", name, cnt))
		}

	case protocol.CmdPickupLoot:
		w.pickupLootDrops(p, cmd.Arg)

	case protocol.CmdMovementAction:
		w.handleMovementAction(p, cmd.Arg)

	case protocol.CmdShopAction:
		w.handleShopAction(p, cmd.Arg, cmd.Ref)

	case protocol.CmdTrainerAction:
		w.handleTrainerAction(p, cmd.Arg)

	case protocol.CmdInvestTalent:
		if p.profile == nil {
			return
		}
		if cmd.Arg == 255 {
			w.respecTalents(p)
			return
		}
		name, err := p.profile.InvestTalent(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("没有可用的天赋点，或该天赋已达上限"))
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, protocol.Noticef("已学习天赋：%s", name))

	case protocol.CmdBuyItem:
		if p.profile == nil {
			return
		}
		name, err := p.profile.BuyShopIndex(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainVendor, protocol.VendorFailNoGold))
			return
		}
		w.persistProfile(p)
		notice := "Purchased " + name
		w.markProfileDirty(p.peerID, protocol.Noticef("已购买 %s", name))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      notice,
		})

	case protocol.CmdOpenChest:
		if p.profile == nil || w.zone != protocol.ZoneHub {
			return
		}
		idx := int(cmd.Arg)
		if idx < 0 || idx >= len(world.Chests) {
			return
		}
		chest := world.Chests[idx]
		if math.Hypot(float64(p.x-chest.X), float64(p.z-chest.Z)) > 5.0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("距离宝箱太远，请走到 5 米以内再开启"))
			return
		}
		opened, err := p.profile.OpenChest(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, protocol.Noticef("这个宝箱已经开启过了"))
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := fmt.Sprintf("Chest: +%dG +%d Shards", opened.Gold, opened.Shards)
		w.markProfileDirty(p.peerID, protocol.Noticef("开启宝箱：+%d 金币 +%d 以太碎片", opened.Gold, opened.Shards))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        chest.X,
			ToZ:        chest.Z,
			Value:      int32(opened.Gold),
			Label:      notice,
		})

	case protocol.CmdTeleportWaypoint:
		if p.profile == nil {
			return
		}
		idx := int(cmd.Arg)
		if idx < 0 || idx >= len(world.Waypoints) {
			return
		}
		wp := world.Waypoints[idx]
		if !p.profile.UnlockedWaypoints[wp.ID] {
			w.markProfileDirty(p.peerID, protocol.Noticef("尚未解锁该传送点"))
			return
		}
		if p.combatTicks > 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("战斗中无法传送"))
			return
		}
		if p.profile.Gold < WaypointTeleportGold {
			w.markProfileDirty(p.peerID, protocol.Noticef("传送需要 %d 金币", WaypointTeleportGold))
			return
		}
		if !w.allowRoomWideHubReturn(p, protocol.Noticef("副本中仅队长可全队传送回主城")) {
			return
		}
		p.profile.Gold -= WaypointTeleportGold
		w.persistProfile(p)
		w.teleportPlayer(p, wp.X, wp.Z, wp.Name)

	case protocol.CmdSetDifficulty:
		if !w.isRoomLeader(p) {
			w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotLeader))
			return
		}
		if cmd.Arg >= data.DifficultyCount {
			cmd.Arg = data.DifficultyCount - 1
		}
		if w.shard.role == RoleHub {
			w.setHubDifficulty(p, cmd.Arg)
			return
		}
		if w.zone == protocol.ZoneDungeon {
			// Switching difficulty inside an instance restarts it as a new run: it must pass the same keystone and lockout rules as entering, and abandons an unfinished keystone run. The instance's paid add slots (runPaidAdds) survive the restart, so toggling difficulty cannot re-farm the vanguards.
			if block := w.runEntryBlock(p, w.encounterIdx, cmd.Arg); block != "" {
				w.markProfileDirty(p.peerID, block)
				return
			}
			w.difficulty = cmd.Arg
			w.configureRun(p, w.encounterIdx)
			_ = w.resetEncounter()
		} else {
			w.difficulty = cmd.Arg
			w.keystoneLevel = 0
			if w.difficulty == data.DiffAscent && p.profile != nil {
				w.keystoneLevel = p.profile.ActiveKeystoneLevel()
			}
			w.affixMask = w.runAffixes(w.difficulty, w.keystoneLevel)
		}
		diffLabel := data.DifficultyByID(w.difficulty).Label
		w.markProfileDirty(p.peerID, protocol.Noticef("副本难度：%s", diffLabel))

	case protocol.CmdLootRoll:
		w.handleLootRollCommand(p, cmd)

	case protocol.CmdInspect:
		w.handleInspectCommand(p, cmd)

	case protocol.CmdUpgradeSkill:
		if p.profile == nil {
			return
		}
		label, rank, err := p.profile.UpgradeSkill(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, skillUpgradeFailNotice(p.profile, int(cmd.Arg), label, rank))
			return
		}
		w.persistProfile(p)
		notice := fmt.Sprintf("Upgraded %s to Lv.%d", label, rank)
		w.markProfileDirty(p.peerID, protocol.Noticef("技能 %s 已升至 Lv.%d", label, rank))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      notice,
		})

	case protocol.CmdGuildAction:
		w.handleGuildAction(p, cmd.Arg)

	case protocol.CmdFriendAction:
		w.handleFriendAction(p, cmd.Arg)

	case protocol.CmdPartyAction:
		if p.profile == nil {
			return
		}
		var notice string
		switch {
		case cmd.Arg == protocol.PartyActCreate:
			p.profile.CreateParty(w.encounterIdx, w.difficulty)
			w.social().LeavePlayerParty(p.name)
			w.applyProfileStats(p, false)
			notice = protocol.Noticef("已创建队伍：%s", p.profile.Party.Name)
		case cmd.Arg >= protocol.PartyActJoinPublic0 && cmd.Arg < protocol.PartyActJoinPublic0+3:
			idx := int(cmd.Arg - protocol.PartyActJoinPublic0)
			title, err := p.profile.JoinPublicParty(idx)
			if err != nil {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailGeneric))
				return
			}
			w.social().LeavePlayerParty(p.name)
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = protocol.Noticef("已加入队伍：%s", title)
		case cmd.Arg == protocol.PartyActLeave:
			if err := p.profile.LeaveParty(); err != nil {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotInParty))
				return
			}
			w.social().LeavePlayerParty(p.name)
			p.soc.partyMirror = nil
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = protocol.Noticef("已离开队伍")
		case cmd.Arg == protocol.PartyActAutoFill:
			added := p.profile.AutoFillPartyTrinity()
			w.applyProfileStats(p, false)
			w.syncBots()
			if added > 0 {
				notice = protocol.Noticef("已招募 %d 名铁三角同伴", added)
			} else {
				notice = protocol.Noticef("队伍铁三角已齐全")
			}
		case cmd.Arg == protocol.PartyActCycleLoot:
			notice = w.cyclePartyLootMode(p)
		case cmd.Arg == protocol.PartyActReadyCheck:
			if w.social().PartyLeaderName(p.name) != "" {
				waiting, err := w.social().StartPartyReadyCheck(p.name)
				if err != nil {
					w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainParty, protocol.PartyFailRefused, err))
					return
				}
				if _, err := p.profile.TriggerPartyReadyCheck(); err != nil {
					w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotInParty))
					return
				}
				notice = protocol.Noticef("就位确认已发起，等待 %d 名队员响应（%d 秒）", waiting, int(partyReadyCheckTime/time.Second))
				break
			}
			waiting, err := p.profile.TriggerPartyReadyCheck()
			if err != nil {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotInParty))
				return
			}
			if waiting == 0 {
				notice = protocol.Noticef("就位确认完成：全员已就位！")
			} else {
				notice = protocol.Noticef("就位确认已发起，等待 %d 名队员响应", waiting)
			}
		case cmd.Arg == protocol.PartyActLaunch:
			if !w.requireRoomLeader(p, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotLeader)) {
				return
			}
			if !p.profile.InParty() {
				p.profile.AutoFillPartyTrinity()
			}
			diff := p.profile.Party.TargetDiff % data.DifficultyCount
			wing := p.profile.Party.TargetWing % data.TotalEncounterCount
			if block := w.runEntryBlock(p, wing, diff); block != "" {
				w.markProfileDirty(p.peerID, block)
				return
			}
			w.difficulty = diff
			w.forceFiveMan = !p.profile.Party.IsRaid && wing < data.FivePlayerWingCount
			w.persistProfile(p)
			w.enterDungeon(wing)
			return
		case cmd.Arg >= protocol.PartyActRecruitBase && cmd.Arg < protocol.PartyActRecruitBase+6:
			idx := int(cmd.Arg - protocol.PartyActRecruitBase)
			name, err := p.profile.RecruitPartyCompanion(idx)
			if err != nil {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailFull))
				return
			}
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = protocol.Noticef("已招募 %s 加入队伍", name)
		case cmd.Arg >= protocol.PartyActKickBase && cmd.Arg < protocol.PartyActKickBase+9:
			idx := int(cmd.Arg - protocol.PartyActKickBase)
			name, err := p.profile.KickPartyMember(idx)
			if err != nil {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailGeneric))
				return
			}
			w.social().KickFromParty(p.name, name)
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = protocol.Noticef("已将 %s 移出队伍", name)
		case cmd.Arg >= protocol.PartyActSetWingBase && cmd.Arg < protocol.PartyActSetWingBase+3:
			wing := cmd.Arg - protocol.PartyActSetWingBase
			p.profile.SetPartyTarget(wing, p.profile.Party.TargetDiff)
			notice = protocol.Noticef("已更新队伍目标副本")
		case cmd.Arg >= protocol.PartyActSetDiffBase && cmd.Arg < protocol.PartyActSetDiffBase+4:
			diff := cmd.Arg - protocol.PartyActSetDiffBase
			p.profile.SetPartyTarget(p.profile.Party.TargetWing, diff)
			notice = protocol.Noticef("已更新队伍目标难度")
		case cmd.Arg >= protocol.PartyActJoinXRealm0 && cmd.Arg < protocol.PartyActJoinXRealm0+8:
			idx := int(cmd.Arg - protocol.PartyActJoinXRealm0)
			listing, err := p.profile.JoinCrossRealmListing(idx)
			if err != nil {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailGeneric))
				return
			}
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = protocol.Noticef("已加入 AI 练习队「%s」", listing.Title)
		case cmd.Arg == protocol.PartyActToggleXList:
			// The flag only marks the party as recruiting in its own panel: there is no cross-realm directory that other players could browse.
			listed := p.profile.ToggleCrossRealmListing()
			w.applyProfileStats(p, false)
			if listed {
				notice = protocol.Noticef("已将队伍标记为招募中")
			} else {
				notice = protocol.Noticef("已取消队伍的招募标记")
			}
		case cmd.Arg == protocol.PartyActXRealmFill:
			entropy := w.tick ^ (uint64(p.peerID) * 0x9e3779b97f4a7c15)
			added := p.profile.CrossRealmAutoFill(entropy)
			w.applyProfileStats(p, false)
			w.syncBots()
			if added > 0 {
				notice = protocol.Noticef("自动补员：已补入 %d 名 AI 冒险同伴", added)
			} else {
				notice = protocol.Noticef("当前队伍人数已满")
			}
		case cmd.Arg == protocol.PartyActToggleRaid:
			if w.social().PartyLeaderName(p.name) != "" {
				// A real player party switches in the shared registry first, so every member's mirror follows.
				if err := w.social().SetPartyRaid(p.name, !w.social().PartyIsRaid(p.name)); err != nil {
					w.markProfileDirty(p.peerID, refusalNotice(protocol.ReasonDomainParty, protocol.PartyFailRefused, err))
					return
				}
			}
			isRaid := p.profile.TogglePartyRaidMode()
			w.applyProfileStats(p, false)
			w.syncBots()
			if isRaid {
				notice = protocol.Noticef("已转为 10 人团队模式（2坦/2奶/6攻）")
			} else {
				notice = protocol.Noticef("已转为 5 人地下城小队模式")
			}
		case cmd.Arg >= protocol.PartyActSetTarget0 && cmd.Arg < protocol.PartyActSetTarget0+data.TotalEncounterCount:
			wing := cmd.Arg - protocol.PartyActSetTarget0
			p.profile.SetPartyTarget(wing, p.profile.Party.TargetDiff)
			notice = protocol.Noticef("已更新队伍目标副本")
		default:
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, notice)

	case protocol.CmdQueueAction:
		w.handleQueueAction(p, cmd.Arg)

	case protocol.CmdCancelBuff:
		w.cancelPlayerBuff(p, cmd.Arg)

	case protocol.CmdMountAction:
		w.handleMountAction(p, cmd.Arg)

	case protocol.CmdQuestAction:
		w.handleQuestAction(p, cmd.Arg, cmd.Ref)

	case protocol.CmdInstanceAction:
		w.handleInstanceAction(p, cmd.Arg)

	case protocol.CmdEconomyAction:
		w.handleEconomyAction(p, cmd.Arg, cmd.Ref, cmd.Ext)

	case protocol.CmdTradeAction:
		if cmd.Arg < 8 && int(cmd.Arg) >= len(CrossRealmTraders) {
			// Opening a trade with a live player: a block in either direction refuses it.
			if target := w.liveTradeTarget(p, int(cmd.Arg)-len(CrossRealmTraders)); target != nil && w.social().Blocked(p.name, target.name) {
				w.markProfileDirty(p.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailBlocked, target.name))
				return
			}
		}
		w.handleTradeAction(p, cmd.Arg)

	case protocol.CmdProfessionAction:
		w.handleProfessionAction(p, cmd.Arg)

	case protocol.CmdPetAction:
		w.handlePetAction(p, cmd.Arg)

	case protocol.CmdAchievementAction:
		w.handleAchievementAction(p, cmd.Arg)

	case protocol.CmdEventAction:
		w.handleEventAction(p, cmd.Arg)

	case protocol.CmdOpsAction:
		w.handleOpsAction(p, cmd.Arg)

	case protocol.CmdRealmAction:
		w.handleRealmAction(p, cmd.Arg)
	}
}

// The /help reply is split in two lines, each within protocol.MaxChatLen bytes.
const (
	helpCoreCommands   = "Commands: /p, /world, /w <name>, /roll [max], /ready, /leader [name], /report <name> <why>, /redeem <code>, /gm <cmd>, /help"
	helpSocialCommands = "Social: /g <msg>, @<name> <msg>, /guild create|invite|notice, /friend add|remove <name>, /invite <name>, /accept, /duel <name>"
)

// HandleChat validates and formats an incoming room chat message, executing
// server-side slash commands such as "/roll", "/ready", and "/help".
func (w *World) HandleChat(peer netplay.PeerID, msg protocol.ChatMessage) (protocol.ChatMessage, bool) {
	p, ok := w.players[peer]
	if !ok || p.isBot {
		return protocol.ChatMessage{}, false
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return protocol.ChatMessage{}, false
	}
	if problem := chatTextProblem(text); problem != "" {
		return privateSystemReply(p, problem), true
	}
	text = clampChatBytes(text)
	p.lastActiveTick = w.tick

	// Every reply below that only concerns the asker is a private system line (privateSystemReply or pushDirectChat): a returned message without a channel is broadcast to the whole room by the server.
	lower := strings.ToLower(text)
	left := w.chatMuteLeft(p)
	if left > 0 && !chatCommandAllowedWhileMuted(lower) {
		return privateSystemReply(p, protocol.Noticef("发言过于频繁，已被禁言，%d 秒后恢复", left)), true
	}
	if left == 0 && !w.takeChatToken(p) {
		// The next profile update carries the mute countdown (ExtTagChatState), which the chat box shows until it runs out.
		w.markProfileDirty(p.peerID, "")
		return privateSystemReply(p, protocol.Noticef("发言过于频繁（%d 秒内最多 %d 条），已被禁言 %d 秒", int(chatFloodWindowSec), chatFloodLines, w.chatMuteLeft(p))), true
	}
	out, ok := w.handleChatLine(p, msg, text, lower)
	if left == 0 && ok && isPrivateReplyTo(out, p) {
		// A line that was only answered privately (a usage error, a refusal, a private command reply) never reached anyone else, so it does not count against the flood limit.
		w.refundChatToken(p)
	}
	return out, ok
}

// isPrivateReplyTo reports whether msg is a private system line for p (privateSystemReply / privateReplyFrom).
func isPrivateReplyTo(msg protocol.ChatMessage, p *playerState) bool {
	return msg.System && msg.Channel == protocol.ChatChannelWhisper && msg.Target == p.name
}

// handleChatLine is HandleChat for a validated line that passed the flood limit.
func (w *World) handleChatLine(p *playerState, msg protocol.ChatMessage, text, lower string) (protocol.ChatMessage, bool) {
	if lower == "/help" {
		// A chat line is clamped to protocol.MaxChatLen bytes, so the social commands go to the asker as a second, private line.
		w.pushDirectChat(p.peerID, protocol.ChatMessage{Sender: "System", Text: helpSocialCommands, System: true, Channel: protocol.ChatChannelWhisper, Target: p.name})
		return privateSystemReply(p, helpCoreCommands), true
	}
	if reason, muted := w.ensureOpsHub().IsMuted(p.name); muted && !chatCommandAllowedWhileMuted(lower) {
		// The mute reason is the player's own business, so the notice goes to the muted player only.
		return privateSystemReply(p, protocol.Noticef("您当前处于禁言状态（%s），无法发送消息", reason)), true
	}
	if lower == "/leader" || strings.HasPrefix(lower, "/leader ") {
		return w.handleLeaderChat(p, text), true
	}
	if outMsg, handled := w.handleEmoteChat(p, text); handled {
		return outMsg, true
	}
	if lower == "/inspect" || strings.HasPrefix(lower, "/inspect ") {
		return w.handleInspectChat(p, strings.TrimSpace(text[len("/inspect"):])), true
	}
	if lower == "/ready" || lower == "/notready" {
		ready := lower == "/ready"
		if err := w.social().AnswerPartyReadyCheck(p.name, ready); err == nil {
			// The answer is announced to the party by the ready check itself (a refusal at once, the result when every member answered).
			if ready {
				return privateSystemReply(p, protocol.Noticef("你已确认就位")), true
			}
			return privateSystemReply(p, protocol.Noticef("你已标记为未就位")), true
		}
		if !ready {
			return privateSystemReply(p, protocol.Noticef("当前没有进行中的就位确认")), true
		}
		return w.groupSystemLine(p, protocol.Noticef("%s 已准备好战斗！", p.name)), true
	}
	if lower == "/readycheck" {
		waiting, err := w.social().StartPartyReadyCheck(p.name)
		if err != nil {
			return privateSystemReply(p, refusalNotice(protocol.ReasonDomainParty, protocol.PartyFailRefused, err)), true
		}
		if p.profile != nil {
			_, _ = p.profile.TriggerPartyReadyCheck()
		}
		return privateSystemReply(p, protocol.Noticef("就位确认已发起，等待 %d 名队员响应", waiting)), true
	}
	if outMsg, handled := w.handleOpsChatCommand(p, text, lower); handled {
		return outMsg, true
	}
	if outMsg, handled := w.handleRealmChatCommand(p, text, lower); handled {
		return outMsg, true
	}
	if strings.HasPrefix(text, "@") {
		// "@<name> <msg>" whispers through the SocialHub; it shares the per-target whisper cooldown of "/w".
		if sp := strings.IndexByte(text, ' '); sp > 1 && !w.allowWhisperTo(p, strings.TrimSpace(text[1:sp])) {
			return privateSystemReply(p, protocol.Noticef("对同一玩家的密语过于频繁，请稍后再试")), true
		}
	}
	if outMsg, handled := w.routeChannelChat(p, msg, text, lower); handled {
		if outMsg.Text == "" {
			// Delivered directly (a range-limited say line).
			return protocol.ChatMessage{}, false
		}
		return outMsg, true
	}
	if p.profile != nil {
		// Guild / friend / party / whisper commands go through the shared SocialHub; their replies are private (DrainDirectChats), never broadcast to the room.
		if reply, handled := w.handleSocialChat(p, text, lower); handled {
			if reply != "" {
				w.pushDirectChat(p.peerID, protocol.ChatMessage{Sender: "System", Text: reply, System: true})
			}
			return protocol.ChatMessage{}, false
		}
	}
	if strings.HasPrefix(lower, "/trade ") {
		if p.profile == nil {
			return protocol.ChatMessage{}, false
		}
		target := strings.TrimSpace(text[len("/trade "):])
		if target == "" {
			return privateSystemReply(p, protocol.Noticef("用法：/trade <玩家名>")), true
		}
		for i, tr := range CrossRealmTraders {
			if strings.EqualFold(tr.Name, target) || strings.HasPrefix(target, tr.Name+"-") {
				w.handleTradeAction(p, protocol.TradeActOpenPartnerBase+uint8(i))
				return privateSystemReply(p, protocol.Noticef("已向 %s-%s 发起面对面交易，按 Y 切至「玩家交易」查看", tr.Name, tr.Realm)), true
			}
		}
		// Match live human peer in same room.
		otherIdx := 0
		for _, id := range w.sortedPeerIDs() {
			other := w.players[id]
			if other == nil || other.isBot || other.peerID == p.peerID || other.profile == nil {
				continue
			}
			if strings.EqualFold(other.name, target) {
				if w.social().Blocked(p.name, other.name) {
					return privateSystemReply(p, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailBlocked, other.name)), true
				}
				w.handleTradeAction(p, protocol.TradeActOpenPartnerBase+uint8(len(CrossRealmTraders)+otherIdx))
				// Opening a trade with a live player is a request, an accept, or a refusal; echo the trade layer's own notice so the chat reply never claims a trade started when it did not.
				reply := w.dirtyProfiles[p.peerID]
				if reply == "" {
					reply = protocol.Noticef("已向玩家 %s 发送交易请求，等待对方接受", other.name)
				}
				return privateSystemReply(p, reply), true
			}
			otherIdx++
		}
		return privateSystemReply(p, protocol.Noticef("未找到交易对象：%s", target)), true
	}
	if strings.HasPrefix(lower, "/mail ") {
		if p.profile == nil {
			return protocol.ChatMessage{}, false
		}
		args := strings.Fields(strings.TrimSpace(text[len("/mail "):]))
		if len(args) < 2 {
			return privateSystemReply(p, protocol.Noticef("用法：/mail <收件人> <金币> [背包格,背包格,…（最多 %d 个）] [付费取件金]", progression.MaxMailAttachments)), true
		}
		recipient := args[0]
		if w.social().Blocked(p.name, progression.StripLocalRealm(recipient)) {
			return privateSystemReply(p, protocol.ReasonNotice(protocol.ReasonDomainMail, protocol.MailFailRefused, errBlocked.Error())), true
		}
		gold, ok := parseMailGold(args[1])
		if !ok {
			return privateSystemReply(p, protocol.Noticef("邮寄金币数量无效")), true
		}
		var bagSlots []int
		codGold := 0
		if len(args) >= 3 {
			slots, ok := parseMailSlots(args[2])
			if !ok {
				return privateSystemReply(p, protocol.Noticef("背包格无效：最多 %d 个以逗号分隔的格子编号（-1 表示不附物品）", progression.MaxMailAttachments)), true
			}
			bagSlots = slots
		}
		if len(args) >= 4 {
			c, ok := parseMailGold(args[3])
			if !ok {
				return privateSystemReply(p, protocol.Noticef("付费取件金数量无效")), true
			}
			codGold = c
		}
		sent, err := p.profile.SendMailItems(recipient, gold, bagSlots, codGold)
		if err != nil {
			return privateSystemReply(p, refusalNotice(protocol.ReasonDomainMail, protocol.MailFailRefused, err)), true
		}
		// Deliver to the live, queued, or offline recipient; on an immediate failure undo the postage, gold, and item deduction. An offline delivery that fails later (unknown character, full mailbox, storage error) mails the refund back (see mailRefundOnFailure).
		if err := w.deliverMailWith(recipient, sent, mailDelivery{requireRoom: true, sender: p, onOffline: w.mailRefundOnFailure(p.name, recipient, sent)}); err != nil {
			p.profile.RefundSentMail(sent)
			w.persistProfileSoon(p)
			refusal := refusalNotice(protocol.ReasonDomainMail, protocol.MailFailRefused, err)
			w.markProfileDirty(p.peerID, refusal)
			return privateSystemReply(p, protocol.JoinNotices(refusal, protocol.Noticef("邮资与附件已退回"))), true
		}
		w.persistProfileSoon(p)
		// The private chat reply below already confirms the letter; a notice too would show the same news twice in system chat.
		w.markProfileDirty(p.peerID, "")
		return privateSystemReply(p, protocol.Noticef("邮件已寄出至「%s」（金币 %d · 附件 %d 组 · 邮资 %d 金）", recipient, gold, len(sent.Attachments()), progression.MailPostageGold)), true
	}
	if lower == "/roll" || strings.HasPrefix(lower, "/roll ") {
		maxVal := 100
		if fields := strings.Fields(text); len(fields) >= 2 {
			if parsed, err := strconv.Atoi(fields[1]); err == nil {
				if parsed < 2 {
					parsed = 2
				}
				if parsed > 1000 {
					parsed = 1000
				}
				maxVal = parsed
			}
		}
		roll := w.nextRoll(maxVal)
		return w.groupSystemLine(p, protocol.Noticef("%s 掷出 %d 点（1-%d）", p.name, roll, maxVal)), true
	}

	return w.sayLine(p, progression.MaskChat(text))
}

// groupSystemLine is a public system line about p (a /roll result or a /ready call): it goes to p's party when p is in one, and to the room otherwise.
func (w *World) groupSystemLine(p *playerState, text string) protocol.ChatMessage {
	msg := protocol.ChatMessage{Sender: "System", Text: text, System: true}
	if len(w.PartyRoster(p.peerID)) > 1 {
		msg.Channel = protocol.ChatChannelParty
	}
	return msg
}

// chatCommandAllowedWhileMuted reports whether lower is a slash command whose reply only reaches the asker, so a muted player may still use it; anything another player can see is refused while muted.
func chatCommandAllowedWhileMuted(lower string) bool {
	switch lower {
	case "/help", "/pvp", "/rep", "/home", "/gm":
		return true
	}
	if strings.HasPrefix(lower, "/report ") || strings.HasPrefix(lower, "/redeem ") {
		return true
	}
	if strings.HasPrefix(lower, "/gm ") {
		fields := strings.Fields(lower[len("/gm "):])
		return len(fields) == 0 || fields[0] != "announce"
	}
	return false
}

// liveTradeTarget resolves the live-player index of a trade command the same way handleTradeAction does: the idx-th other human with a profile in PeerID order.
func (w *World) liveTradeTarget(p *playerState, idx int) *playerState {
	seen := 0
	for _, id := range w.sortedPeerIDs() {
		other := w.players[id]
		if other == nil || other.isBot || other.peerID == p.peerID || other.profile == nil {
			continue
		}
		if seen == idx {
			return other
		}
		seen++
	}
	return nil
}

// parseMailSlots parses the /mail Bag slot argument: one slot or up to progression.MaxMailAttachments comma-separated slots (0-based). A lone negative number attaches nothing, as the single-slot form always allowed.
func parseMailSlots(s string) ([]int, bool) {
	parts := strings.Split(s, ",")
	if len(parts) > progression.MaxMailAttachments {
		return nil, false
	}
	slots := make([]int, 0, len(parts))
	for _, part := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return nil, false
		}
		if v < 0 {
			if len(parts) == 1 {
				return nil, true
			}
			return nil, false
		}
		slots = append(slots, v)
	}
	return slots, true
}

// parseMailGold parses a /mail gold or cash-on-delivery amount. Only base-10 values that fit a mail's uint32 gold field (and the platform int) are accepted, so an oversized number is refused instead of wrapping.
func parseMailGold(s string) (int, bool) {
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil || v > math.MaxInt {
		return 0, false
	}
	return int(v), true
}

func (w *World) nextRoll(maxVal int) int {
	if w.rollState == 0 {
		w.rollState = w.roomID ^ 0x9e3779b97f4a7c15
		if w.rollState == 0 {
			w.rollState = 0x517cc1b727220a95
		}
	}
	// SplitMix64 step for deterministic, well-distributed rolls.
	w.rollState += 0x9e3779b97f4a7c15
	z := w.rollState
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z = z ^ (z >> 31)
	return int(z%uint64(maxVal)) + 1
}

// enterDungeon moves the room into encounter wing on w.difficulty. It refuses (and reports false) when the run leader's keystone or weekly lockout does not allow the run; see runEntryBlock.
func (w *World) enterDungeon(wing uint8) bool {
	if w.shard.role == RoleHub {
		return w.requestInstance(wing)
	}
	wing %= uint8(len(w.bundle.Encounters.Encounters))
	leader := w.runLeader()
	if block := w.runEntryBlock(leader, wing, w.difficulty); block != "" {
		w.notifyRunBlocked(leader, block)
		if w.zone == protocol.ZoneHub {
			w.forceFiveMan = false
			w.keystoneLevel = 0
			w.affixMask = 0
		}
		return false
	}
	// The per-run paid add slots belong to the instance: they clear only when the room enters a wing from outside it (or a different wing), never when the same instance is restarted in place, so re-entering or re-difficulting cannot respawn and re-pay the vanguards.
	if w.zone != protocol.ZoneDungeon || w.encounterIdx != wing {
		w.runPaidAdds = 0
	}
	w.encounterIdx = wing
	w.zone = protocol.ZoneDungeon
	w.activeRandomRun = false
	w.activeRandomCTA = false
	w.configureRun(leader, wing)
	_ = w.resetEncounter()
	w.syncBots()
	enc := w.currentEncounter()
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		p.lastClear = nil
		p.mountedID = 0
		if p.isBot || p.profile == nil {
			continue
		}
		res := p.profile.OnEnterDungeon()
		w.applyProfileStats(p, true)
		w.persistProfile(p)
		notice := protocol.Noticef("进入 %s", enc.Name)
		if r := w.rewards.run; r.active {
			notice = protocol.Noticef("秘境钥石 +%d %s：限时 %d 秒", r.level, enc.Name, int(r.limitSec))
		}
		if len(res.CompletedQuests) > 0 {
			notice = protocol.Noticef("任务完成：%s", res.CompletedQuests[0])
		}
		w.markProfileDirty(p.peerID, notice)
	}
	return true
}

func (w *World) returnToHub() {
	switch w.shard.role {
	case RoleHub:
		// Already in the open world; repositioning here would teleport every player of the shard.
		return
	case RoleInstance:
		w.returnPartyToHub()
		return
	}
	w.abandonKeystoneRun()
	w.rewards.run = keystoneRunState{}
	w.zone = protocol.ZoneHub
	w.activeRandomRun = false
	w.activeRandomCTA = false
	w.forceFiveMan = false
	w.keystoneLevel = 0
	w.affixMask = 0
	// The run's difficulty and the boss's enrage and phase end with the run, so none of them carry over into the open world or the next instance.
	w.difficulty = data.DiffNormal
	w.encounterState = protocol.EncounterActive
	w.encounterTicks = 0
	w.clearBossEncounterState()
	w.syncBots()
	ids := w.sortedPeerIDs()
	for idx, id := range ids {
		p := w.players[id]
		p.discardInput()
		p.caster.Reset()
		p.hasActiveCD = false
		p.threat = 0
		p.lastClear = nil
		p.x, p.z = spawnPosForIndex(idx)
		p.yaw = math.Pi
		p.respawnTicks = 0
		w.applyProfileStats(p, true)
		if !p.isBot {
			w.markProfileDirty(p.peerID, protocol.Noticef("已返回圣所主城"))
		}
	}
}

// loadProfile builds name's profile from its saved snapshot in store (a fresh profile when there is none). It touches no World state, so it may run on any goroutine.
func loadProfile(bundle *data.Bundle, store progression.Store, name string, classIdx uint8, clock func() time.Time) (*progression.Profile, error) {
	// The profile reads the World's server clock from the start, so its restored cycles and mail stamps use the same clock as every later reset.
	prof, err := progression.NewProfileWithClock(bundle, name, classIdx, clock)
	if err != nil {
		return nil, fmt.Errorf("sim: new profile %q: %w", name, err)
	}
	if store == nil {
		return prof, nil
	}
	load := store.Load
	if q, ok := store.(*progression.SaveQueue); ok {
		// A login reads the newest queued snapshot instead of flushing it first: the flush waits for every sender Hold linked to this character, and such a hold can be waiting for this very login to seat the character and link its letter, which would never happen.
		load = q.Peek
	}
	snap, ok, err := load(name)
	if err != nil {
		return nil, fmt.Errorf("sim: load profile %q: %w", name, err)
	}
	if ok {
		if err := prof.Restore(snap); err != nil {
			return nil, fmt.Errorf("sim: restore profile %q: %w", name, err)
		}
	}
	return prof, nil
}

// ProfileLoad is a character profile loaded off the World's goroutine by the function BeginProfileLoad returns. Hand it to AddLoadedPlayer, or to AbandonProfileLoad when the player is gone before it is seated.
type ProfileLoad struct {
	name     string
	classIdx uint8
	prof     *progression.Profile
	err      error
}

// Err reports why the load failed (store error or a save Restore rejects), or nil.
func (l *ProfileLoad) Err() error {
	if l == nil {
		return errors.New("sim: no profile load")
	}
	return l.err
}

// Name returns the character name being loaded.
func (l *ProfileLoad) Name() string {
	if l == nil {
		return ""
	}
	return l.name
}

// BeginProfileLoad claims name's mail ownership for this World and returns a function that loads and restores its saved profile. The returned function does no World access and is meant to run on a background goroutine, so a slow store never stalls the room tick; BeginProfileLoad and the AddLoadedPlayer / AbandonProfileLoad that consume its result run on the World's goroutine. Claiming before the load keeps the mail courier's guarantee: an offline letter either lands in the snapshot this load reads or is queued for this room.
func (w *World) BeginProfileLoad(name string, classIdx uint8) func() *ProfileLoad {
	if n := uint8(len(w.bundle.Classes.Classes)); n > 0 {
		classIdx %= n
	}
	w.claimMailPresence(name)
	bundle, store, mail, clock := w.bundle, w.store, w.courier(), w.clockFunc()
	return func() *ProfileLoad {
		mail.waitOffline(name)
		prof, err := loadProfile(bundle, store, name, classIdx, clock)
		return &ProfileLoad{name: name, classIdx: classIdx, prof: prof, err: err}
	}
}

// AbandonProfileLoad gives up the mail ownership BeginProfileLoad claimed for name without saving anything.
func (w *World) AbandonProfileLoad(name string) {
	w.abandonMailPresence(name)
}

// AddLoadedPlayer seats peer with the profile a BeginProfileLoad function produced, so the save is read once and never on the World's goroutine. A failed load releases the claimed mail ownership and returns its error without seating or saving anything.
func (w *World) AddLoadedPlayer(peer netplay.PeerID, load *ProfileLoad, gender uint8, ap protocol.Appearance) error {
	if load == nil {
		return errors.New("sim: no profile load")
	}
	if load.err != nil || load.prof == nil {
		w.abandonMailPresence(load.name)
		return load.Err()
	}
	if existing, exists := w.players[peer]; exists {
		// addParticipant would only refresh the existing entry and discard this profile; keep the ownership the existing entry already holds.
		if err := w.AddPlayerWithAppearance(peer, load.name, load.classIdx, gender, ap); err != nil {
			return err
		}
		if existing.profile != nil {
			// The refresh copies the requested look as is; keep the outfit unlock rule of initPlayerProfile.
			existing.appearance = joinAppearance(existing.appearance, existing.profile.Appearance, existing.profile.UnlockedOutfits)
			existing.profile.Appearance = existing.appearance
		}
		return nil
	}
	if err := w.addParticipantWith(peer, load.name, load.classIdx, gender%2, ap.Normalize(), false, load.prof); err != nil {
		w.abandonMailPresence(load.name)
		return err
	}
	w.syncBots()
	return nil
}

func (w *World) initPlayerProfile(p *playerState, preloaded *progression.Profile) error {
	if p.isBot {
		return nil
	}
	prof := preloaded
	if prof == nil {
		// Claim mail ownership before loading so offline deliveries either land in the snapshot we load or queue for this room.
		w.claimMailPresence(p.name)
		w.courier().waitOffline(p.name)
		var err error
		prof, err = loadProfile(w.bundle, w.store, p.name, p.classIdx, w.clockFunc())
		if err != nil {
			w.abandonMailPresence(p.name)
			return err
		}
	}
	prof.SetClock(w.clockFunc())
	// The saved class is authoritative for an existing character: the Join request's class only applies to a brand-new save (loadProfile keeps the restored class). Class changes go through the class trainer (SwitchClass).
	if n := uint8(len(w.bundle.Classes.Classes)); n > 0 {
		prof.Class %= n
	}
	p.classIdx = prof.Class
	p.classDef = w.bundle.ClassByIndex(p.classIdx)
	prof.Gender = p.gender
	// The Join request only picks face and body freely; a wardrobe outfit must already be unlocked on this character, the same rule CmdSetOutfit enforces.
	p.appearance = joinAppearance(p.appearance, prof.Appearance, prof.UnlockedOutfits)
	prof.Appearance = p.appearance
	p.profile = prof
	notice := restoreNotice(prof.RestoreChanges)
	if w.zone == protocol.ZoneDungeon {
		res := prof.OnEnterDungeon()
		if len(res.CompletedQuests) > 0 {
			notice = protocol.Noticef("任务完成：%s", res.CompletedQuests[0])
		}
	}
	w.applyProfileStats(p, true)
	w.onSocialLogin(p)
	// Letters that expired while the character was offline go back to their senders at login.
	if n := w.expireMail(p); n > 0 && notice == "" {
		notice = protocol.Noticef("%d 封邮件已过期：玩家来信已退回寄件人", n)
	}
	w.markProfileDirty(p.peerID, notice)
	w.persistProfile(p)
	return nil
}

// restoreNotice words the login notice for what Restore changed in a save: migrated or removed items, and numeric fields (gold, level, ranks, enhancement, talents) clamped back into range, counted separately so a corrected number is not reported as an item.
func restoreNotice(changes []progression.ItemRestoreChange) string {
	items, numbers, vaulted := 0, 0, 0
	for _, c := range changes {
		switch {
		case c.Container == progression.RestoreChangeNumeric && c.Slot == progression.RestoreFieldGoldToVault:
			from, _ := strconv.Atoi(c.From)
			to, _ := strconv.Atoi(c.To)
			vaulted += to - from
		case c.Container == progression.RestoreChangeNumeric:
			numbers++
		default:
			items++
		}
	}
	var notice string
	switch {
	case items > 0 && numbers > 0:
		notice = protocol.Noticef("存档中有 %d 件已下架或改名的物品已自动迁移，%d 项超出范围的数值已修正", items, numbers)
	case items > 0:
		notice = protocol.Noticef("存档中有 %d 件已下架或改名的物品已自动迁移", items)
	case numbers > 0:
		notice = protocol.Noticef("存档中有 %d 项超出范围的数值已修正", numbers)
	}
	if vaulted > 0 {
		vault := protocol.Noticef("携带金币超出上限 %d，超出的 %d 金已存入仓库", progression.MaxGold, vaulted)
		if notice == "" {
			return vault
		}
		return protocol.JoinNotices(notice, vault)
	}
	return notice
}

// joinAppearance returns the look a joining character may wear: the requested face and body, and the requested wardrobe outfit transmog only when that outfit's bit is set in unlocked. Without the transmog flag the world draws the outfit of the equipped chest armor and OutfitColor is only the character-creation preview, so it passes through. A transmog request for a locked outfit keeps the saved transmog when that outfit is unlocked; otherwise the character follows its armor again, keeping the saved OutfitColor (outfit 0 when even that is locked; a brand-new save has the default outfit).
func joinAppearance(requested, saved protocol.Appearance, unlocked uint16) protocol.Appearance {
	ap := requested.Normalize()
	if ap.CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 || unlocked&(1<<ap.OutfitColor) != 0 {
		return ap
	}
	saved = saved.Normalize()
	ap.OutfitColor = saved.OutfitColor
	if unlocked&(1<<saved.OutfitColor) == 0 {
		ap.OutfitColor = 0
	}
	if saved.CosmeticFlags&protocol.CosmeticOutfitTransmog == 0 || unlocked&(1<<saved.OutfitColor) == 0 {
		ap.CosmeticFlags &^= protocol.CosmeticOutfitTransmog
	}
	return ap
}

func (w *World) applyProfileStats(p *playerState, refill bool) {
	maxHP := p.classDef.MaxHealth
	maxMP := p.classDef.MaxMana
	moveSpd := p.classDef.MoveSpeed
	if p.profile != nil {
		b := p.profile.StatBonuses()
		maxHP += b.MaxHealth
		maxMP += b.MaxMana
		moveSpd += b.MoveSpeed
	}
	p.maxHealth = maxHP
	p.maxMana = maxMP

	curHP := maxHP
	curMP := maxMP
	if !refill && p.sheet != nil {
		curHP = math.Min(maxHP, p.sheet.Value("health"))
		curMP = math.Min(maxMP, p.sheet.Value("mana"))
	} else if p.sheet != nil && p.sheet.Value("health") <= 0 && w.zone == protocol.ZoneDungeon && w.encounterState == protocol.EncounterActive {
		// A refill (level-up, gear or talent change) never revives a player who died during a live boss encounter; only the encounter ending does.
		curHP = 0
		curMP = math.Min(maxMP, p.sheet.Value("mana"))
	}
	sheet, err := newCombatSheet(maxHP, maxMP, moveSpd)
	if err != nil {
		return
	}
	_ = sheet.SetBase("health", curHP)
	_ = sheet.SetBase("mana", curMP)
	w.preserveTimedEffects(p.sheet, sheet)
	p.sheet = sheet
	if p.caster != nil {
		p.caster.Sheet = sheet
	}
	p.buffsDirty = true
	refreshPlayerGearVis(p)
}

// persistProfile records that p's profile changed. It is cheap enough to call after every command: flushDirtyProfiles hands each changed profile to the save queue at most once per saveFlushIntervalSeconds, and the queue writes it off the World's goroutine. Use persistProfileNow for changes that must reach the store immediately.
func (w *World) persistProfile(p *playerState) {
	if p.isBot || p.profile == nil || w.saves == nil {
		return
	}
	p.persistDirty = true
}

// persistProfileSoon marks p's profile for a write at the start of the next tick instead of the next flush interval, for changes whose loss in a crash would duplicate or destroy value across characters: trades, mail and COD settlement, auction and crystal spending. Deferring to the tick boundary means a burst of such commands still costs one snapshot per tick.
func (w *World) persistProfileSoon(p *playerState) {
	if p.isBot || p.profile == nil || w.saves == nil {
		return
	}
	p.persistDirty = true
	p.persistUrgent = true
	w.urgentSaves = true
}

// persistProfileNow snapshots p's profile and queues it for an immediate background write. Logout uses it because the player is gone after this tick.
func (w *World) persistProfileNow(p *playerState) {
	if p.isBot || p.profile == nil || w.saves == nil {
		return
	}
	p.persistDirty = false
	p.persistUrgent = false
	w.saves.Enqueue(p.profile.Snapshot())
}

// saveFlushIntervalSeconds bounds how often a changed profile is snapshotted and queued, so a player spamming cheap commands costs at most one write per interval instead of one per command.
const saveFlushIntervalSeconds = 5

// flushDirtyProfiles queues every changed profile once per saveFlushIntervalSeconds and refreshes each player's save-failure state from the queue, which retries failed writes on its own backoff.
func (w *World) flushDirtyProfiles() {
	if w.saves == nil {
		return
	}
	if w.urgentSaves {
		w.urgentSaves = false
		for _, id := range w.sortedPeerIDs() {
			if p := w.players[id]; p != nil && p.persistUrgent {
				w.persistProfileNow(p)
			}
		}
	}
	interval := uint64(max(1, w.tickRate*saveFlushIntervalSeconds))
	if w.tick%interval != 0 {
		return
	}
	w.queueDirtyProfiles()
	w.refreshSaveHealth()
	w.pruneDeparted()
}

func (w *World) queueDirtyProfiles() {
	for _, id := range w.sortedPeerIDs() {
		if p := w.players[id]; p != nil && p.persistDirty {
			w.persistProfileNow(p)
		}
	}
}

// refreshSaveHealth mirrors the save queue's failure state onto each player and warns a player once per outage. Store outages are reported here and through the queue's stats instead of flooding the 6-entry anti-cheat alert ring.
func (w *World) refreshSaveHealth() {
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p.profile == nil {
			continue
		}
		failing, _ := w.saves.Failing(p.name)
		if failing && !p.saveFailed {
			w.markProfileNotice(p.peerID, protocol.Noticef("警告：存档写入失败，将自动重试；请联系管理员检查存储服务"))
		}
		p.saveFailed = failing
	}
}

// pruneDeparted forgets removed characters whose final write has completed.
func (w *World) pruneDeparted() {
	kept := w.departed[:0]
	for _, name := range w.departed {
		if w.saves.Queued(name) {
			kept = append(kept, name)
		}
	}
	clear(w.departed[len(kept):])
	w.departed = kept
}

// FlushSaves queues every changed profile and waits until the profiles of this World's players, and of the players it removed since, are written. The server calls it on room shutdown after removing every player. It blocks on the store, so it must not run inside a normal tick; call it on the World's goroutine.
func (w *World) FlushSaves() error {
	if w.saves == nil {
		return nil
	}
	// Offline mail deliveries queue the recipients' snapshots (and release held senders) when they finish.
	w.courier().waitJobs()
	w.queueDirtyProfiles()
	names := append([]string(nil), w.departed...)
	for _, id := range w.sortedPeerIDs() {
		if p := w.players[id]; p != nil && !p.isBot && p.profile != nil {
			names = append(names, p.name)
		}
	}
	err := w.saves.FlushNames(names...)
	w.refreshSaveHealth()
	w.pruneDeparted()
	return err
}

// PendingSaveRetries returns how many connected players have unsaved progress waiting for the save queue to retry a failed write.
func (w *World) PendingSaveRetries() int {
	n := 0
	for _, p := range w.players {
		if p.saveFailed {
			n++
		}
	}
	return n
}

// victorySave keeps the original party even if a member disconnects while the batch is being written.
type victorySave struct {
	started uint64
	names   []string
	loot    []protocol.CombatEvent
}

func (w *World) publishedEncounterState() uint8 {
	if w.pendingVictory != nil {
		return protocol.EncounterActive
	}
	return w.encounterState
}

// pollVictorySave publishes the profile, victory state and loot together on a tick boundary. Never wait for the database on the room goroutine.
func (w *World) pollVictorySave() {
	v := w.pendingVictory
	for _, name := range v.names {
		if failed, _ := w.saves.Failing(name); failed || w.saves.Queued(name) {
			if w.tick-v.started == uint64(w.secToTicks(2)) {
				for _, p := range w.humanPlayers {
					w.pushDirectChat(p.peerID, privateSystemReply(p, "正在保存副本奖励，保存成功后将自动结算。"))
				}
			}
			return
		}
	}
	w.pendingVictory = nil
	for _, ev := range v.loot {
		w.emitEvent(ev)
	}
}

func (w *World) awardVictoryRewards() {
	enc := w.currentEncounter()
	clearSec := float32(w.encounterTicks) / float32(max(1, w.tickRate))
	if clearSec < 1 {
		clearSec = 1
	}
	// A 5-player Mythic Ascent kill only pays out as the completion of a live keystone run; re-killing the boss after the run finished (Retry) or without a run pays the locked token.
	mplusDungeon := w.difficulty == data.DiffAscent && !enc.IsRaid
	keyOut := w.settleKeystoneRun()
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p.isBot || p.profile == nil {
			continue
		}
		if w.pendingVictory != nil {
			w.pendingVictory.names = append(w.pendingVictory.names, p.name)
		}
		baseClear := protocol.DungeonClearView{
			Wing:       w.encounterIdx,
			Difficulty: w.difficulty,
			ClearSec:   uint16(math.Round(float64(clearSec))),
		}
		if ok, reason := w.rewardEligible(p); !ok {
			p.lastClear = &baseClear
			w.markProfileDirty(p.peerID, reason)
			continue
		}
		keyNotice := w.keystoneClearNotice(keyOut, p)
		if p.profile.BossLootLocked(enc, w.difficulty) || (mplusDungeon && !keyOut.valid) {
			res := p.profile.OnLockedBossDefeated(enc.BossID)
			locked := baseClear
			locked.XPGained = uint32(max(0, res.XPGained))
			locked.Drops = []protocol.BagItemView{{ItemID: "aether-shard", Count: uint16(progression.LockedBossTokenShards)}}
			p.lastClear = &locked
			w.applyProfileStats(p, res.LeveledUp)
			w.persistProfile(p)
			notice := protocol.Noticef("本周已获得该首领奖励：仅获得 %d 枚以太碎片", progression.LockedBossTokenShards)
			if mplusDungeon && !keyOut.valid {
				notice = protocol.Noticef("没有进行中的钥石挑战：仅获得 %d 枚以太碎片", progression.LockedBossTokenShards)
			}
			w.markProfileDirty(p.peerID, protocol.JoinNotices(keyNotice, notice))
			continue
		}
		res, err := p.profile.OnBossDefeatedWithDifficulty(enc.BossID, enc.LootTable, w.difficulty)
		if err != nil {
			continue
		}
		if mplusDungeon && keyOut.valid {
			keyGold, keyShards := p.profile.GrantKeystoneRewardBonus(keyOut.level, keyOut.timed)
			res.GoldGained += keyGold
			if keyShards > 0 {
				res.Drops = append(res.Drops, loot.Drop{Item: "aether-shard", Count: keyShards})
			}
		}
		// The endgame ladder piece is granted before RecordInstanceClear locks a raid boss for the week.
		if id, ok := w.grantEndgamePiece(p, enc, keyOut); ok {
			res.Drops = append(res.Drops, loot.Drop{Item: id, Count: 1})
		}
		var timedKey uint8
		if mplusDungeon && keyOut.timed {
			timedKey = keyOut.level
		}
		isNewBest, _ := p.profile.RecordInstanceClear(enc, w.difficulty, timedKey, clearSec)
		if !enc.IsRaid && (w.difficulty == data.DiffMythic || w.difficulty == data.DiffAscent) && !p.profile.HasKeystone() {
			p.profile.GrantKeystone(progression.MinKeystoneLevel, w.rollKeystoneWing())
			got := protocol.Noticef("获得秘境钥石 +%d %s", progression.MinKeystoneLevel, w.bundle.EncounterByIndex(p.profile.Instance.KeystoneWing).Name)
			keyNotice = protocol.JoinNotices(keyNotice, got)
		}
		_, _ = p.profile.GrantDungeonCurrencies(w.difficulty, enc.IsRaid)
		w.onRealmBossClear(p, w.encounterIdx)
		clearDrops := make([]protocol.BagItemView, 0, len(res.Drops))
		for _, d := range res.Drops {
			clearDrops = append(clearDrops, protocol.BagItemView{
				ItemID: d.Item,
				Count:  uint16(max(1, d.Count)),
			})
		}
		totalGold := uint32(max(0, res.GoldGained))
		totalXP := uint32(max(0, res.XPGained))
		var randBonus bool
		var randGold, randXP uint16
		var randShards uint8
		if w.activeRandomRun {
			rg, rx, rs, _ := p.profile.GrantRandomDungeonBonus(w.difficulty, w.activeRandomCTA)
			if enc.IsRaid {
				extraG, extraX, extraS := progression.RaidFinderBonus(w.difficulty, false, w.activeRandomCTA)
				if extraG > rg {
					rg += p.profile.CreditGold(extraG - rg)
				}
				if extraX > rx {
					diffX := extraX - rx
					_ = p.profile.AddXP(diffX)
					rx = extraX
				}
				if extraS > rs {
					p.profile.AddBagItemOrMail("aether-shard", extraS-rs, "团队副本查找器", "团本奖励补发")
					rs = extraS
				}
			}
			randBonus = true
			randGold = uint16(max(0, rg))
			randXP = uint16(max(0, rx))
			randShards = uint8(max(0, rs))
			totalGold += uint32(rg)
			totalXP += uint32(rx)
		}
		p.lastClear = &protocol.DungeonClearView{
			Wing:         w.encounterIdx,
			Difficulty:   w.difficulty,
			ClearSec:     uint16(math.Round(float64(clearSec))),
			GoldGained:   totalGold,
			XPGained:     totalXP,
			NewBest:      isNewBest,
			RandomBonus:  randBonus,
			RandomGold:   randGold,
			RandomXP:     randXP,
			RandomShards: randShards,
			Drops:        clearDrops,
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)

		var parts []string
		lootParts := []string{keyNotice}
		if len(res.CompletedQuests) > 0 {
			lootParts = append(lootParts, protocol.Noticef("任务完成：%s", res.CompletedQuests[0]))
		}
		for _, d := range res.Drops {
			name := d.Item
			if def, ok := w.bundle.Items.Item(d.Item); ok {
				name = def.Name
			}
			if d.Count > 1 {
				parts = append(parts, fmt.Sprintf("%dx %s", d.Count, name))
			} else {
				parts = append(parts, name)
			}
			lootParts = append(lootParts, protocol.Noticef("战利品：%s ×%d", d.Item, max(1, d.Count)))
		}
		// The floating combat label stays the short item-name list; the profile notice is coded so the client renders it in the active locale.
		label := "Loot: " + strings.Join(parts, ", ")
		w.markProfileDirty(p.peerID, protocol.JoinNotices(lootParts...))
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        w.boss.x,
			ToZ:        w.boss.z,
			Value:      int32(res.XPGained),
			Label:      label,
		})
	}
}

func (w *World) markProfileDirty(peer netplay.PeerID, notice string) {
	if w.dirtyProfiles == nil {
		w.dirtyProfiles = make(map[netplay.PeerID]string)
	}
	w.dirtyProfiles[peer] = notice
}

// markProfileNotice marks peer dirty with notice unless a non-empty notice is already pending for this drain, so system warnings never overwrite a gameplay notice the player has not seen yet.
func (w *World) markProfileNotice(peer netplay.PeerID, notice string) {
	if pending, ok := w.dirtyProfiles[peer]; ok && pending != "" {
		return
	}
	w.markProfileDirty(peer, notice)
}

// DrainProfileUpdates returns and clears pending profile changes, keeping a party's settlement queued until the save succeeds.
func (w *World) DrainProfileUpdates() map[netplay.PeerID]protocol.ProfileUpdate {
	if w.pendingVictory != nil {
		return nil
	}
	w.reportLostGrants()
	w.reportCapNotices()
	if len(w.dirtyProfiles) == 0 {
		return nil
	}
	out := make(map[netplay.PeerID]protocol.ProfileUpdate, len(w.dirtyProfiles))
	for peer, notice := range w.dirtyProfiles {
		p, ok := w.players[peer]
		if !ok || p.profile == nil {
			continue
		}
		if p.cr.gearStatsStale {
			p.cr.gearStatsStale = false
			w.applyProfileStats(p, false)
			w.persistProfile(p)
		}
		u := w.withOpenWorldProfileExt(p, w.buildProfileUpdate(p, notice))
		u.Ext = w.appendCombatRulesExt(p, u.Ext)
		u.Ext = w.appendCoreLoopExt(p, u.Ext)
		u.Ext = w.appendEconomyExt(p, u.Ext)
		u.Ext = w.appendInspectExt(p, u.Ext)
		u.Ext = w.appendLootRollExt(p, u.Ext)
		// The social fields go last: their paged lists are the largest fields, and the encoder drops whatever no longer fits protocol.MaxExtBytes, so the small state fields above always arrive.
		u.Ext = append(u.Ext, w.buildSocialExt(p)...)
		out[peer] = u
	}
	clear(w.dirtyProfiles)
	return out
}

// reportLostGrants surfaces system rewards a profile could not deliver because its Bag, Warehouse and capped mail queue were all full: each loss goes to the ops alert ring and the player sees a warning instead of the reward silently vanishing.
func (w *World) reportLostGrants() {
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p.profile == nil {
			continue
		}
		lost := p.profile.TakeLostGrants()
		if len(lost) == 0 {
			continue
		}
		for _, l := range lost {
			w.ensureOpsHub().RecordAntiCheatAlert(fmt.Sprintf("[邮件系统] %s 邮箱队列已满，奖励无法投递：%s", p.name, l))
		}
		w.markProfileDirty(p.peerID, protocol.Noticef("警告：行囊、仓库与邮箱均已满，%d 份奖励无法投递（%s）；请立即清理邮箱", len(lost), lost[0]))
	}
}

// reportCapNotices tells each player about credits a wallet cap mailed away or refused (progression.Profile.TakeCapNotices). The cap notice is appended to any notice already pending for this drain so the reward message that caused it is not lost.
func (w *World) reportCapNotices() {
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p.profile == nil {
			continue
		}
		notices := p.profile.TakeCapNotices()
		if len(notices) == 0 {
			continue
		}
		msg := strings.Join(notices, "；")
		if pending := w.dirtyProfiles[p.peerID]; pending != "" {
			if protocol.IsCodedNotice(pending) {
				// The cap text comes from pkg/progression as plain Chinese; it travels as an uncoded part after the coded reward notice.
				msg = protocol.JoinNotices(pending, msg)
			} else {
				msg = pending + "；" + msg
			}
		}
		w.markProfileDirty(p.peerID, msg)
	}
}

func (w *World) buildProfileUpdate(p *playerState, notice string) protocol.ProfileUpdate {
	prof := p.profile
	bonuses := prof.StatBonuses()
	var equipped [protocol.EquipSlots]string
	for i, slot := range progression.EquipmentSlotNames {
		if id, ok := prof.Equip.Equipped(slot); ok {
			equipped[i] = id
		}
	}

	var bag []protocol.BagItemView
	for i := range prof.Bag.Len() {
		st := prof.Bag.Slot(i)
		if st.Empty() {
			continue
		}
		bag = append(bag, protocol.BagItemView{
			Slot:   uint8(i),
			ItemID: st.Item,
			Count:  uint16(st.Count),
			Flags:  prof.ItemFlagsForSlot(st.Item, prof.BagBound[i]),
		})
	}
	var bank []protocol.BagItemView
	if prof.Bank != nil {
		for i := range prof.Bank.Len() {
			st := prof.Bank.Slot(i)
			if st.Empty() {
				continue
			}
			bank = append(bank, protocol.BagItemView{
				Slot:   uint8(i),
				ItemID: st.Item,
				Count:  uint16(st.Count),
				Flags:  prof.ItemFlagsForSlot(st.Item, prof.BankBound[i]),
			})
		}
	}

	quests := make([]protocol.QuestView, 0, len(w.bundle.Quests.Quests))
	for _, q := range w.bundle.Quests.Quests {
		meta := data.MetaForQuest(q.ID)
		st := prof.QuestStateOf(q.ID)
		quests = append(quests, protocol.QuestView{
			ID:        q.ID,
			Category:  uint8(meta.Category),
			Title:     q.Title,
			Summary:   prof.QuestSummaryText(q),
			State:     st,
			Completed: st == protocol.QuestStateClaimed,
			Tracked:   prof.IsQuestTracked(q.ID),
		})
	}

	var enhance [protocol.EquipSlots]uint8
	for i := range protocol.EquipSlots {
		enhance[i] = uint8(prof.Enhance[i])
	}
	wingClears, wingBestSec := prof.DungeonClearMatrix(w.bundle.Encounters.Encounters)
	var guildView *protocol.GuildView
	if prof.InGuild() {
		guildView = &protocol.GuildView{
			Name:           prof.Guild.Name,
			Tag:            prof.Guild.Tag,
			Notice:         prof.Guild.Notice,
			Rank:           prof.Guild.Rank,
			Level:          prof.Guild.Level,
			XP:             prof.Guild.XP,
			NextXP:         progression.GuildXPForNextLevel(prof.Guild.Level),
			Funds:          prof.Guild.Funds,
			Contrib:        prof.Guild.Contrib,
			CheckInCount:   prof.Guild.CheckInCount,
			CheckedInToday: prof.Guild.CheckedInToday,
			PerkLevels:     prof.Guild.PerkLevels,
		}
	}
	friendViews := make([]protocol.FriendView, len(prof.Friends))
	for i, f := range prof.Friends {
		// Class, level, online status and location come from the shared presence registry, not the save.
		pres := w.social().PresenceOf(f.Name)
		friendViews[i] = protocol.FriendView{
			Name:        f.Name,
			Class:       pres.Class,
			Level:       pres.Level,
			Zone:        pres.Zone,
			Online:      pres.Online,
			Affinity:    f.Affinity,
			GiftedToday: f.GiftedToday,
			GiftPending: f.GiftPending,
			Blocked:     f.Blocked,
		}
	}
	reqViews := make([]protocol.FriendRequestView, len(prof.FriendRequests))
	for i, rq := range prof.FriendRequests {
		reqViews[i] = protocol.FriendRequestView{
			Name:    rq.Name,
			Class:   rq.Class,
			Level:   rq.Level,
			Message: rq.Message,
		}
	}
	var partyView *protocol.PartyView
	if prof.InParty() {
		pm := make([]protocol.PartyMemberView, len(prof.Party.Members))
		for i, m := range prof.Party.Members {
			pm[i] = protocol.PartyMemberView{
				Name:  m.Name,
				Realm: m.Realm,
				Class: m.Class,
				Level: m.Level,
				Ready: m.Ready,
			}
		}
		partyView = &protocol.PartyView{
			Name:             prof.Party.Name,
			Realm:            prof.Party.Realm,
			TargetWing:       prof.Party.TargetWing,
			TargetDiff:       prof.Party.TargetDiff,
			LootMode:         w.partyLootModeOf(p),
			ReadyCheck:       prof.Party.ReadyCheck,
			HasTrinity:       prof.HasPartyTrinity(),
			CrossRealm:       prof.Party.CrossRealm,
			IsRaid:           prof.Party.IsRaid,
			ListedCrossRealm: prof.Party.ListedCrossRealm,
			Members:          pm,
		}
	}
	return protocol.ProfileUpdate{
		Level:               uint16(prof.Level),
		XP:                  uint32(prof.XP),
		NextXP:              uint32(prof.NextLevelXP()),
		Clears:              uint32(prof.Clears),
		Gold:                uint32(prof.Gold),
		BonusHP:             int32(math.Round(bonuses.MaxHealth)),
		BonusPower:          int32(math.Round(bonuses.PowerBonus)),
		BonusSpeed:          float32(bonuses.MoveSpeed),
		Equipped:            equipped,
		Enhance:             enhance,
		Enchants:            prof.Enchants,
		Gems:                prof.Gems,
		BonusCritPct:        uint8(min(100, max(0, int(math.Round(bonuses.TotalCritChance()*100))))),
		BonusCDRPct:         uint8(min(35, max(0, int(math.Round(bonuses.CooldownPct*100))))),
		BonusReactionPct:    uint8(min(255, max(0, int(math.Round(bonuses.ReactionPct*100))))),
		TalentPoints:        uint8(prof.AvailableTalentPoints()),
		TalentRanks:         prof.TalentRanksForActiveClass(),
		OpenedChestMask:     prof.OpenedChestMask(),
		WaypointMask:        prof.WaypointMask(),
		SkyseedMask:         prof.SkyseedMask(),
		SkillRanks:          prof.SkillRanksForActiveClass(),
		Bag:                 bag,
		Quests:              quests,
		LastNotice:          notice,
		UnlockedOutfits:     prof.UnlockedOutfits,
		WingClears:          wingClears,
		WingBestSec:         wingBestSec,
		LastClear:           p.lastClear,
		Guild:               guildView,
		FriendAffinityTotal: prof.TotalFriendAffinity(),
		Friends:             friendViews,
		FriendRequests:      reqViews,
		Party:               partyView,
		RandomClears:        uint16(max(0, prof.RandomDungeonClears)),
		DailyRandomClaimed:  prof.DailyRandomClaimed,
		UnlockedMounts:      prof.UnlockedMounts | progression.DefaultUnlockedMounts,
		SelectedMount:       prof.ActiveMountDef().ID,
		Queue:               w.buildQueueView(p),
		Bank:                bank,
		BankGold:            uint32(max(0, prof.BankGold)),
		Buyback:             buildBuybackViews(prof),
		DailyBonusClaimed:   prof.DailyBonusClaimed,
		InstanceProgress:    prof.BuildInstanceProgressView(w.bundle.Encounters.Encounters),
		Economy:             w.buildEconomyView(p),
		Professions:         prof.BuildProfessionView(),
		Pets:                w.buildPetSystemView(p),
		Achievements:        prof.AchievementSystemView(),
		Events:              prof.EventSystemView(w.now()),
		Ops:                 w.buildOpsSystemView(p),
		Realm:               w.buildRealmSystemView(p),
		Social:              w.buildSocialView(p),
		Ext:                 w.questsStoryExt(p),
	}
}

func buildBuybackViews(prof *progression.Profile) []protocol.BuybackView {
	if prof == nil || len(prof.Buyback) == 0 {
		return nil
	}
	out := make([]protocol.BuybackView, 0, min(len(prof.Buyback), protocol.MaxBuybackItems))
	for _, b := range prof.Buyback {
		if len(out) >= protocol.MaxBuybackItems {
			break
		}
		out = append(out, protocol.BuybackView{
			ItemID: b.ItemID,
			Count:  uint16(max(1, b.Count)),
			Price:  uint16(max(0, b.Price)),
		})
	}
	return out
}

func (p *playerState) damageMultiplier() float64 {
	mult := 1.0
	if p.profile != nil {
		mult = p.profile.StatBonuses().DamageMultiplier()
	}
	if p.sheet != nil {
		if dm := p.sheet.Value("damage_mult"); dm > 0 {
			mult *= dm
		}
		if p.sheet.HasTag("status.buff.feast") {
			mult *= 1.10
		}
	}
	return mult
}
