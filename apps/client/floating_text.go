package main

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/game/pkg/world3d"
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
}

type floatingFrame struct {
	items    []floatingCombatText
	plates   []worldPlate
	viewProj math3d.Mat4
	hasVP    bool
	now      time.Time
}

func buildWorldPlates(snap protocol.Snapshot, localPeer netplay.PeerID, terrain *world3d.Heightmap) []worldPlate {
	plates := make([]worldPlate, 0, 20)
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
		npcRoleColor := func(role world.NPCRole) core.Color {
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
		for i, npc := range world.TownNPCs {
			nx, ny, nz := npc.X, world.GroundHeight(terrain, npc.X, npc.Z), npc.Z
			npcState := protocol.NPCStateIdle
			for _, ln := range snap.NPCs {
				if int(ln.NPCIdx) == i {
					nx, ny, nz, npcState = ln.X, ln.Y, ln.Z, ln.State
					break
				}
			}
			dx, dz := nx-px, nz-pz
			if dx*dx+dz*dz > 36*36 {
				continue
			}
			title := npc.Name
			if npcState == protocol.NPCStatePatrol {
				title += " · 巡逻"
			}
			plates = append(plates, worldPlate{
				x: nx, y: ny + 2.45, z: nz,
				title:  title,
				badge:  npc.Badge,
				color:  npcRoleColor(npc.Role),
				hpFrac: -1,
			})
		}
		// Dungeon Portal floating markers above the 3 Gothic archways.
		portals := []struct {
			x, z  float32
			title string
			col   core.Color
		}{
			{sim.HubPortalX, sim.HubPortalZ, "潮汐神殿 [副本]", core.RGB(0x38bdf8)},
			{sim.FrostPortalX, sim.FrostPortalZ, "寒霜圣殿 [副本]", core.RGB(0x67e8f9)},
			{sim.AstralPortalX, sim.AstralPortalZ, "星陨圣殿 [副本]", core.RGB(0xfcd34d)},
		}
		for _, pt := range portals {
			dx, dz := pt.x-px, pt.z-pz
			if dx*dx+dz*dz > 40*40 {
				continue
			}
			py := world.GroundHeight(terrain, pt.x, pt.z)
			plates = append(plates, worldPlate{
				x: pt.x, y: py + 5.7, z: pt.z,
				title:  pt.title,
				color:  pt.col,
				hpFrac: -1,
			})
		}
	}

	// Party member overhead nameplates & HP bars (skip local player to keep center crisp).
	for _, p := range snap.Players {
		if p.PeerID == localPeer {
			continue
		}
		frac := float32(0)
		if p.MaxHP > 0 {
			frac = float32(p.HP) / float32(p.MaxHP)
		}
		plates = append(plates, worldPlate{
			x: p.X, y: p.Y + 2.35, z: p.Z,
			title:  zhName(p.Name),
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
		bossTitle := "副本首领"
		switch snap.EncounterIndex {
		case 0:
			bossTitle = "潮汐女妖 · 艾瑟琳"
		case 1:
			bossTitle = "极寒主宰"
		case 2:
			bossTitle = "星穹裁决者"
		}
		plates = append(plates, worldPlate{
			x: snap.Boss.X, y: snap.Boss.Y + 6.35, z: snap.Boss.Z,
			title:    fmt.Sprintf("BOSS · %s", bossTitle),
			badge:    badge,
			hpText:   fmt.Sprintf("%d/%d", snap.Boss.HP, snap.Boss.MaxHP),
			color:    core.RGB(0xef4444),
			hpFrac:   frac,
			targeted: localTarget == sim.BossEntityID,
			isBoss:   true,
		})
	}

	// Wild monsters & dungeon adds overhead nameplates + HP bars + Elemental aura tag.
	for _, add := range snap.Adds {
		if snap.Zone == protocol.ZoneHub {
			dx, dz := add.X-px, add.Z-pz
			if dx*dx+dz*dz > 68*68 {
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
		title := zhName(add.Name)
		if add.Level > 0 {
			title = fmt.Sprintf("Lv.%d %s", add.Level, title)
		}
		plateColor := core.RGB(0xef4444)
		switch add.AIState {
		case protocol.MobAIAlert:
			title += " [警戒]"
			plateColor = core.RGB(0xf59e0b)
		case protocol.MobAICast:
			title += fmt.Sprintf(" [蓄力 %d%%]", int(add.CastProgress*100))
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
			hpText:   fmt.Sprintf("%d/%d", add.HP, add.MaxHP),
			color:    plateColor,
			hpFrac:   frac,
			targeted: add.EntityID == localTarget,
			isBoss:   add.Kind == 4,
		})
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
	if len(a.floats) > 24 {
		a.floats = a.floats[len(a.floats)-24:]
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
	case "Melt":
		return "融化"
	case "Overload":
		return "超载"
	case "Superconduct":
		return "超导"
	case "Swirl":
		return "扩散"
	default:
		return label
	}
}

func reactionColor(label string) core.Color {
	switch label {
	case "Melt":
		return core.RGB(0xfb923c)
	case "Overload":
		return core.RGB(0xf472b6)
	case "Superconduct":
		return core.RGB(0x67e8f9)
	case "Swirl":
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
			nameFont := core.Font{Size: 11, Weight: core.FontWeightBold}
			hpFont := core.Font{Size: 9, Weight: core.FontWeightBold}
			badgeFont := core.Font{Size: 12, Weight: core.FontWeightBold}
			if a.setShowPlates == nil || a.setShowPlates.Get() {
				for _, pl := range ff.plates {
				sx, sy, ok := projectToScreen(ff.viewProj, pl.x, pl.y, pl.z, w, h)
				if !ok || sy < 44 || sy > h-84 {
					continue
				}
				label := pl.title
				if pl.badge != "" && pl.hpFrac >= 0 {
					label = label + " " + pl.badge
				}
				if pl.targeted {
					label = "◆ " + label + " ◆"
				}
				if pl.hpFrac >= 0 {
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
						d.SetFillColor(core.RGB(0xfacc15)).FillRect(cx-1.5, cy-1.5, cardW+3, cardH+3)
					}
					d.SetFillColor(core.RGBA(0x020617, 0.82)).FillRect(cx, cy, cardW, cardH)
					estW := float32(len([]rune(label))) * 7.2
					tx := sx - estW*0.5
					titleCol := core.RGB(0xf8fafc)
					if pl.targeted {
						titleCol = core.RGB(0xfef08a)
					}
					d.SetFillColor(titleCol).FillText(label, tx, cy+2, nameFont)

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
						hpEst := float32(len(pl.hpText)) * 5.2
						d.SetFillColor(core.RGBA(0x020617, 0.9)).FillText(pl.hpText, sx-hpEst*0.5+0.8, by-0.2, hpFont)
						d.SetFillColor(core.RGB(0xffffff)).FillText(pl.hpText, sx-hpEst*0.5, by-1.0, hpFont)
					}
					continue
				}

				// Non-combat world nameplate (NPCs, Dungeon Portals).
				estW := float32(len([]rune(label))) * 9.0
				tx := sx - estW*0.5
				if pl.badge != "" {
					bx := sx - float32(len([]rune(pl.badge)))*5.5
					d.SetFillColor(core.RGBA(0x020617, 0.85)).FillText(pl.badge, bx+1, sy-17, badgeFont)
					d.SetFillColor(pl.color).FillText(pl.badge, bx, sy-18, badgeFont)
				}
				d.SetFillColor(core.RGBA(0x020617, 0.85)).FillText(label, tx+1, sy+1, nameFont)
				d.SetFillColor(core.RGB(0xf8fafc)).FillText(label, tx, sy, nameFont)
				}
			}

			// 2. 3D-projected floating combat numbers, crits, and Genshin elemental reactions.
			if a.setShowDmg == nil || a.setShowDmg.Get() {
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
					font := core.Font{Size: item.size, Weight: core.FontWeightBold}
					d.SetFillColor(core.RGBA(0x020617, 0.85)).FillText(item.text, sx+1.5, sy+1.5, font)
					d.SetFillColor(item.color).FillText(item.text, sx, sy, font)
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
