package sim

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/ability"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/stats"
)

// World roles. A server splits its population into large open-world hub shards and small per-party instances; a World created without a role keeps the original single-room behavior, where the whole room flips between the open world and an instance together.
const (
	// RoleStandalone is one room that switches every seated player between the open world and a dungeon (tagged lobby rooms, local tests).
	RoleStandalone uint8 = iota
	// RoleHub is an open-world shard: it never leaves ZoneHub, and entering a dungeon asks the server to move the party into its own instance room.
	RoleHub
	// RoleInstance is a per-party dungeon or raid instance: room-wide actions stay leader-gated, and leaving asks the server to move players back to a hub shard.
	RoleInstance
)

const (
	// MaxInstanceHumans caps how many humans one instance request moves (a full 10-player raid).
	MaxInstanceHumans = 10
	// instanceAssembleSec is how long a new instance waits for expected party members whose saves are still loading before it starts without them. Members the server knows will not arrive are dropped earlier through DropExpected.
	instanceAssembleSec = 15.0
	// transferTimeoutSec clears a player's pending room move when the server never carried it out, so the player can act (and retry) again.
	transferTimeoutSec = 10.0
	// hubPortalRetrySec throttles how often a player standing in a hub portal retries a refused instance request.
	hubPortalRetrySec = 3.0
	// worldChatCooldownSec is the minimum gap between one player's world-channel lines.
	worldChatCooldownSec = 2.0
	// chatFloodLines is how many chat lines (say, channels and slash commands) one player may send within chatFloodWindowSec; the next line inside the window mutes the player for chatFloodMuteSec.
	chatFloodLines = 5
	// chatFloodWindowSec is the sliding window of the per-player flood limit.
	chatFloodWindowSec = 5.0
	// chatFloodMuteSec is how long a player who broke the flood limit stays muted.
	chatFloodMuteSec = 30.0
	// chatMaxRunes caps one chat line in characters.
	chatMaxRunes = 255
	// sayRange is how far (metres) an open-world say line carries; yell reaches the whole room.
	sayRange = 30.0
	// whisperTargetCooldownSec is the minimum gap between two whispers from one player to the same target.
	whisperTargetCooldownSec = 1.0
	// maxWhisperCooldownTargets bounds the per-player map of recent whisper targets.
	maxWhisperCooldownTargets = 32
)

// InstanceSpec describes the run a new instance room starts once its party has arrived.
type InstanceSpec struct {
	Wing         uint8
	Difficulty   uint8
	ForceFiveMan bool
	Random       bool
	CTA          bool
	Leader       string   // display name of the party leader, who leads the instance
	Members      []string // display names of every human moved into the instance, leader included
}

// ShardTransfer is a room move a hub shard or instance World asks its server to carry out. Peers are this World's peers to move; Spec describes the run for ZoneTransferToInstance; HasSpot places the players at (SpotX, SpotZ) in the destination hub shard.
type ShardTransfer struct {
	Kind    uint8 // protocol.ZoneTransferToInstance or protocol.ZoneTransferToHub
	Peers   []netplay.PeerID
	Spec    InstanceSpec
	HasSpot bool
	SpotX   float32
	SpotZ   float32
}

// shardState is the World's part in the hub/instance split.
type shardState struct {
	role          uint8
	spec          InstanceSpec
	pending       bool            // instance still waiting for its party before the run starts
	assembleTicks int             // ticks the pending instance has waited
	expected      map[string]bool // canonical names of party members the pending instance still waits for
	transfers     []ShardTransfer // queued for DrainTransfers
	actor         *playerState    // player whose command or portal is being handled, so a hub request moves that player's party
	matchRandom   bool            // set around enterDungeon by a matched queue entry so the instance inherits it
	matchCTA      bool
}

// playerShardState is one player's part in the hub/instance split.
type playerShardState struct {
	transferTicks int   // > 0 while the server is moving this player to another room
	hubDifficulty uint8 // difficulty this player selected in a hub shard for their next instance
	portalTryTick uint64
	worldChatTick uint64 // 1 + the tick of this player's last world-channel line (0 = never)
	// chatTicks are the ticks of this player's chat lines inside the current flood window (at most chatFloodLines); chatMuteUntil is the first tick after a flood mute (0 = none).
	chatTicks     []uint64
	chatMuteUntil uint64
	// whisperTicks maps a whisper target's canonical name to 1 + the tick of this player's last whisper to it.
	whisperTicks map[string]uint64
}

// takeChatToken records one chat line of p against the flood limit and reports whether p may send it: at most chatFloodLines lines per chatFloodWindowSec, and the line after that mutes p for chatFloodMuteSec.
func (w *World) takeChatToken(p *playerState) bool {
	st := &p.shard
	if w.chatMuteLeft(p) > 0 {
		return false
	}
	window := uint64(w.secToTicks(chatFloodWindowSec))
	st.chatTicks = slices.DeleteFunc(st.chatTicks, func(t uint64) bool { return w.tick-t >= window })
	if len(st.chatTicks) >= chatFloodLines {
		st.chatTicks = st.chatTicks[:0]
		st.chatMuteUntil = w.tick + uint64(w.secToTicks(chatFloodMuteSec))
		w.markProfileNotice(p.peerID, "")
		return false
	}
	st.chatTicks = append(st.chatTicks, w.tick)
	return true
}

// refundChatToken gives back p's latest flood-limit line.
func (w *World) refundChatToken(p *playerState) {
	if n := len(p.shard.chatTicks); n > 0 {
		p.shard.chatTicks = p.shard.chatTicks[:n-1]
	}
}

// chatMuteLeft returns the whole seconds left on p's flood mute (0 when p may chat).
func (w *World) chatMuteLeft(p *playerState) int {
	until := p.shard.chatMuteUntil
	if until <= w.tick {
		return 0
	}
	rate := uint64(max(1, w.tickRate))
	return int((until - w.tick + rate - 1) / rate)
}

// chatTextProblem returns why a chat line may not be sent (too long, invalid UTF-8 or control characters), or "".
func chatTextProblem(text string) string {
	if !utf8.ValidString(text) {
		return "消息包含无效字符"
	}
	if utf8.RuneCountInString(text) > chatMaxRunes {
		return fmt.Sprintf("消息过长（最多 %d 字）", chatMaxRunes)
	}
	for _, r := range text {
		// Bidi overrides and isolates can make a line read differently from what it says.
		if unicode.IsControl(r) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return "消息包含不允许的控制字符"
		}
	}
	return ""
}

// clampChatBytes cuts text to the protocol.MaxChatLen bytes a chat packet carries, at a character boundary.
func clampChatBytes(text string) string {
	if len(text) <= protocol.MaxChatLen {
		return text
	}
	cut := protocol.MaxChatLen
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

// Chat line tags carried in ChatMessage.Target of non-whisper lines: they label the yell, trade, raid and guild channels inside the wire's say, world and party channels, so older clients still show the line.
const (
	ChatTagYell  = "#yell"
	ChatTagTrade = "#trade"
	ChatTagRaid  = "#raid"
	ChatTagGuild = "#guild"
)

// sayLine delivers an open-world say line from p to the humans within sayRange. When every human in the room is in range it returns the line for the server's room broadcast (handled=true); otherwise it pushes the line to each listener directly and returns handled=false so nothing is broadcast.
func (w *World) sayLine(p *playerState, text string) (protocol.ChatMessage, bool) {
	msg := protocol.ChatMessage{Sender: p.name, Text: text}
	if w.zone != protocol.ZoneHub {
		return msg, true
	}
	var listeners []*playerState
	all := true
	for _, q := range w.humans() {
		dx, dz := float64(q.x-p.x), float64(q.z-p.z)
		if dx*dx+dz*dz <= sayRange*sayRange {
			listeners = append(listeners, q)
		} else {
			all = false
		}
	}
	if all {
		return msg, true
	}
	for _, q := range listeners {
		w.pushDirectChat(q.peerID, msg)
	}
	return protocol.ChatMessage{}, false
}

// allowWhisperTo reports whether p may whisper target now, recording the whisper when it may: one player can reach the same target at most once per whisperTargetCooldownSec.
func (w *World) allowWhisperTo(p *playerState, target string) bool {
	canon := progression.CanonicalName(target)
	cooldown := uint64(w.secToTicks(whisperTargetCooldownSec))
	st := &p.shard
	if last, ok := st.whisperTicks[canon]; ok && w.tick-(last-1) < cooldown {
		return false
	}
	if st.whisperTicks == nil {
		st.whisperTicks = make(map[string]uint64, 4)
	}
	if len(st.whisperTicks) >= maxWhisperCooldownTargets {
		for k, last := range st.whisperTicks {
			if w.tick-(last-1) >= cooldown {
				delete(st.whisperTicks, k)
			}
		}
	}
	if len(st.whisperTicks) < maxWhisperCooldownTargets {
		st.whisperTicks[canon] = w.tick + 1
	}
	return true
}

// SetRole makes w a hub shard or keeps the standalone single-room behavior. Use SetInstance for instance rooms.
func (w *World) SetRole(role uint8) {
	switch role {
	case RoleHub:
		w.shard.role = RoleHub
		w.SetStartInHub(true)
	case RoleInstance:
		w.SetInstance(InstanceSpec{})
	default:
		w.shard.role = RoleStandalone
	}
}

// Role reports w's part in the hub/instance split.
func (w *World) Role() uint8 { return w.shard.role }

// SetInstance makes w a per-party instance for spec. The run starts once every member in spec.Members is seated, or after instanceAssembleSec with whoever arrived.
func (w *World) SetInstance(spec InstanceSpec) {
	spec.Members = append([]string(nil), spec.Members...)
	w.shard.role = RoleInstance
	w.shard.spec = spec
	w.shard.pending = true
	w.shard.assembleTicks = 0
	w.shard.expected = make(map[string]bool, len(spec.Members))
	for _, name := range spec.Members {
		if canon := progression.CanonicalName(name); canon != "" {
			w.shard.expected[canon] = true
		}
	}
	w.zone = protocol.ZoneDungeon
	w.difficulty = spec.Difficulty % data.DifficultyCount
	w.forceFiveMan = spec.ForceFiveMan
	w.syncBots()
}

// DropExpected stops a pending instance from waiting for the named party members (compared canonically), for example because they disconnected or their room move was cancelled; the run starts on the next Step once every remaining expected member is seated.
func (w *World) DropExpected(names ...string) {
	if w.shard.role != RoleInstance || !w.shard.pending {
		return
	}
	for _, name := range names {
		delete(w.shard.expected, progression.CanonicalName(name))
	}
}

// InstancePending reports whether an instance is still waiting for its party.
func (w *World) InstancePending() bool { return w.shard.role == RoleInstance && w.shard.pending }

// DrainTransfers returns and clears the room moves queued since the last call.
func (w *World) DrainTransfers() []ShardTransfer {
	out := w.shard.transfers
	w.shard.transfers = nil
	return out
}

// TransferPending reports whether peer is waiting for the server to move it to another room.
func (w *World) TransferPending(peer netplay.PeerID) bool {
	p := w.players[peer]
	return p != nil && p.shard.transferTicks > 0
}

// CancelTransfer clears the pending room move of peers the server could not move and tells them why.
func (w *World) CancelTransfer(peers []netplay.PeerID, reason string) {
	for _, id := range peers {
		p := w.players[id]
		if p == nil || p.isBot || p.shard.transferTicks == 0 {
			continue
		}
		p.shard.transferTicks = 0
		w.markProfileDirty(p.peerID, reason)
	}
}

// PlaceArrival puts a player who just arrived from another room at (x, z) of the open world, on the ground.
func (w *World) PlaceArrival(peer netplay.PeerID, x, z float32) {
	p := w.players[peer]
	if p == nil || w.zone != protocol.ZoneHub {
		return
	}
	p.x = clampF32(x, -world.OverworldHalfExtent, world.OverworldHalfExtent)
	p.z = clampF32(z, -world.OverworldHalfExtent, world.OverworldHalfExtent)
	p.y = world.GroundHeight(w.terrain, p.x, p.z)
	p.vy = 0
	p.gliding = false
	p.swimming = false
	p.flying = false
}

// hubPortalArrivalMargin is how far outside a dungeon portal's trigger radius SettleHubArrival leaves a player.
const hubPortalArrivalMargin float32 = 0.5

// insideHubPortal reports whether (x, z) is within HubPortalRadius plus margin of any of the plaza's dungeon portals.
func insideHubPortal(x, z, margin float32) bool {
	r := HubPortalRadius + margin
	for _, c := range [...][2]float32{{HubPortalX, HubPortalZ}, {FrostPortalX, FrostPortalZ}, {AstralPortalX, AstralPortalZ}} {
		if dx, dz := x-c[0], z-c[1]; dx*dx+dz*dz <= r*r {
			return true
		}
	}
	return false
}

// SettleHubArrival moves a player who was just seated in an open-world room out of any dungeon portal's trigger circle, stepping it south (towards the town square, away from the portals on the plaza's north side). Without it a player whose spawn slot or arrival spot falls inside a portal (the spawn fan of spawnPosForIndex puts, for example, the 12th and 13th player of a room inside the Aether Spire portal) is pulled into a dungeon instance on its first tick, and a player returning from that instance is bounced straight back in. The server calls it after seating every player.
func (w *World) SettleHubArrival(peer netplay.PeerID) {
	p := w.players[peer]
	if p == nil || p.isBot || w.zone != protocol.ZoneHub || !insideHubPortal(p.x, p.z, 0) {
		return
	}
	for range 64 {
		p.z += hubPortalArrivalMargin
		if !insideHubPortal(p.x, p.z, hubPortalArrivalMargin) {
			break
		}
	}
	p.z = clampF32(p.z, -world.OverworldHalfExtent, world.OverworldHalfExtent)
	p.y = world.GroundHeight(w.terrain, p.x, p.z)
	p.vy = 0
}

// HubPreview returns the run settings peer selected for its next instance in a hub shard (difficulty, keystone level and affixes), which replace the room-wide values in that peer's snapshot. ok is false outside a hub shard.
func (w *World) HubPreview(peer netplay.PeerID) (difficulty, keystone, affixes uint8, ok bool) {
	p := w.players[peer]
	if w.shard.role != RoleHub || p == nil || p.isBot {
		return 0, 0, 0, false
	}
	difficulty = p.shard.hubDifficulty % data.DifficultyCount
	if difficulty == data.DiffAscent && p.profile != nil {
		keystone = p.profile.ActiveKeystoneLevel()
	}
	return difficulty, keystone, w.runAffixes(difficulty, keystone), true
}

// beginActor records p as the player whose action is being handled. In a hub shard it also loads p's own difficulty choice into the room-wide run fields that the dungeon entry paths read; the returned function restores the neutral hub values, so one player's choice never leaks into another player's run.
func (w *World) beginActor(p *playerState) func() {
	w.shard.actor = p
	if w.shard.role != RoleHub {
		return func() { w.shard.actor = nil }
	}
	w.difficulty = p.shard.hubDifficulty % data.DifficultyCount
	return func() {
		w.shard.actor = nil
		w.resetHubRunState()
	}
}

func (w *World) resetHubRunState() {
	w.difficulty = data.DiffNormal
	w.forceFiveMan = false
	w.keystoneLevel = 0
	w.affixMask = 0
}

// setHubDifficulty stores p's difficulty choice for its next instance without touching anyone else in the hub shard.
func (w *World) setHubDifficulty(p *playerState, diff uint8) {
	p.shard.hubDifficulty = diff % data.DifficultyCount
	w.markProfileDirty(p.peerID, protocol.Noticef("副本难度：%s", data.DifficultyByID(p.shard.hubDifficulty).Label))
}

// requestInstance is enterDungeon in a hub shard: instead of switching the whole room, it asks the server to move the acting player's party into a new instance room for wing on w.difficulty.
func (w *World) requestInstance(wing uint8) bool {
	wing %= uint8(len(w.bundle.Encounters.Encounters))
	leader := w.shard.actor
	if leader == nil || leader.isBot || leader.profile == nil {
		return false
	}
	if leader.shard.transferTicks > 0 {
		return false
	}
	if notice := w.partyEntryRefusal(leader); notice != "" {
		w.markProfileDirty(leader.peerID, notice)
		return false
	}
	if block := w.runEntryBlock(leader, wing, w.difficulty); block != "" {
		w.notifyRunBlocked(leader, block)
		return false
	}
	party := w.partyPeersInRoom(leader)
	spec := InstanceSpec{
		Wing:         wing,
		Difficulty:   w.difficulty % data.DifficultyCount,
		ForceFiveMan: w.forceFiveMan,
		Random:       w.shard.matchRandom,
		CTA:          w.shard.matchCTA,
		Leader:       leader.name,
	}
	t := ShardTransfer{Kind: protocol.ZoneTransferToInstance}
	notice := "正在进入副本：" + w.bundle.EncounterByIndex(wing).Name
	timeout := w.secToTicks(transferTimeoutSec)
	for _, p := range party {
		p.shard.transferTicks = timeout
		spec.Members = append(spec.Members, p.name)
		t.Peers = append(t.Peers, p.peerID)
		w.markProfileDirty(p.peerID, notice)
	}
	t.Spec = spec
	w.shard.transfers = append(w.shard.transfers, t)
	return true
}

// partyEntryRefusal returns why actor may not open an instance for its group, or "" when actor may: a solo player or the party leader leads the run, while a party member (of a leader seated in this World, or of a group-finder group led from elsewhere) must wait for the leader, so a member never splits off into a solo instance.
func (w *World) partyEntryRefusal(actor *playerState) string {
	// Real parties (formed by /invite + /accept) are led by whoever the SocialHub registry names: every member's profile mirrors the whole party, so the profile alone would make each member look like its own leader.
	if leader := w.social().PartyLeaderName(actor.name); leader != "" && progression.CanonicalName(leader) != progression.CanonicalName(actor.name) {
		if w.humanSeated(leader) {
			return "只有队长可以带队进入副本"
		}
		return "队长不在当前分线"
	}
	if leader := w.partyLeaderOf(actor); leader != nil {
		if leader != actor {
			return "只有队长可以带队进入副本"
		}
		return ""
	}
	_, lfgLeader := w.social().LFGGroup(actor.name)
	if lfgLeader == "" || progression.CanonicalName(lfgLeader) == progression.CanonicalName(actor.name) {
		return ""
	}
	if w.humanSeated(lfgLeader) {
		return "只有队长可以带队进入副本"
	}
	return "队长不在当前分线"
}

// partyPeersInRoom returns leader followed by the humans of leader's party who are in this World and not already moving, capped at MaxInstanceHumans.
func (w *World) partyPeersInRoom(leader *playerState) []*playerState {
	out := []*playerState{leader}
	if leader.profile == nil || !leader.profile.Party.Active {
		return out
	}
	want := make(map[string]bool, len(leader.profile.Party.Members))
	for _, m := range leader.profile.Party.Members {
		if canon := progression.CanonicalName(m.Name); canon != "" {
			want[canon] = true
		}
	}
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot || p == leader || p.shard.transferTicks > 0 {
			continue
		}
		if !want[progression.CanonicalName(p.name)] {
			continue
		}
		out = append(out, p)
		if len(out) >= MaxInstanceHumans {
			break
		}
	}
	return out
}

// requestHubReturn asks the server to move players out of this instance into a hub shard, optionally at a spot of the open world.
func (w *World) requestHubReturn(players []*playerState, notice string, hasSpot bool, x, z float32) {
	t := ShardTransfer{Kind: protocol.ZoneTransferToHub, HasSpot: hasSpot, SpotX: x, SpotZ: z}
	timeout := w.secToTicks(transferTimeoutSec)
	for _, p := range players {
		if p == nil || p.isBot || p.shard.transferTicks > 0 {
			continue
		}
		p.shard.transferTicks = timeout
		t.Peers = append(t.Peers, p.peerID)
		if notice != "" {
			w.markProfileDirty(p.peerID, notice)
		}
	}
	if len(t.Peers) > 0 {
		w.shard.transfers = append(w.shard.transfers, t)
	}
}

// returnPartyToHub is returnToHub in an instance: the run ends and every human goes back to a hub shard.
func (w *World) returnPartyToHub() {
	w.abandonKeystoneRun()
	w.sortedPeerIDs() // refreshes w.humanPlayers
	w.requestHubReturn(w.humanPlayers, "正在返回主城", false, 0, 0)
}

// exitInstance moves only p out of this instance to (x, z) of the open world: recall, fast travel, waypoints and the Sanctuary Homestone are personal, so they never pull the rest of the party along.
func (w *World) exitInstance(p *playerState, x, z float32, label string) {
	w.requestHubReturn([]*playerState{p}, "正在传送："+label, true, x, z)
}

// onShardSeat runs when a human is seated: an instance makes the party leader its leader and stops waiting for that member.
func (w *World) onShardSeat(p *playerState) {
	if w.shard.role != RoleInstance || p == nil || p.isBot {
		return
	}
	canon := progression.CanonicalName(p.name)
	delete(w.shard.expected, canon)
	if canon != "" && canon == progression.CanonicalName(w.shard.spec.Leader) {
		w.leaderPeer = p.peerID
	}
}

// stepShardTimers expires room moves the server never carried out.
func (w *World) stepShardTimers() {
	for _, p := range w.players {
		if p.isBot || p.shard.transferTicks <= 0 {
			continue
		}
		p.shard.transferTicks--
		if p.shard.transferTicks == 0 {
			w.markProfileDirty(p.peerID, protocol.Noticef("传送超时，请重试"))
		}
	}
}

// holdForInstanceAssembly keeps a new instance idle until its party is seated, then starts the run. It reports true while the instance is still waiting.
func (w *World) holdForInstanceAssembly() bool {
	if w.shard.role != RoleInstance || !w.shard.pending {
		return false
	}
	w.shard.assembleTicks++
	if w.HumanCount() == 0 {
		return true
	}
	if len(w.shard.expected) > 0 && w.shard.assembleTicks < w.secToTicks(instanceAssembleSec) {
		return true
	}
	w.shard.pending = false
	spec := w.shard.spec
	w.difficulty = spec.Difficulty % data.DifficultyCount
	w.forceFiveMan = spec.ForceFiveMan
	// Starting the run resets the encounter, which refills every seated player; the party walked in with the HP, resources, cooldowns and buffs it had in the open world (carried by the server's room move), so keep those instead of handing out a free refill at the portal.
	w.sortedPeerIDs() // refreshes w.humanPlayers
	carried := make(map[netplay.PeerID]CarryState, len(w.humanPlayers))
	for _, p := range w.humanPlayers {
		if c, ok := w.CaptureCarry(p.peerID); ok {
			carried[p.peerID] = c
		}
	}
	if !w.enterDungeon(spec.Wing) {
		w.sortedPeerIDs() // refreshes w.humanPlayers
		w.requestHubReturn(w.humanPlayers, "副本无法开启，正在返回主城", false, 0, 0)
		return true
	}
	for peer, c := range carried {
		w.ApplyCarry(peer, c)
	}
	w.activeRandomRun = spec.Random
	w.activeRandomCTA = spec.CTA
	return true
}

// CarryState is the transient part of a character that its save does not hold: current HP and mana, stamina and Elemental Energy, ability and item cooldowns, and timed buffs and debuffs. The server captures it when a world removes a character and applies it when the next world seats the same character, so moving between hub shards and instance rooms (or reconnecting) neither refills nor resets anything. Quest, party, bag and every other saved state travel through the profile save instead. Tick counts are in TickRate ticks per second.
type CarryState struct {
	Name     string
	TickRate int
	Health   float64
	Mana     float64
	// Dead is set when the character was dead or waiting to respawn; a dead character's HP is not carried, the destination's own revive rules apply.
	Dead          bool
	Stamina       float32
	Energy        float32
	Caster        ability.State
	GCDTicks      int
	PotionCDTicks int
	GadgetCDTicks int
	RecallCDTicks int
	Effects       []CarriedEffect
}

// CarriedEffect is one timed buff or debuff in a CarryState.
type CarriedEffect struct {
	Name      string
	Source    string
	Remaining int // ticks left
	Stacks    int
}

// CaptureCarry returns the carry state of the human seated as peer; ok is false for unknown peers and bots.
func (w *World) CaptureCarry(peer netplay.PeerID) (CarryState, bool) {
	p := w.players[peer]
	if p == nil || p.isBot || p.sheet == nil || p.caster == nil {
		return CarryState{}, false
	}
	c := CarryState{
		Name:          p.name,
		TickRate:      w.tickRate,
		Health:        p.sheet.Value("health"),
		Mana:          p.sheet.Value("mana"),
		Stamina:       p.stamina,
		Energy:        p.energy,
		Caster:        p.caster.Snapshot(),
		GCDTicks:      p.gcdTicks,
		PotionCDTicks: p.potionCDTicks,
		GadgetCDTicks: p.gadgetCDTicks,
		RecallCDTicks: p.recallCDTicks,
	}
	c.Dead = c.Health <= 0 || p.respawnTicks > 0
	// A cast in progress is interrupted by the move.
	c.Caster.Active = nil
	for _, ae := range p.sheet.ActiveEffects() {
		if ae.Remaining <= 0 {
			continue
		}
		c.Effects = append(c.Effects, CarriedEffect{Name: ae.Name, Source: ae.Source, Remaining: ae.Remaining, Stacks: max(1, ae.Stacks)})
	}
	return c, true
}

// ApplyCarry restores c on the human seated as peer (the same character, compared canonically) and reports whether it applied. HP and mana are clamped to the character's maxima here and never raised from zero to life; cooldowns and effect durations are rescaled when the worlds tick at different rates.
func (w *World) ApplyCarry(peer netplay.PeerID, c CarryState) bool {
	p := w.players[peer]
	if p == nil || p.isBot || p.sheet == nil || p.caster == nil {
		return false
	}
	if canon := progression.CanonicalName(c.Name); canon == "" || canon != progression.CanonicalName(p.name) {
		return false
	}
	scale := func(ticks int) int {
		if ticks <= 0 {
			return 0
		}
		if c.TickRate <= 0 || c.TickRate == w.tickRate {
			return ticks
		}
		return max(1, int(math.Round(float64(ticks)*float64(w.tickRate)/float64(c.TickRate))))
	}
	if !c.Dead && p.sheet.Value("health") > 0 {
		_ = p.sheet.SetBase("health", min(max(c.Health, 1), p.maxHealth))
	}
	_ = p.sheet.SetBase("mana", min(max(c.Mana, 0), p.maxMana))
	p.stamina = min(max(c.Stamina, 0), p.maxStamina())
	p.energy = min(max(c.Energy, 0), 100)
	if c.TickRate == w.tickRate {
		st := c.Caster
		st.Active = nil
		if err := p.caster.Restore(&st); err == nil {
			p.hasActiveCD = false
			for _, a := range st.Abilities {
				if a.Cooldown > 0 || a.Recharge > 0 {
					p.hasActiveCD = true
					break
				}
			}
		}
	}
	p.gcdTicks = scale(c.GCDTicks)
	p.potionCDTicks = scale(c.PotionCDTicks)
	p.gadgetCDTicks = scale(c.GadgetCDTicks)
	p.recallCDTicks = scale(c.RecallCDTicks)
	active := make(map[string]bool)
	for _, ae := range p.sheet.ActiveEffects() {
		active[ae.Name] = true
	}
	for _, ce := range c.Effects {
		if active[ce.Name] {
			// Already applied on arrival (for example a passive aura the profile grants); applying again would stack it.
			continue
		}
		eff, ok := w.bundle.Effects[ce.Name]
		if !ok || eff.Kind == stats.EffectInstant {
			continue
		}
		patched := eff
		patched.Steps = scale(ce.Remaining)
		for range max(1, ce.Stacks) {
			_, _ = p.sheet.Apply(ce.Source, patched)
		}
	}
	p.buffsDirty = true
	p.cachedBuffsValid = false
	return true
}

// EndSessionActions cancels what the human seated as peer has in flight with other players, before the server removes it from this world (a disconnect, a kicked duplicate session, a room move or a failed room): a live or requested direct trade ends and its partner is told. Nothing changes hands before both sides confirm a trade, so cancelling never moves gold or items; Auction House buys, bids and listings are single atomic commands with nothing in flight.
func (w *World) EndSessionActions(peer netplay.PeerID) {
	p := w.players[peer]
	if p == nil || p.isBot || p.trade == nil {
		return
	}
	if p.trade.partnerPeer != 0 {
		if other := w.players[p.trade.partnerPeer]; other != nil && other.trade != nil && other.trade.partnerPeer == p.peerID {
			other.trade = nil
			w.markProfileDirty(other.peerID, protocol.ReasonNotice(protocol.ReasonDomainTrade, protocol.TradeFailPartnerLeft))
		}
	}
	p.trade = nil
}

// QueueProfileSave hands the current profile of the human seated as peer to the save queue right away and reports whether there was one to save. The server uses it to secure a character's progress before tearing down a room whose tick failed.
func (w *World) QueueProfileSave(peer netplay.PeerID) bool {
	p := w.players[peer]
	if p == nil || p.isBot || p.profile == nil || w.saves == nil {
		return false
	}
	w.persistProfileNow(p)
	return true
}

// enterPortal handles p stepping into a dungeon portal of a hub shard: p's own party goes in, throttled so a refused request is not retried every tick.
func (w *World) enterPortal(p *playerState, wing uint8) {
	if p == nil || p.isBot || p.shard.transferTicks > 0 {
		return
	}
	interval := uint64(w.secToTicks(hubPortalRetrySec))
	if p.shard.portalTryTick != 0 && w.tick-p.shard.portalTryTick < interval {
		return
	}
	p.shard.portalTryTick = w.tick
	end := w.beginActor(p)
	w.enterDungeon(wing)
	end()
}

// PartyRoster returns the display names that party chat from peer reaches: the party leader, every member of the leader's party, and peer itself. A member whose own profile has no party finds its leader among the players of this World. It returns nil for unknown peers.
func (w *World) PartyRoster(peer netplay.PeerID) []string {
	p := w.players[peer]
	if p == nil || p.isBot {
		return nil
	}
	leader := w.partyLeaderOf(p)
	seen := make(map[string]bool, 8)
	var out []string
	add := func(name string) {
		canon := progression.CanonicalName(name)
		if canon == "" || seen[canon] {
			return
		}
		seen[canon] = true
		out = append(out, name)
	}
	add(p.name)
	if leader != nil {
		add(leader.name)
		for _, m := range leader.profile.Party.Members {
			add(m.Name)
		}
	}
	return out
}

func (w *World) partyLeaderOf(p *playerState) *playerState {
	// The registry knows who leads a real party; a member's own profile mirror lists every mate and would make it its own leader.
	if leader := w.social().PartyLeaderName(p.name); leader != "" && progression.CanonicalName(leader) != progression.CanonicalName(p.name) {
		if q := w.humanByName(leader); q != nil && q.profile != nil {
			return q
		}
	}
	if p.profile != nil && p.profile.Party.Active && len(p.profile.Party.Members) > 0 {
		return p
	}
	canon := progression.CanonicalName(p.name)
	for _, id := range w.sortedPeerIDs() {
		q := w.players[id]
		if q == nil || q.isBot || q == p || q.profile == nil || !q.profile.Party.Active {
			continue
		}
		for _, m := range q.profile.Party.Members {
			if progression.CanonicalName(m.Name) == canon {
				return q
			}
		}
	}
	return nil
}

// humanSeated reports whether a human named name (compared canonically) is seated in this World.
func (w *World) humanSeated(name string) bool {
	canon := progression.CanonicalName(name)
	if canon == "" {
		return false
	}
	for _, p := range w.players {
		if !p.isBot && progression.CanonicalName(p.name) == canon {
			return true
		}
	}
	return false
}

// privateSystemReply is a system line the server delivers only to p (a whisper-channel system message addressed to p).
func privateSystemReply(p *playerState, text string) protocol.ChatMessage {
	return privateReplyFrom(p, "System", text)
}

// privateReplyFrom is privateSystemReply with a custom system sender label (for example "GM" or "荣耀殿堂").
func privateReplyFrom(p *playerState, sender, text string) protocol.ChatMessage {
	return protocol.ChatMessage{Sender: sender, Text: text, System: true, Channel: protocol.ChatChannelWhisper, Target: p.name}
}

// routeChannelChat turns a party, world or whisper line into a channel-tagged message the server routes beyond the room. A line selects its channel either through ChatMessage.Channel or through a slash prefix: "/p <text>" (party), "/world <text>" or "/1 <text>" (world), "/w <name> <text>", "/whisper ..." or "/tell ..." (whisper). It reports false for ordinary say-channel lines.
func (w *World) routeChannelChat(p *playerState, msg protocol.ChatMessage, text, lower string) (protocol.ChatMessage, bool) {
	channel := msg.Channel
	target := strings.TrimSpace(msg.Target)
	tag := ""
	if channel != protocol.ChatChannelWhisper {
		// A non-whisper line may name its sub-channel in Target (ChatTagYell, ChatTagTrade, ChatTagRaid).
		tag, target = target, ""
	}
	body := text
	if channel == protocol.ChatChannelSay {
		switch {
		case strings.HasPrefix(lower, "/s "), strings.HasPrefix(lower, "/say "):
			body, tag = text[strings.IndexByte(text, ' ')+1:], ""
		case strings.HasPrefix(lower, "/y "), strings.HasPrefix(lower, "/yell "):
			body, tag = text[strings.IndexByte(text, ' ')+1:], ChatTagYell
		case strings.HasPrefix(lower, "/p "):
			channel, body, tag = protocol.ChatChannelParty, text[len("/p "):], ""
		case strings.HasPrefix(lower, "/ra "), strings.HasPrefix(lower, "/raid "):
			channel, body, tag = protocol.ChatChannelParty, text[strings.IndexByte(text, ' ')+1:], ChatTagRaid
		case strings.HasPrefix(lower, "/world "):
			channel, body, tag = protocol.ChatChannelWorld, text[len("/world "):], ""
		case strings.HasPrefix(lower, "/1 "):
			channel, body, tag = protocol.ChatChannelWorld, text[len("/1 "):], ""
		case strings.HasPrefix(lower, "/2 "), strings.HasPrefix(lower, "/tc "):
			channel, body, tag = protocol.ChatChannelWorld, text[strings.IndexByte(text, ' ')+1:], ChatTagTrade
		case strings.HasPrefix(lower, "/w "), strings.HasPrefix(lower, "/whisper "), strings.HasPrefix(lower, "/tell "):
			rest := strings.TrimSpace(text[strings.IndexByte(text, ' ')+1:])
			sp := strings.IndexByte(rest, ' ')
			if sp <= 0 {
				return privateSystemReply(p, protocol.Noticef("用法：/w <角色名> <内容>")), true
			}
			channel, target, body = protocol.ChatChannelWhisper, rest[:sp], rest[sp+1:]
		case lower == "/r" || strings.HasPrefix(lower, "/r "):
			to := w.social().ReplyTarget(p.name)
			if to == "" {
				return privateSystemReply(p, protocol.Noticef("还没有人密语过你，无法回复")), true
			}
			channel, target, body = protocol.ChatChannelWhisper, to, strings.TrimPrefix(text[min(len(text), 2):], " ")
			if strings.TrimSpace(body) == "" {
				return privateSystemReply(p, protocol.Noticef("用法：/r <内容>（回复 %s）", to)), true
			}
		case tag == ChatTagYell:
		default:
			return protocol.ChatMessage{}, false
		}
	}
	body = progression.MaskChat(strings.TrimSpace(body))
	if body == "" {
		return protocol.ChatMessage{}, false
	}
	switch channel {
	case protocol.ChatChannelSay:
		if tag == ChatTagYell {
			// A yell reaches every player in this room.
			return protocol.ChatMessage{Sender: p.name, Text: body, Target: ChatTagYell}, true
		}
		if out, ok := w.sayLine(p, body); ok {
			return out, true
		}
		return protocol.ChatMessage{}, true
	case protocol.ChatChannelParty:
		if len(w.PartyRoster(p.peerID)) <= 1 {
			return privateSystemReply(p, protocol.ReasonNotice(protocol.ReasonDomainParty, protocol.PartyFailNotInParty)), true
		}
		out := protocol.ChatMessage{Sender: p.name, Text: body, Channel: protocol.ChatChannelParty}
		if tag == ChatTagRaid {
			if !w.social().PartyIsRaid(p.name) && (p.profile == nil || !p.profile.Party.IsRaid) {
				return privateSystemReply(p, protocol.Noticef("你不在团队中")), true
			}
			out.Target = ChatTagRaid
		}
		return out, true
	case protocol.ChatChannelWorld:
		// World and trade chat reach every player on the server, so each player may post there at most once per worldChatCooldownSec.
		cooldown := uint64(w.secToTicks(worldChatCooldownSec))
		if p.shard.worldChatTick != 0 && w.tick-(p.shard.worldChatTick-1) < cooldown {
			return privateSystemReply(p, protocol.Noticef("世界频道发言过于频繁，请稍后再试")), true
		}
		p.shard.worldChatTick = w.tick + 1
		out := protocol.ChatMessage{Sender: p.name, Text: body, Channel: protocol.ChatChannelWorld}
		if tag == ChatTagTrade {
			out.Target = ChatTagTrade
		}
		return out, true
	case protocol.ChatChannelWhisper:
		if target == "" {
			return privateSystemReply(p, protocol.Noticef("用法：/w <角色名> <内容>")), true
		}
		if progression.CanonicalName(target) == progression.CanonicalName(p.name) {
			return privateSystemReply(p, protocol.Noticef("不能密语自己")), true
		}
		if !w.allowWhisperTo(p, target) {
			return privateSystemReply(p, protocol.Noticef("对同一玩家的密语过于频繁，请稍后再试")), true
		}
		// The hub knows every online character on the server: an offline or blocked target is refused here, and the target's /r answers p.
		name, err := w.social().CheckWhisper(p.name, target)
		if errors.Is(err, errNotOnline) && w.humanSeated(target) {
			// A guest without a profile never registers with the hub, but it is seated right here.
			name, err = target, nil
		}
		if err != nil {
			return privateSystemReply(p, protocol.Noticef("密语失败：「%s」%s", target, err.Error())), true
		}
		return protocol.ChatMessage{Sender: p.name, Text: body, Channel: protocol.ChatChannelWhisper, Target: name}, true
	}
	return protocol.ChatMessage{}, false
}
