package ui

import (
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Полупрозрачные панели. Панель рисуется шейдером: под ней размытая копия уже нарисованной сцены (карта или
// фон меню), поверх тёмная подкраска для читаемости текста, ровная рамка в одну единицу и мягкая тень.
// Кнопки, поля и карточки — лёгкие «таблетки» без размытия (заливка и рамка), чтобы не нагружать видеокарту.
// Выключается клавишей F9 или в настройках; без шейдеров интерфейс плоский.

const blurKage = `//kage:unit pixels
package main

var Dir vec2

func Fragment(dst vec4, src vec2, color vec4) vec4 {
	o := imageSrc0Origin()
	s := imageSrc0Size()
	lo := o + vec2(0.5)
	hi := o + s - vec2(0.5)
	c := imageSrc0At(clamp(src, lo, hi)) * 0.227027
	c += imageSrc0At(clamp(src+Dir*1.3846153846, lo, hi)) * 0.3162162162
	c += imageSrc0At(clamp(src-Dir*1.3846153846, lo, hi)) * 0.3162162162
	c += imageSrc0At(clamp(src+Dir*3.2307692308, lo, hi)) * 0.0702702703
	c += imageSrc0At(clamp(src-Dir*3.2307692308, lo, hi)) * 0.0702702703
	return c
}
`

const glassKage = `//kage:unit pixels
package main

var Rect vec4
var Radius float
var Tint vec4
var Scale float

//SD

func bg(pos vec2) vec3 {
	o := imageSrc0Origin()
	s := imageSrc0Size()
	p := clamp(o+pos*0.5, o+vec2(0.5), o+s-vec2(0.5))
	return imageSrc0At(p).rgb
}

func Fragment(dst vec4, src vec2, color vec4, custom vec4) vec4 {
	// Вся геометрия — в логических единицах интерфейса, а сглаживание края — в физических пикселях.
	// Положение приходит с вершин: dst.xy на вспомогательных картинках сдвинут на место в атласе.
	lp := custom.xy
	half := Rect.zw * 0.5
	p := lp - (Rect.xy + half)
	d0 := sdSq(p, half, Radius)
	e := 1.0
	n := vec2(
		sdSq(p+vec2(e, 0), half, Radius)-sdSq(p-vec2(e, 0), half, Radius),
		sdSq(p+vec2(0, e), half, Radius)-sdSq(p-vec2(0, e), half, Radius))
	d := d0 / max(length(n)*0.5, 0.35)
	n = n / (length(n) + 0.0001)
	shadow := (1 - smoothstep(0, 14, d)) * 0.28
	if d > 0 {
		return vec4(0, 0, 0, shadow) * step(0.001, shadow)
	}
	depth := -d
	col := mix(bg(lp), Tint.rgb, Tint.a)
	// Рамка в одну единицу: ровная, чуть светлее сверху.
	rim := (1 - smoothstep(0.7, 1.3, depth)) * (0.10 + 0.06*step(n.y, -0.5))
	col += vec3(rim)
	aa := clamp(0.5+depth*Scale, 0, 1)
	return vec4(col*aa, aa) + vec4(0, 0, 0, shadow)*(1-aa)
}
`

// Лёгкая «таблетка» без выборки фона.
const pillKage = `//kage:unit pixels
package main

var Rect vec4
var Radius float
var Fill vec4
var RimCol vec3
var Rim float
var Scale float

//SD

func Fragment(dst vec4, src vec2, color vec4, custom vec4) vec4 {
	lp := custom.xy
	half := Rect.zw * 0.5
	p := lp - (Rect.xy + half)
	d0 := sdSq(p, half, Radius)
	e := 1.0
	n := vec2(
		sdSq(p+vec2(e, 0), half, Radius)-sdSq(p-vec2(e, 0), half, Radius),
		sdSq(p+vec2(0, e), half, Radius)-sdSq(p-vec2(0, e), half, Radius))
	d := d0 / max(length(n)*0.5, 0.35)
	aa := clamp(0.5-d*Scale, 0, 1)
	if aa <= 0 {
		return vec4(0)
	}
	depth := -d
	r := (1 - smoothstep(0.7, 1.3, depth)) * Rim
	a := r + Fill.a*(1-r)
	col := Fill.rgb
	if a > 0 {
		col = (RimCol*r + Fill.rgb*Fill.a*(1-r)) / a
	}
	return vec4(col*a*aa, a*aa)
}
`

// Непрерывные («яблочные») скругления: в зоне угла расстояние считается по p-норме
// (суперэллипс), поэтому кривизна нарастает плавно и угол не похож на дугу окружности.
const (
	squircleN     = "4.0" // показатель суперэллипса (у Apple угол плавно разгоняется на ~1.5 радиуса)
	squircleScale = "1.6" // эффективный радиус: на диагонали суперэллипс «срезан», компенсируем
)

const sdSquircleKage = `func sdSq(p vec2, b vec2, r float) float {
	R := min(r*` + squircleScale + `, min(b.x, b.y))
	q := abs(p) - b + vec2(R)
	qp := max(q, vec2(0.00001))
	corner := pow(pow(qp.x, ` + squircleN + `)+pow(qp.y, ` + squircleN + `), 1.0/` + squircleN + `)
	return corner + min(max(q.x, q.y), 0.0) - R
}
`

// withSquircle подставляет общую функцию расстояния в текст шейдера.
func withSquircle(src string) []byte {
	return []byte(strings.Replace(src, "//SD\n", sdSquircleKage, 1))
}

// glassFX — ресурсы эффекта.
type glassFX struct {
	blur, glass, pill *ebiten.Shader
	small, tmp        *ebiten.Image
	mid               []*ebiten.Image
	w, h              int
}

// glassKey переключает стиль по F9.
func (g *Game) glassKey() {
	if inpututil.IsKeyJustPressed(ebiten.KeyF9) {
		g.setGlass(!g.glass)
	}
}

// fxInit компилирует шейдеры при первом включении стекла; при ошибке стекло отключается.
func (g *Game) fxInit() {
	u := &g.ui
	u.on = false
	if !g.glass || g.fxFailed {
		return
	}
	if u.fx == nil {
		fx := &glassFX{}
		var errs [3]error
		fx.blur, errs[0] = ebiten.NewShader([]byte(blurKage))
		fx.glass, errs[1] = ebiten.NewShader(withSquircle(glassKage))
		fx.pill, errs[2] = ebiten.NewShader(withSquircle(pillKage))
		for _, e := range errs {
			if e != nil {
				g.fxFailed, g.glass = true, false
				g.toast("Стиль «полупрозрачные панели» не поддерживается этой видеокартой — включён обычный")
				return
			}
		}
		u.fx = fx
	}
	u.on = true
}

// glassPrep готовит размытую копию уже нарисованной сцены; вызывается до панелей.
func (g *Game) glassPrep(screen *ebiten.Image) {
	u := &g.ui
	if !u.on {
		return
	}
	fx := u.fx
	b := screen.Bounds()
	// Размытая копия — половина логического размера экрана: радиус размытия не зависит от разрешения.
	w, h := int(float64(b.Dx())/rs/2), int(float64(b.Dy())/rs/2)
	if fx.small == nil || fx.w != w || fx.h != h {
		fx.small, fx.tmp = ebiten.NewImage(w, h), ebiten.NewImage(w, h)
		fx.w, fx.h = w, h
	}
	fx.small.Clear()
	fx.downsample(screen, b.Dx(), b.Dy())
	for i := 0; i < 2; i++ {
		fx.pass(fx.tmp, fx.small, 2.2, 0)
		fx.pass(fx.small, fx.tmp, 0, 2.2)
	}
}

// downsample сжимает кадр до fx.small по половине за шаг: одним билинейным шагом из 4K
// получились бы пропуски пикселей и мерцание размытия при движении карты.
func (fx *glassFX) downsample(screen *ebiten.Image, sw, sh int) {
	src, w, h := screen, sw, sh
	for i := 0; w >= fx.w*4; i++ {
		w, h = w/2, h/2
		if i >= len(fx.mid) {
			fx.mid = append(fx.mid, nil)
		}
		if fx.mid[i] == nil || fx.mid[i].Bounds().Dx() != w || fx.mid[i].Bounds().Dy() != h {
			if fx.mid[i] != nil {
				fx.mid[i].Deallocate()
			}
			fx.mid[i] = ebiten.NewImage(w, h) // промежуточные картинки живут между кадрами
		}
		step := fx.mid[i]
		step.Clear()
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		op.GeoM.Scale(0.5, 0.5)
		step.DrawImage(src, op)
		src = step
	}
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(float64(fx.w)/float64(w), float64(fx.h)/float64(h))
	fx.small.DrawImage(src, op)
}

func (fx *glassFX) pass(dst, src *ebiten.Image, dx, dy float32) {
	dst.Clear()
	op := &ebiten.DrawRectShaderOptions{}
	op.Images[0] = src
	op.Uniforms = map[string]any{"Dir": []float32{dx, dy}}
	dst.DrawRectShader(fx.w, fx.h, fx.blur, op)
}

var quadIdx = []uint16{0, 1, 2, 1, 2, 3}

// quad — прямоугольник в логических координатах; они же уходят в шейдер (custom).
func quad(x0, y0, x1, y1 float32) []ebiten.Vertex {
	k := float32(rs)
	v := func(x, y float32) ebiten.Vertex {
		return ebiten.Vertex{DstX: x * k, DstY: y * k, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom0: x, Custom1: y}
	}
	return []ebiten.Vertex{v(x0, y0), v(x1, y0), v(x0, y1), v(x1, y1)}
}

// glassPanel рисует стеклянную панель; tintA — плотность тёмной подкраски (0.45…0.9).
func (u *UI) glassPanel(x, y, w, h, r, tintA float32) {
	fx := u.fx
	if fx == nil || fx.small == nil {
		return
	}
	const m = 18 // запас под тень
	if u.glassK > 0 {
		// Нижняя граница плотности: на самой прозрачной настройке текст всё равно читается (контраст не ниже ~4,5:1).
		tintA = min(0.97, max(0.5, tintA*u.glassK))
	}
	op := &ebiten.DrawTrianglesShaderOptions{}
	op.Images[0] = fx.small
	op.Uniforms = map[string]any{
		"Rect":   []float32{x, y, w, h},
		"Radius": r,
		"Tint":   []float32{0.05, 0.063, 0.076, tintA},
		"Scale":  float32(rs),
	}
	u.screen.DrawTrianglesShader(quad(x-m, y-m, x+w+m, y+h+m), quadIdx, fx.glass, op)
}

// pill рисует лёгкую «таблетку»: fill — заливка (rgba), rim — непрозрачность рамки в одну единицу.
func (u *UI) pill(x, y, w, h, r float32, fill [4]float32, rim float32, rimCol [3]float32) {
	fx := u.fx
	if fx == nil {
		return
	}
	if r > h/2 {
		r = h / 2
	}
	op := &ebiten.DrawTrianglesShaderOptions{}
	op.Uniforms = map[string]any{
		"Rect":   []float32{x, y, w, h},
		"Radius": r,
		"Fill":   fill[:],
		"RimCol": rimCol[:],
		"Rim":    rim,
		"Scale":  float32(rs),
	}
	e := 1 / float32(rs) // пиксель на сглаживание края
	u.screen.DrawTrianglesShader(quad(x-e, y-e, x+w+e, y+h+e), quadIdx, fx.pill, op)
}
