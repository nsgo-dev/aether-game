package server_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func localPlayer(s *client.Session) (protocol.PlayerSnapshot, bool) {
	snap, ok := s.Snapshot()
	if !ok {
		return protocol.PlayerSnapshot{}, false
	}
	for _, p := range snap.Players {
		if p.PeerID == s.PeerID() {
			return p, true
		}
	}
	return protocol.PlayerSnapshot{}, false
}

func partyMembers(s *client.Session) []string {
	prof, ok := s.Profile()
	if !ok || prof.Party == nil {
		return nil
	}
	var names []string
	for _, m := range prof.Party.Members {
		names = append(names, m.Name)
	}
	return names
}

// A party member whose connection drops in an instance and who rejoins within the seat hold (here 4 minutes on the server clock, under the 5-minute DefaultSeatHold) lands in the same instance room, still in the party, with the HP, mana and cooldowns it left with and the encounter still running rather than restarted.
func TestRejoinWithinFiveMinutesResumesInstancePartyHPAndCooldowns(t *testing.T) {
	if server.DefaultSeatHold < 5*time.Minute {
		t.Fatalf("DefaultSeatHold = %v, want at least 5 minutes", server.DefaultSeatHold)
	}
	clock := newTestClock()
	_, lb := startTestServer(t, server.Config{EmptyTimeout: time.Hour, Now: clock.Now})
	amberTr := lb.Dial()
	amber := client.NewSession(amberTr, lb.LocalID(), client.Options{Name: "Amber", Class: 0})
	bennett := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Bennett", Class: 1})
	defer amber.Close()
	defer bennett.Close()
	stepUntil(t, "both seated", func() bool { return amber.HasSnapshot() && bennett.HasSnapshot() }, amber, bennett)
	hub := amber.RoomID()
	formParty(t, amber, bennett, "Amber", "Bennett", amber, bennett)

	if err := amber.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: 0}); err != nil {
		t.Fatal(err)
	}
	var instance uint64
	stepUntil(t, "party seated in its instance and the run started", func() bool {
		instance = amber.RoomID()
		snap, ok := amber.Snapshot()
		return ok && instance != hub && bennett.RoomID() == instance && snap.Zone == protocol.ZoneDungeon && snap.EncounterSec > 0
	}, amber, bennett)

	// Aegis Ward (Vanguard slot 3, 8 s cooldown) puts a cooldown on the hero that a fresh login would not have.
	stepUntil(t, "aegis ward on cooldown", func() bool {
		// The per-connection input limit refills from the server clock, which this test freezes; advancing it one tick per input keeps amber at the one-Input-per-tick pace of a real client, so the cast is not dropped as an input flood.
		clock.Advance(time.Second / time.Duration(sim.DefaultTickRate))
		_ = amber.Step(protocol.Input{CastSlot: 3})
		p, ok := localPlayer(amber)
		return ok && p.Cooldowns[2] > 1
	}, bennett)
	before, _ := localPlayer(amber)
	beforeSnap, _ := amber.Snapshot()
	if !slices.Contains(partyMembers(amber), "Bennett") {
		t.Fatalf("party before the drop = %v, want Bennett listed", partyMembers(amber))
	}
	tag := amber.Room()

	lb.Disconnect(amberTr.LocalID())
	stepUntil(t, "amber gone from the instance", func() bool {
		snap, ok := bennett.Snapshot()
		if !ok {
			return false
		}
		return !slices.ContainsFunc(snap.Players, func(p protocol.PlayerSnapshot) bool { return p.Name == "Amber" })
	}, bennett)
	clock.Advance(4 * time.Minute)

	back := client.NewSession(lb.Dial(), lb.LocalID(), client.Options{Name: "Amber", Class: 0, Room: tag})
	defer back.Close()
	var lastRetry time.Time
	stepUntil(t, "amber back in the same instance", func() bool {
		if rej, ok := back.JoinRejected(); ok {
			if rej.Code != protocol.JoinRejectNameOnline {
				t.Fatalf("rejoin rejected: %+v", rej)
			}
			if time.Since(lastRetry) > 100*time.Millisecond {
				lastRetry = time.Now()
				back.RetryJoin()
			}
		}
		_, ok := localPlayer(back)
		return ok && back.RoomID() == instance
	}, back, bennett)

	after, _ := localPlayer(back)
	if after.MaxHP != before.MaxHP || after.HP != before.HP {
		t.Fatalf("HP after rejoin = %d/%d, want the %d/%d the hero left with", after.HP, after.MaxHP, before.HP, before.MaxHP)
	}
	if after.Mana > before.Mana+after.MaxMana/4 {
		t.Fatalf("mana after rejoin = %d, it left with %d of %d: the carried pool was replaced by a fresh one", after.Mana, before.Mana, after.MaxMana)
	}
	if after.Cooldowns[2] <= 0 {
		t.Fatalf("aegis ward cooldown after rejoin = %.2f, want the carried cooldown (was %.2f)", after.Cooldowns[2], before.Cooldowns[2])
	}
	snap, _ := back.Snapshot()
	if snap.EncounterSec < beforeSnap.EncounterSec || snap.EncounterIndex != beforeSnap.EncounterIndex || snap.Zone != protocol.ZoneDungeon {
		t.Fatalf("instance progress after rejoin: wing %d at %.1fs, want wing %d at %.1fs or later", snap.EncounterIndex, snap.EncounterSec, beforeSnap.EncounterIndex, beforeSnap.EncounterSec)
	}
	stepUntil(t, "party restored on the rejoined profile", func() bool {
		return slices.Contains(partyMembers(back), "Bennett")
	}, back, bennett)
}

// Join rejections carry a specific reason code for banned characters, empty names and Join packets from another protocol version, so the client shows a localized message instead of a generic refusal.
func TestJoinRejectCodesForBanInvalidNameAndVersionMismatch(t *testing.T) {
	ops := sim.NewLiveOpsHub()
	_, lb := startTestServer(t, server.Config{Ops: ops})
	ops.BanPlayer("封禁者", "测试封禁", 60)
	if _, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "ban-room", "封禁者"); rej == nil || rej.Code != protocol.JoinRejectBanned {
		t.Fatalf("banned join = %+v, want JoinRejectBanned", rej)
	}
	if _, rej := rawJoin(t, lb.Dial(), lb.LocalID(), "name-room", "   "); rej == nil || rej.Code != protocol.JoinRejectInvalidName {
		t.Fatalf("empty-name join = %+v, want JoinRejectInvalidName", rej)
	}

	tr := lb.Dial()
	// A Join from a client with a different wire format: the message byte matches but the body does not decode.
	if err := tr.Send(lb.LocalID(), netplay.ChannelReliableOrdered, []byte{protocol.MsgJoin, 0xff, 0xff, 0xff}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pkt, ok := tr.Recv()
		if !ok {
			time.Sleep(2 * time.Millisecond)
			continue
		}
		if len(pkt.Payload) > 0 && pkt.Payload[0] == protocol.MsgJoinReject {
			rej, err := protocol.DecodeJoinReject(pkt.Payload)
			if err != nil || rej.Code != protocol.JoinRejectVersionMismatch {
				t.Fatalf("undecodable join reject = %+v, %v; want JoinRejectVersionMismatch", rej, err)
			}
			return
		}
	}
	t.Fatal("an undecodable Join got no reject")
}
