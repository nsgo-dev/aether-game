package client

import (
	"math"
	"math/rand/v2"
	"sort"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// lagLink is a deterministic simulated network between one client and one server: every packet is delayed by base plus a uniform jitter in [-jitter, +jitter], so unreliable packets may also arrive out of order. Time only moves when the test advances now.
type lagLink struct {
	now      time.Time
	rng      *rand.Rand
	base     time.Duration
	jitter   time.Duration
	toServer []lagPacket
	toClient []lagPacket
}

type lagPacket struct {
	at      time.Time
	ch      netplay.Channel
	payload []byte
}

func (l *lagLink) delay() time.Duration {
	if l.jitter <= 0 {
		return l.base
	}
	return l.base + time.Duration(l.rng.Int64N(int64(2*l.jitter)+1)) - l.jitter
}

type lagEnd struct {
	l         *lagLink
	client    bool
	dropEvery int
	sent      int
}

func (e *lagEnd) Send(_ netplay.PeerID, ch netplay.Channel, payload []byte) error {
	if ch == netplay.ChannelUnreliable && e.dropEvery > 0 {
		e.sent++
		if e.sent%e.dropEvery == 0 {
			return nil
		}
	}
	p := lagPacket{at: e.l.now.Add(e.l.delay()), ch: ch, payload: append([]byte(nil), payload...)}
	if e.client {
		e.l.toServer = append(e.l.toServer, p)
	} else {
		e.l.toClient = append(e.l.toClient, p)
	}
	return nil
}

func (e *lagEnd) Recv() (netplay.Packet, bool) {
	q := &e.l.toClient
	from := netplay.PeerID(1)
	if !e.client {
		q, from = &e.l.toServer, 2
	}
	best := -1
	for i, p := range *q {
		if !p.at.After(e.l.now) && (best < 0 || p.at.Before((*q)[best].at)) {
			best = i
		}
	}
	if best < 0 {
		return netplay.Packet{}, false
	}
	p := (*q)[best]
	*q = append((*q)[:best], (*q)[best+1:]...)
	return netplay.Packet{From: from, Channel: p.ch, Payload: p.payload}, true
}

func (e *lagEnd) LocalID() netplay.PeerID {
	if e.client {
		return 2
	}
	return 1
}
func (e *lagEnd) Peers() []netplay.PeerID { return nil }
func (e *lagEnd) Close() error            { return nil }

func TestPredictionBoundsUnconfirmedMovement(t *testing.T) {
	for _, rate := range []int{20, 30, 60} {
		t0 := time.Unix(100, 0)
		tick := time.Second / time.Duration(rate)
		dt := float32(tick.Seconds())
		var p predictor
		p.reconcile(protocol.InputAck{Seq: 1, Speed: 6}, 0, 0, t0)
		// Keep sending at the advertised rate through a four-second snapshot outage, well beyond the input history.
		var seq uint32 = 1
		for i := 0; i < 4*rate; i++ {
			seq++
			p.push(seq, 1, 0, dt, t0.Add(time.Duration(i)*tick))
		}
		now := t0.Add(4 * time.Second)
		x, _ := p.display(now)
		if x < 1.49 || x > 1.81 {
			t.Errorf("%d Hz: predicted %.2f m without feedback, want 250-300 ms of travel at 6 m/s", rate, x)
		}
		// A delayed snapshot must not replay several seconds of unacknowledged travel.
		p.reconcile(protocol.InputAck{Seq: 2, Speed: 6}, 0, 0, now)
		if p.predX > 1.81 {
			t.Errorf("%d Hz: replay advanced %.2f m", rate, p.predX)
		}
		for i := range rate {
			seq++
			p.push(seq, 0, 0, dt, now.Add(time.Duration(i)*tick))
		}
		now = now.Add(time.Second)
		p.reconcile(protocol.InputAck{Seq: seq - 2, Speed: 6}, 0, 0, now)
		if p.predX != 0 || p.predZ != 0 {
			t.Fatal("old movement replayed after stopping")
		}
		p.push(seq+1, 0, -1, dt, now)
		if p.predZ >= 0 {
			t.Fatal("fresh input did not move immediately after recovery")
		}
	}
}

func TestSessionWorldStalls(t *testing.T) {
	link := &lagLink{now: time.Unix(100, 0)}
	server := &lagEnd{l: link}
	s := NewSession(&lagEnd{l: link, client: true}, 1, Options{Name: "Traveler"})
	defer s.Close()
	s.clock = func() time.Time { return link.now }
	send := func(raw []byte) {
		t.Helper()
		if err := server.Send(2, netplay.ChannelUnreliable, raw); err != nil {
			t.Fatal(err)
		}
	}
	step := func() {
		t.Helper()
		if err := s.Step(protocol.Input{MoveX: 1}); err != nil {
			t.Fatal(err)
		}
		link.toServer = nil
	}
	check := func(stage string, want bool) {
		t.Helper()
		if got := s.WorldStalled(link.now, 10*time.Second, 8*time.Second); got != want {
			t.Fatalf("%s: stalled=%v, want %v", stage, got, want)
		}
	}
	snapshot := func(room, tick uint64, seq uint32) {
		snap := protocol.Snapshot{RoomID: room, Tick: tick, Players: []protocol.PlayerSnapshot{{PeerID: 2, Name: "Traveler"}}}
		if seq != 0 {
			acks := protocol.AppendInputAcks(nil, []protocol.InputAck{{PeerID: 2, Seq: seq, Speed: 6}})
			snap.Ext = []protocol.ExtField{{Tag: protocol.ExtTagInputAck, Data: acks}}
		}
		send(protocol.EncodeSnapshot(snap))
	}
	step()
	link.now = link.now.Add(9 * time.Second)
	check("initial join still within deadline", false)
	link.now = link.now.Add(2 * time.Second)
	check("initial join timed out", true)
	s.RetryJoin()
	step()
	check("new join attempt", false)
	send(protocol.EncodeWelcome(protocol.Welcome{RoomID: 7, PeerID: 2, TickRate: 30}))
	step()
	snapshot(7, 100, 1)
	step()
	check("first snapshot", false)
	for range 9 {
		link.now = link.now.Add(time.Second)
		send(protocol.EncodeChat(protocol.ChatMessage{Text: "hello"}))
		snapshot(7, 100, 1)
		snapshot(8, 200, 1)
		step()
	}
	if s.LastRecvTime() != link.now || len(s.ChatLog()) == 0 {
		t.Fatal("the connection did not receive chat")
	}
	check("chat, duplicate and wrong-room snapshots", true)
	snapshot(7, 101, s.seq)
	step()
	check("new tick and acknowledgement", false)
	frozen := s.seq - 1
	for i := range 270 {
		link.now = link.now.Add(time.Second / 30)
		snapshot(7, 102+uint64(i), frozen)
		step()
	}
	check("downlink live but no inputs acknowledged", true)
	snapshot(7, 400, s.seq)
	step()
	check("input stream recovered", false)
	for i := range 10 {
		link.now = link.now.Add(time.Second)
		snapshot(7, 401+uint64(i), 0)
		step()
	}
	check("server without input acknowledgements", false)
	send(protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToInstance, RoomID: 8}))
	step()
	link.now = link.now.Add(9 * time.Second)
	check("new room still loading", false)
	link.now = link.now.Add(2 * time.Second)
	snapshot(7, 500, 0)
	step()
	check("server transfer lost its welcome", true)
	s.SwitchRoom("home")
	step()
	check("client room switch", false)
	send(protocol.EncodeWelcome(protocol.Welcome{RoomID: 9, PeerID: 2, TickRate: 30}))
	step()
	link.now = link.now.Add(11 * time.Second)
	check("welcome without a first snapshot", true)
	snapshot(9, 1, 0)
	step()
	check("new room tick numbering", false)
}

func TestSnapshotReceiptOnInput(t *testing.T) {
	link := &lagLink{now: time.Unix(100, 0)}
	client, server := &lagEnd{l: link, client: true}, &lagEnd{l: link}
	s := NewSession(client, 1, Options{Name: "Traveler"})
	defer s.Close()
	s.clock = func() time.Time { return link.now }
	send := func(raw []byte) {
		t.Helper()
		if err := server.Send(2, netplay.ChannelUnreliable, raw); err != nil {
			t.Fatal(err)
		}
	}
	step := func() {
		t.Helper()
		if err := s.Step(protocol.Input{MoveX: 0.5}); err != nil {
			t.Fatal(err)
		}
	}
	checkInput := func(tick uint64) {
		t.Helper()
		if len(link.toServer) != 1 {
			t.Fatalf("got %d packets, want a single input", len(link.toServer))
		}
		in, err := protocol.DecodeInput(link.toServer[0].payload)
		if err != nil || in.SnapshotAck != tick || in.MoveX != 0.5 {
			t.Fatalf("input = %+v, %v, want receipt for %d", in, err, tick)
		}
		link.toServer = nil
	}
	step()
	link.toServer = nil
	welcome := protocol.Welcome{RoomID: 7, PeerID: 2, TickRate: 30, Ext: []protocol.ExtField{{Tag: protocol.ExtTagSnapshotAckOnInput}}}
	send(protocol.EncodeWelcome(welcome))
	step()
	checkInput(0)
	for tick := uint64(10); tick <= 12; tick++ {
		send(protocol.EncodeSnapshot(protocol.Snapshot{Tick: tick, RoomID: 7}))
		s.Poll()
	}
	step()
	checkInput(12)
	// The first step after a stall should still need only one packet.
	link.now = link.now.Add(time.Second)
	send(protocol.EncodeSnapshot(protocol.Snapshot{Tick: 13, RoomID: 7}))
	step()
	checkInput(13)

	// A poll-only session still establishes a delta base when inputs stop.
	send(protocol.EncodeSnapshot(protocol.Snapshot{Tick: 14, RoomID: 7}))
	s.Poll()
	link.now = link.now.Add(100 * time.Millisecond)
	s.Poll()
	if len(link.toServer) != 1 {
		t.Fatalf("idle player sent %d packets", len(link.toServer))
	}
	if tick, err := protocol.DecodeSnapshotAck(link.toServer[0].payload); err != nil || tick != 14 {
		t.Fatalf("idle receipt = %d, %v", tick, err)
	}
	link.toServer = nil
	step()
	checkInput(0)
	send(protocol.EncodeSnapshot(protocol.Snapshot{Tick: 15, RoomID: 7}))
	s.Poll()
	send(protocol.EncodeZoneTransfer(protocol.ZoneTransfer{Kind: protocol.ZoneTransferToInstance, RoomID: 9}))
	welcome.RoomID = 9
	welcome.Ext = nil
	send(protocol.EncodeWelcome(welcome))
	step()
	checkInput(0)
	send(protocol.EncodeSnapshot(protocol.Snapshot{Tick: 1, RoomID: 9}))
	s.Poll()
	if len(link.toServer) != 1 || link.toServer[0].payload[0] != protocol.MsgSnapshotAck {
		t.Fatal("legacy server did not get an immediate standalone receipt")
	}
	link.toServer = nil
	welcome.RoomID = 10
	welcome.Ext = []protocol.ExtField{{Tag: protocol.ExtTagSnapshotAckOnInput}}
	send(protocol.EncodeWelcome(welcome))
	step()
	checkInput(0)
	send(protocol.EncodeSnapshot(protocol.Snapshot{Tick: 81, RoomID: 10}))
	s.Poll()
	s.SwitchRoom("next")
	link.now = link.now.Add(100 * time.Millisecond)
	s.Poll()
	if len(link.toServer) != 0 {
		t.Fatal("manual room switch flushed the previous room's pending receipt")
	}
}

// TestSessionRepeatsPreviousInput checks that the session echoes the previous input that carried movement or an action inside the next packet when the server advertises ExtTagInputRepeatOnInput, skips the echo after a stop, and forgets it when a new Welcome restarts the input stream.
func TestSessionRepeatsPreviousInput(t *testing.T) {
	link := &lagLink{now: time.Unix(100, 0)}
	client, server := &lagEnd{l: link, client: true}, &lagEnd{l: link}
	s := NewSession(client, 1, Options{Name: "Traveler"})
	defer s.Close()
	s.clock = func() time.Time { return link.now }
	send := func(raw []byte) {
		t.Helper()
		if err := server.Send(2, netplay.ChannelUnreliable, raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Step(protocol.Input{}); err != nil {
		t.Fatal(err)
	}
	link.toServer = nil
	repeatExt := []protocol.ExtField{{Tag: protocol.ExtTagInputRepeatOnInput}}
	send(protocol.EncodeWelcome(protocol.Welcome{RoomID: 7, PeerID: 2, TickRate: 30, Ext: repeatExt}))
	step := func(in protocol.Input) protocol.Input {
		t.Helper()
		if err := s.Step(in); err != nil {
			t.Fatal(err)
		}
		if len(link.toServer) != 1 {
			t.Fatalf("got %d packets, want a single input", len(link.toServer))
		}
		got, err := protocol.DecodeInput(link.toServer[0].payload)
		if err != nil {
			t.Fatal(err)
		}
		link.toServer = nil
		return got
	}
	if got := step(protocol.Input{MoveZ: 1}); got.Seq != 1 || got.HasPrev {
		t.Fatalf("first move = %+v, want sequence 1 with no echo", got)
	}
	if got := step(protocol.Input{MoveZ: 1}); got.Seq != 2 || !got.HasPrev || got.Prev.Seq != 1 || got.Prev.MoveZ != 1 {
		t.Fatalf("second move = %+v, want the first move echoed at sequence 2", got)
	}
	if got := step(protocol.Input{}); got.Seq != 3 || !got.HasPrev || got.Prev.Seq != 2 {
		t.Fatalf("stop = %+v, want the last move echoed at sequence 3", got)
	}
	if got := step(protocol.Input{MoveX: 1}); got.Seq != 4 || got.HasPrev {
		t.Fatalf("move after a stop = %+v, want no echo of the stop", got)
	}
	if got := step(protocol.Input{MoveX: 1}); got.Seq != 5 || !got.HasPrev || got.Prev.Seq != 4 || got.Prev.MoveX != 1 {
		t.Fatalf("repeated move = %+v, want input 4 echoed at sequence 5", got)
	}
	send(protocol.EncodeWelcome(protocol.Welcome{RoomID: 8, PeerID: 2, TickRate: 30, Ext: repeatExt}))
	if got := step(protocol.Input{MoveX: 1}); got.Seq != 6 || got.HasPrev {
		t.Fatalf("first move in the new room = %+v, want no echo across rooms", got)
	}
	// An older server without the extension gets the plain input packet.
	link.toServer = nil
	send(protocol.EncodeWelcome(protocol.Welcome{RoomID: 9, PeerID: 2, TickRate: 30}))
	first := step(protocol.Input{MoveX: 1})
	second := step(protocol.Input{MoveX: 1})
	if first.Seq != 7 || second.Seq != 8 || second.HasPrev {
		t.Fatalf("legacy server got %+v then %+v, want plain inputs without echo", first, second)
	}
}

// predictionRun drives a real hub World and a Session over a lagLink for the scripted walk and returns, per client input, how far the predicted position was from the position the server actually gave the player once it applied that input, plus how far behind the newest received snapshot was.
type predictionRun struct {
	predErr   []float64 // |prediction after sending input n - server position after applying n|
	staleErr  []float64 // |newest received authoritative position - server position after applying n|
	firstMove float32   // predicted displacement one input after the first move key, before any snapshot could reflect it
	firstAuth float32   // authoritative displacement at that moment
	settled   float64   // |displayed - authoritative| after the player stopped and every input was acknowledged
	afterStop float64   // largest display error from half a second after release onward
	forward   float64   // farthest forward movement on screen after release
	rollback  float64   // farthest backward correction on screen after release
}

func runPrediction(t *testing.T, base, jitter time.Duration, seed uint64, dropEvery int, serverPhase time.Duration, snapshotEvery uint64) predictionRun {
	t.Helper()
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		t.Fatal(err)
	}
	w.SetRole(sim.RoleHub)
	if err := w.AddPlayer(2, "Wanderer", 0); err != nil {
		t.Fatal(err)
	}
	t0 := time.Unix(1_800_000_000, 0)
	link := &lagLink{now: t0, rng: rand.New(rand.NewPCG(seed, seed^0x9e37)), base: base, jitter: jitter}
	cli, srv := &lagEnd{l: link, client: true, dropEvery: dropEvery}, &lagEnd{l: link, dropEvery: dropEvery}
	sess := NewSession(cli, 1, Options{Room: "lag", Name: "Wanderer"})
	sess.clock = func() time.Time { return link.now }
	sess.joinSent = true
	_ = srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(protocol.Welcome{RoomID: 1, PeerID: 2, TickRate: sim.DefaultTickRate, Ext: []protocol.ExtField{{Tag: protocol.ExtTagInputRepeatOnInput}}}))

	tick := time.Second / sim.DefaultTickRate
	truth := map[uint32][2]float32{}
	type sent struct {
		seq          uint32
		px, pz       float32
		authX, authZ float32
	}
	var log []sent
	var run predictionRun
	var snap protocol.Snapshot
	var view protocol.Snapshot
	var startZ float32
	var stopX float32
	moveStart, turnAt, stopAt, end := 1*time.Second, 3*time.Second, 5*time.Second, 7*time.Second
	nextClient, nextServer := time.Duration(0), serverPhase
	for elapsed := time.Duration(0); elapsed < end; elapsed += time.Millisecond {
		link.now = t0.Add(elapsed)
		if elapsed >= nextServer {
			nextServer += tick
			for {
				pkt, ok := srv.Recv()
				if !ok {
					break
				}
				if len(pkt.Payload) > 0 && pkt.Payload[0] == protocol.MsgInput {
					if in, err := protocol.DecodeInput(pkt.Payload); err == nil {
						if in.HasPrev {
							w.ApplyInput(2, in.Prev.Input())
						}
						w.ApplyInput(2, in)
					}
				}
			}
			w.Step()
			w.FillSnapshot(&snap)
			if payload, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagInputAck); ok {
				if ack, ok := protocol.InputAckFor(payload, 2); ok {
					for _, p := range snap.Players {
						if p.PeerID == 2 {
							truth[ack.Seq] = [2]float32{p.X, p.Z}
						}
					}
				}
			}
			if snap.Tick%snapshotEvery == 0 {
				_ = srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(snap))
			}
		}
		if elapsed >= nextClient {
			nextClient += tick
			var in protocol.Input
			switch {
			case elapsed >= stopAt:
			case elapsed >= turnAt:
				in.MoveX = 1
			case elapsed >= moveStart:
				in.MoveZ = 1
			}
			if err := sess.Step(in); err != nil {
				t.Fatal(err)
			}
			if !sess.hasSnapshot {
				continue
			}
			sess.mu.Lock()
			auth := sess.ring[sess.curIdx]
			px, pz, active := sess.pred.predX, sess.pred.predZ, sess.pred.active
			seq := sess.seq
			sess.mu.Unlock()
			var ax, az float32
			for _, p := range auth.Players {
				if p.PeerID == 2 {
					ax, az = p.X, p.Z
				}
			}
			if elapsed < moveStart {
				startZ = az
			}
			if elapsed >= moveStart && elapsed < moveStart+tick {
				if !active {
					t.Fatal("prediction is not active after a second of acknowledged inputs")
				}
				run.firstMove = pz - startZ
				run.firstAuth = az - startZ
			}
			if active && elapsed >= moveStart && elapsed < stopAt {
				log = append(log, sent{seq: seq, px: px, pz: pz, authX: ax, authZ: az})
			}
			if elapsed >= stopAt {
				if !sess.InterpolatedSnapshotInto(&view, link.now) || len(view.Players) != 1 || len(snap.Players) != 1 {
					t.Fatal("missing player after release")
				}
				drawn, server := view.Players[0], snap.Players[0]
				if elapsed < stopAt+tick {
					stopX = drawn.X
				}
				run.forward = max(run.forward, float64(drawn.X-stopX))
				run.rollback = max(run.rollback, float64(stopX-drawn.X))
				if elapsed >= stopAt+500*time.Millisecond {
					run.afterStop = max(run.afterStop, math.Hypot(float64(drawn.X-server.X), float64(drawn.Z-server.Z)))
				}
			}
		}
	}
	for _, s := range log {
		tp, ok := truth[s.seq]
		if !ok {
			continue // merged into a later input on the server and never acknowledged by itself
		}
		run.predErr = append(run.predErr, math.Hypot(float64(s.px-tp[0]), float64(s.pz-tp[1])))
		run.staleErr = append(run.staleErr, math.Hypot(float64(s.authX-tp[0]), float64(s.authZ-tp[1])))
	}
	if !sess.InterpolatedSnapshotInto(&view, link.now) {
		t.Fatal("no snapshot at the end of the run")
	}
	sess.mu.Lock()
	auth := sess.ring[sess.curIdx]
	sess.mu.Unlock()
	for i, p := range view.Players {
		if p.PeerID == 2 {
			a := auth.Players[i]
			run.settled = math.Hypot(float64(p.X-a.X), float64(p.Z-a.Z))
		}
	}
	return run
}

func percentile(v []float64, q float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[min(len(s)-1, int(q*float64(len(s))))]
}

// TestPredictionTracksServerUnder150msRTT walks the local player through a turn against a real hub World over a simulated 150 ms round trip (75 ms each way) with and without ±20 ms jitter. The predicted position must react on the very input that starts the move, stay within a few centimeters of where the server actually puts the player (versus about a meter of lag for the newest snapshot), and converge to the authoritative position once the player stops.
func TestPredictionTracksServerUnder150msRTT(t *testing.T) {
	for _, tc := range []struct {
		name      string
		jitter    time.Duration
		dropEvery int
		p95       float64
	}{
		{"steady", 0, 0, 0.05},
		// ±20 ms jitter on a 33 ms tick can deliver two consecutive moves together.
		{"jitter", 20 * time.Millisecond, 0, 0.8},
		{"jitter-and-loss", 20 * time.Millisecond, 10, 0.8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := runPrediction(t, 75*time.Millisecond, tc.jitter, 7, tc.dropEvery, 10*time.Millisecond, 1)
			t.Logf("maximum display error from 500 ms after release: %.3f m", run.afterStop)
			if run.afterStop > 0.05 {
				t.Fatalf("still %.3f m from the server after release", run.afterStop)
			}
			if run.firstMove < 0.1 || run.firstAuth != 0 {
				t.Fatalf("first move input: predicted %.3f m, authoritative %.3f m; want an immediate predicted step while the server has not seen it", run.firstMove, run.firstAuth)
			}
			if len(run.predErr) < 60 {
				t.Fatalf("only %d acknowledged inputs compared", len(run.predErr))
			}
			pe, se := percentile(run.predErr, 0.95), percentile(run.staleErr, 0.5)
			t.Logf("prediction error p50 %.3f p95 %.3f m; newest snapshot lag p50 %.3f m; settled %.4f m", percentile(run.predErr, 0.5), pe, se, run.settled)
			if pe > tc.p95 {
				t.Fatalf("prediction error p95 %.3f m, want <= %.2f", pe, tc.p95)
			}
			if se < 0.6 {
				t.Fatalf("newest snapshot lag %.3f m: the simulated latency is not exercising prediction", se)
			}
			if run.settled > 0.01 {
				t.Fatalf("displayed position %.4f m from the authoritative one after stopping", run.settled)
			}
		})
	}
}

func TestPredictionReleaseAcrossNetworkTimings(t *testing.T) {
	// Check both full-rate snapshots and the 10 Hz cadence of crowded hubs. Vary the phase so bursts can straddle either side of a simulation tick.
	for _, tc := range []struct {
		every                 uint64
		seeds                 int
		varyPhase             bool
		maxError, maxRollback float64
	}{
		{1, 50, false, 0.4, 0.65},
		{1, 60, true, 0.4, 0.65},
		{3, 60, true, 0.6, 0.85},
	} {
		for _, dropEvery := range []int{0, 10} {
			var movement, forward, rollback []float64
			for seed := uint64(1); seed <= uint64(tc.seeds); seed++ {
				phase := 10 * time.Millisecond
				if tc.varyPhase {
					phase = time.Duration(seed%33) * time.Millisecond
				}
				run := runPrediction(t, 75*time.Millisecond, 20*time.Millisecond, seed, dropEvery, phase, tc.every)
				if run.afterStop > 0.05 || run.settled > 0.01 || len(run.predErr) < 60 {
					t.Fatalf("every=%d phase=%v dropEvery=%d seed=%d: after 500 ms %.3f m, settled %.3f m, samples %d", tc.every, phase, dropEvery, seed, run.afterStop, run.settled, len(run.predErr))
				}
				movement = append(movement, run.predErr...)
				forward = append(forward, run.forward)
				rollback = append(rollback, run.rollback)
			}
			err, advance, back := percentile(movement, .95), percentile(forward, .95), percentile(rollback, .95)
			t.Logf("every=%d varyPhase=%v dropEvery=%d p95 movement error %.3f m, forward after release %.3f m, rollback %.3f m", tc.every, tc.varyPhase, dropEvery, err, advance, back)
			if err > tc.maxError || advance > 0.05 || back > tc.maxRollback {
				t.Fatal("excessive prediction error or movement after release")
			}
		}
	}
}

// TestPredictionReconcileBlendsCorrections checks that a server correction is blended over correctionTau rather than snapped, and that a teleport-sized correction snaps.
func TestPredictionReconcileBlendsCorrections(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	dt := float32(1.0 / 30)
	var p predictor
	p.reconcile(protocol.InputAck{Seq: 0, Speed: 6}, 0, 0, t0)
	for i := uint32(1); i <= 5; i++ {
		p.push(i, 0, 1, dt, t0)
	}
	if _, z := p.display(t0.Add(time.Second)); math.Abs(float64(z)-1.0) > 1e-4 {
		t.Fatalf("five inputs at 6 m/s predicted z=%.4f, want 1.0", z)
	}
	// The server only moved the player half as far (say it was slowed): the drawn position must not jump.
	now := t0.Add(time.Second)
	_, bz := p.display(now)
	p.reconcile(protocol.InputAck{Seq: 2, Speed: 6}, 0, 0.2, now)
	_, az := p.display(now)
	if math.Abs(float64(az-bz)) > 1e-4 {
		t.Fatalf("correction snapped the player from z=%.4f to %.4f", bz, az)
	}
	_, later := p.display(now.Add(time.Second))
	if math.Abs(float64(later)-0.8) > 1e-3 {
		t.Fatalf("corrected position z=%.4f after the blend, want 0.8 (0.2 + 3 pending inputs)", later)
	}
	// A teleport snaps.
	p.reconcile(protocol.InputAck{Seq: 5, Speed: 6}, 100, 100, now)
	if x, z := p.display(now); x != 100 || z != 100 {
		t.Fatalf("teleport drawn at (%.2f, %.2f), want (100, 100)", x, z)
	}
	// Sequence numbers wrap.
	p.reset()
	p.reconcile(protocol.InputAck{Seq: math.MaxUint32 - 1, Speed: 6}, 0, 0, now)
	p.push(math.MaxUint32, 0, 1, dt, now)
	p.push(0, 0, 1, dt, now)
	p.push(1, 0, 1, dt, now)
	p.reconcile(protocol.InputAck{Seq: 0, Speed: 6}, 0, 0.4, now.Add(time.Second))
	if p.n != 1 || p.moves[p.head].seq != 1 {
		t.Fatalf("after acknowledging seq 0 across the wrap, %d pending (head seq %d), want only seq 1", p.n, p.moves[p.head].seq)
	}
}

// TestInterpolationRendersBehindServerTime feeds snapshots with jittered arrival and checks that remote entities are drawn at InterpolationDelay behind the newest server time, blended between the buffered snapshots, without freezing when one snapshot is lost.
func TestInterpolationRendersBehindServerTime(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	tick := time.Second / 30
	var b interpBuffer
	jitter := []time.Duration{0, 12, -8, 15, 3, -10, 7, 0, 14, -5}
	for i := range 10 {
		if i == 6 {
			continue // lost snapshot
		}
		tk := uint64(100 + i)
		recv := t0.Add(time.Duration(i)*tick + 60*time.Millisecond + jitter[i]*time.Millisecond)
		b.record(&protocol.Snapshot{Tick: tk, Players: []protocol.PlayerSnapshot{{PeerID: 9, X: float32(tk)}}}, recv, tick)
	}
	// The fastest delivery was snapshot 5 (60 - 10 ms); at its tick + 100 ms the render time is exactly its server time.
	fastest := t0.Add(5*tick + 50*time.Millisecond)
	for _, c := range []struct {
		at   time.Duration
		want float32
	}{
		{0, 105},
		{tick / 2, 105.5},
		{tick + tick/2, 106.5}, // tick 106 was lost: blended between 105 and 107
		{3 * tick, 108},
		{time.Hour, 109}, // never extrapolates past the newest snapshot
	} {
		a, bb, alpha, ok := b.bracket(fastest.Add(InterpolationDelay+c.at), tick)
		if !ok {
			t.Fatal("no frames")
		}
		got, _ := blend(a.players, bb.players, 9, alpha)
		// The clock estimate drifts by under a millisecond toward the later deliveries after the fastest one.
		if math.Abs(float64(got.x-c.want)) > 0.05 {
			t.Fatalf("at +%v drew x=%.3f, want %.1f", c.at, got.x, c.want)
		}
	}
}
