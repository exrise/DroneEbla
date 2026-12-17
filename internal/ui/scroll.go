package ui

import (
	"image"
	"math"
)

// Общая прокрутка панелей: колесо двигает цель, показанное смещение плавно её догоняет,
// справа рисуется полоса с ползунком, который можно тянуть мышью.

const (
	scrollRate   = 18.0 // 1/с: скорость сближения показанного смещения с целью
	scrollBarW   = 5    // ширина дорожки, логических единиц
	scrollThumbM = 28.0 // минимальная высота ползунка
)

// thumbGeom — положение и высота ползунка на дорожке высотой trackH при видимой высоте viewH,
// максимальной прокрутке maxSc и текущем смещении off.
func thumbGeom(trackH, viewH, maxSc, off float64) (y, h float64) {
	if maxSc <= 0 || trackH <= 0 {
		return 0, math.Max(0, trackH)
	}
	h = math.Min(trackH, math.Max(scrollThumbM, trackH*viewH/(viewH+maxSc)))
	y = (trackH - h) * math.Max(0, math.Min(1, off/maxSc))
	return y, h
}

// offsetAtThumb — смещение прокрутки, при котором верх ползунка стоит на thumbTop от начала дорожки.
func offsetAtThumb(trackH, thumbH, maxSc, thumbTop float64) float64 {
	span := trackH - thumbH
	if span <= 0 {
		return 0
	}
	return math.Max(0, math.Min(1, thumbTop/span)) * maxSc
}

// scrollBegin принимает колесо над областью и возвращает смещение содержимого для этого кадра
// (целое число пикселей). Цель хранится в g.scroll[key], показанное — в g.scrollV[key].
func (g *Game) scrollBegin(key string, area image.Rectangle, step float64) float64 {
	u := &g.ui
	if g.scrollV == nil {
		g.scrollV = map[string]float64{}
	}
	tgt := g.scroll[key]
	if image.Pt(u.in.mx, u.in.my).In(area) && u.in.wheel != 0 {
		tgt -= u.in.wheel * step
		u.in.wheel = 0
	}
	if tgt < 0 {
		tgt = 0
	}
	shown, ok := g.scrollV[key]
	switch {
	case !ok || g.auto != nil:
		shown = tgt
	case u.drag == "sb:"+key:
		shown = g.scrollV[key] // ползунок ведёт сам
	default:
		shown += (tgt - shown) * (1 - math.Exp(-g.frameDT*scrollRate))
		if math.Abs(tgt-shown) < 0.5 {
			shown = tgt
		}
	}
	g.scroll[key], g.scrollV[key] = tgt, shown
	return math.Round(shown)
}

// scrollEnd ограничивает прокрутку высотой содержимого, рисует полосу и обрабатывает ползунок.
// pad — запас снизу. Возвращает максимальную прокрутку.
func (g *Game) scrollEnd(key string, area image.Rectangle, content, pad float64) float64 {
	u := &g.ui
	maxSc := math.Max(0, content-float64(area.Dy())+pad)
	tgt := math.Min(g.scroll[key], maxSc)
	shown := math.Min(g.scrollV[key], maxSc)
	if maxSc >= 1 {
		trackY, trackH := float64(area.Min.Y+4), float64(area.Dy()-8)
		ty, th := thumbGeom(trackH, float64(area.Dy()), maxSc, shown)
		bx := area.Max.X - 9
		id := "sb:" + key
		hover := u.mouseIn(bx-4, int(trackY), scrollBarW+8, int(trackH))
		if u.in.click && !u.in.consumed && hover {
			u.in.consumed = true
			u.drag = id
			my := float64(u.in.my) - trackY
			if my >= ty && my <= ty+th {
				g.sbGrab = my - ty
			} else {
				g.sbGrab = th / 2 // щелчок по дорожке ставит ползунок под курсор
			}
		}
		if u.drag == id {
			if u.in.down {
				tgt = offsetAtThumb(trackH, th, maxSc, float64(u.in.my)-trackY-g.sbGrab)
				shown = tgt
				ty, th = thumbGeom(trackH, float64(area.Dy()), maxSc, shown)
			} else {
				u.drag = ""
			}
		}
		active := hover || u.drag == id
		w := float64(scrollBarW)
		if active {
			w += 2
		}
		x := float64(bx) + float64(scrollBarW) - w
		if u.on {
			a := float32(0.22)
			if active {
				a = 0.5
			}
			u.pill(float32(x), float32(trackY+ty), float32(w), float32(th), 3, [4]float32{1, 1, 1, a}, 0.3, [3]float32{1, 1, 1}, 0)
		} else {
			c := colButtonHi
			if active {
				c = colAccent
			}
			fillRect(u.screen, x, trackY+ty, w, th, c)
		}
	}
	g.scroll[key], g.scrollV[key] = tgt, shown
	return maxSc
}
