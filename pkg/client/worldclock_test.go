package client_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func TestSessionTracksTheServerWorldClock(t *testing.T) {
	hub := netplay.NewLoopbackHub(netplay.LoopbackConfig{})
	srv := hub.AddPeer(1)
	cli := hub.AddPeer(2)
	sess := client.NewSession(cli, 1, client.Options{Room: "sky", Name: "Watch"})
	defer sess.Close()
	if err := sess.Step(protocol.Input{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := sess.WorldClock(); ok {
		t.Fatal("no world clock is known before the Welcome")
	}
	dawn := protocol.WorldClockView{DayLengthSec: 600, Phase: 16384, Weather: []uint8{protocol.WeatherRain, protocol.WeatherSnow}}
	w := protocol.Welcome{RoomID: 1, PeerID: 2, TickRate: 30, ArenaRadius: 18, Ext: protocol.ExtSet(nil, protocol.ExtTagWorldClock, protocol.AppendWorldClock(nil, dawn))}
	if err := srv.Send(2, netplay.ChannelReliableOrdered, protocol.EncodeWelcome(w)); err != nil {
		t.Fatal(err)
	}
	sess.Poll()
	got, ok := sess.WorldClock()
	if !ok || got.Phase != dawn.Phase || got.BiomeWeather(1) != protocol.WeatherSnow {
		t.Fatalf("world clock after the Welcome = %+v (ok %v), want %+v", got, ok, dawn)
	}

	noon := protocol.WorldClockView{DayLengthSec: 600, Phase: 32768, Weather: []uint8{protocol.WeatherClear, protocol.WeatherSnow}}
	snap := protocol.Snapshot{RoomID: 1, Tick: 5, Zone: protocol.ZoneHub, Ext: protocol.ExtSet(nil, protocol.ExtTagWorldClock, protocol.AppendWorldClock(nil, noon))}
	if err := srv.Send(2, netplay.ChannelUnreliable, protocol.EncodeSnapshot(snap)); err != nil {
		t.Fatal(err)
	}
	sess.Poll()
	got, _ = sess.WorldClock()
	if got.Phase != noon.Phase || got.BiomeWeather(0) != protocol.WeatherClear {
		t.Fatalf("world clock after a snapshot = %+v, want %+v", got, noon)
	}
	if f, ok := sess.DayFraction(time.Now()); !ok || f < 0.5 || f > 0.51 {
		t.Fatalf("DayFraction right after noon = %v (ok %v)", f, ok)
	}
}

func TestAdvanceDayFractionWrapsAtMidnight(t *testing.T) {
	v := protocol.WorldClockView{DayLengthSec: 100, Phase: 65000}
	if f := client.AdvanceDayFraction(v, 0); f < 0.99 || f >= 1 {
		t.Fatalf("phase 65000/65536 = %v", f)
	}
	if f := client.AdvanceDayFraction(v, 5*time.Second); f < 0.04 || f > 0.05 {
		t.Fatalf("5 s past 23:51 of a 100 s day = %v, want just past midnight", f)
	}
	if f := client.AdvanceDayFraction(v, -time.Hour); f < 0.99 {
		t.Fatalf("negative elapsed time must not move the clock back, got %v", f)
	}
}
