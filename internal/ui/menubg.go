package ui

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/exrise/droneebla/internal/world"
)

// Фон меню — затемнённая карта игры: настоящие тайлы и линия фронта на начало партии. Карта медленно
// плывёт, над ней идут отметки дронов и гаснут в кольцах перехвата. Подложка строится один раз на размер окна.

const (
	bgMargin = 40.0 // запас подложки за краем экрана под дрейф
	bgTracks = 9    // сколько дронов в воздухе одновременно
)

type menuBG struct {
	img    *ebiten.Image
	w, h   int // размер кадра, для которого построена подложка
	scale  float64
	seenW  int
	seenH  int
	stable int // сколько кадров размер окна не меняется
}

// bgView — какая часть карты видна: сторона тайла и тайл в левом верхнем углу подложки.
func (g *Game) bgView(w, h float64) (tile, tx0, ty0 float64) {
	tile = math.Max(8, math.Round(w/170))
	cx, cy := g.m.Project(36.6, 48.5)
	tx0 = cx/g.m.TileKm - (w*0.66+bgMargin)/tile
	ty0 = cy/g.m.TileKm - (h*0.5+bgMargin)/tile
	return
}

// buildBackdrop строит подложку под кадр dx×dy физических пикселей.
func (g *Game) buildBackdrop(dx, dy int) {
	b := &g.bg
	m := g.m
	lw, lh := float64(dx)/rs, float64(dy)/rs
	tile, tx0, ty0 := g.bgView(lw, lh)
	pw, ph := dx+int(2*bgMargin*rs), dy+int(2*bgMargin*rs)
	if b.img != nil {
		b.img.Deallocate()
	}
	b.img = ebiten.NewImage(pw, ph)
	b.w, b.h, b.scale = dx, dy, rs

	sea := [3]uint8{10, 13, 16}
	tileColor := func(tx, ty int) [3]uint8 {
		if !m.In(tx, ty) {
			return sea
		}
		i := m.Idx(tx, ty)
		if m.Terrain[i] != world.TerrainLand {
			return sea
		}
		c := [3]int{20, 24, 28}
		switch m.Initial[i] {
		case 1:
			c = [3]int{41, 31, 31}
		case 2:
			c = [3]int{28, 38, 51}
		}
		n := int((uint32(tx)*73856093^uint32(ty)*19349663)>>7%5) - 2 // лёгкая неровность, чтобы заливка не была плоской
		if m.Flags[i]&world.FlagUrban != 0 {
			n += 14
		}
		return [3]uint8{uint8(c[0] + n), uint8(c[1] + n), uint8(c[2] + n)}
	}
	pix := make([]byte, pw*ph*4)
	tp := tile * rs
	for y := 0; y < ph; y++ {
		fy := ty0 + float64(y)/tp
		ty := int(math.Floor(fy))
		gapY := (fy-float64(ty))*tp < 1
		last, col := math.MinInt, sea
		for x := 0; x < pw; x++ {
			fx := tx0 + float64(x)/tp
			tx := int(math.Floor(fx))
			gap := gapY
			if tx != last {
				last, col = tx, tileColor(tx, ty)
				gap = true
			}
			o := (y*pw + x) * 4
			c := col
			if gap {
				c = [3]uint8{c[0] - c[0]/4, c[1] - c[1]/4, c[2] - c[2]/4}
			}
			pix[o], pix[o+1], pix[o+2], pix[o+3] = c[0], c[1], c[2], 255
		}
	}
	b.img.WritePixels(pix)

	// Линия фронта — границы тайлов разных владельцев: сначала свечение, поверх — сама линия.
	owner := func(tx, ty int) uint8 {
		if !m.In(tx, ty) || !m.IsLand(m.Idx(tx, ty)) {
			return 0
		}
		return m.Initial[m.Idx(tx, ty)]
	}
	for _, pass := range []struct {
		t float64
		a uint8
	}{{14, 10}, {7, 24}, {2, 235}} {
		c := withAlpha(colAccent, pass.a)
		for ty := int(ty0) - 1; float64(ty) < ty0+float64(ph)/tp+1; ty++ {
			for tx := int(tx0) - 1; float64(tx) < tx0+float64(pw)/tp+1; tx++ {
				o := owner(tx, ty)
				if o == 0 {
					continue
				}
				x, y := (float64(tx)-tx0)*tile, (float64(ty)-ty0)*tile
				if r := owner(tx+1, ty); r != 0 && r != o {
					fillRect(b.img, x+tile-pass.t/2, y-pass.t/2, pass.t, tile+pass.t, c)
				}
				if d := owner(tx, ty+1); d != 0 && d != o {
					fillRect(b.img, x-pass.t/2, y+tile-pass.t/2, tile+pass.t, pass.t, c)
				}
			}
		}
	}
}

// bgHash — устойчивый шум 0…1 для дрона i на его круге n.
func bgHash(i, n, k int) float64 {
	h := uint32(i)*374761393 + uint32(n)*668265263 + uint32(k)*2246822519
	h = (h ^ (h >> 13)) * 1274126177
	return float64((h^(h>>16))&0xFFFF) / 65535
}

// drawBackdrop рисует фон экранов без карты.
func (g *Game) drawBackdrop(screen *ebiten.Image) {
	u := &g.ui
	b := &g.bg
	dx, dy := screen.Bounds().Dx(), screen.Bounds().Dy()
	if b.seenW != dx || b.seenH != dy {
		b.seenW, b.seenH, b.stable = dx, dy, 0
	}
	b.stable++
	// Пока окно тянут мышью, подложка не перестраивается каждый кадр, а растягивается.
	if b.img == nil || ((b.w != dx || b.h != dy || b.scale != rs) && (b.stable > 12 || g.auto != nil)) {
		g.buildBackdrop(dx, dy)
	}
	t := float64(u.in.tick) / 60
	W, H := float64(u.W), float64(u.H)
	ox, oy := math.Sin(t*0.05)*bgMargin*0.8, math.Cos(t*0.037)*bgMargin*0.8
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(float64(dx)/float64(b.w), float64(dy)/float64(b.h))
	op.GeoM.Translate((ox-bgMargin)*rs, (oy-bgMargin)*rs)
	screen.DrawImage(b.img, op)

	// Дроны: у каждого свой период; конец пути — кольцо перехвата.
	for i := 0; i < bgTracks; i++ {
		period := 11 + 8*bgHash(i, 0, 1)
		ph := t/period + bgHash(i, 0, 2)
		n := int(ph)
		k := ph - float64(n)
		x0, y0 := W*(0.35+0.7*bgHash(i, n, 3)), H*(0.05+0.9*bgHash(i, n, 4))
		ang := bgHash(i, n, 5) * 2 * math.Pi
		l := W * (0.16 + 0.12*bgHash(i, n, 6))
		x1, y1 := x0+math.Cos(ang)*l, y0+math.Sin(ang)*l
		bend := (bgHash(i, n, 7) - 0.5) * l * 0.35
		at := func(k float64) (float64, float64) {
			s := 4 * k * (1 - k) * bend
			return x0 + (x1-x0)*k - math.Sin(ang)*s + ox, y0 + (y1-y0)*k + math.Cos(ang)*s + oy
		}
		const fly = 0.86 // доля периода в полёте, остальное — кольцо
		if k < fly {
			f := k / fly
			a := math.Min(1, f*8)
			px, py := at(f)
			for j := 1; j <= 14; j++ {
				q := f - float64(j)*0.012
				if q < 0 {
					break
				}
				qx, qy := at(q)
				line(screen, px, py, qx, qy, withAlpha(colText, uint8(110*a*(1-float64(j)/15))), 1.5)
				px, py = qx, qy
			}
			hx, hy := at(f)
			fillRect(screen, hx-2, hy-2, 4, 4, withAlpha(colText, uint8(230*a)))
		} else {
			f := (k - fly) / (1 - fly)
			hx, hy := at(1)
			circle(screen, hx, hy, 3+22*f, withAlpha(colAccent, uint8(200*(1-f))), 1.5)
			fillRect(screen, hx-2, hy-2, 4, 4, withAlpha(colAccent, uint8(255*(1-f))))
		}
	}

	// Затемнение слева (под меню) и у верхней и нижней кромок.
	dark := func(a float64) color.RGBA { return color.RGBA{0, 0, 0, uint8(255 * a)} }
	gradRect(screen, 0, 0, W*0.3, H, dark(0.86), dark(0.78), dark(0.86), dark(0.78))
	gradRect(screen, W*0.3, 0, W*0.4, H, dark(0.78), dark(0), dark(0.78), dark(0))
	gradRect(screen, 0, 0, W, H*0.2, dark(0.4), dark(0.4), dark(0), dark(0))
	gradRect(screen, 0, H*0.75, W, H*0.25, dark(0), dark(0), dark(0.6), dark(0.6))
}

// gradRect — прямоугольник с плавным переходом между цветами углов (предумноженные цвета).
func gradRect(dst *ebiten.Image, x, y, w, h float64, tl, tr, bl, br color.RGBA) {
	v := func(x, y float64, c color.RGBA) ebiten.Vertex {
		return ebiten.Vertex{DstX: snap(x), DstY: snap(y), SrcX: 1, SrcY: 1,
			ColorR: float32(c.R) / 255, ColorG: float32(c.G) / 255, ColorB: float32(c.B) / 255, ColorA: float32(c.A) / 255}
	}
	vs := []ebiten.Vertex{v(x, y, tl), v(x+w, y, tr), v(x, y+h, bl), v(x+w, y+h, br)}
	op := &ebiten.DrawTrianglesOptions{ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha}
	dst.DrawTriangles32(vs, []uint32{0, 1, 2, 1, 2, 3}, whitePix, op)
}
