package sim

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/game/pkg/quest"
)

// questDriver plays one quest objective through the same sim entry points a client reaches: commands, the overworld tick, monster kills and dungeon victories.
type questDriver struct {
	t           *testing.T
	w           *World
	p           *playerState
	chestCursor int
}

func (d *questDriver) command(kind, arg uint8) {
	d.w.ApplyCommand(d.p.peerID, protocol.Command{Kind: kind, Arg: arg})
}

func (d *questDriver) toHub() {
	if d.w.zone != protocol.ZoneHub {
		d.w.returnToHub()
	}
	if d.w.zone != protocol.ZoneHub {
		d.t.Fatalf("could not return to the hub (zone %d)", d.w.zone)
	}
}

// killCamp kills the pack leader of the first camp accepted by match, standing on it so the kill credits the player.
func (d *questDriver) killCamp(match func(world.MonsterCampDef) bool) {
	d.toHub()
	for _, m := range d.w.wildMobs {
		if m.packFollower || !match(m.camp) {
			continue
		}
		d.p.x, d.p.z = m.x, m.z
		m.lastAttacker = d.p.peerID
		if m.contrib != nil {
			// A World Boss credits only players whose damage reached worldBossCreditThreshold; the solo driver dealt the whole kill.
			m.contrib[d.p.peerID] = m.camp.MaxHP
		}
		d.w.awardWildMobKill(m)
		return
	}
	d.t.Fatal("no live wild monster matches the objective")
}

// killBoss enters the dungeon wing or raid that holds bossID (or the first wing for any-dungeon-boss) and wins the encounter.
func (d *questDriver) killBoss(bossID string) {
	d.toHub()
	encIdx := 0
	for i, enc := range d.w.bundle.Encounters.Encounters {
		if enc.BossID == bossID {
			encIdx = i
		}
	}
	// A weekly lockout on one difficulty sends the player to the next one, as a player would.
	for diff := data.DiffNormal; diff < data.DiffMythicPlus && d.w.zone != protocol.ZoneDungeon; diff++ {
		if encIdx >= data.RaidWingStart {
			d.command(protocol.CmdInstanceAction, protocol.InstanceActEnterRaidBase+uint8(encIdx-data.RaidWingStart)*4+diff)
		} else {
			d.command(protocol.CmdInstanceAction, protocol.InstanceActEnterDungeonBase+uint8(encIdx)*4+diff)
		}
	}
	if d.w.zone != protocol.ZoneDungeon || int(d.w.encounterIdx) != encIdx {
		d.t.Fatalf("entering encounter %d for %s failed (zone %d, encounter %d, notice %q)", encIdx, bossID, d.w.zone, d.w.encounterIdx, d.w.dirtyProfiles[d.p.peerID])
	}
	forceBossKill(d.w, nil)
	d.toHub()
}

func (d *questDriver) gather(item string) {
	d.toHub()
	for i, n := range world.GatherNodes {
		if n.ItemID != item || n.ReqSkill > 1 {
			continue
		}
		// The overworld respawn timer would regrow the node; do it at once.
		d.p.profile.RespawnGatherNode(i)
		d.p.gatherRespawnTicks[i] = 0
		d.p.x, d.p.z = n.X, n.Z
		d.command(protocol.CmdProfessionAction, protocol.ProfActGatherBase+uint8(i))
		return
	}
	d.t.Fatalf("no starter gather node yields %s", item)
}

func (d *questDriver) openNextChest() {
	d.toHub()
	for ; d.chestCursor < len(world.Chests); d.chestCursor++ {
		c := world.Chests[d.chestCursor]
		if d.p.profile.OpenedChests[c.ID] {
			continue
		}
		d.p.x, d.p.z = c.X, c.Z
		d.command(protocol.CmdOpenChest, uint8(d.chestCursor))
		d.chestCursor++
		return
	}
	d.t.Fatal("every chest is already open")
}

func (d *questDriver) drive(o quest.Objective) {
	switch o.Kind {
	case quest.KindTalk:
		d.toHub()
		standByNPC(d.t, d.w, d.p, o.Target)
		d.command(protocol.CmdQuestAction, protocol.QuestActTalkNPCBase+uint8(world.NPCIndexByYarnNode(o.Target)))
	case quest.KindReach:
		if o.Target == "spire-dungeon" {
			d.toHub()
			d.command(protocol.CmdInstanceAction, protocol.InstanceActEnterDungeonBase+data.DiffNormal)
			d.toHub()
			return
		}
		d.toHub()
		x, z, ok := world.QuestLocation(o.Target)
		if !ok {
			d.t.Fatalf("reach target %q has no location", o.Target)
		}
		d.p.x, d.p.z = x, z
		d.w.stepQuestLocations(d.p)
	case quest.KindDefeat:
		switch {
		case o.Target == "any-wild-mob":
			d.killCamp(func(world.MonsterCampDef) bool { return true })
		case o.Target == "windrise-elite":
			d.killCamp(func(c world.MonsterCampDef) bool { return c.Kind >= 4 && !strings.HasPrefix(c.ID, "worldboss-") })
		case o.Target == "any-dungeon-boss":
			d.killBoss("")
		default:
			if _, _, ok := world.QuestLocation(o.Target); ok {
				d.killCamp(func(c world.MonsterCampDef) bool { return c.ID == o.Target })
			} else {
				d.killBoss(o.Target)
			}
		}
	case quest.KindCollect:
		switch o.Target {
		case "aether-shard":
			d.killCamp(func(c world.MonsterCampDef) bool { return c.Shards > 0 })
		case "overworld-chest", "overworld-explore":
			d.openNextChest()
		case "shop-purchase":
			d.w.GrantForTest(d.p.peerID, 2000, nil)
			d.command(protocol.CmdBuyItem, 0)
		case "gear-refine":
			d.w.GrantForTest(d.p.peerID, 5000, map[string]int{"aether-shard": 40})
			d.command(protocol.CmdEnhanceSlot, 0)
		case "trainer-session":
			d.command(protocol.CmdTrainerAction, protocol.TrainerActGrantBlessing)
		case "social-act":
			if !d.p.profile.InGuild() {
				d.w.GrantForTest(d.p.peerID, 20000, nil)
				d.w.HandleChat(d.p.peerID, protocol.ChatMessage{Text: "/guild create 星辰旅团 STAR"})
			}
			d.command(protocol.CmdGuildAction, protocol.GuildActCheckIn)
		case "skyseed":
			for _, s := range world.Skyseeds {
				if !d.p.profile.CollectedSkyseeds[s.ID] {
					standAt(d.w, d.p, s.X, s.Z, world.GroundHeight(d.w.terrain, s.X, s.Z)+s.Y-1)
					return
				}
			}
			d.t.Fatal("every skyseed is already collected")
		default:
			d.gather(o.Target)
		}
	}
}

// ownedItemCount counts an item in the bag, the bank and unclaimed mail attachments, where rewards go when the bag is full.
func ownedItemCount(p *playerState, item string) int {
	n := p.profile.Bag.Count(item)
	if p.profile.Bank != nil {
		n += p.profile.Bank.Count(item)
	}
	for _, m := range append(append([]progression.MailRecord(nil), p.profile.Economy.Mails...), p.profile.Economy.MailOverflow...) {
		if m.ItemID == item {
			n += int(m.ItemCount)
		}
	}
	return n
}

func TestEveryQuestCompletesThroughSimHooksAndPaysItsRewards(t *testing.T) {
	w := newLeaderTestWorld(t, 1)
	p := w.players[1]
	d := &questDriver{t: t, w: w, p: p}
	for idx, def := range w.bundle.Quests.Quests {
		meta := data.MetaForQuest(def.ID)
		t.Run(def.ID, func(t *testing.T) {
			d.t = t
			d.toHub()
			if p.profile.QuestStateOf(def.ID) != protocol.QuestStateActive {
				standByNPC(t, w, p, meta.GiverNPC)
				w.ApplyCommand(p.peerID, questCmd(protocol.QuestActAcceptBase, idx))
				if st := p.profile.QuestStateOf(def.ID); st != protocol.QuestStateActive {
					t.Fatalf("accept at %s: state %d, notice %q", meta.GiverNPC, st, w.dirtyProfiles[p.peerID])
				}
			}
			for _, o := range def.Objectives {
				for attempt := 0; ; attempt++ {
					if p.profile.QuestStateOf(def.ID) != protocol.QuestStateActive {
						break
					}
					if st, ok := p.profile.Quests.Objective(def.ID, o.ID); ok && st.State == quest.ObjectiveDone {
						break
					}
					if attempt > 3*o.Required()+5 {
						st, _ := p.profile.Quests.Objective(def.ID, o.ID)
						t.Fatalf("objective %s (%s %s) stuck at %d/%d", o.ID, o.Kind, o.Target, st.Progress, st.Required)
					}
					d.drive(o)
				}
			}
			if st := p.profile.QuestStateOf(def.ID); st != protocol.QuestStateReadyClaim {
				t.Fatalf("after every objective: state %d, want ReadyClaim", st)
			}

			gold, xp := 0, 0
			items := map[string]int{}
			for _, r := range def.Rewards {
				switch r.Kind {
				case "gold":
					gold += r.Quantity()
				case "xp":
					xp += r.Quantity()
				case "item":
					items[r.ID] += r.Quantity()
				}
			}
			before := map[string]int{}
			for id := range items {
				before[id] = ownedItemCount(p, id)
			}
			d.toHub()
			standByNPC(t, w, p, meta.TurnInNPC)
			goldBefore := p.profile.Gold
			w.ApplyCommand(p.peerID, questCmd(protocol.QuestActClaimBase, idx))
			if st := p.profile.QuestStateOf(def.ID); st != protocol.QuestStateClaimed {
				t.Fatalf("turn-in at %s: state %d, notice %q", meta.TurnInNPC, st, w.dirtyProfiles[p.peerID])
			}
			notice := w.dirtyProfiles[p.peerID]
			if gold > 0 && (p.profile.Gold < goldBefore+gold || !strings.Contains(notice, fmt.Sprintf("+%dG", gold))) {
				t.Errorf("gold reward %d not paid: %d -> %d (notice %q)", gold, goldBefore, p.profile.Gold, notice)
			}
			if xp > 0 && !strings.Contains(notice, fmt.Sprintf("+%dXP", xp)) {
				t.Errorf("xp reward %d not paid (notice %q)", xp, notice)
			}
			for id, n := range items {
				if got := ownedItemCount(p, id) - before[id]; got < n {
					t.Errorf("item reward %s x%d delivered %d", id, n, got)
				}
			}
		})
	}
}
