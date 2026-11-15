package sim

import (
	"testing"

	"github.com/exrise/droneebla/internal/data"
)

// Неизменившийся слой отдаётся тем же срезом, изменившийся — новым, а прежнее представление не портится.
func TestViewLayersShared(t *testing.T) {
	w := newTestWorld(t)
	v1 := w.BuildView(data.UA, 0)
	v2 := w.BuildView(data.UA, 0)
	if &v1.Owner[0] != &v2.Owner[0] || &v1.Fort[0] != &v2.Fort[0] {
		t.Fatal("неизменившиеся слои должны делиться между представлениями")
	}
	tile := -1
	for i := range w.Owner {
		if w.OwnerSide(i) == data.UA && w.Fort[i] == 0 {
			tile = i
			break
		}
	}
	before := v1.Owner[tile]
	w.Owner[tile] = uint8(data.RU + 1)
	v3 := w.BuildView(data.UA, 0)
	if v3.Owner[tile] != uint8(data.RU+1) {
		t.Fatal("новое представление не видит смену владельца")
	}
	if v1.Owner[tile] != before || &v1.Owner[0] == &v3.Owner[0] {
		t.Fatal("изменение слоя испортило уже выданное представление")
	}
	if &v1.Fort[0] != &v3.Fort[0] {
		t.Fatal("слой укреплений не менялся — срез должен остаться прежним")
	}
	o := w.BuildView(data.RU, 0)
	if &o.Fog[0] == &v3.Fog[0] {
		t.Fatal("у сторон должны быть свои слои тумана")
	}
}
