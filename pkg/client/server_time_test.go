package client_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// TestSessionLearnsServerOffsetFromWelcome checks the session derives the server clock offset from the Welcome's server time, and reports none for a Welcome from an older server.
func TestSessionLearnsServerOffsetFromWelcome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ahead  time.Duration
		hasExt bool
	}{
		{"server ahead by an hour", time.Hour, true},
		{"older server without the field", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
			srv := hub.AddPeer(1)
			cli := hub.AddPeer(2)
			sess := client.NewSession(cli, 1, client.Options{Room: "clock", Name: "Watch"})
			defer sess.Close()
			if err := sess.Step(protocol.Input{}); err != nil {
				t.Fatal(err)
			}
			if _, ok := sess.ServerOffset(); ok {
				t.Fatal("no offset is known before the Welcome")
			}
			w := protocol.Welcome{RoomID: 1, PeerID: 2, TickRate: 30, ArenaRadius: 18}
			if tc.hasExt {
				w.Ext = []protocol.ExtField{{Tag: protocol.ExtTagServerTime, Data: protocol.AppendServerTime(nil, time.Now().Add(tc.ahead).UnixMilli())}}
			}
			if err := srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(w)); err != nil {
				t.Fatal(err)
			}
			sess.Poll()
			off, ok := sess.ServerOffset()
			if ok != tc.hasExt {
				t.Fatalf("offset known = %v, want %v", ok, tc.hasExt)
			}
			if d := off - tc.ahead; d < -2*time.Second || d > 2*time.Second {
				t.Fatalf("offset = %v, want about %v", off, tc.ahead)
			}
			if d := sess.ServerNow().Sub(time.Now().Add(tc.ahead)); d < -2*time.Second || d > 2*time.Second {
				t.Fatalf("ServerNow is %v off the server clock", d)
			}
		})
	}
}
