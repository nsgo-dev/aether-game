package server_test

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// manualClock is a settable clock shared by the server (Config.Now) and the ops hub.
type manualClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func cheatAlerts(ops *sim.LiveOpsHub, detector, action string) int {
	n := 0
	for _, a := range ops.CheatAlerts() {
		if a.Detector == detector && a.Action == action {
			n++
		}
	}
	return n
}

// joinOn joins name through a session on its own loopback connection and returns the session and that connection, so a test can also send raw packets as the same peer.
func joinOn(t *testing.T, lb *server.LoopbackTransport, opts client.Options) (*client.Session, netplay.Transport) {
	t.Helper()
	tr := lb.Dial()
	sess := client.NewSession(tr, lb.LocalID(), opts)
	t.Cleanup(func() { _ = sess.Close() })
	waitJoined(t, sess)
	return sess, tr
}

// A server started with a -rate below the client's fixed 30 Hz send loop keeps the input limit at twice the client's rate: a client sending 30 inputs every second is never dropped or struck.
func TestInputRateLimitFloorsAtTheClientSendRate(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	ops := sim.NewLiveOpsHub()
	ops.SetClock(clk.Now)
	srv, lb := startTestServer(t, server.Config{Ops: ops, Now: clk.Now, TickRate: 10})
	_, tr := joinOn(t, lb, client.Options{Room: "slow", Name: "Steady"})
	time.Sleep(100 * time.Millisecond)
	base := srv.InputPacketsDropped()
	raw := protocol.EncodeInput(protocol.Input{})
	for range 6 {
		clk.Advance(time.Second)
		for range sim.DefaultTickRate {
			if err := tr.Send(lb.LocalID(), netplay.ChannelUnreliable, raw); err != nil {
				t.Fatalf("send input: %v", err)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if got := srv.InputPacketsDropped() - base; got != 0 {
		t.Fatalf("a 30 Hz client on a 10 Hz server dropped %d inputs", got)
	}
	if n := cheatAlerts(ops, sim.DetectorInputRate, sim.CheatActionStrike); n != 0 {
		t.Fatalf("a 30 Hz client must not be struck on a 10 Hz server, got %d strikes", n)
	}
}

// Input packets past twice the input send rate are dropped and counted. A one-off burst (a TCP connection catching up after a stall) only drops; drops sustained over InputStrikeAfterSeconds consecutive seconds become strikes (one per second), and repeated strikes escalate to a temporary kick with its own reject code, listed as an alert.
func TestInputRateLimitDropsCountsAndEscalates(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	ops := sim.NewLiveOpsHub()
	ops.SetClock(clk.Now)
	ops.SetEscalationPolicy(sim.EscalationPolicy{Strikes: 2, Window: time.Minute, Lockout: time.Minute})
	locks := server.NewNameLocks()
	srv, lb := startTestServer(t, server.Config{Ops: ops, Now: clk.Now, NameLocks: locks})
	sess, tr := joinOn(t, lb, client.Options{Room: "rate", Name: "Turbo"})
	peer := sess.PeerID()
	rate := server.InputRateFactor * sim.DefaultTickRate
	base := srv.InputPacketsDropped()

	// final marks the burst that escalates to the kick: the server may kick the peer on the burst's first dropped packet while the rest are still being sent, so a closed transport ends that burst instead of failing the test (the kick itself is asserted below).
	burst := func(n int, final bool) {
		raw := protocol.EncodeInput(protocol.Input{})
		for range n {
			if err := tr.Send(lb.LocalID(), netplay.ChannelUnreliable, raw); err != nil {
				if final && errors.Is(err, netplay.ErrClosed) {
					return
				}
				t.Fatalf("send input: %v", err)
			}
		}
	}
	// The clock is frozen, so the bucket only holds its burst of rate tokens (the session's own inputs above spent some at an earlier time, already refilled). Let those inputs drain first.
	time.Sleep(100 * time.Millisecond)
	base = srv.InputPacketsDropped()
	clk.Advance(2 * time.Second)
	burst(rate+30, false)
	deadline := time.Now().Add(3 * time.Second)
	for srv.InputPacketsDropped()-base < 30 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if got := srv.InputPacketsDropped() - base; got != 30 {
		t.Fatalf("dropped %d of %d inputs, want 30", got, rate+30)
	}
	if n := cheatAlerts(ops, sim.DetectorInputRate, sim.CheatActionStrike); n != 0 {
		t.Fatalf("a one-off burst must only drop, got %d strikes", n)
	}
	// Keep flooding one burst per (simulated) second. The real-time sleep keeps the transport's own per-second packet guard (DefaultGuard) out of the picture.
	floodSecond := func(final bool) {
		time.Sleep(1100 * time.Millisecond)
		clk.Advance(time.Second)
		burst(rate+30, final)
		deadline := time.Now().Add(3 * time.Second)
		want := srv.InputPacketsDropped() + 30
		for srv.InputPacketsDropped() < want && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
	}
	// The first burst was flooded second 1; the strike comes with second InputStrikeAfterSeconds.
	for range server.InputStrikeAfterSeconds - 1 {
		floodSecond(false)
	}
	if n := cheatAlerts(ops, sim.DetectorInputRate, sim.CheatActionStrike); n != 1 {
		t.Fatalf("input-rate strikes after %d flooded seconds = %d, want 1", server.InputStrikeAfterSeconds, n)
	}
	if !slices.Contains(srv.Host.Transport.Peers(), peer) {
		t.Fatal("one strike must not kick")
	}
	floodSecond(true)
	waitUntil(t, "the flooding peer to be kicked", func() bool { return !slices.Contains(srv.Host.Transport.Peers(), peer) })
	if got := srv.InputPacketsDropped() - base; got < 31 {
		t.Fatalf("dropped %d inputs after the second burst", got)
	}
	if cheatAlerts(ops, sim.DetectorInputRate, sim.CheatActionKick) != 1 || ops.CheatKicks() != 1 {
		t.Fatalf("escalation not listed: %+v", ops.CheatAlerts())
	}
	_, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "rate", "Turbo")
	if rej == nil || rej.Code != protocol.JoinRejectCheatKick {
		t.Fatalf("rejoin during the lockout = %+v, want JoinRejectCheatKick", rej)
	}
	waitUntil(t, "the kicked character to be saved and released", func() bool { return !locks.Held("Turbo") })
	clk.Advance(time.Minute + time.Second)
	if _, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "rate", "Turbo"); rej != nil {
		t.Fatalf("the lockout must be temporary, got %+v", rej)
	}
}

// A room run with SimSpeed steps TickRate×SimSpeed times per real second, so a client sending one Input per step must stay under the input limit; only inputs past InputRateFactor times that wall-clock rate are dropped.
func TestInputRateLimitFollowsSimSpeed(t *testing.T) {
	// Speed 2 keeps the burst (130 packets) under the transport's own DefaultGuard packet limit, while the unscaled limit (60) would drop 70 of them.
	const speed = 2
	clk := &manualClock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	ops := sim.NewLiveOpsHub()
	ops.SetClock(clk.Now)
	srv, lb := startTestServer(t, server.Config{Ops: ops, Now: clk.Now, SimSpeed: speed})
	_, tr := joinOn(t, lb, client.Options{Room: "fast", Name: "Sprinter"})
	rate := server.InputRateFactor * sim.DefaultTickRate * speed

	time.Sleep(100 * time.Millisecond)
	base := srv.InputPacketsDropped()
	clk.Advance(2 * time.Second)
	raw := protocol.EncodeInput(protocol.Input{})
	for range rate + 10 {
		if err := tr.Send(lb.LocalID(), netplay.ChannelUnreliable, raw); err != nil {
			t.Fatalf("send input: %v", err)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for srv.InputPacketsDropped()-base < 10 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if got := srv.InputPacketsDropped() - base; got != 10 {
		t.Fatalf("dropped %d of %d inputs at SimSpeed %d, want only the 10 past %d", got, rate+10, speed, rate)
	}
}

// Commands of one kind past its per-second limit are dropped and counted and report a command-flood strike; other kinds keep their own budget.
func TestCommandKindFloodLimit(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	ops := sim.NewLiveOpsHub()
	ops.SetClock(clk.Now)
	srv, lb := startTestServer(t, server.Config{Ops: ops, Now: clk.Now})
	_, tr := joinOn(t, lb, client.Options{Room: "flood", Name: "Clicker"})
	limit := server.CommandRateLimits[protocol.CmdGuildAction]
	for range limit + 5 {
		if err := tr.Send(lb.LocalID(), netplay.ChannelReliableOrdered, protocol.EncodeCommand(protocol.Command{Kind: protocol.CmdGuildAction, Arg: 250})); err != nil {
			t.Fatal(err)
		}
	}
	// A different kind is not affected by the guild budget.
	if err := tr.Send(lb.LocalID(), netplay.ChannelReliableOrdered, protocol.EncodeCommand(protocol.Command{Kind: protocol.CmdTradeAction, Arg: 250})); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "5 dropped commands", func() bool { return srv.CommandPacketsDropped() == 5 })
	time.Sleep(50 * time.Millisecond)
	if srv.CommandPacketsDropped() != 5 {
		t.Fatalf("dropped %d commands, want 5", srv.CommandPacketsDropped())
	}
	if n := cheatAlerts(ops, sim.DetectorCommandFlood, sim.CheatActionStrike); n != 1 {
		t.Fatalf("command-flood strikes = %d, want 1", n)
	}
}

func joinWithExt(t *testing.T, lb *server.LoopbackTransport, name string, ext []protocol.ExtField) *protocol.JoinReject {
	t.Helper()
	tr := lb.Dial()
	t.Cleanup(func() { _ = tr.Close() })
	if err := tr.Send(lb.LocalID(), netplay.ChannelReliableOrdered, protocol.EncodeJoin(protocol.Join{Room: "ver", Name: name, Ext: ext})); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		pkt, ok := tr.Recv()
		if !ok {
			time.Sleep(2 * time.Millisecond)
			continue
		}
		switch {
		case len(pkt.Payload) == 0:
		case pkt.Payload[0] == protocol.MsgWelcome:
			return nil
		case pkt.Payload[0] == protocol.MsgJoinReject:
			rej, err := protocol.DecodeJoinReject(pkt.Payload)
			if err != nil {
				t.Fatal(err)
			}
			return &rej
		}
	}
	t.Fatalf("no reply to %s's join", name)
	return nil
}

func versionExt(v uint16) []protocol.ExtField {
	return []protocol.ExtField{{Tag: protocol.ExtTagClientVersion, Data: protocol.AppendClientVersion(nil, v)}}
}

// Join carries the client protocol version: legacy clients without the field and current clients are accepted; too-old and too-new versions are refused with their reason codes; an operator can raise the minimum.
func TestJoinProtocolVersionHandshake(t *testing.T) {
	_, lb := startTestServer(t, server.Config{})
	if rej := joinWithExt(t, lb, "Legacy", nil); rej != nil {
		t.Fatalf("legacy client (no version field) refused: %+v", rej)
	}
	if rej := joinWithExt(t, lb, "Current", protocol.ClientJoinExt("en")); rej != nil {
		t.Fatalf("current client refused: %+v", rej)
	}
	if rej := joinWithExt(t, lb, "Ancient", versionExt(protocol.ProtocolVersionLegacy-1)); rej == nil || rej.Code != protocol.JoinRejectClientTooOld {
		t.Fatalf("too-old client = %+v", rej)
	}
	if rej := joinWithExt(t, lb, "Future", versionExt(protocol.ProtocolVersion+1)); rej == nil || rej.Code != protocol.JoinRejectClientTooNew || !strings.Contains(rej.Reason, "高于服务器") {
		t.Fatalf("too-new client = %+v", rej)
	}
	// The update message follows the locale the Join announced.
	enOld := append(versionExt(protocol.ProtocolVersionLegacy-1), protocol.ExtField{Tag: protocol.ExtTagClientLocale, Data: []byte(protocol.LocaleEN)})
	if rej := joinWithExt(t, lb, "AncientEn", enOld); rej == nil || rej.Code != protocol.JoinRejectClientTooOld || !strings.Contains(rej.Reason, "Please update the game") {
		t.Fatalf("too-old English client = %+v", rej)
	}
	enNew := append(versionExt(protocol.ProtocolVersion+1), protocol.ExtField{Tag: protocol.ExtTagClientLocale, Data: []byte(protocol.LocaleEN)})
	if rej := joinWithExt(t, lb, "FutureEn", enNew); rej == nil || rej.Code != protocol.JoinRejectClientTooNew || !strings.Contains(rej.Reason, "newer than the server") {
		t.Fatalf("too-new English client = %+v", rej)
	}

	_, strict := startTestServer(t, server.Config{MinClientVersion: protocol.ProtocolVersion})
	if rej := joinWithExt(t, strict, "Legacy2", nil); rej == nil || rej.Code != protocol.JoinRejectClientTooOld || !strings.Contains(rej.Reason, "更新") {
		t.Fatalf("legacy client on a server requiring v%d = %+v", protocol.ProtocolVersion, rej)
	}
	if rej := joinWithExt(t, strict, "Current2", protocol.ClientJoinExt("")); rej != nil {
		t.Fatalf("current client refused by the strict server: %+v", rej)
	}
}

// An idle player is flagged AFK, then saved and disconnected with the AFK reason code.
func TestAFKPlayerIsSavedThenDisconnected(t *testing.T) {
	ops := sim.NewLiveOpsHub()
	ops.SetAFKPolicy(sim.AFKPolicy{FlagAfter: time.Second, KickAfter: 2 * time.Second})
	store := progression.NewMemoryStore()
	srv, lb := startTestServer(t, server.Config{Ops: ops, Store: store})
	sess, _ := joinOn(t, lb, client.Options{Room: "afk", Name: "Dozer"})
	peer := sess.PeerID()
	waitSystemChat(t, sess, "暂离")
	deadline := time.Now().Add(5 * time.Second)
	for slices.Contains(srv.Host.Transport.Peers(), peer) && time.Now().Before(deadline) {
		_ = sess.Step(protocol.Input{})
		time.Sleep(5 * time.Millisecond)
	}
	if slices.Contains(srv.Host.Transport.Peers(), peer) {
		t.Fatal("idle player was not disconnected")
	}
	if srv.AFKKicks() != 1 {
		t.Fatalf("AFK kicks = %d", srv.AFKKicks())
	}
	if _, ok, err := store.Load("Dozer"); err != nil || !ok {
		t.Fatalf("AFK player not saved: ok=%v err=%v", ok, err)
	}
}

// The login message reaches a character entering the world in its client's locale, and an update applies to later logins without a restart.
func TestMOTDDeliveredInLocaleAndUpdatedLive(t *testing.T) {
	ops := sim.NewLiveOpsHub()
	m, err := sim.ParseMOTD([]byte(`{"text":{"zh-CN":"今晚维护","en":"Maintenance tonight"},"notes":{"zh-CN":"新增副本","en":"New dungeon"},"version":"3.2"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ops.SetMOTD(m, "test"); err != nil {
		t.Fatal(err)
	}
	_, lb := startTestServer(t, server.Config{Ops: ops})
	en, _ := joinOn(t, lb, client.Options{Room: "motd", Name: "Eng", Locale: "en"})
	waitSystemChat(t, en, "Maintenance tonight")
	waitSystemChat(t, en, "Release notes 3.2：New dungeon")
	zh, _ := joinOn(t, lb, client.Options{Room: "motd", Name: "Zhong"})
	waitSystemChat(t, zh, "今晚维护")
	waitSystemChat(t, zh, "版本说明 3.2：新增副本")

	m.Text = map[string]string{"en": "Servers restart at 4am"}
	if _, err := ops.SetMOTD(m, "test"); err != nil {
		t.Fatal(err)
	}
	later, _ := joinOn(t, lb, client.Options{Room: "motd", Name: "Late", Locale: "en"})
	waitSystemChat(t, later, "Servers restart at 4am")
	// A zh-CN client falls back to the only locale given.
	laterZh, _ := joinOn(t, lb, client.Options{Room: "motd", Name: "LateZh"})
	waitSystemChat(t, laterZh, "Servers restart at 4am")
}

// Chat lines the server accepted are captured per sender, and a player's report through the context-menu command carries them.
func TestReportCapturesServerLoggedChat(t *testing.T) {
	ops := sim.NewLiveOpsHub()
	ops.ResetReports()
	_, lb := startTestServer(t, server.Config{Ops: ops})
	bad, _ := joinOn(t, lb, client.Options{Room: "chat", Name: "Flamer"})
	good, _ := joinOn(t, lb, client.Options{Room: "chat", Name: "Victim"})
	for _, line := range []string{"first insult", "second insult"} {
		if err := bad.SendChat(line); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, "chat logged", func() bool {
		_ = bad.Step(protocol.Input{})
		return len(ops.ChatLog("Flamer")) == 2
	})
	if err := good.SendCommand(protocol.SocialCommand(protocol.CmdFriendAction, protocol.SocialCmd{Op: protocol.SocialOpReport, A: uint32(protocol.ReportCategoryChat), Name: "Flamer"})); err != nil {
		t.Fatal(err)
	}
	var rep progression.ReportRecord
	waitUntil(t, "report filed", func() bool {
		_ = good.Step(protocol.Input{})
		list, _, _ := ops.ListReports("", 0, 5)
		if len(list) == 1 {
			rep = list[0]
			return true
		}
		return false
	})
	if rep.Reporter != "Victim" || len(rep.ChatLog) != 2 || rep.ChatLog[0].Text != "first insult" || rep.ChatLog[1].Text != "second insult" {
		t.Fatalf("report = %+v", rep)
	}
}
