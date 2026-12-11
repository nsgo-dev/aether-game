package progression

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/quest"
)

const (
	MaxProfessionLevel      = 100
	ProfessionTrainGoldCost = 40
	ProfessionTrainXPGrant  = 100
)

// ProfessionState persists skill levels, XP progress, specialization branches,
// harvested node mask, and lifetime counts across all 6 professions.
type ProfessionState struct {
	Initialized   bool      `json:"initialized"`
	Levels        [6]uint16 `json:"levels"`
	XPs           [6]uint16 `json:"xps"`
	Specs         [6]uint8  `json:"specs,omitempty"`
	GatheredMask  uint16    `json:"gatheredMask,omitempty"`
	TotalGathered uint32    `json:"totalGathered,omitempty"`
	TotalCrafted  uint32    `json:"totalCrafted,omitempty"`
	// GatherResetDay is the UTC day key (DailyCycleKey) of the last manual node refresh; the refresh is allowed once per UTC day.
	GatherResetDay string `json:"gatherResetDay,omitempty"`
}

// GatherResult reports the yield from harvesting one overworld resource node.
type GatherResult struct {
	NodeName   string
	ItemID     string
	Quantity   int
	BonusItem  string
	BonusQty   int
	GoldGained int
	SkillXP    int
	NewLevel   uint16
	LeveledUp  bool
	Critical   bool
}

// CraftResult reports the output from crafting one or more profession recipes.
type CraftResult struct {
	RecipeName       string
	Profession       uint8
	OutputItem       string
	OutputQty        int
	MasterworkShards int
	UsedBankMats     bool
	GoldSpent        int
	SkillXP          int
	NewLevel         uint16
	LeveledUp        bool
	Critical         bool
}

// ProfessionXPForNext returns the Skill XP needed to advance from level lv to lv+1.
func ProfessionXPForNext(lv uint16) uint16 {
	if lv < 1 {
		lv = 1
	}
	return 60 + (lv-1)*15
}

// ProfessionRankTitle returns the Chinese mastery tier title for skill level lv.
func ProfessionRankTitle(lv uint16) string {
	switch {
	case lv >= 70:
		return "宗师"
	case lv >= 35:
		return "专家"
	case lv >= 15:
		return "熟练"
	default:
		return "见习"
	}
}

func (p *Profile) initProfessionState() {
	p.Professions = ProfessionState{
		Initialized: true,
		Levels:      [6]uint16{1, 1, 1, 1, 1, 1},
	}
}

// EnsureProfessionsInitialized backfills level-1 profession state for legacy saves.
func (p *Profile) EnsureProfessionsInitialized() {
	if p.Professions.Initialized {
		for i := range 6 {
			if p.Professions.Levels[i] < 1 {
				p.Professions.Levels[i] = 1
			}
			if p.Professions.Specs[i] > 2 {
				p.Professions.Specs[i] = 0
			}
		}
		return
	}
	p.initProfessionState()
}

// SelectProfessionSpec sets specialization branch spec (0=None, 1=Branch A, 2=Branch B)
// for profession profIdx and returns the selected branch display name.
func (p *Profile) SelectProfessionSpec(profIdx uint8, spec uint8) (string, error) {
	p.EnsureProfessionsInitialized()
	if profIdx >= data.ProfessionCount {
		return "", fmt.Errorf("无效专业索引 #%d", profIdx)
	}
	if spec > 2 {
		return "", fmt.Errorf("无效专精分支 #%d", spec)
	}
	p.Professions.Specs[profIdx] = spec
	if spec == 0 {
		return "未专精", nil
	}
	return data.ProfessionCatalog[profIdx].Specs[spec-1].Name, nil
}

// TotalMaterialCount returns the combined item count across Bag and Warehouse (Reagent Bank).
func (p *Profile) TotalMaterialCount(itemID string) int {
	total := 0
	if p.Bag != nil {
		total += p.Bag.Count(itemID)
	}
	if p.Bank != nil {
		total += p.Bank.Count(itemID)
	}
	return total
}

func (p *Profile) consumeMaterial(itemID string, count int) (usedBank bool, err error) {
	if count <= 0 {
		return false, nil
	}
	bagHave := 0
	if p.Bag != nil {
		bagHave = p.Bag.Count(itemID)
	}
	fromBag := min(bagHave, count)
	fromBank := count - fromBag
	if fromBank > 0 {
		if p.Bank == nil || p.Bank.Count(itemID) < fromBank {
			return false, fmt.Errorf("材料不足：%s", itemID)
		}
	}
	if fromBag > 0 {
		if err := p.Bag.Remove(itemID, fromBag); err != nil {
			return false, err
		}
	}
	if fromBank > 0 {
		if err := p.Bank.Remove(itemID, fromBank); err != nil {
			// Roll back bag consumption on unexpected failure.
			if fromBag > 0 {
				_, _ = p.Bag.Add(itemID, fromBag)
			}
			return false, err
		}
		usedBank = true
	}
	return usedBank, nil
}

// EffectiveRecipeGoldCost returns the per-craft Gold cost after specialization discounts.
func (p *Profile) EffectiveRecipeGoldCost(rec data.ProfessionRecipeDef) int {
	p.EnsureProfessionsInitialized()
	cost := rec.GoldCost
	if cost <= 0 {
		return 0
	}
	profIdx := rec.Profession % data.ProfessionCount
	spec := p.Professions.Specs[profIdx]
	switch {
	case profIdx == data.ProfAlchemy && spec == 2:
		cost = max(1, (cost*70+50)/100)
	case profIdx == data.ProfBlacksmithing && spec == 2:
		cost = max(1, (cost*75+50)/100)
	case profIdx == data.ProfCooking && spec == 2:
		cost = max(1, (cost*70+50)/100)
	}
	return cost
}

func (p *Profile) addProfessionXP(profIdx uint8, amount int) (newLv uint16, leveled bool) {
	p.EnsureProfessionsInitialized()
	idx := int(profIdx % data.ProfessionCount)
	if amount <= 0 {
		return p.Professions.Levels[idx], false
	}
	lv := p.Professions.Levels[idx]
	xp := int(p.Professions.XPs[idx]) + amount
	for lv < MaxProfessionLevel {
		need := int(ProfessionXPForNext(lv))
		if xp < need {
			break
		}
		xp -= need
		lv++
		leveled = true
	}
	if lv >= MaxProfessionLevel {
		lv = MaxProfessionLevel
		xp = 0
	}
	p.Professions.Levels[idx] = lv
	p.Professions.XPs[idx] = uint16(xp)
	return lv, leveled
}

// GatherNode harvests overworld resource node nodeIdx (0..11), rolling quantity,
// Gathering Crit double-yield, specialization perks, bonus rare drops, and Gathering skill XP.
func (p *Profile) GatherNode(nodeIdx int, entropy uint64) (GatherResult, error) {
	p.EnsureProfessionsInitialized()
	if nodeIdx < 0 || nodeIdx >= len(world.GatherNodes) {
		return GatherResult{}, fmt.Errorf("无效采集资源点 #%d", nodeIdx)
	}
	node := world.GatherNodes[nodeIdx]
	bit := uint16(1 << uint(nodeIdx))
	if p.Professions.GatheredMask&bit != 0 {
		return GatherResult{}, fmt.Errorf("「%s」正在再生中，请先采集其他资源点或刷新", node.Name)
	}
	gLv := p.Professions.Levels[data.ProfGathering]
	if gLv < node.ReqSkill {
		return GatherResult{}, fmt.Errorf("需要采集熟练度 Lv.%d 才可采集「%s」", node.ReqSkill, node.Name)
	}
	gSpec := p.Professions.Specs[data.ProfGathering]

	// Deterministic roll from entropy + lifetime count.
	roll := (entropy ^ (uint64(p.Professions.TotalGathered+1) * 0x9e3779b97f4a7c15) ^ uint64(nodeIdx)*131)
	span := max(1, node.MaxQty-node.MinQty+1)
	qty := node.MinQty + int(roll%uint64(span))

	critPct := min(65, 15+int(gLv))
	if gSpec == 1 { // 丰饶勘探: +12% crit double-yield & +1 guaranteed material
		critPct = min(80, critPct+12)
	}
	crit := int((roll>>11)%100) < critPct
	bonusQty := 0
	if crit {
		qty *= 2
		if node.BonusItem != "" {
			bonusQty = 1
		}
	}
	if gSpec == 1 {
		qty++
	}
	if gSpec == 2 && node.BonusItem != "" { // 秘宝寻踪: guaranteed rare bonus drop
		bonusQty = max(1, bonusQty)
		if crit {
			bonusQty = 2
		}
	}

	if err := p.AddBagItemStrict(node.ItemID, qty); err != nil {
		return GatherResult{}, fmt.Errorf("行囊已满，请先整理背包再采集")
	}
	if bonusQty > 0 {
		p.AddBagItemOrMail(node.BonusItem, bonusQty, "采集驿站", "采集稀有副产物补发："+node.Name)
	}

	goldGain := 6 + int(gLv)
	if crit {
		goldGain += 10
	}
	if gSpec == 2 { // 秘宝寻踪: +50% Gold
		goldGain = goldGain * 3 / 2
	}
	p.creditGold(goldGain)
	p.AddXP(15)
	p.Professions.GatheredMask |= bit
	p.Professions.TotalGathered++
	sxp := node.SkillXP
	if crit {
		sxp = sxp * 3 / 2
	}
	newLv, leveled := p.addProfessionXP(data.ProfGathering, sxp)

	p.RecordQuestEvent(quest.Collected{Item: node.ItemID, Amount: qty}.Event())
	if bonusQty > 0 && node.BonusItem != "" {
		p.RecordQuestEvent(quest.Collected{Item: node.BonusItem, Amount: bonusQty}.Event())
	}

	return GatherResult{
		NodeName:   node.Name,
		ItemID:     node.ItemID,
		Quantity:   qty,
		BonusItem:  node.BonusItem,
		BonusQty:   bonusQty,
		GoldGained: goldGain,
		SkillXP:    sxp,
		NewLevel:   newLv,
		LeveledUp:  leveled,
		Critical:   crit,
	}, nil
}

// RefreshGatherNodes clears the harvested node mask so all 12 resource nodes respawn.
func (p *Profile) RefreshGatherNodes() {
	p.EnsureProfessionsInitialized()
	p.Professions.GatheredMask = 0
}

// GatherResetAvailable reports whether the once-per-UTC-day manual node refresh is still unused at now.
func (p *Profile) GatherResetAvailable(now time.Time) bool {
	p.EnsureProfessionsInitialized()
	return p.Professions.GatherResetDay != DailyCycleKey(now)
}

// ResetGatherNodesDaily is the player-facing node refresh: it clears the harvested mask at most once per UTC day per character (persisted in GatherResetDay). A refresh with nothing harvested is refused without spending the daily use.
func (p *Profile) ResetGatherNodesDaily(now time.Time) error {
	p.EnsureProfessionsInitialized()
	if !p.GatherResetAvailable(now) {
		return fmt.Errorf("今日已巡回刷新过资源点（每日 1 次，UTC 0 点重置）")
	}
	if p.Professions.GatheredMask == 0 {
		return fmt.Errorf("所有资源点均可采集，无需刷新")
	}
	p.Professions.GatheredMask = 0
	p.Professions.GatherResetDay = DailyCycleKey(now)
	return nil
}

// RespawnGatherNode clears the harvested bit for one overworld resource node.
// Returns true if the node transitioned from harvested to available.
func (p *Profile) RespawnGatherNode(nodeIdx int) bool {
	p.EnsureProfessionsInitialized()
	if nodeIdx < 0 || nodeIdx >= len(world.GatherNodes) {
		return false
	}
	bit := uint16(1 << uint(nodeIdx))
	if p.Professions.GatheredMask&bit == 0 {
		return false
	}
	p.Professions.GatheredMask &^= bit
	return true
}

// CraftProfessionRecipe crafts times (1..5) batches of data.ProfessionRecipes[recipeIdx],
// consuming materials from Bag + Warehouse (Reagent Bank) & Gold, applying specialization
// bonuses, rolling Critical Craft bonus output, and granting Skill XP.
func (p *Profile) CraftProfessionRecipe(recipeIdx int, times int, entropy uint64) (CraftResult, error) {
	p.EnsureProfessionsInitialized()
	if recipeIdx < 0 || recipeIdx >= len(data.ProfessionRecipes) {
		return CraftResult{}, fmt.Errorf("无效专业配方 #%d", recipeIdx)
	}
	if times < 1 {
		times = 1
	}
	if times > 5 {
		times = 5
	}
	rec := data.ProfessionRecipes[recipeIdx]
	profIdx := rec.Profession % data.ProfessionCount
	curLv := p.Professions.Levels[profIdx]
	spec := p.Professions.Specs[profIdx]
	if curLv < rec.ReqLevel {
		meta := data.ProfessionCatalog[profIdx]
		return CraftResult{}, fmt.Errorf("需要 %s Lv.%d 才可制造「%s」", meta.Name, rec.ReqLevel, rec.Name)
	}
	unitGold := p.EffectiveRecipeGoldCost(rec)
	totalGold := unitGold * times
	if p.Gold < totalGold {
		return CraftResult{}, fmt.Errorf("金币不足（制造费用 %d 金，当前持有 %d 金）", totalGold, p.Gold)
	}
	for _, ing := range rec.Inputs {
		need := ing.Count * times
		have := p.TotalMaterialCount(ing.ItemID)
		if have < need {
			ingName := ing.ItemID
			if def, ok := p.bundle.Items.Item(ing.ItemID); ok {
				ingName = def.Name
			}
			return CraftResult{}, fmt.Errorf("材料不足：%s 需要 %d（背包+仓库持有 %d）", ingName, need, have)
		}
	}

	// Consume ingredients (Bag first, then Warehouse Reagent Bank) & Gold.
	usedBank := false
	for _, ing := range rec.Inputs {
		fromBank, err := p.consumeMaterial(ing.ItemID, ing.Count*times)
		if err != nil {
			return CraftResult{}, err
		}
		if fromBank {
			usedBank = true
		}
	}
	p.Gold -= totalGold

	// Roll Critical Craft (+bonus output & +50% Skill XP).
	roll := (entropy ^ (uint64(p.Professions.TotalCrafted+1) * 0x517cc1b727220a95) ^ uint64(recipeIdx)*257)
	critPct := min(45, 15+int(curLv)/2)
	switch {
	case profIdx == data.ProfAlchemy && spec == 1:
		critPct = min(70, critPct+15)
	case profIdx == data.ProfCooking && spec == 1:
		critPct = min(72, critPct+18)
	case profIdx == data.ProfArtificing && spec == 1:
		critPct = min(70, critPct+15)
	}
	crit := int((roll>>7)%100) < critPct

	outQty := rec.OutputCount * times
	masterworkShards := 0
	if crit {
		bonus := max(1, rec.OutputCount/2)
		if profIdx == data.ProfCooking && spec == 1 {
			bonus++
		}
		outQty += bonus
		if profIdx == data.ProfBlacksmithing && spec == 1 {
			masterworkShards = 2
			p.AddBagItemOrMail("aether-shard", masterworkShards, "圣殿锻炉", "锻造大成功返还碎片")
		}
	}
	p.AddBagItemOrMail(rec.OutputItem, outQty, "专业工坊", "制造物品补发："+rec.Name)

	sxp := rec.SkillXP * times
	if crit {
		sxp = sxp * 3 / 2
	}
	if (profIdx == data.ProfAlchemy && spec == 2) ||
		(profIdx == data.ProfEngineering && spec == 2) ||
		(profIdx == data.ProfArtificing && spec == 2) {
		sxp = sxp * 5 / 4
	}
	p.AddXP(12 * times)
	p.Professions.TotalCrafted += uint32(times)
	newLv, leveled := p.addProfessionXP(profIdx, sxp)

	// Advance matching collection & gear-refining quests.
	p.RecordQuestEvent(quest.Collected{Item: rec.OutputItem, Amount: outQty}.Event())
	if profIdx == data.ProfBlacksmithing || profIdx == data.ProfArtificing {
		p.RecordQuestEvent(quest.Collected{Item: "gear-refine", Amount: 1}.Event())
	}

	return CraftResult{
		RecipeName:       rec.Name,
		Profession:       profIdx,
		OutputItem:       rec.OutputItem,
		OutputQty:        outQty,
		MasterworkShards: masterworkShards,
		UsedBankMats:     usedBank,
		GoldSpent:        totalGold,
		SkillXP:          sxp,
		NewLevel:         newLv,
		LeveledUp:        leveled,
		Critical:         crit,
	}, nil
}

// TrainProfession pays 40 Gold at the Profession Master to gain +100 Skill XP in profIdx.
func (p *Profile) TrainProfession(profIdx uint8) (uint16, bool, error) {
	p.EnsureProfessionsInitialized()
	idx := profIdx % data.ProfessionCount
	if p.Professions.Levels[idx] >= MaxProfessionLevel {
		return MaxProfessionLevel, false, fmt.Errorf("该专业已达宗师满级 Lv.%d", MaxProfessionLevel)
	}
	if p.Gold < ProfessionTrainGoldCost {
		return p.Professions.Levels[idx], false, fmt.Errorf("金币不足（进修需要 %d 金，当前持有 %d 金）", ProfessionTrainGoldCost, p.Gold)
	}
	p.Gold -= ProfessionTrainGoldCost
	newLv, leveled := p.addProfessionXP(idx, ProfessionTrainXPGrant)
	return newLv, leveled, nil
}

// ProfessionStatBonuses returns permanent combat passive bonuses derived from all
// crafting profession skill levels above Lv.1 and active specialization branches.
func (p *Profile) ProfessionStatBonuses() StatBonuses {
	if !p.Professions.Initialized {
		return StatBonuses{}
	}
	lvlBonus := func(idx uint8) float64 {
		lv := p.Professions.Levels[idx]
		if lv <= 1 {
			return 0
		}
		return float64(lv - 1)
	}
	alch := lvlBonus(data.ProfAlchemy)
	bs := lvlBonus(data.ProfBlacksmithing)
	eng := lvlBonus(data.ProfEngineering)
	cook := lvlBonus(data.ProfCooking)
	art := lvlBonus(data.ProfArtificing)

	alchMult := 1.0
	if p.Professions.Specs[data.ProfAlchemy] == 1 {
		alchMult = 1.25
	}
	bsPowMult := 1.0
	bsExtraHP := 0.0
	if p.Professions.Specs[data.ProfBlacksmithing] == 1 {
		bsPowMult = 1.25
	} else if p.Professions.Specs[data.ProfBlacksmithing] == 2 {
		bsExtraHP = bs * 3.0
	}
	engCritBonus := 0.0
	engCDMult := 1.0
	if p.Professions.Specs[data.ProfEngineering] == 1 {
		engCritBonus = 0.01
	} else if p.Professions.Specs[data.ProfEngineering] == 2 {
		engCDMult = 2.0
	}
	cookMult := 1.0
	if p.Professions.Specs[data.ProfCooking] == 2 {
		cookMult = 1.25
	}
	artReactMult := 1.0
	artPowMult := 1.0
	if p.Professions.Specs[data.ProfArtificing] == 1 {
		artReactMult = 1.25
	} else if p.Professions.Specs[data.ProfArtificing] == 2 {
		artPowMult = 1.30
	}

	return StatBonuses{
		MaxHealth:   alch*4.0*alchMult + cook*5.0*cookMult + bsExtraHP,
		MaxMana:     alch * 2.0 * alchMult,
		PowerBonus:  bs*1.5*bsPowMult + art*1.0*artPowMult,
		MoveSpeed:   cook * 0.01 * cookMult,
		CritChance:  eng*0.002 + engCritBonus,
		CooldownPct: eng * 0.001 * engCDMult,
		ReactionPct: art * 0.01 * artReactMult,
	}
}

// BuildProfessionView packs authoritative profession skill state for ProfileUpdate.
func (p *Profile) BuildProfessionView() *protocol.ProfessionView {
	p.EnsureProfessionsInitialized()
	return &protocol.ProfessionView{
		Levels:        p.Professions.Levels,
		XPs:           p.Professions.XPs,
		Specs:         p.Professions.Specs,
		GatheredMask:  p.Professions.GatheredMask,
		TotalGathered: p.Professions.TotalGathered,
		TotalCrafted:  p.Professions.TotalCrafted,
		// Business rule: the panel greys out the refresh button once today's single use is spent.
		GatherResetUsed: !p.GatherResetAvailable(time.Now()),
	}
}
