package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
	"github.com/nsgo-dev/nsgo/core"
)

type floatingCombatText struct {
	x, y, z   float32
	text      string
	color     core.Color
	size      core.Points
	startedAt time.Time
	duration  time.Duration
}

type worldPlate struct {
	x, y, z  float32
	title    string
	badge    string
	hpText   string
	color    core.Color
	hpFrac   float32 // < 0 means no HP bar
	targeted bool
	isBoss   bool
	passive  bool // nearby patrol with no active combat or target
}

// Keep the selected target anchored. Nearby labels may rise by two lines
// before yielding, so a crowd cannot cover the selected health bar.
type plateLayout struct {
	positions [48][2]float32
	n         int
}

func (l *plateLayout) place(x, y float32, movable bool) (float32, bool) {
	for i := 0; i < 3 && y >= 44; i++ {
		free := true
		for _, pos := range l.positions[:l.n] {
			dx, dy := x-pos[0], y-pos[1]
			if dx > -132 && dx < 132 && dy > -38 && dy < 38 {
				free = false
				break
			}
		}
		if free {
			if l.n < len(l.positions) {
				l.positions[l.n] = [2]float32{x, y}
				l.n++
			}
			return y, true
		}
		if !movable {
			break
		}
		y -= 38
	}
	return 0, false
}

// Reserve a line per simultaneous hit on a mob. Limit the displacement
// so the feedback stays near the affected character at high attack rates.
const maxCombatTexts = 24

type hitLayout struct {
	marks [maxCombatTexts]struct{ x, y, size float32 }
	n     int
}

func (l *hitLayout) place(x, y, size float32) float32 {
	for range 4 {
		next := y
		for _, p := range l.marks[:l.n] {
			gap := (size+p.size)*.5 + 3
			if dx := p.x - x; dx > -gap*2 && dx < gap*2 && y > p.y-gap && y < p.y+gap {
				next = min(next, p.y-gap)
			}
		}
		if next == y || next < size {
			break
		}
		y = next
	}
	if l.n < len(l.marks) {
		p := &l.marks[l.n]
		p.x, p.y, p.size = x, y, size
		l.n++
	}
	return y
}

type floatingFrame struct {
	items    []floatingCombatText
	plates   []worldPlate
	viewProj math3d.Mat4
	hasVP    bool
	now      time.Time
}

var hubPortalMarkers = [3]struct {
	x, z  float32
	title string
	col   core.Color
}{
	{sim.HubPortalX, sim.HubPortalZ, "潮汐神殿 [副本]", core.RGB(0x38bdf8)},
	{sim.FrostPortalX, sim.FrostPortalZ, "寒霜圣殿 [副本]", core.RGB(0x67e8f9)},
	{sim.AstralPortalX, sim.AstralPortalZ, "星陨圣殿 [副本]", core.RGB(0xfcd34d)},
}

type mobTitleKey struct {
	level uint8
	name  string
}

var (
	mobLevelTitleCache = make(map[mobTitleKey]string, 64)
	fullHPRatioCache   = make(map[int32]string, 64)
	fullHPFastTable    [2048]string
	hubPortalYCache    [3]float32
	hubPortalYReady    bool
	petPrefixCache     = make(map[string]string, 32)
	beastPrefixCache   = make(map[string]string, 16)
	wildMobLevelTitles = func() []string {
		out := make([]string, len(world.MonsterCamps))
		for i, c := range world.MonsterCamps {
			out[i] = fmt.Sprintf("Lv.%d %s", c.Level, zhName(c.Name))
		}
		return out
	}()
	npcPatrolTitles = func() []string {
		out := make([]string, len(world.TownNPCs))
		for i, npc := range world.TownNPCs {
			out[i] = npc.Name + " · 巡逻"
		}
		return out
	}()
	worldEventTitles = func() []string {
		out := make([]string, len(progression.WorldEventCatalog))
		for i, we := range progression.WorldEventCatalog {
			out[i] = "[世界事件] " + we.Name
		}
		return out
	}()
	titleBracketCache = func() []string {
		out := make([]string, len(progression.TitleCatalog)+1)
		for _, td := range progression.TitleCatalog {
			if int(td.ID) < len(out) {
				out[td.ID] = "「" + td.Name + "」"
			}
		}
		return out
	}()
)

func fmtPrefixedCache(cache map[string]string, prefix, name string) string {
	if s, ok := cache[name]; ok {
		return s
	}
	s := prefix + name
	if len(cache) < 64 {
		cache[name] = s
	}
	return s
}

func fmtIntRatio(cur, maxVal int32) string {
	if cur == maxVal {
		if cur >= 0 && int(cur) < len(fullHPFastTable) {
			if s := fullHPFastTable[cur]; s != "" {
				return s
			}
			var b [28]byte
			buf := strconv.AppendInt(b[:0], int64(cur), 10)
			buf = append(buf, '/')
			buf = strconv.AppendInt(buf, int64(maxVal), 10)
			s := string(buf)
			fullHPFastTable[cur] = s
			return s
		}
		if s, ok := fullHPRatioCache[cur]; ok {
			return s
		}
		var b [28]byte
		buf := strconv.AppendInt(b[:0], int64(cur), 10)
		buf = append(buf, '/')
		buf = strconv.AppendInt(buf, int64(maxVal), 10)
		s := string(buf)
		if len(fullHPRatioCache) < 128 {
			fullHPRatioCache[cur] = s
		}
		return s
	}
	var b [28]byte
	s := strconv.AppendInt(b[:0], int64(cur), 10)
	s = append(s, '/')
	s = strconv.AppendInt(s, int64(maxVal), 10)
	return string(s)
}

func fmtMobLevelTitle(level uint8, name string) string {
	k := mobTitleKey{level: level, name: name}
	if s, ok := mobLevelTitleCache[k]; ok {
		return s
	}
	var b [64]byte
	buf := append(b[:0], "Lv."...)
	buf = strconv.AppendUint(buf, uint64(level), 10)
	buf = append(buf, ' ')
	buf = append(buf, name...)
	s := string(buf)
	if len(mobLevelTitleCache) < 128 {
		mobLevelTitleCache[k] = s
	}
	return s
}

func fmtCastPctSuffix(title string, pct int) string {
	var b [80]byte
	s := append(b[:0], title...)
	s = append(s, " [蓄力 "...)
	s = strconv.AppendInt(s, int64(pct), 10)
	s = append(s, "%]"...)
	return string(s)
}

var (
	lastWEStatusKey uint64
	lastWEStatusVal string
)

func fmtWorldEventStatus(prog, goal, sec uint16) string {
	key := uint64(prog)<<32 | uint64(goal)<<16 | uint64(sec) | (1 << 63)
	if key == lastWEStatusKey {
		return lastWEStatusVal
	}
	var b [48]byte
	s := append(b[:0], "进度 "...)
	s = strconv.AppendUint(s, uint64(prog), 10)
	s = append(s, '/')
	s = strconv.AppendUint(s, uint64(goal), 10)
	s = append(s, " · "...)
	s = strconv.AppendUint(s, uint64(sec), 10)
	s = append(s, 's')
	out := string(s)
	lastWEStatusKey = key
	lastWEStatusVal = out
	return out
}

func fmtSummonTitle(name string, sec uint8) string {
	var b [64]byte
	s := append(b[:0], "[召唤] "...)
	s = append(s, name...)
	s = append(s, ' ')
	s = strconv.AppendUint(s, uint64(sec), 10)
	s = append(s, 's')
	return string(s)
}

func fmtRemainSec(sec uint8) string {
	var b [24]byte
	s := append(b[:0], "剩余 "...)
	s = strconv.AppendUint(s, uint64(sec), 10)
	s = append(s, 's')
	return string(s)
}

func npcRolePlateColor(role world.NPCRole) core.Color {
	switch role {
	case world.NPCRoleForge:
		return core.RGB(0xfbbf24)
	case world.NPCRoleQuest:
		return core.RGB(0xfde047)
	case world.NPCRoleMerchant:
		return core.RGB(0x34d399)
	case world.NPCRoleDungeon:
		return core.RGB(0xc084fc)
	case world.NPCRoleTrainer:
		return core.RGB(0x60a5fa)
	case world.NPCRoleGuard:
		return core.RGB(0x38bdf8)
	default:
		return core.RGB(0xfbbf24)
	}
}

func buildWorldPlates(snap protocol.Snapshot, localPeer netplay.PeerID, terrain *world3d.Heightmap) []worldPlate {
	return buildWorldPlatesInto(make([]worldPlate, 0, 20), snap, localPeer, terrain)
}

func buildWorldPlatesInto(dst []worldPlate, snap protocol.Snapshot, localPeer netplay.PeerID, terrain *world3d.Heightmap) []worldPlate {
	plates := dst[:0]
	var px, pz float32
	var localTarget uint32 = sim.BossEntityID
	for _, p := range snap.Players {
		if p.PeerID == localPeer {
			px, pz = p.X, p.Z
			if p.TargetID != 0 {
				localTarget = p.TargetID
			}
		}
	}

	if snap.Zone == protocol.ZoneHub {
		// Sanctuary Town NPC overhead nameplates & live patrol/talking badges.
		for i, npc := range world.TownNPCs {
			nx, nz := npc.X, npc.Z
			var ny float32
			hasY := false
			npcState := protocol.NPCStateIdle
			for _, ln := range snap.NPCs {
				if int(ln.NPCIdx) == i {
					nx, ny, nz, npcState = ln.X, ln.Y, ln.Z, ln.State
					hasY = true
					break
				}
			}
			dx, dz := nx-px, nz-pz
			if dx*dx+dz*dz > 36*36 {
				continue
			}
			if !hasY {
				ny = world.GroundHeight(terrain, nx, nz)
			}
			title := npc.Name
			if npcState == protocol.NPCStatePatrol && i < len(npcPatrolTitles) {
				title = npcPatrolTitles[i]
			}
			plates = append(plates, worldPlate{
				x: nx, y: ny + 2.45, z: nz,
				title:  title,
				badge:  npc.Badge,
				color:  npcRolePlateColor(npc.Role),
				hpFrac: -1,
			})
		}
		// Dungeon Portal floating markers above the 3 Gothic archways.
		if !hubPortalYReady && terrain != nil {
			for i, pt := range hubPortalMarkers {
				hubPortalYCache[i] = world.GroundHeight(terrain, pt.x, pt.z)
			}
			hubPortalYReady = true
		}
		for i, pt := range hubPortalMarkers {
			dx, dz := pt.x-px, pt.z-pz
			if dx*dx+dz*dz > 40*40 {
				continue
			}
			py := hubPortalYCache[i]
			if terrain == nil {
				py = 0
			}
			plates = append(plates, worldPlate{
				x: pt.x, y: py + 5.7, z: pt.z,
				title:  pt.title,
				color:  pt.col,
				hpFrac: -1,
			})
		}
		for _, g := range world.DistrictPortals {
			dx, dz := g.X-px, g.Z-pz
			if dx*dx+dz*dz > 25*25 {
				continue
			}
			plates = append(plates, worldPlate{
				x: g.X, y: world.GroundHeight(terrain, g.X, g.Z) + 4.65, z: g.Z,
				title:  world.FastTravelSpots[g.Destination].Name,
				color:  core.RGB(districtGateColor(world.FastTravelSpots[g.District].ID)),
				hpFrac: -1,
			})
		}
		// Active Overworld World Event overhead beacon nameplate & progress bar.
		if snap.WorldEvent != nil && snap.WorldEvent.Active {
			we := snap.WorldEvent
			wdx, wdz := we.X-px, we.Z-pz
			if wdx*wdx+wdz*wdz <= 68*68 {
				weIdx := min(int(we.EventIdx), len(progression.WorldEventCatalog)-1)
				weDef := progression.WorldEventCatalog[weIdx]
				wy := world.GroundHeight(terrain, we.X, we.Z)
				frac := float32(0)
				if we.Goal > 0 {
					frac = min(float32(1), float32(we.Progress)/float32(we.Goal))
				}
				statusText := "已完成 · 可领宝箱"
				if !we.Completed {
					statusText = fmtWorldEventStatus(we.Progress, we.Goal, we.TimeLeftSec)
				}
				plates = append(plates, worldPlate{
					x: we.X, y: wy + 4.3, z: we.Z,
					title:  worldEventTitles[weIdx],
					hpText: statusText,
					color:  core.RGB(weDef.ColorRGB),
					hpFrac: frac,
				})
			}
		}
	}

	// Party member overhead nameplates & HP bars (plus local hero equipped prestige Title badge).
	for _, p := range snap.Players {
		if p.PeerID == localPeer {
			if td, ok := progression.TitleByID(p.TitleID); ok {
				tLabel := "「" + td.Name + "」"
				if int(p.TitleID) < len(titleBracketCache) && titleBracketCache[p.TitleID] != "" {
					tLabel = titleBracketCache[p.TitleID]
				}
				plates = append(plates, worldPlate{
					x: p.X, y: p.Y + 2.38, z: p.Z,
					title:  tLabel,
					color:  core.RGB(td.ColorRGB),
					hpFrac: -1,
				})
			}
			continue
		}
		frac := float32(0)
		if p.MaxHP > 0 {
			frac = float32(p.HP) / float32(p.MaxHP)
		}
		nameLabel := zhName(p.Name)
		if td, ok := progression.TitleByID(p.TitleID); ok {
			nameLabel = "「" + td.Name + "」 " + nameLabel
		}
		plates = append(plates, worldPlate{
			x: p.X, y: p.Y + 2.35, z: p.Z,
			title:  nameLabel,
			color:  core.RGB(0x4ade80),
			hpFrac: frac,
		})
	}

	// Dungeon Boss overhead nameplate & HP bar.
	if snap.Zone == protocol.ZoneDungeon && snap.Boss.MaxHP > 0 && snap.Boss.HP > 0 {
		frac := float32(snap.Boss.HP) / float32(snap.Boss.MaxHP)
		badge := ""
		if snap.Boss.Element != protocol.ElementNone {
			badge = zhElementBadge(snap.Boss.Element)
		}
		bossTitle := "BOSS · 副本首领"
		switch snap.EncounterIndex {
		case 0:
			bossTitle = "BOSS · 潮汐女妖 · 艾瑟琳"
		case 1:
			bossTitle = "BOSS · 极寒主宰"
		case 2:
			bossTitle = "BOSS · 星穹裁决者"
		}
		plates = append(plates, worldPlate{
			x: snap.Boss.X, y: snap.Boss.Y + 6.35, z: snap.Boss.Z,
			title:    bossTitle,
			badge:    badge,
			hpText:   fmtIntRatio(snap.Boss.HP, snap.Boss.MaxHP),
			color:    core.RGB(0xef4444),
			hpFrac:   frac,
			targeted: localTarget == sim.BossEntityID,
			isBoss:   true,
		})
	}

	// Wild monsters & dungeon adds overhead nameplates + HP bars + Elemental aura tag.
	for _, add := range snap.Adds {
		passive := snap.Zone == protocol.ZoneHub && add.AIState == protocol.MobAIPatrol && add.Kind != 4 && add.HP == add.MaxHP && add.EntityID != localTarget
		if snap.Zone == protocol.ZoneHub {
			dx, dz := add.X-px, add.Z-pz
			// The radar already locates distant patrols. Keep targets, wounded enemies
			// and threats in view even beyond the short exploration label range.
			if dist2 := dx*dx + dz*dz; dist2 > 68*68 || (passive && (dist2 > 12*12 || px*px+pz*pz < world.TownSafeRadius*world.TownSafeRadius)) {
				continue
			}
		}
		frac := float32(0)
		if add.MaxHP > 0 {
			frac = float32(add.HP) / float32(add.MaxHP)
		}
		badge := ""
		if add.Element != protocol.ElementNone {
			badge = zhElementBadge(add.Element)
		}
		yOff := float32(2.35)
		if add.Kind == 1 {
			yOff = 2.05
		} else if add.Kind == 4 {
			yOff = 3.55
		}
		var title string
		if snap.Zone == protocol.ZoneHub && add.EntityID >= 100 {
			if idx := int(add.EntityID - 100); idx < len(wildMobLevelTitles) &&
				world.MonsterCamps[idx].Level == add.Level &&
				world.MonsterCamps[idx].Name == add.Name {
				title = wildMobLevelTitles[idx]
			}
		}
		if title == "" {
			title = zhName(add.Name)
			if add.Level > 0 {
				title = fmtMobLevelTitle(add.Level, title)
			}
		}
		plateColor := core.RGB(0xef4444)
		switch add.AIState {
		case protocol.MobAIAlert:
			title += " [警戒]"
			plateColor = core.RGB(0xf59e0b)
		case protocol.MobAICast:
			title = fmtCastPctSuffix(title, int(add.CastProgress*100))
			plateColor = core.RGB(0xfbbf24)
		case protocol.MobAIEnrage:
			title += " [狂暴]"
			plateColor = core.RGB(0xdc2626)
		case protocol.MobAIEvade:
			title += " [脱战回营]"
			plateColor = core.RGB(0x94a3b8)
		}
		plates = append(plates, worldPlate{
			x: add.X, y: add.Y + yOff, z: add.Z,
			title:    title,
			badge:    badge,
			hpText:   fmtIntRatio(add.HP, add.MaxHP),
			color:    plateColor,
			hpFrac:   frac,
			targeted: add.EntityID == localTarget,
			isBoss:   add.Kind == 4, passive: passive,
		})
	}

	// Allied Battle Pets, Hunter Combat Beasts & Timed Combat Summons overhead nameplates.
	for _, pe := range snap.Pets {
		if snap.Zone == protocol.ZoneHub {
			dx, dz := pe.X-px, pe.Z-pz
			if dx*dx+dz*dz > 58*58 {
				continue
			}
		}
		switch pe.Kind {
		case protocol.PetKindBattlePet:
			yOff := float32(1.25)
			if pe.ModelID == 2 || pe.ModelID == 5 || pe.ModelID == 6 {
				yOff = 1.65
			}
			plates = append(plates, worldPlate{
				x: pe.X, y: pe.Y + yOff, z: pe.Z,
				title:  fmtPrefixedCache(petPrefixCache, "[宠物] ", pe.Name),
				color:  core.RGB(0xc084fc),
				hpFrac: -1,
			})
		case protocol.PetKindHunterBeast:
			frac := float32(1)
			if pe.MaxHP > 0 {
				frac = float32(pe.HP) / float32(pe.MaxHP)
			}
			yOff := float32(1.75)
			if pe.ModelID == 3 {
				yOff = 2.15
			}
			plates = append(plates, worldPlate{
				x: pe.X, y: pe.Y + yOff, z: pe.Z,
				title:  fmtPrefixedCache(beastPrefixCache, "[战兽] ", pe.Name),
				hpText: fmtIntRatio(pe.HP, pe.MaxHP),
				color:  core.RGB(0x22c55e),
				hpFrac: frac,
			})
		case protocol.PetKindSummon:
			frac := min(float32(1), float32(pe.TimeLeftSec)/25.0)
			plates = append(plates, worldPlate{
				x: pe.X, y: pe.Y + 2.25, z: pe.Z,
				title:  fmtSummonTitle(pe.Name, pe.TimeLeftSec),
				hpText: fmtRemainSec(pe.TimeLeftSec),
				color:  core.RGB(0x38bdf8),
				hpFrac: frac,
			})
		}
	}
	return plates
}

func (a *clientApp) spawnFloatingText(ev protocol.CombatEvent, now time.Time) {
	groundY := float32(0)
	if a.hasSnap && a.lastSnap.Zone == protocol.ZoneHub && a.terrain != nil {
		groundY = world.GroundHeight(a.terrain, ev.ToX, ev.ToZ)
	}
	y := groundY + 2.2
	jx := float32(int(ev.ID%5)-2) * 0.28

	switch ev.Kind {
	case protocol.EventCastHit:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx, y: y, z: ev.ToZ,
			text:      fmt.Sprintf("%d", ev.Value),
			color:     core.RGB(0xf8fafc),
			size:      14,
			startedAt: now,
			duration:  850 * time.Millisecond,
		})
	case protocol.EventCritHit:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx, y: y + 0.35, z: ev.ToZ,
			text:      fmt.Sprintf("暴击 %d!", ev.Value),
			color:     core.RGB(0xfde047),
			size:      18,
			startedAt: now,
			duration:  1050 * time.Millisecond,
		})
	case protocol.EventReaction:
		label := zhReactionName(ev.Label)
		txt := label
		if ev.Value > 0 {
			txt = fmt.Sprintf("%s %d!", label, ev.Value)
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX - jx, y: y + 0.7, z: ev.ToZ,
			text:      txt,
			color:     reactionColor(ev.Label),
			size:      19,
			startedAt: now,
			duration:  1150 * time.Millisecond,
		})
	case protocol.EventHeal:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx, y: y, z: ev.ToZ,
			text:      fmt.Sprintf("+%d", ev.Value),
			color:     core.RGB(0x4ade80),
			size:      15,
			startedAt: now,
			duration:  900 * time.Millisecond,
		})
	case protocol.EventCritHeal:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx, y: y + 0.35, z: ev.ToZ,
			text:      fmt.Sprintf("暴击 +%d!", ev.Value),
			color:     core.RGB(0x86efac),
			size:      19,
			startedAt: now,
			duration:  1100 * time.Millisecond,
		})
	case protocol.EventHoTTick:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx*0.7, y: y + 0.15, z: ev.ToZ,
			text:      fmt.Sprintf("+%d", ev.Value),
			color:     core.RGB(0x34d399),
			size:      12.5,
			startedAt: now,
			duration:  750 * time.Millisecond,
		})
	case protocol.EventDoTTick:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX - jx*0.7, y: y + 0.15, z: ev.ToZ,
			text:      fmt.Sprintf("%d", ev.Value),
			color:     core.RGB(0xfb923c),
			size:      12.5,
			startedAt: now,
			duration:  750 * time.Millisecond,
		})
	case protocol.EventPlayerHit:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX - jx, y: y + 0.25, z: ev.ToZ,
			text:      fmt.Sprintf("-%d", ev.Value),
			color:     core.RGB(0xf87171),
			size:      15,
			startedAt: now,
			duration:  850 * time.Millisecond,
		})
	case protocol.EventAbsorb:
		if ev.Value <= 0 {
			return
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX + jx, y: y + 0.4, z: ev.ToZ,
			text:      fmt.Sprintf("吸收 %d", ev.Value),
			color:     core.RGB(0x7dd3fc),
			size:      14,
			startedAt: now,
			duration:  850 * time.Millisecond,
		})
	case protocol.EventDodge:
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX, y: y + 0.55, z: ev.ToZ,
			text:      "闪避!",
			color:     core.RGB(0x67e8f9),
			size:      16,
			startedAt: now,
			duration:  850 * time.Millisecond,
		})
	case protocol.EventInterrupt:
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX, y: y + 0.9, z: ev.ToZ,
			text:      "打断成功!",
			color:     core.RGB(0x38bdf8),
			size:      17,
			startedAt: now,
			duration:  1100 * time.Millisecond,
		})
	case protocol.EventAchievement:
		lbl := ev.Label
		if lbl == "" {
			lbl = "成就达成!"
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX, y: y + 1.1, z: ev.ToZ,
			text:      lbl,
			color:     core.RGB(0xfde047),
			size:      18,
			startedAt: now,
			duration:  1600 * time.Millisecond,
		})
	case protocol.EventLootDrop:
		txt := ev.Label
		if txt == "" && ev.Value > 0 {
			txt = fmt.Sprintf("+%d XP", ev.Value)
		}
		if txt == "" {
			return
		}
		col := core.RGB(0xd8b4fe)
		sz := core.Points(15)
		if ev.Value >= 100 {
			col = core.RGB(0xfde047)
			sz = 18
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX, y: y + 0.85, z: ev.ToZ,
			text:      txt,
			color:     col,
			size:      sz,
			startedAt: now,
			duration:  1650 * time.Millisecond,
		})
	case protocol.EventSkillBurst:
		txt := zhName(ev.Label)
		if ev.Value > 0 {
			txt = fmt.Sprintf("%s %d!", txt, ev.Value)
		}
		a.floats = append(a.floats, floatingCombatText{
			x: ev.ToX, y: y + 1.05, z: ev.ToZ,
			text:      txt,
			color:     core.RGB(0xfef08a),
			size:      20,
			startedAt: now,
			duration:  1250 * time.Millisecond,
		})
	}
	if len(a.floats) > maxCombatTexts {
		a.floats = a.floats[len(a.floats)-maxCombatTexts:]
	}
}

func (a *clientApp) pruneFloatingTexts(now time.Time) {
	if len(a.floats) == 0 {
		return
	}
	kept := a.floats[:0]
	for _, f := range a.floats {
		if now.Sub(f.startedAt) < f.duration {
			kept = append(kept, f)
		}
	}
	a.floats = kept
}

func zhReactionName(label string) string {
	switch label {
	case sim.ReactionSteamburst:
		return "蒸爆"
	case sim.ReactionFlashfire:
		return "闪燃"
	case sim.ReactionBrittlecharge:
		return "脆雷"
	case sim.ReactionGalespread:
		return "风散"
	default:
		return label
	}
}

func reactionColor(label string) core.Color {
	switch label {
	case sim.ReactionSteamburst:
		return core.RGB(0xfb923c)
	case sim.ReactionFlashfire:
		return core.RGB(0xf472b6)
	case sim.ReactionBrittlecharge:
		return core.RGB(0x67e8f9)
	case sim.ReactionGalespread:
		return core.RGB(0x34d399)
	default:
		return core.RGB(0xfde047)
	}
}

func (a *clientApp) floatingTextLayer() core.Node {
	return core.Canvas{
		TestID:          "floating-combat-text",
		ResolutionScale: 0.75,
		Style: core.Style{
			Position:      core.Absolute,
			Top:           core.Pt(0),
			Right:         core.Pt(0),
			Bottom:        core.Pt(0),
			Left:          core.Pt(0),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			ff := a.floatSig.Get()
			if ff == nil || !ff.hasVP || size.Width <= 0 || size.Height <= 0 {
				return
			}
			w := float32(size.Width)
			h := float32(size.Height)

			// 1. 3D-projected MMO world nameplates (NPC badges, portals, allies, monsters, boss).
			d.SetTextAlign(core.TextAlignCenter).SetTextBaseline(core.BaselineMiddle)
			nameFont := core.Font{Size: 11, Weight: core.FontWeightBold}
			hpFont := core.Font{Size: 9, Weight: core.FontWeightBold}
			badgeFont := core.Font{Size: 12, Weight: core.FontWeightBold}
			if a.setShowPlates == nil || a.setShowPlates.Get() {
				// Allocate space to the target and combatants before ambient labels.
				var layout plateLayout
				for priority := 0; priority < 3; priority++ {
					for _, pl := range ff.plates {
						rank := 1
						if pl.targeted {
							rank = 0
						} else if pl.passive || pl.hpFrac < 0 {
							rank = 2
						}
						if rank != priority {
							continue
						}
						sx, sy, ok := projectToScreen(ff.viewProj, pl.x, pl.y, pl.z, w, h)
						if !ok || sy < 44 || sy > h-84 || (pl.passive && (sy < 120 || sx < 60 || sx > w-60)) {
							continue
						}
						sy, ok = layout.place(sx, sy, rank == 1)
						if !ok {
							continue
						}
						label := pl.title
						if pl.badge != "" && pl.hpFrac >= 0 {
							label = label + " " + pl.badge
						}
						if pl.targeted {
							label = "◆ " + label
						}
						if pl.hpFrac >= 0 {
							if pl.passive {
								d.SetFillColor(aeInk).FillText(label, sx+1, sy+6, nameFont)
								d.SetFillColor(aeIvory).FillText(label, sx, sy+5, nameFont)
								d.SetFillColor(pl.color).FillRect(sx-28, sy+15, 56, 2)
								continue
							}
							barW := float32(94)
							barH := float32(8)
							if pl.isBoss {
								barW = 128
								barH = 10
							}
							padX := float32(8)
							cardW := barW + padX*2
							cardH := float32(31)
							if pl.isBoss {
								cardH = 35
							}
							cx := sx - cardW*0.5
							cy := sy - 10
							if pl.targeted {
								d.SetFillColor(aeBrass).FillRect(cx-1.5, cy-1.5, cardW+3, cardH+3)
							}
							d.SetFillColor(aeHudDark).FillRect(cx, cy, cardW, cardH)
							titleCol := core.RGB(0xf8fafc)
							if pl.targeted {
								titleCol = core.RGB(0xfef08a)
							}
							d.SetFillColor(titleCol).FillText(label, sx, cy+8.5, nameFont)

							bx := sx - barW*0.5
							by := cy + 17
							if pl.isBoss {
								by = cy + 19
							}
							d.SetFillColor(core.RGBA(0x1e293b, 0.96)).FillRect(bx, by, barW, barH)
							fillW := barW * clamp01F(pl.hpFrac)
							if fillW > 0 {
								d.SetFillColor(pl.color).FillRect(bx, by, fillW, barH)
							}
							if pl.hpText != "" {
								midY := by + barH*.5
								d.SetFillColor(aeInk).FillText(pl.hpText, sx+.8, midY+.8, hpFont)
								d.SetFillColor(aeWhite).FillText(pl.hpText, sx, midY, hpFont)
							}
							continue
						}

						// Non-combat world nameplate (NPCs, Dungeon Portals).
						if pl.badge != "" {
							d.SetFillColor(core.RGBA(0x020617, 0.85)).FillText(pl.badge, sx+1, sy-17, badgeFont)
							d.SetFillColor(pl.color).FillText(pl.badge, sx, sy-18, badgeFont)
						}
						d.SetFillColor(core.RGBA(0x020617, 0.85)).FillText(label, sx+1, sy+1, nameFont)
						d.SetFillColor(core.RGB(0xf8fafc)).FillText(label, sx, sy, nameFont)
					}
				}

			}
			// 2. 3D-projected floating combat numbers, crits, and elemental reactions.
			if a.setShowDmg == nil || a.setShowDmg.Get() {
				textScale := a.a11yParams().CombatTextScale
				var hits hitLayout
				for _, item := range ff.items {
					u := float32(ff.now.Sub(item.startedAt).Seconds() / item.duration.Seconds())
					if u < 0 || u > 1 {
						continue
					}
					wy := item.y + u*1.5
					sx, sy, ok := projectToScreen(ff.viewProj, item.x, wy, item.z, w, h)
					if !ok {
						continue
					}
					size := float32(item.size) * float32(textScale)
					sy = hits.place(sx, sy, size)
					fade := clamp01F((1 - u) * 4)
					font := core.Font{Size: core.Points(size), Weight: core.FontWeightBold}
					d.SetFillColor(aeInk.Faded(fade)).FillText(item.text, sx+1.2, sy+1.6, font)
					d.SetFillColor(item.color.Faded(fade)).FillText(item.text, sx, sy, font)
				}
			}
		},
	}
}

func clamp01F(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func projectToScreen(vp math3d.Mat4, x, y, z, w, h float32) (float32, float32, bool) {
	// Column-major Mat4 * vec4(x, y, z, 1)
	cx := vp[0]*x + vp[4]*y + vp[8]*z + vp[12]
	cy := vp[1]*x + vp[5]*y + vp[9]*z + vp[13]
	cz := vp[2]*x + vp[6]*y + vp[10]*z + vp[14]
	cw := vp[3]*x + vp[7]*y + vp[11]*z + vp[15]
	if cw <= 0.1 {
		return 0, 0, false
	}
	nx := cx / cw
	ny := cy / cw
	nz := cz / cw
	if nz < -1 || nz > 1 || nx < -1.1 || nx > 1.1 || ny < -1.1 || ny > 1.1 {
		return 0, 0, false
	}
	sx := (nx*0.5 + 0.5) * w
	sy := (0.5 - ny*0.5) * h
	return sx, sy, true
}
