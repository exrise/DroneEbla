package ui

import (
	"image/color"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/exrise/droneebla/internal/sim"
)

// Перехватчики ПВО на карте. Симуляция отдаёт выстрелы (sim.ShotView), а ход анимации считает клиент по собственным
// часам, которые стоят на паузе. Перехват длится секунды игрового времени и на высокой скорости проходит между двумя
// представлениями, поэтому у анимации есть минимальная длительность. Каждая анимация проигрывается ровно один раз:
// завершённая остаётся в таблице «надгробием», пока выстрел виден в представлении, и повторно не запускается.

const (
	shotMinSec   = 0.5  // минимальная длительность полёта перехватчика на экране
	shotMaxSec   = 1.8  // и максимальная
	shotFlashSec = 0.35 // вспышка попадания после прилёта
	shotFadeSec  = 0.25 // затухание промаха или отменённого перехвата
	shotsDrawMax = 60   // сколько перехватчиков рисовать одновременно
	shotStaleMin = 0.3  // игровых минут сверх длительности, после которых выстрел считается давно прошедшим

	trailLife   = 1.1 // сколько секунд эффектов живёт точка следа
	trailMaxPts = 40  // предел точек следа одного перехватчика
	trailsMax   = 120 // сколько следов рисовать одновременно
)

// trailPt — точка пройденного пути перехватчика в километрах карты.
type trailPt struct {
	x, y float64
	at   float64 // часы эффектов в момент появления
}

type shotAnim struct {
	born  float64 // часы эффектов в момент появления
	wall  float64 // длительность полёта, с
	endAt float64 // часы эффектов, когда исход стал известен раньше конца полёта (0 — нет)
	dead  bool    // проиграна до конца или устарела: не рисуется
	sv    sim.ShotView
	seen  bool // есть в текущем представлении
	trail []trailPt

	// Головка ведётся погоней за целью: так путь плавный, даже когда цель смещается. Пока не задана, рисуется headKm.
	px, py float64 // положение, км
	pt     float64 // доля пути, к которой оно относится
	pInit  bool
}

type shotFx struct {
	anims map[uint32]*shotAnim
	clock float64   // секунды эффектов; на паузе не идут
	last  time.Time // момент прошлого обновления

	// Необязательно: как только заданы, update ведёт след пройденного пути.
	target  func(sv sim.ShotView) (x, y float64) // текущая позиция цели, км
	minStep float64                              // минимальный шаг между точками следа, км
}

// shotWall — сколько секунд рисовать полёт перехвата длительностью durMin игровых минут при скорости игры speed.
func shotWall(durMin float64, speed int, gameMinPerSec float64) float64 {
	mult := 1.0
	if speed >= 0 && speed < len(sim.SpeedMult) {
		mult = sim.SpeedMult[speed]
	}
	if mult <= 0 || gameMinPerSec <= 0 {
		return 1.0
	}
	return math.Max(shotMinSec, math.Min(shotMaxSec, durMin/(gameMinPerSec*mult)))
}

// update сверяет таблицу анимаций с представлением и двигает часы эффектов.
func (f *shotFx) update(v *sim.View, now time.Time, gameMinPerSec float64) {
	if f.anims == nil {
		f.anims = map[uint32]*shotAnim{}
	}
	moved := false
	if !f.last.IsZero() && !v.Paused {
		f.clock += math.Min(0.1, now.Sub(f.last).Seconds())
		moved = true
	}
	f.last = now
	for _, a := range f.anims {
		a.seen = false
	}
	for _, sv := range v.Shots {
		a := f.anims[sv.ID]
		if a == nil {
			a = &shotAnim{born: f.clock, wall: shotWall(float64(sv.Dur), v.Speed, gameMinPerSec)}
			// Выстрел, пришедший уже давно законченным (загрузка, переподключение), не проигрываем.
			if v.Time-float64(sv.T0) > float64(sv.Dur)+shotStaleMin {
				a.dead = true
			}
			f.anims[sv.ID] = a
		}
		a.sv, a.seen = sv, true
		if sv.Done && a.endAt == 0 {
			a.endAt = f.clock
		}
		if moved && f.target != nil && !a.dead {
			f.addTrail(a)
		}
	}
	for id, a := range f.anims {
		a.pruneTrail(f.clock)
		// След дотаивает и после того, как выстрел исчез из представления.
		if !a.seen && len(a.trail) == 0 {
			delete(f.anims, id)
		}
	}
}

// addTrail дописывает в след анимации текущее положение головки.
func (f *shotFx) addTrail(a *shotAnim) {
	t, alpha, flash, ok := a.phase(f.clock)
	if !ok || alpha <= 0 || flash >= 0 {
		return
	}
	tx, ty := f.target(a.sv)
	x, y := a.pursue(t, tx, ty)
	if n := len(a.trail); n > 0 {
		last := a.trail[n-1]
		if math.Hypot(x-last.x, y-last.y) < f.minStep {
			return
		}
	}
	a.trail = append(a.trail, trailPt{x, y, f.clock})
	if len(a.trail) > trailMaxPts {
		a.trail = a.trail[len(a.trail)-trailMaxPts:]
	}
}

// pursue двигает головку к цели на долю пути t: шаг — часть оставшегося расстояния, плюс боковой изгиб, сходящий на
// нет к цели. Так путь остаётся непрерывным при любых смещениях цели.
func (a *shotAnim) pursue(t, tx, ty float64) (float64, float64) {
	if !a.pInit {
		a.px, a.py, a.pt, a.pInit = float64(a.sv.FromX), float64(a.sv.FromY), 0, true
	}
	dt := t - a.pt
	if dt <= 0 || a.pt >= 1 {
		return a.px, a.py
	}
	k := math.Min(1, dt/(1-a.pt))
	dx, dy := tx-a.px, ty-a.py
	a.px += dx * k
	a.py += dy * k
	if d := math.Hypot(dx, dy); d > 1e-6 {
		fx, fy := float64(a.sv.FromX), float64(a.sv.FromY)
		l := math.Hypot(tx-fx, ty-fy)
		off := a.bend() * l * math.Pi * math.Cos(math.Pi*math.Min(a.pt+dt/2, 1)) * dt
		a.px += -dy / d * off
		a.py += dx / d * off
	}
	a.pt = t
	return a.px, a.py
}

// bend — доля длины пути, на которую ракета отклоняется в середине полёта; знак и величину задаёт номер выстрела.
func (a *shotAnim) bend() float64 {
	b := 0.05 + 0.035*float64((a.sv.ID>>1)%4)
	if a.sv.ID&1 == 1 {
		b = -b
	}
	return b
}

// pruneTrail убирает остывшие точки следа.
func (a *shotAnim) pruneTrail(clock float64) {
	i := 0
	for i < len(a.trail) && clock-a.trail[i].at > trailLife {
		i++
	}
	if i > 0 {
		a.trail = a.trail[i:]
	}
}

// headKm — положение головки перехватчика в километрах карты: пуск → цель с плавным боковым изгибом, который сходит
// на нет у цели, поэтому след получается дугой, а не прямой. Знак и величину изгиба задаёт номер выстрела.
func (a *shotAnim) headKm(t, tx, ty float64) (x, y float64) {
	fx, fy := float64(a.sv.FromX), float64(a.sv.FromY)
	x, y = fx+(tx-fx)*t, fy+(ty-fy)*t
	dx, dy := tx-fx, ty-fy
	l := math.Hypot(dx, dy)
	if l < 1e-6 {
		return x, y
	}
	off := a.bend() * l * math.Sin(math.Pi*math.Min(t, 1))
	return x - dy/l*off, y + dx/l*off
}

// phase — положение анимации: доля пути 0..1 (для промаха чуть больше 1), яркость 0..1 и доля вспышки 0..1 (<0 — нет).
// ok == false: рисовать нечего.
func (a *shotAnim) phase(clock float64) (t, alpha, flash float64, ok bool) {
	if a.dead {
		return 0, 0, -1, false
	}
	el := clock - a.born
	t = math.Min(el/a.wall, 1)
	alpha, flash = 1, -1
	if !a.sv.Done {
		return math.Min(t, 0.97), alpha, flash, true // исход ещё не известен: ждём у цели
	}
	if a.sv.Hit {
		if el < a.wall {
			return t, alpha, flash, true
		}
		flash = (el - a.wall) / shotFlashSec
		if flash >= 1 {
			a.dead = true
			return 0, 0, -1, false
		}
		return 1, 0, flash, true
	}
	// Промах или отменённый перехват: если исход пришёл раньше конца полёта, ракета гаснет сразу там, где была.
	if a.endAt-a.born < a.wall {
		t = math.Min(math.Max(a.endAt-a.born, 0)/a.wall, 1)
		t = math.Min(t, 0.97)
	}
	fade := (clock - math.Max(a.born+a.wall, a.endAt)) / shotFadeSec
	if a.endAt-a.born < a.wall {
		fade = (clock - a.endAt) / shotFadeSec
	}
	if fade >= 1 {
		a.dead = true
		return 0, 0, -1, false
	}
	if fade > 0 {
		alpha = 1 - fade
		if a.endAt-a.born >= a.wall {
			t = 1 + 0.1*fade // слегка проскакивает цель
		}
	}
	return t, alpha, flash, true
}

// drawShots рисует перехватчики; вызывается из drawEntities до боеприпасов, чтобы цели оставались поверх.
func (g *Game) drawShots(dst *ebiten.Image, v *sim.View, now time.Time) {
	f := &g.shotFx
	f.target = func(sv sim.ShotView) (float64, float64) {
		return g.smooth.get(true, sv.Proj, float64(sv.LX), float64(sv.LY), now)
	}
	f.minStep = 1.2 / math.Max(0.2, g.cam.Z)
	f.update(v, now, g.cat.Rules.GameMinPerSec)
	// Следы рисуются отдельно от головок: они остаются после попадания и после исчезновения выстрела.
	nt := 0
	for _, a := range f.anims {
		if nt >= trailsMax {
			break
		}
		if len(a.trail) > 1 && a.sv.Kind != sim.ShotGun {
			nt++
			g.drawTrail(dst, a, f.clock)
		}
	}
	n := 0
	for _, sv := range v.Shots {
		if n >= shotsDrawMax {
			break
		}
		a := f.anims[sv.ID]
		if a == nil {
			continue
		}
		t, alpha, flash, ok := a.phase(f.clock)
		if !ok {
			continue
		}
		n++
		g.drawShot(dst, a, t, alpha, flash, now)
	}
}

// drawTrail рисует тающий дымный след по реально пройденному пути.
func (g *Game) drawTrail(dst *ebiten.Image, a *shotAnim, clock float64) {
	if g.cam.Z < 0.5 {
		return
	}
	col := mixColor(sideColor(int(a.sv.Side)), color.RGBA{245, 245, 245, 255}, 0.65)
	strength := 0.55
	if a.sv.Kind == sim.ShotDrone {
		strength = 0.3
	}
	px, py := g.cam.ToScreen(a.trail[0].x, a.trail[0].y)
	for i := 1; i < len(a.trail); i++ {
		qx, qy := g.cam.ToScreen(a.trail[i].x, a.trail[i].y)
		age := (clock - a.trail[i].at) / trailLife
		if age < 1 && (g.visibleOnScreen(px, py) || g.visibleOnScreen(qx, qy)) {
			line(dst, px, py, qx, qy, withAlpha(col, uint8(255*strength*(1-age))), float32(1+0.7*(1-age)))
		}
		px, py = qx, qy
	}
}

// mixColor смешивает два цвета: доля k берётся у b.
func mixColor(a, b color.RGBA, k float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x)*(1-k) + float64(y)*k) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255}
}

// drawMissile рисует зенитную ракету одной фигурой: вытянутый остроконечный «дротик» по курсу ang.
func drawMissile(dst *ebiten.Image, x, y, ang, k float64, col color.RGBA, a8 func(float64) uint8, _ time.Time) {
	ux, uy := math.Cos(ang), math.Sin(ang)
	px, py := -uy, ux
	c := withAlpha(lighten(col), a8(1))
	triangle(dst, x+ux*4*k, y+uy*4*k, x-ux*3*k+px*1.6*k, y-uy*3*k+py*1.6*k, x-ux*3*k-px*1.6*k, y-uy*3*k-py*1.6*k, c)
}

func (g *Game) drawShot(dst *ebiten.Image, a *shotAnim, t, alpha, flash float64, now time.Time) {
	sv := a.sv
	fx, fy := g.cam.ToScreen(float64(sv.FromX), float64(sv.FromY))
	tx, ty := g.cam.ToScreen(g.smooth.get(true, sv.Proj, float64(sv.LX), float64(sv.LY), now))
	if !g.visibleOnScreen(fx, fy) && !g.visibleOnScreen(tx, ty) {
		return
	}
	k := math.Max(0.6, math.Min(1, g.cam.Z/1.5)) // мелкий масштаб — мельче значки
	at := func(p float64) (float64, float64) { return fx + (tx-fx)*p, fy + (ty-fy)*p }
	col := sideColor(int(sv.Side))
	a8 := func(m float64) uint8 { return uint8(math.Max(0, math.Min(255, 255*alpha*m))) }
	if alpha > 0 && flash < 0 {
		hx, hy := at(t)
		// Головка идёт по той же дуге, что и след; курс — вдоль последнего участка пути.
		tkm, tky := g.smooth.get(true, sv.Proj, float64(sv.LX), float64(sv.LY), now)
		if a.pInit {
			hx, hy = g.cam.ToScreen(a.px, a.py)
		} else {
			hx, hy = g.cam.ToScreen(a.headKm(t, tkm, tky))
		}
		ang := math.Atan2(ty-hy, tx-hx)
		if n := len(a.trail); n > 0 {
			lx, ly := g.cam.ToScreen(a.trail[n-1].x, a.trail[n-1].y)
			if math.Hypot(hx-lx, hy-ly) > 0.5 {
				ang = math.Atan2(hy-ly, hx-lx)
			}
		}
		switch sv.Kind {
		case sim.ShotGun: // короткие трассеры
			for i := 0; i < 2; i++ {
				x0, y0 := at(math.Max(0, t-float64(i)*0.12))
				x1, y1 := at(math.Max(0, t-float64(i)*0.12-0.035))
				line(dst, x0, y0, x1, y1, withAlpha(color.RGBA{250, 215, 140, 255}, a8(0.6)), 1)
			}
		case sim.ShotFighter:
			drawMissile(dst, hx, hy, ang, 1.3*k, col, a8, now)
		case sim.ShotDrone:
			diamond(dst, hx, hy, 2.2*k, withAlpha(col, a8(0.9)))
		default: // ЗУР: силуэт ракеты; след по пройденному пути рисует drawTrail
			drawMissile(dst, hx, hy, ang, 1.6*k, col, a8, now)
		}
	}
	if flash >= 0 {
		fa := uint8(180 * (1 - flash))
		circle(dst, tx, ty, (2+5*flash)*k, withAlpha(colWarn, fa), 1)
		if flash < 0.4 {
			disc(dst, tx, ty, 1.5*k, withAlpha(color.RGBA{255, 255, 255, 255}, uint8(200*(1-flash/0.4))))
		}
	}
}

// lighten осветляет цвет на треть.
func lighten(c color.RGBA) color.RGBA {
	l := func(v uint8) uint8 { return v + uint8((255-int(v))/3) }
	return color.RGBA{l(c.R), l(c.G), l(c.B), c.A}
}
