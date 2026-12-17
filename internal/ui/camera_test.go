package ui

import (
	"math"
	"testing"
	"time"
)

func testCam() Camera {
	return Camera{CX: 200, CY: 150, Z: 1, X: 0, Y: 0, W: 1200, H: 800}
}

func runSteps(m *camMotion, c *Camera, sec, dt float64) {
	for t := 0.0; t < sec; t += dt {
		m.step(c, dt, 470, 383)
	}
}

func TestClampCamBounds(t *testing.T) {
	c := testCam()
	c.CX, c.CY = -5000, 9000
	clampCam(&c, 470, 383)
	if c.CX < -470*camMarginK-1e-9 || c.CY > 383*(1+camMarginK)+1e-9 {
		t.Fatalf("центр вышел за границы: %v %v", c.CX, c.CY)
	}
	c.CX, c.CY = 100, 100
	clampCam(&c, 470, 383)
	if c.CX != 100 || c.CY != 100 {
		t.Fatalf("центр внутри карты не должен двигаться: %v %v", c.CX, c.CY)
	}
	c.CX = 1e9
	clampCam(&c, 0, 0) // карта неизвестна — без ограничения
	if c.CX != 1e9 {
		t.Fatal("без размера карты ограничения быть не должно")
	}
}

func TestZoomKeepsAnchor(t *testing.T) {
	c := testCam()
	var m camMotion
	sx, sy := 900.0, 300.0
	wx, wy := c.ToWorld(sx, sy)
	m.zoomBy(&c, 2, sx, sy)
	runSteps(&m, &c, 1.5, 1.0/60)
	if math.Abs(c.Z-2) > 1e-9 || m.moving() {
		t.Fatalf("масштаб не дошёл до цели: z=%v moving=%v", c.Z, m.moving())
	}
	nx, ny := c.ToWorld(sx, sy)
	if math.Abs(nx-wx) > 1e-6 || math.Abs(ny-wy) > 1e-6 {
		t.Fatalf("точка под курсором уехала: (%v,%v) → (%v,%v)", wx, wy, nx, ny)
	}
}

func TestZoomLimitsAndChaining(t *testing.T) {
	c := testCam()
	var m camMotion
	for i := 0; i < 40; i++ {
		m.zoomBy(&c, 1.15, 600, 400) // колесо вперёд подряд
		m.step(&c, 1.0/60, 470, 383)
	}
	runSteps(&m, &c, 2, 1.0/60)
	if c.Z != camMaxZ {
		t.Fatalf("масштаб должен упереться в максимум: %v", c.Z)
	}
	for i := 0; i < 80; i++ {
		m.zoomBy(&c, 0.8, 600, 400)
	}
	runSteps(&m, &c, 2, 1.0/60)
	if c.Z != camMinZ {
		t.Fatalf("масштаб должен упереться в минимум: %v", c.Z)
	}
}

func TestFlyConverges(t *testing.T) {
	c := testCam()
	var m camMotion
	m.flyTo(&c, 400, 300, 3)
	runSteps(&m, &c, 3, 1.0/60)
	if m.moving() || c.CX != 400 || c.CY != 300 || c.Z != 3 {
		t.Fatalf("перелёт не закончился: %+v %+v", c, m)
	}
	// цель за границей карты — летим к краю и останавливаемся
	m.flyTo(&c, 5000, -5000, 0)
	runSteps(&m, &c, 3, 1.0/60)
	if m.moving() || c.CX > 470*(1+camMarginK)+1e-9 || c.CY < -383*camMarginK-1e-9 {
		t.Fatalf("цель за картой: %+v %+v", c, m)
	}
}

func TestSmoothingIndependentOfFrameRate(t *testing.T) {
	a, b := testCam(), testCam()
	var ma, mb camMotion
	ma.zoomBy(&a, 3, 500, 300)
	mb.zoomBy(&b, 3, 500, 300)
	runSteps(&ma, &a, 0.2, 1.0/30)
	runSteps(&mb, &b, 0.2, 1.0/120)
	if math.Abs(a.Z-b.Z)/b.Z > 0.01 {
		t.Fatalf("сглаживание зависит от частоты кадров: %v против %v", a.Z, b.Z)
	}
}

func TestInertiaDecays(t *testing.T) {
	c := testCam()
	var m camMotion
	m.fling(&c, 200, 0)
	runSteps(&m, &c, 6, 1.0/60)
	if m.moving() {
		t.Fatalf("инерция не затухла: %+v", m)
	}
	if c.CX <= 200 {
		t.Fatalf("камера должна проехать по инерции: %v", c.CX)
	}
	// слишком медленно — инерции нет
	m.fling(&c, 0.01, 0.01)
	if m.moving() {
		t.Fatal("медленный рывок не должен запускать инерцию")
	}
}

func TestDragTrackerRelease(t *testing.T) {
	var d dragTracker
	t0 := time.Now()
	for i := 0; i < 10; i++ {
		d.note(1, 0, 1.0/60, t0.Add(time.Duration(i)*16*time.Millisecond))
	}
	vx, _ := d.release(t0.Add(300 * time.Millisecond))
	if vx != 0 {
		t.Fatalf("карту держали неподвижно — инерции быть не должно: %v", vx)
	}
	for i := 0; i < 10; i++ {
		d.note(1, 0, 1.0/60, t0.Add(time.Duration(i)*16*time.Millisecond))
	}
	vx, _ = d.release(t0.Add(165 * time.Millisecond))
	if vx < 30 {
		t.Fatalf("при движении перед отпусканием скорость должна быть ≈60 км/с, а не %v", vx)
	}
}

func TestThumbGeom(t *testing.T) {
	const trackH, viewH, maxSc = 400.0, 500.0, 1000.0
	y, h := thumbGeom(trackH, viewH, maxSc, 0)
	if y != 0 || h < scrollThumbM || h > trackH {
		t.Fatalf("ползунок в начале: y=%v h=%v", y, h)
	}
	y2, _ := thumbGeom(trackH, viewH, maxSc, maxSc)
	if math.Abs(y2-(trackH-h)) > 1e-9 {
		t.Fatalf("ползунок в конце должен упираться в низ: %v", y2)
	}
	for _, off := range []float64{0, 123, 500, 777, 1000} {
		ty, th := thumbGeom(trackH, viewH, maxSc, off)
		if got := offsetAtThumb(trackH, th, maxSc, ty); math.Abs(got-off) > 1e-6 {
			t.Fatalf("смещение %v → ползунок → %v", off, got)
		}
	}
	if y, h := thumbGeom(trackH, viewH, 0, 50); y != 0 || h != trackH {
		t.Fatal("без прокрутки ползунок занимает всю дорожку")
	}
	if got := offsetAtThumb(trackH, 28, maxSc, 99999); got != maxSc {
		t.Fatalf("за пределами дорожки смещение ограничивается: %v", got)
	}
	// на очень длинном содержимом ползунок не уже минимума
	if _, h := thumbGeom(trackH, viewH, 1e6, 0); h != scrollThumbM {
		t.Fatalf("минимальная высота ползунка: %v", h)
	}
}
