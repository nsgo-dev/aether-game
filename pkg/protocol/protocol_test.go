package protocol_test

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestJoinRoundTrip(t *testing.T) {
	want := protocol.Join{Room: "spire-01", Name: "Lumine", Class: 2}
	got, err := protocol.DecodeJoin(protocol.EncodeJoin(want))
	if err != nil {
		t.Fatalf("DecodeJoin error: %v", err)
	}
	if got != want {
		t.Fatalf("DecodeJoin = %+v, want %+v", got, want)
	}
}

func TestWelcomeRoundTrip(t *testing.T) {
	want := protocol.Welcome{RoomID: 42, PeerID: netplay.PeerID(7), TickRate: 30, ArenaRadius: 18.5}
	got, err := protocol.DecodeWelcome(protocol.EncodeWelcome(want))
	if err != nil {
		t.Fatalf("DecodeWelcome error: %v", err)
	}
	if got != want {
		t.Fatalf("DecodeWelcome = %+v, want %+v", got, want)
	}
}

func TestInputRoundTripAndRejectNaN(t *testing.T) {
	want := protocol.Input{
		Seq:        99,
		MoveX:      -0.5,
		MoveZ:      1.0,
		Yaw:        1.25,
		TargetID:   1,
		AllyTarget: 3,
		CastSlot:   2,
		Flags:      protocol.InputFlagTabTarget | protocol.InputFlagRestart,
	}
	got, err := protocol.DecodeInput(protocol.EncodeInput(want))
	if err != nil {
		t.Fatalf("DecodeInput error: %v", err)
	}
	if got != want {
		t.Fatalf("DecodeInput = %+v, want %+v", got, want)
	}

	bad := protocol.EncodeInput(protocol.Input{MoveX: float32(math.NaN())})
	if _, err := protocol.DecodeInput(bad); !errors.Is(err, protocol.ErrInvalidFloat) {
		t.Fatalf("NaN input error = %v, want ErrInvalidFloat", err)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	want := protocol.Snapshot{
		RoomID:         7,
		Tick:           1234,
		EncounterState: protocol.EncounterActive,
		EncounterSec:   41.5,
		Boss: protocol.BossSnapshot{
			EntityID:          1,
			X:                 1.5,
			Y:                 0,
			Z:                 -3.25,
			Yaw:               0.75,
			HP:                840,
			MaxHP:             1800,
			TargetPeer:        2,
			Phase:             2,
			Flags:             protocol.BossFlagInterruptible | protocol.BossFlagExposed,
			CastName:          "Void Bolt",
			CastProgress:      0.6,
			TelegraphKind:     protocol.TelegraphStack,
			TelegraphX:        2.0,
			TelegraphZ:        -2.0,
			TelegraphRadius:   4.2,
			TelegraphProgress: 0.6,
		},
		Players: []protocol.PlayerSnapshot{
			{
				PeerID:       2,
				Name:         "Vanguard",
				Class:        0,
				X:            -4.0,
				Y:            0,
				Z:            5.0,
				Yaw:          -0.5,
				HP:           310,
				MaxHP:        360,
				Mana:         85,
				MaxMana:      100,
				TargetID:     1,
				AllyTarget:   3,
				CastingSlot:  1,
				CastProgress: 0.4,
				Cooldowns:    [4]float32{0.5, 2.0, 0, 1.25},
				Threat:       420,
				DamageDone:   510,
				HealingDone:  120,
				Flags:        protocol.PlayerFlagShielded | protocol.PlayerFlagCursed | protocol.PlayerFlagBot,
			},
		},
		Events: []protocol.CombatEvent{
			{
				ID:         11,
				Kind:       protocol.EventInterrupt,
				SourcePeer: 2,
				TargetID:   1,
				FromX:      -4.0,
				FromZ:      5.0,
				ToX:        1.5,
				ToZ:        -3.25,
				Value:      18,
				Label:      "Disrupt Bash",
			},
		},
	}

	got, err := protocol.DecodeSnapshot(protocol.EncodeSnapshot(want))
	if err != nil {
		t.Fatalf("DecodeSnapshot error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DecodeSnapshot = %+v, want %+v", got, want)
	}
}
