package server

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// InputRateFactor is the per-connection input packet limit as a multiple of the input send rate: a client sends one Input per tick, so anything past twice that rate is dropped and counted.
const InputRateFactor = 2

// InputStrikeAfterSeconds is how many consecutive wall-clock seconds an input flood must drop packets in before it becomes an anti-cheat strike. A one-off burst, such as the inputs a TCP (WebSocket) connection delivers all at once after a network stall, drops packets within one second and never strikes; a client that keeps sending faster than the limit does.
const InputStrikeAfterSeconds = 3

// inputSendRate is how many Inputs per wall-clock second a client legitimately sends: one per room step (TickRate × SimSpeed), but never less than the client's own fixed loop rate (sim.DefaultTickRate; apps/client runs gameloop.Loop at that rate whatever the server's -rate), so a server started with a lower -rate does not drop and strike every client.
func inputSendRate(tickRate, simSpeed int) int {
	return max(max(1, tickRate)*max(1, simSpeed), sim.DefaultTickRate)
}

// rateBucket is a token bucket holding at most rate tokens and refilling rate tokens per second; strikeAt throttles anti-cheat strikes to one per second per bucket, and dropSec/dropRun track the run of consecutive seconds with drops (sustainedDrop).
type rateBucket struct {
	tokens   float64
	last     time.Time
	strikeAt time.Time
	dropSec  int64
	dropRun  int
}

// sustainedDrop records a drop at now and reports whether it should become a strike: the first drop of a second that ends a run of InputStrikeAfterSeconds consecutive seconds with drops. At most one strike per second.
func (b *rateBucket) sustainedDrop(now time.Time) bool {
	sec := now.Unix()
	switch {
	case b.dropRun > 0 && sec == b.dropSec:
		return false
	case b.dropRun > 0 && sec == b.dropSec+1:
		b.dropRun++
	default:
		b.dropRun = 1
	}
	b.dropSec = sec
	return b.dropRun >= InputStrikeAfterSeconds
}

// take spends one token at now and reports whether one was available.
func (b *rateBucket) take(now time.Time, rate float64) bool {
	if b.last.IsZero() {
		b.tokens = rate
	} else if el := now.Sub(b.last).Seconds(); el > 0 {
		b.tokens = min(rate, b.tokens+el*rate)
	}
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

// strikeDue reports whether a drop at now should become an anti-cheat strike (the first drop in each second) and records it.
func (b *rateBucket) strikeDue(now time.Time) bool {
	if !b.strikeAt.IsZero() && now.Sub(b.strikeAt) < time.Second {
		return false
	}
	b.strikeAt = now
	return true
}

// peerLimits is one connection's packet rate limits: its MsgInput bucket and one bucket per Command.Kind.
type peerLimits struct {
	input rateBucket
	cmd   map[uint8]*rateBucket
}

// limitsOf returns peer's rate limits, creating them on first use. Host goroutine only.
func (s *Server) limitsOf(peer netplay.PeerID) *peerLimits {
	l := s.inputBuckets[peer]
	if l == nil {
		l = &peerLimits{cmd: make(map[uint8]*rateBucket)}
		s.inputBuckets[peer] = l
	}
	return l
}

// strikePeer reports an anti-cheat strike for the character peer plays; peers without a character yet are only counted.
func (s *Server) strikePeer(peer netplay.PeerID, detector, detail string) {
	s.mu.Lock()
	canon, named := s.peerNames[peer]
	name := s.profiles[peer].name
	s.mu.Unlock()
	if !named {
		return
	}
	if name == "" {
		name = canon
	}
	s.Ops.ReportViolation(name, detector, detail)
}

// allowInput spends one token of peer's input bucket and reports whether the packet may pass. A dropped packet is counted; once drops have continued for InputStrikeAfterSeconds consecutive seconds, the first drop in each further second reports an input-rate strike for the peer's character to the anti-cheat escalation. It runs on the Host goroutine only.
func (s *Server) allowInput(peer netplay.PeerID) bool {
	now := s.now()
	// The limit follows the wall-clock input rate (inputSendRate): with SimSpeed a room steps TickRate×SimSpeed times per real second, and a client keeping up sends one Input per step.
	rate := float64(InputRateFactor * inputSendRate(s.cfg.TickRate, s.cfg.SimSpeed))
	b := &s.limitsOf(peer).input
	if b.take(now, rate) {
		return true
	}
	s.inputDropped.Add(1)
	if b.sustainedDrop(now) {
		s.strikePeer(peer, sim.DetectorInputRate, fmt.Sprintf("输入包持续 %d 秒超过每秒 %d 个（发送速率的 %d 倍），超出部分已丢弃", InputStrikeAfterSeconds, int(rate), InputRateFactor))
	}
	return false
}

// DefaultCommandRate is the per-second limit of a Command.Kind without its own entry in CommandRateLimits.
const DefaultCommandRate = 40

// CommandRateLimits caps how many commands of one Command.Kind a connection may send per second (token bucket, burst equal to the rate). Kinds that write the economy, move the player between places or reach other players get tighter limits than the default; every legitimate UI flow stays well below them.
var CommandRateLimits = map[uint8]int{
	protocol.CmdEconomyAction:    30,
	protocol.CmdTradeAction:      30,
	protocol.CmdFriendAction:     30,
	protocol.CmdGuildAction:      20,
	protocol.CmdPartyAction:      20,
	protocol.CmdQueueAction:      20,
	protocol.CmdRealmAction:      20,
	protocol.CmdInstanceAction:   20,
	protocol.CmdOpsAction:        20,
	protocol.CmdTeleportWaypoint: 10,
	protocol.CmdEnterDungeon:     10,
	protocol.CmdReturnHub:        10,
}

// commandRate returns the per-second limit of command kind.
func commandRate(kind uint8) int {
	if n, ok := CommandRateLimits[kind]; ok {
		return n
	}
	return DefaultCommandRate
}

// allowCommand spends one token of peer's bucket for command kind and reports whether the packet may pass. Dropped commands are counted, and the first drop of a kind in each second reports a command-flood strike. Host goroutine only.
func (s *Server) allowCommand(peer netplay.PeerID, kind uint8) bool {
	now := s.now()
	l := s.limitsOf(peer)
	b := l.cmd[kind]
	if b == nil {
		b = &rateBucket{}
		l.cmd[kind] = b
	}
	rate := commandRate(kind)
	if b.take(now, float64(rate)) {
		return true
	}
	s.commandDropped.Add(1)
	if b.strikeDue(now) {
		s.strikePeer(peer, sim.DetectorCommandFlood, fmt.Sprintf("指令类型 %d 每秒超过 %d 次，超出部分已丢弃", kind, rate))
	}
	return false
}

// InputPacketsDropped returns how many MsgInput packets the per-connection rate limit dropped.
func (s *Server) InputPacketsDropped() uint64 { return s.inputDropped.Load() }

// CommandPacketsDropped returns how many MsgCommand packets the per-kind flood limits dropped.
func (s *Server) CommandPacketsDropped() uint64 { return s.commandDropped.Load() }

// AFKKicks returns how many characters were disconnected for idling (sim.AFKPolicy).
func (s *Server) AFKKicks() uint64 { return s.afkKicks.Load() }

// versionRejectText is the update message of a version rejection in the locale the Join announced (legacy clients announce none and get Chinese, the only language they shipped). Clients that know the reject code may show their own text instead.
func versionRejectText(code uint8, version, minVersion uint16, locale string) string {
	if minVersion == 0 {
		minVersion = protocol.MinProtocolVersion
	}
	en := protocol.NormalizeLocale(locale) == protocol.LocaleEN
	switch {
	case code == protocol.JoinRejectClientTooNew && en:
		return fmt.Sprintf("Login refused: this client speaks protocol v%d, newer than the server (v%d). Wait for the server update or use a matching client.", version, protocol.ProtocolVersion)
	case code == protocol.JoinRejectClientTooNew:
		return fmt.Sprintf("登录被拒绝：客户端协议版本 v%d 高于服务器（v%d），请等待服务器更新或使用匹配的客户端", version, protocol.ProtocolVersion)
	case en:
		return fmt.Sprintf("Login refused: this client is out of date (protocol v%d, the server needs at least v%d). Please update the game.", version, minVersion)
	}
	return fmt.Sprintf("登录被拒绝：客户端版本过旧（协议 v%d，服务器要求至少 v%d），请更新客户端", version, minVersion)
}

// banRejectCode is the reject code of a join refused for a ban: an anti-cheat escalation lockout has its own code so the client can explain it.
func banRejectCode(reason string) uint8 {
	if sim.IsCheatLockout(reason) {
		return protocol.JoinRejectCheatKick
	}
	return protocol.JoinRejectBanned
}

// rejectBanned refuses a join because of the ban reason.
func (s *Server) rejectBanned(peer netplay.PeerID, reason string) {
	s.sendRejectCode(peer, banRejectCode(reason), "登录被拒绝：账号已封禁（"+reason+"）")
}

// sendMOTDOnce sends the message of the day and the version notes, in the locale the peer's Join announced, as system chat lines the first time the connection enters a world; later room moves of the same connection do not repeat them.
func (s *Server) sendMOTDOnce(peer netplay.PeerID) {
	s.mu.Lock()
	if s.motdSent[peer] {
		s.mu.Unlock()
		return
	}
	s.motdSent[peer] = true
	locale := s.profiles[peer].locale
	s.mu.Unlock()
	for _, line := range s.Ops.MOTD().ChatLines(locale) {
		raw := protocol.EncodeChat(line)
		if err := sendControl(s.Host.Transport, peer, raw); err == nil {
			s.bytesOut.Add(uint64(len(raw)))
		}
	}
}

// chatChannelLabel names the channel of a player chat line in captured chat logs.
func chatChannelLabel(msg protocol.ChatMessage) string {
	switch msg.Channel {
	case protocol.ChatChannelParty:
		if msg.Target == sim.ChatTagRaid {
			return "raid"
		}
		return "party"
	case protocol.ChatChannelWorld:
		if msg.Target == sim.ChatTagTrade {
			return "trade"
		}
		return "world"
	case protocol.ChatChannelWhisper:
		return "whisper"
	}
	if msg.Target == sim.ChatTagYell {
		return "yell"
	}
	return "say"
}

// logPlayerChat records a chat line a player sent and the world accepted into the shared chat log the player reports capture; system replies are not player chat.
func (s *Server) logPlayerChat(out protocol.ChatMessage) {
	if out.System || out.Sender == "" {
		return
	}
	to := ""
	if out.Channel == protocol.ChatChannelWhisper {
		to = out.Target
	}
	s.Ops.LogChat(out.Sender, chatChannelLabel(out), to, out.Text)
}
