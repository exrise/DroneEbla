// mkicon рисует значок игры (золотая «A» под куполом ПВО с тремя дронами, как в логотипе меню)
// и записывает PNG для окна (cmd/droneebla/icon.png) и для ресурсов exe (cmd/droneebla/winres/).
//
//	go run ./cmd/mkicon
package main

import (
	"flag"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// seg — отрезок с толщиной в долях стороны значка.
type seg struct{ x1, y1, x2, y2, w float64 }

func distSeg(px, py float64, s seg) float64 {
	dx, dy := s.x2-s.x1, s.y2-s.y1
	t := ((px-s.x1)*dx + (py-s.y1)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(px-(s.x1+t*dx), py-(s.y1+t*dy))
}

func mix(a, b color.RGBA, t float64) color.RGBA {
	l := func(x, y uint8) uint8 { return uint8(float64(x)*(1-t) + float64(y)*t + 0.5) }
	return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
}

// sample возвращает цвет (непредумноженный, с альфой) в точке (u, v) единичного квадрата.
func sample(u, v float64) (c color.RGBA, a float64) {
	// Скруглённый квадрат фона.
	const r = 0.22
	cx, cy := math.Abs(u-0.5), math.Abs(v-0.5)
	qx, qy := math.Max(cx-(0.5-r), 0), math.Max(cy-(0.5-r), 0)
	if math.Hypot(qx, qy) > r {
		return color.RGBA{}, 0
	}
	bg := mix(color.RGBA{27, 33, 44, 255}, color.RGBA{12, 15, 21, 255}, v)
	top, bot := color.RGBA{244, 205, 120, 255}, color.RGBA{196, 140, 46, 255}
	gold := mix(top, bot, math.Max(0, math.Min(1, (v-0.28)/0.5)))
	// Буква «A»: две ноги и перекладина.
	for _, s := range []seg{
		{0.5, 0.30, 0.27, 0.80, 0.075},
		{0.5, 0.30, 0.73, 0.80, 0.075},
		{0.355, 0.62, 0.645, 0.62, 0.05},
	} {
		if distSeg(u, v, s) <= s.w/2 {
			return gold, 1
		}
	}
	// Купол над буквой и три дрона.
	dg := color.RGBA{217, 164, 65, 255}
	d := math.Hypot(u-0.5, (v-0.30)*1.0)
	if v < 0.285 && math.Abs(d-0.2) < 0.014 {
		return dg, 1
	}
	for _, p := range [][2]float64{{0.40, 0.17}, {0.5, 0.135}, {0.60, 0.17}} {
		if math.Hypot(u-p[0], v-p[1]) < 0.024 {
			return dg, 1
		}
	}
	return bg, 1
}

// render рисует значок size×size со сглаживанием 4×4.
func render(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for j := 0; j < ss; j++ {
				for i := 0; i < ss; i++ {
					c, al := sample((float64(x)+(float64(i)+0.5)/ss)/float64(size), (float64(y)+(float64(j)+0.5)/ss)/float64(size))
					r += float64(c.R) * al
					g += float64(c.G) * al
					b += float64(c.B) * al
					a += al
				}
			}
			if a == 0 {
				continue
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(r/a + 0.5), uint8(g/a + 0.5), uint8(b/a + 0.5), uint8(a/(ss*ss)*255 + 0.5)})
		}
	}
	return img
}

func write(path string, img image.Image) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}

func main() {
	out := flag.String("out", "cmd/droneebla", "папка cmd/droneebla")
	flag.Parse()
	write(filepath.Join(*out, "icon.png"), render(256))
	write(filepath.Join(*out, "winres", "icon.png"), render(256))
	write(filepath.Join(*out, "winres", "icon16.png"), render(16))
}
