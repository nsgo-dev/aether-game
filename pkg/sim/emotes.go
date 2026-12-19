package sim

import (
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/ability"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// EmoteDef is one chat emote: the slash commands that play it, how long its animation runs (0 = it loops until the player moves or casts), and the line nearby players read in chat (%s is the player's name).
type EmoteDef struct {
	ID          uint8
	Commands    []string
	DurationSec float64
	Line        string
	TargetLine  string // used instead of Line when the player names a target (%s player, %s target)
}

// Emotes lists every emote, indexed by protocol.Emote* ID - 1.
var Emotes = [protocol.EmoteCount - 1]EmoteDef{
	{ID: protocol.EmoteWave, Commands: []string{"/wave", "/挥手"}, DurationSec: 3, Line: "%s 向大家挥手。", TargetLine: "%s 向 %s 挥手。"},
	{ID: protocol.EmoteBow, Commands: []string{"/bow", "/鞠躬"}, DurationSec: 2.5, Line: "%s 优雅地鞠了一躬。", TargetLine: "%s 向 %s 鞠躬致意。"},
	{ID: protocol.EmoteDance, Commands: []string{"/dance", "/跳舞"}, Line: "%s 跳起舞来。", TargetLine: "%s 和 %s 一起跳舞。"},
	{ID: protocol.EmoteCheer, Commands: []string{"/cheer", "/欢呼"}, DurationSec: 3, Line: "%s 欢呼雀跃！", TargetLine: "%s 为 %s 欢呼！"},
	{ID: protocol.EmoteLaugh, Commands: []string{"/laugh", "/lol", "/大笑"}, DurationSec: 3, Line: "%s 哈哈大笑。", TargetLine: "%s 冲着 %s 大笑。"},
	{ID: protocol.EmoteSit, Commands: []string{"/sit", "/坐下"}, Line: "%s 坐了下来。", TargetLine: "%s 在 %s 身旁坐下。"},
	{ID: protocol.EmotePoint, Commands: []string{"/point", "/指向"}, DurationSec: 2, Line: "%s 指向前方。", TargetLine: "%s 指向 %s。"},
	{ID: protocol.EmoteClap, Commands: []string{"/clap", "/鼓掌"}, DurationSec: 3, Line: "%s 鼓起掌来。", TargetLine: "%s 为 %s 鼓掌。"},
	{ID: protocol.EmoteSalute, Commands: []string{"/salute", "/敬礼"}, DurationSec: 2.5, Line: "%s 立正敬礼。", TargetLine: "%s 向 %s 敬礼。"},
	{ID: protocol.EmoteCry, Commands: []string{"/cry", "/哭泣"}, DurationSec: 4, Line: "%s 伤心地哭了起来。", TargetLine: "%s 对着 %s 哭了起来。"},
	{ID: protocol.EmoteThank, Commands: []string{"/thank", "/thanks", "/感谢"}, DurationSec: 2.5, Line: "%s 表示感谢。", TargetLine: "%s 向 %s 表示感谢。"},
	{ID: protocol.EmoteKneel, Commands: []string{"/kneel", "/跪下"}, Line: "%s 单膝跪地。", TargetLine: "%s 在 %s 面前单膝跪地。"},
}

// EmoteByID returns the emote with protocol ID id.
func EmoteByID(id uint8) (EmoteDef, bool) {
	if id == protocol.EmoteNone || id >= protocol.EmoteCount {
		return EmoteDef{}, false
	}
	return Emotes[id-1], true
}

// emoteByCommand returns the emote a slash command (lower-case, without arguments) plays.
func emoteByCommand(cmd string) (EmoteDef, bool) {
	for _, e := range Emotes {
		for _, c := range e.Commands {
			if c == cmd {
				return e, true
			}
		}
	}
	return EmoteDef{}, false
}

// emoteState is the emote a player is playing: which one, the tick it started, the tick it ends (0 = loops until cancelled), and where the player stood, so moving away cancels it.
type emoteState struct {
	id        uint8
	startTick uint64
	endTick   uint64
	x, z      float32
}

// emoteMoveCancel is how far (meters) a player may drift from where an emote started before the emote stops.
const emoteMoveCancel = 0.05

// handleEmoteChat plays the emote a slash command names (/wave, /dance, /挥手 ...), optionally at a named target, and returns the emote line for players nearby (sayLine). It reports false for any other line.
func (w *World) handleEmoteChat(p *playerState, text string) (protocol.ChatMessage, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return protocol.ChatMessage{}, false
	}
	def, ok := emoteByCommand(strings.ToLower(fields[0]))
	if !ok {
		return protocol.ChatMessage{}, false
	}
	if p.sheet != nil && p.sheet.Value("health") <= 0 {
		return privateSystemReply(p, "阵亡状态下无法做表情动作"), true
	}
	w.startEmote(p, def.ID)
	line := fmt.Sprintf(def.Line, p.name)
	if len(fields) > 1 {
		line = fmt.Sprintf(def.TargetLine, p.name, strings.Join(fields[1:], " "))
	}
	return w.sayLine(p, line)
}

// startEmote makes p play emote id from this tick; it shows in every snapshot that carries p (ExtTagEmotes) until it ends, p moves, casts or dies.
func (w *World) startEmote(p *playerState, id uint8) {
	def, ok := EmoteByID(id)
	if !ok {
		return
	}
	st := emoteState{id: id, startTick: w.tick, x: p.x, z: p.z}
	if def.DurationSec > 0 {
		st.endTick = w.tick + uint64(w.secToTicks(def.DurationSec))
	}
	p.emote = st
}

// EmoteOf returns the emote peer is playing (protocol.EmoteNone when none).
func (w *World) EmoteOf(peer netplay.PeerID) uint8 {
	if p := w.players[peer]; p != nil {
		return p.emote.id
	}
	return protocol.EmoteNone
}

// stepEmotes ends emotes whose time ran out and cancels those of players who moved, started casting or died.
func (w *World) stepEmotes() {
	for _, p := range w.sortedPlayers {
		e := &p.emote
		if e.id == protocol.EmoteNone {
			continue
		}
		moved := math.Hypot(float64(p.x-e.x), float64(p.z-e.z)) > emoteMoveCancel
		_, phase, _, casting := p.caster.Active()
		dead := p.sheet != nil && p.sheet.Value("health") <= 0
		if (e.endTick != 0 && w.tick >= e.endTick) || moved || (casting && phase == ability.PhaseCasting) || dead {
			*e = emoteState{}
		}
	}
}

// appendEmoteExt adds the ExtTagEmotes field listing every player playing an emote; the server trims it per observer (protocol.EmoteFilter).
func (w *World) appendEmoteExt(dst *protocol.Snapshot) {
	var states []protocol.EmoteState
	for _, p := range w.sortedPlayers {
		if p.emote.id == protocol.EmoteNone {
			continue
		}
		elapsed := float64(w.tick-p.emote.startTick) / float64(max(1, w.tickRate)) * 10
		states = append(states, protocol.EmoteState{PeerID: uint32(p.peerID), Emote: p.emote.id, ElapsedDsc: uint16(min(elapsed, math.MaxUint16))})
	}
	if len(states) > 0 {
		dst.Ext = protocol.ExtSet(dst.Ext, protocol.ExtTagEmotes, protocol.AppendEmotes(nil, states))
	}
}

// ---- inspect ----

// handleInspectCommand answers a CmdInspect: the target named by the command's ExtTagInspectRequest.
func (w *World) handleInspectCommand(p *playerState, cmd protocol.Command) {
	if cmd.Ext == nil {
		return
	}
	raw, ok := protocol.ExtGet(*cmd.Ext, protocol.ExtTagInspectRequest)
	if !ok {
		return
	}
	target, err := protocol.DecodeInspectRequest(raw)
	if err != nil {
		return
	}
	res := w.Inspect(p.peerID, netplay.PeerID(target))
	p.inspect = &res
	w.markProfileDirty(p.peerID, inspectNotice(res))
}

// handleInspectChat answers /inspect <name> (or /inspect alone for the current player target).
func (w *World) handleInspectChat(p *playerState, name string) protocol.ChatMessage {
	var target netplay.PeerID
	if name == "" {
		target = netplay.PeerID(p.allyTarget)
		if target == 0 {
			target = netplay.PeerID(p.targetID)
		}
	} else if q := w.humanByName(name); q != nil {
		target = q.peerID
	}
	res := w.Inspect(p.peerID, target)
	p.inspect = &res
	w.markProfileDirty(p.peerID, "")
	return privateSystemReply(p, inspectNotice(res))
}

// inspectNotice words an inspect answer for the player who asked.
func inspectNotice(res protocol.InspectResult) string {
	switch res.Status {
	case protocol.InspectOK:
		return fmt.Sprintf("正在观察 %s（Lv.%d · 装等 %d）", res.Name, res.Level, res.ItemLevel)
	case protocol.InspectOutOfRange:
		return fmt.Sprintf("目标距离过远，需在 %d 米内才能观察", int(protocol.InspectRange))
	case protocol.InspectSelf:
		return "无法观察自己，请打开角色面板"
	case protocol.InspectNotAPlayer:
		return "只能观察其他玩家"
	default:
		return "未找到可观察的玩家"
	}
}

// Inspect returns what viewer sees when inspecting target: its gear with enhancement, level, item level and active-class talent ranks when target is another human player in this room within protocol.InspectRange meters, otherwise only the reason it was refused.
func (w *World) Inspect(viewer, target netplay.PeerID) protocol.InspectResult {
	res := protocol.InspectResult{PeerID: uint32(target)}
	v, t := w.players[viewer], w.players[target]
	switch {
	case v == nil || t == nil:
		res.Status = protocol.InspectNotFound
		return res
	case v == t:
		res.Status = protocol.InspectSelf
		return res
	case t.isBot || t.profile == nil:
		res.Status = protocol.InspectNotAPlayer
		return res
	}
	if math.Hypot(float64(v.x-t.x), float64(v.z-t.z)) > protocol.InspectRange {
		res.Status = protocol.InspectOutOfRange
		return res
	}
	prof := t.profile
	res.Status = protocol.InspectOK
	res.Name = t.name
	res.Class = t.classIdx
	res.Level = uint8(min(max(prof.Level, 0), math.MaxUint8))
	res.ItemLevel = uint16(math.Round(min(prof.AverageEquippedItemLevel(), math.MaxUint16)))
	for i, slot := range progression.EquipmentSlotNames {
		if id, ok := prof.Equip.Equipped(slot); ok {
			res.Gear[i].ItemID = id
		}
		res.Gear[i].Enhance = uint8(min(max(prof.Enhance[i], 0), math.MaxUint8))
	}
	res.TalentRanks = prof.TalentRanksForActiveClass()
	return res
}

// appendInspectExt hands p's latest inspect answer to its profile update once.
func (w *World) appendInspectExt(p *playerState, ext []protocol.ExtField) []protocol.ExtField {
	if p.inspect == nil {
		return ext
	}
	res := *p.inspect
	p.inspect = nil
	return protocol.ExtSet(ext, protocol.ExtTagInspectResult, protocol.AppendInspectResult(nil, res))
}
