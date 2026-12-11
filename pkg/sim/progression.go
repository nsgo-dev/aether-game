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
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

const (
	// HubPortalX and HubPortalZ locate the Aether Spire (Wing 0) portal in the hub plaza.
	HubPortalX      float32 = 0
	HubPortalZ      float32 = -9.5
	// FrostPortalX and FrostPortalZ locate the Frostspire Sanctum (Wing 1) portal.
	FrostPortalX    float32 = 6.5
	FrostPortalZ    float32 = -8.2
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
	switch cmd.Kind {
	case protocol.CmdAutoEquip:
		if p.profile == nil {
			return
		}
		upgraded := p.profile.AutoEquipUpgrades()
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := "Gear already optimal"
		if upgraded > 0 {
			notice = fmt.Sprintf("Equipped %d upgrade(s)", upgraded)
		}
		w.markProfileDirty(p.peerID, notice)

	case protocol.CmdEquipBagSlot:
		if p.profile == nil {
			return
		}
		name, err := p.profile.EquipBagSlot(int(cmd.Arg))
		if err != nil {
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Equipped "+name)

	case protocol.CmdUnequipSlot:
		if p.profile == nil {
			return
		}
		name, err := p.profile.UnequipSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "Bag is full")
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Unequipped "+name)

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
				w.markProfileDirty(p.peerID, "Equipped "+name)
			}
			return
		}
		switch st.Item {
		case "health-potion":
			if p.potionCDTicks > 0 {
				w.markProfileDirty(p.peerID, fmt.Sprintf("药水冷却中 (%.1fs)", float64(p.potionCDTicks)/float64(w.tickRate)))
				return
			}
			if p.sheet.Value("health") >= p.maxHealth {
				w.markProfileDirty(p.peerID, "Health is already full")
				return
			}
			if _, used := p.profile.UseConsumableAt(slot); used {
				p.potionCDTicks = w.secToTicks(potionCDSec)
				heal := math.Round(p.maxHealth * 0.45)
				_ = p.sheet.SetBase("health", math.Min(p.maxHealth, p.sheet.Value("health")+heal))
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, "Used Health Potion")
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
				w.markProfileDirty(p.peerID, fmt.Sprintf("药水冷却中 (%.1fs)", float64(p.potionCDTicks)/float64(w.tickRate)))
				return
			}
			if p.sheet.Value("mana") >= p.maxMana {
				w.markProfileDirty(p.peerID, "Mana is already full")
				return
			}
			if _, used := p.profile.UseConsumableAt(slot); used {
				p.potionCDTicks = w.secToTicks(potionCDSec)
				gain := math.Round(p.maxMana * 0.50)
				_ = p.sheet.SetBase("mana", math.Min(p.maxMana, p.sheet.Value("mana")+gain))
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, "Used Mana Potion")
			}
		case "potion-purify":
			if p.potionCDTicks > 0 {
				w.markProfileDirty(p.peerID, fmt.Sprintf("药水冷却中 (%.1fs)", float64(p.potionCDTicks)/float64(w.tickRate)))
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
				notice := "使用星露净化药水（+20% 生命/法力）"
				if removed > 0 {
					notice = fmt.Sprintf("星露净化驱散 %d 个减益并恢复生命法力", removed)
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
				w.markProfileDirty(p.peerID, "使用疾风迅捷卷轴（+25% 移速 · -10% 冷却）")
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
			if !w.allowRoomWideHubReturn(p, "副本中仅队长可使用归途石带全队回城") {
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
				w.markProfileDirty(p.peerID, "圣殿归途石：已传送回晨曦港并恢复全满状态")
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
				w.markProfileDirty(p.peerID, "Activated buff: 狂战合剂 (+18% 伤害, +8% 暴击)")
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
				w.markProfileDirty(p.peerID, "Activated buff: 磐石合剂 (-15% 承伤, +12% 移速)")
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
				w.markProfileDirty(p.peerID, fmt.Sprintf("享用秘制冰川银鱼：恢复 %.0f 生命与 30 体力", heal))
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
				w.markProfileDirty(p.peerID, fmt.Sprintf("享用蜂蜜霜原烤肉：恢复 %.0f 生命并激活战意增益", heal))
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
				w.markProfileDirty(p.peerID, fmt.Sprintf("享用星焰风味烤串：恢复 %.0f 生命，暴击 +6%% · 移速 +10%%", heal))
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
				w.markProfileDirty(p.peerID, "饮用星穹奥能合剂（回蓝 +5/s · 冷却 -10% · 元素反应 +15%）")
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
				w.markProfileDirty(p.peerID, "涂抹星铁磨刀石（武器伤害 +12% · 暴击 +6%）")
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
				w.markProfileDirty(p.peerID, "启动疾风喷射推进器（12秒移速 +55% · 恢复 50 体力）")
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
				w.markProfileDirty(p.peerID, "Activated buff: 星辉盛宴 (+8/s 回血, +10% 攻疗)")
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
					w.markProfileDirty(p.peerID, "打开角色锻造页选择部位镶嵌宝石")
					return
				}
				w.applyProfileStats(p, false)
				w.persistProfile(p)
				notice := fmt.Sprintf("镶嵌 %s → 槽位 #%d", g.Name, eqSlot+1)
				w.markProfileDirty(p.peerID, notice)
				w.emitEvent(protocol.CombatEvent{
					Kind:       protocol.EventLootDrop,
					SourcePeer: uint32(p.peerID),
					ToX:        p.x,
					ToZ:        p.z,
					Label:      notice,
				})
				return
			}
			w.markProfileDirty(p.peerID, "Open Forge tab to craft")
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
			w.markProfileDirty(p.peerID, "Outfit follows equipped armor")
			return
		}
		outfitIdx := cmd.Arg % 12
		if p.profile.UnlockedOutfits&(1<<outfitIdx) == 0 {
			w.markProfileDirty(p.peerID, "Unlock this outfit in Shop or Wardrobe first")
			return
		}
		p.appearance.OutfitColor = outfitIdx
		p.appearance.CosmeticFlags |= protocol.CosmeticOutfitTransmog
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Changed outfit")

	case protocol.CmdSetHairColor:
		if p.profile == nil {
			return
		}
		p.appearance.HairColor = cmd.Arg % 8
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Updated hair color")

	case protocol.CmdSetEyeColor:
		if p.profile == nil {
			return
		}
		p.appearance.EyeColor = cmd.Arg % 8
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Updated eye color")

	case protocol.CmdToggleCosmetic:
		if p.profile == nil {
			return
		}
		bit := uint8(1 << (cmd.Arg % 3))
		p.appearance.CosmeticFlags ^= bit
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Updated cosmetic visibility")

	case protocol.CmdSetWeaponSkin:
		if p.profile == nil {
			return
		}
		p.appearance.WeaponSkin = cmd.Arg % 10
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Updated weapon transmog")

	case protocol.CmdUnlockOutfit:
		if p.profile == nil {
			return
		}
		outfitIdx := cmd.Arg % 12
		cost, err := p.profile.UnlockOutfit(outfitIdx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		p.appearance.OutfitColor = outfitIdx
		p.appearance.CosmeticFlags |= protocol.CosmeticOutfitTransmog
		p.appearance = p.appearance.Normalize()
		p.profile.Appearance = p.appearance
		w.persistProfile(p)
		if cost > 0 {
			w.markProfileDirty(p.peerID, fmt.Sprintf("消耗 %d 星辉结晶解锁并穿戴新外观", cost))
		} else {
			w.markProfileDirty(p.peerID, "已穿戴外观")
		}

	case protocol.CmdSortBag:
		if p.profile == nil {
			return
		}
		p.profile.SortBag()
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Sorted bag")

	case protocol.CmdSalvageJunk:
		if p.profile == nil {
			return
		}
		n, gold, shards := p.profile.SalvageJunk()
		if n == 0 {
			w.markProfileDirty(p.peerID, "No junk gear to salvage")
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("Salvaged %d gear (+%dg, +%d shards)", n, gold, shards))

	case protocol.CmdSalvageBagSlot:
		if p.profile == nil {
			return
		}
		name, gold, shards, err := p.profile.SalvageBagSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "Only equippable gear can be salvaged")
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("Salvaged %s (+%dg, +%d shards)", name, gold, shards))

	case protocol.CmdEnterDungeon:
		if !w.isRoomLeader(p) {
			w.markProfileDirty(p.peerID, "仅队长可开启副本")
			return
		}
		w.enterDungeon(cmd.Arg)

	case protocol.CmdReturnHub:
		if w.zone == protocol.ZoneDungeon {
			if !w.isRoomLeader(p) {
				w.markProfileDirty(p.peerID, "仅队长可将队伍传回主城")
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
			w.markProfileDirty(p.peerID, "Need 10+ Aether Shards to forge")
			return
		}
		w.persistProfile(p)
		notice := "Forged " + name
		w.markProfileDirty(p.peerID, notice)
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
			w.markProfileDirty(p.peerID, "Need more Gold or Aether Shards to enhance")
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := fmt.Sprintf("Enhanced slot +%d", lvl)
		w.markProfileDirty(p.peerID, notice)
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
			w.markProfileDirty(p.peerID, "金币或星辉碎片不足，无法附魔")
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := fmt.Sprintf("附魔成功：%s（%s）", e.Name, e.Desc)
		w.markProfileDirty(p.peerID, notice)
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
			w.markProfileDirty(p.peerID, "缺少宝石或金币/碎片，无法镶嵌")
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := fmt.Sprintf("镶嵌成功：%s（%s）", g.Name, g.Desc)
		w.markProfileDirty(p.peerID, notice)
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
			w.markProfileDirty(p.peerID, "该部位未镶嵌宝石或背包已满")
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := fmt.Sprintf("已拆解 %s 放回背包", g.Name)
		w.markProfileDirty(p.peerID, notice)

	case protocol.CmdDepositBagSlot:
		if p.profile == nil {
			return
		}
		name, moved, err := p.profile.DepositBagSlotToBank(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "仓库已满或槽位为空")
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("存入仓库：%s ×%d", name, moved))

	case protocol.CmdWithdrawBankSlot:
		if p.profile == nil {
			return
		}
		name, moved, err := p.profile.WithdrawBankSlotToBag(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "背包已满或仓库槽位为空")
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("取出仓库：%s ×%d", name, moved))

	case protocol.CmdSplitBagSlot:
		if p.profile == nil {
			return
		}
		_, splitCnt, err := p.profile.SplitBagSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "数量不足或背包无空位，无法拆分")
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("已拆分堆叠 ×%d", splitCnt))

	case protocol.CmdSplitBankSlot:
		if p.profile == nil {
			return
		}
		_, splitCnt, err := p.profile.SplitBankSlot(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "数量不足或仓库无空位，无法拆分")
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("已拆分仓库堆叠 ×%d", splitCnt))

	case protocol.CmdBankAction:
		if p.profile == nil {
			return
		}
		switch {
		case cmd.Arg == protocol.BankActSort:
			p.profile.SortBank()
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "已整理仓库")
		case cmd.Arg == protocol.BankActDepositMaterials:
			stacks, items := p.profile.DepositAllMaterialsToBank()
			if stacks == 0 {
				w.markProfileDirty(p.peerID, "背包中没有可存入的材料或宝石")
				return
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, fmt.Sprintf("一键存入 %d 组材料/宝石（共 %d 件）", stacks, items))
		case cmd.Arg == protocol.BankActDepositGold100:
			moved, err := p.profile.DepositGoldToBank(100)
			if err != nil {
				w.markProfileDirty(p.peerID, "随身金币不足")
				return
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, fmt.Sprintf("已存入仓库金库 %d G", moved))
		case cmd.Arg == protocol.BankActWithdrawGold100:
			moved, err := p.profile.WithdrawGoldFromBank(100)
			if err != nil {
				w.markProfileDirty(p.peerID, "仓库金库余额不足")
				return
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, fmt.Sprintf("已从仓库取出 %d G", moved))
		case cmd.Arg >= protocol.BankActDiscardBagBase && cmd.Arg < protocol.BankActDiscardBagBase+progression.BagSize:
			slot := int(cmd.Arg - protocol.BankActDiscardBagBase)
			name, cnt, err := p.profile.DiscardBagSlot(slot)
			if err != nil {
				return
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, fmt.Sprintf("已丢弃 %s ×%d", name, cnt))
		}

	case protocol.CmdPickupLoot:
		w.pickupLootDrops(p, cmd.Arg)

	case protocol.CmdMovementAction:
		w.handleMovementAction(p, cmd.Arg)

	case protocol.CmdShopAction:
		w.handleShopAction(p, cmd.Arg)

	case protocol.CmdTrainerAction:
		w.handleTrainerAction(p, cmd.Arg)

	case protocol.CmdInvestTalent:
		if p.profile == nil {
			return
		}
		if cmd.Arg == 255 {
			p.profile.ResetTalents()
			w.applyProfileStats(p, false)
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "Talents reset")
			return
		}
		name, err := p.profile.InvestTalent(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "No available talent points")
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, "Learned "+name)

	case protocol.CmdBuyItem:
		if p.profile == nil {
			return
		}
		name, err := p.profile.BuyShopIndex(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "Not enough Gold")
			return
		}
		w.persistProfile(p)
		notice := "Purchased " + name
		w.markProfileDirty(p.peerID, notice)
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
			return
		}
		opened, err := p.profile.OpenChest(idx)
		if err != nil {
			return
		}
		w.applyProfileStats(p, false)
		w.persistProfile(p)
		notice := fmt.Sprintf("Chest: +%dG +%d Shards", opened.Gold, opened.Shards)
		w.markProfileDirty(p.peerID, notice)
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
			w.markProfileDirty(p.peerID, "Waypoint not yet unlocked")
			return
		}
		if !w.allowRoomWideHubReturn(p, "副本中仅队长可全队传送回主城") {
			return
		}
		w.teleportPlayer(p, wp.X, wp.Z, wp.Name)

	case protocol.CmdSetDifficulty:
		if !w.isRoomLeader(p) {
			w.markProfileDirty(p.peerID, "仅队长可切换副本难度")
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
			// Switching difficulty inside an instance restarts it as a new run: it must pass the same keystone and lockout rules as entering, and abandons an unfinished keystone run.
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
			if w.difficulty == data.DiffMythicPlus && p.profile != nil {
				w.keystoneLevel = p.profile.ActiveKeystoneLevel()
			}
			w.affixMask = data.ActiveAffixesForRun(w.difficulty, w.keystoneLevel)
		}
		diffLabel := data.DifficultyByID(w.difficulty).Label
		w.markProfileDirty(p.peerID, "Difficulty: "+diffLabel)

	case protocol.CmdUpgradeSkill:
		if p.profile == nil {
			return
		}
		label, rank, err := p.profile.UpgradeSkill(int(cmd.Arg))
		if err != nil {
			w.markProfileDirty(p.peerID, "Need more Gold or Aether Shards to upgrade skill")
			return
		}
		w.persistProfile(p)
		notice := fmt.Sprintf("Upgraded %s to Lv.%d", label, rank)
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        p.x,
			ToZ:        p.z,
			Label:      notice,
		})

	case protocol.CmdGuildAction:
		if p.profile == nil {
			return
		}
		var notice string
		switch {
		case cmd.Arg <= protocol.GuildActJoinPreset2:
			name, err := p.profile.JoinGuildPreset(int(cmd.Arg))
			if err != nil {
				return
			}
			w.applyProfileStats(p, false)
			notice = "Joined guild " + name
		case cmd.Arg == protocol.GuildActCheckIn:
			leveled, err := p.profile.GuildCheckIn()
			if err != nil {
				w.markProfileDirty(p.peerID, "Already checked in today")
				return
			}
			notice = "Guild check-in: +60 Contrib +50 Funds +20G"
			if leveled {
				notice = fmt.Sprintf("Guild leveled up to Lv.%d!", p.profile.Guild.Level)
			}
		case cmd.Arg == protocol.GuildActDonateGold:
			leveled, err := p.profile.GuildDonateGold()
			if err != nil {
				w.markProfileDirty(p.peerID, "Need 50 Gold to donate to guild")
				return
			}
			notice = "Donated 50G: +100 Contrib +90 Funds"
			if leveled {
				notice = fmt.Sprintf("Guild leveled up to Lv.%d!", p.profile.Guild.Level)
			}
		case cmd.Arg == protocol.GuildActLeave:
			if err := p.profile.LeaveGuild(); err != nil {
				return
			}
			w.applyProfileStats(p, false)
			notice = "Left guild"
		case cmd.Arg >= protocol.GuildActUpgradePerk0 && cmd.Arg < protocol.GuildActUpgradePerk0+4:
			perkIdx := int(cmd.Arg - protocol.GuildActUpgradePerk0)
			name, lv, err := p.profile.GuildUpgradePerk(perkIdx)
			if err != nil {
				w.markProfileDirty(p.peerID, "Need more Guild Funds to upgrade tech")
				return
			}
			w.applyProfileStats(p, false)
			notice = fmt.Sprintf("Upgraded %s to Lv.%d", name, lv)
		case cmd.Arg >= protocol.GuildActBuyShop0 && cmd.Arg < protocol.GuildActBuyShop0+uint8(len(progression.GuildShopItems)):
			shopIdx := int(cmd.Arg - protocol.GuildActBuyShop0)
			name, qty, err := p.profile.GuildBuyShopItem(shopIdx)
			if err != nil {
				w.markProfileDirty(p.peerID, "Insufficient Guild Contrib or Level")
				return
			}
			if qty > 1 {
				notice = fmt.Sprintf("Guild Shop: %s x%d", name, qty)
			} else {
				notice = "Guild Shop: " + name
			}
		default:
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, notice)

	case protocol.CmdFriendAction:
		if p.profile == nil {
			return
		}
		var notice string
		switch {
		case cmd.Arg < 24:
			name, err := p.profile.SendFriendGift(int(cmd.Arg))
			if err != nil {
				w.markProfileDirty(p.peerID, "Already gifted today")
				return
			}
			w.applyProfileStats(p, false)
			notice = fmt.Sprintf("Gifted %s (+25 Affinity +15G +1 Shard)", name)
		case cmd.Arg >= protocol.FriendActClaimGiftBase && cmd.Arg < protocol.FriendActClaimGiftBase+24:
			idx := int(cmd.Arg - protocol.FriendActClaimGiftBase)
			name, gold, _, _, err := p.profile.ClaimFriendGift(idx)
			if err != nil {
				return
			}
			w.applyProfileStats(p, false)
			notice = fmt.Sprintf("Claimed gift from %s (+%dG +20 Affinity)", name, gold)
		case cmd.Arg >= protocol.FriendActRemoveBase && cmd.Arg < protocol.FriendActRemoveBase+24:
			idx := int(cmd.Arg - protocol.FriendActRemoveBase)
			name, err := p.profile.RemoveFriend(idx)
			if err != nil {
				return
			}
			w.applyProfileStats(p, false)
			notice = "Removed friend " + name
		case cmd.Arg >= protocol.FriendActToggleBlockBase && cmd.Arg < protocol.FriendActToggleBlockBase+24:
			idx := int(cmd.Arg - protocol.FriendActToggleBlockBase)
			name, blocked, err := p.profile.ToggleBlockFriend(idx)
			if err != nil {
				return
			}
			w.applyProfileStats(p, false)
			if blocked {
				notice = "Blocked " + name
			} else {
				notice = "Unblocked " + name
			}
		case cmd.Arg >= protocol.FriendActAcceptReqBase && cmd.Arg < protocol.FriendActAcceptReqBase+8:
			reqIdx := int(cmd.Arg - protocol.FriendActAcceptReqBase)
			rec, err := p.profile.AcceptFriendRequest(reqIdx)
			if err != nil {
				return
			}
			w.applyProfileStats(p, false)
			notice = "Added friend " + rec.Name
		case cmd.Arg >= protocol.FriendActDeclineReqBase && cmd.Arg < protocol.FriendActDeclineReqBase+8:
			reqIdx := int(cmd.Arg - protocol.FriendActDeclineReqBase)
			name, err := p.profile.DeclineFriendRequest(reqIdx)
			if err != nil {
				return
			}
			notice = "Declined request from " + name
		case cmd.Arg == protocol.FriendActGiftAll:
			sent, claimed, totalG, _ := p.profile.FriendGiftAll()
			if sent == 0 && claimed == 0 {
				w.markProfileDirty(p.peerID, "All daily friend gifts already exchanged")
				return
			}
			w.applyProfileStats(p, false)
			notice = fmt.Sprintf("Friend gifts: sent %d, claimed %d (+%dG)", sent, claimed, totalG)
		default:
			return
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, notice)

	case protocol.CmdPartyAction:
		if p.profile == nil {
			return
		}
		var notice string
		switch {
		case cmd.Arg == protocol.PartyActCreate:
			p.profile.CreateParty(w.encounterIdx, w.difficulty)
			w.applyProfileStats(p, false)
			notice = "Created party " + p.profile.Party.Name
		case cmd.Arg >= protocol.PartyActJoinPublic0 && cmd.Arg < protocol.PartyActJoinPublic0+3:
			idx := int(cmd.Arg - protocol.PartyActJoinPublic0)
			title, err := p.profile.JoinPublicParty(idx)
			if err != nil {
				return
			}
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = "Joined party " + title
		case cmd.Arg == protocol.PartyActLeave:
			if err := p.profile.LeaveParty(); err != nil {
				return
			}
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = "Left party"
		case cmd.Arg == protocol.PartyActAutoFill:
			added := p.profile.AutoFillPartyTrinity()
			w.applyProfileStats(p, false)
			w.syncBots()
			if added > 0 {
				notice = fmt.Sprintf("Recruited %d Trinity companion(s)", added)
			} else {
				notice = "Party Trinity already complete"
			}
		case cmd.Arg == protocol.PartyActCycleLoot:
			mode := p.profile.CyclePartyLootMode()
			labels := [3]string{"Free-for-All", "Need Before Greed", "Master Looter"}
			notice = "Loot mode: " + labels[mode%3]
		case cmd.Arg == protocol.PartyActReadyCheck:
			if err := p.profile.TriggerPartyReadyCheck(); err != nil {
				return
			}
			notice = "Ready check complete: all members ready!"
		case cmd.Arg == protocol.PartyActLaunch:
			if !w.requireRoomLeader(p, "仅队长可带队出发进入副本") {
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
				w.markProfileDirty(p.peerID, "Party full or member already joined")
				return
			}
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = "Recruited " + name + " into party"
		case cmd.Arg >= protocol.PartyActKickBase && cmd.Arg < protocol.PartyActKickBase+9:
			idx := int(cmd.Arg - protocol.PartyActKickBase)
			name, err := p.profile.KickPartyMember(idx)
			if err != nil {
				return
			}
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = "Removed " + name + " from party"
		case cmd.Arg >= protocol.PartyActSetWingBase && cmd.Arg < protocol.PartyActSetWingBase+3:
			wing := cmd.Arg - protocol.PartyActSetWingBase
			p.profile.SetPartyTarget(wing, p.profile.Party.TargetDiff)
			notice = "Updated party target wing"
		case cmd.Arg >= protocol.PartyActSetDiffBase && cmd.Arg < protocol.PartyActSetDiffBase+4:
			diff := cmd.Arg - protocol.PartyActSetDiffBase
			p.profile.SetPartyTarget(p.profile.Party.TargetWing, diff)
			notice = "Updated party difficulty"
		case cmd.Arg >= protocol.PartyActJoinXRealm0 && cmd.Arg < protocol.PartyActJoinXRealm0+8:
			idx := int(cmd.Arg - protocol.PartyActJoinXRealm0)
			listing, err := p.profile.JoinCrossRealmListing(idx)
			if err != nil {
				return
			}
			w.applyProfileStats(p, false)
			w.syncBots()
			notice = fmt.Sprintf("已加入跨服队伍「%s」（%s）", listing.Title, listing.Realm)
		case cmd.Arg == protocol.PartyActToggleXList:
			listed := p.profile.ToggleCrossRealmListing()
			w.applyProfileStats(p, false)
			if listed {
				notice = "已发布至跨服招募大厅 · 全服玩家可申请加入"
			} else {
				notice = "已从跨服招募大厅下架队伍"
			}
		case cmd.Arg == protocol.PartyActXRealmFill:
			entropy := w.tick ^ (uint64(p.peerID) * 0x9e3779b97f4a7c15)
			added := p.profile.CrossRealmAutoFill(entropy)
			w.applyProfileStats(p, false)
			w.syncBots()
			if added > 0 {
				notice = fmt.Sprintf("跨服自动补员：已匹配 %d 名跨服冒险者入队", added)
			} else {
				notice = "当前队伍人数已满"
			}
		case cmd.Arg == protocol.PartyActToggleRaid:
			isRaid := p.profile.TogglePartyRaidMode()
			w.applyProfileStats(p, false)
			w.syncBots()
			if isRaid {
				notice = "已转为 10 人团队模式（2坦/2奶/6攻）"
			} else {
				notice = "已转为 5 人地下城小队模式"
			}
		case cmd.Arg >= protocol.PartyActSetTarget0 && cmd.Arg < protocol.PartyActSetTarget0+data.TotalEncounterCount:
			wing := cmd.Arg - protocol.PartyActSetTarget0
			p.profile.SetPartyTarget(wing, p.profile.Party.TargetDiff)
			notice = "已更新队伍目标副本"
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
		w.handleQuestAction(p, cmd.Arg)

	case protocol.CmdInstanceAction:
		w.handleInstanceAction(p, cmd.Arg)

	case protocol.CmdEconomyAction:
		w.handleEconomyAction(p, cmd.Arg)

	case protocol.CmdTradeAction:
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
	if len(text) > protocol.MaxChatLen {
		text = text[:protocol.MaxChatLen]
	}
	p.lastActiveTick = w.tick

	lower := strings.ToLower(text)
	if lower == "/leader" || strings.HasPrefix(lower, "/leader ") {
		return w.handleLeaderChat(p, text), true
	}
	if lower == "/ready" {
		return protocol.ChatMessage{
			Sender: "System",
			Text:   fmt.Sprintf("%s is ready for combat!", p.name),
			System: true,
		}, true
	}
	if lower == "/help" {
		return protocol.ChatMessage{
			Sender: "System",
			Text:   "Commands: /p, /world, /w <name>, /roll [max], /ready, /leader [name], /report <name> <why>, /redeem <code>, /gm <cmd>, /help",
			System: true,
		}, true
	}
	if outMsg, handled := w.handleOpsChatCommand(p, text, lower); handled {
		return outMsg, true
	}
	if outMsg, handled := w.handleRealmChatCommand(p, text, lower); handled {
		return outMsg, true
	}
	if reason, muted := w.ensureOpsHub().IsMuted(p.name); muted {
		return protocol.ChatMessage{
			Sender: "System",
			Text:   fmt.Sprintf("您当前处于禁言状态（%s），无法发送消息", reason),
			System: true,
		}, true
	}
	if outMsg, handled := w.routeChannelChat(p, msg, text, lower); handled {
		return outMsg, true
	}
	if strings.HasPrefix(lower, "/guild ") {
		if p.profile == nil {
			return protocol.ChatMessage{}, false
		}
		rest := strings.TrimSpace(text[len("/guild "):])
		lowerRest := strings.ToLower(rest)
		if strings.HasPrefix(lowerRest, "create ") {
			args := strings.Fields(strings.TrimSpace(rest[len("create "):]))
			if len(args) == 0 {
				return protocol.ChatMessage{Sender: "System", Text: "Usage: /guild create <name> [tag]", System: true}, true
			}
			gName := args[0]
			gTag := ""
			if len(args) >= 2 {
				gTag = args[1]
			}
			created, err := p.profile.CreateGuild(gName, gTag)
			if err != nil {
				return protocol.ChatMessage{Sender: "System", Text: "创建公会失败：需要 100 金币且公会名不能为空", System: true}, true
			}
			w.applyProfileStats(p, false)
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "Created guild "+created)
			return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("%s 创建了公会「%s」[%s]！", p.name, created, p.profile.Guild.Tag), System: true}, true
		}
		if strings.HasPrefix(lowerRest, "notice ") {
			noticeText := strings.TrimSpace(rest[len("notice "):])
			if err := p.profile.GuildSetNotice(noticeText); err != nil {
				return protocol.ChatMessage{Sender: "System", Text: "修改公告失败：请先加入公会并输入有效公告", System: true}, true
			}
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "Updated guild notice")
			return protocol.ChatMessage{Sender: "System", Text: "公会公告已更新", System: true}, true
		}
	}
	if strings.HasPrefix(lower, "/friend ") {
		if p.profile == nil {
			return protocol.ChatMessage{}, false
		}
		rest := strings.TrimSpace(text[len("/friend "):])
		lowerRest := strings.ToLower(rest)
		if strings.HasPrefix(lowerRest, "add ") {
			target := strings.TrimSpace(rest[len("add "):])
			rec, err := p.profile.AddFriend(target)
			if err != nil {
				return protocol.ChatMessage{Sender: "System", Text: "添加好友失败：" + err.Error(), System: true}, true
			}
			w.applyProfileStats(p, false)
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, "Added friend "+rec.Name)
			return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("已添加好友「%s」（羁绊 Lv.1，对方寄来了一份见面礼！）", rec.Name), System: true}, true
		}
	}
	if strings.HasPrefix(lower, "/trade ") {
		if p.profile == nil {
			return protocol.ChatMessage{}, false
		}
		target := strings.TrimSpace(text[len("/trade "):])
		if target == "" {
			return protocol.ChatMessage{Sender: "System", Text: "用法：/trade <玩家名>", System: true}, true
		}
		for i, tr := range CrossRealmTraders {
			if strings.EqualFold(tr.Name, target) || strings.HasPrefix(target, tr.Name+"-") {
				w.handleTradeAction(p, protocol.TradeActOpenPartnerBase+uint8(i))
				return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("已向 %s-%s 发起面对面交易，按 Y 切至「玩家交易」查看", tr.Name, tr.Realm), System: true}, true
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
				w.handleTradeAction(p, protocol.TradeActOpenPartnerBase+uint8(len(CrossRealmTraders)+otherIdx))
				return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("已向在线玩家 %s 发起面对面交易", other.name), System: true}, true
			}
			otherIdx++
		}
		return protocol.ChatMessage{Sender: "System", Text: "未找到交易对象：" + target, System: true}, true
	}
	if strings.HasPrefix(lower, "/mail ") {
		if p.profile == nil {
			return protocol.ChatMessage{}, false
		}
		args := strings.Fields(strings.TrimSpace(text[len("/mail "):]))
		if len(args) < 2 {
			return protocol.ChatMessage{Sender: "System", Text: "用法：/mail <收件人> <金币> [背包格] [付费取件金]", System: true}, true
		}
		recipient := args[0]
		gold, err := strconv.Atoi(args[1])
		if err != nil || gold < 0 {
			return protocol.ChatMessage{Sender: "System", Text: "邮寄金币数量无效", System: true}, true
		}
		bagSlot := -1
		codGold := 0
		if len(args) >= 3 {
			if s, err := strconv.Atoi(args[2]); err == nil {
				bagSlot = s
			}
		}
		if len(args) >= 4 {
			if c, err := strconv.Atoi(args[3]); err == nil && c > 0 {
				codGold = c
			}
		}
		sent, err := p.profile.SendMail(recipient, gold, bagSlot, codGold)
		if err != nil {
			return protocol.ChatMessage{Sender: "System", Text: "寄信失败：" + err.Error(), System: true}, true
		}
		// Deliver to the live, queued, or offline recipient; on any failure (unknown character, full mailbox, storage error) undo the postage, gold, and item deduction.
		if err := w.deliverMail(recipient, sent, true); err != nil {
			p.profile.RefundSentMail(sent)
			w.persistProfileSoon(p)
			w.markProfileDirty(p.peerID, "寄信失败："+err.Error())
			return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("寄信失败：%v（邮资与附件已退回）", err), System: true}, true
		}
		w.persistProfileSoon(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("已向 %s 寄出邮件（邮资 %d 金）", recipient, progression.MailPostageGold))
		return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("邮件已寄出至「%s」（金币 %d · 邮资 %d 金）", recipient, gold, progression.MailPostageGold), System: true}, true
	}
	if strings.HasPrefix(lower, "/invite ") {
		if p.profile == nil {
			return protocol.ChatMessage{}, false
		}
		target := strings.TrimSpace(text[len("/invite "):])
		name, realm, err := p.profile.InviteCrossRealmPlayer(target)
		if err != nil {
			return protocol.ChatMessage{Sender: "System", Text: "跨服邀请失败：队伍已满或对方已在队中", System: true}, true
		}
		w.applyProfileStats(p, false)
		w.syncBots()
		w.persistProfile(p)
		capSize := 5
		if p.profile.Party.IsRaid {
			capSize = 10
		}
		w.markProfileDirty(p.peerID, fmt.Sprintf("跨服邀请 %s-%s 入队", name, realm))
		return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("跨服玩家「%s-%s」已加入队伍！（当前 %d/%d 人）", name, realm, len(p.profile.Party.Members)+1, capSize), System: true}, true
	}
	if strings.HasPrefix(lower, "/party ") {
		if p.profile == nil {
			return protocol.ChatMessage{}, false
		}
		rest := strings.TrimSpace(text[len("/party "):])
		lowerRest := strings.ToLower(rest)
		if strings.HasPrefix(lowerRest, "invite ") {
			target := strings.TrimSpace(rest[len("invite "):])
			if strings.Contains(target, "-") {
				name, realm, err := p.profile.InviteCrossRealmPlayer(target)
				if err != nil {
					return protocol.ChatMessage{Sender: "System", Text: "跨服邀请失败：队伍已满或对方已在队中", System: true}, true
				}
				w.applyProfileStats(p, false)
				w.syncBots()
				w.persistProfile(p)
				capSize := 5
				if p.profile.Party.IsRaid {
					capSize = 10
				}
				w.markProfileDirty(p.peerID, fmt.Sprintf("跨服邀请 %s-%s 入队", name, realm))
				return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("跨服玩家「%s-%s」已加入队伍！（当前 %d/%d 人）", name, realm, len(p.profile.Party.Members)+1, capSize), System: true}, true
			}
			name, err := p.profile.InviteFriendToParty(target)
			if err != nil {
				return protocol.ChatMessage{Sender: "System", Text: "邀请入队失败：队伍已满或对方已在队中", System: true}, true
			}
			w.applyProfileStats(p, false)
			w.syncBots()
			w.persistProfile(p)
			capSize := 5
			if p.profile.Party.IsRaid {
				capSize = 10
			}
			w.markProfileDirty(p.peerID, "Invited "+name+" to party")
			return protocol.ChatMessage{Sender: "System", Text: fmt.Sprintf("「%s」已加入你的冒险小队！（当前 %d/%d 人）", name, len(p.profile.Party.Members)+1, capSize), System: true}, true
		}
	}
	if strings.HasPrefix(text, "@") && p.profile != nil {
		if sp := strings.IndexByte(text, ' '); sp > 1 {
			target := strings.TrimSpace(text[1:sp])
			body := strings.TrimSpace(text[sp+1:])
			if target != "" && body != "" && p.profile.BoostFriendAffinityByName(target, 5) {
				w.applyProfileStats(p, false)
				w.persistProfile(p)
				w.markProfileDirty(p.peerID, fmt.Sprintf("Whispered %s (+5 Affinity)", target))
				return protocol.ChatMessage{
					Sender: target,
					Text:   fmt.Sprintf("收到你的消息啦「%s」~ 随时喊我一起下秘境！（亲密度 +5）", body),
					System: false,
				}, true
			}
		}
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
		return protocol.ChatMessage{
			Sender: "System",
			Text:   fmt.Sprintf("%s rolls %d (1-%d)", p.name, roll, maxVal),
			System: true,
		}, true
	}

	return protocol.ChatMessage{
		Sender: p.name,
		Text:   text,
		System: false,
	}, true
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
		notice := "Entered " + enc.Name
		if r := w.rewards.run; r.active {
			notice = fmt.Sprintf("史诗钥石 +%d %s：限时 %d 秒", r.level, enc.Name, int(r.limitSec))
		}
		if len(res.CompletedQuests) > 0 {
			notice = "Quest complete: " + res.CompletedQuests[0]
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
		p.caster.Reset()
		p.hasActiveCD = false
		p.threat = 0
		p.lastClear = nil
		p.x, p.z = spawnPosForIndex(idx)
		p.yaw = math.Pi
		p.respawnTicks = 0
		w.applyProfileStats(p, true)
		if !p.isBot {
			w.markProfileDirty(p.peerID, "Returned to Sanctuary Hub")
		}
	}
}

// loadProfile builds name's profile from its saved snapshot in store (a fresh profile when there is none). It touches no World state, so it may run on any goroutine.
func loadProfile(bundle *data.Bundle, store progression.Store, name string, classIdx uint8) (*progression.Profile, error) {
	prof, err := progression.NewProfile(bundle, name, classIdx)
	if err != nil {
		return nil, fmt.Errorf("sim: new profile %q: %w", name, err)
	}
	if store == nil {
		return prof, nil
	}
	snap, ok, err := store.Load(name)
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
	bundle, store := w.bundle, w.store
	return func() *ProfileLoad {
		prof, err := loadProfile(bundle, store, name, classIdx)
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
	if _, exists := w.players[peer]; exists {
		// addParticipant would only refresh the existing entry and discard this profile; keep the ownership the existing entry already holds.
		return w.AddPlayerWithAppearance(peer, load.name, load.classIdx, gender, ap)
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
		var err error
		prof, err = loadProfile(w.bundle, w.store, p.name, p.classIdx)
		if err != nil {
			w.abandonMailPresence(p.name)
			return err
		}
	}
	// The saved class is authoritative for an existing character: the Join request's class only applies to a brand-new save (loadProfile keeps the restored class). Class changes go through the class trainer (SwitchClass).
	if n := uint8(len(w.bundle.Classes.Classes)); n > 0 {
		prof.Class %= n
	}
	p.classIdx = prof.Class
	p.classDef = w.bundle.ClassByIndex(p.classIdx)
	prof.Gender = p.gender
	prof.Appearance = p.appearance
	p.profile = prof
	notice := ""
	if n := len(prof.RestoreChanges); n > 0 {
		notice = fmt.Sprintf("存档中有 %d 件已下架或改名的物品已自动迁移", n)
	}
	if w.zone == protocol.ZoneDungeon {
		res := prof.OnEnterDungeon()
		if len(res.CompletedQuests) > 0 {
			notice = "Quest complete: " + res.CompletedQuests[0]
		}
	}
	w.applyProfileStats(p, true)
	w.markProfileDirty(p.peerID, notice)
	w.persistProfile(p)
	return nil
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
			w.markProfileNotice(p.peerID, "警告：存档写入失败，将自动重试；请联系管理员检查存储服务")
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

func (w *World) awardVictoryRewards() {
	enc := w.currentEncounter()
	clearSec := float32(w.encounterTicks) / float32(max(1, w.tickRate))
	if clearSec < 1 {
		clearSec = 1
	}
	// A 5-player Mythic+ kill only pays out as the completion of a live keystone run; re-killing the boss after the run finished (Retry) or without a run pays the locked token.
	mplusDungeon := w.difficulty == data.DiffMythicPlus && !enc.IsRaid
	keyOut := w.settleKeystoneRun()
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p.isBot || p.profile == nil {
			continue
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
			notice := fmt.Sprintf("本周已获得该首领奖励：仅获得 %d 枚以太碎片", progression.LockedBossTokenShards)
			if mplusDungeon && !keyOut.valid {
				notice = fmt.Sprintf("没有进行中的钥石挑战：仅获得 %d 枚以太碎片", progression.LockedBossTokenShards)
			}
			if keyNotice != "" {
				notice = keyNotice + " · " + notice
			}
			w.markProfileDirty(p.peerID, notice)
			continue
		}
		res, err := p.profile.OnBossDefeatedWithDifficulty(enc.BossID, enc.LootTable, w.difficulty)
		if err != nil {
			continue
		}
		var timedKey uint8
		if mplusDungeon && keyOut.timed {
			timedKey = keyOut.level
		}
		isNewBest, _ := p.profile.RecordInstanceClear(enc, w.difficulty, timedKey, clearSec)
		if !enc.IsRaid && (w.difficulty == data.DiffMythic || w.difficulty == data.DiffMythicPlus) && !p.profile.HasKeystone() {
			p.profile.GrantKeystone(progression.MinKeystoneLevel, w.rollKeystoneWing())
			got := fmt.Sprintf("获得史诗钥石 +%d %s", progression.MinKeystoneLevel, w.bundle.EncounterByIndex(p.profile.Instance.KeystoneWing).Name)
			if keyNotice != "" {
				keyNotice += " · " + got
			} else {
				keyNotice = got
			}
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
					diffG := extraG - rg
					p.profile.Gold += diffG
					rg = extraG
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
		}
		notice := "Loot: " + strings.Join(parts, ", ")
		if len(res.CompletedQuests) > 0 {
			notice = "Quest done + " + notice
		}
		if keyNotice != "" {
			notice = keyNotice + " · " + notice
		}
		w.markProfileDirty(p.peerID, notice)
		w.emitEvent(protocol.CombatEvent{
			Kind:       protocol.EventLootDrop,
			SourcePeer: uint32(p.peerID),
			ToX:        w.boss.x,
			ToZ:        w.boss.z,
			Value:      int32(res.XPGained),
			Label:      notice,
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

// DrainProfileUpdates returns and clears all pending ProfileUpdate payloads for
// human players whose progression changed since the last drain.
func (w *World) DrainProfileUpdates() map[netplay.PeerID]protocol.ProfileUpdate {
	w.reportLostGrants()
	if len(w.dirtyProfiles) == 0 {
		return nil
	}
	out := make(map[netplay.PeerID]protocol.ProfileUpdate, len(w.dirtyProfiles))
	for peer, notice := range w.dirtyProfiles {
		p, ok := w.players[peer]
		if !ok || p.profile == nil {
			continue
		}
		out[peer] = w.buildProfileUpdate(p, notice)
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
		w.markProfileDirty(p.peerID, fmt.Sprintf("警告：行囊、仓库与邮箱均已满，%d 份奖励无法投递（%s）；请立即清理邮箱", len(lost), lost[0]))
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
		friendViews[i] = protocol.FriendView{
			Name:        f.Name,
			Class:       f.Class,
			Level:       f.Level,
			Zone:        f.Zone,
			Online:      f.Online,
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
			LootMode:         prof.Party.LootMode,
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
		OculiMask:           prof.OculiMask(),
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
		Events:              prof.EventSystemView(time.Now()),
		Ops:                 w.buildOpsSystemView(p),
		Realm:               w.buildRealmSystemView(p),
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
