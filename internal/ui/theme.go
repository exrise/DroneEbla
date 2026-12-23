package ui

import (
	"bytes"
	_ "embed"
	"image/color"
	"math"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

// Оформление интерфейса: палитра, заголовочный шрифт, значки и вид кнопок. Цвета сторон (красный и синий)
// заняты смыслом, поэтому выделение и главные действия везде одного акцентного цвета — янтарного, как в логотипе.

// Палитра интерфейса.
var (
	colPanel  = color.RGBA{16, 20, 24, 240}
	colPanel2 = color.RGBA{12, 15, 18, 255}
	colBorder = color.RGBA{58, 66, 74, 255}
	colText   = color.RGBA{236, 239, 238, 255}
	colDim    = color.RGBA{168, 178, 187, 255}
	colOff    = color.RGBA{116, 125, 134, 255} // подпись недоступной кнопки
	colAccent = color.RGBA{244, 176, 48, 255}
	colOnText = color.RGBA{255, 218, 148, 255} // подпись включённой кнопки
	colInk    = color.RGBA{24, 18, 6, 255}     // текст на акцентной заливке
	colGood   = color.RGBA{112, 200, 130, 255}
	colBad    = color.RGBA{255, 122, 108, 255}
	colWarn   = color.RGBA{255, 160, 84, 255}
)

// Цвета отметок на карте: они подобраны под светлую подложку и от темы интерфейса не зависят.
var (
	colMapText = color.RGBA{40, 36, 30, 255}
	mapAccent  = color.RGBA{217, 164, 65, 255}
	mapGood    = color.RGBA{110, 190, 110, 255}
	mapBad     = color.RGBA{255, 128, 116, 255}
	mapWarn    = color.RGBA{235, 190, 70, 255}
)

// Радиусы скругления (логические единицы).
const (
	radPanel = 6
	radBox   = 4
)

// ---------------------------------------------------------------------
// Заголовочный шрифт и значки.

//go:embed fonts/SofiaSansCondensed.ttf
var displayTTF []byte

//go:embed fonts/icons.ttf
var iconsTTF []byte

var (
	displaySrc   = mustFont(displayTTF)
	iconSrc      = mustFont(iconsTTF)
	displayFaces = map[faceKey]*text.GoTextFace{}
	iconFaces    = map[faceKey]*text.GoTextFace{}
	displayCache = map[measureKey]float64{}
)

func mustFont(b []byte) *text.GoTextFaceSource {
	s, err := text.NewGoTextFaceSource(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	return s
}

// displayFace — узкий жирный шрифт заголовков, пунктов меню и крупных чисел.
func displayFace(size float64) *text.GoTextFace {
	k := faceKey{size, rs}
	f := displayFaces[k]
	if f == nil {
		f = &text.GoTextFace{Source: displaySrc, Size: size * rs}
		f.SetVariation(text.MustParseTag("wght"), 750)
		displayFaces[k] = f
	}
	return f
}

func displayWidth(s string, size float64) float64 {
	k := measureKey{s, size, rs}
	if w, ok := displayCache[k]; ok {
		return w
	}
	if len(displayCache) > 5000 {
		displayCache = map[measureKey]float64{}
	}
	w, _ := text.Measure(s, displayFace(size), 0)
	w /= rs
	displayCache[k] = w
	return w
}

// drawDisplay рисует строку заголовочным шрифтом; параметры — как у drawText.
func drawDisplay(dst *ebiten.Image, s string, x, y, size float64, c color.Color, align int) {
	trackBottom(y, size)
	callStats.text++
	callStats.glyphs += len(s)
	op := &text.DrawOptions{}
	op.GeoM.Translate(math.Round(x*rs), math.Round(y*rs))
	op.ColorScale.ScaleWithColor(c)
	switch align {
	case 1:
		op.PrimaryAlign = text.AlignCenter
	case 2:
		op.PrimaryAlign = text.AlignEnd
	}
	text.Draw(dst, s, displayFace(size), op)
}

// fitDisplay обрезает заголовок под ширину.
func fitDisplay(s string, size, w float64) string {
	if displayWidth(s, size) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 {
		r = r[:len(r)-1]
		if t := strings.TrimRight(string(r), " ") + "…"; displayWidth(t, size) <= w {
			return t
		}
	}
	return s
}

// drawIcon рисует значок размером size по центру точки (cx, cy).
func drawIcon(dst *ebiten.Image, icon rune, cx, cy, size float64, c color.Color) {
	if icon == 0 {
		return
	}
	k := faceKey{size, rs}
	f := iconFaces[k]
	if f == nil {
		f = &text.GoTextFace{Source: iconSrc, Size: size * rs}
		iconFaces[k] = f
	}
	callStats.glyphs++
	op := &text.DrawOptions{}
	// Кегельная площадка значка — квадрат size×size от верха строки.
	op.GeoM.Translate(math.Round((cx-size/2)*rs), math.Round((cy-size/2)*rs))
	op.ColorScale.ScaleWithColor(c)
	text.Draw(dst, string(icon), f, op)
}

// ---------------------------------------------------------------------
// Прямоугольники и кнопки.

// rgba4 — заливка: цвет без предумножения и непрозрачность 0…1.
func rgba4(c color.RGBA, a float32) [4]float32 {
	return [4]float32{float32(c.R) / 255, float32(c.G) / 255, float32(c.B) / 255, a}
}

func premul(c [4]float32) color.RGBA {
	q := func(v float32) uint8 { return uint8(max(0, min(1, v))*255 + 0.5) }
	return color.RGBA{q(c[0] * c[3]), q(c[1] * c[3]), q(c[2] * c[3]), q(c[3])}
}

// box — скруглённый прямоугольник с заливкой и рамкой в 1 единицу (без шейдеров — прямоугольный).
func (u *UI) box(x, y, w, h float64, r float32, fill, rim [4]float32) {
	if w <= 0 || h <= 0 {
		return
	}
	if u.on {
		u.pill(float32(x), float32(y), float32(w), float32(h), r, fill, rim[3], [3]float32{rim[0], rim[1], rim[2]})
		return
	}
	if fill[3] > 0 {
		fillRect(u.screen, x, y, w, h, premul(fill))
	}
	if rim[3] > 0 {
		strokeRect(u.screen, x+0.5, y+0.5, w-1, h-1, premul(rim), 1)
	}
}

// Вид кнопки.
const (
	btnPlain   = iota // обычная
	btnPrimary        // главное действие экрана: сплошной акцент
	btnDanger         // необратимое действие
	btnGhost          // без подложки, пока не наведён курсор
)

type btnSkin struct {
	fill, rim [4]float32
	text      color.RGBA
}

func skinFor(kind int, on, enabled, hover, press bool) btnSkin {
	white := func(a float32) [4]float32 { return [4]float32{1, 1, 1, a} }
	if !enabled {
		if kind == btnGhost {
			return btnSkin{text: colOff}
		}
		if on {
			return btnSkin{rgba4(colAccent, 0.08), rgba4(colAccent, 0.3), colDim}
		}
		return btnSkin{white(0.025), white(0.06), colOff}
	}
	if kind == btnPrimary {
		c := colAccent
		switch {
		case press:
			c = color.RGBA{214, 148, 26, 255}
		case hover:
			c = color.RGBA{255, 198, 88, 255}
		}
		return btnSkin{rgba4(c, 1), [4]float32{}, colInk}
	}
	if kind == btnDanger {
		a := float32(0.14)
		switch {
		case press:
			a = 0.45
		case hover:
			a = 0.28
		}
		return btnSkin{rgba4(colBad, a), rgba4(colBad, 0.55), color.RGBA{255, 196, 188, 255}}
	}
	switch {
	case press:
		return btnSkin{rgba4(colAccent, 0.38), rgba4(colAccent, 0.9), colOnText}
	case on && hover:
		return btnSkin{rgba4(colAccent, 0.28), rgba4(colAccent, 0.95), colOnText}
	case on:
		return btnSkin{rgba4(colAccent, 0.2), rgba4(colAccent, 0.75), colOnText}
	case hover:
		return btnSkin{white(0.15), white(0.32), color.RGBA{255, 255, 255, 255}}
	case kind == btnGhost:
		return btnSkin{text: colDim}
	}
	return btnSkin{white(0.075), white(0.13), colText}
}

// btn рисует подложку кнопки и обрабатывает нажатие; возвращает оформление для содержимого.
func (u *UI) btn(kind, x, y, w, h int, on, enabled bool) (s btnSkin, dy float64, clicked bool) {
	hover := enabled && u.mouseIn(x, y, w, h)
	r := image4(x, y, w, h)
	// Нажатое состояние: пока кнопка зажата и недолго после клика. Срабатывание — по нажатию.
	press := enabled && ((hover && u.in.down && !u.in.consumed) || (u.flashR == r && u.in.tick-u.flashT < flashTicks))
	s = skinFor(kind, on, enabled, hover, press)
	u.box(float64(x), float64(y), float64(w), float64(h), radBox, s.fill, s.rim)
	if press {
		dy = 1
	}
	if enabled && u.clicked(x, y, w, h) {
		u.flashR, u.flashT = r, u.in.tick
		clicked = true
	}
	return
}

// IconButton — квадратная кнопка со значком; назначение объясняет подсказка tip.
func (u *UI) IconButton(x, y, w, h int, icon rune, on, enabled bool, tip string) bool {
	s, dy, hit := u.btn(btnPlain, x, y, w, h, on, enabled)
	drawIcon(u.screen, icon, float64(x)+float64(w)/2, float64(y)+float64(h)/2+dy, math.Min(22, float64(min(w, h))*0.62), s.text)
	if tip != "" {
		u.Tooltip(x, y, w, h, tip)
	}
	return hit
}

// closeButton — крестик в углу карточки или окна.
func (u *UI) closeButton(x, y int) bool {
	s, dy, hit := u.btn(btnGhost, x, y, 28, 28, false, true)
	drawIcon(u.screen, icX, float64(x)+14, float64(y)+14+dy, 18, s.text)
	return hit
}

// ActionButton — крупная кнопка действия: вид kind, значок (0 — без него) и подпись заголовочным шрифтом.
func (u *UI) ActionButton(kind, x, y, w, h int, icon rune, label string, enabled bool) bool {
	s, dy, hit := u.btn(kind, x, y, w, h, false, enabled)
	size := math.Min(20, float64(h)*0.46)
	lw := displayWidth(label, size)
	iw := 0.0
	if icon != 0 {
		iw = size + 8
	}
	for size > 12 && lw+iw > float64(w-16) {
		size--
		lw = displayWidth(label, size)
	}
	tx := float64(x) + (float64(w)-lw-iw)/2
	cy := float64(y) + float64(h)/2 + dy
	if icon != 0 {
		drawIcon(u.screen, icon, tx+size/2, cy, size+2, s.text)
	}
	drawDisplay(u.screen, label, tx+iw, cy-size*0.573, size, s.text, 0)
	return hit
}

// Segments — переключатель из вариантов в одну линию; возвращает нажатый вариант или −1.
func (u *UI) Segments(x, y, w, h int, labels []string, cur int, enabled func(i int) bool) int {
	const gap = 2
	n := len(labels)
	hit := -1
	bw := (w - gap*(n-1)) / n
	u.rowSize = fitRow(labels, bw, h)
	for i, l := range labels {
		bx := x + i*(bw+gap)
		if i == n-1 {
			bw = x + w - bx
		}
		if u.ButtonState(bx, y, bw, h, l, cur == i, enabled == nil || enabled(i)) {
			hit = i
		}
	}
	u.rowSize = 0
	return hit
}

// Check — строка с галочкой.
func (u *UI) Check(x, y, w, h int, label string, on bool) bool {
	hover := u.mouseIn(x, y, w, h)
	c, ic := colDim, rune(icSquare)
	if on {
		c, ic = colAccent, icSquareCheck
	}
	tc := colText
	if hover {
		tc = color.RGBA{255, 255, 255, 255}
		u.rowHi(float64(x-6), float64(y), float64(w+12), float64(h))
	}
	drawIcon(u.screen, ic, float64(x+10), float64(y)+float64(h)/2, 20, c)
	drawText(u.screen, label, float64(x+30), float64(y)+float64(h)/2-9, 14, tc, 0)
	return u.clicked(x, y, w, h)
}

// drawFlag — маленький флаг стороны.
func drawFlag(dst *ebiten.Image, side int, x, y, w, h float64) {
	bands := []color.RGBA{{0, 91, 187, 255}, {255, 213, 0, 255}}
	if side == 0 {
		bands = []color.RGBA{{240, 240, 240, 255}, {0, 57, 166, 255}, {213, 43, 30, 255}}
	}
	n := float64(len(bands))
	for i, c := range bands {
		fillRect(dst, x, y+h*float64(i)/n, w, h/n, c)
	}
}

// cardHead — шапка карточки справа внизу: значок, название, строка под ним. Возвращает y содержимого.
func (g *Game) cardHead(icon rune, title, sub string, x, y, w int, c color.Color) int {
	u := &g.ui
	u.box(float64(x), float64(y), 38, 38, radBox, [4]float32{1, 1, 1, 0.07}, [4]float32{1, 1, 1, 0.12})
	drawIcon(u.screen, icon, float64(x+19), float64(y+19), 24, c)
	tw := float64(w - 38 - 12 - 30)
	ty := float64(y) - 1
	if sub == "" {
		ty = float64(y) + 7
	}
	drawDisplay(u.screen, fitDisplay(title, 20, tw), float64(x+50), ty, 20, c, 0)
	if sub != "" {
		drawText(u.screen, fitText(sub, 12, tw), float64(x+50), float64(y+22), 12, colDim, 0)
	}
	return y + 48
}
