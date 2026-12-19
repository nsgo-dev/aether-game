// Package protocol defines the binary wire messages shared by the authoritative
// game server, simulation, and cross-platform client.
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Message type tags occupying byte 0 of every packet payload.
const (
	MsgJoin       byte = 1
	MsgWelcome    byte = 2
	MsgInput      byte = 3
	MsgSnapshot   byte = 4
	MsgCommand    byte = 5
	MsgProfile    byte = 6
	MsgChat       byte = 7
	MsgRoomList   byte = 8
	MsgJoinReject byte = 9
)

// Join rejection reason codes carried in MsgJoinReject. Unknown codes must be treated as JoinRejectGeneric.
const (
	JoinRejectGeneric     uint8 = 0
	JoinRejectNameOnline  uint8 = 1
	JoinRejectServerFull  uint8 = 2
	JoinRejectRateLimited uint8 = 3
)

// Wire limits protecting encoders and decoders against malformed inputs.
const (
	MaxRoomLen       = 48
	MaxNameLen       = 32
	MaxAuthTokenLen  = 192 // fits auth.SignJoinToken for a 64-byte account name (76 + ceil(4*64/3) = 162 bytes)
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
	MaxBuybackItems  = 12 // the last 12 sold stacks stay repurchasable until logout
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
	CmdAutoEquip         uint8 = 1
	CmdEquipBagSlot      uint8 = 2
	CmdEnterDungeon      uint8 = 3
	CmdReturnHub         uint8 = 4
	CmdCraft             uint8 = 5  // Arg = recipe index, or 255 for first craftable
	CmdEnhanceSlot       uint8 = 6  // Arg = equip slot 0..17
	CmdInvestTalent      uint8 = 7  // Arg = talent index 0..5, or 255 to reset
	CmdBuyItem           uint8 = 8  // Arg = shop item index
	CmdOpenChest         uint8 = 9  // Arg = overworld chest index
	CmdTeleportWaypoint  uint8 = 10 // Arg = overworld waypoint index
	CmdSetDifficulty     uint8 = 11 // Arg = 0 Normal, 1 Heroic, 2 Mythic
	CmdUpgradeSkill      uint8 = 12 // Arg = class skill slot index 0..5
	CmdUnequipSlot       uint8 = 13 // Arg = equip slot 0..17
	CmdUseBagSlot        uint8 = 14 // Arg = bag slot 0..47
	CmdSetOutfit         uint8 = 15 // Arg = outfit set index 0..11, or OutfitFollowGear (255) to follow equipped armor
	CmdSetHairColor      uint8 = 16 // Arg = hair color index 0..7
	CmdSetEyeColor       uint8 = 17 // Arg = eye color index 0..7
	CmdToggleCosmetic    uint8 = 18 // Arg = bit index 0 (hide helm), 1 (hide cloak), 2 (hide shoulders)
	CmdSetWeaponSkin     uint8 = 19 // Arg = 0 (follow equipped weapon) or 1..6 transmog weapon
	CmdUnlockOutfit      uint8 = 20 // Arg = outfit set index 0..11
	CmdSortBag           uint8 = 21 // sort & compact bag slots by category, rarity, and score
	CmdSalvageJunk       uint8 = 22 // salvage inferior/duplicate gear in bag into Gold + Aether Shards
	CmdSalvageBagSlot    uint8 = 23 // Arg = bag slot 0..47, salvage one gear item into Gold + Aether Shards
	CmdGuildAction       uint8 = 24 // Arg = GuildAct* sub-action (join/check-in/donate/leave/perk/shop)
	CmdFriendAction      uint8 = 25 // Arg = FriendAct* sub-action (gift/claim/remove/block/accept/decline/gift-all)
	CmdPartyAction       uint8 = 26 // Arg = PartyAct* sub-action (create/join/leave/autofill/loot/ready/launch/recruit/kick/target)
	CmdQueueAction       uint8 = 27 // Arg = packed join (0..83) or QueueActCancel/Accept/Decline
	CmdCancelBuff        uint8 = 28 // Arg = Buff* kind to cancel a timed beneficial player buff
	CmdMountAction       uint8 = 29 // Arg = MountAct* sub-action (toggle/dismount/select/unlock/summon)
	CmdEnchantSlot       uint8 = 30 // Arg = PackSlotArg(slotIdx 0..17, enchantID 1..8)
	CmdSocketGem         uint8 = 31 // Arg = PackSlotArg(slotIdx 0..17, gemID 1..6)
	CmdUnsocketGem       uint8 = 32 // Arg = equip slot 0..17
	CmdDepositBagSlot    uint8 = 33 // Arg = bag slot 0..47 -> transfer stack to Warehouse
	CmdWithdrawBankSlot  uint8 = 34 // Arg = bank slot 0..47 -> transfer stack to Bag
	CmdSplitBagSlot      uint8 = 35 // Arg = bag slot 0..47 -> split stack in half into empty bag slot
	CmdSplitBankSlot     uint8 = 36 // Arg = bank slot 0..47 -> split stack in half into empty bank slot
	CmdBankAction        uint8 = 37 // Arg = BankAct* sub-action (sort/deposit-mats/gold/discard)
	CmdPickupLoot        uint8 = 38 // Arg = 255 pickup all nearby drops, or 0..23 specific drop index
	CmdMovementAction    uint8 = 39 // Arg = MoveAct* sub-action (toggle-fly/recall/fast-travel)
	CmdShopAction        uint8 = 40 // Arg = ShopAct* sub-action (buy-x5/sell-slot/buyback/sell-junk)
	CmdTrainerAction     uint8 = 41 // Arg = TrainerAct* sub-action (upgrade-skill/upgrade-all/talent/bless/switch-class)
	CmdQuestAction       uint8 = 42 // Arg = QuestAct* sub-action (accept/abandon/claim/track/talk/batch/refresh/daily-bonus)
	CmdInstanceAction    uint8 = 43 // Arg = InstanceAct* sub-action (enter-5p/enter-raid/resume/next-boss/reset/vault/key-level)
	CmdEconomyAction     uint8 = 44 // Arg = EconAct* sub-action (auction buyout/bid/post/cancel/settle, mail claim/delete/send, currency exchange)
	CmdTradeAction       uint8 = 45 // Arg = TradeAct* sub-action (open partner, add/remove bag item, gold, lock, confirm, cancel)
	CmdProfessionAction  uint8 = 46 // Arg = ProfAct* sub-action (gather node, craft x1/x3, refresh nodes, master training)
	CmdPetAction         uint8 = 47 // Arg = PetAct* sub-action (battle pets, pet duel, hunter beasts, combat summons)
	CmdAchievementAction uint8 = 48 // Arg = AchAct* sub-action (claim achievement, claim all, equip title, claim biome exploration)
	CmdEventAction       uint8 = 49 // Arg = EventAct* sub-action (festival check-in/bless/quests/shop, world events, season pass)
	CmdOpsAction         uint8 = 50 // Arg = OpsAct* sub-action (mall packs, gift codes, reports, GM tools, bans, anti-cheat)
	CmdRealmAction       uint8 = 51 // Arg = RealmAct* sub-action (PvP arena/BG/duel/honor, faction rep, homestead, leaderboards, bestiary codex)
	CmdLootRoll          uint8 = 52 // Arg = LootChoice* (need/greed/pass), Ref = LootRollView.ID of the open need/greed roll
	CmdInspect           uint8 = 53 // Ext ExtTagInspectRequest = target PeerID; the answer arrives as ExtTagInspectResult on a ProfileUpdate
)

// Sub-action arguments for CmdRealmAction.
const (
	RealmActArenaQueue        uint8 = 0  // join the server-wide ranked 1v1 Arena queue (real players)
	RealmActArenaPractice     uint8 = 1  // labelled practice Arena match against an AI bot (real combat, no rating)
	RealmActPvPLeaveQueue     uint8 = 2  // leave the Arena / Battleground queue
	RealmActBattleground      uint8 = 10 // join the server-wide 2v2 Battleground queue (real players)
	RealmActBGPractice        uint8 = 11 // labelled practice Battleground against AI bots (real combat, no rating)
	RealmActDuelBase          uint8 = 12 // 12..15 -> challenge duel candidate 0..3 (SocialView.DuelCandidates)
	RealmActDuelAccept        uint8 = 16 // accept the pending duel challenge
	RealmActDuelDecline       uint8 = 17 // decline the pending duel challenge
	RealmActHonorBuyBase      uint8 = 20 // 20..23 -> buy PvP Honor Quartermaster reward 0..3
	RealmActFactionDonateBase uint8 = 30 // 30..33 -> complete Faction commission / donate (+Rep)
	RealmActFactionClaimBase  uint8 = 40 // 40..51 -> claim Faction (f*3 + tier) reward (f=0..3, tier=0..2)
	RealmActHomeBuildBase     uint8 = 60 // 60..65 -> construct or upgrade Homestead facility 0..5 (Lv.0..3)
	RealmActHomeUpgrade       uint8 = 70 // upgrade Homestead estate level (Lv.1..5)
	RealmActHomeHarvest       uint8 = 71 // harvest passive Homestead estate yield (Gold/Shards/Essence)
	RealmActHomeRestBuff      uint8 = 72 // activate 15-minute Homestead Rested Blessing buff
	RealmActLeaderboardClaim  uint8 = 80 // claim weekly Server Leaderboard ranking reward
	RealmActCodexStudyBase    uint8 = 90 // 90..97 -> study/claim Bestiary Codex entry 0..7 Crystal reward
)

// Sub-action arguments for CmdOpsAction.
const (
	OpsActMallBuyPackBase  uint8 = 0  // 0..5 -> purchase Crystal Mall bundle pack 0..5
	OpsActRedeemGiftBase   uint8 = 10 // 10..13 -> redeem official gift code 0..3
	OpsActReportBase       uint8 = 20 // 20..35 -> report (targetIdx 0..3)*4 + (reasonIdx 0..3)
	OpsActGMGold500        uint8 = 40 // GM grant +500 Gold
	OpsActGMCrystals500    uint8 = 41 // GM grant +500 Crystals
	OpsActGMLevelUp        uint8 = 42 // GM +1 character level
	OpsActGMFullHeal       uint8 = 43 // GM full HP/MP/Energy restore + reset cooldowns
	OpsActGMAnnounceBase   uint8 = 50 // 50..53 -> broadcast preset server announcement 0..3
	OpsActGMReportDismiss0 uint8 = 60 // 60..63 -> dismiss player report index 0..3
	OpsActGMReportBan0     uint8 = 64 // 64..67 -> uphold player report index 0..3 and ban target
	OpsActGMBanToggleBase  uint8 = 70 // 70..73 -> toggle ban on moderation target 0..3
	OpsActGMMuteToggleBase uint8 = 80 // 80..83 -> toggle mute on moderation target 0..3
	OpsActGMSimulateCheat  uint8 = 90 // GM diagnostic: run live anti-cheat anomaly probe
	OpsActGMClearAntiCheat uint8 = 91 // GM clear anti-cheat alerts & risk score
)

// Anti-cheat flag bits carried in OpsSystemView.AntiCheatFlags.
const (
	AntiCheatFlagSpeed   uint8 = 1 << 0
	AntiCheatFlagFlood   uint8 = 1 << 1
	AntiCheatFlagInvalid uint8 = 1 << 2
	AntiCheatFlagFlagged uint8 = 1 << 3
)

// Sub-action arguments for CmdEventAction.
const (
	EventActFestCheckIn           uint8 = 0  // claim today's 7-day Festival check-in reward
	EventActFestBless             uint8 = 1  // receive 10-minute Festival Starfall Blessing buff
	EventActFestQuestClaimBase    uint8 = 10 // 10..13 -> claim Festival quest 0..3 reward
	EventActFestShopBase          uint8 = 20 // 20..23 -> buy Festival exchange shop item 0..3 with Festival Tokens
	EventActSwitchFestivalBase    uint8 = 30 // 30..32 -> switch active Festival celebration theme 0..2
	EventActWETriggerBase         uint8 = 40 // 40..42 -> start/focus overworld World Event 0..2
	EventActWETeleport            uint8 = 45 // fast-travel safely to perimeter of active World Event
	EventActWEContribute          uint8 = 46 // interact/purify/assist inside active World Event radius
	EventActWEClaimReward         uint8 = 47 // claim completed World Event chest reward
	EventActSeasonPassClaimBase   uint8 = 60 // 60..69 -> claim Season Pass tier 1..10 (index 0..9)
	EventActSeasonPassClaimAll    uint8 = 79 // claim all unlocked Season Pass rewards at once
	EventActSeasonChallengeClaim0 uint8 = 80 // 80..83 -> claim Season Challenge 0..3 reward
)

// MaxAchievements caps the fixed achievement catalog bitmask/progress slots.
const MaxAchievements = 24

// Sub-action arguments for CmdAchievementAction.
const (
	AchActClaimBase        uint8 = 0   // 0..59 -> claim completed achievement catalog index 0..59
	AchActClaimAll         uint8 = 60  // claim all completed unclaimed achievements at once
	AchActEquipTitleBase   uint8 = 80  // 80 -> unequip title; 81..96 -> equip unlocked title ID 1..16
	AchActClaimExploreBase uint8 = 100 // 100..103 -> claim 50% biome milestone; 104..107 -> claim 100% biome milestone
)

// Sub-action arguments for CmdPetAction.
const (
	PetActSummonBattleBase uint8 = 0  // 0 -> dismiss battle pet; 1..6 -> summon battle pet ID 1..6
	PetActUnlockBattleBase uint8 = 10 // 11..16 -> unlock battle pet ID 1..6 with Gold
	PetActFeedBattleBase   uint8 = 20 // 21..26 -> feed & level up battle pet ID 1..6
	PetActDuelStartBase    uint8 = 30 // 30..33 -> start turn-based Pet Battle vs wild opponent 0..3
	PetActDuelMoveBase     uint8 = 35 // 35..37 -> execute Pet Battle move 0..2
	PetActDuelFlee         uint8 = 39 // flee active Pet Battle
	PetActSummonBeastBase  uint8 = 40 // 40 -> dismiss hunter beast; 41..44 -> summon hunter beast ID 1..4
	PetActTameBeastBase    uint8 = 50 // 51..54 -> tame hunter beast ID 1..4
	PetActBeastStanceBase  uint8 = 60 // 60=Assist, 61=Defensive, 62=Passive
	PetActBeastCmdAttack   uint8 = 65 // order active Hunter Beast to attack owner's target
	PetActBeastCmdFollow   uint8 = 66 // recall active Hunter Beast to owner's side
	PetActBeastCmdSpecial  uint8 = 67 // trigger Hunter Beast signature combat skill
	PetActBeastMend        uint8 = 68 // heal / revive active Hunter Beast
	PetActCastSummonBase   uint8 = 80 // 80..83 -> cast combat summon 0..3
	PetActDismissSummons   uint8 = 89 // dismiss all active combat summons
	PetActFeedTreatBase    uint8 = 90 // 91..96 -> feed crafted culinary treat from Bag/Bank to Battle Pet 1..6 (+100 XP)
)

// Pet entity kinds replicated in PetSnapshot.Kind.
const (
	PetKindBattlePet   uint8 = 0 // Companion battle pet orbiting/following owner
	PetKindHunterBeast uint8 = 1 // Combat-active Hunter Beast with stances & threat
	PetKindSummon      uint8 = 2 // Timed Combat Summon (Elemental / Turret / Totem / Valkyrie)
)

// Hunter Beast AI stances replicated in PetSystemView.BeastStance.
const (
	BeastStanceAssist    uint8 = 0
	BeastStanceDefensive uint8 = 1
	BeastStancePassive   uint8 = 2
)

// MaxPetEntities caps total replicated pets/summons per world snapshot.
const MaxPetEntities = 24

// Sub-action arguments for CmdProfessionAction.
const (
	ProfActGatherBase  uint8 = 0   // 0..11 -> harvest overworld gather node 0..11
	ProfActCraftBase   uint8 = 32  // 32..63 -> craft profession recipe 0..31 (x1)
	ProfActCraft3Base  uint8 = 64  // 64..95 -> batch craft profession recipe 0..31 (x3)
	ProfActResetGather uint8 = 120 // refresh/respawn gathered resource nodes
	ProfActTrainBase   uint8 = 130 // 130..135 -> pay 40G at Profession Master for +100 Skill XP in profession 0..5
	ProfActSetSpecBase uint8 = 140 // 140..157 -> select specialization: 140 + profIdx*3 + spec(0..2)
	ProfActCraft5Base  uint8 = 160 // 160..191 -> batch craft profession recipe 0..31 (x5)
)

// Sub-action arguments for CmdEconomyAction.
const (
	EconActBuyoutBase        uint8 = 0   // 0..15 -> buyout auction listing index 0..15
	EconActBidBase           uint8 = 16  // 16..31 -> raise the bid (+5%, min 1 Gold) on auction listing index 0..15
	EconActCancelAHBase      uint8 = 32  // 32..47 -> cancel player-owned auction listing index 0..15
	EconActSettleAHBase      uint8 = 48  // 48..63 -> show the sale status of a player-owned listing (sales settle when a real player buys or the listing expires)
	EconActPostBagBase       uint8 = 64  // 64..111 -> list bag slot 0..47 on Auction House
	EconActPayCODMailBase    uint8 = 112 // 112..127 -> explicitly pay the COD and take the attachment of mail index 0..15; with Command.Ref != 0 the mail is addressed by that stable reference instead of its index
	EconActClaimMailBase     uint8 = 128 // 128..143 -> claim attachment (or pay COD) for mail index 0..15
	EconActDeleteMailBase    uint8 = 144 // 144..159 -> delete mail index 0..15
	EconActClaimAllMail      uint8 = 160 // claim all non-COD mail attachments in inbox
	EconActSendQuickMail0    uint8 = 161 // 161..164 -> send 50G quick mail to friend 0..3
	EconActExchangeBase      uint8 = 180 // 180..189 -> currency exchange offer index 0..9
	EconActSpendCrystals160  uint8 = 190 // deduct 160 Crystals (single Starlight Wish)
	EconActSpendCrystals1600 uint8 = 191 // deduct 1600 Crystals (10-pull Starlight Wish)
	EconActRefreshAH         uint8 = 195 // show the next page of the shared Auction House
	EconActPrevAH            uint8 = 196 // show the previous page of the shared Auction House
	EconActSearchAH          uint8 = 197 // apply the AuctionQuery carried in the command's ExtTagAuctionQuery field (economy_ext.go): name, slot, rarity and item level filters, sort order and page; without the field the search resets to every listing, newest first
)

// Sub-action arguments for CmdTradeAction.
const (
	TradeActOpenPartnerBase uint8 = 0  // 0..7 -> open direct trade with trader/peer index 0..7
	TradeActAddBagSlotBase  uint8 = 16 // 16..63 -> add bag slot 0..47 to my trade offer
	TradeActRemoveOfferBase uint8 = 64 // 64..69 -> remove my trade offer slot 0..5 (MaxTradeItems)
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
	MaxTradeItems      = 6 // items per side of a direct trade; the remove-offer sub-actions 64..69 and the trade view's item lists follow it
	MaxMailSubjectLen  = 96
	MaxMailBodyLen     = 220
	MaxWishPulls       = 10 // one 10-pull Starlight Wish
	MaxWishPity5       = 90 // highest WishView.Pity5; data/gacha.yaml hardPity5 must not exceed it (checked by the data tests)
	MaxWishPity4       = 10 // highest WishView.Pity4; data/gacha.yaml hardPity4 must not exceed it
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
	ShopActBuybackBase  uint8 = 160 // 160..171 -> buy back recent sold entry 0..MaxBuybackItems-1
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
	MoveActFastTravelBase uint8 = 10 // add the destination index from world.FastTravelSpots
)

// Authoritative locomotion modes replicated in PlayerSnapshot.MoveMode.
const (
	MoveModeGround      uint8 = 0 // standard running / idle on land
	MoveModeWalk        uint8 = 1 // leisurely RP walk pace
	MoveModeSprint      uint8 = 2 // sustained high-speed sprint
	MoveModeJump        uint8 = 3 // airborne single jump
	MoveModeDoubleJump  uint8 = 4 // airborne Gale double jump
	MoveModeGlide       uint8 = 5 // wind-gliding descent / updrafts
	MoveModeSwim        uint8 = 6 // swimming on water surface
	MoveModeFly         uint8 = 7 // free 3D wing flight
	MoveModeMountGround uint8 = 8 // riding ground/hover mount on terrain
	MoveModeMountFly    uint8 = 9 // 3D free flight on a hover/flying mount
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
	BuffFlaskArcane       uint8 = 16 // 星穹奥能合剂 (回蓝 +5/s, -10% 冷却, +15% 元素反应)
	BuffWhetstoneStar     uint8 = 17 // 星铁磨刀石 (+12% 武器伤害, +6% 暴击)
	BuffRocketBoots       uint8 = 18 // 疾风喷射推进器 (+55% 移速)
	BuffCookedSkewers     uint8 = 19 // 星焰风味烤串 (+6% 暴击, +10% 移速)
	BuffBattlePetAura     uint8 = 20 // 战斗宠物光环 (Stacks = BattlePetID 1..6, 常驻)
	BuffFestivalBlessing  uint8 = 21 // 节日星辉赐福 (+10% 伤害/治疗/移速, +4% 暴击)
	BuffHomesteadRested   uint8 = 22 // 庄园休憩赐福 (+12% 伤害/治疗, +10% 移速, +5% 暴击)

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
	PartyActCreate      uint8 = 0  // create new party as leader
	PartyActJoinPublic0 uint8 = 1  // 1..3 -> join public party preset 0..2
	PartyActLeave       uint8 = 10 // leave / disband party
	PartyActAutoFill    uint8 = 11 // auto-fill missing Tank/Healer/DPS trinity roles
	PartyActCycleLoot   uint8 = 12 // cycle loot distribution rule
	PartyActReadyCheck  uint8 = 13 // trigger party ready check
	PartyActLaunch      uint8 = 14 // launch entire party into TargetWing at TargetDiff
	PartyActRecruitBase uint8 = 20 // 20..25 -> recruit companion 0..5 from PartyRecruitPool
	PartyActKickBase    uint8 = 30 // 30..33 -> kick party member index 0..3
	PartyActSetWingBase uint8 = 40 // 40..42 -> set target dungeon wing 0..2
	PartyActSetDiffBase uint8 = 50 // 50..53 -> set target difficulty 0..3
	PartyActJoinXRealm0 uint8 = 60 // 60..67 -> join Cross-Realm premade listing 0..7
	PartyActToggleXList uint8 = 70 // toggle publishing current squad on Cross-Realm Recruitment Board
	PartyActXRealmFill  uint8 = 71 // auto-fill missing 5-man or 10-man Raid slots with cross-realm adventurers
	PartyActToggleRaid  uint8 = 72 // convert active party between 5-player Dungeon squad and 10-player Raid group
	PartyActSetTarget0  uint8 = 80 // 80..85 -> set target wing 0..5 (including Raid bosses 3..5)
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
	GuildActJoinDirBase       uint8 = 0 // 0..7 -> join open guild SocialView.GuildDirectory[i]
	GuildActCheckIn           uint8 = 10
	GuildActDonateGold        uint8 = 11
	GuildActLeave             uint8 = 12
	GuildActUpgradePerk0      uint8 = 20  // 20..23 -> perk index 0..3 (Officer+, spends guild funds)
	GuildActBuyShop0          uint8 = 30  // 30..35 -> guild shop index 0..5
	GuildActAcceptInviteBase  uint8 = 40  // 40..43 -> accept guild invite SocialView.GuildInvites[i]
	GuildActDeclineInviteBase uint8 = 44  // 44..47 -> decline guild invite i
	GuildActKickBase          uint8 = 50  // 50..89 -> remove roster member SocialView.GuildMembers[i] (Officer+)
	GuildActPromoteBase       uint8 = 100 // 100..139 -> promote roster member i (Officer+)
	GuildActDemoteBase        uint8 = 140 // 140..179 -> demote roster member i (Officer+)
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

// OutfitCount is the number of wardrobe outfits; OutfitColor indexes them and each has one bit in the uint16 UnlockedOutfits mask, so it must stay at most 16.
const OutfitCount = 13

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

	GearVisWeaponMask     uint16 = 0x7
	GearVisHasHelm        uint16 = 1 << 3
	GearVisHasShoulders   uint16 = 1 << 4
	GearVisHasCloak       uint16 = 1 << 5
	GearVisHasChest       uint16 = 1 << 6
	GearVisHasTabard      uint16 = 1 << 7
	GearVisArmorTierShift        = 8
	GearVisArmorTierMask  uint16 = 0x7 << GearVisArmorTierShift

	GearOffhandNone         uint16 = 0
	GearOffhandRoundShield  uint16 = 1 // astral-aegis-shield -> offhand_round.glb
	GearOffhandRadiantAegis uint16 = 2 // radiant-aegis -> offhand_badge.glb
	GearOffhandGrimoire     uint16 = 3 // aether-grimoire -> offhand_grimoire.glb

	GearVisOffhandShift        = 11
	GearVisOffhandMask  uint16 = 0x3 << GearVisOffhandShift
	GearVisHasBelt      uint16 = 1 << 13 // waist (slot 11)
	GearVisHasArms      uint16 = 1 << 14 // wrist (slot 9) or hands (slot 10)
	GearVisHasLower     uint16 = 1 << 15 // neck (4), legs (12), or feet (13)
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
	case "zenith-blade":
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
	ElementNone  uint8 = 0
	ElementEmber uint8 = 1
	ElementFrost uint8 = 2
	ElementStorm uint8 = 3
	ElementGale  uint8 = 4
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
	EventAchievement  uint8 = 19
)

// Player combat state bit flags packed into PlayerSnapshot.CombatFlags.
const (
	CombatFlagInCombat       uint8 = 1 << 0
	CombatFlagHasAggro       uint8 = 1 << 1
	CombatFlagHighThreatWarn uint8 = 1 << 2
	CombatFlagReleaseBlocked uint8 = 1 << 3 // The boss is engaged and individual release is unavailable.
	CombatFlagAwaitLeader    uint8 = 1 << 4 // Only the room leader can choose the next encounter or return the group.
	CombatFlagRetryLocked    uint8 = 1 << 5 // The current victory cannot be replayed.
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
	HairColor     uint8 `json:"hairColor"`               // 0..7 (8 anime hair palettes)
	EyeColor      uint8 `json:"eyeColor"`                // 0..7 (8 jewel iris colors)
	EyeStyle      uint8 `json:"eyeStyle"`                // 0..3 (0=Almond, 1=Gentle, 2=Sharp, 3=Starlight)
	EyeSize       uint8 `json:"eyeSize"`                 // 0..4 (2 = 1.00x default)
	SkinTone      uint8 `json:"skinTone"`                // 0..3 (0=Porcelain, 1=Ivory, 2=Peach, 3=Sunlit)
	OutfitColor   uint8 `json:"outfitColor"`             // 0..OutfitCount-1 (full 3D wardrobe outfits)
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
	a.OutfitColor %= OutfitCount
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
	AuthToken  string
	Ext        []ExtField // extension block (ext.go)
}

// Welcome acknowledges a Join and reports the assigned room, peer ID, and match parameters.
type Welcome struct {
	RoomID      uint64
	PeerID      netplay.PeerID
	TickRate    uint16
	ArenaRadius float32
	Ext         []ExtField // extension block (ext.go)
}

// Input carries one client tick's movement intent, facing yaw, target selection, and ability trigger.
type Input struct {
	Seq         uint32
	MoveX       float32
	MoveZ       float32
	Yaw         float32
	TargetID    uint32
	AllyTarget  uint32
	CastSlot    uint8 // 0 = none, 1..4 = ability slot
	Flags       uint8
	SnapshotAck uint64 // Newest decoded snapshot tick in this room, zero when omitted.
	// Prev is the immediately preceding input repeated inside this packet when the server advertises ExtTagInputRepeatOnInput, so losing one unreliable packet does not drop its command.
	Prev    InputEcho
	HasPrev bool
}

// InputEcho carries the wire fields of the input repeated in a following MsgInput; its sequence is always the one before the carrying packet's sequence.
type InputEcho struct {
	Seq        uint32
	MoveX      float32
	MoveZ      float32
	Yaw        float32
	TargetID   uint32
	AllyTarget uint32
	CastSlot   uint8
	Flags      uint8
}

// Input returns the echoed input as a protocol.Input (without a snapshot receipt).
func (e InputEcho) Input() Input {
	return Input{Seq: e.Seq, MoveX: e.MoveX, MoveZ: e.MoveZ, Yaw: e.Yaw, TargetID: e.TargetID, AllyTarget: e.AllyTarget, CastSlot: e.CastSlot, Flags: e.Flags}
}

// BossSnapshot describes the authoritative boss state and active floor telegraph for one tick.
type BossSnapshot struct {
	EntityID        uint32
	X, Y, Z         float32
	Yaw             float32
	HP, MaxHP       int32
	TargetPeer      uint32
	Phase           uint8
	Flags           uint8
	Element         uint8
	CastName        string
	CastProgress    float32
	TelegraphKind   uint8
	TelegraphX      float32
	TelegraphZ      float32
	TelegraphRadius float32
	// TelegraphInnerRadius is the safe inner radius of a donut telegraph (0 = filled circle). It travels in an optional snapshot trailer, sent only when non-zero.
	TelegraphInnerRadius float32
	TelegraphProgress    float32
	EnrageSec            uint16 // remaining seconds until hard boss Enrage (0 = enraged/none)
	Buffs                []BuffView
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
	CombatFlags   uint8   // CombatFlag* bitmask
	Flags         uint8
	GearVisual    uint16
	MountID       uint8 // 0 = on foot, 1..5 = mounted fantasy mount ID
	MoveMode      uint8 // MoveMode* authoritative locomotion mode
	TitleID       uint8 // 0 = none, 1..10 = equipped prestige Title ID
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
	Kind         uint8 // 0=Crystal/Orb, 1=Slime, 2=RuinStalker, 3=VoidCaster, 4=WorldElite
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

// PetSnapshot replicates one live 3D Battle Pet, Hunter Beast, or Combat Summon
// in the authoritative world snapshot.
type PetSnapshot struct {
	EntityID    uint32
	OwnerPeer   uint32
	Kind        uint8 // PetKindBattlePet / PetKindHunterBeast / PetKindSummon
	ModelID     uint8 // 1..6 BattlePet, 1..4 HunterBeast, 1..4 Summon
	Name        string
	X, Y, Z     float32
	Yaw         float32
	HP          int32
	MaxHP       int32
	TimeLeftSec uint8 // 0 for permanent pets; remaining seconds for timed summons
	Flags       uint8 // bit 0 = attacking/casting
}

// WorldEventSnapshot replicates the currently active overworld World Event site and progress.
type WorldEventSnapshot struct {
	Active      bool
	EventIdx    uint8 // 0=星陨碎片降临, 1=深渊裂隙入侵, 2=风龙古卫唤醒
	X, Y, Z     float32
	Radius      float32
	Progress    uint16
	Goal        uint16
	TimeLeftSec uint16
	Completed   bool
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
	IsRaid         bool   // true when inside 10-player Raid instance
	RaidBossIdx    uint8  // 0..2 sequential boss index inside Raid
	KeystoneLevel  uint8  // 0 for Normal/Heroic/Mythic, 2..15 for Mythic Ascent
	AffixMask      uint8  // active Mythic Ascent affix bitmask
	KeystoneRun    bool   // true while a timed Mythic Ascent keystone run is in progress or just finished
	KeystoneLimit  uint16 // keystone run timer in seconds
	KeystoneElapse uint16 // seconds elapsed since the keystone run started (frozen once the boss dies)
	Boss           BossSnapshot
	Adds           []AddSnapshot
	Players        []PlayerSnapshot
	Events         []CombatEvent
	Drops          []LootDropSnapshot
	NPCs           []NPCSnapshot
	Pets           []PetSnapshot
	WorldEvent     *WorldEventSnapshot
	Ext            []ExtField // extension block (ext.go)
}

// Command carries a low-frequency reliable player action (equip, enter dungeon, return to hub).
type Command struct {
	Kind uint8
	Arg  uint8
	// Ref addresses the command's target by a stable server-issued reference (for example a mail ID) instead of the list index in Arg, so a list that changed under the player cannot redirect the action. 0 keeps the legacy index addressing; a zero Ref is not sent, keeping the 3-byte legacy layout.
	Ref uint16
	// Ext is the extension block (ext.go); when present, Ref is always sent before it. It is a pointer so Command stays comparable with ==: nil means no block, and two commands carrying blocks compare by pointer, not content.
	Ext *[]ExtField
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
	Difficulty   uint8 // 0=Normal, 1=Heroic, 2=Mythic, 3=Mythic Ascent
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
	SelectedKeyLevel    uint8     // level the owned M+ keystone will be run at (2..OwnedKeyLevel); 0 without a keystone
	BestKeyLevel        uint8     // highest M+ keystone level completed in time
	WeeklyClears        uint8     // weekly instance clear counter toward Dungeon Vault (target 3)
	RaidChestClaimed    bool      // true once 3/3 weekly Raid Vault chest is claimed
	DungeonVaultClaimed bool      // true once weekly 5-player Dungeon Vault chest is claimed
	OwnedKeyLevel       uint8     // owned M+ keystone level (2..15); 0 = no keystone
	KeystoneWing        uint8     // 5-player wing (0..2) the owned keystone opens
	DungeonLockMask     uint8     // weekly Mythic 5-player loot lockout, one bit per wing
	RaidResetsUsed      uint8     // paid raid lockout resets used this week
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
	// Wish carries the authoritative Starlight Wish pity counters and the server-rolled result of the latest pull, so the client shows exactly what landed in the bag.
	Wish *WishView
}

// WishPullView is one server-rolled Starlight Wish reward.
type WishPullView struct {
	Stars  uint8
	ItemID string
	Qty    uint16
}

// WishView replicates the Starlight Wish state. Seq increases by one on every successful pull (1 or 10), so a client tells a new result from a resend of the previous one; Pulls is that latest pull's results (at most MaxWishPulls).
type WishView struct {
	Seq   uint32
	Pity5 uint8
	Pity4 uint8
	Pulls []WishPullView
}

// ProfessionView replicates authoritative skill levels, XP progress, specializations,
// harvested node mask, and lifetime gathering/crafting counters across all 6 professions.
type ProfessionView struct {
	Levels        [6]uint16
	XPs           [6]uint16
	Specs         [6]uint8
	GatheredMask  uint16
	TotalGathered uint32
	TotalCrafted  uint32
	// GatherResetUsed reports that today's (UTC) single manual node refresh (ProfActResetGather) is already spent.
	GatherResetUsed bool
}

// PetDuelView replicates an active turn-based Battle Pet Arena match.
type PetDuelView struct {
	WildIdx   uint8
	WildName  string
	WildLevel uint8
	MyHP      uint16
	MyMaxHP   uint16
	WildHP    uint16
	WildMaxHP uint16
	Turn      uint8
	Outcome   uint8 // 0=Ongoing, 1=Victory, 2=Defeat
	LastLog   string
}

// PetSystemView replicates persistent Battle Pets, Hunter Beasts, Summon cooldowns,
// and any active Pet Battle Duel in ProfileUpdate.
type PetSystemView struct {
	UnlockedBattleMask uint16
	ActiveBattlePet    uint8
	BattleLevels       [6]uint8
	BattleXPs          [6]uint8
	DuelWins           uint16
	TamedBeastMask     uint8
	ActiveBeast        uint8
	BeastStance        uint8
	BeastHP            int32
	BeastMaxHP         int32
	BeastSpecCD        uint8
	SummonCDs          [4]uint8
	Duel               *PetDuelView
}

// CareerStatsView replicates authoritative lifetime character statistics.
type CareerStatsView struct {
	TotalKills       uint32
	BossKills        uint32
	WorldBossKills   uint32
	TotalDamageDealt uint64
	TotalHealingDone uint64
	TotalDamageTaken uint64
	TotalCrits       uint32
	TotalReactions   uint32
	DistanceMeters   uint32
	GlideSeconds     uint32
	PlayTimeSec      uint32
	TotalWishes      uint32
	TotalGoldEarned  uint64
	GuildDonates     uint32
	MailsClaimed     uint32
}

// AchievementSystemView replicates authoritative achievements, titles,
// 4-biome continent exploration, and lifetime career statistics.
type AchievementSystemView struct {
	CompletedMask      uint32
	ClaimedMask        uint32
	UnlockedTitleMask  uint16
	ActiveTitle        uint8
	VisitedBiomeMask   uint8
	ExploreClaimedMask uint8
	TotalPoints        uint16
	Progress           [MaxAchievements]uint32
	BiomePct           [4]uint8
	Stats              CareerStatsView
}

// EventSystemView replicates persistent Festival, World Event, and Season Pass state.
type EventSystemView struct {
	FestivalID                 uint8
	CheckInDays                uint8 // 0..7 claimed days
	CheckInClaimedToday        bool
	FestivalTokens             uint32
	FestQuestProg              [4]uint16
	FestQuestClaimedMask       uint8
	WorldEventsCompleted       uint16
	WorldEventRewardReady      bool
	SeasonLevel                uint8 // 1..10
	SeasonXP                   uint16
	SeasonRating               uint16
	SeasonPassClaimedMask      uint16 // bits 0..9 for Lv.1..Lv.10
	SeasonChallengeProg        [4]uint16
	SeasonChallengeClaimedMask uint8
}

// AnnouncementView represents one live server announcement replicated to clients.
type AnnouncementView struct {
	ID    uint16
	Kind  uint8 // 0=活动, 1=维护, 2=紧急, 3=反作弊公示
	Title string
	Body  string
}

// PlayerReportView represents one player-submitted moderation report.
type PlayerReportView struct {
	ID       uint16
	Reporter string
	Target   string
	Reason   string
	Status   uint8 // 0=待处理, 1=已核实封禁, 2=已驳回
}

// BanRecordView represents one active account ban or chat mute moderation entry.
type BanRecordView struct {
	Target       string
	Kind         uint8 // 0=封禁, 1=禁言
	Reason       string
	RemainingMin uint16
}

// OpsSystemView replicates live-ops state: GM privilege, mall bundles, gift codes,
// anti-cheat telemetry, server announcements, player reports, and active bans/mutes.
type OpsSystemView struct {
	IsGM             bool
	Muted            bool
	Banned           bool
	BanReason        string
	MallBoughtMask   uint16
	GiftRedeemedMask uint8
	AntiCheatScore   uint16
	AntiCheatFlags   uint8
	AntiCheatAlerts  []string
	Announcements    []AnnouncementView
	Reports          []PlayerReportView
	Bans             []BanRecordView
}

// RealmSystemView replicates PvP (Arena/Battleground/Duel/Honor), 4 Faction Reputations,
// Starlight Homestead estate/facilities, Server Leaderboard ranks, and Bestiary Codex state.
type RealmSystemView struct {
	ArenaRating        uint16
	ArenaWins          uint16
	ArenaLosses        uint16
	ArenaStreak        uint8
	BGWins             uint16
	DuelWins           uint16
	PvPRank            uint8
	HonorBoughtMask    uint8
	LastPvPSummary     string
	FactionRep         [4]uint16
	FactionClaimedMask uint16
	HomeLevel          uint8
	HomeProsperity     uint16
	HomeFurniture      [6]uint8
	HomeHarvestCount   uint16
	WeeklyRankClaimed  bool
	SelfRanks          [4]uint8
	PowerScore         uint32
	CodexUnlockedMask  uint16
	CodexClaimedMask   uint16
	CodexKills         [8]uint16
}

// Protocol limits for the shared social payload (SocialView).
const (
	MaxLeaderboardRows = 10
	LeaderboardCount   = 4 // level, PvP rating, achievement points, best Mythic Ascent keystone
	MaxGuildRoster     = 40
	MaxGuildDirectory  = 8
	MaxGuildInvites    = 4
	MaxDuelCandidates  = 4
	MaxLFGHumans       = 9
	MaxRoomTagLen      = 32
)

// LeaderboardRowView is one row of a server leaderboard computed from the stored character profiles.
type LeaderboardRowView struct {
	Name  string
	Class uint8
	Score uint32
}

// GuildMemberView is one real character on the player's shared guild roster.
type GuildMemberView struct {
	Name   string
	Class  uint8
	Level  uint16
	Rank   uint8
	Online bool
	Zone   string
}

// GuildDirectoryView is one guild in the server guild browser.
type GuildDirectoryView struct {
	Name    string
	Tag     string
	Level   uint16
	Members uint8
	Open    bool
}

// RoomTransferView asks the client to move to room Tag (a found PvP match or LFG group). Seq increases per request, so the client follows each one once.
type RoomTransferView struct {
	Seq    uint32
	Tag    string
	Reason string
}

// SocialView replicates the server-shared MMO layer for one character: guild roster, guild browser and invites, leaderboards, duel candidates in the room, PvP and LFG queue status, the Auction House page, and any pending room transfer.
type SocialView struct {
	GuildMembers   []GuildMemberView
	GuildDirectory []GuildDirectoryView
	GuildInvites   []string
	Leaderboards   [LeaderboardCount][]LeaderboardRowView
	BoardRanks     [LeaderboardCount]uint16 // 0 = unranked
	DuelCandidates []string
	DuelFrom       string // pending duel challenger
	PvPQueue       uint8  // 0 none, 1 arena, 2 battleground
	PvPQueueSec    uint16
	PvPPractice    bool   // the queue has not filled in time and a labelled practice match against AI bots is offered
	PvPMatch       string // status of the running PvP match, empty when none
	LFGHumans      []string
	AuctionPage    uint8
	AuctionPages   uint8
	Transfer       *RoomTransferView
	// PartyInviteFrom names the player whose party invite is pending (empty when none), bounded like other names. It is sent only when set (flag bit 8).
	PartyInviteFrom string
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
	Equipped            [EquipSlots]string // 18 paperdoll equipment slots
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
	SkyseedMask         uint16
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
	Pets                *PetSystemView
	Achievements        *AchievementSystemView
	Events              *EventSystemView
	Ops                 *OpsSystemView
	Realm               *RealmSystemView
	Social              *SocialView
	Ext                 []ExtField // extension block (ext.go)
}

// EncodeJoin serializes a Join request.
func EncodeJoin(m Join) []byte {
	room := clampStr(m.Room, MaxRoomLen)
	name := clampStr(m.Name, MaxNameLen)
	token := clampStr(m.AuthToken, MaxAuthTokenLen)
	ap := m.Appearance.Normalize()
	buf := make([]byte, 0, 1+1+len(room)+1+len(name)+12+1+len(token))
	buf = append(buf, MsgJoin)
	buf = appendString(buf, room)
	buf = appendString(buf, name)
	buf = append(buf, m.Class)
	buf = append(buf, m.Gender%2)
	buf = append(buf, ap.HairStyle, ap.HairColor, ap.EyeColor, ap.EyeStyle, ap.EyeSize, ap.SkinTone, ap.OutfitColor, ap.BodyScale, ap.CosmeticFlags, ap.WeaponSkin)
	if token != "" || len(m.Ext) > 0 {
		buf = appendString(buf, token)
	}
	return appendExt(buf, m.Ext)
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
	var token string
	if r.remaining() > 0 {
		if token, err = r.readString(MaxAuthTokenLen); err != nil {
			return Join{}, err
		}
	}
	var ext []ExtField
	if r.remaining() > 0 {
		if ext, err = r.readExt(nil); err != nil {
			return Join{}, err
		}
	}
	return Join{Room: room, Name: name, Class: cls, Gender: gender % 2, Appearance: ap.Normalize(), AuthToken: token, Ext: ext}, nil
}

// EncodeWelcome serializes a Welcome reply.
func EncodeWelcome(m Welcome) []byte {
	buf := make([]byte, 1+8+4+2+4)
	buf[0] = MsgWelcome
	binary.LittleEndian.PutUint64(buf[1:9], m.RoomID)
	binary.LittleEndian.PutUint32(buf[9:13], uint32(m.PeerID))
	binary.LittleEndian.PutUint16(buf[13:15], m.TickRate)
	binary.LittleEndian.PutUint32(buf[15:19], math.Float32bits(m.ArenaRadius))
	return appendExt(buf, m.Ext)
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
	var ext []ExtField
	if len(data) > 19 {
		r := reader{b: data[19:]}
		var err error
		if ext, err = r.readExt(nil); err != nil {
			return Welcome{}, err
		}
	}
	return Welcome{
		RoomID:      binary.LittleEndian.Uint64(data[1:9]),
		PeerID:      netplay.PeerID(binary.LittleEndian.Uint32(data[9:13])),
		TickRate:    binary.LittleEndian.Uint16(data[13:15]),
		ArenaRadius: radius,
		Ext:         ext,
	}, nil
}

// inputEchoLen is the size of the repeated predecessor block appended by EncodeInputRepeat.
const inputEchoLen = 26

// EncodeInputRepeat encodes m with prev appended as the repeated predecessor its immediately preceding sequence. The layout is fixed at 61 bytes: the 27-byte header, the snapshot tick at offsets 27..34 (zero when unused) and the echoed input at offsets 35..60. Only send it to a server that advertised ExtTagInputRepeatOnInput.
func EncodeInputRepeat(m Input, prev Input) []byte {
	buf := make([]byte, 35+inputEchoLen)
	buf[0] = MsgInput
	binary.LittleEndian.PutUint32(buf[1:5], m.Seq)
	binary.LittleEndian.PutUint32(buf[5:9], math.Float32bits(m.MoveX))
	binary.LittleEndian.PutUint32(buf[9:13], math.Float32bits(m.MoveZ))
	binary.LittleEndian.PutUint32(buf[13:17], math.Float32bits(m.Yaw))
	binary.LittleEndian.PutUint32(buf[17:21], m.TargetID)
	binary.LittleEndian.PutUint32(buf[21:25], m.AllyTarget)
	buf[25] = m.CastSlot
	buf[26] = m.Flags
	binary.LittleEndian.PutUint64(buf[27:35], m.SnapshotAck)
	binary.LittleEndian.PutUint32(buf[35:39], prev.Seq)
	binary.LittleEndian.PutUint32(buf[39:43], math.Float32bits(prev.MoveX))
	binary.LittleEndian.PutUint32(buf[43:47], math.Float32bits(prev.MoveZ))
	binary.LittleEndian.PutUint32(buf[47:51], math.Float32bits(prev.Yaw))
	binary.LittleEndian.PutUint32(buf[51:55], prev.TargetID)
	binary.LittleEndian.PutUint32(buf[55:59], prev.AllyTarget)
	buf[59] = prev.CastSlot
	buf[60] = prev.Flags
	return buf
}

// EncodeInput leaves the legacy 27-byte packet intact unless the server accepts a snapshot receipt on this input.
func EncodeInput(m Input) []byte {
	size := 27
	if m.SnapshotAck != 0 {
		size += 8
	}
	buf := make([]byte, size)
	buf[0] = MsgInput
	binary.LittleEndian.PutUint32(buf[1:5], m.Seq)
	binary.LittleEndian.PutUint32(buf[5:9], math.Float32bits(m.MoveX))
	binary.LittleEndian.PutUint32(buf[9:13], math.Float32bits(m.MoveZ))
	binary.LittleEndian.PutUint32(buf[13:17], math.Float32bits(m.Yaw))
	binary.LittleEndian.PutUint32(buf[17:21], m.TargetID)
	binary.LittleEndian.PutUint32(buf[21:25], m.AllyTarget)
	buf[25] = m.CastSlot
	buf[26] = m.Flags
	if m.SnapshotAck != 0 {
		binary.LittleEndian.PutUint64(buf[27:], m.SnapshotAck)
	}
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
	var snapshotAck uint64
	if len(data) > 27 {
		if len(data) < 35 {
			return Input{}, ErrTruncated
		}
		snapshotAck = binary.LittleEndian.Uint64(data[27:35])
	}
	mx := math.Float32frombits(binary.LittleEndian.Uint32(data[5:9]))
	mz := math.Float32frombits(binary.LittleEndian.Uint32(data[9:13]))
	yaw := math.Float32frombits(binary.LittleEndian.Uint32(data[13:17]))
	if !isFinite(mx) || !isFinite(mz) || !isFinite(yaw) {
		return Input{}, ErrInvalidFloat
	}
	out := Input{
		Seq:         binary.LittleEndian.Uint32(data[1:5]),
		MoveX:       mx,
		MoveZ:       mz,
		Yaw:         yaw,
		TargetID:    binary.LittleEndian.Uint32(data[17:21]),
		AllyTarget:  binary.LittleEndian.Uint32(data[21:25]),
		CastSlot:    data[25],
		Flags:       data[26],
		SnapshotAck: snapshotAck,
	}
	if len(data) > 35 {
		if len(data) < 35+inputEchoLen {
			return Input{}, ErrTruncated
		}
		pmx := math.Float32frombits(binary.LittleEndian.Uint32(data[39:43]))
		pmz := math.Float32frombits(binary.LittleEndian.Uint32(data[43:47]))
		pyaw := math.Float32frombits(binary.LittleEndian.Uint32(data[47:51]))
		if !isFinite(pmx) || !isFinite(pmz) || !isFinite(pyaw) {
			return Input{}, ErrInvalidFloat
		}
		out.HasPrev = true
		out.Prev = InputEcho{
			Seq:        binary.LittleEndian.Uint32(data[35:39]),
			MoveX:      pmx,
			MoveZ:      pmz,
			Yaw:        pyaw,
			TargetID:   binary.LittleEndian.Uint32(data[51:55]),
			AllyTarget: binary.LittleEndian.Uint32(data[55:59]),
			CastSlot:   data[59],
			Flags:      data[60],
		}
		if out.Prev.Seq+1 != out.Seq {
			return Input{}, ErrBadMessage
		}
	}
	return out, nil
}

// EncodeSnapshot serializes an authoritative room Snapshot into a newly allocated buffer.
func EncodeSnapshot(m Snapshot) []byte {
	return EncodeSnapshotAppend(nil, m)
}

// EncodeSnapshotAppend appends a serialized Snapshot packet to dst, reusing its
// backing array when capacity suffices to eliminate per-tick heap allocations.
func EncodeSnapshotAppend(dst []byte, m Snapshot) []byte {
	players := m.Players
	if len(players) > MaxPlayers {
		players = players[:MaxPlayers]
	}
	events := m.Events
	if len(events) > MaxEvents {
		events = events[len(events)-MaxEvents:]
	}
	est := 180 + len(players)*180 + len(m.Adds)*68 + len(events)*48 + len(m.NPCs)*24 + len(m.Drops)*36 + len(m.Pets)*48
	if cap(dst)-len(dst) < est {
		grown := make([]byte, len(dst), len(dst)+est)
		copy(grown, dst)
		dst = grown
	}
	buf := dst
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
	if m.KeystoneRun {
		instFlags |= 1 << 1
	}
	buf = append(buf, instFlags, m.RaidBossIdx, m.KeystoneLevel, m.AffixMask)
	if m.KeystoneRun {
		buf = binary.LittleEndian.AppendUint16(buf, m.KeystoneLimit)
		buf = binary.LittleEndian.AppendUint16(buf, m.KeystoneElapse)
	}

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
	for i := range adds {
		a := &adds[i]
		off := len(buf)
		buf = extendBytes(buf, 7)
		binary.LittleEndian.PutUint32(buf[off:], a.EntityID)
		buf[off+4] = a.Kind
		buf[off+5] = a.Element
		buf[off+6] = a.Level
		buf = appendString(buf, clampStr(a.Name, MaxNameLen))
		off = len(buf)
		buf = extendBytes(buf, 29)
		binary.LittleEndian.PutUint32(buf[off+0:], math.Float32bits(a.X))
		binary.LittleEndian.PutUint32(buf[off+4:], math.Float32bits(a.Y))
		binary.LittleEndian.PutUint32(buf[off+8:], math.Float32bits(a.Z))
		binary.LittleEndian.PutUint32(buf[off+12:], math.Float32bits(a.Yaw))
		binary.LittleEndian.PutUint32(buf[off+16:], uint32(a.HP))
		binary.LittleEndian.PutUint32(buf[off+20:], uint32(a.MaxHP))
		buf[off+24] = a.AIState
		binary.LittleEndian.PutUint32(buf[off+25:], math.Float32bits(a.CastProgress))
	}

	buf = append(buf, uint8(len(players)))
	for i := range players {
		p := &players[i]
		buf = binary.LittleEndian.AppendUint32(buf, uint32(p.PeerID))
		ap := p.Appearance.Normalize()
		buf = appendString(buf, clampStr(p.Name, MaxNameLen))
		off := len(buf)
		buf = extendBytes(buf, 138)
		pb := buf[off : off+138]
		pb[0] = p.Class
		pb[1] = p.Gender % 2
		pb[2] = ap.HairStyle
		pb[3] = ap.HairColor
		pb[4] = ap.EyeColor
		pb[5] = ap.EyeStyle
		pb[6] = ap.EyeSize
		pb[7] = ap.SkinTone
		pb[8] = ap.OutfitColor
		pb[9] = ap.BodyScale
		pb[10] = ap.CosmeticFlags
		pb[11] = ap.WeaponSkin
		binary.LittleEndian.PutUint32(pb[12:16], math.Float32bits(p.X))
		binary.LittleEndian.PutUint32(pb[16:20], math.Float32bits(p.Y))
		binary.LittleEndian.PutUint32(pb[20:24], math.Float32bits(p.Z))
		binary.LittleEndian.PutUint32(pb[24:28], math.Float32bits(p.Yaw))
		binary.LittleEndian.PutUint32(pb[28:32], uint32(p.HP))
		binary.LittleEndian.PutUint32(pb[32:36], uint32(p.MaxHP))
		binary.LittleEndian.PutUint32(pb[36:40], uint32(p.Mana))
		binary.LittleEndian.PutUint32(pb[40:44], uint32(p.MaxMana))
		binary.LittleEndian.PutUint32(pb[44:48], math.Float32bits(p.Stamina))
		binary.LittleEndian.PutUint32(pb[48:52], math.Float32bits(p.MaxStamina))
		binary.LittleEndian.PutUint32(pb[52:56], math.Float32bits(p.Energy))
		pb[56] = p.ComboStep
		binary.LittleEndian.PutUint32(pb[57:61], p.TargetID)
		binary.LittleEndian.PutUint32(pb[61:65], p.AllyTarget)
		pb[65] = p.CastingSlot
		binary.LittleEndian.PutUint32(pb[66:70], math.Float32bits(p.CastProgress))
		binary.LittleEndian.PutUint32(pb[70:74], math.Float32bits(p.Cooldowns[0]))
		binary.LittleEndian.PutUint32(pb[74:78], math.Float32bits(p.Cooldowns[1]))
		binary.LittleEndian.PutUint32(pb[78:82], math.Float32bits(p.Cooldowns[2]))
		binary.LittleEndian.PutUint32(pb[82:86], math.Float32bits(p.Cooldowns[3]))
		binary.LittleEndian.PutUint32(pb[86:90], math.Float32bits(p.Cooldowns[4]))
		binary.LittleEndian.PutUint32(pb[90:94], math.Float32bits(p.Cooldowns[5]))
		binary.LittleEndian.PutUint32(pb[94:98], uint32(p.Threat))
		binary.LittleEndian.PutUint32(pb[98:102], uint32(p.DamageDone))
		binary.LittleEndian.PutUint32(pb[102:106], uint32(p.HealingDone))
		binary.LittleEndian.PutUint32(pb[106:110], uint32(p.Shield))
		binary.LittleEndian.PutUint32(pb[110:114], math.Float32bits(p.GCD))
		binary.LittleEndian.PutUint32(pb[114:118], math.Float32bits(p.PotionCD))
		binary.LittleEndian.PutUint32(pb[118:122], uint32(p.DamageTaken))
		binary.LittleEndian.PutUint32(pb[122:126], uint32(p.Overhealing))
		binary.LittleEndian.PutUint16(pb[126:128], p.CritHits)
		binary.LittleEndian.PutUint16(pb[128:130], p.TotalHits)
		pb[130] = p.ThreatPct
		pb[131] = p.CombatFlags
		pb[132] = p.Flags
		binary.LittleEndian.PutUint16(pb[133:135], p.GearVisual)
		pb[135] = p.MountID
		pb[136] = p.MoveMode
		pb[137] = p.TitleID
		pBuffs := p.Buffs
		if len(pBuffs) > MaxPlayerBuffs {
			pBuffs = pBuffs[:MaxPlayerBuffs]
		}
		buf = append(buf, uint8(len(pBuffs)))
		for _, bf := range pBuffs {
			bOff := len(buf)
			buf = extendBytes(buf, 5)
			buf[bOff+0] = bf.Kind
			buf[bOff+1] = bf.Stacks
			buf[bOff+2] = bf.Flags
			binary.LittleEndian.PutUint16(buf[bOff+3:bOff+5], bf.RemainingSec)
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
		off := len(buf)
		buf = extendBytes(buf, 22)
		nb := buf[off : off+22]
		nb[0] = n.NPCIdx
		binary.LittleEndian.PutUint32(nb[1:5], math.Float32bits(n.X))
		binary.LittleEndian.PutUint32(nb[5:9], math.Float32bits(n.Y))
		binary.LittleEndian.PutUint32(nb[9:13], math.Float32bits(n.Z))
		binary.LittleEndian.PutUint32(nb[13:17], math.Float32bits(n.Yaw))
		binary.LittleEndian.PutUint32(nb[17:21], math.Float32bits(n.MoveSpeed))
		nb[21] = n.State
	}
	pets := m.Pets
	if len(pets) > MaxPetEntities {
		pets = pets[:MaxPetEntities]
	}
	buf = append(buf, uint8(len(pets)))
	for i := range pets {
		pt := &pets[i]
		off := len(buf)
		buf = extendBytes(buf, 10)
		binary.LittleEndian.PutUint32(buf[off+0:], pt.EntityID)
		binary.LittleEndian.PutUint32(buf[off+4:], pt.OwnerPeer)
		buf[off+8] = pt.Kind
		buf[off+9] = pt.ModelID
		buf = appendString(buf, clampStr(pt.Name, MaxNameLen))
		off = len(buf)
		buf = extendBytes(buf, 26)
		pb := buf[off : off+26]
		binary.LittleEndian.PutUint32(pb[0:4], math.Float32bits(pt.X))
		binary.LittleEndian.PutUint32(pb[4:8], math.Float32bits(pt.Y))
		binary.LittleEndian.PutUint32(pb[8:12], math.Float32bits(pt.Z))
		binary.LittleEndian.PutUint32(pb[12:16], math.Float32bits(pt.Yaw))
		binary.LittleEndian.PutUint32(pb[16:20], uint32(pt.HP))
		binary.LittleEndian.PutUint32(pb[20:24], uint32(pt.MaxHP))
		pb[24] = pt.TimeLeftSec
		pb[25] = pt.Flags
	}
	if m.WorldEvent == nil || !m.WorldEvent.Active {
		buf = append(buf, 0)
	} else {
		we := m.WorldEvent
		weFlag := uint8(1)
		if we.Completed {
			weFlag |= 2
		}
		buf = append(buf, weFlag, we.EventIdx)
		buf = appendF32(buf, we.X)
		buf = appendF32(buf, we.Y)
		buf = appendF32(buf, we.Z)
		buf = appendF32(buf, we.Radius)
		buf = binary.LittleEndian.AppendUint16(buf, we.Progress)
		buf = binary.LittleEndian.AppendUint16(buf, we.Goal)
		buf = binary.LittleEndian.AppendUint16(buf, we.TimeLeftSec)
	}
	// Optional trailer after the always-present world event flag: the boss donut telegraph's inner radius, only when set, so ordinary snapshots keep their size and older decoders stop before it.
	if m.Boss.TelegraphInnerRadius != 0 || len(m.Ext) > 0 {
		buf = appendF32(buf, m.Boss.TelegraphInnerRadius)
	}
	// The extension block (ext.go) is the final trailer; it forces the inner radius above (0 when unset) so its position is unambiguous.
	return appendExt(buf, m.Ext)
}

// DecodeSnapshot parses an authoritative Snapshot packet.
func DecodeSnapshot(data []byte) (Snapshot, error) {
	var out Snapshot
	if err := decodeSnapshot(data, &out, false); err != nil {
		return Snapshot{}, err
	}
	return out, nil
}

// DecodeSnapshotInto parses an authoritative Snapshot packet into dst, reusing
// dst's slice backing arrays and unchanged strings to avoid steady-state heap
// allocations at 30Hz. On error, dst may be partially modified.
func DecodeSnapshotInto(data []byte, dst *Snapshot) error {
	if dst == nil {
		return ErrTruncated
	}
	return decodeSnapshot(data, dst, true)
}

// CloneSnapshotInto deep-copies src into dst while reusing dst's existing slice
// capacities so steady-state snapshot handoffs perform zero heap allocations.
func CloneSnapshotInto(dst, src *Snapshot) {
	if dst == nil || src == nil {
		return
	}
	prevBossBuffs := dst.Boss.Buffs
	prevAdds := dst.Adds
	prevPlayers := dst.Players
	prevEvents := dst.Events
	prevDrops := dst.Drops
	prevNPCs := dst.NPCs
	prevPets := dst.Pets
	prevWE := dst.WorldEvent
	prevExt := dst.Ext

	*dst = *src
	dst.Ext = cloneExtInto(prevExt, src.Ext)

	if len(src.Boss.Buffs) > 0 {
		if cap(prevBossBuffs) < len(src.Boss.Buffs) {
			prevBossBuffs = make([]BuffView, len(src.Boss.Buffs))
		} else {
			prevBossBuffs = prevBossBuffs[:len(src.Boss.Buffs)]
		}
		copy(prevBossBuffs, src.Boss.Buffs)
		dst.Boss.Buffs = prevBossBuffs
	} else {
		dst.Boss.Buffs = prevBossBuffs[:0]
	}

	if len(src.Adds) > 0 {
		if cap(prevAdds) < len(src.Adds) {
			prevAdds = make([]AddSnapshot, len(src.Adds))
		} else {
			prevAdds = prevAdds[:len(src.Adds)]
		}
		copy(prevAdds, src.Adds)
		dst.Adds = prevAdds
	} else {
		dst.Adds = prevAdds[:0]
	}

	if len(src.Players) > 0 {
		if cap(prevPlayers) < len(src.Players) {
			next := make([]PlayerSnapshot, len(src.Players))
			copy(next, prevPlayers[:min(len(prevPlayers), len(next))])
			prevPlayers = next
		} else {
			prevPlayers = prevPlayers[:len(src.Players)]
		}
		for i := range src.Players {
			oldBuffs := prevPlayers[i].Buffs
			prevPlayers[i] = src.Players[i]
			if len(src.Players[i].Buffs) > 0 {
				if cap(oldBuffs) < len(src.Players[i].Buffs) {
					oldBuffs = make([]BuffView, len(src.Players[i].Buffs))
				} else {
					oldBuffs = oldBuffs[:len(src.Players[i].Buffs)]
				}
				copy(oldBuffs, src.Players[i].Buffs)
				prevPlayers[i].Buffs = oldBuffs
			} else {
				prevPlayers[i].Buffs = oldBuffs[:0]
			}
		}
		dst.Players = prevPlayers
	} else {
		dst.Players = prevPlayers[:0]
	}

	if len(src.Events) > 0 {
		if cap(prevEvents) < len(src.Events) {
			prevEvents = make([]CombatEvent, len(src.Events))
		} else {
			prevEvents = prevEvents[:len(src.Events)]
		}
		copy(prevEvents, src.Events)
		dst.Events = prevEvents
	} else {
		dst.Events = prevEvents[:0]
	}

	if len(src.Drops) > 0 {
		if cap(prevDrops) < len(src.Drops) {
			prevDrops = make([]LootDropSnapshot, len(src.Drops))
		} else {
			prevDrops = prevDrops[:len(src.Drops)]
		}
		copy(prevDrops, src.Drops)
		dst.Drops = prevDrops
	} else {
		dst.Drops = prevDrops[:0]
	}

	if len(src.NPCs) > 0 {
		if cap(prevNPCs) < len(src.NPCs) {
			prevNPCs = make([]NPCSnapshot, len(src.NPCs))
		} else {
			prevNPCs = prevNPCs[:len(src.NPCs)]
		}
		copy(prevNPCs, src.NPCs)
		dst.NPCs = prevNPCs
	} else {
		dst.NPCs = prevNPCs[:0]
	}

	if len(src.Pets) > 0 {
		if cap(prevPets) < len(src.Pets) {
			prevPets = make([]PetSnapshot, len(src.Pets))
		} else {
			prevPets = prevPets[:len(src.Pets)]
		}
		copy(prevPets, src.Pets)
		dst.Pets = prevPets
	} else {
		dst.Pets = prevPets[:0]
	}

	if src.WorldEvent != nil {
		if prevWE == nil {
			prevWE = new(WorldEventSnapshot)
		}
		*prevWE = *src.WorldEvent
		dst.WorldEvent = prevWE
	} else {
		dst.WorldEvent = nil
	}
}

func decodeSnapshot(data []byte, out *Snapshot, reuse bool) error {
	if len(data) < 1 {
		return ErrTruncated
	}
	if data[0] != MsgSnapshot {
		return fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	r := reader{b: data[1:]}
	if !reuse {
		r.wire = string(data[1:])
	}
	var err error
	if out.RoomID, err = r.readU64(); err != nil {
		return err
	}
	if out.Tick, err = r.readU64(); err != nil {
		return err
	}
	if out.Zone, err = r.readU8(); err != nil {
		return err
	}
	if out.EncounterIndex, err = r.readU8(); err != nil {
		return err
	}
	if out.Difficulty, err = r.readU8(); err != nil {
		return err
	}
	if out.EncounterState, err = r.readU8(); err != nil {
		return err
	}
	if out.EncounterSec, err = r.readF32(); err != nil {
		return err
	}
	instFlags, err := r.readU8()
	if err != nil {
		return err
	}
	out.IsRaid = instFlags&(1<<0) != 0
	if out.RaidBossIdx, err = r.readU8(); err != nil {
		return err
	}
	if out.KeystoneLevel, err = r.readU8(); err != nil {
		return err
	}
	if out.AffixMask, err = r.readU8(); err != nil {
		return err
	}
	out.KeystoneRun = instFlags&(1<<1) != 0
	if out.KeystoneRun {
		if out.KeystoneLimit, err = r.readU16(); err != nil {
			return err
		}
		if out.KeystoneElapse, err = r.readU16(); err != nil {
			return err
		}
	} else {
		out.KeystoneLimit, out.KeystoneElapse = 0, 0
	}

	b := &out.Boss
	if b.EntityID, err = r.readU32(); err != nil {
		return err
	}
	if b.X, err = r.readF32(); err != nil {
		return err
	}
	if b.Y, err = r.readF32(); err != nil {
		return err
	}
	if b.Z, err = r.readF32(); err != nil {
		return err
	}
	if b.Yaw, err = r.readF32(); err != nil {
		return err
	}
	if hp, err := r.readU32(); err != nil {
		return err
	} else {
		b.HP = int32(hp)
	}
	if maxHP, err := r.readU32(); err != nil {
		return err
	} else {
		b.MaxHP = int32(maxHP)
	}
	if b.TargetPeer, err = r.readU32(); err != nil {
		return err
	}
	if b.Phase, err = r.readU8(); err != nil {
		return err
	}
	if b.Flags, err = r.readU8(); err != nil {
		return err
	}
	if b.Element, err = r.readU8(); err != nil {
		return err
	}
	if err = r.readStringInto(&b.CastName, MaxCastNameLen); err != nil {
		return err
	}
	if b.CastProgress, err = r.readF32(); err != nil {
		return err
	}
	if b.TelegraphKind, err = r.readU8(); err != nil {
		return err
	}
	if b.TelegraphX, err = r.readF32(); err != nil {
		return err
	}
	if b.TelegraphZ, err = r.readF32(); err != nil {
		return err
	}
	if b.TelegraphRadius, err = r.readF32(); err != nil {
		return err
	}
	if b.TelegraphProgress, err = r.readF32(); err != nil {
		return err
	}
	if b.EnrageSec, err = r.readU16(); err != nil {
		return err
	}
	bbCount, err := r.readU8()
	if err != nil {
		return err
	}
	if int(bbCount) > MaxBossBuffs {
		return ErrLimitExceed
	}
	if bbCount > 0 {
		if cap(b.Buffs) < int(bbCount) {
			b.Buffs = make([]BuffView, bbCount)
		} else {
			b.Buffs = b.Buffs[:bbCount]
		}
		for i := range int(bbCount) {
			if b.Buffs[i].Kind, err = r.readU8(); err != nil {
				return err
			}
			if b.Buffs[i].Stacks, err = r.readU8(); err != nil {
				return err
			}
			if b.Buffs[i].Flags, err = r.readU8(); err != nil {
				return err
			}
			if b.Buffs[i].RemainingSec, err = r.readU16(); err != nil {
				return err
			}
		}
	} else if reuse {
		b.Buffs = b.Buffs[:0]
	} else {
		b.Buffs = nil
	}

	addCount, err := r.readU8()
	if err != nil {
		return err
	}
	if int(addCount) > MaxAdds {
		return ErrLimitExceed
	}
	if addCount > 0 {
		if cap(out.Adds) < int(addCount) {
			out.Adds = make([]AddSnapshot, addCount)
		} else {
			out.Adds = out.Adds[:addCount]
		}
		for i := range int(addCount) {
			a := &out.Adds[i]
			if r.pos+7 > len(r.b) {
				return ErrTruncated
			}
			h := r.b[r.pos : r.pos+7]
			r.pos += 7
			a.EntityID = binary.LittleEndian.Uint32(h[0:4])
			a.Kind = h[4]
			a.Element = h[5]
			a.Level = h[6]
			if err = r.readStringInto(&a.Name, MaxNameLen); err != nil {
				return err
			}
			if r.pos+29 > len(r.b) {
				return ErrTruncated
			}
			t := r.b[r.pos : r.pos+29]
			r.pos += 29
			ux := binary.LittleEndian.Uint32(t[0:4])
			uy := binary.LittleEndian.Uint32(t[4:8])
			uz := binary.LittleEndian.Uint32(t[8:12])
			uyaw := binary.LittleEndian.Uint32(t[12:16])
			ucast := binary.LittleEndian.Uint32(t[25:29])
			if ux&0x7f800000 == 0x7f800000 || uy&0x7f800000 == 0x7f800000 || uz&0x7f800000 == 0x7f800000 || uyaw&0x7f800000 == 0x7f800000 || ucast&0x7f800000 == 0x7f800000 {
				return ErrInvalidFloat
			}
			a.X = math.Float32frombits(ux)
			a.Y = math.Float32frombits(uy)
			a.Z = math.Float32frombits(uz)
			a.Yaw = math.Float32frombits(uyaw)
			a.HP = int32(binary.LittleEndian.Uint32(t[16:20]))
			a.MaxHP = int32(binary.LittleEndian.Uint32(t[20:24]))
			a.AIState = t[24]
			a.CastProgress = math.Float32frombits(ucast)
		}
	} else if reuse {
		out.Adds = out.Adds[:0]
	} else {
		out.Adds = nil
	}

	count, err := r.readU8()
	if err != nil {
		return err
	}
	if int(count) > MaxPlayers {
		return ErrLimitExceed
	}
	if cap(out.Players) < int(count) {
		next := make([]PlayerSnapshot, count)
		if reuse {
			copy(next, out.Players[:min(len(out.Players), int(count))])
		}
		out.Players = next
	} else {
		out.Players = out.Players[:count]
	}
	for i := range int(count) {
		p := &out.Players[i]
		peer, err := r.readU32()
		if err != nil {
			return err
		}
		p.PeerID = netplay.PeerID(peer)
		if err = r.readStringInto(&p.Name, MaxNameLen); err != nil {
			return err
		}
		if r.pos+138 > len(r.b) {
			return ErrTruncated
		}
		pb := r.b[r.pos : r.pos+138]
		r.pos += 138
		p.Class = pb[0]
		p.Gender = pb[1] % 2
		p.Appearance = Appearance{
			HairStyle:     pb[2],
			HairColor:     pb[3],
			EyeColor:      pb[4],
			EyeStyle:      pb[5],
			EyeSize:       pb[6],
			SkinTone:      pb[7],
			OutfitColor:   pb[8],
			BodyScale:     pb[9],
			CosmeticFlags: pb[10],
			WeaponSkin:    pb[11],
		}.Normalize()
		ux := binary.LittleEndian.Uint32(pb[12:16])
		uy := binary.LittleEndian.Uint32(pb[16:20])
		uz := binary.LittleEndian.Uint32(pb[20:24])
		uyaw := binary.LittleEndian.Uint32(pb[24:28])
		ustam := binary.LittleEndian.Uint32(pb[44:48])
		umstam := binary.LittleEndian.Uint32(pb[48:52])
		uener := binary.LittleEndian.Uint32(pb[52:56])
		ucprog := binary.LittleEndian.Uint32(pb[66:70])
		ucd0 := binary.LittleEndian.Uint32(pb[70:74])
		ucd1 := binary.LittleEndian.Uint32(pb[74:78])
		ucd2 := binary.LittleEndian.Uint32(pb[78:82])
		ucd3 := binary.LittleEndian.Uint32(pb[82:86])
		ucd4 := binary.LittleEndian.Uint32(pb[86:90])
		ucd5 := binary.LittleEndian.Uint32(pb[90:94])
		ugcd := binary.LittleEndian.Uint32(pb[110:114])
		upot := binary.LittleEndian.Uint32(pb[114:118])
		if ux&0x7f800000 == 0x7f800000 || uy&0x7f800000 == 0x7f800000 || uz&0x7f800000 == 0x7f800000 || uyaw&0x7f800000 == 0x7f800000 ||
			ustam&0x7f800000 == 0x7f800000 || umstam&0x7f800000 == 0x7f800000 || uener&0x7f800000 == 0x7f800000 || ucprog&0x7f800000 == 0x7f800000 ||
			ucd0&0x7f800000 == 0x7f800000 || ucd1&0x7f800000 == 0x7f800000 || ucd2&0x7f800000 == 0x7f800000 || ucd3&0x7f800000 == 0x7f800000 ||
			ucd4&0x7f800000 == 0x7f800000 || ucd5&0x7f800000 == 0x7f800000 || ugcd&0x7f800000 == 0x7f800000 || upot&0x7f800000 == 0x7f800000 {
			return ErrInvalidFloat
		}
		p.X = math.Float32frombits(ux)
		p.Y = math.Float32frombits(uy)
		p.Z = math.Float32frombits(uz)
		p.Yaw = math.Float32frombits(uyaw)
		p.HP = int32(binary.LittleEndian.Uint32(pb[28:32]))
		p.MaxHP = int32(binary.LittleEndian.Uint32(pb[32:36]))
		p.Mana = int32(binary.LittleEndian.Uint32(pb[36:40]))
		p.MaxMana = int32(binary.LittleEndian.Uint32(pb[40:44]))
		p.Stamina = math.Float32frombits(ustam)
		p.MaxStamina = math.Float32frombits(umstam)
		p.Energy = math.Float32frombits(uener)
		p.ComboStep = pb[56]
		p.TargetID = binary.LittleEndian.Uint32(pb[57:61])
		p.AllyTarget = binary.LittleEndian.Uint32(pb[61:65])
		p.CastingSlot = pb[65]
		p.CastProgress = math.Float32frombits(ucprog)
		p.Cooldowns = [AbilitySlots]float32{
			math.Float32frombits(ucd0),
			math.Float32frombits(ucd1),
			math.Float32frombits(ucd2),
			math.Float32frombits(ucd3),
			math.Float32frombits(ucd4),
			math.Float32frombits(ucd5),
		}
		p.Threat = int32(binary.LittleEndian.Uint32(pb[94:98]))
		p.DamageDone = int32(binary.LittleEndian.Uint32(pb[98:102]))
		p.HealingDone = int32(binary.LittleEndian.Uint32(pb[102:106]))
		p.Shield = int32(binary.LittleEndian.Uint32(pb[106:110]))
		p.GCD = math.Float32frombits(ugcd)
		p.PotionCD = math.Float32frombits(upot)
		p.DamageTaken = int32(binary.LittleEndian.Uint32(pb[118:122]))
		p.Overhealing = int32(binary.LittleEndian.Uint32(pb[122:126]))
		p.CritHits = binary.LittleEndian.Uint16(pb[126:128])
		p.TotalHits = binary.LittleEndian.Uint16(pb[128:130])
		p.ThreatPct = pb[130]
		p.CombatFlags = pb[131]
		p.Flags = pb[132]
		p.GearVisual = binary.LittleEndian.Uint16(pb[133:135])
		p.MountID = pb[135]
		p.MoveMode = pb[136]
		p.TitleID = pb[137]
		pbCount, err := r.readU8()
		if err != nil {
			return err
		}
		if int(pbCount) > MaxPlayerBuffs {
			return ErrLimitExceed
		}
		if pbCount > 0 {
			if cap(p.Buffs) < int(pbCount) {
				p.Buffs = make([]BuffView, pbCount)
			} else {
				p.Buffs = p.Buffs[:pbCount]
			}
			for j := range int(pbCount) {
				if p.Buffs[j].Kind, err = r.readU8(); err != nil {
					return err
				}
				if p.Buffs[j].Stacks, err = r.readU8(); err != nil {
					return err
				}
				if p.Buffs[j].Flags, err = r.readU8(); err != nil {
					return err
				}
				if p.Buffs[j].RemainingSec, err = r.readU16(); err != nil {
					return err
				}
			}
		} else if reuse {
			p.Buffs = p.Buffs[:0]
		} else {
			p.Buffs = nil
		}
	}

	evCount, err := r.readU8()
	if err != nil {
		return err
	}
	if int(evCount) > MaxEvents {
		return ErrLimitExceed
	}
	if evCount > 0 {
		if cap(out.Events) < int(evCount) {
			out.Events = make([]CombatEvent, evCount)
		} else {
			out.Events = out.Events[:evCount]
		}
		for i := range int(evCount) {
			ev := &out.Events[i]
			if ev.ID, err = r.readU32(); err != nil {
				return err
			}
			if ev.Kind, err = r.readU8(); err != nil {
				return err
			}
			if ev.SourcePeer, err = r.readU32(); err != nil {
				return err
			}
			if ev.TargetID, err = r.readU32(); err != nil {
				return err
			}
			if ev.FromX, err = r.readF32(); err != nil {
				return err
			}
			if ev.FromZ, err = r.readF32(); err != nil {
				return err
			}
			if ev.ToX, err = r.readF32(); err != nil {
				return err
			}
			if ev.ToZ, err = r.readF32(); err != nil {
				return err
			}
			if v, err := r.readU32(); err != nil {
				return err
			} else {
				ev.Value = int32(v)
			}
			if err = r.readStringInto(&ev.Label, MaxEventLabelLen); err != nil {
				return err
			}
		}
	} else if reuse {
		out.Events = out.Events[:0]
	} else {
		out.Events = nil
	}

	dropCount, err := r.readU8()
	if err != nil {
		return err
	}
	if int(dropCount) > MaxLootDrops {
		return ErrLimitExceed
	}
	if dropCount > 0 {
		if cap(out.Drops) < int(dropCount) {
			out.Drops = make([]LootDropSnapshot, dropCount)
		} else {
			out.Drops = out.Drops[:dropCount]
		}
		for i := range int(dropCount) {
			d := &out.Drops[i]
			if d.DropID, err = r.readU32(); err != nil {
				return err
			}
			if d.X, err = r.readF32(); err != nil {
				return err
			}
			if d.Y, err = r.readF32(); err != nil {
				return err
			}
			if d.Z, err = r.readF32(); err != nil {
				return err
			}
			if err = r.readStringInto(&d.ItemID, MaxItemIDLen); err != nil {
				return err
			}
			if d.Count, err = r.readU16(); err != nil {
				return err
			}
			if d.Gold, err = r.readU16(); err != nil {
				return err
			}
			if d.Rarity, err = r.readU8(); err != nil {
				return err
			}
			if d.BindKind, err = r.readU8(); err != nil {
				return err
			}
		}
	} else if reuse {
		out.Drops = out.Drops[:0]
	} else {
		out.Drops = nil
	}

	npcCount, err := r.readU8()
	if err != nil {
		return err
	}
	if int(npcCount) > MaxNPCs {
		return ErrLimitExceed
	}
	if npcCount > 0 {
		if r.pos+int(npcCount)*22 > len(r.b) {
			return ErrTruncated
		}
		if cap(out.NPCs) < int(npcCount) {
			out.NPCs = make([]NPCSnapshot, npcCount)
		} else {
			out.NPCs = out.NPCs[:npcCount]
		}
		for i := range int(npcCount) {
			n := &out.NPCs[i]
			nb := r.b[r.pos : r.pos+22]
			r.pos += 22
			ux := binary.LittleEndian.Uint32(nb[1:5])
			uy := binary.LittleEndian.Uint32(nb[5:9])
			uz := binary.LittleEndian.Uint32(nb[9:13])
			uyaw := binary.LittleEndian.Uint32(nb[13:17])
			uspd := binary.LittleEndian.Uint32(nb[17:21])
			if ux&0x7f800000 == 0x7f800000 || uy&0x7f800000 == 0x7f800000 || uz&0x7f800000 == 0x7f800000 || uyaw&0x7f800000 == 0x7f800000 || uspd&0x7f800000 == 0x7f800000 {
				return ErrInvalidFloat
			}
			n.NPCIdx = nb[0]
			n.X = math.Float32frombits(ux)
			n.Y = math.Float32frombits(uy)
			n.Z = math.Float32frombits(uz)
			n.Yaw = math.Float32frombits(uyaw)
			n.MoveSpeed = math.Float32frombits(uspd)
			n.State = nb[21]
		}
	} else if reuse {
		out.NPCs = out.NPCs[:0]
	} else {
		out.NPCs = nil
	}

	if r.remaining() > 0 {
		petCount, err := r.readU8()
		if err != nil {
			return err
		}
		if int(petCount) > MaxPetEntities {
			return ErrLimitExceed
		}
		if petCount > 0 {
			if cap(out.Pets) < int(petCount) {
				out.Pets = make([]PetSnapshot, petCount)
			} else {
				out.Pets = out.Pets[:petCount]
			}
			for i := range int(petCount) {
				pt := &out.Pets[i]
				if r.pos+10 > len(r.b) {
					return ErrTruncated
				}
				ph := r.b[r.pos : r.pos+10]
				r.pos += 10
				pt.EntityID = binary.LittleEndian.Uint32(ph[0:4])
				pt.OwnerPeer = binary.LittleEndian.Uint32(ph[4:8])
				pt.Kind = ph[8]
				pt.ModelID = ph[9]
				if err = r.readStringInto(&pt.Name, MaxNameLen); err != nil {
					return err
				}
				if r.pos+26 > len(r.b) {
					return ErrTruncated
				}
				pb := r.b[r.pos : r.pos+26]
				r.pos += 26
				ux := binary.LittleEndian.Uint32(pb[0:4])
				uy := binary.LittleEndian.Uint32(pb[4:8])
				uz := binary.LittleEndian.Uint32(pb[8:12])
				uyaw := binary.LittleEndian.Uint32(pb[12:16])
				if ux&0x7f800000 == 0x7f800000 || uy&0x7f800000 == 0x7f800000 || uz&0x7f800000 == 0x7f800000 || uyaw&0x7f800000 == 0x7f800000 {
					return ErrInvalidFloat
				}
				pt.X = math.Float32frombits(ux)
				pt.Y = math.Float32frombits(uy)
				pt.Z = math.Float32frombits(uz)
				pt.Yaw = math.Float32frombits(uyaw)
				pt.HP = int32(binary.LittleEndian.Uint32(pb[16:20]))
				pt.MaxHP = int32(binary.LittleEndian.Uint32(pb[20:24]))
				pt.TimeLeftSec = pb[24]
				pt.Flags = pb[25]
			}
		} else if reuse {
			out.Pets = out.Pets[:0]
		} else {
			out.Pets = nil
		}
	} else if reuse {
		out.Pets = out.Pets[:0]
	} else {
		out.Pets = nil
	}

	if r.remaining() > 0 {
		weFlag, err := r.readU8()
		if err != nil {
			return err
		}
		if weFlag&1 != 0 {
			we := out.WorldEvent
			if we == nil {
				we = new(WorldEventSnapshot)
				out.WorldEvent = we
			}
			we.Active = true
			we.Completed = weFlag&2 != 0
			if we.EventIdx, err = r.readU8(); err != nil {
				return err
			}
			if we.X, err = r.readF32(); err != nil {
				return err
			}
			if we.Y, err = r.readF32(); err != nil {
				return err
			}
			if we.Z, err = r.readF32(); err != nil {
				return err
			}
			if we.Radius, err = r.readF32(); err != nil {
				return err
			}
			if we.Progress, err = r.readU16(); err != nil {
				return err
			}
			if we.Goal, err = r.readU16(); err != nil {
				return err
			}
			if we.TimeLeftSec, err = r.readU16(); err != nil {
				return err
			}
		} else {
			out.WorldEvent = nil
		}
	} else {
		out.WorldEvent = nil
	}

	out.Boss.TelegraphInnerRadius = 0
	if r.remaining() > 0 {
		inner, err := r.readF32()
		if err != nil {
			return err
		}
		if inner < 0 {
			return fmt.Errorf("%w: negative telegraph inner radius", ErrBadMessage)
		}
		out.Boss.TelegraphInnerRadius = inner
	}

	switch {
	case r.remaining() > 0:
		ext, err := r.readExt(out.Ext)
		if err != nil {
			return err
		}
		out.Ext = ext
	case reuse:
		out.Ext = out.Ext[:0]
	default:
		out.Ext = nil
	}
	return nil
}

// EncodeCommand serializes a reliable client Command.
func EncodeCommand(c Command) []byte {
	var ext []ExtField
	if c.Ext != nil {
		ext = *c.Ext
	}
	if c.Ref == 0 && len(ext) == 0 {
		return []byte{MsgCommand, c.Kind, c.Arg}
	}
	return appendExt(binary.LittleEndian.AppendUint16([]byte{MsgCommand, c.Kind, c.Arg}, c.Ref), ext)
}

// DecodeCommand parses a client Command packet: the legacy 3-byte layout, or a trailing little-endian Ref after it.
func DecodeCommand(data []byte) (Command, error) {
	if len(data) < 3 {
		return Command{}, ErrTruncated
	}
	if data[0] != MsgCommand {
		return Command{}, fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	cmd := Command{Kind: data[1], Arg: data[2]}
	switch {
	case len(data) == 4:
		return Command{}, ErrTruncated
	case len(data) >= 5:
		cmd.Ref = binary.LittleEndian.Uint16(data[3:5])
	}
	if len(data) > 5 {
		r := reader{b: data[5:]}
		ext, err := r.readExt(nil)
		if err != nil {
			return Command{}, err
		}
		if len(ext) > 0 {
			cmd.Ext = &ext
		}
	}
	return cmd, nil
}

// EncodeProfile serializes a character ProfileUpdate packet into a newly allocated buffer.
func EncodeProfile(p ProfileUpdate) []byte {
	return EncodeProfileAppend(nil, p)
}

// EncodeProfileAppend appends a serialized ProfileUpdate packet to dst.
func EncodeProfileAppend(dst []byte, p ProfileUpdate) []byte {
	bag := p.Bag
	if len(bag) > MaxBagItems {
		bag = bag[:MaxBagItems]
	}
	quests := p.Quests
	if len(quests) > MaxQuests {
		quests = quests[:MaxQuests]
	}
	est := 512 + len(bag)*24 + len(quests)*48 + len(p.Bank)*24 + len(p.Friends)*36
	if p.Ops != nil {
		est += 384
	}
	if p.Realm != nil {
		est += 128
	}
	if cap(dst)-len(dst) < est {
		grown := make([]byte, len(dst), len(dst)+est)
		copy(grown, dst)
		dst = grown
	}
	buf := dst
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
	buf = binary.LittleEndian.AppendUint16(buf, p.SkyseedMask)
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
		buf = append(buf, ip.OwnedKeyLevel, ip.KeystoneWing, ip.DungeonLockMask, ip.RaidResetsUsed)
	}
	if p.Economy == nil {
		buf = append(buf, 0)
	} else {
		ec := p.Economy
		ecFlag := uint8(1)
		if ec.Trade != nil {
			ecFlag |= 2
		}
		if ec.Wish != nil {
			ecFlag |= 4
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
		if ec.Wish != nil {
			wv := ec.Wish
			buf = binary.LittleEndian.AppendUint32(buf, wv.Seq)
			buf = append(buf, wv.Pity5, wv.Pity4)
			pulls := wv.Pulls
			if len(pulls) > MaxWishPulls {
				pulls = pulls[:MaxWishPulls]
			}
			buf = append(buf, uint8(len(pulls)))
			for _, pl := range pulls {
				buf = append(buf, pl.Stars)
				buf = appendString(buf, clampStr(pl.ItemID, MaxItemIDLen))
				buf = binary.LittleEndian.AppendUint16(buf, pl.Qty)
			}
		}
	}
	if p.Professions == nil {
		buf = append(buf, 0)
	} else {
		pr := p.Professions
		prFlag := uint8(1)
		if pr.Specs != [6]uint8{} {
			prFlag |= 2
		}
		if pr.GatherResetUsed {
			prFlag |= 4
		}
		buf = append(buf, prFlag)
		for i := range 6 {
			buf = binary.LittleEndian.AppendUint16(buf, pr.Levels[i])
		}
		for i := range 6 {
			buf = binary.LittleEndian.AppendUint16(buf, pr.XPs[i])
		}
		buf = binary.LittleEndian.AppendUint16(buf, pr.GatheredMask)
		buf = binary.LittleEndian.AppendUint32(buf, pr.TotalGathered)
		buf = binary.LittleEndian.AppendUint32(buf, pr.TotalCrafted)
		if prFlag&2 != 0 {
			buf = append(buf, pr.Specs[:]...)
		}
	}
	if p.Pets == nil {
		buf = append(buf, 0)
	} else {
		ps := p.Pets
		psFlag := uint8(1)
		if ps.Duel != nil {
			psFlag |= 2
		}
		if ps.BeastSpecCD > 0 {
			psFlag |= 4
		}
		buf = append(buf, psFlag)
		buf = binary.LittleEndian.AppendUint16(buf, ps.UnlockedBattleMask)
		buf = append(buf, ps.ActiveBattlePet)
		buf = append(buf, ps.BattleLevels[:]...)
		buf = append(buf, ps.BattleXPs[:]...)
		buf = binary.LittleEndian.AppendUint16(buf, ps.DuelWins)
		buf = append(buf, ps.TamedBeastMask, ps.ActiveBeast, ps.BeastStance)
		buf = binary.LittleEndian.AppendUint32(buf, uint32(ps.BeastHP))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(ps.BeastMaxHP))
		buf = append(buf, ps.SummonCDs[:]...)
		if ps.Duel != nil {
			dl := ps.Duel
			buf = append(buf, dl.WildIdx)
			buf = appendString(buf, clampStr(dl.WildName, MaxNameLen))
			buf = append(buf, dl.WildLevel)
			buf = binary.LittleEndian.AppendUint16(buf, dl.MyHP)
			buf = binary.LittleEndian.AppendUint16(buf, dl.MyMaxHP)
			buf = binary.LittleEndian.AppendUint16(buf, dl.WildHP)
			buf = binary.LittleEndian.AppendUint16(buf, dl.WildMaxHP)
			buf = append(buf, dl.Turn, dl.Outcome)
			buf = appendString(buf, clampStr(dl.LastLog, MaxMailSubjectLen))
		}
		if psFlag&4 != 0 {
			buf = append(buf, ps.BeastSpecCD)
		}
	}
	if p.Achievements == nil {
		buf = append(buf, 0)
	} else {
		ac := p.Achievements
		buf = append(buf, 1)
		buf = binary.LittleEndian.AppendUint32(buf, ac.CompletedMask)
		buf = binary.LittleEndian.AppendUint32(buf, ac.ClaimedMask)
		buf = binary.LittleEndian.AppendUint16(buf, ac.UnlockedTitleMask)
		buf = append(buf, ac.ActiveTitle, ac.VisitedBiomeMask, ac.ExploreClaimedMask)
		buf = binary.LittleEndian.AppendUint16(buf, ac.TotalPoints)
		for i := range MaxAchievements {
			buf = binary.LittleEndian.AppendUint32(buf, ac.Progress[i])
		}
		buf = append(buf, ac.BiomePct[:]...)
		st := ac.Stats
		buf = binary.LittleEndian.AppendUint32(buf, st.TotalKills)
		buf = binary.LittleEndian.AppendUint32(buf, st.BossKills)
		buf = binary.LittleEndian.AppendUint32(buf, st.WorldBossKills)
		buf = binary.LittleEndian.AppendUint64(buf, st.TotalDamageDealt)
		buf = binary.LittleEndian.AppendUint64(buf, st.TotalHealingDone)
		buf = binary.LittleEndian.AppendUint64(buf, st.TotalDamageTaken)
		buf = binary.LittleEndian.AppendUint32(buf, st.TotalCrits)
		buf = binary.LittleEndian.AppendUint32(buf, st.TotalReactions)
		buf = binary.LittleEndian.AppendUint32(buf, st.DistanceMeters)
		buf = binary.LittleEndian.AppendUint32(buf, st.GlideSeconds)
		buf = binary.LittleEndian.AppendUint32(buf, st.PlayTimeSec)
		buf = binary.LittleEndian.AppendUint32(buf, st.TotalWishes)
		buf = binary.LittleEndian.AppendUint64(buf, st.TotalGoldEarned)
		buf = binary.LittleEndian.AppendUint32(buf, st.GuildDonates)
		buf = binary.LittleEndian.AppendUint32(buf, st.MailsClaimed)
	}
	if p.Events == nil {
		buf = append(buf, 0)
	} else {
		ev := p.Events
		evFlags := uint8(1)
		if ev.CheckInClaimedToday {
			evFlags |= 2
		}
		if ev.WorldEventRewardReady {
			evFlags |= 4
		}
		buf = append(buf, evFlags, ev.FestivalID, ev.CheckInDays)
		buf = binary.LittleEndian.AppendUint32(buf, ev.FestivalTokens)
		for i := range 4 {
			buf = binary.LittleEndian.AppendUint16(buf, ev.FestQuestProg[i])
		}
		buf = append(buf, ev.FestQuestClaimedMask)
		buf = binary.LittleEndian.AppendUint16(buf, ev.WorldEventsCompleted)
		buf = append(buf, ev.SeasonLevel)
		buf = binary.LittleEndian.AppendUint16(buf, ev.SeasonXP)
		buf = binary.LittleEndian.AppendUint16(buf, ev.SeasonRating)
		buf = binary.LittleEndian.AppendUint16(buf, ev.SeasonPassClaimedMask)
		for i := range 4 {
			buf = binary.LittleEndian.AppendUint16(buf, ev.SeasonChallengeProg[i])
		}
		buf = append(buf, ev.SeasonChallengeClaimedMask)
	}
	if p.Ops == nil {
		buf = append(buf, 0)
	} else {
		op := p.Ops
		opFlag := uint8(1)
		if op.IsGM {
			opFlag |= 2
		}
		if op.Muted {
			opFlag |= 4
		}
		if op.Banned {
			opFlag |= 8
		}
		buf = append(buf, opFlag)
		buf = appendString(buf, clampStr(op.BanReason, MaxNoticeLen))
		buf = binary.LittleEndian.AppendUint16(buf, op.MallBoughtMask)
		buf = append(buf, op.GiftRedeemedMask)
		buf = binary.LittleEndian.AppendUint16(buf, op.AntiCheatScore)
		buf = append(buf, op.AntiCheatFlags)
		alerts := op.AntiCheatAlerts
		if len(alerts) > 6 {
			alerts = alerts[:6]
		}
		buf = append(buf, uint8(len(alerts)))
		for _, al := range alerts {
			buf = appendString(buf, clampStr(al, MaxNoticeLen))
		}
		anns := op.Announcements
		if len(anns) > 6 {
			anns = anns[:6]
		}
		buf = append(buf, uint8(len(anns)))
		for _, an := range anns {
			buf = binary.LittleEndian.AppendUint16(buf, an.ID)
			buf = append(buf, an.Kind)
			buf = appendString(buf, clampStr(an.Title, MaxNoticeLen))
			buf = appendString(buf, clampStr(an.Body, MaxChatLen))
		}
		reps := op.Reports
		if len(reps) > 8 {
			reps = reps[:8]
		}
		buf = append(buf, uint8(len(reps)))
		for _, rp := range reps {
			buf = binary.LittleEndian.AppendUint16(buf, rp.ID)
			buf = appendString(buf, clampStr(rp.Reporter, MaxNameLen))
			buf = appendString(buf, clampStr(rp.Target, MaxNameLen))
			buf = appendString(buf, clampStr(rp.Reason, MaxNoticeLen))
			buf = append(buf, rp.Status)
		}
		bans := op.Bans
		if len(bans) > 8 {
			bans = bans[:8]
		}
		buf = append(buf, uint8(len(bans)))
		for _, bn := range bans {
			buf = appendString(buf, clampStr(bn.Target, MaxNameLen))
			buf = append(buf, bn.Kind)
			buf = appendString(buf, clampStr(bn.Reason, MaxNoticeLen))
			buf = binary.LittleEndian.AppendUint16(buf, bn.RemainingMin)
		}
	}
	if p.Realm == nil {
		buf = append(buf, 0)
	} else {
		rm := p.Realm
		rFlag := uint8(1)
		if rm.WeeklyRankClaimed {
			rFlag |= 2
		}
		buf = append(buf, rFlag)
		buf = binary.LittleEndian.AppendUint16(buf, rm.ArenaRating)
		buf = binary.LittleEndian.AppendUint16(buf, rm.ArenaWins)
		buf = binary.LittleEndian.AppendUint16(buf, rm.ArenaLosses)
		buf = append(buf, rm.ArenaStreak)
		buf = binary.LittleEndian.AppendUint16(buf, rm.BGWins)
		buf = binary.LittleEndian.AppendUint16(buf, rm.DuelWins)
		buf = append(buf, rm.PvPRank, rm.HonorBoughtMask)
		buf = appendString(buf, clampStr(rm.LastPvPSummary, MaxNoticeLen))
		for i := range 4 {
			buf = binary.LittleEndian.AppendUint16(buf, rm.FactionRep[i])
		}
		buf = binary.LittleEndian.AppendUint16(buf, rm.FactionClaimedMask)
		buf = append(buf, rm.HomeLevel)
		buf = binary.LittleEndian.AppendUint16(buf, rm.HomeProsperity)
		for i := range 6 {
			buf = append(buf, rm.HomeFurniture[i])
		}
		buf = binary.LittleEndian.AppendUint16(buf, rm.HomeHarvestCount)
		for i := range 4 {
			buf = append(buf, rm.SelfRanks[i])
		}
		buf = binary.LittleEndian.AppendUint32(buf, rm.PowerScore)
		buf = binary.LittleEndian.AppendUint16(buf, rm.CodexUnlockedMask)
		buf = binary.LittleEndian.AppendUint16(buf, rm.CodexClaimedMask)
		for i := range 8 {
			buf = binary.LittleEndian.AppendUint16(buf, rm.CodexKills[i])
		}
	}
	// The extension block (ext.go) follows the always-present SocialView flag as the final trailer.
	return appendExt(appendSocialView(buf, p.Social), p.Ext)
}

// appendSocialView appends the optional SocialView tail section (a 0 flag byte when absent).
func appendSocialView(buf []byte, sv *SocialView) []byte {
	if sv == nil {
		return append(buf, 0)
	}
	flag := uint8(1)
	if sv.PvPPractice {
		flag |= 2
	}
	if sv.Transfer != nil {
		flag |= 4
	}
	inviteFrom := clampStr(sv.PartyInviteFrom, MaxNameLen)
	if inviteFrom != "" {
		flag |= 8
	}
	buf = append(buf, flag)
	roster := sv.GuildMembers
	if len(roster) > MaxGuildRoster {
		roster = roster[:MaxGuildRoster]
	}
	buf = append(buf, uint8(len(roster)))
	for _, m := range roster {
		buf = appendString(buf, clampStr(m.Name, MaxNameLen))
		buf = append(buf, m.Class)
		buf = binary.LittleEndian.AppendUint16(buf, m.Level)
		online := uint8(0)
		if m.Online {
			online = 1
		}
		buf = append(buf, m.Rank, online)
		buf = appendString(buf, clampStr(m.Zone, MaxNameLen))
	}
	dir := sv.GuildDirectory
	if len(dir) > MaxGuildDirectory {
		dir = dir[:MaxGuildDirectory]
	}
	buf = append(buf, uint8(len(dir)))
	for _, g := range dir {
		buf = appendString(buf, clampStr(g.Name, MaxNameLen))
		buf = appendString(buf, clampStr(g.Tag, MaxNameLen))
		buf = binary.LittleEndian.AppendUint16(buf, g.Level)
		open := uint8(0)
		if g.Open {
			open = 1
		}
		buf = append(buf, g.Members, open)
	}
	buf = appendStringList(buf, sv.GuildInvites, MaxGuildInvites)
	for b := range LeaderboardCount {
		rows := sv.Leaderboards[b]
		if len(rows) > MaxLeaderboardRows {
			rows = rows[:MaxLeaderboardRows]
		}
		buf = append(buf, uint8(len(rows)))
		for _, r := range rows {
			buf = appendString(buf, clampStr(r.Name, MaxNameLen))
			buf = append(buf, r.Class)
			buf = binary.LittleEndian.AppendUint32(buf, r.Score)
		}
		buf = binary.LittleEndian.AppendUint16(buf, sv.BoardRanks[b])
	}
	buf = appendStringList(buf, sv.DuelCandidates, MaxDuelCandidates)
	buf = appendString(buf, clampStr(sv.DuelFrom, MaxNameLen))
	buf = append(buf, sv.PvPQueue)
	buf = binary.LittleEndian.AppendUint16(buf, sv.PvPQueueSec)
	buf = appendString(buf, clampStr(sv.PvPMatch, MaxNoticeLen))
	buf = appendStringList(buf, sv.LFGHumans, MaxLFGHumans)
	buf = append(buf, sv.AuctionPage, sv.AuctionPages)
	if sv.Transfer != nil {
		buf = binary.LittleEndian.AppendUint32(buf, sv.Transfer.Seq)
		buf = appendString(buf, clampStr(sv.Transfer.Tag, MaxRoomTagLen))
		buf = appendString(buf, clampStr(sv.Transfer.Reason, MaxNoticeLen))
	}
	if inviteFrom != "" {
		buf = appendString(buf, inviteFrom)
	}
	return buf
}

func appendStringList(buf []byte, list []string, maxN int) []byte {
	if len(list) > maxN {
		list = list[:maxN]
	}
	buf = append(buf, uint8(len(list)))
	for _, s := range list {
		buf = appendString(buf, clampStr(s, MaxNameLen))
	}
	return buf
}

func (r *reader) readStringList(maxN int) ([]string, error) {
	n, err := r.readU8()
	if err != nil {
		return nil, err
	}
	if int(n) > maxN {
		return nil, ErrLimitExceed
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]string, n)
	for i := range out {
		if out[i], err = r.readString(MaxNameLen); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// readSocialView decodes the SocialView tail section written by appendSocialView.
func (r *reader) readSocialView() (*SocialView, error) {
	flag, err := r.readU8()
	if err != nil || flag&1 == 0 {
		return nil, err
	}
	sv := &SocialView{PvPPractice: flag&2 != 0}
	n, err := r.readU8()
	if err != nil {
		return nil, err
	}
	if int(n) > MaxGuildRoster {
		return nil, ErrLimitExceed
	}
	for range int(n) {
		var m GuildMemberView
		if m.Name, err = r.readString(MaxNameLen); err != nil {
			return nil, err
		}
		if m.Class, err = r.readU8(); err != nil {
			return nil, err
		}
		if m.Level, err = r.readU16(); err != nil {
			return nil, err
		}
		if m.Rank, err = r.readU8(); err != nil {
			return nil, err
		}
		online, err := r.readU8()
		if err != nil {
			return nil, err
		}
		m.Online = online != 0
		if m.Zone, err = r.readString(MaxNameLen); err != nil {
			return nil, err
		}
		sv.GuildMembers = append(sv.GuildMembers, m)
	}
	if n, err = r.readU8(); err != nil {
		return nil, err
	}
	if int(n) > MaxGuildDirectory {
		return nil, ErrLimitExceed
	}
	for range int(n) {
		var g GuildDirectoryView
		if g.Name, err = r.readString(MaxNameLen); err != nil {
			return nil, err
		}
		if g.Tag, err = r.readString(MaxNameLen); err != nil {
			return nil, err
		}
		if g.Level, err = r.readU16(); err != nil {
			return nil, err
		}
		if g.Members, err = r.readU8(); err != nil {
			return nil, err
		}
		open, err := r.readU8()
		if err != nil {
			return nil, err
		}
		g.Open = open != 0
		sv.GuildDirectory = append(sv.GuildDirectory, g)
	}
	if sv.GuildInvites, err = r.readStringList(MaxGuildInvites); err != nil {
		return nil, err
	}
	for b := range LeaderboardCount {
		if n, err = r.readU8(); err != nil {
			return nil, err
		}
		if int(n) > MaxLeaderboardRows {
			return nil, ErrLimitExceed
		}
		for range int(n) {
			var row LeaderboardRowView
			if row.Name, err = r.readString(MaxNameLen); err != nil {
				return nil, err
			}
			if row.Class, err = r.readU8(); err != nil {
				return nil, err
			}
			if row.Score, err = r.readU32(); err != nil {
				return nil, err
			}
			sv.Leaderboards[b] = append(sv.Leaderboards[b], row)
		}
		if sv.BoardRanks[b], err = r.readU16(); err != nil {
			return nil, err
		}
	}
	if sv.DuelCandidates, err = r.readStringList(MaxDuelCandidates); err != nil {
		return nil, err
	}
	if sv.DuelFrom, err = r.readString(MaxNameLen); err != nil {
		return nil, err
	}
	if sv.PvPQueue, err = r.readU8(); err != nil {
		return nil, err
	}
	if sv.PvPQueueSec, err = r.readU16(); err != nil {
		return nil, err
	}
	if sv.PvPMatch, err = r.readString(MaxNoticeLen); err != nil {
		return nil, err
	}
	if sv.LFGHumans, err = r.readStringList(MaxLFGHumans); err != nil {
		return nil, err
	}
	if sv.AuctionPage, err = r.readU8(); err != nil {
		return nil, err
	}
	if sv.AuctionPages, err = r.readU8(); err != nil {
		return nil, err
	}
	if flag&4 != 0 {
		t := &RoomTransferView{}
		if t.Seq, err = r.readU32(); err != nil {
			return nil, err
		}
		if t.Tag, err = r.readString(MaxRoomTagLen); err != nil {
			return nil, err
		}
		if t.Reason, err = r.readString(MaxNoticeLen); err != nil {
			return nil, err
		}
		sv.Transfer = t
	}
	if flag&8 != 0 {
		if sv.PartyInviteFrom, err = r.readString(MaxNameLen); err != nil {
			return nil, err
		}
	}
	return sv, nil
}

// DecodeProfile parses a ProfileUpdate packet.
func DecodeProfile(data []byte) (ProfileUpdate, error) {
	if len(data) < 1 {
		return ProfileUpdate{}, ErrTruncated
	}
	if data[0] != MsgProfile {
		return ProfileUpdate{}, fmt.Errorf("%w: got %d", ErrBadMessage, data[0])
	}
	r := reader{b: data[1:], wire: string(data[1:])}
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
	if out.SkyseedMask, err = r.readU16(); err != nil {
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
		// The encoder writes a guild block only for a named guild, so a present guild without a name is malformed (found by FuzzDecodeProfile).
		if gv.Name == "" {
			return ProfileUpdate{}, ErrBadMessage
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
		// The encoder writes a party block only for a named party (found by FuzzDecodeProfile).
		if pv.Name == "" {
			return ProfileUpdate{}, ErrBadMessage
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
		// The encoder omits an idle queue, so a present queue block in the idle state is malformed (found by FuzzDecodeProfile).
		if qv.State == QueueStateIdle {
			return ProfileUpdate{}, ErrBadMessage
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
		if ip.OwnedKeyLevel, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if ip.KeystoneWing, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if ip.DungeonLockMask, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		if ip.RaidResetsUsed, err = r.readU8(); err != nil {
			return ProfileUpdate{}, err
		}
		out.InstanceProgress = ip
	}
	if r.remaining() > 0 {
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
			if ecFlag&4 != 0 {
				wv := &WishView{}
				if wv.Seq, err = r.readU32(); err != nil {
					return ProfileUpdate{}, err
				}
				if wv.Pity5, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
				if wv.Pity4, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
				if wv.Pity5 > MaxWishPity5 || wv.Pity4 > MaxWishPity4 {
					return ProfileUpdate{}, ErrLimitExceed
				}
				wCnt, err := r.readU8()
				if err != nil {
					return ProfileUpdate{}, err
				}
				if int(wCnt) > MaxWishPulls {
					return ProfileUpdate{}, ErrLimitExceed
				}
				if wCnt > 0 {
					wv.Pulls = make([]WishPullView, wCnt)
					for i := range int(wCnt) {
						if wv.Pulls[i].Stars, err = r.readU8(); err != nil {
							return ProfileUpdate{}, err
						}
						if wv.Pulls[i].Stars < 3 || wv.Pulls[i].Stars > 5 {
							return ProfileUpdate{}, ErrLimitExceed
						}
						if wv.Pulls[i].ItemID, err = r.readString(MaxItemIDLen); err != nil {
							return ProfileUpdate{}, err
						}
						if wv.Pulls[i].Qty, err = r.readU16(); err != nil {
							return ProfileUpdate{}, err
						}
					}
				}
				ec.Wish = wv
			}
			out.Economy = ec
		}
	}
	if r.remaining() > 0 {
		prFlag, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if prFlag&1 != 0 {
			pr := &ProfessionView{GatherResetUsed: prFlag&4 != 0}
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
			if prFlag&2 != 0 {
				for i := range 6 {
					if pr.Specs[i], err = r.readU8(); err != nil {
						return ProfileUpdate{}, err
					}
				}
			}
			out.Professions = pr
		}
	}
	if r.remaining() > 0 {
		psFlag, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if psFlag&1 != 0 {
			ps := &PetSystemView{}
			if ps.UnlockedBattleMask, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if ps.ActiveBattlePet, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			for i := range 6 {
				if ps.BattleLevels[i], err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			for i := range 6 {
				if ps.BattleXPs[i], err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			if ps.DuelWins, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if ps.TamedBeastMask, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ps.ActiveBeast, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ps.BeastStance, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if hp, err := r.readU32(); err != nil {
				return ProfileUpdate{}, err
			} else {
				ps.BeastHP = int32(hp)
			}
			if mhp, err := r.readU32(); err != nil {
				return ProfileUpdate{}, err
			} else {
				ps.BeastMaxHP = int32(mhp)
			}
			for i := range 4 {
				if ps.SummonCDs[i], err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			if psFlag&2 != 0 {
				dl := &PetDuelView{}
				if dl.WildIdx, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.WildName, err = r.readString(MaxNameLen); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.WildLevel, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.MyHP, err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.MyMaxHP, err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.WildHP, err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.WildMaxHP, err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.Turn, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.Outcome, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
				if dl.LastLog, err = r.readString(MaxMailSubjectLen); err != nil {
					return ProfileUpdate{}, err
				}
				ps.Duel = dl
			}
			if psFlag&4 != 0 {
				if ps.BeastSpecCD, err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			out.Pets = ps
		}
	}
	if r.remaining() > 0 {
		acFlag, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if acFlag != 0 {
			ac := &AchievementSystemView{}
			if ac.CompletedMask, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if ac.ClaimedMask, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if ac.UnlockedTitleMask, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if ac.ActiveTitle, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ac.VisitedBiomeMask, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ac.ExploreClaimedMask, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ac.TotalPoints, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			for i := range MaxAchievements {
				if ac.Progress[i], err = r.readU32(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			for i := range 4 {
				if ac.BiomePct[i], err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			st := &ac.Stats
			if st.TotalKills, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.BossKills, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.WorldBossKills, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.TotalDamageDealt, err = r.readU64(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.TotalHealingDone, err = r.readU64(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.TotalDamageTaken, err = r.readU64(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.TotalCrits, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.TotalReactions, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.DistanceMeters, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.GlideSeconds, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.PlayTimeSec, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.TotalWishes, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.TotalGoldEarned, err = r.readU64(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.GuildDonates, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if st.MailsClaimed, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			out.Achievements = ac
		}
	}
	if r.remaining() > 0 {
		evFlags, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if evFlags&1 != 0 {
			ev := &EventSystemView{
				CheckInClaimedToday:   evFlags&2 != 0,
				WorldEventRewardReady: evFlags&4 != 0,
			}
			if ev.FestivalID, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ev.CheckInDays, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ev.FestivalTokens, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			for i := range 4 {
				if ev.FestQuestProg[i], err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			if ev.FestQuestClaimedMask, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ev.WorldEventsCompleted, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if ev.SeasonLevel, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if ev.SeasonXP, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if ev.SeasonRating, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if ev.SeasonPassClaimedMask, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			for i := range 4 {
				if ev.SeasonChallengeProg[i], err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			if ev.SeasonChallengeClaimedMask, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			out.Events = ev
		}
	}
	if r.remaining() > 0 {
		opFlag, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if opFlag&1 != 0 {
			op := &OpsSystemView{
				IsGM:   opFlag&2 != 0,
				Muted:  opFlag&4 != 0,
				Banned: opFlag&8 != 0,
			}
			if op.BanReason, err = r.readString(MaxNoticeLen); err != nil {
				return ProfileUpdate{}, err
			}
			if op.MallBoughtMask, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if op.GiftRedeemedMask, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if op.AntiCheatScore, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if op.AntiCheatFlags, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			alCnt, err := r.readU8()
			if err != nil {
				return ProfileUpdate{}, err
			}
			if alCnt > 6 {
				return ProfileUpdate{}, ErrLimitExceed
			}
			if alCnt > 0 {
				op.AntiCheatAlerts = make([]string, alCnt)
				for i := range int(alCnt) {
					if op.AntiCheatAlerts[i], err = r.readString(MaxNoticeLen); err != nil {
						return ProfileUpdate{}, err
					}
				}
			}
			anCnt, err := r.readU8()
			if err != nil {
				return ProfileUpdate{}, err
			}
			if anCnt > 6 {
				return ProfileUpdate{}, ErrLimitExceed
			}
			if anCnt > 0 {
				op.Announcements = make([]AnnouncementView, anCnt)
				for i := range int(anCnt) {
					if op.Announcements[i].ID, err = r.readU16(); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Announcements[i].Kind, err = r.readU8(); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Announcements[i].Title, err = r.readString(MaxNoticeLen); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Announcements[i].Body, err = r.readString(MaxChatLen); err != nil {
						return ProfileUpdate{}, err
					}
				}
			}
			rpCnt, err := r.readU8()
			if err != nil {
				return ProfileUpdate{}, err
			}
			if rpCnt > 8 {
				return ProfileUpdate{}, ErrLimitExceed
			}
			if rpCnt > 0 {
				op.Reports = make([]PlayerReportView, rpCnt)
				for i := range int(rpCnt) {
					if op.Reports[i].ID, err = r.readU16(); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Reports[i].Reporter, err = r.readString(MaxNameLen); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Reports[i].Target, err = r.readString(MaxNameLen); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Reports[i].Reason, err = r.readString(MaxNoticeLen); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Reports[i].Status, err = r.readU8(); err != nil {
						return ProfileUpdate{}, err
					}
				}
			}
			bnCnt, err := r.readU8()
			if err != nil {
				return ProfileUpdate{}, err
			}
			if bnCnt > 8 {
				return ProfileUpdate{}, ErrLimitExceed
			}
			if bnCnt > 0 {
				op.Bans = make([]BanRecordView, bnCnt)
				for i := range int(bnCnt) {
					if op.Bans[i].Target, err = r.readString(MaxNameLen); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Bans[i].Kind, err = r.readU8(); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Bans[i].Reason, err = r.readString(MaxNoticeLen); err != nil {
						return ProfileUpdate{}, err
					}
					if op.Bans[i].RemainingMin, err = r.readU16(); err != nil {
						return ProfileUpdate{}, err
					}
				}
			}
			out.Ops = op
		}
	}
	if r.remaining() > 0 {
		rFlag, err := r.readU8()
		if err != nil {
			return ProfileUpdate{}, err
		}
		if rFlag&1 != 0 {
			rm := &RealmSystemView{
				WeeklyRankClaimed: rFlag&2 != 0,
			}
			if rm.ArenaRating, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.ArenaWins, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.ArenaLosses, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.ArenaStreak, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.BGWins, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.DuelWins, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.PvPRank, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.HonorBoughtMask, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.LastPvPSummary, err = r.readString(MaxNoticeLen); err != nil {
				return ProfileUpdate{}, err
			}
			for i := range 4 {
				if rm.FactionRep[i], err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			if rm.FactionClaimedMask, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.HomeLevel, err = r.readU8(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.HomeProsperity, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			for i := range 6 {
				if rm.HomeFurniture[i], err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			if rm.HomeHarvestCount, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			for i := range 4 {
				if rm.SelfRanks[i], err = r.readU8(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			if rm.PowerScore, err = r.readU32(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.CodexUnlockedMask, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			if rm.CodexClaimedMask, err = r.readU16(); err != nil {
				return ProfileUpdate{}, err
			}
			for i := range 8 {
				if rm.CodexKills[i], err = r.readU16(); err != nil {
					return ProfileUpdate{}, err
				}
			}
			out.Realm = rm
		}
	}
	if r.remaining() > 0 {
		sv, err := r.readSocialView()
		if err != nil {
			return ProfileUpdate{}, err
		}
		out.Social = sv
	}
	if r.remaining() > 0 {
		ext, err := r.readExt(nil)
		if err != nil {
			return ProfileUpdate{}, err
		}
		out.Ext = ext
	}
	return out, nil
}

// ChatMessage carries a chat line or server command output (e.g. /roll). Channel selects who receives it (ChatChannelSay is the sender's room) and Target names the whisper recipient (or, on a delivered whisper, the other party).
type ChatMessage struct {
	Sender  string
	Text    string
	System  bool
	Channel uint8
	Target  string
}

// EncodeChat serializes a ChatMessage packet. Channel and Target are an optional trailer that is only written when set, so say-channel lines keep the original wire layout and older decoders ignore the trailer.
func EncodeChat(m ChatMessage) []byte {
	sender := clampStr(m.Sender, MaxNameLen)
	text := clampStr(m.Text, MaxChatLen)
	target := clampStr(m.Target, MaxNameLen)
	buf := make([]byte, 0, 6+len(sender)+len(text)+len(target))
	buf = append(buf, MsgChat)
	if m.System {
		buf = append(buf, 1)
	} else {
		buf = append(buf, 0)
	}
	buf = appendString(buf, sender)
	buf = appendString(buf, text)
	if m.Channel != ChatChannelSay || target != "" {
		buf = append(buf, m.Channel)
		buf = appendString(buf, target)
	}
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
	msg := ChatMessage{
		Sender: sender,
		Text:   text,
		System: sysFlag != 0,
	}
	if r.remaining() > 0 {
		if msg.Channel, err = r.readU8(); err != nil {
			return ChatMessage{}, err
		}
		if msg.Channel >= ChatChannelCount {
			return ChatMessage{}, fmt.Errorf("%w: chat channel %d", ErrBadMessage, msg.Channel)
		}
		if msg.Target, err = r.readString(MaxNameLen); err != nil {
			return ChatMessage{}, err
		}
	}
	return msg, nil
}

// Room kinds carried in RoomSummary.Kind.
const (
	// RoomKindStandalone is a tagged (or quick-join without hubs) room that switches its whole group between the open world and a dungeon together.
	RoomKindStandalone uint8 = 0
	// RoomKindHub is one shard of the shared open world; joining with an empty room tag lands in one.
	RoomKindHub uint8 = 1
	// RoomKindInstance is a private per-party dungeon or raid instance.
	RoomKindInstance uint8 = 2
	// RoomKindCount is the number of defined room kinds; decoders reject anything at or above it.
	RoomKindCount uint8 = 3
)

// RoomSummary describes one active server room returned in a MsgRoomList reply.
type RoomSummary struct {
	RoomID   uint64
	Tag      string
	Members  uint8
	Capacity uint8
	Kind     uint8 // RoomKind*
}

// EncodeRoomList serializes a room list request (empty slice) or response. The room kinds follow the entries as one byte per room, a trailer older decoders stop before.
func EncodeRoomList(rooms []RoomSummary) []byte {
	if len(rooms) > MaxRoomsList {
		rooms = rooms[:MaxRoomsList]
	}
	buf := make([]byte, 0, 2+len(rooms)*25)
	buf = append(buf, MsgRoomList, uint8(len(rooms)))
	for _, rm := range rooms {
		buf = binary.LittleEndian.AppendUint64(buf, rm.RoomID)
		buf = appendString(buf, clampStr(rm.Tag, MaxRoomLen))
		buf = append(buf, rm.Members, rm.Capacity)
	}
	for _, rm := range rooms {
		buf = append(buf, rm.Kind)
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
	// A list without the kind trailer comes from an older server: every room reads as standalone.
	if r.remaining() > 0 {
		for i := range out {
			if out[i].Kind, err = r.readU8(); err != nil {
				return nil, err
			}
			if out[i].Kind >= RoomKindCount {
				return nil, fmt.Errorf("%w: room kind %d", ErrBadMessage, out[i].Kind)
			}
		}
	}
	return out, nil
}

// JoinReject tells a client its MsgJoin was refused before any Welcome, so it can stop waiting and react to the reason code.
type JoinReject struct {
	Code   uint8
	Reason string
}

// EncodeJoinReject serializes a MsgJoinReject packet, clamping Reason to MaxChatLen bytes.
func EncodeJoinReject(m JoinReject) []byte {
	reason := clampStr(m.Reason, MaxChatLen)
	buf := make([]byte, 0, 3+len(reason))
	buf = append(buf, MsgJoinReject, m.Code)
	return appendString(buf, reason)
}

// DecodeJoinReject parses a MsgJoinReject packet.
func DecodeJoinReject(b []byte) (JoinReject, error) {
	if len(b) < 3 {
		return JoinReject{}, ErrTruncated
	}
	if b[0] != MsgJoinReject {
		return JoinReject{}, fmt.Errorf("%w: got %d want %d", ErrBadMessage, b[0], MsgJoinReject)
	}
	r := reader{b: b[1:]}
	code, err := r.readU8()
	if err != nil {
		return JoinReject{}, err
	}
	reason, err := r.readString(MaxChatLen)
	if err != nil {
		return JoinReject{}, err
	}
	return JoinReject{Code: code, Reason: reason}, nil
}

func appendF32(dst []byte, v float32) []byte {
	return binary.LittleEndian.AppendUint32(dst, math.Float32bits(v))
}

func appendString(dst []byte, s string) []byte {
	dst = append(dst, uint8(len(s)))
	return append(dst, s...)
}

// clampStr truncates s to at most maxLen bytes on a valid UTF-8 rune boundary.
// Keeping UTF-8 valid also avoids crashing NSGo's apple.utf16Offsets on macOS/iOS
// (tracked upstream at https://github.com/nsgo-dev/nsgo/issues/4037).
func clampStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	cut := maxLen
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func extendBytes(buf []byte, n int) []byte {
	l := len(buf)
	if cap(buf)-l < n {
		next := make([]byte, l+n, max(cap(buf)*2, l+n))
		copy(next, buf)
		return next
	}
	return buf[:l+n]
}

func isFinite(v float32) bool {
	return math.Float32bits(v)&0x7f800000 != 0x7f800000
}

type reader struct {
	b    []byte
	wire string
	pos  int
}

func (r *reader) remaining() int {
	return len(r.b) - r.pos
}

func (r *reader) readU8() (uint8, error) {
	if r.pos >= len(r.b) {
		return 0, ErrTruncated
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}

func (r *reader) readU16() (uint16, error) {
	if r.pos+2 > len(r.b) {
		return 0, ErrTruncated
	}
	v := binary.LittleEndian.Uint16(r.b[r.pos:])
	r.pos += 2
	return v, nil
}

func (r *reader) readU32() (uint32, error) {
	if r.pos+4 > len(r.b) {
		return 0, ErrTruncated
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos:])
	r.pos += 4
	return v, nil
}

func (r *reader) readU64() (uint64, error) {
	if r.pos+8 > len(r.b) {
		return 0, ErrTruncated
	}
	v := binary.LittleEndian.Uint64(r.b[r.pos:])
	r.pos += 8
	return v, nil
}

func (r *reader) readF32() (float32, error) {
	if r.pos+4 > len(r.b) {
		return 0, ErrTruncated
	}
	u := binary.LittleEndian.Uint32(r.b[r.pos:])
	r.pos += 4
	if u&0x7f800000 == 0x7f800000 {
		return 0, ErrInvalidFloat
	}
	return math.Float32frombits(u), nil
}

func (r *reader) readString(maxLen int) (string, error) {
	if r.pos >= len(r.b) {
		return "", ErrTruncated
	}
	n := int(r.b[r.pos])
	r.pos++
	if n > maxLen {
		return "", ErrLimitExceed
	}
	if r.pos+n > len(r.b) {
		return "", ErrTruncated
	}
	if n == 0 {
		return "", nil
	}
	var s string
	if len(r.wire) >= r.pos+n {
		s = r.wire[r.pos : r.pos+n]
	} else {
		s = string(r.b[r.pos : r.pos+n])
	}
	r.pos += n
	return s, nil
}

func (r *reader) readStringInto(dst *string, maxLen int) error {
	pos := r.pos
	if pos >= len(r.b) {
		return ErrTruncated
	}
	n := int(r.b[pos])
	pos++
	if n == 0 {
		r.pos = pos
		*dst = ""
		return nil
	}
	end := pos + n
	if n > maxLen || end > len(r.b) {
		return r.readStringErr(n, maxLen)
	}
	raw := r.b[pos:end]
	r.pos = end
	if len(*dst) == n && *dst == string(raw) {
		return nil
	}
	r.assignStringInto(dst, raw)
	return nil
}

func (r *reader) readStringErr(n, maxLen int) error {
	if n > maxLen {
		return ErrLimitExceed
	}
	return ErrTruncated
}

func (r *reader) assignStringInto(dst *string, raw []byte) {
	if len(r.wire) >= r.pos {
		*dst = r.wire[r.pos-len(raw) : r.pos]
	} else {
		*dst = string(raw)
	}
}
