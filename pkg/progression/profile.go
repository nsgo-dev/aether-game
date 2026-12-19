// Package progression manages persistent character growth: level & XP,
// Gold, inventory bag & equipment slots (pkg/inventory), equipment
// enhancement (+0..+10), class talent trees, merchant purchases, overworld
// chests & teleport waypoints, pity-protected boss drops (pkg/loot),
// quest tracking & rewards (pkg/quest), and derived combat bonuses.
package progression

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/inventory"
	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/quest"
	"github.com/nsgo-dev/nsgo-game/pkg/random"
)

const (
	// BagSize is the number of item slots in a character's inventory bag (8x6 grid).
	BagSize = 48
	// MaxEnhanceLevel is the cap for equipment slot enhancement (+10).
	MaxEnhanceLevel = 10
	// MaxSkillRank is the cap for individual active skill upgrades (Lv.1..Lv.5).
	MaxSkillRank = 5
	// SnapshotVersion is the persisted profile schema version. Version 4 covers the fields added after v3 (pets, achievements, events, daily counters, bank, bag/bank soulbound flags) so an older binary refuses a newer save instead of silently dropping those fields on its next write. Version 5 adds the onboarding tutorial, LastZone and the Herbalism and Fishing gathering professions. Version 6 adds equipment slot durability and the weekly endgame reward ledger. Version 7 adds multi-item mail attachments (MailRecord.Items) and mail expiry (MailRecord.SentAt, Returned). Version 8 adds the explored-cell bitmask of the world map (Explored).
	SnapshotVersion = 8
)

// EquipmentSlotNames lists all 18 typed paperdoll equipment slots in protocol order.
var EquipmentSlotNames = [protocol.EquipSlots]string{
	"weapon",   // 0: Main Hand
	"armor",    // 1: Chest
	"trinket",  // 2: Trinket 1
	"head",     // 3: Head
	"neck",     // 4: Neck
	"shoulder", // 5: Shoulder
	"cloak",    // 6: Back / Cloak
	"shirt",    // 7: Shirt
	"tabard",   // 8: Tabard
	"wrist",    // 9: Wrist
	"hands",    // 10: Hands
	"waist",    // 11: Waist
	"legs",     // 12: Legs
	"feet",     // 13: Feet
	"ring1",    // 14: Finger 1
	"ring2",    // 15: Finger 2
	"trinket2", // 16: Trinket 2
	"offhand",  // 17: Off Hand
}

// StatBonuses aggregates all passive stat bonuses granted by level, gear,
// slot enhancement (+0..+10), and invested class talents.
type StatBonuses struct {
	MaxHealth   float64
	MaxMana     float64
	PowerBonus  float64 // raw power points; each 100 power adds +100% scaling
	MoveSpeed   float64
	DamagePct   float64 // additive talent damage multiplier
	HealPct     float64 // additive talent heal multiplier
	CritChance  float64 // additive crit probability (base 0.15 + CritChance)
	CooldownPct float64 // additive cooldown reduction fraction (capped at 0.35)
	ReactionPct float64 // additive elemental reaction bonus multiplier
}

// DamageMultiplier returns the total combat damage multiplier from Power and Talents.
func (b StatBonuses) DamageMultiplier() float64 {
	return (1.0 + b.PowerBonus/100.0) * (1.0 + b.DamagePct)
}

// HealMultiplier returns the total healing multiplier from Power and Talents.
func (b StatBonuses) HealMultiplier() float64 {
	return (1.0 + b.PowerBonus/100.0) * (1.0 + b.HealPct)
}

// TotalCritChance returns the effective crit probability clamped to [0.15, 0.75].
func (b StatBonuses) TotalCritChance() float64 {
	c := 0.15 + b.CritChance
	if c > 0.75 {
		c = 0.75
	}
	return c
}

// CooldownScale returns the cooldown duration multiplier (1 - CooldownPct).
func (b StatBonuses) CooldownScale() float64 {
	cdr := b.CooldownPct
	if cdr > 0.35 {
		cdr = 0.35
	}
	return 1.0 - cdr
}

// ReactionMultiplier returns the elemental reaction scaling multiplier.
func (b StatBonuses) ReactionMultiplier() float64 {
	return 1.0 + b.ReactionPct
}

// RewardSummary reports items, Gold, XP, and completed quests earned from one action.
type RewardSummary struct {
	Drops           []loot.Drop
	CompletedQuests []string
	GoldGained      int
	XPGained        int
	LeveledUp       bool
}

// ProfileSnapshot is the JSON-serializable save payload for one character.
type ProfileSnapshot struct {
	Version           int                        `json:"version"`
	Name              string                     `json:"name"`
	Class             uint8                      `json:"class"`
	Gender            uint8                      `json:"gender,omitempty"`
	Appearance        protocol.Appearance        `json:"appearance"`
	UnlockedOutfits   uint16                     `json:"unlockedOutfits"`
	UnlockedMounts    uint16                     `json:"unlockedMounts,omitempty"`
	SelectedMount     uint8                      `json:"selectedMount,omitempty"`
	Level             int                        `json:"level"`
	XP                int                        `json:"xp"`
	Clears            int                        `json:"clears"`
	Gold              int                        `json:"gold"`
	Enhance           [protocol.EquipSlots]int   `json:"enhance,omitzero"`
	Enchants          [protocol.EquipSlots]uint8 `json:"enchants,omitzero"`
	Gems              [protocol.EquipSlots]uint8 `json:"gems,omitzero"`
	Talents           map[string]int             `json:"talents,omitempty"`
	SkillRanks        map[string]int             `json:"skillRanks,omitempty"`
	OpenedChests      map[string]bool            `json:"openedChests,omitempty"`
	UnlockedWaypoints map[string]bool            `json:"unlockedWaypoints,omitempty"`
	CollectedSkyseeds map[string]bool            `json:"collectedSkyseeds,omitempty"`
	legacySnapshotFields
	DungeonClears           map[string]int           `json:"dungeonClears,omitempty"`
	DungeonBestSec          map[string]float32       `json:"dungeonBestSec,omitempty"`
	RandomDungeonClears     int                      `json:"randomDungeonClears,omitempty"`
	DailyRandomClaimed      bool                     `json:"dailyRandomClaimed,omitempty"`
	Instance                InstanceState            `json:"instance,omitzero"`
	Economy                 EconomyState             `json:"economy,omitzero"`
	Professions             ProfessionState          `json:"professions,omitzero"`
	Pets                    PetState                 `json:"pets,omitzero"`
	Achievements            AchievementState         `json:"achievements,omitzero"`
	Events                  EventState               `json:"events,omitzero"`
	Ops                     OpsState                 `json:"ops,omitzero"`
	Realm                   RealmState               `json:"realm,omitzero"`
	Guild                   GuildState               `json:"guild,omitzero"`
	GuildCheckInDate        string                   `json:"guildCheckInDate,omitempty"`
	GuildStarterGranted     bool                     `json:"guildStarterGranted,omitempty"`
	Friends                 []FriendRecord           `json:"friends,omitempty"`
	FriendRequests          []FriendRequestRecord    `json:"friendRequests,omitempty"`
	FriendGiftDate          string                   `json:"friendGiftDate,omitempty"`
	FriendGiftsSentToday    uint8                    `json:"friendGiftsSentToday,omitempty"`
	FriendGiftsClaimedToday uint8                    `json:"friendGiftsClaimedToday,omitempty"`
	Party                   PartyState               `json:"party,omitzero"`
	Bag                     inventory.ContainerState `json:"bag"`
	BagBound                [BagSize]bool            `json:"bagBound,omitzero"`
	Bank                    inventory.ContainerState `json:"bank,omitzero"`
	BankBound               [BankSize]bool           `json:"bankBound,omitzero"`
	BankGold                int                      `json:"bankGold,omitempty"`
	Equipment               inventory.EquipmentState `json:"equipment"`
	Quests                  quest.Snapshot           `json:"quests"`
	DailyCycle              string                   `json:"dailyCycle,omitempty"`
	WeeklyCycle             string                   `json:"weeklyCycle,omitempty"`
	DailyBonusClaimed       bool                     `json:"dailyBonusClaimed,omitempty"`
	TrackedQuests           map[string]bool          `json:"trackedQuests,omitempty"`
	ClaimedQuests           map[string]bool          `json:"claimedQuests,omitempty"`
	ReadyQuests             map[string]bool          `json:"readyQuests,omitempty"`
	DailyDoneIDs            map[string]bool          `json:"dailyDoneIDs,omitempty"`
	WeeklyDoneIDs           map[string]bool          `json:"weeklyDoneIDs,omitempty"`
	WorldDoneIDs            map[string]bool          `json:"worldDoneIDs,omitempty"`
	LootPity                loot.State               `json:"lootPity"`
	LootStream              random.State             `json:"lootStream"`
	Tutorial                TutorialState            `json:"tutorial,omitzero"`
	LastZone                string                   `json:"lastZone,omitempty"`
	// DurabilityLoss is the durability each equipment slot has lost (0 = fully repaired); Endgame is the weekly endgame reward ledger.
	DurabilityLoss [protocol.EquipSlots]uint8 `json:"durabilityLoss,omitzero"`
	// DurabilityIlvl is the highest item level each slot wore while losing durability since its last repair (durability.go repair pricing); zero in older saves.
	DurabilityIlvl [protocol.EquipSlots]uint16 `json:"durabilityIlvl,omitzero"`
	Endgame        EndgameState                `json:"endgame,omitzero"`
	// Explored is the world map's explored-cell bitmask (world.ExploreMask, world.ExploreMaskBytes bytes); empty when nothing is explored.
	Explored []byte `json:"explored,omitempty"`
}

// TutorialState is the persisted onboarding tutorial progress. Step is the index of the current step (protocol.TutorialStep*); the server advances it only when it observes the step's action, so a relog resumes at the same step.
type TutorialState struct {
	Step    uint8 `json:"step,omitempty"`
	Done    bool  `json:"done,omitempty"`
	Skipped bool  `json:"skipped,omitempty"`
}

// Active reports whether the tutorial still has a step to show: it was neither finished nor skipped.
func (t TutorialState) Active() bool {
	return !t.Done && !t.Skipped && t.Step < protocol.TutorialStepCount
}

// View returns the tutorial state for ProfileUpdate's ExtTagTutorial.
func (t TutorialState) View() protocol.TutorialView {
	v := protocol.TutorialView{Step: min(t.Step, protocol.TutorialStepCount)}
	if t.Done {
		v.Flags |= protocol.TutorialFlagDone
		v.Step = protocol.TutorialStepCount
	}
	if t.Skipped {
		v.Flags |= protocol.TutorialFlagSkipped
		v.Step = protocol.TutorialStepCount
	}
	return v
}

// CompleteTutorialStep advances the tutorial past step when step is the current one; steps are strictly ordered, so completing any other step changes nothing. It reports whether the tutorial advanced. Finishing the last step marks the tutorial done.
func (p *Profile) CompleteTutorialStep(step uint8) bool {
	if !p.Tutorial.Active() || p.Tutorial.Step != step {
		return false
	}
	p.Tutorial.Step++
	if p.Tutorial.Step >= protocol.TutorialStepCount {
		p.Tutorial.Step = protocol.TutorialStepCount
		p.Tutorial.Done = true
	}
	return true
}

// SkipTutorial ends the tutorial for good. It fails when the tutorial is already finished or skipped.
func (p *Profile) SkipTutorial() error {
	if !p.Tutorial.Active() {
		return fmt.Errorf("progression: tutorial already finished")
	}
	p.Tutorial.Skipped = true
	return nil
}

// SetLastZone records the biome key (world.BiomeDef.Key) or instance key the character was last seen in. It reports whether the value changed.
func (p *Profile) SetLastZone(key string) bool {
	if key == "" || p.LastZone == key {
		return false
	}
	p.LastZone = key
	return true
}

// EquippedIDs maps the snapshot's occupied equipment slots into the fixed
// protocol.EquipSlots array indexed by EquipmentSlotNames order.
func (s ProfileSnapshot) EquippedIDs() [protocol.EquipSlots]string {
	var out [protocol.EquipSlots]string
	for _, slot := range s.Equipment.Slots {
		for i, name := range EquipmentSlotNames {
			if slot.Slot == name {
				out[i] = slot.Item
				break
			}
		}
	}
	return out
}

// Profile holds one character's mutable progression state.
type Profile struct {
	bundle *data.Bundle

	// guildXPDelta and guildFundsDelta accumulate guild-wide XP and funds this character earned for its shared guild (check-in, donations, dungeon clears) until the server hands them to the guild registry (TakeGuildContribution).
	guildXPDelta    uint32
	guildFundsDelta uint32

	Name                    string
	Class                   uint8
	Gender                  uint8
	Appearance              protocol.Appearance
	UnlockedOutfits         uint16
	UnlockedMounts          uint16
	SelectedMount           uint8
	Level                   int
	XP                      int
	Clears                  int
	Gold                    int
	Enhance                 [protocol.EquipSlots]int
	Enchants                [protocol.EquipSlots]uint8
	Gems                    [protocol.EquipSlots]uint8
	Talents                 map[string]int
	SkillRanks              map[string]int
	OpenedChests            map[string]bool
	UnlockedWaypoints       map[string]bool
	CollectedSkyseeds       map[string]bool
	DungeonClears           map[string]int
	DungeonBestSec          map[string]float32
	RandomDungeonClears     int
	DailyRandomClaimed      bool
	LastRandomWing          int8 // -1 when none rolled yet; avoids repeating consecutive random wings
	Instance                InstanceState
	Economy                 EconomyState
	Professions             ProfessionState
	Pets                    PetState
	Achievements            AchievementState
	Events                  EventState
	Ops                     OpsState
	Realm                   RealmState
	Guild                   GuildState
	GuildCheckInDate        string
	GuildStarterGranted     bool
	Friends                 []FriendRecord
	FriendRequests          []FriendRequestRecord
	FriendGiftDate          string
	FriendGiftsSentToday    uint8
	FriendGiftsClaimedToday uint8
	Party                   PartyState

	Bag               *inventory.Container
	BagBound          [BagSize]bool
	Bank              *inventory.Container
	BankBound         [BankSize]bool
	BankGold          int
	Buyback           []BuybackRecord
	Equip             *inventory.Equipment
	Quests            *quest.Log
	DailyCycle        string
	WeeklyCycle       string
	DailyBonusClaimed bool
	TrackedQuests     map[string]bool
	ClaimedQuests     map[string]bool
	ReadyQuests       map[string]bool
	DailyDoneIDs      map[string]bool
	WeeklyDoneIDs     map[string]bool
	WorldDoneIDs      map[string]bool
	// Tutorial is the onboarding tutorial progress; LastZone is the biome or instance key the server last saw the character in (SetLastZone).
	Tutorial TutorialState
	LastZone string
	// DurabilityLoss is how many durability points each equipment slot has lost (durability.go); Endgame tracks the weekly endgame rewards (endgame.go).
	DurabilityLoss [protocol.EquipSlots]uint8
	// DurabilityIlvl is the highest item level each slot wore while it lost durability since its last repair: repairs are priced on it, so taking the gear off before repairing does not make the repair cheap.
	DurabilityIlvl [protocol.EquipSlots]uint16
	Endgame        EndgameState
	// Explored is the world map's explored cells (exploration.go): the server reveals the cells around the character as it moves, and the client fogs every other cell.
	Explored world.ExploreMask
	Loot     *loot.Roller
	stream   *random.Stream
	// wishStream is the Starlight Wish gacha RNG, seeded from crypto/rand on first use and deliberately not persisted.
	wishStream *random.Stream

	// RestoreChanges lists the saved items the last Restore renamed or dropped because data/items.yaml no longer defines them; nil when the save matched the catalog.
	RestoreChanges []ItemRestoreChange

	pendingCompleted []string
	pendingXP        int

	equipCache      [protocol.EquipSlots]equipSlotCache
	equipCacheValid bool

	// lostGrants records system rewards that could not be delivered because Bag, Warehouse and the capped mail queue were all full; the server drains it with TakeLostGrants and reports each loss to the player and the ops alert ring.
	lostGrants []string
	// capNotices explain currency credits a wallet cap mailed away or refused (gold.go); the server drains them with TakeCapNotices.
	capNotices []string

	// clock is the server clock every daily, weekly, lockout, festival and season reset of this character reads (see Now). The simulation injects its World clock; nil falls back to the wall clock.
	clock func() time.Time
}

// SetClock injects the server clock this profile's resets and timestamps read. nil restores the wall clock.
func (p *Profile) SetClock(now func() time.Time) { p.clock = now }

// Now is the profile's server clock in UTC: the injected clock (SetClock), or the wall clock when none was injected. Every reset in this package reads it instead of time.Now, so one injected clock drives all of them.
func (p *Profile) Now() time.Time {
	if p.clock != nil {
		return p.clock().UTC()
	}
	return time.Now().UTC()
}

type equipSlotCache struct {
	itemID   string
	stats    data.ItemStatRow
	hasStats bool
	hasSet   bool
	setIdx   uint8
	setBit   uint8
}

func (p *Profile) syncEquipCache() {
	for i, slot := range EquipmentSlotNames {
		itemID, ok := p.Equip.Equipped(slot)
		if !ok || itemID == "" {
			p.equipCache[i] = equipSlotCache{}
			continue
		}
		st, hasStats := p.bundle.ItemStats(itemID)
		ref, hasSet := itemSetIndex[itemID]
		p.equipCache[i] = equipSlotCache{
			itemID:   itemID,
			stats:    st,
			hasStats: hasStats,
			hasSet:   hasSet,
			setIdx:   ref.setIdx,
			setBit:   ref.pieceBit,
		}
	}
	p.equipCacheValid = true
}

// NewProfile constructs a fresh level-1 character profile using bundle, on the wall clock.
func NewProfile(bundle *data.Bundle, name string, classIdx uint8) (*Profile, error) {
	return NewProfileWithClock(bundle, name, classIdx, nil)
}

// NewProfileWithClock is NewProfile on the injected server clock now (nil = wall clock): the fresh profile's daily, weekly and lockout cycles start on that clock, and every later reset reads it.
func NewProfileWithClock(bundle *data.Bundle, name string, classIdx uint8, now func() time.Time) (*Profile, error) {
	if bundle == nil {
		return nil, fmt.Errorf("progression: nil data bundle")
	}
	if name == "" {
		name = "Traveler"
	}
	bag, err := inventory.NewContainer(bundle.Items, BagSize)
	if err != nil {
		return nil, fmt.Errorf("progression: bag: %w", err)
	}
	bank, err := inventory.NewContainer(bundle.Items, BankSize)
	if err != nil {
		return nil, fmt.Errorf("progression: bank: %w", err)
	}
	slotDefs := make([]inventory.EquipSlot, len(EquipmentSlotNames))
	for i, name := range EquipmentSlotNames {
		slotDefs[i] = inventory.EquipSlot{Name: name, Kind: name}
	}
	equip, err := inventory.NewEquipment(bundle.Items, slotDefs...)
	if err != nil {
		return nil, fmt.Errorf("progression: equipment: %w", err)
	}
	qlog, err := quest.NewLog(bundle.Quests)
	if err != nil {
		return nil, fmt.Errorf("progression: quest log: %w", err)
	}

	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	seed := h.Sum64() ^ 0x517cc1b727220a95
	streams := random.NewStreams(seed)
	lootStream := streams.Stream("loot")
	roller := loot.NewRoller(bundle.Loot, lootStream)

	wps := make(map[string]bool)
	for _, wp := range world.Waypoints {
		if wp.DefaultUnlocked {
			wps[wp.ID] = true
		}
	}

	p := &Profile{
		bundle:            bundle,
		clock:             now,
		Name:              name,
		Class:             classIdx,
		Appearance:        protocol.DefaultAppearance(classIdx),
		UnlockedOutfits:   protocol.DefaultUnlockedOutfits,
		UnlockedMounts:    DefaultUnlockedMounts,
		SelectedMount:     1,
		Level:             1,
		Gold:              100,
		Talents:           make(map[string]int),
		SkillRanks:        make(map[string]int),
		OpenedChests:      make(map[string]bool),
		UnlockedWaypoints: wps,
		CollectedSkyseeds: make(map[string]bool),
		DungeonClears:     make(map[string]int),
		DungeonBestSec:    make(map[string]float32),
		LastRandomWing:    -1,
		Bag:               bag,
		Bank:              bank,
		Equip:             equip,
		Quests:            qlog,
		Loot:              roller,
		stream:            lootStream,
	}

	// Starter adventurer supply kit: potions, combat buff elixirs/feast, and real
	// starter paperdoll gear (all unequippable into the 48-slot bag!).
	_, _ = p.Bag.Add("health-potion", 2)
	_, _ = p.Bag.Add("mana-potion", 2)
	_, _ = p.Bag.Add("elixir-fury", 2)
	_, _ = p.Bag.Add("elixir-aegis", 2)
	_, _ = p.Bag.Add("feast-starlight", 2)
	_, _ = p.Bag.Add("scroll-haste", 2)
	_, _ = p.Bag.Add("potion-purify", 2)
	_, _ = p.Bag.Add("crystal-hearth", 1)
	_, _ = p.Bag.Add("gem-ruby", 1)
	_, _ = p.Bag.Add("gem-topaz", 1)
	// Starter profession raw material sample pouch so players can try Alchemy,
	// Blacksmithing, Engineering, Cooking, and Artificing immediately.
	_, _ = p.Bag.Add("iron-ore", 4)
	_, _ = p.Bag.Add("sunleaf-herb", 4)
	_, _ = p.Bag.Add("frost-fish", 3)
	_, _ = p.Bag.Add("wild-meat", 3)
	_, _ = p.Bag.Add("arcane-gear", 3)
	_, _ = p.Bag.Add("starlight-essence", 2)
	starterEquip := []string{
		"starter-blade",
		"starter-cuirass",
		"starter-charm",
		"starlight-helm",
		"crescent-pendant",
		"lionheart-pauldrons",
		"windwing-cloak",
		"moonsilk-shirt",
		"aether-order-tabard",
		"mithril-bracers",
		"dragonscale-gauntlets",
		"obsidian-belt",
		"sanctum-greaves",
		"silverwing-boots",
		"crimson-signet",
		"amethyst-band",
		"phoenix-ember-charm",
	}
	for _, itemID := range starterEquip {
		if _, err := p.Bag.Add(itemID, 1); err == nil {
			for slot := range p.Bag.Len() {
				if st := p.Bag.Slot(slot); !st.Empty() && st.Item == itemID {
					_, _ = p.EquipBagSlot(slot)
					break
				}
			}
		}
	}
	// The starter kit went in with Bag.Add, which knows nothing of binding: flag the kit items that bind on receipt (pickup and account bound) the way every later grant does.
	for slot := range p.Bag.Len() {
		if st := p.Bag.Slot(slot); !st.Empty() {
			p.BagBound[slot] = p.effectiveSoulbound(st.Item, false)
		}
	}

	qlog.OnUpdate = func(u quest.Update) {
		if u.Kind == quest.QuestCompleted {
			p.pendingCompleted = append(p.pendingCompleted, u.Quest)
			meta := data.MetaForQuest(u.Quest)
			if meta.AutoClaim {
				if p.ClaimedQuests == nil {
					p.ClaimedQuests = make(map[string]bool)
				}
				p.ClaimedQuests[u.Quest] = true
				delete(p.ReadyQuests, u.Quest)
				for _, rew := range u.Rewards {
					switch rew.Kind {
					case "xp":
						p.pendingXP += rew.Quantity()
					case "gold":
						p.creditGold(rew.Quantity())
					case "item":
						p.AddBagItemOrMail(rew.ID, rew.Quantity(), "任务奖励", "任务奖励补发")
					}
				}
				p.Quests.StartReady()
			} else {
				if p.ReadyQuests == nil {
					p.ReadyQuests = make(map[string]bool)
				}
				p.ReadyQuests[u.Quest] = true
			}
		}
	}
	qlog.StartReady()
	start := p.Now()
	p.initQuestTracking(start)
	p.initInstanceState(start)
	p.initEconomyState()
	p.initProfessionState()
	p.initPetState()
	p.EnsureAchievementsInitialized()
	p.EnsureEventsInitialized()
	p.EnsureRealmInitialized()
	p.EvaluateAchievements()

	return p, nil
}

// TalentRanksForActiveClass returns the 6 invested talent ranks for p.Class.
func (p *Profile) TalentRanksForActiveClass() [6]uint8 {
	var out [6]uint8
	cls := p.bundle.ClassByIndex(p.Class)
	list := p.bundle.TalentsForClass(cls.ID)
	for i := range min(6, len(list)) {
		out[i] = uint8(p.Talents[list[i].ID])
	}
	return out
}

// InvestTalent spends 1 talent point on the active class's indexed talent (0..5).
func (p *Profile) InvestTalent(idx int) (string, error) {
	cls := p.bundle.ClassByIndex(p.Class)
	list := p.bundle.TalentsForClass(cls.ID)
	if idx < 0 || idx >= len(list) {
		return "", fmt.Errorf("progression: invalid talent index %d", idx)
	}
	if p.AvailableTalentPoints() <= 0 {
		return "", fmt.Errorf("progression: no available talent points")
	}
	td := list[idx]
	cur := p.Talents[td.ID]
	if cur >= td.MaxRank {
		return "", fmt.Errorf("progression: talent %q already at max rank", td.ID)
	}
	p.Talents[td.ID] = cur + 1
	return td.Name, nil
}

// ResetTalents refunds all talent points spent on the active class.
func (p *Profile) ResetTalents() {
	cls := p.bundle.ClassByIndex(p.Class)
	for _, td := range p.bundle.TalentsForClass(cls.ID) {
		delete(p.Talents, td.ID)
	}
}

// EnhanceCost returns the Gold and Aether Shard cost for the next enhancement on slotIdx.
func (p *Profile) EnhanceCost(slotIdx int) (goldCost, shardCost int) {
	if slotIdx < 0 || slotIdx >= len(EquipmentSlotNames) {
		return 0, 0
	}
	return EnhanceCostForLevel(p.Enhance[slotIdx])
}

// EnhanceSlot upgrades equipment slot slotIdx (+1 up to +10), consuming Gold and Aether Shards.
func (p *Profile) EnhanceSlot(slotIdx int) (int, error) {
	if slotIdx < 0 || slotIdx >= len(EquipmentSlotNames) {
		return 0, fmt.Errorf("progression: invalid equip slot %d", slotIdx)
	}
	if p.Enhance[slotIdx] >= MaxEnhanceLevel {
		return p.Enhance[slotIdx], fmt.Errorf("progression: slot already at max +%d", MaxEnhanceLevel)
	}
	goldCost, shardCost := p.EnhanceCost(slotIdx)
	if p.Gold < goldCost {
		return p.Enhance[slotIdx], fmt.Errorf("progression: need %d gold", goldCost)
	}
	if p.Bag.Count("aether-shard") < shardCost {
		return p.Enhance[slotIdx], fmt.Errorf("progression: need %d shards", shardCost)
	}
	if err := p.Bag.Remove("aether-shard", shardCost); err != nil {
		return p.Enhance[slotIdx], err
	}
	p.Gold -= goldCost
	p.Enhance[slotIdx]++
	p.RecordQuestEvent(quest.Collected{Item: "gear-refine", Amount: 1}.Event())
	return p.Enhance[slotIdx], nil
}

// AddBagItemStrict adds qty of itemID into Bag atomically (all or nothing) while applying BoP soulbinding; if the bag lacks space for the entire quantity it changes nothing and returns an error so callers never deduct currency for lost items.
func (p *Profile) AddBagItemStrict(itemID string, qty int) error {
	return p.addBagStrict(itemID, qty, false)
}

// addBagStrict is AddBagItemStrict with an explicit soulbound flag (BoP items are always bound).
func (p *Profile) addBagStrict(itemID string, qty int, forceBound bool) error {
	if qty <= 0 || itemID == "" {
		return nil
	}
	if p.Bag == nil {
		return fmt.Errorf("progression: bag unavailable")
	}
	if _, ok := p.bundle.Items.Item(itemID); !ok {
		return fmt.Errorf("progression: unknown item %q", itemID)
	}
	if p.boundRoom(p.Bag, &p.BagBound, itemID, forceBound) < qty {
		return fmt.Errorf("行囊已满，空间不足（需要容纳 %s ×%d）", itemID, qty)
	}
	added, err := p.addIntoContainer(p.Bag, &p.BagBound, itemID, qty, forceBound)
	if err != nil {
		return err
	}
	if added != qty {
		return fmt.Errorf("progression: bag accepted %d of %d %s", added, qty, itemID)
	}
	return nil
}

// AddBagItemOrMail adds qty of itemID to Bag if space permits, or delivers it cleanly to the character's Mailbox so earned/paid items are never silently lost. BoP items keep their soulbound state through the mail.
func (p *Profile) AddBagItemOrMail(itemID string, qty int, sender, subject string) (mailed bool) {
	if qty <= 0 || itemID == "" {
		return false
	}
	if err := p.AddBagItemStrict(itemID, qty); err == nil {
		return false
	}
	if _, ok := p.bundle.Items.Item(itemID); !ok {
		return false
	}
	// A full mail queue records the loss in lostGrants for the server to report; mailed is then false.
	return p.mailItems(itemID, qty, ItemBindKind(p.bundle, itemID) == BindOnPickup, sender, subject) == nil
}

// grantItem delivers an earned reward into the Bag, overflowing into the Warehouse and finally the Mailbox, so rewards are never silently dropped. It reports whether any part was mailed.
func (p *Profile) grantItem(itemID string, qty int, sender, subject string) (mailed bool) {
	if qty <= 0 || itemID == "" {
		return false
	}
	bound := ItemBindKind(p.bundle, itemID) == BindOnPickup
	addedBag, addedBank, err := p.AddItemWithBind(itemID, qty, bound)
	if err != nil {
		return false
	}
	rem := qty - addedBag - addedBank
	if rem <= 0 {
		return false
	}
	return p.mailItems(itemID, rem, bound, sender, subject) == nil
}

// maxMailItemCount is the largest item quantity one letter can carry (MailRecord.ItemCount is uint16).
const maxMailItemCount = math.MaxUint16

// mailItems sends qty of itemID to the Mailbox, split across as many letters as needed. When the mail queue is full (ErrMailQueueFull) the undeliverable remainder is recorded in lostGrants for the server to report, and the error is returned.
func (p *Profile) mailItems(itemID string, qty int, bound bool, sender, subject string) error {
	if sender == "" {
		sender = "圣殿驿站"
	}
	if subject == "" {
		subject = "行囊满额物品补发"
	}
	for qty > 0 {
		n := min(qty, maxMailItemCount)
		if err := p.PushMail(MailRecord{
			Sender:    sender,
			Date:      p.Now().Format("01/02"),
			Subject:   subject,
			Body:      "行囊空间不足，物品已通过系统邮件寄出，请整理背包后查收。",
			ItemID:    itemID,
			ItemCount: uint16(n),
			ItemBound: bound,
		}); err != nil {
			p.lostGrants = append(p.lostGrants, fmt.Sprintf("%s：%s ×%d", subject, itemID, qty))
			return err
		}
		qty -= n
	}
	return nil
}

// TakeLostGrants returns and clears the system rewards that could not be delivered since the last call (see mailItems).
func (p *Profile) TakeLostGrants() []string {
	lost := p.lostGrants
	p.lostGrants = nil
	return lost
}

// BuyShopIndex purchases the merchant item at idx using Gold.
func (p *Profile) BuyShopIndex(idx int) (string, error) {
	if idx < 0 || idx >= len(p.bundle.Shop.Items) {
		return "", fmt.Errorf("progression: invalid shop index %d", idx)
	}
	entry := p.bundle.Shop.Items[idx]
	if p.Gold < entry.Price {
		return "", fmt.Errorf("progression: not enough gold (need %d)", entry.Price)
	}
	if err := p.AddBagItemStrict(entry.Item, 1); err != nil {
		return "", err
	}
	p.Gold -= entry.Price
	p.RecordQuestEvent(quest.Collected{Item: "shop-purchase", Amount: 1}.Event())
	if def, ok := p.bundle.Items.Item(entry.Item); ok && def.Name != "" {
		return def.Name, nil
	}
	return entry.Item, nil
}

// UseConsumable removes 1 stack of itemID from Bag and reports whether it succeeded.
func (p *Profile) UseConsumable(itemID string) bool {
	if p.Bag.Count(itemID) <= 0 {
		return false
	}
	return p.Bag.Remove(itemID, 1) == nil
}

// UseConsumableAt removes one consumable item from the exact bagSlot and returns its item ID.
func (p *Profile) UseConsumableAt(bagSlot int) (string, bool) {
	if bagSlot < 0 || bagSlot >= p.Bag.Len() {
		return "", false
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return "", false
	}
	def, ok := p.bundle.Items.Item(st.Item)
	if !ok || !def.HasTag("consumable") {
		return "", false
	}
	if _, err := p.Bag.RemoveAt(bagSlot, 1); err != nil {
		return "", false
	}
	return st.Item, true
}

// OpenChest claims an overworld treasure chest once per character.
func (p *Profile) OpenChest(idx int) (world.ChestDef, error) {
	if idx < 0 || idx >= len(world.Chests) {
		return world.ChestDef{}, fmt.Errorf("progression: invalid chest index %d", idx)
	}
	c := world.Chests[idx]
	if p.OpenedChests[c.ID] {
		return c, fmt.Errorf("progression: chest already opened")
	}
	p.OpenedChests[c.ID] = true
	p.creditGold(c.Gold)
	p.Achievements.Stats.TotalGoldEarned += uint64(max(0, c.Gold))
	if c.Shards > 0 {
		p.AddBagItemOrMail("aether-shard", c.Shards, "大世界宝箱", "宝箱奖励补发：以太碎片")
		p.Quests.Handle(quest.Collected{Item: "aether-shard", Amount: c.Shards}.Event())
	}
	if c.ItemID != "" {
		p.AddBagItemOrMail(c.ItemID, 1, "大世界宝箱", "宝箱奖励补发")
	}
	p.RecordQuestEvent(quest.Collected{Item: "overworld-chest", Amount: 1}.Event())
	p.RecordQuestEvent(quest.Collected{Item: "overworld-explore", Amount: 1}.Event())
	p.AddXP(45)
	return c, nil
}

// UnlockWaypoint unlocks an overworld teleport anchor if not yet unlocked.
func (p *Profile) UnlockWaypoint(idx int) bool {
	if idx < 0 || idx >= len(world.Waypoints) {
		return false
	}
	wp := world.Waypoints[idx]
	if p.UnlockedWaypoints[wp.ID] {
		return false
	}
	p.UnlockedWaypoints[wp.ID] = true
	p.creditGold(25)
	p.Achievements.Stats.TotalGoldEarned += 25
	p.MarkBiomeVisited(wp.Region)
	p.RecordQuestEvent(quest.Collected{Item: "overworld-explore", Amount: 1}.Event())
	p.AddXP(30)
	return true
}

// OpenedChestMask packs opened chest flags into a wire bitmask.
func (p *Profile) OpenedChestMask() uint16 {
	if len(p.OpenedChests) == 0 {
		return 0
	}
	var mask uint16
	for i, c := range world.Chests {
		if i < 16 && p.OpenedChests[c.ID] {
			mask |= 1 << uint(i)
		}
	}
	return mask
}

// WaypointMask packs unlocked waypoint flags into a wire bitmask.
func (p *Profile) WaypointMask() uint16 {
	if len(p.UnlockedWaypoints) == 0 {
		return 0
	}
	var mask uint16
	for i, wp := range world.Waypoints {
		if i < 16 && p.UnlockedWaypoints[wp.ID] {
			mask |= 1 << uint(i)
		}
	}
	return mask
}

// CollectSkyseed claims an overworld Skyseed once per character, awarding Gold, XP, and permanent +10 Max Stamina scaling.
func (p *Profile) CollectSkyseed(idx int) (world.SkyseedDef, bool) {
	if idx < 0 || idx >= len(world.Skyseeds) {
		return world.SkyseedDef{}, false
	}
	oc := world.Skyseeds[idx]
	if p.CollectedSkyseeds[oc.ID] {
		return oc, false
	}
	p.CollectedSkyseeds[oc.ID] = true
	p.creditGold(60)
	p.Achievements.Stats.TotalGoldEarned += 60
	p.RecordQuestEvent(quest.Collected{Item: "skyseed", Amount: 1}.Event())
	p.RecordQuestEvent(quest.Collected{Item: "overworld-explore", Amount: 1}.Event())
	p.AddXP(50)
	return oc, true
}

// SkyseedMask packs collected Skyseeds into a wire bitmask.
func (p *Profile) SkyseedMask() uint16 {
	if len(p.CollectedSkyseeds) == 0 {
		return 0
	}
	var mask uint16
	for i, oc := range world.Skyseeds {
		if i < 16 && p.CollectedSkyseeds[oc.ID] {
			mask |= 1 << uint(i)
		}
	}
	return mask
}

// SkyseedCount returns how many Skyseeds have been collected by this character.
func (p *Profile) SkyseedCount() int {
	if len(p.CollectedSkyseeds) == 0 {
		return 0
	}
	n := 0
	for _, oc := range world.Skyseeds {
		if p.CollectedSkyseeds[oc.ID] {
			n++
		}
	}
	return n
}

// MaxStaminaBonus returns the permanent stamina increase granted by collected Skyseeds (+10 each).
func (p *Profile) MaxStaminaBonus() float32 {
	return float32(p.SkyseedCount()) * 10.0
}

// SkillRank returns the learned rank (1..MaxSkillRank) of skillID.
func (p *Profile) SkillRank(skillID string) int {
	r := p.SkillRanks[skillID]
	if r < 1 {
		return 1
	}
	if r > MaxSkillRank {
		return MaxSkillRank
	}
	return r
}

// SkillRanksForActiveClass returns the 6 skill ranks (1..5) for p.Class.
func (p *Profile) SkillRanksForActiveClass() [6]uint8 {
	var out [6]uint8
	cls := p.bundle.ClassByIndex(p.Class)
	for i := range min(6, len(cls.Skills)) {
		out[i] = uint8(p.SkillRank(cls.Skills[i].ID))
	}
	return out
}

// SkillUpgradeCost returns the Gold and Aether Shard cost to level up active skill slotIdx.
func (p *Profile) SkillUpgradeCost(slotIdx int) (goldCost, shardCost int) {
	cls := p.bundle.ClassByIndex(p.Class)
	if slotIdx < 0 || slotIdx >= len(cls.Skills) {
		return 0, 0
	}
	rank := p.SkillRank(cls.Skills[slotIdx].ID)
	return 50 + (rank-1)*45, 1 + (rank - 1)
}

// UpgradeSkill raises the rank of active skill slotIdx (1..MaxSkillRank), spending Gold & Shards.
func (p *Profile) UpgradeSkill(slotIdx int) (string, int, error) {
	cls := p.bundle.ClassByIndex(p.Class)
	if slotIdx < 0 || slotIdx >= len(cls.Skills) {
		return "", 0, fmt.Errorf("progression: invalid skill slot %d", slotIdx)
	}
	sk := cls.Skills[slotIdx]
	cur := p.SkillRank(sk.ID)
	if cur >= MaxSkillRank {
		return sk.Label, cur, fmt.Errorf("progression: skill %q already max rank %d", sk.ID, MaxSkillRank)
	}
	goldCost, shardCost := p.SkillUpgradeCost(slotIdx)
	if p.Gold < goldCost {
		return sk.Label, cur, fmt.Errorf("progression: need %d gold", goldCost)
	}
	if p.Bag.Count("aether-shard") < shardCost {
		return sk.Label, cur, fmt.Errorf("progression: need %d shards", shardCost)
	}
	if err := p.Bag.Remove("aether-shard", shardCost); err != nil {
		return sk.Label, cur, err
	}
	p.Gold -= goldCost
	p.SkillRanks[sk.ID] = cur + 1
	p.OnTrainerService()
	return sk.Label, cur + 1, nil
}

// StatBonuses sums level scaling, equipped gear, slot enhancements & milestones,
// enchantments, socketed gems, active equipment set bonuses, class talents, guild/social buffs.
func (p *Profile) StatBonuses() StatBonuses {
	b := StatBonuses{
		MaxHealth:  float64(p.Level-1) * 18,
		MaxMana:    float64(p.Level-1) * 6,
		PowerBonus: float64(p.Level-1) * 5,
	}
	if !p.equipCacheValid {
		p.syncEquipCache()
	}
	var setMasks [8]uint8
	anySet := false
	for i := range protocol.EquipSlots {
		if p.DurabilityLoss[i] > 0 && p.SlotBroken(i) {
			// A broken item grants nothing until repaired: no item stats, enchant, gem, set piece or slot enhancement.
			continue
		}
		enh := p.Enhance[i]
		if enh > 0 {
			hp, pow := EnhanceFlatBonus(enh)
			b.MaxHealth += hp
			b.PowerBonus += pow
			if enh >= 3 {
				b.Add(EnhanceMilestoneBonus(enh))
			}
		}
		ec := &p.equipCache[i]
		if ec.itemID == "" {
			continue
		}
		if ec.hasSet && int(ec.setIdx) < len(setMasks) {
			setMasks[ec.setIdx] |= ec.setBit
			anySet = true
		}
		if !ec.hasStats {
			continue
		}
		st := &ec.stats
		scale := EnhanceItemScale(enh)
		b.MaxHealth += st.Health * scale
		b.MaxMana += st.Mana * scale
		b.PowerBonus += st.Power * scale
		b.MoveSpeed += st.MoveSpeed
		b.CritChance += st.Crit
		b.CooldownPct += st.CDR
		b.ReactionPct += st.Reaction
		if eid := p.Enchants[i]; eid != 0 {
			if e, ok := EnchantByID(eid); ok {
				b.Add(e.Bonus)
			}
		}
		if gid := p.Gems[i]; gid != 0 {
			if g, ok := GemByID(gid); ok {
				b.Add(g.Bonus)
			}
		}
	}
	if anySet {
		b.Add(sumSetBonusesFromMasks(setMasks))
	}
	if len(p.Talents) > 0 {
		cls := p.bundle.ClassByIndex(p.Class)
		for _, td := range p.bundle.TalentsForClass(cls.ID) {
			rk := float64(p.Talents[td.ID])
			if rk <= 0 {
				continue
			}
			b.MaxHealth += td.HealthBonus * rk
			b.MaxMana += td.ManaBonus * rk
			b.DamagePct += td.DamagePct * rk
			b.HealPct += td.HealPct * rk
			b.CritChance += td.CritChance * rk
			b.CooldownPct += td.CooldownPct * rk
			b.ReactionPct += td.ReactionPct * rk
		}
	}
	if p.InGuild() {
		for i, perk := range GuildPerks {
			lv := float64(p.Guild.PerkLevels[i])
			if lv <= 0 {
				continue
			}
			b.MaxHealth += perk.HPPerLv * lv
			b.PowerBonus += perk.PowerPerLv * lv
			b.MoveSpeed += perk.SpeedPerLv * lv
			b.CritChance += perk.CritPerLv * lv
		}
	}
	fHP, fPow := p.FriendBondStatBonus()
	b.MaxHealth += fHP
	b.PowerBonus += fPow
	pHP, pPow, pCrit := p.PartySynergyBonus()
	b.MaxHealth += pHP
	b.PowerBonus += pPow
	b.CritChance += pCrit
	b.Add(p.ProfessionStatBonuses())
	b.Add(p.PetStatBonuses())
	b.Add(p.TitleStatBonuses())
	return b
}

// OnEnterDungeon advances reach objectives when a player enters the spire.
func (p *Profile) OnEnterDungeon() RewardSummary {
	p.pendingCompleted = nil
	p.pendingXP = 0
	p.Quests.Handle(quest.Reached{Place: "spire-dungeon"}.Event())
	leveled := p.AddXP(p.pendingXP)
	return RewardSummary{
		CompletedQuests: append([]string(nil), p.pendingCompleted...),
		XPGained:        p.pendingXP,
		LeveledUp:       leveled,
	}
}

// OnOverworldKill grants Gold, XP, and Aether Shards for defeating an open-world monster.
func (p *Profile) OnOverworldKill(gold, xp, shards int) RewardSummary {
	return p.OnOverworldKillCamp("", 1, gold, xp, shards)
}

// RecordDungeonClear records one clear of encounterID at difficulty (0..2)
// and updates the personal fastest clear time in seconds, returning true when
// a new personal best time was set.
func (p *Profile) RecordDungeonClear(encounterID string, difficulty uint8, clearSec float32) bool {
	if p.DungeonClears == nil {
		p.DungeonClears = make(map[string]int)
	}
	if p.DungeonBestSec == nil {
		p.DungeonBestSec = make(map[string]float32)
	}
	if clearSec < 1 {
		clearSec = 1
	}
	key := fmt.Sprintf("%s:%d", encounterID, difficulty%data.DifficultyCount)
	p.DungeonClears[key]++
	p.AwardGuildDungeonBonus(difficulty)
	prev, ok := p.DungeonBestSec[key]
	if !ok || prev <= 0 || clearSec < prev {
		p.DungeonBestSec[key] = clearSec
		return true
	}
	return false
}

// DungeonClearMatrix packs per-wing, per-difficulty clear counts and fastest
// times (rounded to whole seconds) for the protocol.ProfileUpdate wire format.
func (p *Profile) DungeonClearMatrix(encounters []data.EncounterDef) (clears [3][3]uint16, bestSec [3][3]uint16) {
	for w := range min(3, len(encounters)) {
		for d := range 3 {
			key := fmt.Sprintf("%s:%d", encounters[w].ID, d)
			if c := p.DungeonClears[key]; c > 0 {
				clears[w][d] = uint16(min(c, 65535))
			}
			if b := p.DungeonBestSec[key]; b > 0 {
				sec := int(math.Round(float64(b)))
				if sec < 1 {
					sec = 1
				}
				bestSec[w][d] = uint16(min(sec, 65535))
			}
		}
	}
	return clears, bestSec
}

// OnBossDefeated rolls Normal-difficulty boss loot, awards XP & Gold, and advances quests.
func (p *Profile) OnBossDefeated(bossID, lootTable string) (RewardSummary, error) {
	return p.OnBossDefeatedWithDifficulty(bossID, lootTable, 0)
}

// OnBossDefeatedWithDifficulty rolls boss loot with difficulty scaling (0=Normal, 1=Heroic, 2=Mythic).
func (p *Profile) OnBossDefeatedWithDifficulty(bossID, lootTable string, difficulty uint8) (RewardSummary, error) {
	p.pendingCompleted = nil
	p.pendingXP = 0
	p.Clears++

	drops, err := p.Loot.Roll(p.PersonalLootTable(lootTable))
	if err != nil {
		return RewardSummary{}, fmt.Errorf("progression: roll loot %q: %w", lootTable, err)
	}
	bonusShards := int(difficulty) * 3
	if bonusShards > 0 {
		drops = append(drops, loot.Drop{Item: "aether-shard", Count: bonusShards})
	}
	for _, d := range drops {
		p.grantItem(d.Item, d.Count, "副本战利品", "首领战利品补发")
		p.Quests.Handle(quest.Collected{Item: d.Item, Amount: d.Count}.Event())
	}
	p.Quests.Handle(quest.Defeated{Enemy: bossID, Amount: 1}.Event())
	p.Quests.Handle(quest.Defeated{Enemy: "any-dungeon-boss", Amount: 1}.Event())

	gold := 90 + int(difficulty)*75
	p.creditGold(gold)
	p.Achievements.Stats.TotalKills++
	p.Achievements.Stats.BossKills++
	p.Achievements.Stats.TotalGoldEarned += uint64(max(0, gold))
	p.AddSeasonXP(120)
	xp := 90 + int(difficulty)*45 + p.pendingXP
	leveled := p.AddXP(xp)
	return RewardSummary{
		Drops:           drops,
		CompletedQuests: append([]string(nil), p.pendingCompleted...),
		GoldGained:      gold,
		XPGained:        xp,
		LeveledUp:       leveled,
	}, nil
}

// ErrEquipLevel and ErrEquipRole are the equip restrictions of item_meta.yaml: the character's level is under the item's required level, or its class role is not one the item is built for.
var (
	ErrEquipLevel = errors.New("progression: character level too low for this item")
	ErrEquipRole  = errors.New("progression: this item cannot be worn by your class")
)

// CanEquip checks the item_meta.yaml restrictions of equipping itemID: the required level (data.ItemMeta.EquipLevel) and the class roles (data.ItemMeta.Roles). It returns ErrEquipLevel or ErrEquipRole, wrapped with the requirement, or nil.
func (p *Profile) CanEquip(itemID string) error {
	m, ok := p.bundle.ItemMeta(itemID)
	if !ok {
		return nil
	}
	if need := m.EquipLevel(); p.Level < need {
		return fmt.Errorf("%w (requires level %d)", ErrEquipLevel, need)
	}
	if role := p.bundle.RoleForClass(p.Class); !m.UsableBy(role) {
		return fmt.Errorf("%w (%s)", ErrEquipRole, role)
	}
	return nil
}

// EquipBagSlot equips the item at bagSlot into its matching equipment slot, enforcing CanEquip.
func (p *Profile) EquipBagSlot(bagSlot int) (string, error) {
	if bagSlot < 0 || bagSlot >= p.Bag.Len() {
		return "", fmt.Errorf("progression: invalid bag slot %d", bagSlot)
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return "", fmt.Errorf("progression: bag slot %d is empty", bagSlot)
	}
	def, ok := p.bundle.Items.Item(st.Item)
	if !ok || def.Equip == "" {
		return "", fmt.Errorf("progression: item %q is not equippable", st.Item)
	}
	if err := p.CanEquip(st.Item); err != nil {
		return "", err
	}
	_, hadEquipped := p.Equip.Equipped(def.Equip)
	if err := p.Equip.Equip(def.Equip, p.Bag, bagSlot); err != nil {
		return "", err
	}
	p.equipCacheValid = false
	// If an equipped item was swapped back into bagSlot, it is now Soulbound; otherwise bagSlot is empty.
	p.BagBound[bagSlot] = hadEquipped && !p.Bag.Slot(bagSlot).Empty()
	return def.Name, nil
}

// UnequipSlot removes the currently equipped item from slotIdx and places it
// back into the first available slot in Bag.
func (p *Profile) UnequipSlot(slotIdx int) (string, error) {
	if slotIdx < 0 || slotIdx >= len(EquipmentSlotNames) {
		return "", fmt.Errorf("progression: invalid equip slot %d", slotIdx)
	}
	slot := EquipmentSlotNames[slotIdx]
	itemID, ok := p.Equip.Equipped(slot)
	if !ok || itemID == "" {
		return "", fmt.Errorf("progression: equip slot %q is empty", slot)
	}
	name := itemID
	if def, exists := p.bundle.Items.Item(itemID); exists && def.Name != "" {
		name = def.Name
	}
	var occupied [BagSize]bool
	for i := range p.Bag.Len() {
		occupied[i] = !p.Bag.Slot(i).Empty()
	}
	if err := p.Equip.Unequip(slot, p.Bag); err != nil {
		return "", err
	}
	p.equipCacheValid = false
	// Equipped items are Soulbound upon returning to Bag (BoP & BoE).
	for i := range p.Bag.Len() {
		if !occupied[i] && !p.Bag.Slot(i).Empty() {
			p.BagBound[i] = true
			break
		}
	}
	return name, nil
}

// AutoEquipUpgrades scans Bag and equips any gear scoring higher than the
// currently equipped item in its slot. Returns the number of slots upgraded.
func (p *Profile) AutoEquipUpgrades() int {
	upgraded := 0
	for i := range p.Bag.Len() {
		st := p.Bag.Slot(i)
		if st.Empty() {
			continue
		}
		def, ok := p.bundle.Items.Item(st.Item)
		if !ok || def.Equip == "" || p.CanEquip(st.Item) != nil {
			continue
		}
		newScore := p.itemScore(def)
		curScore := -1.0
		if curID, eq := p.Equip.Equipped(def.Equip); eq {
			if curDef, ok := p.bundle.Items.Item(curID); ok {
				curScore = p.itemScore(curDef)
			}
		}
		if newScore > curScore {
			_, hadEq := p.Equip.Equipped(def.Equip)
			if err := p.Equip.Equip(def.Equip, p.Bag, i); err == nil {
				p.equipCacheValid = false
				p.BagBound[i] = hadEq && !p.Bag.Slot(i).Empty()
				upgraded++
			}
		}
	}
	return upgraded
}

func (p *Profile) itemScore(def inventory.ItemDef) float64 {
	return def.Stats["power"]*2.2 + def.Stats["health"]*0.35 + def.Stats["mana"]*0.2 + def.Stats["move_speed"]*25.0 +
		def.Stats["crit"]*450.0 + def.Stats["cdr"]*380.0 + def.Stats["reaction"]*160.0
}

// SalvageYield returns the Gold and Aether Shards obtained from salvaging one gear item.
func SalvageYield(def inventory.ItemDef) (gold int, shards int) {
	if def.Equip == "" {
		return 0, 0
	}
	switch {
	case def.HasTag("legendary"):
		return 120, 6
	case def.HasTag("epic"):
		return 60, 3
	case def.HasTag("rare"):
		return 30, 2
	default:
		return 15, 1
	}
}

func rarityRank(def inventory.ItemDef) int {
	switch {
	case def.HasTag("legendary"):
		return 4
	case def.HasTag("epic"):
		return 3
	case def.HasTag("rare"):
		return 2
	case def.HasTag("uncommon"):
		return 1
	default:
		return 0
	}
}

func equipSlotOrder(equipKind string) int {
	for i, name := range EquipmentSlotNames {
		if name == equipKind {
			return i
		}
	}
	return 99
}

// SortBag compacts stackable items and orders all bag slots predictably:
// consumables -> shards/materials -> gear by rarity desc, score desc, and slot order.
func (p *Profile) SortBag() {
	p.sortContainer(p.Bag, &p.BagBound)
}

// SalvageBagSlot dismantles one equippable gear item at bagSlot into Gold and Aether Shards.
func (p *Profile) SalvageBagSlot(bagSlot int) (itemName string, gold int, shards int, err error) {
	if bagSlot < 0 || bagSlot >= p.Bag.Len() {
		return "", 0, 0, fmt.Errorf("progression: invalid bag slot %d", bagSlot)
	}
	st := p.Bag.Slot(bagSlot)
	if st.Empty() {
		return "", 0, 0, fmt.Errorf("progression: bag slot %d is empty", bagSlot)
	}
	def, ok := p.bundle.Items.Item(st.Item)
	if !ok || def.Equip == "" {
		return "", 0, 0, fmt.Errorf("progression: item %q cannot be salvaged", st.Item)
	}
	gold, shards = SalvageYield(def)
	if _, err := p.Bag.RemoveAt(bagSlot, 1); err != nil {
		return "", 0, 0, err
	}
	p.BagBound[bagSlot] = false
	p.creditGold(gold)
	if shards > 0 {
		p.AddBagItemOrMail("aether-shard", shards, "装备分解", "分解碎片补发")
	}
	return def.Name, gold, shards, nil
}

// SalvageJunk dismantles all equippable gear in Bag that is weaker than or
// duplicate of the currently equipped item (while preserving the single highest-scoring
// upgrade candidate per slot, plus all consumables and materials), then sorts the bag.
func (p *Profile) SalvageJunk() (count int, totalGold int, totalShards int) {
	if p.Bag == nil || p.bundle == nil {
		return 0, 0, 0
	}
	// Preserve the single best strict upgrade per equipment slot so players never lose real upgrades.
	bestUpgradeSlot := make(map[string]int)
	bestUpgradeScore := make(map[string]float64)
	for i := range p.Bag.Len() {
		st := p.Bag.Slot(i)
		if st.Empty() {
			continue
		}
		def, ok := p.bundle.Items.Item(st.Item)
		if !ok || def.Equip == "" {
			continue
		}
		curScore := -1.0
		if curID, eq := p.Equip.Equipped(def.Equip); eq && curID != "" {
			if curDef, ok := p.bundle.Items.Item(curID); ok {
				curScore = p.itemScore(curDef)
			}
		}
		sc := p.itemScore(def)
		if sc > curScore && sc > bestUpgradeScore[def.Equip] {
			bestUpgradeScore[def.Equip] = sc
			bestUpgradeSlot[def.Equip] = i
		}
	}

	for i := range p.Bag.Len() {
		st := p.Bag.Slot(i)
		if st.Empty() {
			continue
		}
		def, ok := p.bundle.Items.Item(st.Item)
		if !ok || def.Equip == "" {
			continue
		}
		if keepIdx, keep := bestUpgradeSlot[def.Equip]; keep && keepIdx == i {
			continue
		}
		gold, shards := SalvageYield(def)
		if _, err := p.Bag.RemoveAt(i, 1); err != nil {
			continue
		}
		p.BagBound[i] = false
		count++
		totalGold += gold
		totalShards += shards
	}
	if count > 0 {
		p.creditGold(totalGold)
		if totalShards > 0 {
			p.AddBagItemOrMail("aether-shard", totalShards, "装备分解", "批量分解碎片补发")
		}
		p.SortBag()
	}
	return count, totalGold, totalShards
}

// CraftableRecipes returns every recipe from the embedded recipe book that the
// player currently has enough materials and bag space to craft.
func (p *Profile) CraftableRecipes() []inventory.CraftableRecipe {
	if p.bundle == nil || p.bundle.Recipes == nil {
		return nil
	}
	return p.bundle.Recipes.Craftable([]*inventory.Container{p.Bag}, "")
}

// Craft executes recipeID atomically against the player's bag and returns the
// crafted output item's display name.
func (p *Profile) Craft(recipeID string) (string, error) {
	if p.bundle == nil || p.bundle.Recipes == nil {
		return "", fmt.Errorf("progression: recipe book unavailable")
	}
	def, ok := p.bundle.Recipes.Recipe(recipeID)
	if !ok {
		return "", fmt.Errorf("progression: unknown recipe %q", recipeID)
	}
	if _, err := p.bundle.Recipes.Craft(recipeID, []*inventory.Container{p.Bag}, nil); err != nil {
		return "", err
	}
	p.RecordQuestEvent(quest.Collected{Item: "gear-refine", Amount: 1}.Event())
	outName := def.Name
	if len(def.Outputs) > 0 {
		if itemDef, ok := p.bundle.Items.Item(def.Outputs[0].Item); ok {
			outName = itemDef.Name
		}
	}
	return outName, nil
}

// CraftByIndex crafts the recipe at index idx in the embedded recipe book.
func (p *Profile) CraftByIndex(idx int) (string, error) {
	if p.bundle == nil || p.bundle.Recipes == nil {
		return "", fmt.Errorf("progression: recipe book unavailable")
	}
	recipes := p.bundle.Recipes.Recipes()
	if idx < 0 || idx >= len(recipes) {
		return "", fmt.Errorf("progression: recipe index %d out of range", idx)
	}
	return p.Craft(recipes[idx].ID)
}

// CraftFirstAvailable crafts the highest-tier affordable recipe in the recipe book
// (preferring gear not yet equipped in its target slot).
func (p *Profile) CraftFirstAvailable() (string, error) {
	craftable := p.CraftableRecipes()
	if len(craftable) == 0 {
		return "", fmt.Errorf("progression: not enough Aether Shards to craft")
	}
	chosen := craftable[len(craftable)-1].Recipe.ID
	for i := len(craftable) - 1; i >= 0; i-- {
		r := craftable[i].Recipe
		if len(r.Outputs) == 0 {
			continue
		}
		outID := r.Outputs[0].Item
		if itemDef, ok := p.bundle.Items.Item(outID); ok && itemDef.Equip != "" {
			if eqID, ok := p.Equip.Equipped(itemDef.Equip); !ok || eqID != outID {
				chosen = r.ID
				break
			}
		}
	}
	return p.Craft(chosen)
}

// Snapshot serializes all character progression into a JSON-ready value.
func (p *Profile) Snapshot() ProfileSnapshot {
	talents := make(map[string]int, len(p.Talents))
	for k, v := range p.Talents {
		talents[k] = v
	}
	chests := make(map[string]bool, len(p.OpenedChests))
	for k, v := range p.OpenedChests {
		chests[k] = v
	}
	wps := make(map[string]bool, len(p.UnlockedWaypoints))
	for k, v := range p.UnlockedWaypoints {
		wps[k] = v
	}
	skyseeds := make(map[string]bool, len(p.CollectedSkyseeds))
	for k, v := range p.CollectedSkyseeds {
		skyseeds[k] = v
	}
	ranks := make(map[string]int, len(p.SkillRanks))
	for k, v := range p.SkillRanks {
		ranks[k] = v
	}
	dClears := make(map[string]int, len(p.DungeonClears))
	for k, v := range p.DungeonClears {
		dClears[k] = v
	}
	dBest := make(map[string]float32, len(p.DungeonBestSec))
	for k, v := range p.DungeonBestSec {
		dBest[k] = v
	}
	friendsCopy := make([]FriendRecord, len(p.Friends))
	copy(friendsCopy, p.Friends)
	reqsCopy := make([]FriendRequestRecord, len(p.FriendRequests))
	copy(reqsCopy, p.FriendRequests)
	partyCopy := p.Party
	if len(p.Party.Members) > 0 {
		partyCopy.Members = make([]PartyMemberRecord, len(p.Party.Members))
		copy(partyCopy.Members, p.Party.Members)
	}
	cloneBoolMap := func(src map[string]bool) map[string]bool {
		if len(src) == 0 {
			return nil
		}
		dst := make(map[string]bool, len(src))
		for k, v := range src {
			if v {
				dst[k] = true
			}
		}
		return dst
	}
	return ProfileSnapshot{
		Version:                 SnapshotVersion,
		Name:                    p.Name,
		Class:                   p.Class,
		Gender:                  p.Gender % 2,
		Appearance:              p.Appearance.Normalize(),
		UnlockedOutfits:         p.UnlockedOutfits,
		UnlockedMounts:          p.UnlockedMounts | DefaultUnlockedMounts,
		SelectedMount:           p.ActiveMountDef().ID,
		Level:                   p.Level,
		XP:                      p.XP,
		Clears:                  p.Clears,
		Gold:                    p.Gold,
		Enhance:                 p.Enhance,
		Enchants:                p.Enchants,
		Gems:                    p.Gems,
		Talents:                 talents,
		SkillRanks:              ranks,
		OpenedChests:            chests,
		UnlockedWaypoints:       wps,
		CollectedSkyseeds:       skyseeds,
		DungeonClears:           dClears,
		DungeonBestSec:          dBest,
		RandomDungeonClears:     p.RandomDungeonClears,
		DailyRandomClaimed:      p.DailyRandomClaimed,
		Instance:                p.Instance,
		Economy:                 cloneEconomyState(p.Economy),
		Professions:             p.Professions,
		Pets:                    p.Pets,
		Achievements:            p.Achievements,
		Events:                  p.Events,
		Ops:                     p.Ops,
		Realm:                   p.Realm,
		Guild:                   p.Guild,
		GuildCheckInDate:        p.GuildCheckInDate,
		GuildStarterGranted:     p.GuildStarterGranted,
		Friends:                 friendsCopy,
		FriendRequests:          reqsCopy,
		FriendGiftDate:          p.FriendGiftDate,
		FriendGiftsSentToday:    p.FriendGiftsSentToday,
		FriendGiftsClaimedToday: p.FriendGiftsClaimedToday,
		Party:                   partyCopy,
		Bag:                     p.Bag.Snapshot(),
		BagBound:                p.BagBound,
		Bank:                    p.Bank.Snapshot(),
		BankBound:               p.BankBound,
		BankGold:                p.BankGold,
		Equipment:               p.Equip.Snapshot(),
		Quests:                  p.Quests.Snapshot(),
		DailyCycle:              p.DailyCycle,
		WeeklyCycle:             p.WeeklyCycle,
		DailyBonusClaimed:       p.DailyBonusClaimed,
		TrackedQuests:           cloneBoolMap(p.TrackedQuests),
		ClaimedQuests:           cloneBoolMap(p.ClaimedQuests),
		ReadyQuests:             cloneBoolMap(p.ReadyQuests),
		DailyDoneIDs:            cloneBoolMap(p.DailyDoneIDs),
		WeeklyDoneIDs:           cloneBoolMap(p.WeeklyDoneIDs),
		WorldDoneIDs:            cloneBoolMap(p.WorldDoneIDs),
		LootPity:                p.Loot.State(),
		LootStream:              p.stream.State(),
		Tutorial:                p.Tutorial,
		LastZone:                p.LastZone,
		DurabilityLoss:          p.DurabilityLoss,
		DurabilityIlvl:          p.DurabilityIlvl,
		Endgame:                 p.Endgame,
		Explored:                p.ExploredSnapshot(),
	}
}

// MigrateSnapshot upgrades older persisted ProfileSnapshot schema versions (1..SnapshotVersion)
// to the current SnapshotVersion and rejects invalid or newer-than-supported versions.
func MigrateSnapshot(snap ProfileSnapshot) (ProfileSnapshot, error) {
	if snap.Version < 1 || snap.Version > SnapshotVersion {
		return ProfileSnapshot{}, fmt.Errorf("progression: unsupported snapshot version %d (supported 1..%d)", snap.Version, SnapshotVersion)
	}
	if snap.Version < 2 {
		snap.UnlockedMounts |= DefaultUnlockedMounts
		if snap.SelectedMount == 0 {
			snap.SelectedMount = 1
		}
		snap.Appearance = snap.Appearance.Normalize()
		snap.Version = 2
	}
	if snap.Version < 3 {
		snap.Gender %= 2
		if snap.Level < 1 {
			snap.Level = 1
		}
		snap.Version = 3
	}
	if snap.Version < 4 {
		// v4 only adds fields whose zero values are valid defaults (the Ensure*Initialized helpers fill them on Restore), so no transform is needed.
		snap.Version = 4
	}
	if snap.Version < 5 {
		// v5 adds the onboarding tutorial: a character that already left level 1 before it existed has played past everything it teaches, so it is recorded as finished instead of starting over.
		if snap.Level > 1 {
			snap.Tutorial = TutorialState{Step: protocol.TutorialStepCount, Done: true}
		}
		// v5 splits the single gathering skill into Mining (index 0), Herbalism and Fishing: both new skills start at the old gathering level so no node the character could harvest becomes locked.
		if snap.Professions.Initialized {
			for _, idx := range []uint8{data.ProfHerbalism, data.ProfFishing} {
				snap.Professions.Levels[idx] = snap.Professions.Levels[data.ProfMining]
				snap.Professions.XPs[idx] = snap.Professions.XPs[data.ProfMining]
			}
		}
		snap.Version = 5
	}
	if snap.Version < 6 {
		// v6 adds slot durability and the endgame ledger; their zero values are a fully repaired character with no endgame rewards this week.
		snap.Version = 6
	}
	if snap.Version < 7 {
		// v7 lets a letter carry up to MaxMailAttachments item stacks and expire: the single legacy attachment moves into Items, and Restore stamps unstamped letters with the server clock so their MailExpiry starts now.
		migrateMailV7(&snap.Economy)
		snap.Version = 7
	}
	if snap.Version < 8 {
		// v8 adds the world map's explored cells: a character saved before it is credited with the surroundings of Sanctuary Town and of every waypoint it unlocked, since it has stood at each of them.
		snap.Explored = seedExploredV8(snap)
		snap.Version = 8
	}
	return snap, nil
}

// Restore loads a previously persisted ProfileSnapshot into p.
func (p *Profile) Restore(snap ProfileSnapshot) error {
	migrated, err := MigrateSnapshot(snap)
	if err != nil {
		return err
	}
	snap = migrated
	migrateLegacyIDs(&snap)
	var changes []ItemRestoreChange
	bagReport, err := restoreContainerContent(p.Bag, snap.Bag)
	if err != nil {
		return fmt.Errorf("progression: restore bag: %w", err)
	}
	changes = appendRestoreChanges(changes, "bag", bagReport)
	p.BagBound = snap.BagBound
	clearEmptyBound(p.Bag, p.BagBound[:])
	if p.Bank != nil {
		if len(snap.Bank.Slots) > 0 {
			bankReport, err := restoreContainerContent(p.Bank, snap.Bank)
			if err != nil {
				return fmt.Errorf("progression: restore bank: %w", err)
			}
			changes = appendRestoreChanges(changes, "bank", bankReport)
		} else {
			p.Bank.Clear()
		}
	}
	p.BankBound = snap.BankBound
	if p.Bank != nil {
		clearEmptyBound(p.Bank, p.BankBound[:])
	}
	p.BankGold = snap.BankGold
	equipReport, err := restoreEquipmentContent(p.Equip, snap.Equipment)
	if err != nil {
		return fmt.Errorf("progression: restore equipment: %w", err)
	}
	changes = appendRestoreChanges(changes, "equipment", equipReport)
	p.RestoreChanges = changes
	p.equipCacheValid = false
	if err := p.Quests.Restore(snap.Quests); err != nil {
		return fmt.Errorf("progression: restore quests: %w", err)
	}
	if err := p.Loot.SetState(snap.LootPity); err != nil {
		return fmt.Errorf("progression: restore loot pity: %w", err)
	}
	p.stream.SetState(snap.LootStream)
	p.Name = snap.Name
	p.Class = snap.Class
	p.Gender = snap.Gender % 2
	p.Appearance = snap.Appearance.Normalize()
	p.UnlockedOutfits = snap.UnlockedOutfits
	p.UnlockedMounts = snap.UnlockedMounts | DefaultUnlockedMounts
	if snap.SelectedMount >= 1 && int(snap.SelectedMount) <= len(MountCatalog) && p.IsMountUnlocked(snap.SelectedMount) {
		p.SelectedMount = snap.SelectedMount
	} else {
		p.SelectedMount = 1
	}
	p.Level = min(max(snap.Level, 1), MaxProfileLevel, LevelCap())
	p.XP = snap.XP
	if p.Level >= LevelCap() {
		// XP never accumulates at the level cap (AddXP); a save from before the cap existed may still carry some.
		p.XP = 0
	}
	p.Clears = snap.Clears
	p.Gold = snap.Gold
	p.Enhance = snap.Enhance
	p.Enchants = snap.Enchants
	p.Gems = snap.Gems
	p.Talents = make(map[string]int, len(snap.Talents))
	for k, v := range snap.Talents {
		p.Talents[k] = v
	}
	p.SkillRanks = make(map[string]int, len(snap.SkillRanks))
	for k, v := range snap.SkillRanks {
		p.SkillRanks[k] = v
	}
	p.RestoreChanges = append(p.RestoreChanges, p.clampRestoredNumbers(snap.Level)...)
	p.OpenedChests = make(map[string]bool, len(snap.OpenedChests))
	for k, v := range snap.OpenedChests {
		p.OpenedChests[k] = v
	}
	p.UnlockedWaypoints = make(map[string]bool, len(snap.UnlockedWaypoints))
	for _, wp := range world.Waypoints {
		if wp.DefaultUnlocked {
			p.UnlockedWaypoints[wp.ID] = true
		}
	}
	for k, v := range snap.UnlockedWaypoints {
		p.UnlockedWaypoints[k] = v
	}
	p.CollectedSkyseeds = make(map[string]bool, len(snap.CollectedSkyseeds))
	for k, v := range snap.CollectedSkyseeds {
		p.CollectedSkyseeds[k] = v
	}
	p.DungeonClears = make(map[string]int, len(snap.DungeonClears))
	for k, v := range snap.DungeonClears {
		p.DungeonClears[k] = v
	}
	p.DungeonBestSec = make(map[string]float32, len(snap.DungeonBestSec))
	for k, v := range snap.DungeonBestSec {
		p.DungeonBestSec[k] = v
	}
	p.RandomDungeonClears = snap.RandomDungeonClears
	p.DailyRandomClaimed = snap.DailyRandomClaimed
	p.LastRandomWing = -1
	p.Instance = snap.Instance
	p.EnsureInstanceCycle(p.Now())
	p.Economy = cloneEconomyState(snap.Economy)
	p.EnsureEconomyInitialized()
	p.stampMailSentAt(p.Now())
	p.Professions = snap.Professions
	p.EnsureProfessionsInitialized()
	p.Pets = snap.Pets
	p.EnsurePetsInitialized()
	p.Achievements = snap.Achievements
	p.EnsureAchievementsInitialized()
	p.Events = snap.Events
	p.EnsureEventsInitialized()
	p.RestoreChanges = append(p.RestoreChanges, p.clampRestoredWallet()...)
	p.Ops = snap.Ops
	p.Realm = snap.Realm
	p.EnsureRealmInitialized()
	p.EvaluateAchievements()
	p.Guild = snap.Guild
	p.GuildCheckInDate = snap.GuildCheckInDate
	p.GuildStarterGranted = snap.GuildStarterGranted
	p.FriendGiftDate = snap.FriendGiftDate
	p.FriendGiftsSentToday = snap.FriendGiftsSentToday
	p.FriendGiftsClaimedToday = snap.FriendGiftsClaimedToday
	if len(snap.Friends) > 0 {
		p.Friends = make([]FriendRecord, len(snap.Friends))
		copy(p.Friends, snap.Friends)
	} else {
		p.Friends = nil
	}
	if len(snap.FriendRequests) > 0 {
		p.FriendRequests = make([]FriendRequestRecord, len(snap.FriendRequests))
		copy(p.FriendRequests, snap.FriendRequests)
	} else {
		p.FriendRequests = nil
	}
	p.Party = snap.Party
	if len(snap.Party.Members) > 0 {
		p.Party.Members = make([]PartyMemberRecord, len(snap.Party.Members))
		copy(p.Party.Members, snap.Party.Members)
	} else {
		p.Party.Members = nil
	}
	restoreBoolMap := func(src map[string]bool) map[string]bool {
		dst := make(map[string]bool, len(src))
		for k, v := range src {
			if v {
				dst[k] = true
			}
		}
		return dst
	}
	p.DailyCycle = snap.DailyCycle
	p.WeeklyCycle = snap.WeeklyCycle
	p.DailyBonusClaimed = snap.DailyBonusClaimed
	p.TrackedQuests = restoreBoolMap(snap.TrackedQuests)
	p.ClaimedQuests = restoreBoolMap(snap.ClaimedQuests)
	p.ReadyQuests = restoreBoolMap(snap.ReadyQuests)
	p.DailyDoneIDs = restoreBoolMap(snap.DailyDoneIDs)
	p.WeeklyDoneIDs = restoreBoolMap(snap.WeeklyDoneIDs)
	p.WorldDoneIDs = restoreBoolMap(snap.WorldDoneIDs)
	p.Tutorial = snap.Tutorial
	if p.Tutorial.Step > protocol.TutorialStepCount {
		p.Tutorial.Step = protocol.TutorialStepCount
	}
	p.LastZone = snap.LastZone
	p.DurabilityLoss = clampDurabilityLoss(snap.DurabilityLoss)
	p.DurabilityIlvl = clampDurabilityIlvl(snap.DurabilityIlvl, p.DurabilityLoss)
	p.Endgame = snap.Endgame
	p.restoreExplored(snap.Explored)
	p.EnsureQuestCycles(p.Now())
	p.Quests.StartReady()
	return nil
}
