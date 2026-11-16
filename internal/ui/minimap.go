package ui

import (
	"bytes"
	"image/color"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/world"
)

// Миникарта: вся карта в углу экрана справа вверху (под верхней панелью). Показывает сушу и море,
// владение сторон, затемнение тумана (только то, что уже есть в представлении игрока), линию фронта,
// рамку видимой области камеры и пульсирующие отметки свежих тревожных событий. Клик и перетаскивание
// переносят камеру. Клавиша M сворачивает и разворачивает; состояние хранится в Settings.MinimapOff.

const (
	mmPad        = 3                      // поле панели вокруг картинки
	mmBtnW       = 112                    // ширина кнопки свёрнутого состояния
	mmMarkLife   = 10 * time.Second       // сколько живёт отметка события
	mmRebuildGap = 250 * time.Millisecond // перестраивать картинку при смене слоёв не чаще
	mmMarkMax    = 12
)

// mmMark — отметка тревожного события с координатами.
type mmMark struct {
	x, y float64
	at   time.Time
}

// miniMap — состояние миникарты.
type miniMap struct {
	img            *ebiten.Image
	pix            []byte
	w, h           int // физический размер картинки
	owner          []uint8
	fog            []uint8
	side           int
	fogOn          bool
	built          time.Time
	base           [][3]uint8 // цвет суши и моря по тайлам: от слоёв не зависит
	marks          []mmMark
	drag           bool
	baseOK         bool
	lastMX, lastMY int
}

// addMark запоминает свежее тревожное событие.
func (m *miniMap) addMark(x, y float64, now time.Time) {
	m.marks = append(m.marks, mmMark{x, y, now})
	if len(m.marks) > mmMarkMax {
		m.marks = m.marks[len(m.marks)-mmMarkMax:]
	}
}

// liveMarks отбрасывает устаревшие отметки.
func (m *miniMap) liveMarks(now time.Time) []mmMark {
	k := 0
	for _, mk := range m.marks {
		if now.Sub(mk.at) < mmMarkLife {
			m.marks[k] = mk
			k++
		}
	}
	m.marks = m.marks[:k]
	return m.marks
}

// mmSize — размер картинки миникарты в логических единицах: максимальный, при котором панель не заходит
// на карточку объекта (она занимает до infoH снизу справа), с пропорциями карты.
func mmSize(screenH int, aspect float64) (int, int) {
	maxH := screenH - infoH - 8 - (topH + 6) - 4 - 2*mmPad
	maxH = max(maxH, 120)
	w := min(infoW-2*mmPad, int(float64(maxH)*aspect))
	return w, int(float64(w) / aspect)
}

// mmRect — прямоугольник панели миникарты и её картинки.
func (g *Game) mmRect() (x, y, pw, ph, mw, mh int) {
	u := &g.ui
	mw, mh = mmSize(u.H, float64(g.m.W)/float64(g.m.H))
	pw, ph = mw+2*mmPad, mh+2*mmPad
	return u.W - 8 - pw, topH + 6, pw, ph, mw, mh
}

func (g *Game) toggleMinimap() {
	g.set.MinimapOff = !g.set.MinimapOff
	g.saveSettings()
}

// noteRight запоминает верхний край панели справа снизу: миникарте нужно знать, остаётся ли под ней место.
func (g *Game) noteRight(y int) {
	if y < g.rightTopCur {
		g.rightTopCur = y
	}
}

// drawMinimap рисует миникарту (или кнопку свёрнутой) и обрабатывает ввод.
func (g *Game) drawMinimap() {
	u := &g.ui
	v := g.view
	if g.set.MinimapOff {
		bx, by := u.W-8-mmBtnW, topH+6
		u.blockUI(bx, by, mmBtnW, 28)
		if u.Button(bx, by, mmBtnW, 28, "Карта (M)") {
			g.toggleMinimap()
		}
		u.Tooltip(bx, by, mmBtnW, 28, "Показать миникарту. Клавиша M.")
		g.mm.drag = false
		return
	}
	x, y, pw, ph, mw, mh := g.mmRect()
	if g.rightTop < y+ph+4 { // карточка или планировщик справа внизу занимает место миникарты
		g.mm.drag = false
		return
	}
	u.Panel(x, y, pw, ph)
	ix, iy := x+mmPad, y+mmPad
	g.mmBuild(v, int(math.Round(float64(mw)*rs)), int(math.Round(float64(mh)*rs)))
	if g.mm.img != nil {
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
		op.GeoM.Translate(math.Round(float64(ix)*rs), math.Round(float64(iy)*rs))
		u.screen.DrawImage(g.mm.img, op)
	}
	strokeRect(u.screen, float64(ix), float64(iy), float64(mw), float64(mh), colBorder, 1)

	wk, hk := g.m.WidthKm(), g.m.HeightKm()
	toMini := func(wx, wy float64) (float64, float64) {
		return float64(ix) + math.Max(0, math.Min(1, wx/wk))*float64(mw), float64(iy) + math.Max(0, math.Min(1, wy/hk))*float64(mh)
	}

	// Рамка видимой области (без закрытых панелями краёв).
	x0, y0 := g.cam.ToWorld(math.Max(float64(g.cam.X), leftW), math.Max(float64(g.cam.Y), topH))
	x1, y1 := g.cam.ToWorld(float64(g.cam.X+g.cam.W), float64(g.cam.Y+g.cam.H))
	ax, ay := toMini(x0, y0)
	bx, by := toMini(x1, y1)
	if bx-ax >= 2 && by-ay >= 2 {
		strokeRect(u.screen, ax, ay, bx-ax, by-ay, color.RGBA{0, 0, 0, 200}, 3)
		strokeRect(u.screen, ax, ay, bx-ax, by-ay, color.RGBA{250, 250, 245, 255}, 1)
	}

	// Тревожные события: пульсирующие кольца.
	now := time.Now()
	for _, mk := range g.mm.liveMarks(now) {
		age := now.Sub(mk.at).Seconds()
		cx, cy := toMini(mk.x, mk.y)
		pulse := math.Mod(age*1.4, 1)
		fade := math.Min(1, (mmMarkLife.Seconds()-age)/2)
		circle(u.screen, cx, cy, 3+8*pulse, withAlpha(colBad, uint8(230*(1-pulse)*fade)), 1.5)
		disc(u.screen, cx, cy, 3.2, withAlpha(color.RGBA{0, 0, 0, 255}, uint8(200*fade)))
		disc(u.screen, cx, cy, 2.4, withAlpha(colBad, uint8(255*fade)))
	}

	// Кнопка сворачивания в углу картинки.
	cb := 18
	cx, cy := ix+mw-cb-2, iy+2
	if u.mouseIn(ix, iy, mw, mh) {
		if u.ButtonState(cx, cy, cb, cb, "−", false, true) {
			g.toggleMinimap()
			return
		}
	}
	u.Tooltip(ix, iy, mw, mh, "Миникарта: клик или перетаскивание переносят камеру. Рамка — видимая область, красные кольца — свежие тревожные события. M — свернуть.")

	// Ввод: клик начинает перетаскивание, камера плавно идёт за курсором.
	in := &u.in
	started := false
	if !g.mm.drag && u.clicked(ix, iy, mw, mh) {
		g.mm.drag, started = true, true
	}
	if g.mm.drag {
		if !in.down {
			g.mm.drag = false
		} else if started || in.mx != g.mm.lastMX || in.my != g.mm.lastMY {
			fx := math.Max(0, math.Min(1, (float64(in.mx)-float64(ix))/float64(mw)))
			fy := math.Max(0, math.Min(1, (float64(in.my)-float64(iy))/float64(mh)))
			g.flyTo(fx*wk, fy*hk, 0)
		}
		g.mm.lastMX, g.mm.lastMY = in.mx, in.my
	}
}

// mmBuild перестраивает картинку миникарты, если изменились слои, размер или сторона игрока.
func (g *Game) mmBuild(v *sim.View, w, h int) {
	mm := &g.mm
	if w < 8 || h < 8 || len(v.Owner) != g.m.W*g.m.H || len(v.Fog) != len(v.Owner) {
		return
	}
	fogOn := g.layers["fog"]
	resized := mm.img == nil || mm.w != w || mm.h != h
	changed := resized || mm.side != v.Side || mm.fogOn != fogOn
	layersChanged := !bytes.Equal(mm.owner, v.Owner) || (fogOn && !bytes.Equal(mm.fog, v.Fog))
	if !changed && !layersChanged {
		return
	}
	now := time.Now()
	if !changed && now.Sub(mm.built) < mmRebuildGap {
		return
	}
	m := g.m
	if !mm.baseOK {
		mm.base = make([][3]uint8, m.W*m.H)
		for i := range mm.base {
			c := colSea
			if m.Terrain[i] == world.TerrainLand {
				switch m.Country[i] {
				case world.CountryBelarus:
					c = colBelarus
				case world.CountryForeign:
					c = colForeign
				case world.CountryPoland, world.CountryLithuania, world.CountryLatvia, world.CountryEstonia, world.CountryFinland:
					c = colAllied
				default:
					c = colLand
				}
			}
			mm.base[i] = [3]uint8{c.R, c.G, c.B}
		}
		mm.baseOK = true
	}
	if resized {
		mm.img = ebiten.NewImage(w, h)
		mm.pix = make([]byte, w*h*4)
		mm.w, mm.h = w, h
	}
	mm.owner = append(mm.owner[:0], v.Owner...)
	mm.fog = append(mm.fog[:0], v.Fog...)
	mm.side, mm.fogOn, mm.built = v.Side, fogOn, now

	my := uint8(v.Side + 1)
	// Цвет тайла: суша или море, подкраска владельца, затемнение тумана.
	tile := func(i int) (r, gr, b int) {
		c := mm.base[i]
		r, gr, b = int(c[0]), int(c[1]), int(c[2])
		o := v.Owner[i]
		if m.Terrain[i] == world.TerrainLand {
			switch o {
			case 1:
				r, gr, b = (r*180+200*76)>>8, (gr*180+60*76)>>8, (b*180+50*76)>>8
			case 2:
				r, gr, b = (r*180+50*76)>>8, (gr*180+90*76)>>8, (b*180+200*76)>>8
			}
		}
		if fogOn && o != my {
			switch v.Fog[i] {
			case 0:
				r, gr, b = r*205>>8, gr*208>>8, b*216>>8
			case 1:
				r, gr, b = r*236>>8, gr*238>>8, b*242>>8
			}
		}
		return
	}
	ground := func(i int) bool {
		c := m.Country[i]
		return m.Terrain[i] == world.TerrainLand && (c == world.CountryUkraine || c == world.CountryRussia) && v.Owner[i] != 0
	}
	// Тайл на линии фронта: сосед справа или снизу с другим владельцем.
	front := func(tx, ty int) bool {
		i := ty*m.W + tx
		if !ground(i) {
			return false
		}
		if tx+1 < m.W && ground(i+1) && v.Owner[i+1] != v.Owner[i] {
			return true
		}
		return ty+1 < m.H && ground(i+m.W) && v.Owner[i+m.W] != v.Owner[i]
	}
	for py := 0; py < h; py++ {
		ty0 := py * m.H / h
		ty1 := max(ty0+1, (py+1)*m.H/h)
		for px := 0; px < w; px++ {
			tx0 := px * m.W / w
			tx1 := max(tx0+1, (px+1)*m.W/w)
			var sr, sg, sb, n, fr int
			for ty := ty0; ty < ty1 && ty < m.H; ty++ {
				for tx := tx0; tx < tx1 && tx < m.W; tx++ {
					r, gr, b := tile(ty*m.W + tx)
					sr, sg, sb, n = sr+r, sg+gr, sb+b, n+1
					if front(tx, ty) {
						fr++
					}
				}
			}
			if n == 0 {
				n = 1
			}
			r, gr, b := sr/n, sg/n, sb/n
			if fr > 0 { // линия фронта — тёмно-красная, не растворяется при уменьшении
				k := min(256, 150+fr*70)
				r, gr, b = (r*(256-k)+int(colFront.R)*k)>>8, (gr*(256-k)+int(colFront.G)*k)>>8, (b*(256-k)+int(colFront.B)*k)>>8
			}
			o := (py*w + px) * 4
			mm.pix[o], mm.pix[o+1], mm.pix[o+2], mm.pix[o+3] = uint8(r), uint8(gr), uint8(b), 255
		}
	}
	mm.img.WritePixels(mm.pix)
}
