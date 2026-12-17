package sim

import (
	"testing"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/world"
)

// benchWorld — партия через час после начала войны (без ИИ), готовая к замерам.
func benchWorld(b *testing.B) *World {
	b.Helper()
	cat, err := data.Load("")
	if err != nil {
		b.Fatal(err)
	}
	m, err := world.Load()
	if err != nil {
		b.Fatal(err)
	}
	w := New(cat, m, false)
	w.rng.Seed(1)
	for w.Time < cat.Rules.PrepMinutes+60 {
		w.Step(1)
	}
	return w
}

// BenchmarkStep — один шаг симуляции (игровая минута).
func BenchmarkStep(b *testing.B) {
	w := benchWorld(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.Step(1)
	}
}

// BenchmarkBuildView — представление стороны (строится для каждого игрока несколько раз в секунду).
func BenchmarkBuildView(b *testing.B) {
	w := benchWorld(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.BuildView(i%2, 0)
	}
}
