package sfx

import "testing"

func BenchmarkSynthHubBGM(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		_ = synthHubBGM()
	}
}

func BenchmarkSynthDungeonBGM(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		_ = synthDungeonBGM()
	}
}
