package sim

import (
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

const (
	// defaultLeaderIdleSec is how long the room leader may stay inactive before leadership passes to the earliest-joined active human.
	defaultLeaderIdleSec = 120.0
	// portalNoticeIntervalSec throttles the "only the leader can open the portal" notice for a non-leader standing in a portal.
	portalNoticeIntervalSec = 3.0
	// activityYawEpsilon is the camera yaw change (radians) between inputs that counts as player activity.
	activityYawEpsilon = 0.01
)

// requireRoomLeader reports whether p may trigger a room-wide action; otherwise it sends notice to p and returns false.
func (w *World) requireRoomLeader(p *playerState, notice string) bool {
	if w.isRoomLeader(p) {
		return true
	}
	if p != nil && !p.isBot {
		w.markProfileDirty(p.peerID, notice)
	}
	return false
}

// allowRoomWideHubReturn gates actions that call returnToHub (and so move the whole room) when used outside the hub: in the hub they only move p, so anyone may use them; inside a standalone room's instance only the leader may. In a per-party instance room they only move p out to a hub shard, so anyone may use them there too.
func (w *World) allowRoomWideHubReturn(p *playerState, notice string) bool {
	if w.zone == protocol.ZoneHub || w.shard.role == RoleInstance {
		return true
	}
	return w.requireRoomLeader(p, notice)
}

// noteInputActivity refreshes p's idle timer when an input frame shows real player intent (movement, casts, actions or camera turns) rather than an idle heartbeat.
func (w *World) noteInputActivity(p *playerState, in protocol.Input) {
	yawDelta := math.Abs(float64(in.Yaw - p.lastInputYaw))
	p.lastInputYaw = in.Yaw
	if in.MoveX != 0 || in.MoveZ != 0 || in.CastSlot != 0 || in.Flags&^protocol.InputFlagWalk != 0 || yawDelta > activityYawEpsilon {
		p.lastActiveTick = w.tick
	}
}

func (w *World) leaderIdleTicks() uint64 {
	sec := w.leaderIdleSec
	if sec <= 0 {
		sec = defaultLeaderIdleSec
	}
	return uint64(math.Ceil(sec * float64(max(1, w.tickRate))))
}

func (w *World) isIdle(p *playerState, idleTicks uint64) bool {
	return w.tick-p.lastActiveTick >= idleTicks
}

// earliestJoinedHuman returns the human with the lowest join sequence other than exclude, optionally only among players active within the idle window.
func (w *World) earliestJoinedHuman(exclude netplay.PeerID, activeOnly bool) *playerState {
	idleTicks := w.leaderIdleTicks()
	var best *playerState
	for id, p := range w.players {
		if p == nil || p.isBot || id == exclude {
			continue
		}
		if activeOnly && w.isIdle(p, idleTicks) {
			continue
		}
		if best == nil || p.joinSeq < best.joinSeq {
			best = p
		}
	}
	return best
}

// transferLeader makes to the room leader and notifies every human in the room.
func (w *World) transferLeader(to *playerState, reason string) {
	if to == nil || to.isBot || w.leaderPeer == to.peerID {
		return
	}
	w.leaderPeer = to.peerID
	if w.shard.role == RoleHub {
		// A hub shard has no room leader to announce: everyone there acts for themselves and their own party.
		return
	}
	notice := fmt.Sprintf("队长已移交给 %s（%s）", to.name, reason)
	for _, p := range w.players {
		if p != nil && !p.isBot {
			w.markProfileDirty(p.peerID, notice)
		}
	}
}

// stepLeaderIdle hands leadership to the earliest-joined active human once the current leader has been idle for the configured window. Called once per simulated second.
func (w *World) stepLeaderIdle() {
	if w.shard.role == RoleHub {
		return
	}
	leader := w.players[w.leaderPeer]
	if leader == nil || leader.isBot {
		return
	}
	if !w.isIdle(leader, w.leaderIdleTicks()) {
		return
	}
	if next := w.earliestJoinedHuman(leader.peerID, true); next != nil {
		w.transferLeader(next, "原队长长时间未操作")
	}
}

// handleLeaderChat implements "/leader" (show the current leader) and "/leader <name>" (the leader hands leadership to another human in the room). Its replies go to the asker only; transferLeader tells the room about a hand-over.
func (w *World) handleLeaderChat(p *playerState, text string) protocol.ChatMessage {
	sys := func(msg string) protocol.ChatMessage { return privateSystemReply(p, msg) }
	fields := strings.Fields(text)
	if len(fields) < 2 {
		if leader := w.players[w.leaderPeer]; leader != nil {
			return sys("当前队长：" + leader.name)
		}
		return sys("当前没有队长")
	}
	if w.leaderPeer != 0 && w.leaderPeer != p.peerID {
		return sys("仅队长可移交队长")
	}
	targetName := strings.TrimSpace(text[len(fields[0]):])
	var target *playerState
	for _, other := range w.players {
		if other != nil && !other.isBot && strings.EqualFold(other.name, targetName) {
			target = other
			break
		}
	}
	if target == nil {
		return sys("房间内找不到玩家：" + targetName)
	}
	if target.peerID == p.peerID {
		return sys("你已经是队长")
	}
	w.transferLeader(target, p.name+" 主动移交")
	return sys(fmt.Sprintf("%s 将队长移交给 %s", p.name, target.name))
}

// notifyPortalNeedsLeader tells a non-leader standing in a dungeon portal why nothing happens, at most once every portalNoticeIntervalSec.
func (w *World) notifyPortalNeedsLeader(p *playerState) {
	interval := uint64(w.secToTicks(portalNoticeIntervalSec))
	if p.portalNoticeTick != 0 && w.tick-p.portalNoticeTick < interval {
		return
	}
	p.portalNoticeTick = w.tick
	leaderName := "队长"
	if leader := w.players[w.leaderPeer]; leader != nil {
		leaderName = "队长 " + leader.name
	}
	w.markProfileDirty(p.peerID, "仅队长可开启副本传送门，请等待"+leaderName+"进入")
}
