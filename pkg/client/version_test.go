package client_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

// Every Join a session sends announces this build's protocol version and the configured display locale.
func TestSessionJoinAnnouncesVersionAndLocale(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Name: "Linguist", Locale: "en"})
	defer sess.Close()
	if err := sess.Step(protocol.Input{}); err != nil {
		t.Fatal(err)
	}
	pkt, ok := srv.Recv()
	if !ok {
		t.Fatal("no Join")
	}
	join, err := protocol.DecodeJoin(pkt.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if v := protocol.JoinClientVersion(join); v != protocol.ProtocolVersion {
		t.Fatalf("version = %d, want %d", v, protocol.ProtocolVersion)
	}
	if l := protocol.JoinLocale(join); l != protocol.LocaleEN {
		t.Fatalf("locale = %q", l)
	}
}
