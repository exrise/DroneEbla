package ui

import (
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

// Плавная камера. Camera хранит то, что рисуется сейчас; camMotion — куда она едет:
// экспоненциальное сближение масштаба и центра, зум с якорем под курсором, перелёт к точке
// и инерция после перетаскивания. Всё считается по реальному времени кадра, поэтому
// скорость не зависит от частоты кадров.

const (
	camMinZ, camMaxZ = 0.3, 14.0
	camZoomRate      = 16.0 // 1/с: доля оставшегося пути масштаба, проходимая за секунду (в экспоненте)
	camFlyRate       = 8.0  // то же для перелёта центра
	camInertiaRate   = 4.5  // затухание инерции перетаскивания
	camInertiaMinPx  = 12.0 // медленнее этого (пикселей в секунду) инерция гаснет
	camEdgeBand      = 3    // ширина зоны у края окна для прокрутки, логических единиц
	camEdgeSpeed     = 700  // скорость прокрутки у края, логических пикселей в секунду
	camMarginK       = 0.06 // поле за краем карты, доля размера карты
)

// camMotion — целевое состояние камеры.
type camMotion struct {
	tz       float64 // целевой масштаб (0 — масштаб не меняется)
	anchor   bool    // при зуме держать мировую точку (awx, awy) под экранной (ax, ay)
	ax, ay   float64
	awx, awy float64
	fly      bool // центр едет к (fx, fy)
	fx, fy   float64
	vx, vy   float64 // инерция центра, км/с
}

func clampZoom(z float64) float64 { return math.Max(camMinZ, math.Min(camMaxZ, z)) }

// moving — камера ещё не пришла в целевое состояние.
func (m *camMotion) moving() bool {
	return m.tz != 0 || m.fly || m.vx != 0 || m.vy != 0
}

// stop сбрасывает любое автоматическое движение (игрок взял камеру в руки).
func (m *camMotion) stop() { *m = camMotion{} }

// zoomBy меняет целевой масштаб в k раз; точка под экранной (sx, sy) остаётся на месте.
func (m *camMotion) zoomBy(c *Camera, k, sx, sy float64) {
	base := c.Z
	if m.tz != 0 {
		base = m.tz
	}
	m.tz = clampZoom(base * k)
	m.anchor = true
	m.ax, m.ay = sx, sy
	m.awx, m.awy = c.ToWorld(sx, sy)
	m.fly = false
	m.vx, m.vy = 0, 0
}

// flyTo плавно переносит центр в (x, y); z > 0 — целевой масштаб (0 — не менять).
func (m *camMotion) flyTo(c *Camera, x, y, z float64) {
	m.fly, m.fx, m.fy = true, x, y
	m.anchor = false
	m.vx, m.vy = 0, 0
	if z > 0 {
		m.tz = clampZoom(z)
	} else if m.tz != 0 {
		m.tz = clampZoom(m.tz)
	}
}

// fling запускает инерцию со скоростью (vx, vy) км/с; слишком медленное движение игнорируется.
func (m *camMotion) fling(c *Camera, vx, vy float64) {
	if math.Hypot(vx, vy)*c.Z < camInertiaMinPx*3 {
		return
	}
	m.vx, m.vy = vx, vy
}

// step продвигает камеру на dt секунд. wk, hk — размеры карты в км (0 — без ограничения центра).
func (m *camMotion) step(c *Camera, dt, wk, hk float64) {
	if dt <= 0 {
		return
	}
	if m.tz != 0 {
		c.Z += (m.tz - c.Z) * (1 - math.Exp(-dt*camZoomRate))
		done := math.Abs(m.tz-c.Z) < 0.0008*m.tz
		if done {
			c.Z = m.tz
		}
		if m.anchor { // мировая точка остаётся под курсором
			c.CX = m.awx - (m.ax-float64(c.X)-float64(c.W)/2)/c.Z
			c.CY = m.awy - (m.ay-float64(c.Y)-float64(c.H)/2)/c.Z
		}
		if done {
			m.tz, m.anchor = 0, false
		}
	}
	if m.fly {
		m.fx, m.fy = clampXY(m.fx, m.fy, wk, hk) // цель за краем карты — летим к краю
		k := 1 - math.Exp(-dt*camFlyRate)
		c.CX += (m.fx - c.CX) * k
		c.CY += (m.fy - c.CY) * k
		if math.Hypot(m.fx-c.CX, m.fy-c.CY)*c.Z < 0.75 { // меньше пикселя — пришли
			c.CX, c.CY = m.fx, m.fy
			m.fly = false
		}
	}
	if m.vx != 0 || m.vy != 0 {
		c.CX += m.vx * dt
		c.CY += m.vy * dt
		d := math.Exp(-dt * camInertiaRate)
		m.vx *= d
		m.vy *= d
		if math.Hypot(m.vx, m.vy)*c.Z < camInertiaMinPx {
			m.vx, m.vy = 0, 0
		}
	}
	clampCam(c, wk, hk)
}

// clampCam держит центр камеры в границах карты плюс небольшое поле.
func clampCam(c *Camera, wk, hk float64) {
	c.CX, c.CY = clampXY(c.CX, c.CY, wk, hk)
}

func clampXY(x, y, wk, hk float64) (float64, float64) {
	if wk <= 0 || hk <= 0 {
		return x, y
	}
	mx, my := wk*camMarginK, hk*camMarginK
	return math.Max(-mx, math.Min(wk+mx, x)), math.Max(-my, math.Min(hk+my, y))
}

// dragTracker оценивает скорость перетаскивания карты, чтобы после отпускания продолжить по инерции.
type dragTracker struct {
	vx, vy float64   // сглаженная скорость центра, км/с
	last   time.Time // когда центр двигался в последний раз
}

// note учитывает смещение центра на (dx, dy) км за dt секунд.
func (d *dragTracker) note(dx, dy, dt float64, now time.Time) {
	if dt <= 0 {
		return
	}
	vx, vy := dx/dt, dy/dt
	d.vx = d.vx*0.55 + vx*0.45
	d.vy = d.vy*0.55 + vy*0.45
	if dx != 0 || dy != 0 {
		d.last = now
	}
}

// release выдаёт скорость для инерции: если карту перед отпусканием держали неподвижно, скорость нулевая.
func (d *dragTracker) release(now time.Time) (vx, vy float64) {
	vx, vy = d.vx, d.vy
	if now.Sub(d.last) > 90*time.Millisecond {
		vx, vy = 0, 0
	}
	d.vx, d.vy = 0, 0
	return vx, vy
}

// ---------------------------------------------------------------------
// Связка с игрой.

// camDT — время с прошлого кадра, ограниченное, чтобы после паузы камера не прыгала.
func (g *Game) camDT(now time.Time) float64 {
	dt := 1.0 / 60
	if !g.camT.IsZero() {
		dt = now.Sub(g.camT).Seconds()
	}
	g.camT = now
	return math.Max(0.001, math.Min(0.05, dt))
}

func (g *Game) zoomAt(k, sx, sy float64) {
	g.camMo.zoomBy(&g.cam, k, sx, sy)
}

// flyTo — плавный перелёт камеры; в автоскриншотах (и без плавности) — мгновенно.
func (g *Game) flyTo(x, y, z float64) {
	if g.auto != nil {
		g.camMo.stop()
		g.cam.CX, g.cam.CY = x, y
		if z > 0 {
			g.cam.Z = clampZoom(z)
		}
		return
	}
	g.camMo.flyTo(&g.cam, x, y, z)
}

func (g *Game) centerOn(x, y float64) {
	z := g.cam.Z
	if g.camMo.tz != 0 {
		z = g.camMo.tz
	}
	g.flyTo(x, y, math.Max(z, 1.5))
}

// edgeScrollOn — включена ли прокрутка у края: «авто» работает только в полном экране.
func (g *Game) edgeScrollOn() bool {
	switch g.set.EdgeScroll {
	case edgeOn:
		return true
	case edgeOff:
		return false
	}
	return g.set.Fullscreen
}

// edgeScroll двигает карту, пока курсор прижат к краю окна. Зона узкая (она меньше отступа панелей),
// поэтому кнопки в панелях у края ей не мешают; в автоскриншотах, при зажатой кнопке мыши, перетаскивании и открытом
// окне исследований прокрутки нет.
func (g *Game) edgeScroll(dt float64) {
	u := &g.ui
	in := &u.in
	if g.auto != nil || !ebiten.IsFocused() || !g.edgeScrollOn() || g.techOpen || g.dragging || g.rect != nil || in.down || in.rdown || in.mdown {
		return
	}
	var dx, dy float64
	if in.mx < camEdgeBand {
		dx = -1
	} else if in.mx >= u.W-camEdgeBand {
		dx = 1
	}
	if in.my < camEdgeBand {
		dy = -1
	} else if in.my >= u.H-camEdgeBand {
		dy = 1
	}
	if dx == 0 && dy == 0 {
		return
	}
	if dx != 0 && dy != 0 {
		dx, dy = dx*math.Sqrt2/2, dy*math.Sqrt2/2
	}
	g.camMo.stop()
	g.cam.CX += dx * camEdgeSpeed / g.cam.Z * dt
	g.cam.CY += dy * camEdgeSpeed / g.cam.Z * dt
	clampCam(&g.cam, g.m.WidthKm(), g.m.HeightKm())
}
