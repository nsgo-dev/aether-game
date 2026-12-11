// Package protocol defines the binary wire messages shared by the authoritative
// game server, simulation, and cross-platform client.
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// Message type tags occupying byte 0 of every packet payload.
const (
	MsgJoin     byte = 1
	MsgWelcome  byte = 2
	MsgInput    byte = 3
	MsgSnapshot byte = 4
	MsgCommand  byte = 5
	MsgProfile  byte = 6
	MsgChat     byte = 7
	MsgRoomList byte = 8
)

// Wire limits protecting encoders and decoders against malformed inputs.
const (
	MaxRoomLen       = 48
	MaxNameLen       = 32
	MaxCastNameLen   = 32
	MaxEventLabelLen = 36
	MaxItemIDLen     = 32
	MaxQuestTextLen  = 128
	MaxNoticeLen     = 96
	MaxChatLen       = 128
	MaxBagItems      = 48
	MaxBankItems     = 48
	MaxLootDrops     = 24
	MaxNPCs          = 16
	MaxBuybackItems  = 8
	EquipSlots       = 18
	MaxQuests        = 24
	MaxPlayers       = 32
	MaxAdds          = 48
	MaxEvents        = 16
	MaxRoomsList     = 32
	AbilitySlots     = 6
)

// Zone identifiers shared between server simulation and client renderer.
const (
	ZoneHub     uint8 = 0
	ZoneDungeon uint8 = 1
)

// Reliable low-frequency client commands carried in MsgCommand.
const (
	CmdAutoEquip        uint8 = 1
	CmdEquipBagSlot     uint8 = 2
	CmdEnterDungeon     uint8 = 3
	CmdReturnHub        uint8 = 4
	CmdCraft            uint8 = 5  // Arg = recipe index, or 255 for first craftable
	CmdEnhanceSlot      uint8 = 6  // Arg = equip slot 0..17
	CmdInvestTalent     uint8 = 7  // Arg = talent index 0..5, or 255 to reset
	CmdBuyItem          uint8 = 8  // Arg = shop item index
	CmdOpenChest        uint8 = 9  // Arg = overworld chest index
	CmdTeleportWaypoint uint8 = 10 // Arg = overworld waypoint index
	CmdSetDifficulty    uint8 = 11 // Arg = 0 Normal, 1 Heroic, 2 Mythic
	CmdUpgradeSkill     uint8 = 12 // Arg = class skill slot index 0..5
	CmdUnequipSlot     uint8 = 13 // Arg = equip slot 0..17
	CmdUseBagSlot      uint8 = 14 // Arg = bag slot 0..47
	CmdSetOutfit       uint8 = 15 // Arg = outfit set index 0..7, or OutfitFollowGear (255) to follow equipped armor
	CmdSetHairColor    uint8 = 16 // Arg = hair color index 0..7
	CmdSetEyeColor     uint8 = 17 // Arg = eye color index 0..7
	CmdToggleCosmetic  uint8 = 18 // Arg = bit index 0 (hide helm), 1 (hide cloak), 2 (hide shoulders)
	CmdSetWeaponSkin   uint8 = 19 // Arg = 0 (follow equipped weapon) or 1..6 transmog weapon
	CmdUnlockOutfit    uint8 = 20 // Arg = outfit set index 0..7
	CmdSortBag         uint8 = 21 // sort & compact bag slots by category, rarity, and score
	CmdSalvageJunk     uint8 = 22 // salvage inferior/duplicate gear in bag into Gold + Aether Shards
	CmdSalvageBagSlot  uint8 = 23 // Arg = bag slot 0..47, salvage one gear item into Gold + Aether Shards
	CmdGuildAction     uint8 = 24 // Arg = GuildAct* sub-action (join/check-in/donate/leave/perk/shop)
	CmdFriendAction    uint8 = 25 // Arg = FriendAct* sub-action (gift/claim/remove/block/accept/decline/gift-all)
	CmdPartyAction     uint8 = 26 // Arg = PartyAct* sub-action (create/join/leave/autofill/loot/ready/launch/recruit/kick/target)
	CmdQueueAction     uint8 = 27 // Arg = packed join (0..83) or QueueActCancel/Accept/Decline
	CmdCancelBuff      uint8 = 28 // Arg = Buff* kind to cancel a timed beneficial player buff
	CmdMountAction     uint8 = 29 // Arg = MountAct* sub-action (toggle/dismount/select/unlock/summon)
	CmdEnchantSlot      uint8 = 30 // Arg = PackSlotArg(slotIdx 0..17, enchantID 1..8)
	CmdSocketGem        uint8 = 31 // Arg = PackSlotArg(slotIdx 0..17, gemID 1..6)
	CmdUnsocketGem      uint8 = 32 // Arg = equip slot 0..17
	CmdDepositBagSlot   uint8 = 33 // Arg = bag slot 0..47 -> transfer stack to Warehouse
	CmdWithdrawBankSlot uint8 = 34 // Arg = bank slot 0..47 -> transfer stack to Bag
	CmdSplitBagSlot     uint8 = 35 // Arg = bag slot 0..47 -> split stack in half into empty bag slot
	CmdSplitBankSlot    uint8 = 36 // Arg = bank slot 0..47 -> split stack in half into empty bank slot
	CmdBankAction       uint8 = 37 // Arg = BankAct* sub-action (sort/deposit-mats/gold/discard)
	CmdPickupLoot       uint8 = 38 // Arg = 255 pickup all nearby drops, or 0..23 specific drop index
	CmdMovementAction   uint8 = 39 // Arg = MoveAct* sub-action (toggle-fly/recall/fast-travel)
	CmdShopAction       uint8 = 40 // Arg = ShopAct* sub-action (buy-x5/sell-slot/buyback/sell-junk)
	CmdTrainerAction    uint8 = 41 // Arg = TrainerAct* sub-action (upgrade-skill/upgrade-all/talent/bless/switch-class)
	CmdQuestAction      uint8 = 42 // Arg = QuestAct* sub-action (accept/abandon/claim/track/talk/batch/refresh/daily-bonus)
	CmdInstanceAction   uint8 = 43 // Arg = InstanceAct* sub-action (enter-5p/enter-raid/resume/next-boss/reset/vault/key-level)
	CmdEconomyAction    uint8 = 44 // Arg = EconAct* sub-action (auction buyout/bid/post/cancel/settle, mail claim/delete/send, currency exchange)
	CmdTradeAction      uint8 = 45 // Arg = TradeAct* sub-action (open partner, add/remove bag item, gold, lock, confirm, cancel)
	CmdProfessionAction uint8 = 46 // Arg = ProfAct* sub-action (gather node, craft x1/x3, refresh nodes, master training)
)

// Sub-action arguments for CmdProfessionAction.
const (
	ProfActGatherBase  uint8 = 0   // 0..11 -> harvest overworld gather node 0..11
	ProfActCraftBase   uint8 = 32  // 32..63 -> craft profession recipe 0..31 (x1)
	ProfActCraft3Base  uint8 = 64  // 64..95 -> batch craft profession recipe 0..31 (x3)
	ProfActResetGather uint8 = 120 // refresh/respawn gathered resource nodes
	ProfActTrainBase   uint8 = 130 // 130..135 -> pay 40G at Profession Master for +100 Skill XP in profession 0..5
)

// Sub-action arguments for CmdEconomyAction.
const (
	EconActBuyoutBase        uint8 = 0   // 0..15 -> buyout auction listing index 0..15
	EconActBidBase           uint8 = 16  // 16..31 -> place +10% bid on auction listing index 0..15
	EconActCancelAHBase      uint8 = 32  // 32..47 -> cancel player-owned auction listing index 0..15
	EconActSettleAHBase      uint8 = 48  // 48..63 -> settle player-owned auction sale (cross-realm buyer)
	EconActPostBagBase       uint8 = 64  // 64..111 -> list bag slot 0..47 on Auction House
	EconActClaimMailBase     uint8 = 128 // 128..143 -> claim attachment (or pay COD) for mail index 0..15
	EconActDeleteMailBase    uint8 = 144 // 144..159 -> delete mail index 0..15
	EconActClaimAllMail      uint8 = 160 // claim all non-COD mail attachments in inbox
	EconActSendQuickMail0    uint8 = 161 // 161..164 -> send 50G quick mail to friend 0..3
	EconActExchangeBase      uint8 = 180 // 180..189 -> currency exchange offer index 0..9
	EconActSpendCrystals160  uint8 = 190 // deduct 160 Crystals (single Starlight Wish)
	EconActSpendCrystals1600 uint8 = 191 // deduct 1600 Crystals (10-pull Starlight Wish)
	EconActRefreshAH         uint8 = 195 // refresh cross-realm Auction House market listings
)

// Sub-action arguments for CmdTradeAction.
const (
	TradeActOpenPartnerBase uint8 = 0  // 0..7 -> open direct trade with trader/peer index 0..7
	TradeActAddBagSlotBase  uint8 = 16 // 16..63 -> add bag slot 0..47 to my trade offer
	TradeActRemoveOfferBase uint8 = 64 // 64..67 -> remove my trade offer slot 0..3
	TradeActAddGold50       uint8 = 80 // add +50 Gold to my trade offer
	TradeActAddGold200      uint8 = 81 // add +200 Gold to my trade offer
	TradeActClearGold       uint8 = 82 // reset my offered Gold to 0
	TradeActLock            uint8 = 90 // toggle lock on my trade offer
	TradeActConfirm         uint8 = 91 // execute atomic swap when both sides are locked
	TradeActCancel          uint8 = 92 // cancel active trade cleanly
)

// Protocol limits for economy payloads.
const (
	MaxAuctionListings = 16
	MaxMailItems       = 16
	MaxTradeItems      = 4
	MaxMailSubjectLen  = 96
	MaxMailBodyLen     = 220
)

// Sub-action arguments for CmdInstanceAction.
const (
	InstanceActEnterDungeonBase    uint8 = 0  // 0..11 -> enter 5-player dungeon: wing*4 + diff (wing 0..2, diff 0..3)
	InstanceActEnterRaidBase       uint8 = 20 // 20..31 -> enter 10-player raid boss: bossIdx*4 + diff (boss 0..2, diff 0..3)
	InstanceActEnterRaidResumeBase uint8 = 40 // 40..43 -> resume 10-player raid at first undefeated boss on diff 0..3
	InstanceActNextBoss            uint8 = 50 // advance inside active Raid to the next sequential boss
	InstanceActResetRaid           uint8 = 51 // reset weekly 10-player Raid lockout progress to 0/3
	InstanceActClaimRaidChest      uint8 = 52 // claim 3/3 weekly Raid full-clear vault chest
	InstanceActClaimDungeonVault   uint8 = 53 // claim weekly 5-player Dungeon progress chest (3+ clears)
	InstanceActSelectKeyBase       uint8 = 60 // 60..75 -> select M+ Keystone level (level = arg - 60, clamped 2..15)
)

// Sub-action arguments for CmdQuestAction.
const (
	QuestActAcceptBase      uint8 = 0   // 0..23 -> accept quest index 0..23 in catalog order
	QuestActAbandonBase     uint8 = 32  // 32..55 -> abandon active quest index 0..23
	QuestActClaimBase       uint8 = 64  // 64..87 -> claim rewards for ready quest index 0..23
	QuestActTrackBase       uint8 = 96  // 96..119 -> toggle HUD tracking for quest index 0..23
	QuestActTalkNPCBase     uint8 = 128 // 128..143 -> report dialogue with Town NPC index 0..15
	QuestActAcceptAllDaily  uint8 = 200 // accept all available Daily Commissions
	QuestActAcceptAllWeekly uint8 = 201 // accept all available Weekly Challenges
	QuestActAcceptAllWorld  uint8 = 202 // accept all available World Quests
	QuestActRefreshDaily    uint8 = 210 // manually reset Daily Commissions cycle for replay
	QuestActRefreshWeekly   uint8 = 211 // manually reset Weekly Challenges cycle for replay
	QuestActClaimDailyBonus uint8 = 220 // claim 4/4 Daily Commission milestone chest
)

// Lifecycle states replicated in QuestView.State.
const (
	QuestStateAvailable  uint8 = 0 // eligible to accept
	QuestStateActive     uint8 = 1 // accepted & in progress
	QuestStateReadyClaim uint8 = 2 // objectives complete, awaiting reward claim
	QuestStateClaimed    uint8 = 3 // completed & rewards claimed
)

// Sub-action arguments for CmdShopAction.
const (
	ShopActBuy5Base     uint8 = 0   // 0..31 -> buy 5x stackable shop item index 0..31
	ShopActSellSlotBase uint8 = 100 // 100..147 -> sell bag slot 0..47 to merchant (adds to Buyback)
	ShopActBuybackBase  uint8 = 160 // 160..167 -> buy back recent sold entry 0..7
	ShopActSellJunk     uint8 = 240 // sell all surplus/inferior non-equipped gear in bag
)

// Sub-action arguments for CmdTrainerAction.
const (
	TrainerActUpgradeSkillBase uint8 = 0  // 0..5 -> train/upgrade active skill slot 0..5
	TrainerActUpgradeAll       uint8 = 10 // upgrade all affordable skills in one batch
	TrainerActLearnTalentBase  uint8 = 20 // 20..25 -> invest point in talent 0..5
	TrainerActResetTalents     uint8 = 30 // free trainer talent respec
	TrainerActGrantBlessing    uint8 = 40 // restore full HP/MP/Stamina + apply Sanctuary Blessing buff
	TrainerActSwitchClassBase  uint8 = 50 // 50..52 -> switch active class (0=Vanguard, 1=Cleric, 2=Arcanist)
)

// Authoritative Town NPC locomotion/interaction states replicated in NPCSnapshot.State.
const (
	NPCStateIdle    uint8 = 0
	NPCStatePatrol  uint8 = 1
	NPCStateTalking uint8 = 2
)

// Authoritative Monster AI states replicated in AddSnapshot.AIState.
const (
	MobAIPatrol uint8 = 0 // roaming camp patrol waypoints
	MobAIAlert  uint8 = 1 // spotted player or received pack call-for-help
	MobAIChase  uint8 = 2 // pursuing / kiting active combat target
	MobAICast   uint8 = 3 // winding up special archetype attack (interruptible!)
	MobAIEnrage uint8 = 4 // low-HP berserk phase (World Elites / Bosses)
	MobAIEvade  uint8 = 5 // leashed and dashing back to camp with HP reset
)

// Sub-action arguments for CmdMovementAction.
const (
	MoveActToggleFly      uint8 = 0  // toggle 3D free flight (wings on foot, or flying mount)
	MoveActRecall         uint8 = 1  // Sanctuary Recall teleport back to Dawnport Fountain
	MoveActFastTravelBase uint8 = 10 // 10..13 -> fast-travel to continent scenic hub 0..3
)

// Authoritative locomotion modes replicated in PlayerSnapshot.MoveMode.
const (
	MoveModeGround      uint8 = 0 // standard running / idle on land
	MoveModeWalk        uint8 = 1 // leisurely RP walk pace
	MoveModeSprint      uint8 = 2 // sustained high-speed sprint
	MoveModeJump        uint8 = 3 // airborne single jump
	MoveModeDoubleJump  uint8 = 4 // airborne Anemo double jump
	MoveModeGlide       uint8 = 5 // wind-gliding descent / updrafts
	MoveModeSwim        uint8 = 6 // swimming on water surface
	MoveModeFly         uint8 = 7 // free 3D wing flight
	MoveModeMountGround uint8 = 8 // riding ground/hover mount on terrain
	MoveModeMountFly    uint8 = 9 // 3D skyward flight on a hover/flying mount
)

// Sub-action arguments for CmdBankAction.
const (
	BankActSort             uint8 = 0   // compact & sort Warehouse slots
	BankActDepositMaterials uint8 = 1   // one-click deposit all materials & gems to Warehouse
	BankActDepositGold100   uint8 = 2   // deposit up to 100 Gold into Warehouse Vault
	BankActWithdrawGold100  uint8 = 3   // withdraw up to 100 Gold from Warehouse Vault
	BankActDiscardBagBase   uint8 = 100 // 100..147 -> discard bag slot 0..47
)

// Item flags packed into BagItemView.Flags.
const (
	ItemFlagBound uint8 = 1 << 0 // bit 0: item is currently Soulbound; bits 1..2: BindKind
)

// PackSlotArg packs an equipment slot index (0..17) and a 1-based enchant or gem ID (1..14)
// into a single Command.Arg byte.
func PackSlotArg(slotIdx, id uint8) uint8 {
	if slotIdx >= EquipSlots || id == 0 || id > 14 {
		return 255
	}
	return (id-1)*EquipSlots + slotIdx
}

// UnpackSlotArg decodes a Command.Arg byte packed by PackSlotArg.
func UnpackSlotArg(arg uint8) (slotIdx, id uint8, ok bool) {
	if arg >= 14*EquipSlots {
		return 0, 0, false
	}
	return arg % EquipSlots, arg/EquipSlots + 1, true
}

// Sub-action arguments for CmdMountAction.
const (
	MountActToggle     uint8 = 0  // toggle active selected mount in Hub/Open World
	MountActDismount   uint8 = 1  // dismount immediately
	MountActSelectBase uint8 = 10 // 11..15 -> select mount ID 1..5 (swaps live if mounted)
	MountActUnlockBase uint8 = 20 // 21..25 -> unlock mount ID 1..5 with Gold
	MountActSummonBase uint8 = 30 // 31..35 -> select & mount ID 1..5 immediately
)

// Replicated Buff / Debuff kind identifiers carried in Snapshot.
const (
	BuffNone              uint8 = 0
	BuffAegisShield       uint8 = 1  // 圣佑护盾 (-50% 承伤, +15% 移速)
	BuffTauntResolve      uint8 = 2  // 战意咆哮 (+12% 移速, +10% 伤害)
	BuffSanctuaryWard     uint8 = 3  // 圣殿庇护 (-28% 承伤)
	BuffSanctuaryHoT      uint8 = 4  // 圣光回春 (每秒回血)
	BuffArcaneSurge       uint8 = 5  // 奥术涌动 (+20% 伤害, +15% 移速, +6% 暴击)
	BuffCelestialBastion  uint8 = 6  // 炽焰壁垒 (-38% 承伤, +12% 伤害)
	BuffElixirFury        uint8 = 7  // 狂战合剂 (+18% 伤害, +8% 暴击)
	BuffElixirAegis       uint8 = 8  // 磐石合剂 (-15% 承伤, +12% 移速)
	BuffFeastStarlight    uint8 = 9  // 星辉盛宴 (+8/s 回血, +10% 伤害/治疗)
	BuffSanctuaryBlessing uint8 = 10 // 神像赐福 (+10% 移速, +8% 治疗, -8% 承伤)
	BuffPartyTrinity      uint8 = 11 // 铁三角共鸣 (常驻)
	BuffGuildBlessing     uint8 = 12 // 公会守护 (常驻)
	BuffFriendBond        uint8 = 13 // 好友羁绊 (常驻)
	BuffMounted           uint8 = 14 // 坐骑疾驰 (Stacks = MountID 1..5, 点击可下马)
	BuffScrollHaste       uint8 = 15 // 疾风迅捷 (+25% 移速, -10% 技能冷却)

	BuffAbyssalCurse uint8 = 128 // 深渊诅咒 (持续伤害, -12% 输出, 最高 2 层)
	BuffSolarBurn    uint8 = 129 // 烈焰灼烧 (持续灼烧, 最高 3 层)
	BuffBossExposed  uint8 = 130 // 破防易伤 (+30% 承伤)
	BuffBossShielded uint8 = 131 // 晶柱护盾 (首领减伤护盾)
	BuffSunderArmor  uint8 = 132 // 破甲裂防 (每层 +10% 承伤, 最高 3 层)
	BuffFrostbite    uint8 = 133 // 冻伤迟缓 (-25% 移速与攻击频率)
	BuffTauntFixate  uint8 = 134 // 强制嘲讽 (3.5s 锁定坦克目标)

	BuffFlagDebuff  uint8 = 1 << 0
	BuffFlagPassive uint8 = 1 << 1

	MaxPlayerBuffs = 12
	MaxBossBuffs   = 8
)

// BuffView represents one active buff or debuff replicated in snapshots (5 bytes on wire).
type BuffView struct {
	Kind         uint8
	Stacks       uint8
	Flags        uint8
	RemainingSec uint16
}

// Dungeon Finder / Random Dungeon Matchmaking constants for CmdQueueAction.
const (
	// QueueWingRandom requests a random dungeon across all 3 wings with bonus rewards.
	QueueWingRandom uint8 = 3
	// QueueRaidRandom requests a random 10-player Raid boss (0..2) with Raid Finder bonus rewards.
	QueueRaidRandom uint8 = 3
	// QueueRaidBase is the starting CmdQueueAction.Arg offset for 10-player Raid Finder queues (120..231).
	QueueRaidBase uint8 = 120

	QueueRoleTank   uint8 = 1 << 0
	QueueRoleHealer uint8 = 1 << 1
	QueueRoleDPS    uint8 = 1 << 2

	QueueActCancel  uint8 = 240 // leave active matchmaking queue
	QueueActAccept  uint8 = 241 // accept ready check and enter matched dungeon
	QueueActDecline uint8 = 242 // decline ready check and leave queue

	QueueStateIdle      uint8 = 0
	QueueStateSearching uint8 = 1
	QueueStateReady     uint8 = 2
)

// PackQueueJoin packs (wing 0..2 or QueueWingRandom=3, diff 0..3, roleMask 1..7)
// into a single CmdQueueAction.Arg byte (0..111).
func PackQueueJoin(wing, diff, roleMask uint8) uint8 {
	if wing > QueueWingRandom {
		wing = QueueWingRandom
	}
	if diff > 3 {
		diff = 0
	}
	mask := roleMask & 0x07
	if mask == 0 {
		mask = QueueRoleDPS
	}
	return (wing*4+diff)*7 + (mask - 1)
}

// UnpackQueueJoin decodes a packed join Arg (0..111) back into wing, difficulty, and roleMask.
func UnpackQueueJoin(arg uint8) (wing, diff, roleMask uint8, ok bool) {
	if arg >= 112 {
		return 0, 0, 0, false
	}
	roleMask = (arg % 7) + 1
	rem := arg / 7
	diff = rem % 4
	wing = rem / 4
	return wing, diff, roleMask, true
}

// PackRaidQueueJoin packs a 10-player Raid Finder queue request
// (bossOrRandom 0..2 or QueueRaidRandom=3, diff 0..3, roleMask 1..7) into 120..231.
func PackRaidQueueJoin(bossOrRandom, diff, roleMask uint8) uint8 {
	if bossOrRandom > QueueRaidRandom {
		bossOrRandom = QueueRaidRandom
	}
	if diff > 3 {
		diff = 0
	}
	mask := roleMask & 0x07
	if mask == 0 {
		mask = QueueRoleDPS
	}
	return QueueRaidBase + (bossOrRandom*4+diff)*7 + (mask - 1)
}

// UnpackRaidQueueJoin decodes a packed Raid Finder Arg (120..231) back into bossOrRandom, difficulty, and roleMask.
func UnpackRaidQueueJoin(arg uint8) (bossOrRandom, diff, roleMask uint8, ok bool) {
	if arg < QueueRaidBase || arg >= QueueRaidBase+112 {
		return 0, 0, 0, false
	}
	rel := arg - QueueRaidBase
	roleMask = (rel % 7) + 1
	rem := rel / 7
	diff = rem % 4
	bossOrRandom = rem / 4
	return bossOrRandom, diff, roleMask, true
}

// Sub-action arguments for CmdPartyAction.
const (
	PartyActCreate       uint8 = 0  // create new party as leader
	PartyActJoinPublic0  uint8 = 1  // 1..3 -> join public party preset 0..2
	PartyActLeave        uint8 = 10 // leave / disband party
	PartyActAutoFill     uint8 = 11 // auto-fill missing Tank/Healer/DPS trinity roles
	PartyActCycleLoot    uint8 = 12 // cycle loot distribution rule
	PartyActReadyCheck   uint8 = 13 // trigger party ready check
	PartyActLaunch       uint8 = 14 // launch entire party into TargetWing at TargetDiff
	PartyActRecruitBase  uint8 = 20 // 20..25 -> recruit companion 0..5 from PartyRecruitPool
	PartyActKickBase     uint8 = 30 // 30..33 -> kick party member index 0..3
	PartyActSetWingBase  uint8 = 40 // 40..42 -> set target dungeon wing 0..2
	PartyActSetDiffBase  uint8 = 50 // 50..53 -> set target difficulty 0..3
	PartyActJoinXRealm0  uint8 = 60 // 60..67 -> join Cross-Realm premade listing 0..7
	PartyActToggleXList  uint8 = 70 // toggle publishing current squad on Cross-Realm Recruitment Board
	PartyActXRealmFill   uint8 = 71 // auto-fill missing 5-man or 10-man Raid slots with cross-realm adventurers
	PartyActToggleRaid   uint8 = 72 // convert active party between 5-player Dungeon squad and 10-player Raid group
	PartyActSetTarget0   uint8 = 80 // 80..85 -> set target wing 0..5 (including Raid bosses 3..5)
)

// Sub-action arguments for CmdFriendAction.
const (
	FriendActSendGiftBase    uint8 = 0   // 0..23 -> send daily gift to friend index 0..23
	FriendActClaimGiftBase   uint8 = 30  // 30..53 -> claim pending gift from friend index 0..23
	FriendActRemoveBase      uint8 = 60  // 60..83 -> remove friend index 0..23
	FriendActToggleBlockBase uint8 = 90  // 90..113 -> toggle block on friend index 0..23
	FriendActAcceptReqBase   uint8 = 120 // 120..127 -> accept incoming friend request 0..7
	FriendActDeclineReqBase  uint8 = 130 // 130..137 -> decline incoming friend request 0..7
	FriendActGiftAll         uint8 = 200 // one-click send & claim all daily friend gifts
)

// Sub-action arguments for CmdGuildAction.
const (
	GuildActJoinPreset0  uint8 = 0
	GuildActJoinPreset1  uint8 = 1
	GuildActJoinPreset2  uint8 = 2
	GuildActCheckIn      uint8 = 10
	GuildActDonateGold   uint8 = 11
	GuildActLeave        uint8 = 12
	GuildActUpgradePerk0 uint8 = 20 // 20..23 -> perk index 0..3
	GuildActBuyShop0     uint8 = 30 // 30..35 -> guild shop index 0..5
)

// OutfitFollowGear is passed as CmdSetOutfit.Arg to clear outfit transmog and follow equipped chest armor.
const OutfitFollowGear uint8 = 255

// Appearance cosmetic visibility and transmog flags packed into Appearance.CosmeticFlags.
const (
	CosmeticHideHelm       uint8 = 1 << 0
	CosmeticHideCloak      uint8 = 1 << 1
	CosmeticHideShoulders  uint8 = 1 << 2
	CosmeticOutfitTransmog uint8 = 1 << 3 // 0 = follow equipped armor; 1 = override with OutfitColor
)

// DefaultUnlockedOutfits grants every character the first 4 wardrobe outfits by default.
const DefaultUnlockedOutfits uint16 = 0x000F

// Gear visual bitfield packed into PlayerSnapshot.GearVisual so every client renders
// equipped weapons, helms, pauldrons, cloaks, and chest/tabard tiers in 3D in real time.
const (
	GearWeaponNone        uint16 = 0
	GearWeaponSword       uint16 = 1
	GearWeaponHammer      uint16 = 2
	GearWeaponStaff       uint16 = 3
	GearWeaponFrostBlade  uint16 = 4
	GearWeaponAstralBlade uint16 = 5
	GearWeaponBow         uint16 = 6
	GearWeaponDagger      uint16 = 7

	GearArmorNone        uint16 = 0 // unequipped chest -> casual traveler tunic
	GearArmorStarter     uint16 = 1 // starter-cuirass -> Royal Dawn gown
	GearArmorKnight      uint16 = 2 // knight-cuirass -> Crimson Knight gown
	GearArmorStarweave   uint16 = 3 // starweave-robe -> Starfall gothic robe
	GearArmorFrostweave  uint16 = 4 // frostweave-mantle -> Frostweave silver-blue vestments
	GearArmorAetherAegis uint16 = 5 // aether-aegis-plate -> Tide astral armor
	GearArmorAstralPlate uint16 = 6 // astral-plate -> Gilded Astral royal plate

	GearVisWeaponMask    uint16 = 0x7
	GearVisHasHelm       uint16 = 1 << 3
	GearVisHasShoulders  uint16 = 1 << 4
	GearVisHasCloak      uint16 = 1 << 5
	GearVisHasChest      uint16 = 1 << 6
	GearVisHasTabard     uint16 = 1 << 7
	GearVisArmorTierShift       = 8
	GearVisArmorTierMask uint16 = 0x7 << GearVisArmorTierShift

	GearOffhandNone         uint16 = 0
	GearOffhandRoundShield  uint16 = 1 // astral-aegis-shield -> offhand_round.glb
	GearOffhandRadiantAegis uint16 = 2 // radiant-aegis -> offhand_badge.glb
	GearOffhandGrimoire     uint16 = 3 // aether-grimoire -> offhand_grimoire.glb

	GearVisOffhandShift       = 11
	GearVisOffhandMask uint16 = 0x3 << GearVisOffhandShift
	GearVisHasBelt     uint16 = 1 << 13 // waist (slot 11)
	GearVisHasArms     uint16 = 1 << 14 // wrist (slot 9) or hands (slot 10)
	GearVisHasLower    uint16 = 1 << 15 // neck (4), legs (12), or feet (13)
)

// GearVisualFromEquipped computes the compact 16-bit 3D equipment appearance bitfield
// from a character's 18 equipped slot item IDs.
func GearVisualFromEquipped(equipped [EquipSlots]string, classIdx uint8) uint16 {
	var vis uint16
	switch equipped[0] {
	case "":
		vis |= GearWeaponNone
	case "starter-blade":
		vis |= GearWeaponDagger
	case "skyward-blade":
		vis |= GearWeaponSword
	case "celestial-staff", "starlight-wand":
		vis |= GearWeaponStaff
	case "glacier-blade":
		vis |= GearWeaponFrostBlade
	case "aether-relic-blade", "windcleaver-axe":
		vis |= GearWeaponHammer
	case "astral-greatsword":
		vis |= GearWeaponAstralBlade
	case "silverwing-crossbow", "gleam-handbow":
		vis |= GearWeaponBow
	default:
		switch classIdx % 3 {
		case 0:
			vis |= GearWeaponHammer
		case 1:
			vis |= GearWeaponStaff
		default:
			vis |= GearWeaponSword
		}
	}
	if equipped[3] != "" {
		vis |= GearVisHasHelm
	}
	if equipped[5] != "" {
		vis |= GearVisHasShoulders
	}
	if equipped[6] != "" {
		vis |= GearVisHasCloak
	}
	if equipped[1] != "" {
		vis |= GearVisHasChest
		switch equipped[1] {
		case "astral-plate", "rose-witch-gown":
			vis |= GearArmorAstralPlate << GearVisArmorTierShift
		case "aether-aegis-plate", "azure-academy-uniform":
			vis |= GearArmorAetherAegis << GearVisArmorTierShift
		case "frostweave-mantle", "academy-sailor-dress":
			vis |= GearArmorFrostweave << GearVisArmorTierShift
		case "starweave-robe", "sakura-kimono":
			vis |= GearArmorStarweave << GearVisArmorTierShift
		case "knight-cuirass":
			vis |= GearArmorKnight << GearVisArmorTierShift
		default:
			vis |= GearArmorStarter << GearVisArmorTierShift
		}
	}
	if equipped[8] != "" {
		vis |= GearVisHasTabard
	}
	switch equipped[17] {
	case "astral-aegis-shield", "windwood-buckler":
		vis |= GearOffhandRoundShield << GearVisOffhandShift
	case "radiant-aegis", "thorned-bulwark", "royal-tower-shield":
		vis |= GearOffhandRadiantAegis << GearVisOffhandShift
	case "aether-grimoire", "celestial-codex":
		vis |= GearOffhandGrimoire << GearVisOffhandShift
	default:
		if equipped[17] != "" {
			vis |= GearOffhandRoundShield << GearVisOffhandShift
		}
	}
	if equipped[11] != "" {
		vis |= GearVisHasBelt
	}
	if equipped[9] != "" || equipped[10] != "" {
		vis |= GearVisHasArms
	}
	if equipped[4] != "" || equipped[12] != "" || equipped[13] != "" {
		vis |= GearVisHasLower
	}
	return vis
}

// Elemental aura identifiers shared by abilities, bosses, monsters, and reactions.
const (
	ElementNone    uint8 = 0
	ElementPyro    uint8 = 1
	ElementCryo    uint8 = 2
	ElementElectro uint8 = 3
	ElementAnemo   uint8 = 4
)

// Player status bit flags packed into PlayerSnapshot.Flags.
const (
	PlayerFlagShielded uint8 = 1 << 0
	PlayerFlagBurning  uint8 = 1 << 1
	PlayerFlagDown     uint8 = 1 << 2
	PlayerFlagCursed   uint8 = 1 << 3
	PlayerFlagBot      uint8 = 1 << 4
	PlayerFlagAirborne uint8 = 1 << 5
	PlayerFlagGliding  uint8 = 1 << 6
	PlayerFlagDashing  uint8 = 1 << 7
)

// Boss status bit flags packed into BossSnapshot.Flags.
const (
	BossFlagInterruptible uint8 = 1 << 0
	BossFlagExposed       uint8 = 1 << 1
	BossFlagShielded      uint8 = 1 << 2
	BossFlagEnraged       uint8 = 1 << 3
)

// Telegraph kinds rendered on the dungeon/raid floor.
const (
	TelegraphNone       uint8 = 0
	TelegraphAvoid      uint8 = 1 // Red circle: move out before detonation
	TelegraphStack      uint8 = 2 // Gold/cyan circle: stack together to split damage
	TelegraphTankBuster uint8 = 3 // Crimson lock on Tank: defensive CD / tank swap
	TelegraphShockwave  uint8 = 4 // Purple expanding ring: move inside safe inner ring
)

// Encounter lifecycle states.
const (
	EncounterActive  uint8 = 0
	EncounterVictory uint8 = 1
	EncounterWipe    uint8 = 2
)

// Short-lived combat event kinds driving 3D VFX and the combat feed.
const (
	EventCastHit      uint8 = 1
	EventHeal         uint8 = 2
	EventInterrupt    uint8 = 3
	EventDispel       uint8 = 4
	EventTaunt        uint8 = 5
	EventPhaseChange  uint8 = 6
	EventStackResolve uint8 = 7
	EventLootDrop     uint8 = 8
	EventReaction     uint8 = 9
	EventCritHit      uint8 = 10
	EventSkillBurst   uint8 = 11
	EventCritHeal     uint8 = 12
	EventHoTTick      uint8 = 13
	EventDoTTick      uint8 = 14
	EventPlayerHit    uint8 = 15
	EventAbsorb       uint8 = 16
	EventDodge        uint8 = 17
	EventCastFail     uint8 = 18
)

// Player combat state bit flags packed into PlayerSnapshot.CombatFlags.
const (
	CombatFlagInCombat       uint8 = 1 << 0
	CombatFlagHasAggro       uint8 = 1 << 1
	CombatFlagHighThreatWarn uint8 = 1 << 2
)

// Input command bit flags packed into Input.Flags.
const (
	InputFlagTabTarget uint8 = 1 << 0
	InputFlagRestart   uint8 = 1 << 1
	InputFlagJump      uint8 = 1 << 2
	InputFlagDash      uint8 = 1 << 3
	InputFlagUseHP     uint8 = 1 << 4
	InputFlagUseMP     uint8 = 1 << 5
	InputFlagWalk      uint8 = 1 << 6 // toggle leisurely walking pace
	InputFlagDescend   uint8 = 1 << 7 // descend altitude while flying
)

// Sentinel errors returned on malformed wire packets.
var (
	ErrTruncated    = errors.New("protocol: truncated payload")
	ErrBadMessage   = errors.New("protocol: unexpected message type")
	ErrLimitExceed  = errors.New("protocol: field exceeds wire limit")
	ErrInvalidFloat = errors.New("protocol: non-finite float value")
)

// Character gender identifiers carried in Join and PlayerSnapshot.
const (
	GenderFemale uint8 = 0
	GenderMale   uint8 = 1
)

// Appearance holds compact character face, outfit, and transmog parameters
// shared across the Lobby 3D preview, wire protocol, and saved profiles.
type Appearance struct {
	HairStyle     uint8 `json:"hairStyle"`               // 0..3 (4 distinct 3D hairstyles per gender)
	HairColor     uint8 `json:"hairColor"`               // 0..7 (8 Genshin anime hair palettes)
	EyeColor      uint8 `json:"eyeColor"`                // 0..7 (8 jewel iris colors)
	EyeStyle      uint8 `json:"eyeStyle"`                // 0..3 (0=Almond, 1=Gentle, 2=Sharp, 3=Starlight)
	EyeSize       uint8 `json:"eyeSize"`                 // 0..4 (2 = 1.00x default)
	SkinTone      uint8 `json:"skinTone"`                // 0..3 (0=Porcelain, 1=Ivory, 2=Peach, 3=Sunlit)
	OutfitColor   uint8 `json:"outfitColor"`             // 0..7 (8 full 3D wardrobe outfits)
	BodyScale     uint8 `json:"bodyScale"`               // 0..4 (2 = 1.00x default height)
	CosmeticFlags uint8 `json:"cosmeticFlags,omitempty"` // CosmeticHide* visibility flags
	WeaponSkin    uint8 `json:"weaponSkin,omitempty"`    // 0=Follow Equipped, 1..6=Transmog Weapon
}

// DefaultAppearance returns the canonical starting look for classIdx.
func DefaultAppearance(classIdx uint8) Appearance {
	switch classIdx % 3 {
	case 0: // Vanguard: silver hair, sky-blue eyes
		return Appearance{HairStyle: 0, HairColor: 0, EyeColor: 0, EyeStyle: 0, EyeSize: 2, SkinTone: 0, OutfitColor: 0, BodyScale: 2}
	case 1: // Cleric: golden hair, emerald eyes
		return Appearance{HairStyle: 1, HairColor: 1, EyeColor: 2, EyeStyle: 1, EyeSize: 2, SkinTone: 0, OutfitColor: 0, BodyScale: 2}
	default: // Arcanist: twilight-violet hair, violet eyes
		return Appearance{HairStyle: 0, HairColor: 2, EyeColor: 3, EyeStyle: 2, EyeSize: 2, SkinTone: 0, OutfitColor: 0, BodyScale: 2}
	}
}

// Normalize clamps every Appearance field to its valid discrete range.
func (a Appearance) Normalize() Appearance {
	a.HairStyle %= 4
	a.HairColor %= 8
	a.EyeColor %= 8
	a.EyeStyle %= 4
	if a.EyeSize > 4 {
		a.EyeSize = 2
	}
	a.SkinTone %= 4
	a.OutfitColor %= 12
	if a.BodyScale > 4 {
		a.BodyScale = 2
	}
	a.CosmeticFlags &= CosmeticHideHelm | CosmeticHideCloak | CosmeticHideShoulders | CosmeticOutfitTransmog
	a.WeaponSkin %= 10
	return a
}

// Join requests entry into an optional tagged dungeon room with display name, class, gender, and face appearance.
type Join struct {
	Room       string
	Name       string
	Class      uint8
	Gender     uint8
	Appearance Appearance
}

// Welcome acknowledges a Join and reports the assigned room, peer ID, and match parameters.
type Welcome struct {
	RoomID      uint64
	PeerID      netplay.PeerID
	TickRate    uint16
	ArenaRadius float32
}

// Input carries one client tick's movement intent, facing yaw, target selection, and ability trigger.
type Input struct {
	Seq        uint32
	MoveX      float32
	MoveZ      float32
	Yaw        float32
	TargetID   uint32
	AllyTarget uint32
	CastSlot   uint8 // 0 = none, 1..4 = ability slot
	Flags      uint8
}

// BossSnapshot describes the authoritative boss state and active floor telegraph for one tick.
type BossSnapshot struct {
	EntityID          uint32
	X, Y, Z           float32
	Yaw               float32
	HP, MaxHP         int32
	TargetPeer        uint32
	Phase             uint8
	Flags             uint8
	Element           uint8
	CastName          string
	CastProgress      float32
	TelegraphKind     uint8
	TelegraphX        float32
	TelegraphZ        float32
	TelegraphRadius   float32
	TelegraphProgress float32
	EnrageSec         uint16 // remaining seconds until hard boss Enrage (0 = enraged/none)
	Buffs             []BuffView
}

// PlayerSnapshot describes one player's (or AI ally's) authoritative state in a room snapshot.
type PlayerSnapshot struct {
	PeerID        netplay.PeerID
	Name          string
	Class         uint8
	Gender        uint8
	Appearance    Appearance
	X, Y, Z       float32
	Yaw           float32
	HP, MaxHP     int32
	Mana, MaxMana int32
	Stamina       float32
	MaxStamina    float32
	Energy        float32 // 0..100 Elemental Burst energy gauge
	ComboStep     uint8   // 0..3 normal attack combo chain counter
	TargetID      uint32
	AllyTarget    uint32
	CastingSlot   uint8
	CastProgress  float32
	Cooldowns     [AbilitySlots]float32
	Threat        int32
	DamageDone    int32
	HealingDone   int32
	Shield        int32   // active absorb shield pool
	GCD           float32 // remaining global cooldown (sec)
	PotionCD      float32 // remaining shared HP/MP potion cooldown (sec)
	DamageTaken   int32   // cumulative incoming damage taken
	Overhealing   int32   // cumulative overhealing above MaxHP
	CritHits      uint16  // critical strikes landed (damage + heal)
	TotalHits     uint16  // total direct hits/heals rolled for crit
	ThreatPct     uint8   // 0..255% threat relative to current Boss target (100% = target)
	CombatFlags   uint8   // CombatFlag* bitmask (InCombat / HasAggro / HighThreatWarn)
	Flags         uint8
	GearVisual    uint16
	MountID       uint8 // 0 = on foot, 1..5 = mounted fantasy mount ID
	MoveMode      uint8 // MoveMode* authoritative locomotion mode
	Buffs         []BuffView
}

// CombatEvent is a short-lived visual/combat feedback event broadcast in recent snapshots.
type CombatEvent struct {
	ID         uint32
	Kind       uint8
	SourcePeer uint32
	TargetID   uint32
	FromX      float32
	FromZ      float32
	ToX        float32
	ToZ        float32
	Value      int32
	Label      string
}

// AddSnapshot describes one active encounter add/crystal or overworld monster targetable via Tab.
type AddSnapshot struct {
	EntityID     uint32
	Kind         uint8 // 0=Crystal/Orb, 1=Slime, 2=RuinStalker, 3=AbyssMage, 4=WorldElite
	Element      uint8
	Level        uint8
	Name         string
	X, Y, Z      float32
	Yaw          float32
	HP           int32
	MaxHP        int32
	AIState      uint8   // MobAI* authoritative AI state
	CastProgress float32 // 0..1 windup progress when AIState == MobAICast
}

// NPCSnapshot describes one living Sanctuary Town NPC's authoritative pose and state.
type NPCSnapshot struct {
	NPCIdx    uint8
	X, Y, Z   float32
	Yaw       float32
	MoveSpeed float32
	State     uint8 // NPCState*
}

// BuybackView summarizes one recently sold item available for merchant repurchase.
type BuybackView struct {
	ItemID string
	Count  uint16
	Price  uint16
}

// LootDropSnapshot describes one glowing ground loot drop waiting to be picked up.
type LootDropSnapshot struct {
	DropID   uint32
	X, Y, Z  float32
	ItemID   string
	Count    uint16
	Gold     uint16
	Rarity   uint8 // 0=common, 1=uncommon, 2=rare, 3=epic, 4=legendary
	BindKind uint8 // 0=none, 1=BoP, 2=BoE, 3=Account
}

// Snapshot is the authoritative per-tick world state broadcast from server to room members.
type Snapshot struct {
	RoomID         uint64
	Tick           uint64
	Zone           uint8
	EncounterIndex uint8
	Difficulty     uint8
	EncounterState uint8
	EncounterSec   float32
	IsRaid         bool  // true when inside 10-player Raid instance
	RaidBossIdx    uint8 // 0..2 sequential boss index inside Raid
	KeystoneLevel  uint8 // 0 for Normal/Heroic/Mythic, 2..15 for Mythic+
	AffixMask      uint8 // active Mythic+ affix bitmask
	Boss           BossSnapshot
	Adds           []AddSnapshot
	Players        []PlayerSnapshot
	Events         []CombatEvent
	Drops          []LootDropSnapshot
	NPCs           []NPCSnapshot
}

// Command carries a low-frequency reliable player action (equip, enter dungeon, return to hub).
type Command struct {
	Kind uint8
	Arg  uint8
}

// BagItemView is a wire summary of one non-empty inventory bag or warehouse slot.
type BagItemView struct {
	Slot   uint8
	ItemID string
	Count  uint16
	Flags  uint8 // bit 0 = Soulbound, bits 1..2 = BindKind
}

// QuestView is a wire summary of one quest across all five MMO quest categories.
type QuestView struct {
	ID        string
	Category  uint8 // data.QuestCategory (0=Main, 1=Side, 2=Daily, 3=Weekly, 4=World)
	Title     string
	Summary   string
	State     uint8 // QuestState*
	Completed bool
	Tracked   bool
}

// DungeonClearView summarizes the most recent dungeon clear rewards for the
// client's Victory Settlement overlay.
type DungeonClearView struct {
	Wing         uint8
	Difficulty   uint8
	ClearSec     uint16
	GoldGained   uint32
	XPGained     uint32
	NewBest      bool
	RandomBonus  bool
	RandomGold   uint16
	RandomXP     uint16
	RandomShards uint8
	Drops        []BagItemView
}

// GuildView carries one character's authoritative guild summary from server to client.
type GuildView struct {
	Name           string
	Tag            string
	Notice         string
	Rank           uint8
	Level          uint16
	XP             uint32
	NextXP         uint32
	Funds          uint32
	Contrib        uint32
	CheckInCount   uint16
	CheckedInToday bool
	PerkLevels     [4]uint8
}

// FriendView summarizes one persisted friend or blocked user for the client UI.
type FriendView struct {
	Name        string
	Class       uint8
	Level       uint16
	Zone        string
	Online      bool
	Affinity    uint16
	GiftedToday bool
	GiftPending bool
	Blocked     bool
}

// FriendRequestView summarizes one pending incoming friend application.
type FriendRequestView struct {
	Name    string
	Class   uint8
	Level   uint16
	Message string
}

// PartyMemberView summarizes one recruited or cross-realm matched party/raid member.
type PartyMemberView struct {
	Name  string
	Realm string // Cross-realm server name (empty or local realm for home server)
	Class uint8
	Level uint16
	Ready bool
}

// PartyView summarizes the player's authoritative party or cross-realm raid state.
type PartyView struct {
	Name             string
	Realm            string // Leader / host server realm name
	TargetWing       uint8
	TargetDiff       uint8
	LootMode         uint8
	ReadyCheck       bool
	HasTrinity       bool
	CrossRealm       bool // true when formed with or hosted across realms
	IsRaid           bool // true for 10-player Raid group, false for 5-player Dungeon party
	ListedCrossRealm bool // true when actively listed on Cross-Realm Recruitment Board
	Members          []PartyMemberView
}

// DungeonQueueView carries the server-authoritative Dungeon Finder & 10-Player Raid Finder
// matchmaking state, role slot progress, Call-to-Arms bonus, cross-realm flag, and ready check.
type DungeonQueueView struct {
	State        uint8 // QueueStateIdle, QueueStateSearching, QueueStateReady
	Random       bool  // true when queued for Random Dungeon / Random Raid
	IsRaid       bool  // true when queued in 10-player Raid Finder (2T/2H/6D)
	CrossRealm   bool  // true when matchmaking across connected realms
	Wing         uint8 // rolled or selected dungeon wing (0..2) or raid boss (0..2)
	Difficulty   uint8 // 0=Normal, 1=Heroic, 2=Mythic, 3=Mythic+
	RoleMask     uint8 // selected role bitmask (QueueRoleTank|Healer|DPS)
	AssignedRole uint8 // 0=Tank, 1=Healer, 2=DPS
	ElapsedSec   uint16
	ReadyLeftSec uint8
	TanksFound   uint8 // 0..1 (Dungeon) or 0..2 (Raid)
	HealersFound uint8 // 0..1 (Dungeon) or 0..2 (Raid)
	DPSFound     uint8 // 0..3 (Dungeon) or 0..6 (Raid)
	CallToArms   uint8 // bitmask of in-demand roles granting bonus supplies
	BonusGold    uint16
	BonusXP      uint16
	BonusShards  uint8
	Matched      []PartyMemberView // up to 4 (Dungeon) or 9 (Raid) matched teammates
}

// InstanceProgressView summarizes authoritative 5-player Dungeon M+ records,
// 10-player Raid weekly boss lockouts, and Weekly Instance Vault claims.
type InstanceProgressView struct {
	WingClearsMPlus     [3]uint16 // M+ clear counts for 5-player wings 0..2
	WingBestMPlus       [3]uint16 // M+ fastest clear sec for 5-player wings 0..2
	RaidBossMask        [4]uint8  // per-difficulty 3-bit mask of defeated Raid bosses (bits 0..2)
	RaidClears          [4]uint16 // lifetime full/boss raid clears per difficulty
	RaidLockoutID       uint32    // deterministic weekly raid lockout identifier
	SelectedKeyLevel    uint8     // active M+ keystone level (2..15)
	BestKeyLevel        uint8     // highest M+ keystone level cleared
	WeeklyClears        uint8     // weekly instance clear counter toward Dungeon Vault (target 3)
	RaidChestClaimed    bool      // true once 3/3 weekly Raid Vault chest is claimed
	DungeonVaultClaimed bool      // true once weekly 5-player Dungeon Vault chest is claimed
}

// AuctionListingView describes one active cross-realm Auction House listing.
type AuctionListingView struct {
	ID            uint16
	ItemID        string
	Count         uint16
	Seller        string
	Realm         string
	Bid           uint32
	Buyout        uint32
	HighestBidder string
	HoursLeft     uint8
	IsMine        bool
}

// MailView describes one authoritative mailbox letter with optional currencies,
// item attachment, and COD (Cash on Delivery) price.
type MailView struct {
	ID        uint16
	Sender    string
	Date      string
	Subject   string
	Body      string
	Gold      uint32
	Crystals  uint16
	ItemID    string
	ItemCount uint16
	CODGold   uint32
	Read      bool
	Claimed   bool
}

// TradeItemView describes one item placed on either side of a live Trade table.
type TradeItemView struct {
	BagSlot uint8
	ItemID  string
	Count   uint16
}

// TradeView replicates the active two-sided direct player/trader trade session.
type TradeView struct {
	PartnerName   string
	PartnerRealm  string
	MyGold        uint32
	PartnerGold   uint32
	MyLocked      bool
	PartnerLocked bool
	MyItems       []TradeItemView
	PartnerItems  []TradeItemView
}

// EconomyView bundles authoritative multi-currencies, Auction House listings,
// Mailbox letters, and any active direct Trade session.
type EconomyView struct {
	Crystals uint32
	Valor    uint32
	Honor    uint32
	Auctions []AuctionListingView
	Mails    []MailView
	Trade    *TradeView
}

// ProfessionView replicates authoritative skill levels, XP progress, harvested
// node mask, and lifetime gathering/crafting counters across all 6 professions.
type ProfessionView struct {
	Levels        [6]uint16
	XPs           [6]uint16
	GatheredMask  uint16
	TotalGathered uint32
	TotalCrafted  uint32
}

// ProfileUpdate carries one character's progression summary from server to its owning client.
type ProfileUpdate struct {
	Level               uint16
	XP                  uint32
	NextXP              uint32
	Clears              uint32
	Gold                uint32
	BonusHP             int32
	BonusPower          int32
	BonusSpeed          float32
	Equipped            [EquipSlots]string // 18 WoW paperdoll equipment slots
	Enhance             [EquipSlots]uint8  // +0..+10 enhancement level per equip slot
	Enchants            [EquipSlots]uint8  // 0 = none, 1..8 = slot enchantment ID
	Gems                [EquipSlots]uint8  // 0 = none, 1..6 = socketed gem ID
	BonusCritPct        uint8              // authoritative total crit chance (0..100%)
	BonusCDRPct         uint8              // authoritative cooldown reduction (0..35%)
	BonusReactionPct    uint8              // authoritative elemental reaction bonus (0..255%)
	TalentPoints        uint8
	TalentRanks         [6]uint8
	OpenedChestMask     uint16
	WaypointMask        uint16
	OculiMask           uint16
	SkillRanks          [AbilitySlots]uint8
	Bag                 []BagItemView
	Quests              []QuestView
	LastNotice          string
	UnlockedOutfits     uint16
	WingClears          [3][3]uint16
	WingBestSec         [3][3]uint16
	LastClear           *DungeonClearView
	Guild               *GuildView
	FriendAffinityTotal uint32
	Friends             []FriendView
	FriendRequests      []FriendRequestView
	Party               *PartyView
	RandomClears        uint16
	DailyRandomClaimed  bool
	UnlockedMounts      uint16
	SelectedMount       uint8
	Queue               *DungeonQueueView
	Bank                []BagItemView
	BankGold            uint32
	Buyback             []BuybackView
	DailyBonusClaimed   bool
	InstanceProgress    *InstanceProgressView
	Economy             *EconomyView
	Professions         *ProfessionView
}

// EncodeJoin serializes a Join request.
func EncodeJoin(m Join) []byte {
	room := clampStr(m.Room, MaxRoomLen)
	name := clampStr(m.Name, MaxNameLen)
	ap := m.Appearance.Normalize()
	buf := make([]byte, 0, 1+1+len(room)+1+len(name)+12)
	buf = append(buf, MsgJoin)
	buf = appendString(buf, room)
	buf = appendString(buf, name)
	buf = append(buf, m.Class)
	buf = append(buf, m.Gender%2)
	buf = append(buf, ap.HairStyle, ap.HairColor, ap.EyeColor, ap.EyeStyle, ap.EyeSize, ap.SkinTone, ap.OutfitColor, ap.BodyScale, ap.CosmeticFlags, ap.WeaponSkin)
	return buf
}

// DecodeJoin parses a Join request packet.
func DecodeJoin(data []byte) (Join, error) {
	if len(data) < 1 {
		return Join{}, ErrTruncated
	}
	if data[0] != MsgJoin {
		return Join{}, fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	r := reader{b: data[1:]}
	room, err := r.readString(MaxRoomLen)
	if err != nil {
		return Join{}, err
	}
	name, err := r.readString(MaxNameLen)
	if err != nil {
		return Join{}, err
	}
	cls, err := r.readU8()
	if err != nil {
		return Join{}, err
	}
	gender, err := r.readU8()
	if err != nil {
		return Join{}, err
	}
	var ap Appearance
	if ap.HairStyle, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.HairColor, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.EyeColor, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.EyeStyle, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.EyeSize, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.SkinTone, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.OutfitColor, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.BodyScale, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.CosmeticFlags, err = r.readU8(); err != nil {
		return Join{}, err
	}
	if ap.WeaponSkin, err = r.readU8(); err != nil {
		return Join{}, err
	}
	return Join{Room: room, Name: name, Class: cls, Gender: gender % 2, Appearance: ap.Normalize()}, nil
}

// EncodeWelcome serializes a Welcome reply.
func EncodeWelcome(m Welcome) []byte {
	buf := make([]byte, 1+8+4+2+4)
	buf[0] = MsgWelcome
	binary.LittleEndian.PutUint64(buf[1:9], m.RoomID)
	binary.LittleEndian.PutUint32(buf[9:13], uint32(m.PeerID))
	binary.LittleEndian.PutUint16(buf[13:15], m.TickRate)
	binary.LittleEndian.PutUint32(buf[15:19], math.Float32bits(m.ArenaRadius))
	return buf
}

// DecodeWelcome parses a Welcome packet.
func DecodeWelcome(data []byte) (Welcome, error) {
	if len(data) < 19 {
		return Welcome{}, ErrTruncated
	}
	if data[0] != MsgWelcome {
		return Welcome{}, fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	radius := math.Float32frombits(binary.LittleEndian.Uint32(data[15:19]))
	if !isFinite(radius) {
		return Welcome{}, ErrInvalidFloat
	}
	return Welcome{
		RoomID:      binary.LittleEndian.Uint64(data[1:9]),
		PeerID:      netplay.PeerID(binary.LittleEndian.Uint32(data[9:13])),
		TickRate:    binary.LittleEndian.Uint16(data[13:15]),
		ArenaRadius: radius,
	}, nil
}

// EncodeInput serializes a client Input frame.
func EncodeInput(m Input) []byte {
	buf := make([]byte, 1+4+4+4+4+4+4+1+1)
	buf[0] = MsgInput
	binary.LittleEndian.PutUint32(buf[1:5], m.Seq)
	binary.LittleEndian.PutUint32(buf[5:9], math.Float32bits(m.MoveX))
	binary.LittleEndian.PutUint32(buf[9:13], math.Float32bits(m.MoveZ))
	binary.LittleEndian.PutUint32(buf[13:17], math.Float32bits(m.Yaw))
	binary.LittleEndian.PutUint32(buf[17:21], m.TargetID)
	binary.LittleEndian.PutUint32(buf[21:25], m.AllyTarget)
	buf[25] = m.CastSlot
	buf[26] = m.Flags
	return buf
}

// DecodeInput parses a client Input packet.
func DecodeInput(data []byte) (Input, error) {
	if len(data) < 27 {
		return Input{}, ErrTruncated
	}
	if data[0] != MsgInput {
		return Input{}, fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	mx := math.Float32frombits(binary.LittleEndian.Uint32(data[5:9]))
	mz := math.Float32frombits(binary.LittleEndian.Uint32(data[9:13]))
	yaw := math.Float32frombits(binary.LittleEndian.Uint32(data[13:17]))
	if !isFinite(mx) || !isFinite(mz) || !isFinite(yaw) {
		return Input{}, ErrInvalidFloat
	}
	return Input{
		Seq:        binary.LittleEndian.Uint32(data[1:5]),
		MoveX:      mx,
		MoveZ:      mz,
		Yaw:        yaw,
		TargetID:   binary.LittleEndian.Uint32(data[17:21]),
		AllyTarget: binary.LittleEndian.Uint32(data[21:25]),
		CastSlot:   data[25],
		Flags:      data[26],
	}, nil
}

// EncodeSnapshot serializes an authoritative room Snapshot.
func EncodeSnapshot(m Snapshot) []byte {
	players := m.Players
	if len(players) > MaxPlayers {
		players = players[:MaxPlayers]
	}
	events := m.Events
	if len(events) > MaxEvents {
		events = events[len(events)-MaxEvents:]
	}
	buf := make([]byte, 0, 160+len(players)*96+len(events)*48)
	buf = append(buf, MsgSnapshot)
	buf = binary.LittleEndian.AppendUint64(buf, m.RoomID)
	buf = binary.LittleEndian.AppendUint64(buf, m.Tick)
	buf = append(buf, m.Zone)
	buf = append(buf, m.EncounterIndex)
	buf = append(buf, m.Difficulty)
	buf = append(buf, m.EncounterState)
	buf = appendF32(buf, m.EncounterSec)
	var instFlags uint8
	if m.IsRaid {
		instFlags |= 1 << 0
	}
	buf = append(buf, instFlags, m.RaidBossIdx, m.KeystoneLevel, m.AffixMask)

	b := m.Boss
	buf = binary.LittleEndian.AppendUint32(buf, b.EntityID)
	buf = appendF32(buf, b.X)
	buf = appendF32(buf, b.Y)
	buf = appendF32(buf, b.Z)
	buf = appendF32(buf, b.Yaw)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(b.HP))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(b.MaxHP))
	buf = binary.LittleEndian.AppendUint32(buf, b.TargetPeer)
	buf = append(buf, b.Phase)
	buf = append(buf, b.Flags)
	buf = append(buf, b.Element)
	buf = appendString(buf, clampStr(b.CastName, MaxCastNameLen))
	buf = appendF32(buf, b.CastProgress)
	buf = append(buf, b.TelegraphKind)
	buf = appendF32(buf, b.TelegraphX)
	buf = appendF32(buf, b.TelegraphZ)
	buf = appendF32(buf, b.TelegraphRadius)
	buf = appendF32(buf, b.TelegraphProgress)
	buf = binary.LittleEndian.AppendUint16(buf, b.EnrageSec)
	bossBuffs := b.Buffs
	if len(bossBuffs) > MaxBossBuffs {
		bossBuffs = bossBuffs[:MaxBossBuffs]
	}
	buf = append(buf, uint8(len(bossBuffs)))
	for _, bf := range bossBuffs {
		buf = append(buf, bf.Kind, bf.Stacks, bf.Flags)
		buf = binary.LittleEndian.AppendUint16(buf, bf.RemainingSec)
	}

	adds := m.Adds
	if len(adds) > MaxAdds {
		adds = adds[:MaxAdds]
	}
	buf = append(buf, uint8(len(adds)))
	for _, a := range adds {
		buf = binary.LittleEndian.AppendUint32(buf, a.EntityID)
		buf = append(buf, a.Kind)
		buf = append(buf, a.Element)
		buf = append(buf, a.Level)
		buf = appendString(buf, clampStr(a.Name, MaxNameLen))
		buf = appendF32(buf, a.X)
		buf = appendF32(buf, a.Y)
		buf = appendF32(buf, a.Z)
		buf = appendF32(buf, a.Yaw)
		buf = binary.LittleEndian.AppendUint32(buf, uint32(a.HP))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(a.MaxHP))
		buf = append(buf, a.AIState)
		buf = appendF32(buf, a.CastProgress)
	}

	buf = append(buf, uint8(len(players)))
	for _, p := range players {
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.PeerID))
		ap := p.Appearance.Normalize()
		buf = appendString(buf, clampStr(p.Name, MaxNameLen))
		buf = append(buf, p.Class)
		buf = append(buf, p.Gender%2)
		buf = append(buf, ap.HairStyle, ap.HairColor, ap.EyeColor, ap.EyeStyle, ap.EyeSize, ap.SkinTone, ap.OutfitColor, ap.BodyScale, ap.CosmeticFlags, ap.WeaponSkin)
		buf = appendF32(buf, p.X)
		buf = appendF32(buf, p.Y)
		buf = appendF32(buf, p.Z)
		buf = appendF32(buf, p.Yaw)
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.HP))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.MaxHP))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.Mana))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.MaxMana))
		buf = appendF32(buf, p.Stamina)
		buf = appendF32(buf, p.MaxStamina)
		buf = appendF32(buf, p.Energy)
		buf = append(buf, p.ComboStep)
		buf = binary.LittleEndian.AppendUint32(buf, p.TargetID)
		buf = binary.LittleEndian.AppendUint32(buf, p.AllyTarget)
		buf = append(buf, p.CastingSlot)
		buf = appendF32(buf, p.CastProgress)
		for i := range AbilitySlots {
			buf = appendF32(buf, p.Cooldowns[i])
		}
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.Threat))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.DamageDone))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.HealingDone))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.Shield))
		buf = appendF32(buf, p.GCD)
		buf = appendF32(buf, p.PotionCD)
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.DamageTaken))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.Overhealing))
		buf = binary.LittleEndian.AppendUint16(buf, p.CritHits)
		buf = binary.LittleEndian.AppendUint16(buf, p.TotalHits)
		buf = append(buf, p.ThreatPct, p.CombatFlags)
		buf = append(buf, p.Flags)
		buf = binary.LittleEndian.AppendUint16(buf, p.GearVisual)
		buf = append(buf, p.MountID, p.MoveMode)
		pBuffs := p.Buffs
		if len(pBuffs) > MaxPlayerBuffs {
			pBuffs = pBuffs[:MaxPlayerBuffs]
		}
		buf = append(buf, uint8(len(pBuffs)))
		for _, bf := range pBuffs {
			buf = append(buf, bf.Kind, bf.Stacks, bf.Flags)
			buf = binary.LittleEndian.AppendUint16(buf, bf.RemainingSec)
		}
	}

	buf = append(buf, uint8(len(events)))
	for _, ev := range events {
		buf = binary.LittleEndian.AppendUint32(buf, ev.ID)
		buf = append(buf, ev.Kind)
		buf = binary.LittleEndian.AppendUint32(buf, ev.SourcePeer)
		buf = binary.LittleEndian.AppendUint32(buf, ev.TargetID)
		buf = appendF32(buf, ev.FromX)
		buf = appendF32(buf, ev.FromZ)
		buf = appendF32(buf, ev.ToX)
		buf = appendF32(buf, ev.ToZ)
		buf = binary.LittleEndian.AppendUint32(buf, uint32(ev.Value))
		buf = appendString(buf, clampStr(ev.Label, MaxEventLabelLen))
	}
	drops := m.Drops
	if len(drops) > MaxLootDrops {
		drops = drops[:MaxLootDrops]
	}
	buf = append(buf, uint8(len(drops)))
	for _, d := range drops {
		buf = binary.LittleEndian.AppendUint32(buf, d.DropID)
		buf = appendF32(buf, d.X)
		buf = appendF32(buf, d.Y)
		buf = appendF32(buf, d.Z)
		buf = appendString(buf, clampStr(d.ItemID, MaxItemIDLen))
		buf = binary.LittleEndian.AppendUint16(buf, d.Count)
		buf = binary.LittleEndian.AppendUint16(buf, d.Gold)
		buf = append(buf, d.Rarity, d.BindKind)
	}
	npcs := m.NPCs
	if len(npcs) > MaxNPCs {
		npcs = npcs[:MaxNPCs]
	}
	buf = append(buf, uint8(len(npcs)))
	for _, n := range npcs {
		buf = append(buf, n.NPCIdx)
		buf = appendF32(buf, n.X)
		buf = appendF32(buf, n.Y)
		buf = appendF32(buf, n.Z)
		buf = appendF32(buf, n.Yaw)
		buf = appendF32(buf, n.MoveSpeed)
		buf = append(buf, n.State)
	}
	return buf
}

// DecodeSnapshot parses an authoritative Snapshot packet.
func DecodeSnapshot(data []byte) (Snapshot, error) {
	if len(data) < 1 {
		return Snapshot{}, ErrTruncated
	}
	if data[0] != MsgSnapshot {
		return Snapshot{}, fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	r := reader{b: data[1:]}
	var out Snapshot
	var err error
	if out.RoomID, err = r.readU64(); err != nil {
		return Snapshot{}, err
	}
	if out.Tick, err = r.readU64(); err != nil {
		return Snapshot{}, err
	}
	if out.Zone, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if out.EncounterIndex, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if out.Difficulty, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if out.EncounterState, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if out.EncounterSec, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	instFlags, err := r.readU8()
	if err != nil {
		return Snapshot{}, err
	}
	out.IsRaid = instFlags&(1<<0) != 0
	if out.RaidBossIdx, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if out.KeystoneLevel, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if out.AffixMask, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}

	b := &out.Boss
	if b.EntityID, err = r.readU32(); err != nil {
		return Snapshot{}, err
	}
	if b.X, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if b.Y, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if b.Z, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if b.Yaw, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if hp, err := r.readU32(); err != nil {
		return Snapshot{}, err
	} else {
		b.HP = int32(hp)
	}
	if maxHP, err := r.readU32(); err != nil {
		return Snapshot{}, err
	} else {
		b.MaxHP = int32(maxHP)
	}
	if b.TargetPeer, err = r.readU32(); err != nil {
		return Snapshot{}, err
	}
	if b.Phase, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if b.Flags, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if b.Element, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if b.CastName, err = r.readString(MaxCastNameLen); err != nil {
		return Snapshot{}, err
	}
	if b.CastProgress, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if b.TelegraphKind, err = r.readU8(); err != nil {
		return Snapshot{}, err
	}
	if b.TelegraphX, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if b.TelegraphZ, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if b.TelegraphRadius, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if b.TelegraphProgress, err = r.readF32(); err != nil {
		return Snapshot{}, err
	}
	if b.EnrageSec, err = r.readU16(); err != nil {
		return Snapshot{}, err
	}
	bbCount, err := r.readU8()
	if err != nil {
		return Snapshot{}, err
	}
	if int(bbCount) > MaxBossBuffs {
		return Snapshot{}, ErrLimitExceed
	}
	if bbCount > 0 {
		b.Buffs = make([]BuffView, bbCount)
		for i := range int(bbCount) {
			if b.Buffs[i].Kind, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if b.Buffs[i].Stacks, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if b.Buffs[i].Flags, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if b.Buffs[i].RemainingSec, err = r.readU16(); err != nil {
				return Snapshot{}, err
			}
		}
	}

	addCount, err := r.readU8()
	if err != nil {
		return Snapshot{}, err
	}
	if int(addCount) > MaxAdds {
		return Snapshot{}, ErrLimitExceed
	}
	if addCount > 0 {
		out.Adds = make([]AddSnapshot, addCount)
		for i := range int(addCount) {
			a := &out.Adds[i]
			if a.EntityID, err = r.readU32(); err != nil {
				return Snapshot{}, err
			}
			if a.Kind, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if a.Element, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if a.Level, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if a.Name, err = r.readString(MaxNameLen); err != nil {
				return Snapshot{}, err
			}
			if a.X, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if a.Y, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if a.Z, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if a.Yaw, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if v, err := r.readU32(); err != nil {
				return Snapshot{}, err
			} else {
				a.HP = int32(v)
			}
			if v, err := r.readU32(); err != nil {
				return Snapshot{}, err
			} else {
				a.MaxHP = int32(v)
			}
			if a.AIState, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if a.CastProgress, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
		}
	}

	count, err := r.readU8()
	if err != nil {
		return Snapshot{}, err
	}
	if int(count) > MaxPlayers {
		return Snapshot{}, ErrLimitExceed
	}
	out.Players = make([]PlayerSnapshot, count)
	for i := range int(count) {
		p := &out.Players[i]
		peer, err := r.readU32()
		if err != nil {
			return Snapshot{}, err
		}
		p.PeerID = netplay.PeerID(peer)
		if p.Name, err = r.readString(MaxNameLen); err != nil {
			return Snapshot{}, err
		}
		if p.Class, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if g, err := r.readU8(); err != nil {
			return Snapshot{}, err
		} else {
			p.Gender = g % 2
		}
		if p.Appearance.HairStyle, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.HairColor, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.EyeColor, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.EyeStyle, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.EyeSize, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.SkinTone, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.OutfitColor, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.BodyScale, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.CosmeticFlags, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Appearance.WeaponSkin, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		p.Appearance = p.Appearance.Normalize()
		if p.X, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if p.Y, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if p.Z, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if p.Yaw, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.HP = int32(v)
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.MaxHP = int32(v)
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.Mana = int32(v)
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.MaxMana = int32(v)
		}
		if p.Stamina, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if p.MaxStamina, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if p.Energy, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if p.ComboStep, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.TargetID, err = r.readU32(); err != nil {
			return Snapshot{}, err
		}
		if p.AllyTarget, err = r.readU32(); err != nil {
			return Snapshot{}, err
		}
		if p.CastingSlot, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.CastProgress, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		for s := range AbilitySlots {
			if p.Cooldowns[s], err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.Threat = int32(v)
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.DamageDone = int32(v)
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.HealingDone = int32(v)
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.Shield = int32(v)
		}
		if p.GCD, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if p.PotionCD, err = r.readF32(); err != nil {
			return Snapshot{}, err
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.DamageTaken = int32(v)
		}
		if v, err := r.readU32(); err != nil {
			return Snapshot{}, err
		} else {
			p.Overhealing = int32(v)
		}
		if p.CritHits, err = r.readU16(); err != nil {
			return Snapshot{}, err
		}
		if p.TotalHits, err = r.readU16(); err != nil {
			return Snapshot{}, err
		}
		if p.ThreatPct, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.CombatFlags, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.Flags, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.GearVisual, err = r.readU16(); err != nil {
			return Snapshot{}, err
		}
		if p.MountID, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		if p.MoveMode, err = r.readU8(); err != nil {
			return Snapshot{}, err
		}
		pbCount, err := r.readU8()
		if err != nil {
			return Snapshot{}, err
		}
		if int(pbCount) > MaxPlayerBuffs {
			return Snapshot{}, ErrLimitExceed
		}
		if pbCount > 0 {
			p.Buffs = make([]BuffView, pbCount)
			for i := range int(pbCount) {
				if p.Buffs[i].Kind, err = r.readU8(); err != nil {
					return Snapshot{}, err
				}
				if p.Buffs[i].Stacks, err = r.readU8(); err != nil {
					return Snapshot{}, err
				}
				if p.Buffs[i].Flags, err = r.readU8(); err != nil {
					return Snapshot{}, err
				}
				if p.Buffs[i].RemainingSec, err = r.readU16(); err != nil {
					return Snapshot{}, err
				}
			}
		}
	}

	evCount, err := r.readU8()
	if err != nil {
		return Snapshot{}, err
	}
	if int(evCount) > MaxEvents {
		return Snapshot{}, ErrLimitExceed
	}
	if evCount > 0 {
		out.Events = make([]CombatEvent, evCount)
		for i := range int(evCount) {
			ev := &out.Events[i]
			if ev.ID, err = r.readU32(); err != nil {
				return Snapshot{}, err
			}
			if ev.Kind, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if ev.SourcePeer, err = r.readU32(); err != nil {
				return Snapshot{}, err
			}
			if ev.TargetID, err = r.readU32(); err != nil {
				return Snapshot{}, err
			}
			if ev.FromX, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if ev.FromZ, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if ev.ToX, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if ev.ToZ, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if v, err := r.readU32(); err != nil {
				return Snapshot{}, err
			} else {
				ev.Value = int32(v)
			}
			if ev.Label, err = r.readString(MaxEventLabelLen); err != nil {
				return Snapshot{}, err
			}
		}
	}

	dropCount, err := r.readU8()
	if err != nil {
		return Snapshot{}, err
	}
	if int(dropCount) > MaxLootDrops {
		return Snapshot{}, ErrLimitExceed
	}
	if dropCount > 0 {
		out.Drops = make([]LootDropSnapshot, dropCount)
		for i := range int(dropCount) {
			d := &out.Drops[i]
			if d.DropID, err = r.readU32(); err != nil {
				return Snapshot{}, err
			}
			if d.X, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if d.Y, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if d.Z, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if d.ItemID, err = r.readString(MaxItemIDLen); err != nil {
				return Snapshot{}, err
			}
			if d.Count, err = r.readU16(); err != nil {
				return Snapshot{}, err
			}
			if d.Gold, err = r.readU16(); err != nil {
				return Snapshot{}, err
			}
			if d.Rarity, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if d.BindKind, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
		}
	}

	npcCount, err := r.readU8()
	if err != nil {
		return Snapshot{}, err
	}
	if int(npcCount) > MaxNPCs {
		return Snapshot{}, ErrLimitExceed
	}
	if npcCount > 0 {
		out.NPCs = make([]NPCSnapshot, npcCount)
		for i := range int(npcCount) {
			n := &out.NPCs[i]
			if n.NPCIdx, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
			if n.X, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if n.Y, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if n.Z, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if n.Yaw, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if n.MoveSpeed, err = r.readF32(); err != nil {
				return Snapshot{}, err
			}
			if n.State, err = r.readU8(); err != nil {
				return Snapshot{}, err
			}
		}
	}

	return out, nil
}

// EncodeCommand serializes a reliable client Command.
func EncodeCommand(c Command) []byte {
	return []byte{MsgCommand, c.Kind, c.Arg}
}

// DecodeCommand parses a client Command packet.
func DecodeCommand(data []byte) (Command, error) {
	if len(data) < 3 {
		return Command{}, ErrTruncated
	}
	if data[0] != MsgCommand {
		return Command{}, fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	return Command{Kind: data[1], Arg: data[2]}, nil
}

// EncodeProfile serializes a character ProfileUpdate packet.
func EncodeProfile(p ProfileUpdate) []byte {
	bag := p.Bag
	if len(bag) > MaxBagItems {
		bag = bag[:MaxBagItems]
	}
	quests := p.Quests
	if len(quests) > MaxQuests {
		quests = quests[:MaxQuests]
	}
	buf := make([]byte, 0, 128+len(bag)*20+len(quests)*48)
	buf = append(buf, MsgProfile)
	buf = binary.LittleEndian.AppendUint16(buf, p.Level)
	buf = binary.LittleEndian.AppendUint32(buf, p.XP)
	buf = binary.LittleEndian.AppendUint32(buf, p.NextXP)
	buf = binary.LittleEndian.AppendUint32(buf, p.Clears)
	buf = binary.LittleEndian.AppendUint32(buf, p.Gold)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(p.BonusHP))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(p.BonusPower))
	buf = appendF32(buf, p.BonusSpeed)
	for i := range EquipSlots {
		buf = appendString(buf, clampStr(p.Equipped[i], MaxItemIDLen))
	}
	for i := range EquipSlots {
		buf = append(buf, p.Enhance[i])
	}
	for i := range EquipSlots {
		buf = append(buf, p.Enchants[i])
	}
	for i := range EquipSlots {
		buf = append(buf, p.Gems[i])
	}
	buf = append(buf, p.BonusCritPct, p.BonusCDRPct, p.BonusReactionPct)
	buf = append(buf, p.TalentPoints)
	for i := range 6 {
		buf = append(buf, p.TalentRanks[i])
	}
	buf = binary.LittleEndian.AppendUint16(buf, p.OpenedChestMask)
	buf = binary.LittleEndian.AppendUint16(buf, p.WaypointMask)
	buf = binary.LittleEndian.AppendUint16(buf, p.OculiMask)
	for i := range AbilitySlots {
		buf = append(buf, p.SkillRanks[i])
	}
	buf = append(buf, uint8(len(bag)))
	for _, item := range bag {
		buf = append(buf, item.Slot)
		buf = appendString(buf, clampStr(item.ItemID, MaxItemIDLen))
		buf = binary.LittleEndian.AppendUint16(buf, item.Count)
		buf = append(buf, item.Flags)
	}
	buf = append(buf, uint8(len(quests)))
	for _, q := range quests {
		buf = appendString(buf, clampStr(q.ID, MaxItemIDLen))
		buf = append(buf, q.Category)
		buf = appendString(buf, clampStr(q.Title, MaxQuestTextLen))
		buf = appendString(buf, clampStr(q.Summary, MaxQuestTextLen))
		buf = append(buf, q.State)
		var qFlags uint8
		if q.Completed {
			qFlags |= 1 << 0
		}
		if q.Tracked {
			qFlags |= 1 << 1
		}
		buf = append(buf, qFlags)
	}
	buf = appendString(buf, clampStr(p.LastNotice, MaxNoticeLen))
	buf = binary.LittleEndian.AppendUint16(buf, p.UnlockedOutfits)
	for w := range 3 {
		for d := range 3 {
			buf = binary.LittleEndian.AppendUint16(buf, p.WingClears[w][d])
		}
	}
	for w := range 3 {
		for d := range 3 {
			buf = binary.LittleEndian.AppendUint16(buf, p.WingBestSec[w][d])
		}
	}
	if p.LastClear == nil {
		buf = append(buf, 0)
	} else {
		lc := p.LastClear
		drops := lc.Drops
		if len(drops) > 12 {
			drops = drops[:12]
		}
		flag := uint8(1)
		if lc.NewBest {
			flag |= 2
		}
		if lc.RandomBonus {
			flag |= 4
		}
		buf = append(buf, flag, lc.Wing, lc.Difficulty)
		buf = binary.LittleEndian.AppendUint16(buf, lc.ClearSec)
		buf = binary.LittleEndian.AppendUint32(buf, lc.GoldGained)
		buf = binary.LittleEndian.AppendUint32(buf, lc.XPGained)
		if lc.RandomBonus {
			buf = binary.LittleEndian.AppendUint16(buf, lc.RandomGold)
			buf = binary.LittleEndian.AppendUint16(buf, lc.RandomXP)
			buf = append(buf, lc.RandomShards)
		}
		buf = append(buf, uint8(len(drops)))
		for _, dr := range drops {
			buf = appendString(buf, clampStr(dr.ItemID, MaxItemIDLen))
			buf = binary.LittleEndian.AppendUint16(buf, dr.Count)
		}
	}
	if p.Guild == nil || p.Guild.Name == "" {
		buf = append(buf, 0)
	} else {
		g := p.Guild
		gFlag := uint8(1)
		if g.CheckedInToday {
			gFlag |= 2
		}
		buf = append(buf, gFlag)
		buf = appendString(buf, clampStr(g.Name, 64))
		buf = appendString(buf, clampStr(g.Tag, 16))
		buf = appendString(buf, clampStr(g.Notice, 255))
		buf = append(buf, g.Rank)
		buf = binary.LittleEndian.AppendUint16(buf, g.Level)
		buf = binary.LittleEndian.AppendUint32(buf, g.XP)
		buf = binary.LittleEndian.AppendUint32(buf, g.NextXP)
		buf = binary.LittleEndian.AppendUint32(buf, g.Funds)
		buf = binary.LittleEndian.AppendUint32(buf, g.Contrib)
		buf = binary.LittleEndian.AppendUint16(buf, g.CheckInCount)
		buf = append(buf, g.PerkLevels[:]...)
	}
	friends := p.Friends
	if len(friends) > 24 {
		friends = friends[:24]
	}
	reqs := p.FriendRequests
	if len(reqs) > 8 {
		reqs = reqs[:8]
	}
	buf = binary.LittleEndian.AppendUint32(buf, p.FriendAffinityTotal)
	buf = append(buf, uint8(len(friends)))
	for _, f := range friends {
		buf = appendString(buf, clampStr(f.Name, 48))
		buf = append(buf, f.Class)
		buf = binary.LittleEndian.AppendUint16(buf, f.Level)
		buf = appendString(buf, clampStr(f.Zone, 48))
		buf = binary.LittleEndian.AppendUint16(buf, f.Affinity)
		var flags uint8
		if f.Online {
			flags |= 1 << 0
		}
		if f.GiftedToday {
			flags |= 1 << 1
		}
		if f.GiftPending {
			flags |= 1 << 2
		}
		if f.Blocked {
			flags |= 1 << 3
		}
		buf = append(buf, flags)
	}
	buf = append(buf, uint8(len(reqs)))
	for _, rq := range reqs {
		buf = appendString(buf, clampStr(rq.Name, 48))
		buf = append(buf, rq.Class)
		buf = binary.LittleEndian.AppendUint16(buf, rq.Level)
		buf = appendString(buf, clampStr(rq.Message, 160))
	}
	if p.Party == nil || p.Party.Name == "" {
		buf = append(buf, 0)
	} else {
		pv := p.Party
		pFlag := uint8(1)
		if pv.ReadyCheck {
			pFlag |= 2
		}
		if pv.HasTrinity {
			pFlag |= 4
		}
		if pv.CrossRealm {
			pFlag |= 8
		}
		if pv.IsRaid {
			pFlag |= 16
		}
		if pv.ListedCrossRealm {
			pFlag |= 32
		}
		members := pv.Members
		if len(members) > 9 {
			members = members[:9]
		}
		buf = append(buf, pFlag)
		buf = appendString(buf, clampStr(pv.Name, 64))
		buf = appendString(buf, clampStr(pv.Realm, 32))
		buf = append(buf, pv.TargetWing, pv.TargetDiff, pv.LootMode, uint8(len(members)))
		for _, m := range members {
			buf = appendString(buf, clampStr(m.Name, 48))
			buf = appendString(buf, clampStr(m.Realm, 32))
			buf = append(buf, m.Class)
			buf = binary.LittleEndian.AppendUint16(buf, m.Level)
			rdy := uint8(0)
			if m.Ready {
				rdy = 1
			}
			buf = append(buf, rdy)
		}
	}
	buf = binary.LittleEndian.AppendUint16(buf, p.RandomClears)
	dailyFlag := uint8(0)
	if p.DailyRandomClaimed {
		dailyFlag = 1
	}
	buf = append(buf, dailyFlag)
	buf = binary.LittleEndian.AppendUint16(buf, p.UnlockedMounts)
	buf = append(buf, p.SelectedMount)
	if p.Queue == nil || p.Queue.State == QueueStateIdle {
		buf = append(buf, 0)
	} else {
		qv := p.Queue
		qFlag := uint8(1)
		if qv.Random {
			qFlag |= 2
		}
		if qv.IsRaid {
			qFlag |= 4
		}
		if qv.CrossRealm {
			qFlag |= 8
		}
		matched := qv.Matched
		if len(matched) > 9 {
			matched = matched[:9]
		}
		buf = append(buf, qFlag, qv.State, qv.Wing, qv.Difficulty, qv.RoleMask, qv.AssignedRole)
		buf = binary.LittleEndian.AppendUint16(buf, qv.ElapsedSec)
		buf = append(buf, qv.ReadyLeftSec, qv.TanksFound, qv.HealersFound, qv.DPSFound, qv.CallToArms)
		buf = binary.LittleEndian.AppendUint16(buf, qv.BonusGold)
		buf = binary.LittleEndian.AppendUint16(buf, qv.BonusXP)
		buf = append(buf, qv.BonusShards, uint8(len(matched)))
		for _, m := range matched {
			buf = appendString(buf, clampStr(m.Name, 48))
			buf = appendString(buf, clampStr(m.Realm, 32))
			buf = append(buf, m.Class)
			buf = binary.LittleEndian.AppendUint16(buf, m.Level)
			rdy := uint8(0)
			if m.Ready {
				rdy = 1
			}
			buf = append(buf, rdy)
		}
	}
	bank := p.Bank
	if len(bank) > MaxBankItems {
		bank = bank[:MaxBankItems]
	}
	buf = append(buf, uint8(len(bank)))
	for _, item := range bank {
		buf = append(buf, item.Slot)
		buf = appendString(buf, clampStr(item.ItemID, MaxItemIDLen))
		buf = binary.LittleEndian.AppendUint16(buf, item.Count)
		buf = append(buf, item.Flags)
	}
	buf = binary.LittleEndian.AppendUint32(buf, p.BankGold)
	buyback := p.Buyback
	if len(buyback) > MaxBuybackItems {
		buyback = buyback[:MaxBuybackItems]
	}
	buf = append(buf, uint8(len(buyback)))
	for _, bb := range buyback {
		buf = appendString(buf, clampStr(bb.ItemID, MaxItemIDLen))
		buf = binary.LittleEndian.AppendUint16(buf, bb.Count)
		buf = binary.LittleEndian.AppendUint16(buf, bb.Price)
	}
	dailyBonusFlag := uint8(0)
	if p.DailyBonusClaimed {
		dailyBonusFlag = 1
	}
	buf = append(buf, dailyBonusFlag)
	if p.InstanceProgress == nil {
		buf = append(buf, 0)
	} else {
		ip := p.InstanceProgress
		ipFlag := uint8(1)
		if ip.RaidChestClaimed {
			ipFlag |= 2
		}
		if ip.DungeonVaultClaimed {
			ipFlag |= 4
		}
		buf = append(buf, ipFlag)
		for i := range 3 {
			buf = binary.LittleEndian.AppendUint16(buf, ip.WingClearsMPlus[i])
		}
		for i := range 3 {
			buf = binary.LittleEndian.AppendUint16(buf, ip.WingBestMPlus[i])
		}
		buf = append(buf, ip.RaidBossMask[:]...)
		for i := range 4 {
			buf = binary.LittleEndian.AppendUint16(buf, ip.RaidClears[i])
		}
		buf = binary.LittleEndian.AppendUint32(buf, ip.RaidLockoutID)
		buf = append(buf, ip.SelectedKeyLevel, ip.BestKeyLevel, ip.WeeklyClears)
	}
	if p.Economy == nil {
		buf = append(buf, 0)
	} else {
		ec := p.Economy
		ecFlag := uint8(1)
		if ec.Trade != nil {
			ecFlag |= 2
		}
		buf = append(buf, ecFlag)
		buf = binary.LittleEndian.AppendUint32(buf, ec.Crystals)
		buf = binary.LittleEndian.AppendUint32(buf, ec.Valor)
		buf = binary.LittleEndian.AppendUint32(buf, ec.Honor)
		ah := ec.Auctions
		if len(ah) > MaxAuctionListings {
			ah = ah[:MaxAuctionListings]
		}
		buf = append(buf, uint8(len(ah)))
		for _, a := range ah {
			buf = binary.LittleEndian.AppendUint16(buf, a.ID)
			buf = appendString(buf, clampStr(a.ItemID, MaxItemIDLen))
			buf = binary.LittleEndian.AppendUint16(buf, a.Count)
			buf = appendString(buf, clampStr(a.Seller, MaxNameLen))
			buf = appendString(buf, clampStr(a.Realm, MaxNameLen))
			buf = binary.LittleEndian.AppendUint32(buf, a.Bid)
			buf = binary.LittleEndian.AppendUint32(buf, a.Buyout)
			buf = appendString(buf, clampStr(a.HighestBidder, MaxNameLen))
			aFlags := a.HoursLeft & 0x7F
			if a.IsMine {
				aFlags |= 0x80
			}
			buf = append(buf, aFlags)
		}
		mails := ec.Mails
		if len(mails) > MaxMailItems {
			mails = mails[:MaxMailItems]
		}
		buf = append(buf, uint8(len(mails)))
		for _, m := range mails {
			buf = binary.LittleEndian.AppendUint16(buf, m.ID)
			buf = appendString(buf, clampStr(m.Sender, MaxNameLen))
			buf = appendString(buf, clampStr(m.Date, 16))
			buf = appendString(buf, clampStr(m.Subject, MaxMailSubjectLen))
			buf = appendString(buf, clampStr(m.Body, MaxMailBodyLen))
			buf = binary.LittleEndian.AppendUint32(buf, m.Gold)
			buf = binary.LittleEndian.AppendUint16(buf, m.Crystals)
			buf = appendString(buf, clampStr(m.ItemID, MaxItemIDLen))
			buf = binary.LittleEndian.AppendUint16(buf, m.ItemCount)
			buf = binary.LittleEndian.AppendUint32(buf, m.CODGold)
			mFlag := uint8(0)
			if m.Read {
				mFlag |= 1
			}
			if m.Claimed {
				mFlag |= 2
			}
			buf = append(buf, mFlag)
		}
		if ec.Trade != nil {
			tr := ec.Trade
			buf = appendString(buf, clampStr(tr.PartnerName, MaxNameLen))
			buf = appendString(buf, clampStr(tr.PartnerRealm, MaxNameLen))
			buf = binary.LittleEndian.AppendUint32(buf, tr.MyGold)
			buf = binary.LittleEndian.AppendUint32(buf, tr.PartnerGold)
			tFlag := uint8(0)
			if tr.MyLocked {
				tFlag |= 1
			}
			if tr.PartnerLocked {
				tFlag |= 2
			}
			buf = append(buf, tFlag)
			myIt := tr.MyItems
			if len(myIt) > MaxTradeItems {
				myIt = myIt[:MaxTradeItems]
			}
			buf = append(buf, uint8(len(myIt)))
			for _, it := range myIt {
				buf = append(buf, it.BagSlot)
				buf = appendString(buf, clampStr(it.ItemID, MaxItemIDLen))
				buf = binary.LittleEndian.AppendUint16(buf, it.Count)
			}
			pIt := tr.PartnerItems
			if len(pIt) > MaxTradeItems {
				pIt = pIt[:MaxTradeItems]
			}
			buf = append(buf, uint8(len(pIt)))
			for _, it := range pIt {
				buf = append(buf, it.BagSlot)
				buf = appendString(buf, clampStr(it.ItemID, MaxItemIDLen))
				buf = binary.LittleEndian.AppendUint16(buf, it.Count)
			}
		}
	}
	if p.Professions == nil {
		buf = append(buf, 0)
	} else {
		pr := p.Professions
		buf = append(buf, 1)
		for i := range 6 {
			buf = binary.LittleEndian.AppendUint16(buf, pr.Levels[i])
		}
		for i := range 6 {
			buf = binary.LittleEndian.AppendUint16(buf, pr.XPs[i])
		}
		buf = binary.LittleEndian.AppendUint16(buf, pr.GatheredMask)
		buf = binary.LittleEndian.AppendUint32(buf, pr.TotalGathered)
		buf = binary.LittleEndian.AppendUint32(buf, pr.TotalCrafted)
	}
	return buf
}

// DecodeProfile parses a ProfileUpdate packet.
func DecodeProfile(data []byte) (ProfileUpdate, error) {
	if len(data) < 1 {
		return ProfileUpdate{}, ErrTruncated
	}
	if data[0] != MsgProfile {
		return ProfileUpdate{}, fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	r := reader{b: data[1:]}
	var out ProfileUpdate
	var err error
	if out.Level, err = r.readU16(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.XP, err = r.readU32(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.NextXP, err = r.readU32(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.Clears, err = r.readU32(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.Gold, err = r.readU32(); err != nil {
		return ProfileUpdate{}, err
	}
	if v, err := r.readU32(); err != nil {
		return ProfileUpdate{}, err
	} else {
		out.BonusHP = int32(v)
	}
	if v, err := r.readU32(); err != nil {
		return ProfileUpdate{}, err
	} else {
		out.BonusPower = int32(v)
	}
	if out.BonusSpeed, err = r.readF32(); err != nil {
		return ProfileUpdate{}, err
	}
	for i := range EquipSlots {
		if out.Equipped[i], err = r.readString(MaxItemIDLen); err != nil {
			return ProfileUpdate{}, err
		}
	}
	for i := range EquipSlots {
		if out.Enhance[i], err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
	}
	for i := range EquipSlots {
		if out.Enchants[i], err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
	}
	for i := range EquipSlots {
		if out.Gems[i], err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
	}
	if out.BonusCritPct, err = r.readU8(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.BonusCDRPct, err = r.readU8(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.BonusReactionPct, err = r.readU8(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.TalentPoints, err = r.readU8(); err != nil {
		return ProfileUpdate{}, err
	}
	for i := range 6 {
		if out.TalentRanks[i], err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
	}
	if out.OpenedChestMask, err = r.readU16(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.WaypointMask, err = r.readU16(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.OculiMask, err = r.readU16(); err != nil {
		return ProfileUpdate{}, err
	}
	for i := range AbilitySlots {
		if out.SkillRanks[i], err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
	}
	bagCount, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if int(bagCount) > MaxBagItems {
		return ProfileUpdate{}, ErrLimitExceed
	}
	if bagCount > 0 {
		out.Bag = make([]BagItemView, bagCount)
		for i := range int(bagCount) {
			if out.Bag[i].Slot, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Bag[i].ItemID, err = r.readString(MaxItemIDLen); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Bag[i].Count, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Bag[i].Flags, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
		}
	}
	qCount, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if int(qCount) > MaxQuests {
		return ProfileUpdate{}, ErrLimitExceed
	}
	if qCount > 0 {
		out.Quests = make([]QuestView, qCount)
		for i := range int(qCount) {
			if out.Quests[i].ID, err = r.readString(MaxItemIDLen); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Quests[i].Category, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Quests[i].Title, err = r.readString(MaxQuestTextLen); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Quests[i].Summary, err = r.readString(MaxQuestTextLen); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Quests[i].State, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			flag, err := r.readU8()
			if err != nil {
				return ProfileUpdate{}, err
			}
			out.Quests[i].Completed = flag&(1<<0) != 0
			out.Quests[i].Tracked = flag&(1<<1) != 0
		}
	}
	if out.LastNotice, err = r.readString(MaxNoticeLen); err != nil {
		return ProfileUpdate{}, err
	}
	if out.UnlockedOutfits, err = r.readU16(); err != nil {
		return ProfileUpdate{}, err
	}
	for w := range 3 {
		for d := range 3 {
			if out.WingClears[w][d], err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
		}
	}
	for w := range 3 {
		for d := range 3 {
			if out.WingBestSec[w][d], err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
		}
	}
	clearFlag, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if clearFlag&1 != 0 {
		lc := &DungeonClearView{
			NewBest:     clearFlag&2 != 0,
			RandomBonus: clearFlag&4 != 0,
		}
		if lc.Wing, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if lc.Difficulty, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if lc.ClearSec, err = r.readU16(); err != nil {
			return ProfileUpdate{}, err
		}
		if lc.GoldGained, err = r.readU32(); err != nil {
			return ProfileUpdate{}, err
		}
		if lc.XPGained, err = r.readU32(); err != nil {
			return ProfileUpdate{}, err
		}
		if lc.RandomBonus {
			if lc.RandomGold, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if lc.RandomXP, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if lc.RandomShards, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
		}
		dc, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if dc > 12 {
			return ProfileUpdate{}, ErrLimitExceed
		}
		if dc > 0 {
			lc.Drops = make([]BagItemView, dc)
			for i := range int(dc) {
				if lc.Drops[i].ItemID, err = r.readString(MaxItemIDLen); err != nil {
					return ProfileUpdate{}, err
				}
				if lc.Drops[i].Count, err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
			}
		}
		out.LastClear = lc
	}
	gFlag, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if gFlag&1 != 0 {
		gv := &GuildView{CheckedInToday: gFlag&2 != 0}
		if gv.Name, err = r.readString(64); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.Tag, err = r.readString(16); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.Notice, err = r.readString(255); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.Rank, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.Level, err = r.readU16(); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.XP, err = r.readU32(); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.NextXP, err = r.readU32(); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.Funds, err = r.readU32(); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.Contrib, err = r.readU32(); err != nil {
			return ProfileUpdate{}, err
		}
		if gv.CheckInCount, err = r.readU16(); err != nil {
			return ProfileUpdate{}, err
		}
		for i := range 4 {
			if gv.PerkLevels[i], err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
		}
		out.Guild = gv
	}
	if out.FriendAffinityTotal, err = r.readU32(); err != nil {
		return ProfileUpdate{}, err
	}
	fc, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if fc > 24 {
		return ProfileUpdate{}, ErrLimitExceed
	}
	if fc > 0 {
		out.Friends = make([]FriendView, fc)
		for i := range int(fc) {
			if out.Friends[i].Name, err = r.readString(48); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Friends[i].Class, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Friends[i].Level, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Friends[i].Zone, err = r.readString(48); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Friends[i].Affinity, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			flags, err := r.readU8()
			if err != nil {
				return ProfileUpdate{}, err
			}
			out.Friends[i].Online = flags&(1<<0) != 0
			out.Friends[i].GiftedToday = flags&(1<<1) != 0
			out.Friends[i].GiftPending = flags&(1<<2) != 0
			out.Friends[i].Blocked = flags&(1<<3) != 0
		}
	}
	rc, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if rc > 8 {
		return ProfileUpdate{}, ErrLimitExceed
	}
	if rc > 0 {
		out.FriendRequests = make([]FriendRequestView, rc)
		for i := range int(rc) {
			if out.FriendRequests[i].Name, err = r.readString(48); err != nil {
				return ProfileUpdate{}, err
			}
			if out.FriendRequests[i].Class, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.FriendRequests[i].Level, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.FriendRequests[i].Message, err = r.readString(160); err != nil {
				return ProfileUpdate{}, err
			}
		}
	}
	pFlag, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if pFlag&1 != 0 {
		pv := &PartyView{
			ReadyCheck:       pFlag&2 != 0,
			HasTrinity:       pFlag&4 != 0,
			CrossRealm:       pFlag&8 != 0,
			IsRaid:           pFlag&16 != 0,
			ListedCrossRealm: pFlag&32 != 0,
		}
		if pv.Name, err = r.readString(64); err != nil {
			return ProfileUpdate{}, err
		}
		if pv.Realm, err = r.readString(32); err != nil {
			return ProfileUpdate{}, err
		}
		if pv.TargetWing, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if pv.TargetDiff, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if pv.LootMode, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		mc, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if mc > 9 {
			return ProfileUpdate{}, ErrLimitExceed
		}
		if mc > 0 {
			pv.Members = make([]PartyMemberView, mc)
			for i := range int(mc) {
				if pv.Members[i].Name, err = r.readString(48); err != nil {
					return ProfileUpdate{}, err
				}
				if pv.Members[i].Realm, err = r.readString(32); err != nil {
					return ProfileUpdate{}, err
				}
				if pv.Members[i].Class, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
				if pv.Members[i].Level, err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
				rdy, err := r.readU8()
				if err != nil {
					return ProfileUpdate{}, err
				}
				pv.Members[i].Ready = rdy != 0
			}
		}
		out.Party = pv
	}
	if out.RandomClears, err = r.readU16(); err != nil {
		return ProfileUpdate{}, err
	}
	dailyFlag, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	out.DailyRandomClaimed = dailyFlag != 0
	if out.UnlockedMounts, err = r.readU16(); err != nil {
		return ProfileUpdate{}, err
	}
	if out.SelectedMount, err = r.readU8(); err != nil {
		return ProfileUpdate{}, err
	}
	qFlag, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if qFlag&1 != 0 {
		qv := &DungeonQueueView{
			Random:     qFlag&2 != 0,
			IsRaid:     qFlag&4 != 0,
			CrossRealm: qFlag&8 != 0,
		}
		if qv.State, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.Wing, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.Difficulty, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.RoleMask, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.AssignedRole, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.ElapsedSec, err = r.readU16(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.ReadyLeftSec, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.TanksFound, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.HealersFound, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.DPSFound, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.CallToArms, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.BonusGold, err = r.readU16(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.BonusXP, err = r.readU16(); err != nil {
			return ProfileUpdate{}, err
		}
		if qv.BonusShards, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		mc, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if mc > 9 {
			return ProfileUpdate{}, ErrLimitExceed
		}
		if mc > 0 {
			qv.Matched = make([]PartyMemberView, mc)
			for i := range int(mc) {
				if qv.Matched[i].Name, err = r.readString(48); err != nil {
					return ProfileUpdate{}, err
				}
				if qv.Matched[i].Realm, err = r.readString(32); err != nil {
					return ProfileUpdate{}, err
				}
				if qv.Matched[i].Class, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
				if qv.Matched[i].Level, err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
				rdy, err := r.readU8()
				if err != nil {
					return ProfileUpdate{}, err
				}
				qv.Matched[i].Ready = rdy != 0
			}
		}
		out.Queue = qv
	}
	bankCount, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if int(bankCount) > MaxBankItems {
		return ProfileUpdate{}, ErrLimitExceed
	}
	if bankCount > 0 {
		out.Bank = make([]BagItemView, bankCount)
		for i := range int(bankCount) {
			if out.Bank[i].Slot, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Bank[i].ItemID, err = r.readString(MaxItemIDLen); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Bank[i].Count, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Bank[i].Flags, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
		}
	}
	if out.BankGold, err = r.readU32(); err != nil {
		return ProfileUpdate{}, err
	}
	bbCount, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if int(bbCount) > MaxBuybackItems {
		return ProfileUpdate{}, ErrLimitExceed
	}
	if bbCount > 0 {
		out.Buyback = make([]BuybackView, bbCount)
		for i := range int(bbCount) {
			if out.Buyback[i].ItemID, err = r.readString(MaxItemIDLen); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Buyback[i].Count, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if out.Buyback[i].Price, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
		}
	}
	dailyBonusFlag, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	out.DailyBonusClaimed = dailyBonusFlag != 0
	ipFlag, err := r.readU8()
	if err != nil {
		return ProfileUpdate{}, err
	}
	if ipFlag&1 != 0 {
		ip := &InstanceProgressView{
			RaidChestClaimed:    ipFlag&2 != 0,
			DungeonVaultClaimed: ipFlag&4 != 0,
		}
		for i := range 3 {
			if ip.WingClearsMPlus[i], err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
		}
		for i := range 3 {
			if ip.WingBestMPlus[i], err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
		}
		for i := range 4 {
			if ip.RaidBossMask[i], err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
		}
		for i := range 4 {
			if ip.RaidClears[i], err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
		}
		if ip.RaidLockoutID, err = r.readU32(); err != nil {
			return ProfileUpdate{}, err
		}
		if ip.SelectedKeyLevel, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if ip.BestKeyLevel, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if ip.WeeklyClears, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		out.InstanceProgress = ip
	}
	if len(r.b) > 0 {
		ecFlag, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if ecFlag&1 != 0 {
			ec := &EconomyView{}
			if ec.Crystals, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if ec.Valor, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if ec.Honor, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			ahCount, err := r.readU8()
			if err != nil {
				return ProfileUpdate{}, err
			}
			if int(ahCount) > MaxAuctionListings {
				return ProfileUpdate{}, ErrLimitExceed
			}
			if ahCount > 0 {
				ec.Auctions = make([]AuctionListingView, ahCount)
				for i := range int(ahCount) {
					var a AuctionListingView
					if a.ID, err = r.readU16(); err != nil {
						return ProfileUpdate{}, err
					}
					if a.ItemID, err = r.readString(MaxItemIDLen); err != nil {
						return ProfileUpdate{}, err
					}
					if a.Count, err = r.readU16(); err != nil {
						return ProfileUpdate{}, err
					}
					if a.Seller, err = r.readString(MaxNameLen); err != nil {
						return ProfileUpdate{}, err
					}
					if a.Realm, err = r.readString(MaxNameLen); err != nil {
						return ProfileUpdate{}, err
					}
					if a.Bid, err = r.readU32(); err != nil {
						return ProfileUpdate{}, err
					}
					if a.Buyout, err = r.readU32(); err != nil {
						return ProfileUpdate{}, err
					}
					if a.HighestBidder, err = r.readString(MaxNameLen); err != nil {
						return ProfileUpdate{}, err
					}
					aFlags, err := r.readU8()
					if err != nil {
						return ProfileUpdate{}, err
					}
					a.HoursLeft = aFlags & 0x7F
					a.IsMine = aFlags&0x80 != 0
					ec.Auctions[i] = a
				}
			}
			mailCount, err := r.readU8()
			if err != nil {
				return ProfileUpdate{}, err
			}
			if int(mailCount) > MaxMailItems {
				return ProfileUpdate{}, ErrLimitExceed
			}
			if mailCount > 0 {
				ec.Mails = make([]MailView, mailCount)
				for i := range int(mailCount) {
					var m MailView
					if m.ID, err = r.readU16(); err != nil {
						return ProfileUpdate{}, err
					}
					if m.Sender, err = r.readString(MaxNameLen); err != nil {
						return ProfileUpdate{}, err
					}
					if m.Date, err = r.readString(16); err != nil {
						return ProfileUpdate{}, err
					}
					if m.Subject, err = r.readString(MaxMailSubjectLen); err != nil {
						return ProfileUpdate{}, err
					}
					if m.Body, err = r.readString(MaxMailBodyLen); err != nil {
						return ProfileUpdate{}, err
					}
					if m.Gold, err = r.readU32(); err != nil {
						return ProfileUpdate{}, err
					}
					if m.Crystals, err = r.readU16(); err != nil {
						return ProfileUpdate{}, err
					}
					if m.ItemID, err = r.readString(MaxItemIDLen); err != nil {
						return ProfileUpdate{}, err
					}
					if m.ItemCount, err = r.readU16(); err != nil {
						return ProfileUpdate{}, err
					}
					if m.CODGold, err = r.readU32(); err != nil {
						return ProfileUpdate{}, err
					}
					mFlag, err := r.readU8()
					if err != nil {
						return ProfileUpdate{}, err
					}
					m.Read = mFlag&1 != 0
					m.Claimed = mFlag&2 != 0
					ec.Mails[i] = m
				}
			}
			if ecFlag&2 != 0 {
				tr := &TradeView{}
				if tr.PartnerName, err = r.readString(MaxNameLen); err != nil {
					return ProfileUpdate{}, err
				}
				if tr.PartnerRealm, err = r.readString(MaxNameLen); err != nil {
					return ProfileUpdate{}, err
				}
				if tr.MyGold, err = r.readU32(); err != nil {
					return ProfileUpdate{}, err
				}
				if tr.PartnerGold, err = r.readU32(); err != nil {
					return ProfileUpdate{}, err
				}
				tFlag, err := r.readU8()
				if err != nil {
					return ProfileUpdate{}, err
				}
				tr.MyLocked = tFlag&1 != 0
				tr.PartnerLocked = tFlag&2 != 0
				myCnt, err := r.readU8()
				if err != nil {
					return ProfileUpdate{}, err
				}
				if int(myCnt) > MaxTradeItems {
					return ProfileUpdate{}, ErrLimitExceed
				}
				if myCnt > 0 {
					tr.MyItems = make([]TradeItemView, myCnt)
					for i := range int(myCnt) {
						if tr.MyItems[i].BagSlot, err = r.readU8(); err != nil {
							return ProfileUpdate{}, err
						}
						if tr.MyItems[i].ItemID, err = r.readString(MaxItemIDLen); err != nil {
							return ProfileUpdate{}, err
						}
						if tr.MyItems[i].Count, err = r.readU16(); err != nil {
							return ProfileUpdate{}, err
						}
					}
				}
				pCnt, err := r.readU8()
				if err != nil {
					return ProfileUpdate{}, err
				}
				if int(pCnt) > MaxTradeItems {
					return ProfileUpdate{}, ErrLimitExceed
				}
				if pCnt > 0 {
					tr.PartnerItems = make([]TradeItemView, pCnt)
					for i := range int(pCnt) {
						if tr.PartnerItems[i].BagSlot, err = r.readU8(); err != nil {
							return ProfileUpdate{}, err
						}
						if tr.PartnerItems[i].ItemID, err = r.readString(MaxItemIDLen); err != nil {
							return ProfileUpdate{}, err
						}
						if tr.PartnerItems[i].Count, err = r.readU16(); err != nil {
							return ProfileUpdate{}, err
						}
					}
				}
				ec.Trade = tr
			}
			out.Economy = ec
		}
	}
	if len(r.b) > 0 {
		prFlag, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if prFlag != 0 {
			pr := &ProfessionView{}
			for i := range 6 {
				if pr.Levels[i], err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			for i := range 6 {
				if pr.XPs[i], err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			if pr.GatheredMask, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if pr.TotalGathered, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if pr.TotalCrafted, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			out.Professions = pr
		}
	}
	return out, nil
}

// ChatMessage carries a room-scoped party chat message or server command output (e.g. /roll).
type ChatMessage struct {
	Sender string
	Text   string
	System bool
}

// EncodeChat serializes a ChatMessage packet.
func EncodeChat(m ChatMessage) []byte {
	sender := clampStr(m.Sender, MaxNameLen)
	text := clampStr(m.Text, MaxChatLen)
	buf := make([]byte, 0, 4+len(sender)+len(text))
	buf = append(buf, MsgChat)
	if m.System {
		buf = append(buf, 1)
	} else {
		buf = append(buf, 0)
	}
	buf = appendString(buf, sender)
	buf = appendString(buf, text)
	return buf
}

// DecodeChat parses a ChatMessage packet.
func DecodeChat(b []byte) (ChatMessage, error) {
	if len(b) < 2 {
		return ChatMessage{}, ErrTruncated
	}
	if b[0] != MsgChat {
		return ChatMessage{}, fmt.Errorf("%w: got %d want %d", ErrBadMessage, b[0], MsgChat)
	}
	r := reader{b: b[1:]}
	sysFlag, err := r.readU8()
	if err != nil {
		return ChatMessage{}, err
	}
	sender, err := r.readString(MaxNameLen)
	if err != nil {
		return ChatMessage{}, err
	}
	text, err := r.readString(MaxChatLen)
	if err != nil {
		return ChatMessage{}, err
	}
	return ChatMessage{
		Sender: sender,
		Text:   text,
		System: sysFlag != 0,
	}, nil
}

// RoomSummary describes one active server room returned in a MsgRoomList reply.
type RoomSummary struct {
	RoomID   uint64
	Tag      string
	Members  uint8
	Capacity uint8
}

// EncodeRoomList serializes a room list request (empty slice) or response.
func EncodeRoomList(rooms []RoomSummary) []byte {
	if len(rooms) > MaxRoomsList {
		rooms = rooms[:MaxRoomsList]
	}
	buf := make([]byte, 0, 2+len(rooms)*24)
	buf = append(buf, MsgRoomList, uint8(len(rooms)))
	for _, rm := range rooms {
		buf = binary.LittleEndian.AppendUint64(buf, rm.RoomID)
		buf = appendString(buf, clampStr(rm.Tag, MaxRoomLen))
		buf = append(buf, rm.Members, rm.Capacity)
	}
	return buf
}

// DecodeRoomList parses a MsgRoomList packet.
func DecodeRoomList(b []byte) ([]RoomSummary, error) {
	if len(b) < 2 {
		return nil, ErrTruncated
	}
	if b[0] != MsgRoomList {
		return nil, fmt.Errorf("%w: got %d want %d", ErrBadMessage, b[0], MsgRoomList)
	}
	r := reader{b: b[1:]}
	n, err := r.readU8()
	if err != nil {
		return nil, err
	}
	if int(n) > MaxRoomsList {
		return nil, ErrLimitExceed
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]RoomSummary, n)
	for i := range int(n) {
		if out[i].RoomID, err = r.readU64(); err != nil {
			return nil, err
		}
		if out[i].Tag, err = r.readString(MaxRoomLen); err != nil {
			return nil, err
		}
		if out[i].Members, err = r.readU8(); err != nil {
			return nil, err
		}
		if out[i].Capacity, err = r.readU8(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func appendF32(dst []byte, v float32) []byte {
	return binary.LittleEndian.AppendUint32(dst, math.Float32bits(v))
}

func appendString(dst []byte, s string) []byte {
	dst = append(dst, uint8(len(s)))
	return append(dst, s...)
}

func clampStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func isFinite(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
}

type reader struct {
	b []byte
}

func (r *reader) readU8() (uint8, error) {
	if len(r.b) < 1 {
		return 0, ErrTruncated
	}
	v := r.b[0]
	r.b = r.b[1:]
	return v, nil
}

func (r *reader) readU16() (uint16, error) {
	if len(r.b) < 2 {
		return 0, ErrTruncated
	}
	v := binary.LittleEndian.Uint16(r.b[:2])
	r.b = r.b[2:]
	return v, nil
}

func (r *reader) readU32() (uint32, error) {
	if len(r.b) < 4 {
		return 0, ErrTruncated
	}
	v := binary.LittleEndian.Uint32(r.b[:4])
	r.b = r.b[4:]
	return v, nil
}

func (r *reader) readU64() (uint64, error) {
	if len(r.b) < 8 {
		return 0, ErrTruncated
	}
	v := binary.LittleEndian.Uint64(r.b[:8])
	r.b = r.b[8:]
	return v, nil
}

func (r *reader) readF32() (float32, error) {
	u, err := r.readU32()
	if err != nil {
		return 0, err
	}
	f := math.Float32frombits(u)
	if !isFinite(f) {
		return 0, ErrInvalidFloat
	}
	return f, nil
}

func (r *reader) readString(maxLen int) (string, error) {
	n, err := r.readU8()
	if err != nil {
		return "", err
	}
	if int(n) > maxLen {
		return "", ErrLimitExceed
	}
	if len(r.b) < int(n) {
		return "", ErrTruncated
	}
	s := string(r.b[:n])
	r.b = r.b[n:]
	return s, nil
}
