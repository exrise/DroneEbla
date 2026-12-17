package ui

import (
	"testing"
	"time"

	"github.com/exrise/droneebla/internal/sim"
)

func TestShotWall(t *testing.T) {
	// Тор: 12 с игрового времени на ×8 — слишком быстро, чтобы увидеть, поэтому подтягивается до минимума.
	if w := shotWall(0.2, 5, 1.0); w != shotMinSec {
		t.Fatalf("быстрый перехват должен рисоваться не короче %.1f с, а %.2f", shotMinSec, w)
	}
	if w := shotWall(10, 1, 1.0); w != shotMaxSec {
		t.Fatalf("медленный перехват должен укладываться в %.1f с, а %.2f", shotMaxSec, w)
	}
	if w := shotWall(1, 0, 1.0); w <= 0 {
		t.Fatal("на паузе длительность должна быть положительной")
	}
}

func shotView(shots ...sim.ShotView) *sim.View {
	return &sim.View{Speed: 1, Time: 100, Shots: shots}
}

// Завершённый выстрел, который сим ещё держит в представлении, не должен запускаться заново.
func TestShotPlaysOnce(t *testing.T) {
	var f shotFx
	now := time.Unix(1000, 0)
	sv := sim.ShotView{ID: 1, Dur: 0.1, T0: 100, Done: true, Hit: true}
	dead := false
	for i := 0; i < 100; i++ { // 10 с реального времени
		f.update(shotView(sv), now, 1)
		if a := f.anims[1]; a != nil {
			if _, _, _, ok := a.phase(f.clock); !ok {
				dead = true
			}
		}
		now = now.Add(100 * time.Millisecond)
	}
	if !dead {
		t.Fatal("анимация должна закончиться")
	}
	if _, _, _, ok := f.anims[1].phase(f.clock); ok {
		t.Fatal("завершённый выстрел не должен проигрываться снова, пока он виден в представлении")
	}
}

func TestShotPausedClockStops(t *testing.T) {
	var f shotFx
	now := time.Unix(1000, 0)
	v := shotView(sim.ShotView{ID: 1, Dur: 0.1, T0: 100})
	f.update(v, now, 1)
	v.Paused = true
	c := f.clock
	for i := 0; i < 20; i++ {
		now = now.Add(100 * time.Millisecond)
		f.update(v, now, 1)
	}
	if f.clock != c {
		t.Fatalf("на паузе часы эффектов стоят: %.2f → %.2f", c, f.clock)
	}
	if _, _, _, ok := f.anims[1].phase(f.clock); !ok {
		t.Fatal("выстрел на паузе остаётся на месте, а не исчезает")
	}
}

func TestShotStaleSkipped(t *testing.T) {
	var f shotFx
	f.update(shotView(sim.ShotView{ID: 1, Dur: 0.1, T0: 10, Done: true, Hit: true}), time.Unix(1000, 0), 1)
	if _, _, _, ok := f.anims[1].phase(f.clock); ok {
		t.Fatal("давно законченный выстрел не должен проигрываться")
	}
}

func TestShotEarlyMissFadesAndDrops(t *testing.T) {
	var f shotFx
	now := time.Unix(1000, 0)
	sv := sim.ShotView{ID: 1, Dur: 10, T0: 100}
	f.update(shotView(sv), now, 1)
	sv.Done = true // цель сбита другим перехватчиком
	now = now.Add(200 * time.Millisecond)
	f.update(shotView(sv), now, 1)
	if _, _, _, ok := f.anims[1].phase(f.clock); !ok {
		t.Fatal("отменённый перехват гаснет плавно, а не пропадает мгновенно")
	}
	for i := 0; i < 5; i++ {
		now = now.Add(100 * time.Millisecond)
		f.update(shotView(sv), now, 1)
	}
	if _, _, _, ok := f.anims[1].phase(f.clock); ok {
		t.Fatal("отменённый перехват должен погаснуть")
	}
	f.update(shotView(), now, 1)
	if len(f.anims) != 0 {
		t.Fatal("выстрел, исчезнувший из представления, удаляется из таблицы")
	}
}

// Головка идёт дугой от пусковой к цели и обязательно приходит в цель.
func TestHeadArc(t *testing.T) {
	a := &shotAnim{sv: sim.ShotView{ID: 3, FromX: 10, FromY: 20}}
	if x, y := a.headKm(0, 110, 20); x != 10 || y != 20 {
		t.Fatalf("старт не в пусковой: %.2f, %.2f", x, y)
	}
	if x, y := a.headKm(1, 110, 20); x < 109.99 || x > 110.01 || y < 19.99 || y > 20.01 {
		t.Fatalf("финиш не в цели: %.2f, %.2f", x, y)
	}
	if _, y := a.headKm(0.5, 110, 20); y == 20 {
		t.Fatal("в середине пути изгиба нет: траектория прямая")
	}
}

// След растёт, только пока идут часы эффектов, переживает исчезновение выстрела и потом гаснет.
func TestShotTrail(t *testing.T) {
	var f shotFx
	f.target = func(sv sim.ShotView) (float64, float64) { return 100, 0 }
	f.minStep = 0.5
	now := time.Unix(1000, 0)
	sv := sim.ShotView{ID: 2, Dur: 5, T0: 100, FromX: 0, FromY: 0}
	v := shotView(sv)
	f.update(v, now, 1)
	for i := 1; i <= 8; i++ {
		f.update(v, now.Add(time.Duration(i)*50*time.Millisecond), 1)
	}
	a := f.anims[2]
	n := len(a.trail)
	if n < 3 {
		t.Fatalf("за 0.4 с набралось %d точек следа", n)
	}
	v.Paused = true
	f.update(v, now.Add(time.Second), 1)
	if len(a.trail) != n {
		t.Fatal("на паузе след растёт")
	}
	v.Paused = false
	gone := shotView()
	f.update(gone, now.Add(1100*time.Millisecond), 1)
	if f.anims[2] == nil || len(f.anims[2].trail) == 0 {
		t.Fatal("след должен дотаять после исчезновения выстрела")
	}
	for i := 0; i < 40; i++ {
		f.update(gone, now.Add(1100*time.Millisecond+time.Duration(i)*100*time.Millisecond), 1)
	}
	if len(f.anims) != 0 {
		t.Fatal("остывший след не удалён")
	}
}
