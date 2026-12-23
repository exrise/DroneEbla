// Package brand хранит знак и логотип игры в виде геометрии: одна и та же форма рисуется в меню
// (internal/ui) и в значке приложения (cmd/mkicon).
//
// Логотип — слово ATTRITION из тяжёлых прямых букв, поделённое как карта игры:
// через него проходит ступенчатая линия фронта, правая часть уже занята (акцентный цвет).
package brand

import (
	"image"
	"image/color"
	"math"
)

// Цвета знака.
var (
	Ink    = color.NRGBA{238, 240, 236, 255} // тело букв
	Accent = color.NRGBA{244, 176, 48, 255}  // горящие тайлы
	Ground = color.NRGBA{29, 36, 43, 255}    // фон значка
)

type pt struct{ x, y float64 }

// glyph — буква: внешний контур и вырезы, высота 1, y растёт вниз.
type glyph struct {
	w     float64
	outer []pt
	holes [][]pt
}

var glyphs = map[rune]glyph{
	'A': {0.86, []pt{{0, 1}, {0.28, 0}, {0.58, 0}, {0.86, 1}, {0.62, 1}, {0.575, 0.82}, {0.285, 0.82}, {0.24, 1}},
		[][]pt{{{0.335, 0.62}, {0.43, 0.23}, {0.525, 0.62}}}},
	'T': {0.72, []pt{{0, 0}, {0.72, 0}, {0.72, 0.2}, {0.475, 0.2}, {0.475, 1}, {0.245, 1}, {0.245, 0.2}, {0, 0.2}}, nil},
	'R': {0.79, []pt{{0, 0}, {0.6, 0}, {0.75, 0.15}, {0.75, 0.47}, {0.62, 0.6}, {0.79, 1}, {0.54, 1}, {0.39, 0.64}, {0.23, 0.64}, {0.23, 1}, {0, 1}},
		[][]pt{{{0.23, 0.2}, {0.47, 0.2}, {0.52, 0.25}, {0.52, 0.4}, {0.47, 0.45}, {0.23, 0.45}}}},
	'I': {0.23, []pt{{0, 0}, {0.23, 0}, {0.23, 1}, {0, 1}}, nil},
	'O': {0.79, []pt{{0.16, 0}, {0.63, 0}, {0.79, 0.16}, {0.79, 0.84}, {0.63, 1}, {0.16, 1}, {0, 0.84}, {0, 0.16}},
		[][]pt{{{0.28, 0.2}, {0.51, 0.2}, {0.56, 0.25}, {0.56, 0.75}, {0.51, 0.8}, {0.28, 0.8}, {0.23, 0.75}, {0.23, 0.25}}}},
	'N': {0.8, []pt{{0, 0}, {0.23, 0}, {0.58, 0.61}, {0.58, 0}, {0.8, 0}, {0.8, 1}, {0.57, 1}, {0.22, 0.39}, {0.22, 1}, {0, 1}}, nil},
}

func inside(poly []pt, x, y float64) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a.y > y) != (b.y > y) && x < (b.x-a.x)*(y-a.y)/(b.y-a.y)+a.x {
			in = !in
		}
	}
	return in
}

func (g glyph) has(x, y float64) bool {
	if x < 0 || x > g.w || y < 0 || y > 1 || !inside(g.outer, x, y) {
		return false
	}
	for _, h := range g.holes {
		if inside(h, x, y) {
			return false
		}
	}
	return true
}

const word = "ATTRITION"

// Просветы после букв; пары AT и TT сдвинуты плотнее.
var gaps = []float64{-0.03, 0.09, 0.12, 0.13, 0.12, 0.12, 0.13, 0.13, 0}

// Tile — сторона клетки карты в логотипе (в долях высоты букв).
const Tile = 0.1

var wordW, wordX = func() (float64, []float64) {
	x := 0.0
	var xs []float64
	for i, r := range word {
		xs = append(xs, x)
		x += glyphs[r].w + gaps[i]
	}
	return x, xs
}()

// WordAspect — отношение ширины слова к высоте (без отлетевших тайлов).
var WordAspect = wordW

func inWord(x, y float64) bool {
	for i, r := range word {
		if d := x - wordX[i]; d >= 0 && d <= glyphs[r].w && glyphs[r].has(d, y) {
			return true
		}
	}
	return false
}

const (
	cellBody = iota // своя территория
	cellHot         // занятое
)

// front — ступенчатая линия фронта через слово: номер первой занятой клетки в каждом из десяти рядов.
var front = [10]int{56, 56, 55, 55, 54, 53, 51, 51, 50, 51}

// enclaves — отдельные клетки по чужую сторону фронта (столбец, ряд).
var enclaves = map[[2]int]int{
	{53, 1}: cellHot, {49, 6}: cellHot, {61, 3}: cellBody,
}

// cell — чья клетка (столбец i, ряд j).
func cell(i, j int) int {
	if c, ok := enclaves[[2]int{i, j}]; ok {
		return c
	}
	if j < 0 || j >= len(front) {
		return cellBody
	}
	f := front[j]
	if i >= f {
		return cellHot
	}
	return cellBody
}

// Word рисует слово высотой h пикселей (прозрачный фон, непредумноженный цвет).
func Word(h int) *image.NRGBA {
	w := int(math.Ceil(wordW * float64(h)))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	const ss = 4
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var body, hot int
			for s := 0; s < ss*ss; s++ {
				u := (float64(x) + (float64(s%ss)+0.5)/ss) / float64(h)
				v := (float64(y) + (float64(s/ss)+0.5)/ss) / float64(h)
				if !inWord(u, v) {
					continue
				}
				i, j := int(u/Tile), int(v/Tile)
				if cell(i, j) == cellHot {
					hot++
				} else {
					body++
				}
			}
			put(img, x, y, body, hot, ss*ss)
		}
	}
	return img
}

func put(img *image.NRGBA, x, y, body, hot, n int) {
	if body+hot == 0 {
		return
	}
	k := float64(hot) / float64(body+hot)
	c := lerp(Ink, Accent, k)
	c.A = uint8(255 * (body + hot) / n)
	img.SetNRGBA(x, y, c)
}

func lerp(a, b color.NRGBA, k float64) color.NRGBA {
	l := func(x, y uint8) uint8 { return uint8(float64(x)*(1-k) + float64(y)*k + 0.5) }
	return color.NRGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), l(a.A, b.A)}
}

// Знак: буква «A» из логотипа, через неё проходит та же линия фронта.
var markFront = [10]int{9, 9, 9, 6, 6, 6, 5, 5, 4, 4}

// markAt — что лежит в точке знака (буква высотой 1).
func markAt(x, y float64) (ok, hot bool) {
	if !glyphs['A'].has(x, y) {
		return false, false
	}
	i, j := int(x/Tile), min(int(y/Tile), len(markFront)-1)
	return true, i >= markFront[j]
}

// Icon рисует значок приложения size×size: знак на тёмном скруглённом квадрате.
func Icon(size int) *image.NRGBA {
	const (
		ss     = 6
		radius = 0.19
		height = 0.70 // высота буквы в долях стороны
	)
	w := glyphs['A'].w * height
	x0, y0 := (1-w)/2, (1-height)/2
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, n float64
			for s := 0; s < ss*ss; s++ {
				u := (float64(x) + (float64(s%ss)+0.5)/ss) / float64(size)
				v := (float64(y) + (float64(s/ss)+0.5)/ss) / float64(size)
				qx := math.Max(math.Abs(u-0.5)-(0.5-radius), 0)
				qy := math.Max(math.Abs(v-0.5)-(0.5-radius), 0)
				if math.Hypot(qx, qy) > radius {
					continue
				}
				c := Ground
				if ok, hot := markAt((u-x0)/height, (v-y0)/height); hot {
					c = Accent
				} else if ok {
					c = Ink
				}
				r, g, b, n = r+float64(c.R), g+float64(c.G), b+float64(c.B), n+1
			}
			if n > 0 {
				img.SetNRGBA(x, y, color.NRGBA{uint8(r/n + 0.5), uint8(g/n + 0.5), uint8(b/n + 0.5), uint8(n/(ss*ss)*255 + 0.5)})
			}
		}
	}
	return img
}
