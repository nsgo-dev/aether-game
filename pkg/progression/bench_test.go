package progression_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/progression"
)

func BenchmarkProfileStatBonuses(b *testing.B) {
	bundle, err := data.Load()
	if err != nil {
		b.Fatal(err)
	}
	p, err := progression.NewProfile(bundle, "BenchHero", 0)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = p.StatBonuses()
	}
}

func BenchmarkProfileEvaluateAchievements(b *testing.B) {
	bundle, err := data.Load()
	if err != nil {
		b.Fatal(err)
	}
	p, err := progression.NewProfile(bundle, "BenchHero", 0)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = p.EvaluateAchievements()
	}
}
