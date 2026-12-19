package main

import (
	"math"
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
)

func benchHubSnapshot(b *testing.B) (protocol.Snapshot, netplay.PeerID) {
	b.Helper()
	w, err := sim.NewWorld(1, sim.DefaultTickRate)
	if err != nil {
		b.Fatal(err)
	}
	w.SetStartInHub(true)
	w.SetFillBots(true)
	peer := netplay.PeerID(1)
	if err := w.AddPlayer(peer, "星澜", 0); err != nil {
		b.Fatal(err)
	}
	w.Step()
	return w.Snapshot(), peer
}

func BenchmarkBuildWorldPlates(b *testing.B) {
	snap, peer := benchHubSnapshot(b)
	terrain := world.OverworldTerrain()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = buildWorldPlates(snap, peer, terrain)
	}
}

func BenchmarkBuildWorldPlatesInto(b *testing.B) {
	snap, peer := benchHubSnapshot(b)
	terrain := world.OverworldTerrain()
	var buf []worldPlate
	buf = buildWorldPlatesInto(buf, snap, peer, terrain)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		buf = buildWorldPlatesInto(buf, snap, peer, terrain)
	}
}

func BenchmarkBuildMinimapSnapshot(b *testing.B) {
	snap, peer := benchHubSnapshot(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = buildMinimapSnapshot(snap, peer, 0, 0.35)
	}
}

func TestFastTransformMatricesMatchMath3D(t *testing.T) {
	assertMat := func(name string, got, want math3d.Mat4) {
		t.Helper()
		for i := range 16 {
			if math.Abs(float64(got[i]-want[i])) > 1e-5 {
				t.Fatalf("%s[%d] = %g, want %g\ngot = %v\nwant = %v", name, i, got[i], want[i], got, want)
			}
		}
	}
	assertMat("translateScaleMat4",
		translateScaleMat4(3.5, -1.2, 8.0, 2.0, 0.5, 4.0),
		math3d.Translate(math3d.Vec3{X: 3.5, Y: -1.2, Z: 8.0}).Mul(math3d.Scale(math3d.Vec3{X: 2.0, Y: 0.5, Z: 4.0})),
	)
	assertMat("trsYMat4",
		trsYMat4(-4.2, 1.5, 9.1, 1.23, 0.8, 1.4, 0.9),
		math3d.Translate(math3d.Vec3{X: -4.2, Y: 1.5, Z: 9.1}).Mul(math3d.RotateY(1.23)).Mul(math3d.Scale(math3d.Vec3{X: 0.8, Y: 1.4, Z: 0.9})),
	)
	assertMat("groundRingMat4(spin=0)",
		groundRingMat4(2.1, 0.12, -6.3, 1.45, 0),
		math3d.Translate(math3d.Vec3{X: 2.1, Y: 0.12, Z: -6.3}).Mul(math3d.RotateX(math.Pi/2)).Mul(math3d.Scale(math3d.Vec3{X: 1.45, Y: 1.45, Z: 1})),
	)
	assertMat("groundRingMat4(spin!=0)",
		groundRingMat4(2.1, 0.12, -6.3, 1.45, 2.34),
		math3d.Translate(math3d.Vec3{X: 2.1, Y: 0.12, Z: -6.3}).Mul(math3d.RotateX(math.Pi/2)).Mul(math3d.RotateZ(2.34)).Mul(math3d.Scale(math3d.Vec3{X: 1.45, Y: 1.45, Z: 1})),
	)
}

func BenchmarkBuildMinimapSnapshotInto(b *testing.B) {
	snap, peer := benchHubSnapshot(b)
	var ms minimapSnapshot
	buildMinimapSnapshotInto(&ms, snap, peer, 0, 0.35)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		buildMinimapSnapshotInto(&ms, snap, peer, 0, 0.35)
	}
}
