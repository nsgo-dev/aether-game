package sim

import (
	"fmt"
	"sort"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/stats"
)

type buffEffectSpec struct {
	effectName string
	kind       uint8
	debuff     bool
	cancelable bool
	zhLabel    string
}

var buffEffectSpecs = []buffEffectSpec{
	{effectName: "aegis-shield", kind: protocol.BuffAegisShield, cancelable: true, zhLabel: "圣佑护盾"},
	{effectName: "taunt-resolve", kind: protocol.BuffTauntResolve, cancelable: true, zhLabel: "战意咆哮"},
	{effectName: "sanctuary-ward", kind: protocol.BuffSanctuaryWard, cancelable: true, zhLabel: "圣殿庇护"},
	{effectName: "sanctuary-hot", kind: protocol.BuffSanctuaryHoT, cancelable: true, zhLabel: "圣光回春"},
	{effectName: "arcane-surge", kind: protocol.BuffArcaneSurge, cancelable: true, zhLabel: "奥术涌动"},
	{effectName: "celestial-bastion-ward", kind: protocol.BuffCelestialBastion, cancelable: true, zhLabel: "炽焰壁垒"},
	{effectName: "elixir-fury-buff", kind: protocol.BuffElixirFury, cancelable: true, zhLabel: "狂战合剂"},
	{effectName: "elixir-aegis-buff", kind: protocol.BuffElixirAegis, cancelable: true, zhLabel: "磐石合剂"},
	{effectName: "feast-starlight-buff", kind: protocol.BuffFeastStarlight, cancelable: true, zhLabel: "星辉盛宴"},
	{effectName: "sanctuary-blessing", kind: protocol.BuffSanctuaryBlessing, cancelable: true, zhLabel: "神像赐福"},
	{effectName: "scroll-haste-buff", kind: protocol.BuffScrollHaste, cancelable: true, zhLabel: "疾风迅捷"},
	{effectName: "abyssal-curse", kind: protocol.BuffAbyssalCurse, debuff: true, cancelable: false, zhLabel: "深渊诅咒"},
	{effectName: "solar-burn", kind: protocol.BuffSolarBurn, debuff: true, cancelable: false, zhLabel: "烈焰灼烧"},
	{effectName: "boss-exposed", kind: protocol.BuffBossExposed, debuff: true, cancelable: false, zhLabel: "破防易伤"},
	{effectName: "sunder-armor", kind: protocol.BuffSunderArmor, debuff: true, cancelable: false, zhLabel: "破甲裂防"},
	{effectName: "frostbite", kind: protocol.BuffFrostbite, debuff: true, cancelable: false, zhLabel: "冻伤迟缓"},
	{effectName: "taunt-fixate", kind: protocol.BuffTauntFixate, debuff: true, cancelable: false, zhLabel: "强制嘲讽"},
}

func buffSpecByEffectName(name string) (buffEffectSpec, bool) {
	for _, s := range buffEffectSpecs {
		if s.effectName == name {
			return s, true
		}
	}
	return buffEffectSpec{}, false
}

func buffSpecByKind(kind uint8) (buffEffectSpec, bool) {
	for _, s := range buffEffectSpecs {
		if s.kind == kind {
			return s, true
		}
	}
	return buffEffectSpec{}, false
}

// collectSheetBuffs converts active stats.Sheet effects into sorted, wire-ready BuffViews.
func (w *World) collectSheetBuffs(sheet *stats.Sheet, maxCount int) []protocol.BuffView {
	if sheet == nil {
		return nil
	}
	active := sheet.ActiveEffects()
	if len(active) == 0 {
		return nil
	}
	rate := max(1, w.tickRate)
	byKind := make(map[uint8]protocol.BuffView, len(active))
	for _, ae := range active {
		if ae.Suppressed {
			continue
		}
		spec, ok := buffSpecByEffectName(ae.Name)
		if !ok {
			continue
		}
		remSec := uint16(0)
		if ae.Remaining > 0 {
			sec := (ae.Remaining + rate - 1) / rate
			if sec > 65535 {
				sec = 65535
			}
			remSec = uint16(sec)
		}
		stacks := uint8(max(1, min(99, ae.Stacks)))
		var flags uint8
		if spec.debuff {
			flags |= protocol.BuffFlagDebuff
		}
		if prev, exists := byKind[spec.kind]; exists {
			sumStacks := int(prev.Stacks) + int(stacks)
			if sumStacks > 99 {
				sumStacks = 99
			}
			prev.Stacks = uint8(sumStacks)
			if remSec > prev.RemainingSec {
				prev.RemainingSec = remSec
			}
			byKind[spec.kind] = prev
		} else {
			byKind[spec.kind] = protocol.BuffView{
				Kind:         spec.kind,
				Stacks:       stacks,
				Flags:        flags,
				RemainingSec: remSec,
			}
		}
	}
	if len(byKind) == 0 {
		return nil
	}
	out := make([]protocol.BuffView, 0, len(byKind))
	for _, bv := range byKind {
		out = append(out, bv)
	}
	// Deterministic order: timed buffs first, then debuffs, sorted by Kind.
	sort.Slice(out, func(i, j int) bool {
		di := out[i].Flags&protocol.BuffFlagDebuff != 0
		dj := out[j].Flags&protocol.BuffFlagDebuff != 0
		if di != dj {
			return !di
		}
		return out[i].Kind < out[j].Kind
	})
	if len(out) > maxCount {
		out = out[:maxCount]
	}
	return out
}

func (w *World) collectPlayerBuffs(p *playerState) []protocol.BuffView {
	if p == nil {
		return nil
	}
	out := w.collectSheetBuffs(p.sheet, protocol.MaxPlayerBuffs)
	if p.mountedID > 0 && len(out) < protocol.MaxPlayerBuffs {
		out = append([]protocol.BuffView{{
			Kind:         protocol.BuffMounted,
			Stacks:       p.mountedID,
			Flags:        0,
			RemainingSec: 0,
		}}, out...)
		if len(out) > protocol.MaxPlayerBuffs {
			out = out[:protocol.MaxPlayerBuffs]
		}
	}
	// Append permanent passive synergy auras derived from active Party, Guild, and Friend Bond.
	if p.profile != nil && !p.isBot {
		addPassive := func(kind uint8, stacks uint8) {
			if len(out) >= protocol.MaxPlayerBuffs {
				return
			}
			out = append(out, protocol.BuffView{
				Kind:         kind,
				Stacks:       max(uint8(1), stacks),
				Flags:        protocol.BuffFlagPassive,
				RemainingSec: 0,
			})
		}
		if p.profile.HasPartyTrinity() {
			addPassive(protocol.BuffPartyTrinity, uint8(len(p.profile.Party.Members)+1))
		}
		if p.profile.InGuild() {
			addPassive(protocol.BuffGuildBlessing, uint8(min(99, max(1, int(p.profile.Guild.Level)))))
		}
		if tiers := min(uint32(6), p.profile.TotalFriendAffinity()/100); tiers > 0 {
			addPassive(protocol.BuffFriendBond, uint8(tiers))
		}
	}
	return out
}

func (w *World) collectBossBuffs() []protocol.BuffView {
	if w.zone != protocol.ZoneDungeon {
		return nil
	}
	out := w.collectSheetBuffs(w.boss.sheet, protocol.MaxBossBuffs)
	if w.hasAliveAdds() && len(out) < protocol.MaxBossBuffs {
		alive := uint8(0)
		for _, a := range w.adds {
			if a.shieldsBoss && a.sheet.Value("health") > 0 {
				alive++
			}
		}
		if alive > 0 {
			out = append(out, protocol.BuffView{
				Kind:         protocol.BuffBossShielded,
				Stacks:       alive,
				Flags:        protocol.BuffFlagPassive,
				RemainingSec: 0,
			})
		}
	}
	return out
}

// applyNamedBuff applies a data/stats.yaml timed effect by name onto p.sheet.
func (w *World) applyNamedBuff(p *playerState, source, effectName string) bool {
	if p == nil || p.sheet == nil {
		return false
	}
	eff, ok := w.bundle.Effects[effectName]
	if !ok {
		return false
	}
	_, err := p.sheet.Apply(source, eff)
	return err == nil
}

// cancelPlayerBuff removes a timed beneficial buff requested via CmdCancelBuff.
// Debuffs and permanent passive auras cannot be manually cancelled.
func (w *World) cancelPlayerBuff(p *playerState, kind uint8) {
	if p == nil || p.sheet == nil {
		return
	}
	if kind == protocol.BuffMounted {
		w.dismountPlayer(p, "Dismounted")
		return
	}
	spec, ok := buffSpecByKind(kind)
	if !ok || !spec.cancelable {
		return
	}
	removed := 0
	for _, ae := range p.sheet.ActiveEffects() {
		if ae.Name == spec.effectName {
			if p.sheet.RemoveEffect(ae.Handle) {
				removed++
			}
		}
	}
	if removed > 0 {
		w.markProfileDirty(p.peerID, fmt.Sprintf("Cancelled buff: %s", spec.zhLabel))
	}
}

// preserveTimedEffects copies active timed stats.Effect instances from oldSheet
// onto newSheet with their exact remaining duration and stack count so equipping
// gear or leveling up never wipes active Elixirs, Food, or Skill Buffs.
func (w *World) preserveTimedEffects(oldSheet, newSheet *stats.Sheet) {
	if oldSheet == nil || newSheet == nil {
		return
	}
	for _, ae := range oldSheet.ActiveEffects() {
		if ae.Remaining <= 0 {
			continue
		}
		eff, ok := w.bundle.Effects[ae.Name]
		if !ok || eff.Kind == stats.EffectInstant {
			continue
		}
		patched := eff
		patched.Steps = ae.Remaining
		stacks := max(1, ae.Stacks)
		for range stacks {
			_, _ = newSheet.Apply(ae.Source, patched)
		}
	}
}
