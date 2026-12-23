package ai

import (
	"testing"

	"github.com/exrise/droneebla/internal/data"
)

// Оценка направления по итогам боёв: потеря тайлов — «проигрываем», захват при малом давлении — «выигрываем».
func TestDirAssess(t *testing.T) {
	w := newWorld(t)
	a := New(w.Catalog(), data.UA)
	v := w.BuildView(data.UA, 0)
	v.Front[2].Tiles = 40
	v.Front[2].Men = 100
	a.netHist[2] = []float64{-2, -2}
	if got := a.dirAssess(v, 2, 0.1); got != assessLosing {
		t.Fatalf("ожидалось «проигрываем», получено %d", got)
	}
	a.netHist[2] = []float64{2, 2}
	if got := a.dirAssess(v, 2, 0.05); got != assessWinning {
		t.Fatalf("ожидалось «выигрываем», получено %d", got)
	}
	a.netHist[2] = []float64{1, 0}
	if got := a.dirAssess(v, 2, 0.1); got != assessEven {
		t.Fatalf("ожидалось «равно», получено %d", got)
	}
}
