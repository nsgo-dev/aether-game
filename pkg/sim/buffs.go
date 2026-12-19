package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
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
	{effectName: "flask-arcane-buff", kind: protocol.BuffFlaskArcane, cancelable: true, zhLabel: "星穹奥能合剂"},
	{effectName: "whetstone-star-buff", kind: protocol.BuffWhetstoneStar, cancelable: true, zhLabel: "星铁磨刀石"},
	{effectName: "rocket-boots-buff", kind: protocol.BuffRocketBoots, cancelable: true, zhLabel: "疾风喷射推进器"},
	{effectName: "cooked-skewers-buff", kind: protocol.BuffCookedSkewers, cancelable: true, zhLabel: "星焰风味烤串"},
	{effectName: "festival-blessing", kind: protocol.BuffFestivalBlessing, cancelable: true, zhLabel: "节日星辉赐福"},
	{effectName: "homestead-rested", kind: protocol.BuffHomesteadRested, cancelable: true, zhLabel: "庄园休憩赐福"},
	{effectName: "abyssal-curse", kind: protocol.BuffAbyssalCurse, debuff: true, cancelable: false, zhLabel: "深渊诅咒"},
	{effectName: "solar-burn", kind: protocol.BuffSolarBurn, debuff: true, cancelable: false, zhLabel: "烈焰灼烧"},
	{effectName: "boss-exposed", kind: protocol.BuffBossExposed, debuff: true, cancelable: false, zhLabel: "破防易伤"},
	{effectName: "sunder-armor", kind: protocol.BuffSunderArmor, debuff: true, cancelable: false, zhLabel: "破甲裂防"},
	{effectName: "frostbite", kind: protocol.BuffFrostbite, debuff: true, cancelable: false, zhLabel: "冻伤迟缓"},
	{effectName: "taunt-fixate", kind: protocol.BuffTauntFixate, debuff: true, cancelable: false, zhLabel: "强制嘲讽"},
	{effectName: "weakened", kind: protocol.BuffWeakened, debuff: true, cancelable: false, zhLabel: "虚弱"},
	{effectName: "cc-stun", kind: protocol.BuffStunned, debuff: true, cancelable: false, zhLabel: "昏迷"},
	{effectName: "cc-root", kind: protocol.BuffRooted, debuff: true, cancelable: false, zhLabel: "定身"},
	{effectName: "cc-silence", kind: protocol.BuffSilenced, debuff: true, cancelable: false, zhLabel: "沉默"},
}

// applyStackingEffect applies eff from source onto sheet under the effect's stats.yaml stacking rule: up to Stacking.Limit stacks (grouped by target or by source), and a reapply at the limit with onReapply: refresh refreshes the duration instead of adding a stack. It reports whether the effect is now active from this application.
func applyStackingEffect(sheet *stats.Sheet, source string, eff stats.Effect) bool {
	if sheet == nil {
		return false
	}
	if st := eff.Stacking; st != nil && eff.EffectiveKind() == stats.EffectTimed && st.EffectiveOnReapply() == stats.ReapplyRefresh {
		bySource := st.EffectiveBy() == stats.StackBySource
		for _, ae := range sheet.ActiveEffects() {
			if ae.Name != eff.Name || (bySource && ae.Source != source) || ae.Stacks < st.Limit {
				continue
			}
			// stats.Sheet.Apply refuses a reapply once the stack limit is reached (RefuseStackLimit, nsgo-dev/nsgo-game pkg/stats/effect.go:544) instead of refreshing the duration as onReapply: refresh asks; rebuild the instance at the limit with a full duration. https://github.com/nsgo-dev/nsgo-game/issues/3935
			src := ae.Source
			if bySource {
				src = source
			}
			sheet.RemoveEffect(ae.Handle)
			ok := false
			for range ae.Stacks {
				h, err := sheet.Apply(src, eff)
				ok = ok || (err == nil && h != 0)
			}
			return ok
		}
	}
	h, err := sheet.Apply(source, eff)
	return err == nil && h != 0
}

// drState is one victim's PvP diminishing returns for one crowd control kind.
type drState struct {
	count       int    // applications in the current DR window
	lastTick    uint64 // tick of the last application
	immuneUntil uint64 // the victim ignores this kind until this tick
}

// diminish returns the duration factor of the next crowd control of kind on victim under the PvP diminishing returns (100%, 50%, 25%, then immunity), or immune.
func (w *World) diminish(victim *playerState, kind string) (factor float64, immune bool) {
	dr := w.rules.CrowdControl.DiminishingReturns
	if victim.cr.dr == nil {
		victim.cr.dr = make(map[string]*drState, 4)
	}
	st := victim.cr.dr[kind]
	if st == nil {
		st = &drState{}
		victim.cr.dr[kind] = st
	}
	if w.tick < st.immuneUntil {
		return 0, true
	}
	if st.count > 0 && w.tick-st.lastTick > uint64(w.secToTicks(dr.ResetSec)) {
		st.count = 0
	}
	factor = dr.Factors[min(st.count, len(dr.Factors)-1)]
	st.count++
	st.lastTick = w.tick
	if st.count >= len(dr.Factors) {
		st.count = 0
		st.immuneUntil = w.tick + uint64(w.secToTicks(dr.ImmunitySec))
	}
	return factor, false
}

// applyCrowdControl applies a crowd control effect: bosses ignore every kind outside the documented exception list, PvP victims (victim != nil) get diminishing returns, and everyone else takes the full duration. It reports whether the effect landed.
func (w *World) applyCrowdControl(source string, kind data.CCKindDef, eff stats.Effect, sheet *stats.Sheet, victim *playerState, isBoss bool) bool {
	// The label tells the combat log whose ID TargetID is: CCImmuneLabelPlayer for a player peer, CCImmuneLabelBoss for the boss entity.
	immune := func(targetID uint32, x, z float32, label string) bool {
		w.emitEvent(protocol.CombatEvent{Kind: protocol.EventDodge, TargetID: targetID, ToX: x, ToZ: z, Label: label})
		return false
	}
	if isBoss && !w.rules.BossCCAllowed(kind.ID) {
		return immune(BossEntityID, w.boss.x, w.boss.z, protocol.CCImmuneLabelBoss)
	}
	factor := 1.0
	if victim != nil {
		f, imm := w.diminish(victim, kind.ID)
		if imm {
			return immune(uint32(victim.peerID), victim.x, victim.z, protocol.CCImmuneLabelPlayer)
		}
		factor = f
	}
	e := eff.Clone()
	if e.Steps > 0 {
		e.Steps = max(1, int(math.Round(float64(e.Steps)*factor)))
	}
	ok := applyStackingEffect(sheet, source, e)
	if ok && victim != nil {
		victim.buffsDirty = true
		if kind.BlocksCast {
			victim.caster.Cancel()
		}
	}
	return ok
}

// ccTagActive reports whether sheet carries the status tag of crowd control kind id.
func (w *World) ccTagActive(sheet *stats.Sheet, id string) bool {
	k, ok := w.rules.CCKind(id)
	return ok && sheet != nil && sheet.HasTag(k.Tag)
}

// ccBlocksMove reports whether a crowd control effect (stun, root) pins p in place.
func (w *World) ccBlocksMove(p *playerState) bool {
	for _, k := range w.rules.CrowdControl.Kinds {
		if k.BlocksMove && p.sheet.HasTag(k.Tag) {
			return true
		}
	}
	return false
}

// enemyCC applies crowd control to one enemy AI step: a stunned enemy loses its turn (stop), a rooted one acts but restore puts it back where it stood.
func (w *World) enemyCC(sheet *stats.Sheet, x, z *float32) (stop bool, restore func()) {
	if sheet == nil {
		return false, nil
	}
	if w.ccTagActive(sheet, "stun") {
		return true, nil
	}
	if w.ccTagActive(sheet, "root") {
		ox, oz := *x, *z
		return false, func() { *x, *z = ox, oz }
	}
	return false, nil
}

// enemyCastBlocked reports whether a cast-blocking crowd control effect (silence, stun: combat_rules.yaml blocksCast) is on an enemy's sheet, so its AI may neither start nor finish a special cast.
func (w *World) enemyCastBlocked(sheet *stats.Sheet) bool {
	if sheet == nil {
		return false
	}
	for _, k := range w.rules.CrowdControl.Kinds {
		if k.BlocksCast && sheet.HasTag(k.Tag) {
			return true
		}
	}
	return false
}

// ccCastBlock returns the cast failure reason a crowd control effect imposes on p (stunned before silenced), or 0 when p may cast.
func (w *World) ccCastBlock(p *playerState) uint8 {
	if w.ccTagActive(p.sheet, "stun") {
		return protocol.CastFailStunned
	}
	for _, k := range w.rules.CrowdControl.Kinds {
		if k.BlocksCast && p.sheet.HasTag(k.Tag) {
			return protocol.CastFailSilenced
		}
	}
	return 0
}

var (
	buffSpecNameMap map[string]buffEffectSpec
	buffSpecKindMap [256]buffEffectSpec
	buffSpecKindOK  [256]bool
)

func init() {
	buffSpecNameMap = make(map[string]buffEffectSpec, len(buffEffectSpecs))
	for _, s := range buffEffectSpecs {
		buffSpecNameMap[s.effectName] = s
		buffSpecKindMap[s.kind] = s
		buffSpecKindOK[s.kind] = true
	}
}

func buffSpecByEffectName(name string) (buffEffectSpec, bool) {
	s, ok := buffSpecNameMap[name]
	return s, ok
}

func buffSpecByKind(kind uint8) (buffEffectSpec, bool) {
	if !buffSpecKindOK[kind] {
		return buffEffectSpec{}, false
	}
	return buffSpecKindMap[kind], true
}

// collectSheetBuffs converts active stats.Sheet effects into sorted, wire-ready BuffViews
// without intermediate map allocations.
func (w *World) collectSheetBuffs(sheet *stats.Sheet, maxCount int) []protocol.BuffView {
	if sheet == nil || maxCount <= 0 {
		return nil
	}
	active := sheet.ActiveEffects()
	if len(active) == 0 {
		return nil
	}
	rate := max(1, w.tickRate)
	var buf [protocol.MaxPlayerBuffs]protocol.BuffView
	n := 0
	for _, ae := range active {
		if ae.Suppressed {
			continue
		}
		spec, ok := buffSpecNameMap[ae.Name]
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
		merged := false
		for i := range n {
			if buf[i].Kind == spec.kind {
				sumStacks := int(buf[i].Stacks) + int(stacks)
				if sumStacks > 99 {
					sumStacks = 99
				}
				buf[i].Stacks = uint8(sumStacks)
				if remSec > buf[i].RemainingSec {
					buf[i].RemainingSec = remSec
				}
				merged = true
				break
			}
		}
		if !merged && n < len(buf) {
			buf[n] = protocol.BuffView{
				Kind:         spec.kind,
				Stacks:       stacks,
				Flags:        flags,
				RemainingSec: remSec,
			}
			n++
		}
	}
	if n == 0 {
		return nil
	}
	// Insertion sort: deterministic order (timed buffs first, then debuffs, sorted by Kind).
	for i := 1; i < n; i++ {
		cur := buf[i]
		curDebuff := cur.Flags&protocol.BuffFlagDebuff != 0
		j := i - 1
		for j >= 0 {
			jDebuff := buf[j].Flags&protocol.BuffFlagDebuff != 0
			if jDebuff == curDebuff {
				if buf[j].Kind <= cur.Kind {
					break
				}
			} else if !jDebuff && curDebuff {
				break
			}
			buf[j+1] = buf[j]
			j--
		}
		buf[j+1] = cur
	}
	if n > maxCount {
		n = maxCount
	}
	out := make([]protocol.BuffView, n, min(protocol.MaxPlayerBuffs, n+4))
	copy(out, buf[:n])
	return out
}

func (w *World) collectPlayerBuffs(p *playerState) []protocol.BuffView {
	if p == nil {
		return nil
	}
	rate := uint64(max(1, w.tickRate))
	// Out-of-combat Hub buff cache (1Hz refresh): avoids stats.Sheet.ActiveEffects()
	// heap allocations on 29/30 ticks while remaining 100% immediate on any buff/mount/profile change.
	if w.zone == protocol.ZoneHub && p.combatTicks == 0 && !p.buffsDirty && p.cachedBuffsValid && p.mountedID == p.cachedBuffMount && w.tick-p.buffsCacheTick < rate {
		return p.cachedBuffs
	}
	out := w.collectSheetBuffs(p.sheet, protocol.MaxPlayerBuffs)
	if p.mountedID > 0 {
		if len(out) < protocol.MaxPlayerBuffs {
			out = append(out, protocol.BuffView{})
		}
		copy(out[1:], out[:len(out)-1])
		out[0] = protocol.BuffView{
			Kind:         protocol.BuffMounted,
			Stacks:       p.mountedID,
			Flags:        0,
			RemainingSec: 0,
		}
	}
	if p.cr.immuneTicks > 0 && len(out) < protocol.MaxPlayerBuffs {
		rate := max(1, w.tickRate)
		out = append([]protocol.BuffView{{
			Kind:         protocol.BuffRespawnShield,
			Stacks:       1,
			RemainingSec: uint16((p.cr.immuneTicks + rate - 1) / rate),
		}}, out...)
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
		if p.profile.Pets.Initialized && p.profile.Pets.ActiveBattlePet >= 1 && int(p.profile.Pets.ActiveBattlePet) <= len(progression.BattlePetCatalog) {
			addPassive(protocol.BuffBattlePetAura, p.profile.Pets.ActiveBattlePet)
		}
	}
	p.cachedBuffs = out
	p.cachedBuffsValid = true
	p.cachedBuffMount = p.mountedID
	p.buffsCacheTick = w.tick
	p.buffsDirty = false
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
	fresh := !effectActive(p.sheet, effectName)
	ok = applyStackingEffect(p.sheet, source, eff)
	if ok {
		p.buffsDirty = true
		if fresh {
			w.noteEffectStarted(source, p.sheet, eff)
		}
	}
	return ok
}

// effectActive reports whether sheet carries an instance of effect name.
func effectActive(sheet *stats.Sheet, name string) bool {
	for _, ae := range sheet.ActiveEffects() {
		if ae.Name == name {
			return true
		}
	}
	return false
}

// entityOfSheet returns the combat entity a stat sheet belongs to: a player (peer ID, player true), or an enemy entity (the boss, an encounter add or a wild mob). Peer IDs and enemy entity IDs overlap, so callers must keep the two apart.
func (w *World) entityOfSheet(sheet *stats.Sheet) (id uint32, x, z float32, player, ok bool) {
	if sheet == nil {
		return 0, 0, 0, false, false
	}
	if w.zone == protocol.ZoneDungeon && sheet == w.boss.sheet {
		return BossEntityID, w.boss.x, w.boss.z, false, true
	}
	for _, p := range w.sortedPlayers {
		if p.sheet == sheet {
			return uint32(p.peerID), p.x, p.z, true, true
		}
	}
	for _, a := range w.adds {
		if a.sheet == sheet {
			return a.entityID, a.x, a.z, false, true
		}
	}
	for _, m := range w.wildMobs {
		if m.sheet == sheet {
			return m.entityID, m.x, m.z, false, true
		}
	}
	return 0, 0, 0, false, false
}

// noteEffectStarted puts a newly started buff on a player (EventBuffApplied) or debuff on an enemy (EventDebuffApplied) into the combat event stream for the combat log; refreshes are not logged.
func (w *World) noteEffectStarted(source string, sheet *stats.Sheet, eff stats.Effect) {
	if eff.Steps <= 0 {
		return // instant effects (direct damage and heals) are logged by their hit and heal events
	}
	id, x, z, player, ok := w.entityOfSheet(sheet)
	if !ok {
		return
	}
	kind := protocol.EventDebuffApplied
	if player {
		kind = protocol.EventBuffApplied
	}
	var src uint32
	for _, p := range w.sortedPlayers {
		if p.caster != nil && p.caster.Source == source {
			src = uint32(p.peerID)
			break
		}
	}
	rate := max(1, w.tickRate)
	w.emitEvent(protocol.CombatEvent{Kind: kind, SourcePeer: src, TargetID: id, ToX: x, ToZ: z, Value: int32((eff.Steps + rate - 1) / rate), Label: eff.Name})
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
		p.buffsDirty = true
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
