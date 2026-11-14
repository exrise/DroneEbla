package ai

import (
	"testing"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
)

// Наступление запрещается там, где мы проигрываем, и когда нет снарядов.
func TestSafePosture(t *testing.T) {
	w := newWorld(t)
	a := New(w.Catalog(), data.UA)
	v := w.BuildView(data.UA, 0)
	v.Res[data.ResAmmo] = 100
	if got := a.safePosture(v, 2, sim.PostureOffense); got != sim.PostureOffense {
		t.Fatalf("без причин наступление должно остаться: %d", got)
	}
	a.assess[2] = assessLosing
	if got := a.safePosture(v, 2, sim.PostureOffense); got != sim.PostureActive {
		t.Fatalf("при «проигрываем» наступление должно сняться: %d", got)
	}
	a.assess[2] = assessEven
	v.Res[data.ResAmmo] = 0
	if got := a.safePosture(v, 2, sim.PostureOffense); got != sim.PostureActive {
		t.Fatalf("без снарядов наступление должно сняться: %d", got)
	}
	if len(a.failed) != 2 {
		t.Fatalf("отказы: %v", a.failed)
	}
	if got := a.safePosture(v, 2, sim.PostureDefense); got != sim.PostureDefense {
		t.Fatalf("оборона не трогается: %d", got)
	}
}

// Оценка направления по итогам боёв: потеря тайлов — «проигрываем», захват при малом давлении — «выигрываем».
func TestDirAssess(t *testing.T) {
	w := newWorld(t)
	a := New(w.Catalog(), data.UA)
	v := w.BuildView(data.UA, 0)
	v.Front[2].Tiles = 40
	v.Front[2].Men = 100
	a.netHist[2] = []float64{-2, -2}
	if got, _ := a.dirAssess(v, 2, 0.1); got != assessLosing {
		t.Fatalf("ожидалось «проигрываем», получено %d", got)
	}
	a.netHist[2] = []float64{2, 2}
	if got, _ := a.dirAssess(v, 2, 0.05); got != assessWinning {
		t.Fatalf("ожидалось «выигрываем», получено %d", got)
	}
	a.netHist[2] = []float64{1, 0}
	if got, _ := a.dirAssess(v, 2, 0.1); got != assessEven {
		t.Fatalf("ожидалось «равно», получено %d", got)
	}
}
