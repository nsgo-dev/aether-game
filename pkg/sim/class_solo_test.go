package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Every class must bring a distinct role toolkit: six unique abilities, the role's signature tool, a way to answer enemy casts or debuffs, an area attack and a burst.
func TestClassesHaveDistinctRoleToolkits(t *testing.T) {
	b, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	roles := map[string]string{}
	seenSkill := map[string]string{}
	defined := map[string]bool{}
	for _, a := range b.Abilities.Abilities {
		defined[a.ID] = true
	}
	var tankThreat, otherThreat float64
	for i := range uint8(3) {
		cls := b.ClassByIndex(i)
		if prev, dup := roles[cls.Role]; dup {
			t.Fatalf("%s and %s share role %q", prev, cls.ID, cls.Role)
		}
		roles[cls.Role] = cls.ID
		if len(cls.Skills) != 6 {
			t.Fatalf("%s has %d skills, want 6", cls.ID, len(cls.Skills))
		}
		kinds := map[data.SkillKind]int{}
		for _, sk := range cls.Skills {
			if owner, dup := seenSkill[sk.ID]; dup {
				t.Fatalf("skill %s is shared by %s and %s", sk.ID, owner, cls.ID)
			}
			seenSkill[sk.ID] = cls.ID
			if !defined[sk.ID] {
				t.Fatalf("%s skill %s has no ability definition", cls.ID, sk.ID)
			}
			kinds[sk.Kind]++
		}
		if kinds[data.SkillAoE] == 0 || kinds[data.SkillBurst] == 0 {
			t.Fatalf("%s lacks an AoE or a burst: %v", cls.ID, kinds)
		}
		if kinds[data.SkillInterrupt]+kinds[data.SkillDispel] == 0 {
			t.Fatalf("%s can neither interrupt nor dispel", cls.ID)
		}
		switch cls.Role {
		case "tank":
			if kinds[data.SkillTaunt] == 0 || kinds[data.SkillSelfBuff] == 0 {
				t.Fatalf("tank %s needs a taunt and a defensive cooldown: %v", cls.ID, kinds)
			}
			tankThreat = cls.ThreatMultiplier
		case "healer":
			if kinds[data.SkillHealAlly] == 0 || kinds[data.SkillDispel] == 0 {
				t.Fatalf("healer %s needs a targeted heal and a dispel: %v", cls.ID, kinds)
			}
			otherThreat = max(otherThreat, cls.ThreatMultiplier)
		case "dps":
			if kinds[data.SkillDamage] < 3 || kinds[data.SkillInterrupt] == 0 {
				t.Fatalf("dps %s needs a damage rotation and an interrupt: %v", cls.ID, kinds)
			}
			otherThreat = max(otherThreat, cls.ThreatMultiplier)
		default:
			t.Fatalf("%s has unknown role %q", cls.ID, cls.Role)
		}
	}
	if len(roles) != 3 || tankThreat <= otherThreat {
		t.Fatalf("roles %v, tank threat x%.2f must exceed the others' x%.2f", roles, tankThreat, otherThreat)
	}
}

// soloRotation is the documented open-world priority list per class (1-based cast slots): defensives first, then AoE on a pack, then burst, then the filler.
func soloRotation(p *playerState, packNear, step int) uint8 {
	hpPct := hp(p) / p.maxHealth
	switch p.classDef.Role {
	case "tank":
		switch {
		case hpPct < 0.6:
			return 3 // aegis-ward
		case packNear >= 2:
			return 5 // gale-shatter
		case p.energy >= 100:
			return 6
		}
		return 1 // shield-slam
	case "healer":
		switch {
		case hpPct < 0.55:
			return 2 // holy-mend on self
		case hpPct < 0.8:
			return 4 // sanctuary-barrier
		case packNear >= 2:
			return 5 // radiant-bloom
		case p.energy >= 100:
			return 6
		}
		return 1 // radiant-bolt
	default:
		switch {
		case packNear >= 2:
			return 5 // storm-nova
		case p.energy >= 100:
			return 6
		}
		return []uint8{2, 4, 1}[step%3] // solar-burn, starfall-burst, arcane-bolt
	}
}

// Each class must clear, on its own with its documented rotation and without dying, both a level 1 starter pack (mob-starter-nw, three slimes) and a level 6 elite (mob-elite-cliff).
func TestEveryClassSoloClearsStarterAndEliteCamps(t *testing.T) {
	for ci, campID := range []string{"mob-starter-nw", "mob-elite-cliff"} {
		for cls := range uint8(3) {
			soloClearCamp(t, 940+uint64(ci*3)+uint64(cls), cls, campID)
		}
	}
}

func soloClearCamp(t *testing.T, roomID uint64, cls uint8, campID string) {
	w := newSharedWorld(t, roomID, progression.NewMemoryStore(), NewLiveOpsHub())
	if err := w.AddPlayer(1, "独行者", cls); err != nil {
		t.Fatalf("AddPlayer: %v", err)
	}
	p := w.players[1]
	t.Run(p.classDef.ID+"/"+campID, func(t *testing.T) {
		var pack []*wildMobState
		for _, m := range w.wildMobs {
			if m.camp.ID == campID {
				pack = append(pack, m)
			}
		}
		if len(pack) == 0 {
			t.Fatalf("no camp %s", campID)
		}
		camp := pack[0].camp
		// Both camps lie west of town; approach from the west so the fight stays outside the safe zone.
		w.teleportPlayer(p, camp.X-7, camp.Z, "test")
		killed := map[uint32]bool{}
		for tick := 0; tick < 150*DefaultTickRate; tick++ {
			if hp(p) <= 0 {
				t.Fatalf("%s died soloing the camp (%d/%d killed)", p.classDef.ID, len(killed), len(pack))
			}
			var target *wildMobState
			near := 0
			best := math.MaxFloat64
			for _, m := range pack {
				if m.sheet.Value("health") <= 0 || m.respawnTicks > 0 {
					killed[m.entityID] = true
					continue
				}
				d := math.Hypot(float64(m.x-p.x), float64(m.z-p.z))
				if d < 6.5 {
					near++
				}
				if d < best {
					best, target = d, m
				}
			}
			if len(killed) == len(pack) {
				t.Logf("%s cleared %d mobs in %.1f s with %.0f%% health left", p.classDef.ID, len(pack), float64(tick)/DefaultTickRate, 100*hp(p)/p.maxHealth)
				return
			}
			in := protocol.Input{Seq: uint32(tick + 1)}
			if target != nil {
				in.TargetID = target.entityID
				in.Yaw = float32(math.Atan2(float64(target.x-p.x), float64(target.z-p.z)))
				reach := 12.0
				if p.classDef.Role == "tank" {
					reach = 3.5
				}
				if best > reach {
					in.MoveX, in.MoveZ = target.x-p.x, target.z-p.z
				}
				if tick%4 == 0 {
					in.CastSlot = soloRotation(p, near, tick/4)
				}
			}
			w.ApplyInput(p.peerID, in)
			w.Step()
		}
		t.Fatalf("%s killed %d/%d of the camp in 150 s", p.classDef.ID, len(killed), len(pack))
	})
}
